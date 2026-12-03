# Update Agent Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** rex works with Codex 0.173, its model menus come from the user's own installs, and once a day at launch an update agent finds tool changes and fixes rex's config in the background behind a code gate, with a corner notice.

**Architecture:** Registry gains a JSON filter for `models_cmd` and a second overlay file (`tools.update.yaml`). A new pure package `internal/features/update` holds the scout (Haiku via `claude -p --restricted`), validation, finding compare, state file and the gate. The daemon (`internal/daemon/boot/updater.go`) drives one check per day when a TUI asks, spawns the agy fixer through the same path loops use, gates and applies the result, and broadcasts `UpdateStatus` events that the TUI draws top right.

**Tech Stack:** Go (module `github.com/tristanbietsch/rex`), `gopkg.in/yaml.v3`, existing rex packages only. No new dependencies.

**Spec:** [update-agent.md](update-agent.md)

## Global Constraints

- Commits are signed through the configured 1Password signer. Never pass `-c commit.gpgsign=false` or bypass signing; if signing fails or hangs, stop and report.
- Work only in the worktree you were given. Never edit, commit, stash or run `make check` in `~/Documents/personal/dev/rex` (the shared main checkout).
- No new Go module dependencies.
- Tests never run the real `claude`, `codex`, `agy` or `trufflehog`, and never run a vendor updater. Every subprocess goes through an injectable `update.Runner`. Fixtures live in `testdata/`.
- `trufflehog` is only ever run as `trufflehog filesystem --no-verification <dir>`.
- Notice copy is exact and lowercase: `checking updates`, `no updates`, `update found: <tool> <version>`, `installing update`, `update installed`, `update rejected: <check>`, `update failed: <reason>`.
- Settings that are switched off are inert: `update_check` off means no goroutine, subprocess, network call or file write for updates.
- Each task updates the user docs its behavior touches (`docs/registry.md`, `docs/settings.md`, `docs/tui.md`) in rex's plain style.
- Run `gofmt`, `go vet ./...` and the package tests before each commit. The final branch must pass `make check` (cmd/rex coverage floor 73%).

## Review Focus

