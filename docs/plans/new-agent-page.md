# New-agent page: Track

Status: spec, approved. Plan: [new-agent-page-plan.md](new-agent-page-plan.md).

Mockups: `docs/design/new-agent/index.html` (design 1, Track; open the click-through for the keys). Problems with today's page: `docs/design/new-agent/analysis.md` (the IDs below, such as F3 or K1, point into it).

## Why

The page `n` and `:new` open (`internal/surface/tui/newagent*.go`) looks unfinished and is slow to use. Content sits in the top-left corner of an empty screen, the question on each step is the dimmest line, the page opens on "step 4/7", and it has 24 key bindings that change meaning from step to step. The task is typed into rex's own text box, which wraps mid-word and has its own paste rules.

Track is the design picked after three rounds of mockups. Each step asks one question and shows its choices, a progress bar runs across the top, and the task is written in the user's own editor (vim) running in a box on the page.

## Goals

- One question per step, and it is the loudest line on the screen.
- A progress bar that shows where you are without a step count.
- The task is written in the user's real editor, inside the page.
- A small key set: `enter` confirms and goes on, `esc` goes back.
- Names and facts only on screen, with no model notes, vendor tags, effort notes, skill descriptions or help lines.
- Keep what works today: the fast path, the draft kept across closes, the real data (installed agents, reported models, the exact folder a trust choice covers, the prompt cap, the secret-file check), the glyph-plus-color accessibility, and the golden tests.

## Non-goals

- The popup wizard (the `new_agent_page` off path), the setup wizard and quick-spawn.
- Updating the model catalog. `internal/catalog/registry/builtin.yaml` still lists Opus 4.7 and Sonnet 4.6; that is a separate change. This page shows the list `MergeModels` builds from the catalog and the tool's probe.
- Saving the last launch to disk. The page keeps today's memory of it (`m.lastSpawn`, in memory only).
- Daemon or protocol changes. The launch request (`protocol.NewSession`) stays as it is.

## Anti-goals

- A second text editor built into rex. The task box runs the user's editor.
- rex catching keys inside the editor, beyond the one escape key under Task.
- Lines that only restate what the choices already say.

## Approaches considered

| | Task editor | Picked |
|---|---|---|
| A | The user's editor in a PTY, drawn in a box on the page through rex's vt10x emulator | yes, by the user |
| B | rex's own composer, as today | no: the user asked to replace it |
| C | Hand the whole terminal to `$EDITOR` with `tea.ExecProcess`, as `ctrl+e` does today | no: the page and its progress bar disappear while you write |

The progress bar was a choice between Track (two rows: step names over a bar) and Line (one row: names strung on the bar). The user picked Track. vim's mode is shown in the box border (Track), and vim's own status line is the automatic fallback (see Task).

## Steps and order

Eight steps, in this order: agent, model, effort, skills, task, context, trust, review. Each step fills the page.

A step is skipped when it has nothing to decide (see each step). A skipped step is still drawn on the progress bar, in the muted color, and the flow passes over it in both directions.

## Layout (every step)

The header and footer stay as they are (`pageHeader` and `pageFooter` in `page.go`): `∴ REX › NEW AGENT` on the left, the folder on the right, the key hints at the bottom. No step count anywhere.

