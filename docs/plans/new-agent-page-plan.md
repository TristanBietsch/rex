# New-agent page: Track Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the body of the new-agent page with Track: eight steps, one question each, a progress bar on top, and the task written in the user's editor running in a box on the page.

**Architecture:** One branch, `feat/new-agent-track`, from `master`. Part A adds the pieces without changing the page: the console type moves to `internal/runtime/console`, and `newagent_editor.go` runs an editor on a local PTY, reads the private OSC 7502 report and decides the exit outcome. Part B changes the state and the flow (eight steps, the task as a string, the editor wired into the task step). Part C redraws every step and updates help, docs and goldens.

**Tech Stack:** Go 1.26.11, Bubble Tea, lipgloss, `github.com/hinshun/vt10x` (the `third_party/vt10x` fork), `github.com/creack/pty`, `github.com/charmbracelet/x/xpty` (Windows ConPTY).

**Spec:** [new-agent-page.md](new-agent-page.md). Read the step's section before its task. Mockup: `docs/design/new-agent/index.html`, design 1 (Track).

## Global Constraints

- Go 1.26.11 floor; no cgo in new code; no new third-party dependency (vt10x, creack/pty and xpty are already in `go.mod`).
- Windows must compile and lint: `GOOS=windows go vet ./...`, `make lint-windows`.
- Tests run in the throwaway HOME that `TestMain` (`testenv.RunLeakChecked`) sets up. Never run repo code against the real `~/.config/rex`, `~/.local/share/rex` or a running daemon. CI never runs a real vim: the task tests use the fake editor from Task A2.
- Behavior change: failing test first, watched failing for the right reason.
- Coverage floors in `tools/coverage/baseline.txt` never go down; raise a floor when coverage rises.
- Doc comment on every exported symbol added or changed.
- On-screen copy is exactly the spec's: the questions (`Which agent?`, `Which model?`, `How hard should it think?`, `Load any skills?`, `What should it do?`, `Send files or pastes with it?`, `Trust <folder>?`, `Ready to launch`), the footers and the error texts.
- No step count, slug, `$ rex new …` line, prompt-size line, setting ID, model note, vendor tag, effort note or skill description on screen.
- Goldens: after `go test ./internal/surface/tui -run TestGoldenScreens -update`, read every changed `.txtar`. A changed golden outside `newagent_step_*` is a bug.
- Mock data only. The repo is public: no live sessions, slugs or tasks in tests, fixtures or goldens.
- Conventional commit subjects; each message ends with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`; commits are signed and use the repository's git identity.
- One `CHANGELOG.md` entry under `## [Unreleased]` → `### Changed` (Task C5).
- Don't touch `TODO.md`.
- Gate: `GOFLAGS=-count=1 make check` exits 0 at the end of every part. `internal/daemon/boot` has a known `signal: hangup` flake; re-run that package before treating it as a failure.

## Review Focus

- **rex quits or the page closes while the editor runs:** the editor and its process group are killed, the temp folder is removed, and text the editor already wrote is kept in the draft. Pinned by `TestNATaskCloseWhileEditing` and `TestNATaskQuitRexKillsEditor` (Task B3).
- **A terminal too small for the box** (40x12, 40x8): no panic and no PTY of 0 rows; below 3 inner rows the box shows `terminal too small` and the editor is not started. Pinned by `TestNATaskTinyTerminal` (Task B3).
- **The written text is refused** (binary, or over 1 MiB): the task stays as it was, the step stays and shows the error, `enter` restarts the editor. Pinned by `TestNATaskRefusedText` (Task B3).
- **A paste on a step that takes none** (agent, model, effort, skills, trust, review): nothing is lost silently; the page says `✗ paste in the task or on the context step`. Pinned by `TestNAPasteElsewhereSaysWhere` (Task B2).
- **A resize while editing**, including a shrink below the minimum: the PTY gets the new inner size, or the editor is killed (its written text kept) when the box no longer fits. Pinned by `TestNATaskResize` (Task B3).

---

## Part A — the pieces

### Task A1: Move the console type to `internal/runtime/console`

