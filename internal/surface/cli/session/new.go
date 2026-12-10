package session

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tristanbietsch/rex/internal/catalog/settings"
	"github.com/tristanbietsch/rex/internal/features/skills"
	"github.com/tristanbietsch/rex/internal/surface/cli/core"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// newFlags holds rex new's flags. RunNew and ParseNewFlags both build them
// with newFlagSet, so the hook guard reads a command line the way rex new
// does.
type newFlags struct {
	fs                                          *flag.FlagSet
	socket                                      *core.SocketFlag
	out                                         *core.OutputFlags
	tool, model, effort, slug, cwd, fleet, name *string
	expire                                      *string
	skills                                      core.StringList
	trust, noAttach                             *bool
	wait                                        *time.Duration
}

func newFlagSet() *newFlags {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	f := &newFlags{fs: fs}
	f.socket = core.AddSocketFlag(fs)
	f.out = core.AddOutputFlags(fs, core.AllFormats)
	f.tool = fs.String("tool", "echo", "tool id")
	f.model = fs.String("model", "short", "model id within tool")
	f.effort = fs.String("effort", "", "reasoning effort")
	f.slug = fs.String("slug", "", "session slug (defaults to derived from prompt)")
	f.cwd = fs.String("cwd", "", "working directory for the agent (defaults to $PWD)")
	f.fleet = fs.String("fleet", "", "fleet name (optional; groups related sessions)")
	f.name = fs.String("name", "", "display name (optional; the slug is shown when empty)")
	f.expire = fs.String("expire", "", "mark done after this long settled and unchanged (e.g. 30m), or off; default expire_after_minutes for a fleet session")
	fs.Var(&f.skills, "skill", "skill `NAME` from ~/.config/rex/skills to load into this session (repeatable; see rex skills)")
	f.trust = fs.Bool("trust", false, "trust the working folder for this session only (answers the agent's trust dialog; only at a terminal; nothing is saved, see `rex trust` to save it)")
	f.noAttach = fs.Bool("no-attach", true, "(deprecated, no effect)")
	f.wait = fs.Duration("wait", 5*time.Second, "how long to wait for the daemon to confirm the spawn")
	return f
}

// ParseNewFlags reads rex new's arguments with rex new's own flag set and
// returns the -fleet, -trust and -expire they set, for the hook guard. Like RunNew
// it parses flags anywhere before `--`, a flag that takes a value takes the
// next argument even when it starts with "-", and the last of a repeated
// flag wins. It prints nothing and has no side effects. flag.ErrHelp means
// rex new would only print its help; any other error means rex new would
// refuse the arguments.
func ParseNewFlags(args []string) (fleet string, trust bool, expire string, err error) {
	f := newFlagSet()
	f.fs.SetOutput(io.Discard)
	f.fs.Usage = func() {}
	if i := slices.Index(args, "--"); i >= 0 {
		args = args[:i]
	}
	for len(args) > 0 {
		if err := f.fs.Parse(args); err != nil {
			return "", false, "", err
		}
		args = f.fs.Args()
		if len(args) > 0 {
			args = args[1:] // a positional; flags may follow it
		}
	}
	return *f.fleet, *f.trust, *f.expire, nil
}

