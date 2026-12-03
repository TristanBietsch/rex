package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Registry is the merged tool set.
type Registry struct {
	Tools []Tool
	// Warnings are non-fatal problems found while loading, such as a partial
	// overlay of a retired built-in tool that was dropped. Callers log them.
	Warnings []string
	// Disabled are tool ids a feature switch removed (extra_agents): a spawn
	// of one says the feature is off instead of "not in registry".
	Disabled []string
}

// retiredToolIDs are tools that used to be built in. A tools.yaml overlay for
// one of these that no longer has a built-in base is a partial entry (just
// the fields a user tweaked), which cannot stand alone. It is dropped with a
// warning instead of failing the whole load, so an upgrade never leaves the
// daemon unable to start.
var retiredToolIDs = map[string]bool{
	"codex": true, "gemini": true, "ollama": true,
	"grok": true, "deepseek": true, "kimi": true,
}

// Find returns the tool with id, plus whether it was found.
func (r *Registry) Find(id string) (Tool, bool) {
	for _, t := range r.Tools {
		if t.ID == id {
			return t, true
		}
	}
	return Tool{}, false
}

// FindModel returns a model within a tool.
func (r *Registry) FindModel(toolID, modelID string) (Tool, Model, bool) {
	t, ok := r.Find(toolID)
	if !ok {
		return Tool{}, Model{}, false
	}
	for _, m := range t.Models {
		if m.ID == modelID {
			return t, m, true
		}
	}
	return t, Model{}, false
}

// UpdateOverlayName is the rex-owned overlay the update agent writes next to
// tools.yaml. It merges between the built-ins and the user's file, so the user
// always wins.
const UpdateOverlayName = "tools.update.yaml"

// Load reads the built-in registry and merges the sibling tools.update.yaml
// and userPath (if non-empty; a missing file is skipped).
func Load(userPath string) (*Registry, error) {
	if userPath == "" {
		return LoadWithOverlay("", "")
	}
	return LoadWithOverlay(filepath.Join(filepath.Dir(userPath), UpdateOverlayName), userPath)
}

// LoadWithOverlay merges the built-ins, then updatePath, then userPath. An
// empty or missing path is skipped.
func LoadWithOverlay(updatePath, userPath string) (*Registry, error) {
	var built File
	if err := yaml.Unmarshal(BuiltinBytes(), &built); err != nil {
		return nil, fmt.Errorf("parse builtin registry: %w", err)
	}
	return loadWith(built.Tools, updatePath, userPath)
}

// loadWith is LoadWithOverlay over an explicit built-in tool list.
func loadWith(builtin []Tool, overlays ...string) (*Registry, error) {
	if err := validate(builtin); err != nil {
		return nil, fmt.Errorf("validate builtin registry: %w", err)
	}

	merged := builtin
	var warnings []string
	for _, path := range overlays {
		if path == "" {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("read user registry %s: %w", path, err)
		}
		var over File
		if err := yaml.Unmarshal(raw, &over); err != nil {
			return nil, fmt.Errorf("parse user registry %s: %w", path, err)
		}
		var w []string
		merged, w = merge(merged, over.Tools)
		warnings = append(warnings, w...)
	}
	if err := validate(merged); err != nil {
		return nil, fmt.Errorf("validate merged registry: %w", err)
	}
	return &Registry{Tools: merged, Warnings: warnings}, nil
}

// merge applies over to base. An overlay for a retired tool id with no base
// entry that fails validateTool is dropped and reported in warnings; any
// other invalid tool is left for validate to reject.
func merge(base, over []Tool) (tools []Tool, warnings []string) {
	// Index base by id.
	idx := make(map[string]int, len(base))
	out := make([]Tool, len(base))
	copy(out, base)
	for i, t := range out {
		idx[t.ID] = i
	}
	for _, u := range over {
		i, ok := idx[u.ID]
		if !ok {
			if retiredToolIDs[u.ID] {
				if err := validateTool(u); err != nil {
					warnings = append(warnings, fmt.Sprintf(
						"tool %s is no longer built in; define it fully in tools.yaml (docs/registry.md): %v", u.ID, err))
					continue
				}
			}
			out = append(out, u)
			idx[u.ID] = len(out) - 1
			continue
		}
		out[i] = mergeOne(out[i], u)
	}
	return out, warnings
}