**Files:** Create `internal/runtime/console/console.go`, `console_unix.go`, `console_windows.go`, `console_test.go`; Modify `internal/daemon/pty/supervisor.go:197` and every other `startConsole`/`isHangup` use; Delete `internal/daemon/pty/console.go`, `console_unix.go`, `console_windows.go` (move, keeping comments).

**Interfaces:** Produces:
- `type Console interface { io.ReadWriteCloser; Resize(cols, rows uint16) error; Wait() error; KillTree() error }`
- `func Start(cmd *exec.Cmd, cols, rows uint16) (Console, error)`
- `func IsHangup(err error) bool`

- [ ] **Step 1: Write the failing test** `TestStart_SizeAndHangup` (`//go:build !windows`): `Start(exec.Command("stty", "size"), 30, 10)`, read until `IsHangup(err)` or `io.EOF`; output trimmed is `10 30`; `Wait()` returns nil.
- [ ] **Step 2: Run** `go test ./internal/runtime/console -run TestStart_SizeAndHangup`. Expected: FAIL, package does not exist.
- [ ] **Step 3: Move the code.** Rename `startConsole` → `Start`, `isHangup` → `IsHangup`, `console` → `Console`, `unixConsole`/`winConsole` stay unexported. The daemon's `pty` package calls `console.Start` and `console.IsHangup`.
- [ ] **Step 4: Run** `go test ./internal/runtime/console ./internal/daemon/pty/...` and `GOOS=windows go vet ./internal/runtime/console ./internal/daemon/pty/...`. Expected: PASS, vet clean.
- [ ] **Step 5: Commit** `refactor(console): move the PTY console to internal/runtime/console`.

### Task A2: The editor run (`newagent_editor.go`)

**Files:** Create `internal/surface/tui/newagent_editor.go`, `newagent_editor_test.go`; Modify `internal/surface/tui/main_test.go` (fake editor).

**Interfaces:** Consumes Task A1's `console.Start`. Produces:
- `type naEditorSpec struct { Argv []string; Vim bool }`
- `func naEditorFor(editor string, lookPath func(string) (string, error), goos string) (naEditorSpec, error)`. `editor` is `$EDITOR`. Rules from the spec: split on white space; empty → `vim`, else `vi` (Windows: `vim` or an error); a GUI base name (`code`, `cursor`, `windsurf`, `subl`, `zed`, `mate`, `gedit`, `open`) → `vim`, else `vi`; `Vim` is true when the base name is `vim` or `nvim`, and then `Argv` gets `+`, `+startinsert!`, `-c`, `setlocal linebreak`, `-c`, `set fillchars+=eob:\ `, `-c`, `<naVimScript>`, then the file path is appended by the caller.
- `const naVimScript` (one Vimscript line): only `if exists('##ModeChanged')`, it sets `noshowmode noruler laststatus=0` and adds `ModeChanged,CursorMoved,CursorMovedI` autocommands that send `ESC ] 7502 ; mode=<mode()> : pos=<line('.')>,<col('.')> BEL`, with `echoraw()` in vim and `chansend(v:stderr, …)` in Neovim (`has('nvim')`). Check it by hand on vim 9.1 and Neovim 0.10 before committing; tests use the fake editor.
- `type naEditReport struct { Mode string; Line, Col int }`; `type naOSCScan struct { carry []byte }`; `func (s *naOSCScan) Feed(b []byte) (naEditReport, bool)` returns the last complete report in `b`, carrying a split sequence across calls (at most 256 bytes; longer is dropped). Modelled on `internal/daemon/adapter/osc_status.go`.
- `type naStamp struct { Size int64; Mod time.Time; Ino uint64 }` (Ino 0 on Windows); `func naStampOf(path string) (naStamp, error)`.
- `type naEditOutcome int` with `naEditNext`, `naEditBack`, `naEditFailed`.
- `type naEditExit struct { Code int; Signaled bool; StartErr error; Elapsed time.Duration; Drew bool }`
- `func naOutcome(x naEditExit, before, after naStamp) naEditOutcome`
- `type naEditor struct` holding the console, a `vt10x.Terminal`, the temp folder and file, the `before` stamp, the last `naEditReport`, `Drew`, start time and a generation `Gen int64`.
- `func startNAEditor(spec naEditorSpec, task string, cols, rows int, gen int64) (*naEditor, tea.Cmd, error)`: writes `task.md` (0700 folder from `os.MkdirTemp("", "rex-task-")`, `writePrivate`), starts the console, returns a pump command.
- Messages: `naEditorOutputMsg{Gen int64}` (repaint), `naEditorExitMsg{Gen int64; Exit naEditExit}`.
- `func (e *naEditor) Write(b []byte) error`, `func (e *naEditor) Resize(cols, rows int)`, `func (e *naEditor) Kill()`.
- `func (e *naEditor) Finish(x naEditExit) (text string, out naEditOutcome, err error)`: reads the file with `readCapped(path, naEditorMax)` when written, sanitizes like `handleEditorDone` (`spawnctx.IsBinary`, `spawnctx.Sanitize`, trailing newlines trimmed), and always removes the temp folder. A refused text returns `naEditFailed` and the error.
- Test hook: `var naEditorOverride []string` (nil in production) replaces `Argv[0:]` before the file path.