// RunNew spawns a new agent session non-interactively.
func RunNew(args []string) error {
	f := newFlagSet()
	fs, socket, out := f.fs, f.socket, f.out
	tool, model, effort, slug, cwd, fleet, name := f.tool, f.model, f.effort, f.slug, f.cwd, f.fleet, f.name
	trust, wait := f.trust, f.wait
	rest, err := out.ParseText(fs, args, 0)
	if err != nil {
		return err
	}
	core.Out().WarnDeprecatedFlags(fs)
	skillNames := f.skills
	if *wait <= 0 {
		return core.NewExitError(core.ExitInvalidArgs, fmt.Sprintf("new: -wait %s: must be positive", *wait))
	}

	*name, err = checkNewExtras(*name, skillNames)
	if err != nil {
		return err
	}
	var expireS int64 // 0: the daemon's default
	if *f.expire != "" {
		d, err := parseExpire("new", *f.expire)
		if err != nil {
			return err
		}
		expireS = int64(d / time.Second)
		if d == 0 {
			expireS = -1 // off, even in a fleet with a default
		}
	}

	absCwd, err := resolveNewCwd(*cwd)
	if err != nil {
		return err
	}
	*cwd = absCwd
	if err := checkNewTrust(*trust, absCwd); err != nil {
		return err
	}

	// Prompt = positional args joined, or stdin if not a TTY
	prompt := strings.Join(rest, " ")
	if prompt == "" {
		var err error
		if prompt, err = promptFromStdin(os.Stdin); err != nil {
			return core.NewExitError(core.ExitGeneric, err.Error())
		}
	}

	// An explicit -slug is sent as-is (the daemon rejects one already in
	// use); a derived one is made unique against the snapshot below.
	derived := *slug == ""
	if derived {
		switch {
		case prompt != "":
			*slug = deriveSlug(prompt)
		case *name != "":
			*slug = deriveSlug(*name)
		}
		if *slug == "" {
			*slug = "session"
		}
	} else if err := protocol.ValidateSlug(*slug); err != nil {
		return core.NewExitError(core.ExitInvalidArgs, "new: "+err.Error())
	}

	c, err := socket.Dial()
	if err != nil {
		return err
	}
	defer c.Close()
	snap, err := c.Hello("rex-cli")
	if err != nil {
		return core.HelloFailed(err)
	}
	if derived {
		*slug = uniqueSlug(*slug, snap.Sessions)
	}

	req := protocol.NewSession{
		ToolID: *tool, ModelID: *model, Effort: *effort,
		Slug: *slug, Title: prompt, CWD: *cwd, InitialPrompt: prompt,
		Fleet: *fleet, Name: *name, Skills: skillNames, TrustFolder: *trust,
		ExpireAfterS: expireS,
	}
	// Start the agent at this terminal's size when there is one, so `rex
	// attach` from it needs no first resize (0, 0 lets the daemon choose).
	req.Cols, req.Rows = core.StdoutSize()
	if err := c.NewSession(req); err != nil {
		return core.NewExitError(core.ExitGeneric, err.Error())
	}

	// Wait for SessionAdded to surface the new id.
	if err := c.SetReadDeadline(time.Now().Add(*wait)); err != nil {
		return core.NewExitError(core.ExitGeneric, err.Error())
	}
	for {
		env, err := c.NextEvent()
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return core.Errorf(core.ExitGeneric, "rex ls",
				"new: daemon did not confirm the spawn within %s; check `rex ls`", *wait)
		}
		if err != nil {
			return core.NewExitError(core.ExitGeneric, err.Error())
		}
		switch env.Type {
		case protocol.EventSessionAdded:
			var sum protocol.SessionSummary
			if err := json.Unmarshal(env.Data, &sum); err != nil {
				return core.NewExitError(core.ExitGeneric, err.Error())
			}
			// SessionAdded goes to every client: another spawn racing this
			// one is not ours. Slugs are unique, so ours carries req.Slug.
			if sum.Slug != req.Slug {
				continue
			}
			err := emitNew(sum)
			if msg := ignoredByDaemon(req, sum); msg != "" {
				core.Out().Warn(msg)
			}
			return err
		case protocol.EventError:
			var ee protocol.ErrorEvent
			_ = json.Unmarshal(env.Data, &ee)
			slog.Debug("cli: new rejected", "slug", *slug, "code", ee.Code, "message", ee.Message)
			return core.NewExitError(exitForCode(ee.Code), "spawn failed: "+ee.Message)
		}
	}
}

// checkNewExtras validates -name and -skill before anything is sent, and
// returns the normalized name. -skill needs the spawn_skills feature (checked
// here so a switched-off feature answers before the daemon is dialed).
func checkNewExtras(name string, skillNames []string) (string, error) {
	norm, err := protocol.NormalizeSessionName(name)
	if err != nil {
		return "", core.NewExitError(core.ExitInvalidArgs, "new: -name: "+err.Error())
	}
	if name != "" && norm == "" {
		return "", core.NewExitError(core.ExitInvalidArgs, "new: -name: no displayable text")
	}
	if len(skillNames) == 0 {
		return norm, nil
	}
	if err := core.RequireFeature("spawn_skills"); err != nil {
		return "", err
	}
	if err := skills.ValidateNames(skillNames); err != nil {
		return "", core.NewExitError(core.ExitInvalidArgs, "new: -skill: "+err.Error())
	}
	return norm, nil
}

// checkNewTrust refuses -trust, before anything is sent, for a folder the
// daemon would refuse (home, an ancestor of home, a filesystem root; exit
// 5), then unless a person runs rex new at a terminal (exit 6): -trust
// answers the agent's trust question and, with skip_permissions, starts it
// without permission prompts, so an agent must not pass it from a tool call.
func checkNewTrust(trust bool, cwd string) error {
	if !trust {
		return nil
	}
	if _, err := settings.TrustDir(cwd); err != nil {
		return core.Errorf(core.ExitInvalidArgs, "rex new -cwd <project folder> -trust", "new: -trust: %w", err)
	}
	return core.RequireTerminal("new -trust", "rex new -trust -cwd "+cwd+" ...")
}