**Progress bar.** It starts on the first row under the header rule. Its span is `rw = min(width - 8, 96)` columns, centered, cut into eight equal columns, one per step. Row 1 has each step's name, centered in its column. Row 2 is a bar under all eight columns: `━` in the accent color up to and including the current step, `─` in the border color after it. The current step's name is accent and bold, earlier names are dim, later and skipped names are muted. In the `ansi` theme dim and muted are both faint, so earlier names use the primary text color there (#14).

When a column is narrower than the longest name plus one (`context`, so 8 columns: a page under 72 columns wide, whose span is under 64), row 1 shows only the current step's name, centered over its column. The bar row is drawn in full at every width. (My call.)

**Spacing.** Three blank rows under the bar on terminals 30 rows or taller, one below that. The same rule gives two blank rows (or one) between the question and its choices.

**Question.** Bold, primary color, at the left edge of the list column. The list column is `cw = min(64, width - 12)` columns, centered.

**Choices.** One row per choice, with a blank row between choices when they all fit, and none when they do not. Longer lists scroll in the existing `listView` windows (`newagent_nav.go`). The cursor row gets the settings page's selection: a `BgSel` bar from two columns left of the list column to two columns past its right edge, and an accent `▸` one column left of the list. That gives one way to mark the cursor (C2, V2).

**Marks.** Single-choice lists (agent, model, trust) mark the current choice with an accent `●` and the others with a muted `○`. Skills uses the same marks for each skill that is on.

## The steps

### 1. Agent

Question: `Which agent?`

Rows: mark, the tool's icon in its color, the tool's name. Only installed agents (`pickerTools`) are listed. Agents that are not installed get one dim line under the list, `not installed: Qwen Code, …`, and are installed from the onboarding page as today. (My call: today they are a selectable group on this step.)

A remembered agent that is gone puts its notice on one dim line under the question, as today's `Notice`.

`enter` picks the cursor row and goes on. Picking a different agent resets the model and effort as today: back on the agent the page opened with (`Remembered`), its model; on any other agent, the tool's first model. The effort goes to the model's `effort.default`.

### 2. Model

Question: `Which model?`

Rows: mark, then the model's name. The list is today's (`MergeModels` in `registry/models.go`): the models the tool's probe reported first, then the catalog models it did not report. A model with no catalog entry shows its ID. No notes. The cursor opens on the current model.

`/` filters the list, as today. Its hint shows in the footer only when the list is longer than the rows on screen. (My call.)

### 3. Effort

Question: `How hard should it think?`

The Focus slider: one `○` per level joined by `━`, the picked level `●`, the line accent up to it and border color after it, and the level names under the dots (the picked one accent and bold). No note under it.

`h`/`l`, `←`/`→` and `j`/`k` move. `enter` picks and goes on. The cursor opens on the current effort; a new model starts at its `effort.default`.

Skipped when the model has no effort options.

### 4. Skills

Question: `Load any skills?`

Rows: mark, then the skill's name. No descriptions. `space` toggles the cursor row; `enter` goes on with what is on.

Skipped when skills are not available (the `spawn_skills` setting is off or the tool cannot load skills, today's "not available").

### 5. Task

Question: `What should it do?`, two columns in from the progress bar's left edge, one row (or two on tall terminals) above the box.

**The box.** A rounded border in the border color. Its left and right edges line up with the progress bar (`x = rx`, width `rw`). It runs from under the question to the row above the footer rule. Inside, one blank column on each side; the editor's terminal is `(rw - 4) × (box height - 2)`.

The bottom border carries vim's mode on the left (` INSERT ` accent bold, ` NORMAL `, ` VISUAL `, ` REPLACE ` dim bold) and the cursor's `line,col` on the right (muted). It stays empty until the editor reports a mode.

**The editor.** Always `vim` from `PATH`, whatever `$EDITOR` says. Neovim and other editors are not supported in the box. Without `vim` on `PATH`, the step shows `✗ editor: vim is not on PATH; install vim to write the task`. The command runs directly, never through a shell.

An editor run that exits within a second, without writing the file and without drawing anything, gets the error `✗ editor: it quit at once` (see the exit table's last row).

rex starts vim with:

- `+` and `+startinsert!`: open on the last line, in insert mode, at its end.
- `-c 'setlocal linebreak'`: wrap at word boundaries (fixes N1).
- `-c 'set fillchars+=eob:\ '`: no `~` rows past the end of the text.
- One `-c` script that runs only when vim has the `ModeChanged` event (vim 9). It turns off vim's own `showmode`, `ruler` and status line and installs autocommands (`ModeChanged`, `CursorMoved`, `CursorMovedI`) that write the mode and `line,col` to the terminal as a private OSC sequence with `echoraw()`. rex reads the sequence from the PTY output and draws it in the border. An older vim without `ModeChanged` keeps its own status line, and the border stays empty.

The user's vimrc still loads, so their settings and mappings work.

**The file.** `task.md` in a fresh 0700 temp folder, written 0600 with the current task (reuse `writePrivate`, `readCapped` and `naEditorMax`, 1 MiB). The folder is removed when the editor run ends, on every path.

**Where it runs.** A local PTY in the rex TUI process, outside the daemon. Reuse the daemon's console type (`internal/daemon/pty/console.go`: a Unix PTY or a Windows ConPTY) by moving it to a package the TUI can import. The output feeds a vt10x terminal and is drawn with the attach popup's renderer (`glyphPainter` in `attach_render.go`). Keys and bracketed pastes are sent with `keyToBytes` (`attach.go`). A terminal resize resizes the box and the PTY.

The editor starts each time the task step opens and stops when it exits or the page goes away.

**Keys.** Every key and every paste goes to the editor, except `ctrl+]`. That key kills the editor, keeps the last text it wrote, and goes back as `:q` does. It is listed in `?` help and left out of the footer. (My call: `ctrl+]` already leaves a native attach, and without it a user stuck in an editor they cannot quit has no way out.) Mouse reporting is off on this step.

A paste on this step is plain text in the editor. It does not become a paste item, and the `[paste N · L lines]` placeholders go away (D5). Pastes meant to travel as items are added on the context step.

**When the editor exits.** rex cannot see which command quit the editor. It reads the file's stamp (size, modification time, inode) and compares it with the stamp after rex wrote the file:

| Exit | Written during the run | Result |
|---|---|---|
| 0 | yes (`:wq`, `:x` or `ZZ` after a change, `:w` then `:q`) | The task becomes the file's text (sanitized, trailing newlines dropped, binary refused as today) and the flow goes on |
| 0 | no (`:q`, `:q!`, `ZQ`, and `ZZ` or `:x` on unchanged text) | The task stays as it was and the flow goes back |
| non-zero | either (`:cq`) | The task stays as it was and the flow goes back |
| killed by a signal, failed to start (no `vim`), or quit at once (above) | either | The task stays as it was, the step stays, and the box shows the error (`✗ editor: …`); `enter` starts the editor again and `esc` goes back |

`ZZ` on unchanged text goes back, because vim does not write the file. The footer names `:wq`, which always writes.

"Goes on" and "goes back" follow the rules under Keys and flow: after a jump from review, both return to review.

Footer in insert mode: `esc stop typing · :wq save and continue · :q! back without saving`. Normal mode: `i type · :wq save and continue · :q! back without saving`. Command-line mode: `enter run · esc cancel`. When the page opened on the task step, `:q! back without saving` reads `:q! close`. Without a mode report the footer shows the insert-mode hints.

### 6. Context

Question: `Send files or pastes with it?`

Rows: the kind padded to seven columns (`file`, `dir`, `paste`), the name, and the size right-aligned in dim. The last row is `+ add files and folders` in the accent color; `enter` on it opens the import picker (`newagent_import.go`, kept as it is). `ctrl+o` opens the picker from any row. `x` removes the cursor's item. A bracketed paste on this step adds a paste item.

`enter` on an item row goes on. Preview (`p`), rename (`r`) and edit (`e`) stay, listed in `?` help only. (My call: today `enter` on an item opens its preview.) `e` on a paste item, or in its preview, edits the paste in `$EDITOR` with the whole terminal, as today (`editInEditor`). Only the task gets the box.

The `@` completion goes away with the composer.

Never skipped: `enter` on an empty list goes on.

### 7. Trust

Question: `Trust ~/dev/rex?`, naming `SessionDir` (`wizard_trust.go`), the folder `Trust for this session` covers.

Rows: `Ask me`, `Trust for this session`, and an "always" row when the folder offers one (`AlwaysDir` is set). That row reads `Always trust this folder` when `AlwaysDir` is `SessionDir`. When it is a parent, such as the git root above a subfolder, the row names it: `Always trust ~/dev/rex`. With the cursor on the row, a dim line at the bottom of the page says `adds ~/dev/rex to trusted folders`, naming `AlwaysDir`. Every row's folder is on screen, and no setting IDs are (W1).

`enter` picks the cursor row and goes on (K4). `space` picks without moving on. The `ctrl+t` and `ctrl+a` shortcuts are removed.

Skipped when there is nothing to choose: the folder is already covered (review shows `trusted`), or trust was refused for it, as for a folder that is not a project (review shows `ask`). (My call.)

### 8. Review

Question: `Ready to launch`

One row per step: the step's name in muted, then its value from column 12 of the list.

- agent: icon and name
- model: the model's name
- effort: the level, or `n/a`
- skills: the names, comma-separated, or `none`
- task: the first line, cut to fit, then `+N lines` in muted when there are more
- context: `3 items · 6.3 KB`, or `none`
- trust: `ask`, `this session`, `always` or `trusted`

`enter` on a row opens that step, and leaving it in either direction returns here. One exception: picking another agent resets the model and effort, so `enter` on the agent step goes through the model, effort and skills steps that apply before it returns here. The cursor opens on Launch.

**Launch.** A 22-column button centered under the rows: a box with `▶  Launch` on terminals 30 rows or taller, a single row below that. With the cursor on it, it fills with the accent color. While the daemon answers it reads `⠋  starting…`. On success the page closes to the board, as today. A failure shows under the button in the error color, wrapped to at most two lines so the cause is never cut off (N2).

Removed from today's summary: the slug, the `$ rex new …` line and the prompt-size line (F5, W1). The prompt cap is still checked at launch, and a prompt over it is an error here.

## Keys and flow

On every step but the task step:

| Key | Does |
|---|---|
| `enter` | Pick the cursor row and go on (review: open the row, or launch) |
| `esc` | Go back one step |
| `H`/`L` | Previous step; next step, only once the current one is done |
| `j`/`k`, `↑`/`↓` | Move the cursor |
| `h`/`l`, `←`/`→` | Move on the effort slider |
| `space` | Toggle a skill, or pick a trust row |
| `g`/`G` | First and last row |
| `ctrl+s` | Launch from any step |
| `?` | Help |

**`H` and `L`** step through the flow like a browser's back and forward (as in Vimium). A step is done once you leave it with `enter`; the steps before the one the page opened on start done, and a draft keeps them. `H` goes to the previous step that applies and never closes the page. `L` goes to the next step that applies, only from a done step, so it never passes a question you have not answered. Picking another agent makes model, effort and skills not done again; picking another model does the same for effort. Done steps after the current one look done on the progress bar. Either key ends a jump from review. While vim runs on the task step it gets these keys like any other.

Keys for one step only: `/` on model; `x`, `ctrl+o`, `p`, `r` and `e` on context; `ctrl+]` on task.

Removed: digit jumps (K1), `tab` and `shift+tab`, `ctrl+g`, `ctrl+t`, `ctrl+a`, `ctrl+e` (the task step is the editor, and `e` edits a paste) and the `@` completion.

**`esc`** goes back one step. On the step the page opened on, it closes the page and keeps the draft, and the footer says `esc close`. After a jump from review it returns to review, and the footer says `esc back to review`. The editor's "goes back" (`:q`) follows the same rules.

**Where `n` opens.** As today (`openNewAgentPage`). A draft opens on its step. Otherwise the page opens on the task step, with the agent, model and effort from the last launch in this rex process (`m.lastSpawn`), else from the `default_spawn_*` settings, and no skills on. The progress bar shows the steps before the task as done. When that agent is no longer offered, the page opens on the agent step with the notice. This keeps today's fast path: `n`, write the task, `:wq`, `ctrl+s`.

## What the builder changes

- `naStep`: add an effort step after model, and rename the summary step to review.
- `NewAgentState.Task`: a plain string instead of a `Composer`, plus the editor run's state (temp path, the written stamp, the console, the vt10x terminal, the last mode and cursor report).
- Remove the composer paste placeholders, the `@` completion and the step-jump keys.
- `newagent_view.go`: redraw every step as above.
- New: the editor run (start, render, keys, exit rules, cleanup), likely `newagent_editor.go`.
- Move the console type out of `internal/daemon/pty` so the TUI can start a local PTY.
- Read the private OSC mode report, either in the `third_party/vt10x` fork or by scanning the PTY output before it reaches vt10x.

## Tests

- Goldens for every step at the sizes the new-agent goldens use today (120x40, 80x24, 50x20, 40x12), in the default, high-contrast and ansi themes, including the skipped-step states and a launch error.
- The task step goldens run a fake editor: a small test helper that draws a fixed screen and sends the OSC mode report. CI never runs a real vim.
- Unit tests: each row of the exit table, the return to review, the skip rules (effort, skills, trust), `esc` on the first step, on a middle step and after a jump, `ctrl+s` from each step, `ctrl+]`, a resize reaching the PTY, and the temp folder removed on every path.
- An end-to-end run in an isolated rex (temp HOME, its own socket, mock tools), as the analysis used.
- Mock data only. The repo is public: no live sessions, slugs or tasks in fixtures or goldens.

## Left to the builder

- The OSC number (pick one rex does not use; 7501 is taken by the status OSC) and the exact vim script.
- Where the OSC is read: the vt10x fork or a scan of the PTY output.
- The package the console type moves to.

## Calls made while writing this spec

The user confirmed all seven.

1. Agents that are not installed: one dim line on the agent step, not a selectable group.
2. The `/` filter hint on the model step only when the list overflows.
3. Context: `enter` on an item goes on; preview moves to `p`.
4. Trust is skipped when there is nothing to choose.
5. `ctrl+]` is the one key rex keeps from the editor.
6. Narrow terminals show only the current step's name over the bar.
7. `esc` (and `:q`) on the step the page opened on closes the page. Since `n` opens on the task step, `:q` there closes the page, and earlier steps are reached through review.

Settled after a builder review, from today's code:

8. `n` opens as today, from `m.lastSpawn` or the `default_spawn_*` settings. Nothing new is saved to disk.
9. The model list is today's `MergeModels` list, catalog models included.
10. The trust question names `SessionDir`; the "always" row names `AlwaysDir` when the two differ.
11. `e` still edits a paste item with the whole terminal. Only the task gets the box.
12. The box always runs `vim`; `$EDITOR` and Neovim are not used there (the user's call, replacing an earlier `$EDITOR` lookup).