- [ ] **Step 1: Add the fake editor.** In `main_test.go`, before `testenv.RunLeakChecked`: when `REX_FAKE_EDITOR` is set, run `fakeEditor(mode, path)` and `os.Exit`. Modes: `write` (prints `fake editor` and `\x1b]7502;mode=i:pos=5,61\x07`, writes `edited task\n`, exit 0), `quit` (prints, exit 0), `cq` (prints, exit 1), `instant` (no output, exit 0 at once), `hang` (prints, blocks until killed), `binary` (writes 64 NUL bytes, exit 0), `big` (writes `naEditorMax`+1 bytes, exit 0).
- [ ] **Step 2: Write the failing tests:**
  - `TestNAEditorFor`, table: `""` + vim on PATH → `vim …flags`, Vim true; `""` + no vim → `vi`, Vim false; `"nano"` → `nano`, no flags; `"nvim -u NONE"` → `nvim -u NONE …flags`; `"code --wait"` → `vim …flags`; `""` on `windows` with no vim → error.
  - `TestNAOSCScan`: one full report → `{i 5 61}`; a report split over two `Feed` calls → reported on the second; two reports in one chunk → the last; 300 bytes with no terminator → no report and no growth past 256.
  - `TestNAOutcome`, table (`changed` means `after != before`): code 0, 2s, drew, changed → Next; code 0, 2s, drew, unchanged → Back; code 1, changed → Back; code 1, unchanged → Back; signaled → Failed; StartErr → Failed; code 0, 200ms, not drew, unchanged → Failed; code 0, 200ms, not drew, changed → Next; code 0, 200ms, drew, unchanged → Back.
  - `TestNAEditorRun`, one subtest per fake mode: run `startNAEditor` with `naEditorOverride` = the test binary and `REX_FAKE_EDITOR=<mode>`, wait for `naEditorExitMsg`, call `Finish`. Want: `write` → `"edited task"`, Next, report `{i 5 61}`; `quit` → Back; `cq` → Back; `instant` → Failed; `hang` + `Kill()` → Failed; `binary` → Failed with today's binary error text; `big` → Failed. In every subtest the temp folder is gone afterwards.
- [ ] **Step 3: Run** `go test ./internal/surface/tui -run 'TestNAEditor|TestNAOSCScan|TestNAOutcome'`. Expected: FAIL, undefined names.
- [ ] **Step 4: Implement** the interfaces above. The pump reads the console in a goroutine, feeds `naOSCScan` and the vt10x terminal, sets `Drew` on the first non-empty read, and sends one `naEditorOutputMsg` per drained burst (as `pumpAttach` batches). On `IsHangup` or EOF it calls `Wait`, fills `naEditExit` (`*exec.ExitError` → `Code`, signal → `Signaled`) and sends `naEditorExitMsg`.
- [ ] **Step 5: Run** the same tests, then `GOOS=windows go vet ./internal/surface/tui`. Expected: PASS, vet clean.
- [ ] **Step 6: Commit** `feat(tui): run the task editor on a local PTY`.