// ignoredByDaemon says what an older rex-daemon silently dropped: it
// predates the name and skills fields and echoes neither in SessionAdded.
func ignoredByDaemon(req protocol.NewSession, sum protocol.SessionSummary) string {
	var what []string
	if req.Name != "" && sum.Name == "" {
		what = append(what, "the name")
	}
	if len(req.Skills) > 0 && len(sum.Skills) == 0 {
		what = append(what, "skills")
	}
	if len(what) == 0 {
		return ""
	}
	return "this rex-daemon ignored " + strings.Join(what, " and ") + "; run `rex daemon restart`"
}

// promptFromStdin reads the prompt from in unless in is a terminal. A closed
// or missing stdin has no prompt.
func promptFromStdin(in *os.File) (string, error) {
	if in == nil || core.IsTerminal(in) {
		return "", nil
	}
	b, err := io.ReadAll(in)
	if errors.Is(err, os.ErrClosed) || errors.Is(err, syscall.EBADF) {
		return "", nil
	}
	return string(b), err
}

// resolveNewCwd turns -cwd into the absolute path the daemon requires: empty
// is the working directory, anything else is made absolute here, not against
// the daemon's own working directory. It must exist and be a folder.
func resolveNewCwd(cwd string) (string, error) {
	if cwd == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", core.NewExitError(core.ExitGeneric, err.Error())
		}
		return wd, nil
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return "", core.NewExitError(core.ExitInvalidArgs, "new: -cwd "+cwd+": "+err.Error())
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return "", core.NewExitError(core.ExitInvalidArgs, "new: -cwd "+cwd+": "+err.Error())
	}
	if !fi.IsDir() {
		return "", core.NewExitError(core.ExitInvalidArgs, "new: -cwd "+cwd+" is not a folder")
	}
	return abs, nil
}

// uniqueSlug returns base, or base-2, base-3, … — the first not already
// used by a session in the snapshot.
func uniqueSlug(base string, sessions []protocol.SessionSummary) string {
	taken := make(map[string]struct{}, len(sessions))
	for _, s := range sessions {
		taken[s.Slug] = struct{}{}
	}
	if _, ok := taken[base]; !ok {
		return base
	}
	for n := 2; ; n++ {
		c := base + "-" + strconv.Itoa(n)
		if _, ok := taken[c]; !ok {
			return c
		}
	}
}

func deriveSlug(prompt string) string {
	s := prompt
	if len(s) > 32 {
		s = s[:32]
	}
	s = strings.ToLower(s)
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.TrimRight(b.String(), "-")
}

// newData is the `-o json` payload of rex new.
type newData struct {
	actionData
	Tool   string `json:"tool"`
	Model  string `json:"model"`
	Effort string `json:"effort"`
	CWD    string `json:"cwd"`
}

// emitNew reports the started session: `7d4f\tfix-auth` in txt (scripts and
// e2e read it), a ✓ line in text, and an ok line in agent mode.
func emitNew(s protocol.SessionSummary) error {
	p := core.Out()
	what := s.ToolID + " " + s.ModelID
	if s.Effort != "" {
		what += " · " + s.Effort
	}
	text := "started " + s.ShortID + " " + s.Slug + " · " + what + " · " + displayPath(s.CWD)
	line := core.Line{Tone: core.ToneOK, Glyph: p.Glyphs.OK, Text: text, Txt: s.ShortID + "\t" + s.Slug}
	fields := sessionFields(s, core.Field{Key: "tool", Val: s.ToolID}, core.Field{Key: "model", Val: s.ModelID},
		core.Field{Key: "effort", Val: s.Effort})
	return p.Emit(core.Result{
		Cmd:  "new",
		Data: newData{refOf(s), s.ToolID, s.ModelID, s.Effort, s.CWD},
		View: append(core.ActionView(line, fields...), core.Hint{Cmd: "rex attach " + s.ShortID}),
	})
}

// displayPath shortens a path under the home folder to ~/….
func displayPath(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if rel, err := filepath.Rel(home, path); err == nil && !strings.HasPrefix(rel, "..") {
		if rel == "." {
			return "~"
		}
		return "~/" + filepath.ToSlash(rel)
	}
	return path
}