func mergeOne(base, over Tool) Tool {
	merged := base
	if over.Name != "" {
		merged.Name = over.Name
	}
	if over.Category != "" {
		merged.Category = over.Category
	}
	if len(over.Command) > 0 {
		merged.Command = over.Command
	}
	if over.CWDStrategy != "" {
		merged.CWDStrategy = over.CWDStrategy
	}
	if over.Detect.Kind != "" {
		merged.Detect = over.Detect
	}
	if over.Icon != "" {
		merged.Icon = over.Icon
	}
	if over.Color != "" {
		merged.Color = over.Color
	}
	if over.TrustPrompt != nil {
		merged.TrustPrompt = over.TrustPrompt
	}
	if len(over.TrustArgs) > 0 {
		merged.TrustArgs = over.TrustArgs
		merged.TrustArgsGlobal = over.TrustArgsGlobal
	}
	if len(over.SkipPermissionsArgs) > 0 {
		merged.SkipPermissionsArgs = over.SkipPermissionsArgs
	}
	if len(over.SkillArgs) > 0 {
		merged.SkillArgs = over.SkillArgs
	}
	if over.Resume != nil {
		merged.Resume = over.Resume
	}
	if len(over.StatusEnv) > 0 {
		merged.StatusEnv = over.StatusEnv
	}
	if len(over.EnvPass) > 0 {
		// A union, so a user adding one name keeps the built-in auth names.
		merged.EnvPass = unionNames(base.EnvPass, over.EnvPass)
	}
	if over.ModelEffort != nil {
		merged.ModelEffort = over.ModelEffort
	}
	if over.ModelsCmd != nil {
		merged.ModelsCmd = over.ModelsCmd
	}
	if len(over.ModelArgTemplate) > 0 {
		merged.ModelArgTemplate = over.ModelArgTemplate
	}
	if len(over.PromptArgs) > 0 {
		merged.PromptArgs = over.PromptArgs
		merged.PromptPaste = nil
	}
	if over.PromptPaste != nil {
		merged.PromptPaste = over.PromptPaste
		merged.PromptArgs = nil
	}
	if over.LoginRegex != "" {
		merged.LoginRegex = over.LoginRegex
	}
	if over.InstallHint != "" {
		merged.InstallHint = over.InstallHint
	}
	// Models: extend by id rather than replace.
	if len(over.Models) > 0 {
		mi := make(map[string]int, len(merged.Models))
		for i, m := range merged.Models {
			mi[m.ID] = i
		}
		for _, m := range over.Models {
			if i, ok := mi[m.ID]; ok {
				merged.Models[i] = m
			} else {
				merged.Models = append(merged.Models, m)
				mi[m.ID] = len(merged.Models) - 1
			}
		}
	}
	return merged
}

func validate(tools []Tool) error {
	if len(tools) == 0 {
		return fmt.Errorf("no tools in registry")
	}
	seen := make(map[string]struct{}, len(tools))
	for _, t := range tools {
		if t.ID == "" {
			return fmt.Errorf("tool with empty id")
		}
		if _, dup := seen[t.ID]; dup {
			return fmt.Errorf("duplicate tool id %q", t.ID)
		}
		seen[t.ID] = struct{}{}
		if err := validateTool(t); err != nil {
			return err
		}
	}
	return nil
}