Gate for Part A: `GOFLAGS=-count=1 make check`.

## Part B — state and flow

### Task B1: Eight steps, one `esc` rule, fewer keys

**Files:** Modify `internal/surface/tui/newagent.go` (steps, names), `newagent_nav.go`, `newagent_trust.go`, `newagent_agent.go`, `newagent_launch.go`, `newagent_summary.go` (renames only), the `newagent_*_test.go` files that use removed keys or step numbers.

**Interfaces:** Produces:
- `naStepAgent, naStepModel, naStepEffort, naStepSkills, naStepTask, naStepContext, naStepTrust, naStepReview, naStepCount`; `naStepNames = {"agent", "model", "effort", "skills", "task", "context", "trust", "review"}`. `ReturnToSummary` → `ReturnToReview`, `SumRow` → `ReviewRow`, `naToSummary` → `naToReview`.
- `func naSkipped(m Model, st *NewAgentState, s naStep) bool`: today's model and skills rules, plus effort when `effortOptions()` is empty, plus trust when `naTrustChoices` returns an offer with `Covered` or `Refused` set.
- `func naStepFrom(m Model, st *NewAgentState, from naStep, dir int) (naStep, bool)`.
- `func naBack(m Model) (Model, tea.Cmd)`: `ReturnToReview` → review; `Step == Opened` → `closeNewAgent(m, true)`; else the previous step that applies, or close. `naEsc` closes an open model filter first, then calls `naBack`. The editor's "goes back" (Task B3) calls `naBack` too.

- [ ] **Step 1: Write the failing tests** in `newagent_nav_test.go`:
  - `TestNAStepOrder`: walking `enter` from agent visits agent, model, effort, skills, task, context, trust, review.
  - `TestNASkips`: a model with no effort options skips effort both ways; a folder already covered by `auto_trust_dirs` skips trust and review shows `trusted`; a refused folder skips trust and review shows `ask`.
  - `TestNABack`: `esc` on a middle step goes one back; on `Opened` closes and keeps the draft; after a jump from review returns to review; on agent (not `Opened`) closes.
  - `TestNATrustEnterPicks`: cursor on `Trust for this session`, `enter` → `st.Trust == trustSession` and the step is review.
  - `TestNAContextEnterGoesOn`: cursor on an item, `enter` → trust (or review when trust is skipped), no preview opened; `p` opens the preview.
  - `TestNARemovedKeys`: `1`…`8`, `tab`, `shift+tab`, `ctrl+g`, `ctrl+t`, `ctrl+a` change neither the step nor the trust choice.
  - `TestNACtrlSLaunches`: `ctrl+s` launches from agent, model, effort, skills, context, trust and review.
- [ ] **Step 2: Run** `go test ./internal/surface/tui -run 'TestNA(StepOrder|Skips|Back|TrustEnterPicks|ContextEnterGoesOn|RemovedKeys|CtrlSLaunches)'`. Expected: FAIL.
- [ ] **Step 3: Implement.** The effort step takes today's `moveEffort` keys (`h`/`l`, `←`/`→`, `j`/`k`); the model step keeps `/`. Delete `naTab`, `naJump` and their key cases. The agent step no longer selects the not-installed group (`OnMissing` goes).
- [ ] **Step 4: Run** the new tests and `go test ./internal/surface/tui`. Goldens fail until Part C; every other test passes. Mark the failing golden names in the commit message.
- [ ] **Step 5: Commit** `feat(tui): new-agent page has eight steps and one esc rule`.

### Task B2: The task is a string; pastes go to the editor or the context step

**Files:** Modify `newagent.go` (`Task string`), `newagent_context.go`, `newagent_import.go` (remove `naComplete` and the `@` path), `newagent_launch.go`, `newagent_view.go` (compile fixes only); Delete `composer.go`, `composer_test.go`; Test `newagent_context_test.go`, `newagent_test.go`.