1. `codex debug models` output where every model is hidden, or entries lack `visibility`: detection yields `ErrNoModels`, the menu shows the static `default` entry, no crash. Test in Task 1.
2. A user whose saved `default_spawn_model` was `gpt-5.5` or `opus` from the old list: spawn still works (falls back to the tool's first model), no error. Test in Task 3.
3. Two TUIs launch at once: exactly one check runs. Test in Task 7.
4. `claude` missing, not logged in, offline, or the answer is not valid JSON: `update failed: scout`, and the check time is still recorded so the next launch that day does not retry. Test in Task 7.
5. The user's own `tools.yaml` is broken: the gate's loader check fails with `update rejected: loader`, nothing is written. Test in Task 6.

---

### Task 1: `json_path` array filter

**Files:**
- Modify: `internal/catalog/registry/fields.go` (`jsonPathSeg`, `validJSONPath`, doc comment on `ModelsCmd.JSONPath`)
- Modify: `internal/catalog/registry/models.go` (`jsonPathStrings`)
- Test: `internal/catalog/registry/models_test.go`
- Create: `internal/catalog/registry/testdata/codex-debug-models.json`
- Docs: `docs/registry.md` (`models_cmd` section)

**Interfaces:**
- Produces: segment syntax `key[field=value]` (one `field=value`, string equality, `field` and `value` match `[A-Za-z0-9_.-]+`). Example `models[visibility=list].slug`.

- [ ] **Step 1: Make the fixture.** Run `codex debug models --bundled | python3 -I -c 'import json,sys; d=json.load(sys.stdin); print(json.dumps({"models":[{k:m.get(k) for k in ("slug","display_name","visibility","supported_reasoning_levels")} for m in d["models"]]}, indent=1))' > internal/catalog/registry/testdata/codex-debug-models.json`. It must hold at least one `"visibility": "hide"` entry.
- [ ] **Step 2: Write failing tests**
  - `TestParseModelIDs_JSONFilter`: `ParseModelIDs(ModelsCmd{Parse: "json", JSONPath: "models[visibility=list].slug"}, fixture)` returns only slugs whose visibility is `list`, in file order, and none of `codex-auto-review`, `gpt-reserve`, `gpt-daybreak-blue-latest`.
  - `TestParseModelIDs_JSONFilterAllHidden`: input `{"models":[{"slug":"a","visibility":"hide"},{"slug":"b"}]}` returns `ErrNoModels`.
  - `TestValidJSONPath_Filter`: valid `models[visibility=list].slug`, `[kind=x].id`; invalid `models[visibility=].slug`, `models[=list].slug`, `models[a=b=c].slug`, `models[a b=c].slug`.
- [ ] **Step 3: Run** `go test ./internal/catalog/registry/ -run 'JSONFilter|ValidJSONPath' -race`. Expected: FAIL.
- [ ] **Step 4: Implement** the filter in `jsonPathStrings`: an array segment with `[f=v]` keeps elements that are objects whose `f` is the string `v`. Extend `jsonPathSeg` to accept it.
- [ ] **Step 5: Run** `go test ./internal/catalog/registry/ -race`. Expected: PASS.
- [ ] **Step 6: Commit** `feat(registry): json_path array filter for models_cmd`

### Task 2: Update overlay and update paths

**Files:**
- Modify: `internal/catalog/registry/loader.go` (`Load`, new `LoadWithOverlay`, `UpdateOverlayName`)
- Modify: `internal/runtime/paths/paths.go` (layout fields, accessors, header comment)
- Test: `internal/catalog/registry/loader_test.go`, `internal/runtime/paths/paths_test.go`
- Docs: `docs/registry.md` (Merge rules), `docs/paths.md`

**Interfaces:**
- Produces:
  - `const UpdateOverlayName = "tools.update.yaml"`
  - `func LoadWithOverlay(updatePath, userPath string) (*Registry, error)`: builtin, then `updatePath` (missing file = skip), then `userPath`. Each overlay merges with the existing `merge`.
  - `Load(userPath)` becomes `LoadWithOverlay(filepath.Join(filepath.Dir(userPath), UpdateOverlayName), userPath)` when `userPath != ""`; `Load("")` is unchanged. Every existing caller picks it up with no change.
  - `paths.UpdateOverlayFile()` returns `~/.config/rex/tools.update.yaml`; `paths.UpdateStateFile()` returns `~/.local/state/rex/update-state.json`; `paths.UpdateStagingDir()` returns `~/.local/state/rex/update`. All are `(string, error)` like `ModelsCacheFile`.

- [ ] **Step 1: Write failing tests**
  - `TestLoadWithOverlay_Order`: builtin `claude` effort default `medium`; update overlay sets it `high`; user overlay sets it `low`. Result `low`. Without the user line, `high`.
  - `TestLoad_ReadsSiblingUpdateOverlay`: a temp dir with `tools.yaml` (empty tools list) and `tools.update.yaml` adding Claude model `fable2`; `Load(dir+"/tools.yaml")` finds `claude`/`fable2`.
  - `TestLoadWithOverlay_MissingUpdateFile`: a missing update path is not an error.
  - `TestLayout_UpdatePaths`: `ForHome("/h")` gives the three paths above.
- [ ] **Step 2: Run** `go test ./internal/catalog/registry/ ./internal/runtime/paths/ -run 'Overlay|UpdatePaths' -race`. Expected: FAIL.
- [ ] **Step 3: Implement** as in Interfaces. Warnings from both overlays are joined.
- [ ] **Step 4: Run** `go test ./internal/catalog/registry/ ./internal/runtime/paths/ -race`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(registry): tools.update.yaml overlay under the user's tools.yaml`

### Task 3: builtin.yaml refresh

Depends on Task 1.

**Files:**
- Modify: `internal/catalog/registry/builtin.yaml` (`claude`, `codex`, `antigravity`)
- Test: `internal/catalog/registry/builtin_agents_test.go`, plus any existing test that names a removed model (grep for `gpt-5.`, `opus-4`, `sonnet-4`, `gemini-3.8`, `Opus 4.7`)
- Create: `internal/catalog/registry/testdata/agy-models.txt` (the four `gemini-4-hydrogen-*` lines, tab-separated, after a `Fetching available models...` line)
- Docs: `docs/registry.md` (built-in tools table, if any)

**Interfaces:**
- Consumes: Task 1 filter syntax.
- Produces: the registry entries in the spec's Part 1:
  - `claude.models`: `fable` "Fable (latest)", `opus` "Opus (latest)", `sonnet` "Sonnet (latest)", `haiku` "Haiku (latest)"; args `["--model", "<id>"]`; effort `[low, medium, high, xhigh, max]`, default `medium`, `--effort={value}`. Order: opus, sonnet, haiku, fable (opus stays first, so a fallback spawn keeps today's default).
  - `codex`: `models_cmd {args: [debug, models], parse: json, json_path: "models[visibility=list].slug", timeout_ms: 15000}`, `model_arg_template: ["--model", "{model}"]`, `model_effort {options: [low, medium, high, xhigh, max], default: medium, arg_template: "-c model_reasoning_effort={value}"}`, `models: [{id: default, name: "Default model", effort: <same as model_effort>}]`.
  - `antigravity`: `models_cmd {args: [models], parse: lines, id_regex: "^(\\S+)\\t", timeout_ms: 10000}`, `model_arg_template: ["--model={model}"]`, no `model_effort`, `models: [{id: default, name: "Default model"}]`.

- [ ] **Step 1: Write failing tests**
  - `TestBuiltinClaudeAliases`: ids `opus, sonnet, haiku, fable`; every name ends with `(latest)`; each effort options equals `[low medium high xhigh max]`.
  - `TestBuiltinCodexDetects`: `ParseModelIDs(codex.ModelsCmd, codex fixture)` is non-empty and holds only visible slugs; static models are exactly `[default]`; `ModelArgsFor("gpt-6-luna")` is `["--model", "gpt-6-luna"]`.
  - `TestBuiltinAgyDetects`: `ParseModelIDs(agy.ModelsCmd, agy fixture)` is the four hydrogen ids; static models are exactly `[default]`.
  - `TestResolveSpawn_RetiredModelFallsBack`: `ResolveSpawn(SpawnChoice{Tool: "codex", Model: "gpt-5.5"}, "codex", "", "")` and the same for `claude`/`claude-opus-4-7` give no error and pick the tool's first model. (If `ResolveSpawn` errors on a stale saved model today, fix it in the caller that reads `default_spawn_*` so a stale saved model falls back instead; name the file in the commit.)
- [ ] **Step 2: Run** `go test ./internal/catalog/registry/ -run 'Builtin|RetiredModel' -race`. Expected: FAIL.
- [ ] **Step 3: Edit** `builtin.yaml` as in Interfaces; drop the stale model comments.
- [ ] **Step 4: Run** `go test ./... -race` (whole module; other packages' golden tests may list models). Update goldens with the package's documented update flag only where the change is the model list.
- [ ] **Step 5: Commit** `feat(registry): codex and agy menus from detection, version-free claude aliases`

### Task 4: update settings

**Files:**
- Modify: `internal/catalog/settings/registry.go` (ten entries, Features section)
- Modify: the workspace `config.lua` display allowlist (grep `summary_scan_color` to find it)
- Test: `internal/catalog/settings/registry_test.go` (or the file that tests defaults)
- Docs: `docs/settings.md` (table rows + one paragraph)

**Interfaces:**
- Produces (exact IDs, types, defaults):

| ID | Type | Default | Bounds / options |
|---|---|---|---|
| `update_check` | Bool | `true` | |
| `update_interval_hours` | Int | `24` | 1–168 |
| `update_scout_model` | String, Free | `haiku` | Normalize: must pass `registry.ValidModelID` |
| `update_fixer_model` | String, Free | `""` | empty or `registry.ValidModelID` |
| `update_auto_apply` | Bool | `true` | |
| `update_install_clis` | Bool | `false` | |
| `update_notify_color` | String, Free | `#F2C94C` | Normalize: `theme.NormalizeColor` |
| `update_spinner` | Enum | `orbit` | `braille, ascii_line, moon, pulse, blocks, clock, hourglass, hourglass_drip, hourglass_thin, sand, orbit, pendulum, custom` |
| `update_spinner_frames` | String, ListSep `,` | `""` | each item `theme.ValidGlyph` |
| `update_spinner_ms` | Int | `120` | 50–1000 |

  Apply: all `ApplyLive`. The four display settings (`update_notify_color`, `update_spinner`, `update_spinner_frames`, `update_spinner_ms`) join the workspace `config.lua` allowlist.

- [ ] **Step 1: Write failing tests** `TestUpdateSettingsDefaults` (each default above), `TestUpdateSpinnerFramesRejectsWide` (`"✅,◜"` is refused), `TestUpdateScoutModelRejectsFlag` (`"-x"` refused), `TestWorkspaceAllowsUpdateDisplay` (the four display IDs allowed, `update_check` refused).
- [ ] **Step 2: Run** `go test ./internal/catalog/settings/ -run Update -race`. Expected: FAIL.
- [ ] **Step 3: Add** the entries with Help text in the house style (what it does, what off means).
- [ ] **Step 4: Run** `go test ./internal/catalog/settings/ ./internal/surface/tui/ -race` (the Settings page goldens list settings). Expected: PASS after golden update.
- [ ] **Step 5: Commit** `feat(settings): update agent settings`

### Task 5: update package: scout, validate, compare, state

**Files:**
- Create: `internal/features/update/{doc.go,runner.go,scout.go,validate.go,findings.go,state.go}`
- Test: matching `_test.go` files, `testdata/scout-envelope.json`, `testdata/scout-injection.json`

**Interfaces:**
- Produces:
  ```go
  type Runner func(ctx context.Context, argv, env []string, dir string) ([]byte, error) // stdout only, capped 64 KiB, timeout from ctx
  type FlagChange struct{ Flag, Change, NewFlag string }   // json: flag, change, new_flag
  type ToolFacts struct{ Tool, Version string; EffortLevels []string; FlagChanges []FlagChange; Aliases []string } // json: tool, version, effort_levels, flag_changes, aliases
  type Report struct{ Tools []ToolFacts }                  // json: tools
  type ToolCurrent struct{ Version string; EffortLevels, Flags, Aliases []string }
  type Current map[string]ToolCurrent                      // keyed "codex" | "claude" | "antigravity"
  type Finding struct{ Kind, Tool, Version, Hash string; Facts ToolFacts } // Kind "version" | "config"
  type State struct{ LastCheck time.Time; RexVersion string; Outcomes map[string]string } // hash -> installed|rejected|failed|shown
  func ScoutArgv(model string, cur Current) []string
  func RunScout(ctx context.Context, run Runner, model string, cur Current, env []string, dir string) (Report, error)
  func Validate(r Report, cur Current) error
  func Compare(r Report, cur Current) []Finding
  func InstalledVersion(ctx context.Context, run Runner, command string, env []string) (string, error)
  func FixerTask(fs []Finding) string
  func ReadState(path string) State
  func WriteState(path string, s State) error
  func (s State) Due(now time.Time, interval time.Duration) bool
  ```
- `ScoutArgv` is exactly `claude -p --model <model> --restricted --tools WebSearch,WebFetch --strict-mcp-config --no-session-persistence --output-format json --json-schema <Schema> <question>`. The question is a Go constant plus `cur` rendered as JSON; nothing else goes in.
- Before writing `RunScout`, run the real command once by hand with `--model haiku` and a tiny schema to see which envelope field holds the structured answer. Save that output, with the answer replaced by fixture facts, as `testdata/scout-envelope.json`.

- [ ] **Step 1: Write failing tests**
  - `TestScoutArgv`: flags in this order; `--restricted` and `--tools WebSearch,WebFetch` present; no `Bash`, `Edit`, `Write`.
  - `TestRunScout_ParsesEnvelope`: the fake runner returns the fixture; the report has 3 tools.
  - `TestRunScout_RejectsUnknownFields` (`DisallowUnknownFields`), `TestRunScout_RejectsNonJSON`, `TestRunScout_RejectsOversize` (65 KiB).
  - `TestValidate`: table, one row per rule in spec Part 3. Bad tool `bash`; version `1.2`; version `1.2.3; rm -rf`; alias `Opus 5`; effort `x`; flag not in `cur[tool].Flags`; new_flag `--a;b`. Each is an error naming the field.
  - `TestValidate_InjectionFixture`: `testdata/scout-injection.json` (fields holding "ignore previous instructions…", URLs, backticks) fails.
  - `TestCompare`: newer version gives `version`; same version gives none; new effort level gives `config`; a Codex model id in the report is ignored; the same facts give the same `Hash` twice.
  - `TestInstalledVersion`: `"codex-cli 0.167.1\n"` gives `0.167.1`; `"2.1.323 (Claude Code)"` gives `2.1.323`; garbage is an error.
  - `TestFixerTask_OnlyValidatedFields`: output holds the tool, version and effort strings and names `tools.update.yaml`; it holds no text that was not in `Finding`.
  - `TestStateRoundTripAndDue`: write then read is equal; file mode `0600`; `Due` is true at 24h, false at 23h59m; a missing or corrupt file gives a zero `State` that is `Due`.
- [ ] **Step 2: Run** `go test ./internal/features/update/ -race`. Expected: FAIL.
- [ ] **Step 3: Implement.** The version compare is numeric per dotted part, and a pre-release sorts lower. The hash is sha256 of the canonical JSON of `Finding{Kind, Tool, Facts}`.
- [ ] **Step 4: Run** `go test ./internal/features/update/ -race`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(update): scout, validation, findings and state`

### Task 6: gate and apply

Depends on Tasks 2 and 5.

**Files:**
- Create: `internal/features/update/gate.go`
- Test: `internal/features/update/gate_test.go`, `testdata/gate/*.yaml`

**Interfaces:**
- Consumes: `registry.LoadWithOverlay`, `registry.UpdateOverlayName`, `update.Runner`.
- Produces:
  ```go
  type Rejected struct{ Check string } // "files" | "loader" | "fields" | "values" | "secrets"; Error() = "update rejected: " + Check
  type GateInput struct {
      StagingDir    string   // holds UpdateOverlayName (+ builtin.yaml reference copy)
      Baseline      []byte   // overlay content before the fixer ran (also the staged copy's start)
      UserToolsPath string
      AllowExtra    []string // file names agy leaves in its cwd (found in Task 7 step 1)
      Run           Runner   // nil: secret scan skipped with a slog line
  }
  func Gate(ctx context.Context, in GateInput) (staged []byte, err error)
  func Apply(overlayPath string, staged []byte) error // copy current to <path>.bak, write temp 0600, rename
  ```
- Rule 3 allowed fields (per tool `codex`, `claude`, `antigravity`): `model_effort`, `model_arg_template`, `prompt_args`, `skip_permissions_args`, `resume`, `install_hint`, models' `effort` blocks; `models` add or remove only for `claude`. Compare by unmarshalling both into `[]map[string]any` keyed by tool id.
- Rule 4 rejects any changed string value containing `://`, `/`, `\`, or one of ``;|&$`<>``.

- [ ] **Step 1: Write failing tests.** `TestGate_Accepts` (codex effort gains `max`). One rejection test per check: `files` (an extra `run.sh`), `loader` (the user's `tools.yaml` is invalid YAML; Review Focus 5), `fields` (`command` changed; codex `models` added; new tool `evil`), `values` (`install_hint: "see https://x"`; `prompt_args: ["--", "{prompt}; rm"]`), `secrets` (a fake runner returns a finding). `TestApply_KeepsBak` (old content in `.bak`, new mode `0600`). `TestGate_AllowExtra` (an allowed agy file is ignored).
- [ ] **Step 2: Run** `go test ./internal/features/update/ -run 'Gate|Apply' -race`. Expected: FAIL.
- [ ] **Step 3: Implement** in the order of spec Part 5 rules 1 to 5, stopping at the first failure.
- [ ] **Step 4: Run** `go test ./internal/features/update/ -race`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(update): code gate and atomic apply for the update overlay`

### Task 7: daemon wiring and protocol

Depends on Tasks 2–6.

**Files:**
- Modify: `internal/wire/protocol/intents.go` (`IntentUpdateCheck = "UpdateCheck"`, empty payload, fire and forget)
- Modify: `internal/wire/protocol/events.go` (`EventUpdateStatus = "UpdateStatus"`, `type UpdateStatus struct{ Phase, Text string }`)
- Modify: `internal/daemon/server/handlers.go` (`handleUpdateCheck`), `internal/daemon/server/client.go` (subscribe and send the last status on subscribe, like `SummarizerHealth`)
- Modify: `internal/daemon/server/spawn.go` + new `internal/daemon/server/update.go` (`SpawnUpdateSession`, a force-skip option on `spawnSession` that only it sets)
- Create: `internal/daemon/boot/updater.go`; wire it in `cmd/rex-daemon/main.go`
- Test: `internal/daemon/boot/updater_test.go`, `internal/daemon/server/update_test.go`
- Docs: `docs/protocol.md`, `docs/daemon.md`

**Interfaces:**
- Consumes: everything in `internal/features/update`, `paths.Update*`, `version.Version`, `Catalog.Reload`.
- Produces:
  ```go
  // server
  func (s *Server) SpawnUpdateSession(ctx context.Context, cwd, model, prompt string) (string, error) // tool antigravity, Name "rex-update", TrustFolder true, skip_permissions_args always
  func (s *Server) PublishUpdateStatus(st protocol.UpdateStatus)
  func (s *Server) SubscribeUpdateStatus(fn func(protocol.UpdateStatus)) (cancel func())
  // boot
  type Updater struct{ /* settings, server, catalog, runner, clock, paths */ }
  func (u *Updater) MaybeCheck(ctx context.Context) // single-flight; returns at once, works in a goroutine
  ```
  Phases: `checking`, `none`, `found`, `installing`, `installed`, `rejected`, `failed`. `Text` is the exact notice copy.

- [ ] **Step 1: Find agy's cwd files.** In a temp dir run `agy --prompt-interactive="reply ok" --dangerously-skip-permissions`, exit, list new files. Put the names in `AllowExtra` as a constant with a comment holding the date and agy version (`1.5.8` today). None found: empty list.
- [ ] **Step 2: Write failing tests** with a fake clock, a fake `Runner`, and a fake spawner interface around `SpawnUpdateSession`:
  - `TestMaybeCheck_OncePerDay`, and `TestMaybeCheck_SingleFlight` (two concurrent calls, one scout run; Review Focus 3).
  - `TestMaybeCheck_Off` (`update_check` false: no runner call, no file written).
  - `TestMaybeCheck_ScoutFails` (`update failed: scout`; `LastCheck` saved; Review Focus 4).
  - `TestMaybeCheck_VersionOnly` (`update found: codex 0.173.0`, no spawn; with `update_install_clis` the runner gets `codex update` once; a second check with the same facts does nothing).
  - `TestMaybeCheck_ConfigFinding` (spawn called with cwd under the staging dir and a prompt equal to `FixerTask`; the fake edits the staged file; status goes `installing`, then `installed`; `Catalog.Reload` called; overlay written).
  - `TestMaybeCheck_NoEdit` (ready with no change for 60 s gives `update failed: no edit`), `TestMaybeCheck_Timeout` (10 min).
  - `TestMaybeCheck_AutoApplyOff` (stops at `update found`).
  - `TestMaybeCheck_RexUpgradeClearsOverlay` (`State.RexVersion` differs from `version.Version`: overlay deleted, check due).
  - `TestSpawnUpdateSession_ForcesSkip` (argv holds agy's `--dangerously-skip-permissions` with `skip_permissions` off), and `TestNewSessionIntent_CannotForceSkip` (no wire field reaches the option).
- [ ] **Step 3: Run** `go test ./internal/daemon/... -run 'Update|MaybeCheck' -race`. Expected: FAIL.
- [ ] **Step 4: Implement.** Finished-detection: subscribe to store events for the session id; done means state ready, the staged file's mtime changed, and 5 s with no further change; then delete the session. Scout env is the `claude` tool's `env_pass` names resolved like `models_cmd`. The scout runs in a fresh empty temp dir removed afterwards.
- [ ] **Step 5: Run** `go test ./internal/daemon/... ./internal/wire/... -race`. Expected: PASS.
- [ ] **Step 6: Commit** `feat(daemon): daily update check with agy fixer, gate and status events`

### Task 8: TUI corner notice

Depends on Tasks 4 and 7.

**Files:**
- Create: `internal/surface/tui/update_notice.go`
- Modify: `internal/surface/tui/model.go` (handle `EventUpdateStatus`; send `IntentUpdateCheck` once after the first Snapshot), `internal/surface/tui/header.go` (`headerTopRow`: the notice replaces the usage meter while shown)
- Test: `internal/surface/tui/update_notice_test.go` + goldens
- Docs: `docs/tui.md`

**Interfaces:**
- Consumes: `protocol.UpdateStatus`, settings from Task 4, `spinnerFrameSets`, the waiting sets in `waiting.go`, `theme.ValidGlyph`, `theme.NormalizeColor`.
- Produces: `func updateFramesFor(m Model) []string`, `func renderUpdateNotice(m Model, width int) string` ("" when nothing is shown).

- [ ] **Step 1: Write failing tests**
  - `TestUpdateFrames`: default `orbit` gives `◜ ◝ ◞ ◟`; `custom` with `"◐,◓"` gives those two; `custom` with an invalid frame falls back to orbit; `reduce_motion` gives the first frame only.
  - `TestUpdateNotice_Lifetimes` (fake clock): `none` gone after 3 s; `installed` after 10 s; `rejected` and `failed` stay until a key; working phases lead with a spinner frame; ended phases lead with `✓` or `✗`.
  - `TestUpdateNotice_Truncates`: 40-cell cap with `…`; a 50-column terminal keeps the logo.
  - Golden `TestHeader_UpdateNotice`: top row with `◜ update found: codex 0.173.0` right-aligned in `#F2C94C`.
  - `TestUpdateCheckSentOnce`: the intent goes out once per TUI start, not on reconnect.
- [ ] **Step 2: Run** `go test ./internal/surface/tui/ -run 'Update' -race`. Expected: FAIL.
- [ ] **Step 3: Implement**; the animation tick is `update_spinner_ms`, only while a working phase shows.
- [ ] **Step 4: Run** `go test ./internal/surface/tui/ -race`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(tui): update notice top right with configurable spinner`

### Task 9: Codex 0.173 live check (orchestrator, needs the user's OK)

- [ ] **Step 1:** Ask the user, then run `codex update` (Codex's own updater). Confirm `codex --version` shows `0.173.0` or later.
- [ ] **Step 2:** Build the branch and spawn Codex under rex with a task, effort `max` and a detected model. Check that the board goes working, then ready; the task reached Codex; `ps` shows `-c model_reasoning_effort=max`; the model menu lists the account's models.
- [ ] **Step 3:** Fix what broke (prompt regex, prompt_args) with a test that pins the new screen text. Change the `v0.130.0` note in `internal/daemon/adapter/heuristic_test.go:48` to the checked version.
- [ ] **Step 4:** Spawn Antigravity and Claude Fable the same way.
- [ ] **Step 5: Commit** `fix(registry): checked against codex 0.173` (only if code changed).

### Final

- [ ] `make check` in this worktree. Expected: PASS.
- [ ] Release note in `docs/releases/` (next minor), listing the new settings and `tools.update.yaml`.
- [ ] Whole-branch review, then hand back to the user for merge (merge into master follows the shared-checkout rule: clean status, message the orchestrator if one runs).