// validateTool checks one tool on its own (everything but id uniqueness).
func validateTool(t Tool) error {
	if t.ID == "" {
		return fmt.Errorf("tool with empty id")
	}
	if len(t.Models) == 0 {
		return fmt.Errorf("tool %q has no models", t.ID)
	}
	switch t.Detect.Kind {
	case "hooks":
		if t.Detect.Format == "" {
			return fmt.Errorf("tool %q: hooks detect needs format", t.ID)
		}
	case "heuristic":
		if t.Detect.PromptRegex == "" || t.Detect.IdleMs <= 0 {
			return fmt.Errorf("tool %q: heuristic detect needs prompt_regex and idle_ms", t.ID)
		}
		if t.Detect.DoneRegex != "" {
			if _, err := regexp.Compile("(?m)" + t.Detect.DoneRegex); err != nil {
				return fmt.Errorf("tool %q: done_regex compile failed: %w", t.ID, err)
			}
		}
		if t.Detect.BusyRegex != "" {
			if _, err := regexp.Compile("(?m)" + t.Detect.BusyRegex); err != nil {
				return fmt.Errorf("tool %q: busy_regex compile failed: %w", t.ID, err)
			}
		}
	default:
		return fmt.Errorf("tool %q: unknown detect.kind %q", t.ID, t.Detect.Kind)
	}
	switch t.Detect.Status {
	case "":
	case StatusOSC7501:
		if t.Detect.Kind != "heuristic" {
			return fmt.Errorf("tool %q: detect.status %q needs detect.kind heuristic", t.ID, t.Detect.Status)
		}
	default:
		return fmt.Errorf("tool %q: unknown detect.status %q", t.ID, t.Detect.Status)
	}
	if err := validateStatusEnv(t); err != nil {
		return err
	}
	if err := validateEnvPass(t); err != nil {
		return err
	}
	if err := validateModelsCmd(t.ID, t.ModelsCmd); err != nil {
		return err
	}
	if err := validateTemplates(t); err != nil {
		return err
	}
	if slices.Contains(t.TrustArgs, "") {
		return fmt.Errorf("tool %q: trust_args must not hold an empty argument", t.ID)
	}
	if len(t.TrustArgs) > 0 && !t.TrustArgsGlobal && !slices.ContainsFunc(t.TrustArgs, func(a string) bool {
		return strings.Contains(a, TrustArgsCWDList)
	}) {
		return fmt.Errorf("tool %q: trust_args must name the folder with %s (or set trust_args_global: true for a switch that covers the whole run)", t.ID, TrustArgsCWDList)
	}
	if t.TrustArgsGlobal && len(t.TrustArgs) == 0 {
		return fmt.Errorf("tool %q: trust_args_global needs trust_args", t.ID)
	}
	if slices.Contains(t.SkipPermissionsArgs, "") {
		return fmt.Errorf("tool %q: skip_permissions_args must not hold an empty argument", t.ID)
	}
	if len(t.SkillArgs) > 0 {
		if slices.Contains(t.SkillArgs, "") {
			return fmt.Errorf("tool %q: skill_args must not hold an empty argument", t.ID)
		}
		if !slices.ContainsFunc(t.SkillArgs, func(a string) bool {
			return strings.Contains(a, SkillArgsPluginDir)
		}) {
			return fmt.Errorf("tool %q: skill_args must name the plugin folder with %s", t.ID, SkillArgsPluginDir)
		}
	}
	if err := validateResume(t.ID, t.Resume); err != nil {
		return err
	}
	if tp := t.TrustPrompt; tp != nil {
		if tp.Shown == "" || tp.Selected == "" || tp.Move == "" || tp.Confirm == "" {
			return fmt.Errorf("tool %q: trust_prompt needs shown, selected, move and confirm", t.ID)
		}
		for _, re := range []string{tp.Shown, tp.Selected} {
			if _, err := regexp.Compile(re); err != nil {
				return fmt.Errorf("tool %q: trust_prompt regex compile failed: %w", t.ID, err)
			}
		}
	}
	return nil
}

var statusEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// validateStatusEnv checks status_env: only with detect.status, each entry
// NAME=value with a plain variable name.
func validateStatusEnv(t Tool) error {
	if len(t.StatusEnv) == 0 {
		return nil
	}
	if t.Detect.Status == "" {
		return fmt.Errorf("tool %q: status_env needs detect.status", t.ID)
	}
	for _, e := range t.StatusEnv {
		name, _, ok := strings.Cut(e, "=")
		if !ok || !statusEnvName.MatchString(name) {
			return fmt.Errorf("tool %q: status_env entry %q must be NAME=value", t.ID, e)
		}
	}
	return nil
}

// envPassPattern is a variable name with an optional trailing "*" for a
// prefix. The name part must be non-empty, so a bare "*" never matches.
var envPassPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\*?$`)

// ValidEnvPassName reports whether e is a valid env_pass entry: a variable
// name, optionally ending in "*" for a prefix, never "" or a bare "*". The
// env_passthrough setting uses the same rule.
func ValidEnvPassName(e string) bool { return envPassPattern.MatchString(e) }

// validateEnvPass checks env_pass: each entry is a plain variable name or a
// prefix pattern ending in "*", never "" or a bare "*".
func validateEnvPass(t Tool) error {
	for _, e := range t.EnvPass {
		if !ValidEnvPassName(e) {
			return fmt.Errorf("tool %q: env_pass entry %q must be a variable name, optionally ending in *", t.ID, e)
		}
	}
	return nil
}

// AllEnvPass returns the union of every tool's env_pass entries, sorted and
// without duplicates (nil for a nil or empty registry). The result is a fresh
// slice.
func AllEnvPass(r *Registry) []string {
	if r == nil {
		return nil
	}
	var all []string
	for _, t := range r.Tools {
		all = append(all, t.EnvPass...)
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// unionNames returns a new slice with the names of a, then the names of b
// that a does not hold, each once. Neither input is modified.
func unionNames(a, b []string) []string {
	out := make([]string, 0, len(a)+len(b))
	for _, n := range slices.Concat(a, b) {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}