**Interfaces:** Produces `NewAgentState.Task string`. `request` and `naCheckLaunch` read it as the task text. The draft (`newAgentDraft`) keeps it as is.

- [ ] **Step 1: Write the failing tests:** `TestNAPasteOnContextAddsItem` (a bracketed paste on context adds a `spawnctx.Paste` item, the task unchanged); `TestNAPasteElsewhereSaysWhere` (a paste on agent, model, effort, skills, trust and review leaves the task and the items unchanged and sets `st.Err` to `✗ paste in the task or on the context step`); `TestNARequestUsesTaskString` (a 3-line `Task` reaches `protocol.NewSession` with the title from its first line).
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.** Remove the composer paste placeholders (D5), the paste size rule (`over 8 lines or 1 KiB`), `naComplete` and `ctrl+e` on the task. `e` on a paste item and in its preview still calls `editInEditor`.
- [ ] **Step 4: Run** `go test ./internal/surface/tui` (goldens still failing, nothing else).
- [ ] **Step 5: Commit** `refactor(tui): new-agent task is plain text`.

### Task B3: The editor on the task step

**Files:** Modify `newagent_nav.go` (task keys, enter-step start), `newagent.go` (state, close), `update.go` (route `naEditorOutputMsg`, `naEditorExitMsg`, resize, quit); Test `newagent_task_test.go` (new).

**Interfaces:** Consumes Task A2. Produces `NewAgentState.Editor *naEditor`, `NewAgentState.EditErr string`, and `func naStartEditor(m Model) (Model, tea.Cmd)` (called whenever the step becomes task; inner size from `naTaskBoxInner(w, h int) (cols, rows int, ok bool)`, which Task C3 also uses).

- [ ] **Step 1: Write the failing tests** (fake editor through `naEditorOverride`):
  - `TestNATaskWriteGoesOn`: mode `write` → task `edited task`, step context.
  - `TestNATaskQuitGoesBack`: mode `quit` on a page opened on agent → step skills; on a page opened on task → page closed, draft kept.
  - `TestNATaskFromReviewReturns`: jump to task from review; `write` and `quit` both land on review.
  - `TestNATaskKeysReachEditor`: runes, `enter`, `esc`, `ctrl+c` and a bracketed paste are written to the editor (`keyToBytes`, paste wrapped in `ESC [200~ … ESC [201~`); none changes the step.
  - `TestNATaskCtrlBracket`: `ctrl+]` with mode `hang` kills the editor; the outcome is back, the task keeps the last written text.
  - `TestNATaskRefusedText`: mode `binary` → the step stays, `EditErr` is the binary error, `enter` starts a new editor, `esc` goes back.
  - `TestNATaskTinyTerminal`: at 40x8 the editor is not started and nothing panics; at 40x12 it starts with at least 3 rows.
  - `TestNATaskResize`: a resize sends the new inner size to the console; a shrink below 3 inner rows kills it and keeps written text.
  - `TestNATaskCloseWhileEditing` and `TestNATaskQuitRexKillsEditor`: closing the page or quitting rex kills the editor, removes its folder and keeps written text in the draft.
- [ ] **Step 2: Run** `go test ./internal/surface/tui -run TestNATask`. Expected: FAIL.
- [ ] **Step 3: Implement.** On the task step every key goes to `st.Editor.Write(keyToBytes(k))` except `ctrl+]`. `naEditorExitMsg` with a stale `Gen` is dropped. Outcome Next → `naAdvance`; Back → `naBack`; Failed → stay with `EditErr`. Mouse reporting off while the editor runs (`syncMouse`). `ctrl+s` does not launch from this step.
- [ ] **Step 4: Run** `go test ./internal/surface/tui -run TestNATask` and the leak check (`TestMain`). Expected: PASS, no leaked goroutine.
- [ ] **Step 5: Commit** `feat(tui): write the new-agent task in your editor, on the page`.

Gate for Part B: `GOFLAGS=-count=1 make check`, except the new-agent goldens, which Part C regenerates.

## Part C — the look

### Task C1: Layout and progress bar

**Files:** Create `internal/surface/tui/newagent_track.go`, `newagent_track_test.go`; Modify `newagent_view.go` (`renderNewAgent`: header right is `""`, or `starting…` while launching; body built from the new parts).

**Interfaces:** Produces `func naTrackSpan(w int) int` (= `min(w-8, 96)`), `func naListWidth(w int) int` (= `min(64, w-12)`), `func naTall(h int) bool` (= `h >= 30`), `func naTrack(m Model, st *NewAgentState, w int) []string` (two lines, each exactly `w` wide).

- [ ] **Step 1: Write the failing test** `TestNATrack`: at 120 cols on effort, line 2 has 3×12 `━` then 5×12 `─` (span 96, column 12); line 1 contains every step name; at 50 cols line 1 holds only `effort`; skipped effort is drawn in the muted style (check with `lipgloss` stripped and an a11y theme assertion as in `newagent_a11y_test.go`).
- [ ] **Step 2: Run** it. Expected: FAIL.
- [ ] **Step 3: Implement** per the spec's Layout section (names centered per column; current accent bold, done dim, later and skipped muted).
- [ ] **Step 4: Run** it. Expected: PASS.
- [ ] **Step 5: Commit** `feat(tui): new-agent progress bar`.

### Task C2: The list steps and the effort slider

**Files:** Modify `newagent_agent.go` (`naAgentBody`, `naModelBody`, `naSkillLines`), `newagent_trust.go` (`naTrustBody`), `newagent_view.go` (`naContextBody`, `naItemRow`, `naHints`, `naEscWord`); Create the slider in `newagent_track.go`.

**Interfaces:** Produces `func naQuestion(m Model, st *NewAgentState) string`, `func naRow(cur bool, mark, icon, label, right string, lw int) string` (the `BgSel` bar from `cx-2` to `cx+cw+2` and the accent `▸`), `func naSlider(st *NewAgentState, lw int) []string` (3 lines).

- [ ] **Step 1: Write the failing tests:** `TestNAHints` (each step's footer exactly as the spec and the mockup: agent `j/k move · enter choose · esc close` when opened there; context `j/k move · x remove · ctrl+o add · enter continue · esc back`; review `j/k move · enter change or launch · esc back`; after a jump `esc back to review`; model adds `/ filter` only when the list overflows; task with report `i` or none: `esc stop typing · :wq save and continue · :q! back without saving`, with `n`: `i type · :wq save and continue · :q! back without saving`, with `c`: `enter run · esc cancel`, opened on task: `:q! close`, a non-vim editor: `save and quit to continue`); `TestNATrustRows` (`SessionDir` equal to `AlwaysDir` → `Always trust this folder`; a subfolder → `Always trust ~/dev/rex` and the bottom line `adds ~/dev/rex to trusted folders` only with the cursor on it); `TestNAAgentNotInstalledLine` (`not installed: Qwen Code` under the list, not selectable).
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement** per the spec's step sections. Remove the vendor, notes, `( )`/`(•)` radios and `[x]` boxes; marks are `●`/`○`. The open-time `Notice` is one dim line under the question on the agent step.
- [ ] **Step 4: Run** them. Expected: PASS.
- [ ] **Step 5: Commit** `feat(tui): new-agent list steps in the Track layout`.

### Task C3: The task box

**Files:** Modify `newagent_view.go` (`naTaskBody`, `naEditorBox` replaced); Create `newagent_taskbox.go`.

**Interfaces:** Consumes `naTaskBoxInner` (Task B3), `naEditor` (Task A2), `newGlyphPainter`/`row` (`attach_render.go`). Produces `func naTaskBox(m Model, st *NewAgentState, w, h int) []string`.

- [ ] **Step 1: Write the failing test** `TestNATaskBox`: a `naEditor` whose terminal was fed fixed bytes (no process) and report `{i 5 61}`; the box is `naTrackSpan(w)` wide, rounded, its bottom border starts with ` INSERT ` and ends with `5,61 `; with no report the bottom border is plain; with `EditErr` the box shows the error and `enter` / `esc` hints.
- [ ] **Step 2: Run** it. Expected: FAIL.
- [ ] **Step 3: Implement** (mode words: `i` → `INSERT`, `n` → `NORMAL`, `v`/`V`/`^V` → `VISUAL`, `R` → `REPLACE`; anything else shows nothing).
- [ ] **Step 4: Run** it. Expected: PASS.
- [ ] **Step 5: Commit** `feat(tui): new-agent task box`.

### Task C4: Review and Launch

**Files:** Modify `newagent_summary.go` (rename to `newagent_review.go`; remove `naRexNewLine`, `naShellQuote`, `naPromptCell` and the slug row), `newagent_launch.go` (`naStartingLine`).

**Interfaces:** Produces `func naReviewLines(m Model, st *NewAgentState, w, h int) []string` and `func naLaunchButton(on, tall bool, label string) []string` (22 columns; 3 rows when tall).

- [ ] **Step 1: Write the failing tests:** `TestNAReviewRows` (values as the spec lists: model name, effort or `n/a`, skills or `none`, task first line plus `+3 lines`, context `3 items · 6.3 KB`, trust word); `TestNALaunchErrorWraps` (a 200-character daemon error shows in full over at most two lines at 80 cols, cut with `…` only past two lines).
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** them. Expected: PASS.
- [ ] **Step 5: Commit** `feat(tui): new-agent review and launch button`.

### Task C5: Goldens, help, docs

**Files:** Modify `internal/surface/tui/golden_test.go` (the `newagent_step_*` table and builders), `keys.go:103-124` (the `groupNewAgent` rows), `docs/tui.md` (new-agent section), `CHANGELOG.md`; Regenerate `internal/surface/tui/testdata/golden/newagent_step_*.txtar`.

- [ ] **Step 1: Update the golden table.** Rename `newagent_step_summary*` → `newagent_step_review*`; add `newagent_step_effort` and `newagent_step_task_error` at `{120,40},{80,24},{50,20}`; replace `newagent_step_task_filled` with `newagent_step_task_box` (fixed terminal bytes, report `{i 5 61}`); keep the `_short` (40x12), `ansi`, `highcontrast` and `frame` entries.
- [ ] **Step 2: Regenerate** with `go test ./internal/surface/tui -run TestGoldenScreens -update`, then read every changed file against the mockup (`docs/design/new-agent/index.html`, Track, same step and size). Only `newagent_step_*` may change.
- [ ] **Step 3: Help.** Replace the `groupNewAgent` rows with: `n, :new` (open the page: eight steps, draft kept), `:new!`, `enter`, `esc` (back a step; on the step the page opened on, close), `j k, ↓ ↑, gg G`, `h l, ← →` (effort), `/` (model filter), `space` (skills toggle, trust pick), `ctrl+s` (launch, not from the task step), `x, ctrl+o, p, r, e` (context), `ctrl+]` (task: leave the editor), `?`. Run `go test ./internal/surface/tui -run 'TestHelp|TestKeys'`.
- [ ] **Step 4: Docs and changelog.** `docs/tui.md`: rewrite the new-agent section from the spec (steps, keys, the editor rules, `ctrl+]`). Find leftovers with `grep -rn 'seven steps\|step 4/7\|ctrl+g\|ctrl+t\|1-7' docs internal/surface/tui/keys.go`. `CHANGELOG.md` → `### Changed`: one entry naming the eight steps, the editor in the box, the removed keys (`1-7`, `tab`, `ctrl+g`, `ctrl+t`, `ctrl+a`, `ctrl+e` on the task, `@`) and that pastes on the task go to the editor.
- [ ] **Step 5: Gate** `GOFLAGS=-count=1 make check`. Expected: exit 0.
- [ ] **Step 6: Commit** `docs(tui): new-agent page goldens, help and docs`.

Stop here: no push, no PR. Report the commits, the gate result, the goldens that changed and anything done differently from this plan.
