# Update agent: current Codex, current model menus, kept current by rex itself

Status: spec, approved 2026-12-03. Plan: [update-agent-plan.md](update-agent-plan.md).

## Why

rex's model menus are typed by hand in `internal/catalog/registry/builtin.yaml`, and they go stale:

| Tool | builtin.yaml says | True on 2026-12-03 |
|---|---|---|
| Claude Code | Opus 4.7, Sonnet 4.6, Haiku 4.5; no Fable | Opus 5.5, Sonnet 5.5, Haiku 5.5, Fable 5.2 (`claude --help` lists the `fable` alias). rex passes the aliases (`--model opus`), so the right model already runs; only the labels are wrong |
| Codex | gpt-5.5, gpt-5.4, gpt-5.4-mini, gpt-5.3-codex, gpt-5.2; effort up to `xhigh` | GPT-6 family. Codex 0.167.1's bundled catalog marks gpt-5.5 as upgraded to `gpt-6-sol`; the account's live catalog (`codex debug models`) lists only `gpt-6-luna` and `gpt-5.6-luna`. Effort now goes to `max` (`ultra` on some models) |
| Antigravity | gemini-3.8-flash, claude-sonnet-4-6, claude-opus-4-6, gpt-oss-120b | `agy models` lists `gemini-4-hydrogen-{low,medium,high,xhigh}` only |

The installed Codex is 0.167.1; the newest is 0.173.0 (2026-12-02). rex's last pinned Codex check is v0.130.0 (`internal/daemon/adapter/heuristic_test.go:48`).

The model list differs per account, so no hand-typed list can be right for everyone. And tools keep changing, so a one-time fix goes stale again. The user wants rex to notice changes by itself, fix itself in the background, and say so in one short line.

## Goals

- rex works with Codex 0.173.
- Every model menu shows what the user's own install offers today.
- Once a day, at rex launch, an update agent checks the news for changes to Codex, Claude Code and Antigravity. When it finds one, rex fixes its own tool config in the background with no user action.
- A short, lowercase, unix-style notice in the top right says what is going on, with an animated glyph. Color and glyph are settings.
- Nothing from the web can make rex run a command, change an unrelated file, or leak a secret.

## Non-goals

- Codex hook-based state detection (Codex 0.173 has hooks; rex reads its screen). Separate change.
- Codex resume support. Separate change.
- Pretty names for detected models: the menu shows `gpt-6-luna`, not "GPT-6 Luna".
- Running vendor updaters (`codex update`, `claude update`) by default. A setting turns it on (below).
- Opening PRs on the rex repo. Fixes land in the user's own `tools.yaml` only.

## Anti-goals

- An LLM that reads web pages and can also run commands or write files.
- A fix applied without rex's own loader and tests accepting it first.
- A notice that is chatty, multi-line, or steals focus.

## Approaches considered

| | How menus stay current | Picked |
|---|---|---|
| A | rex asks each tool for its models (`models_cmd`) + a daily update agent at launch that fixes the rest in the background | yes, by the user |
| B | `models_cmd` only, plus a weekly CI canary | no: the user wanted an agent that also catches flag and effort changes |
| C | A scheduled cloud agent opens PRs editing `builtin.yaml` | no: the menu stays hand-typed and cannot see per-account lists |

## Design

### Part 1: fix today's drift once (in `builtin.yaml` and code)

1. **Codex 0.173.** Upgrade the local Codex (needs the user's OK: a global install), spawn it under rex, and check: the prompt regex `(?m)^[ \t]*›` still matches, `prompt_args: ["--", "{prompt}"]` still starts a session with the task, `-c model_reasoning_effort={value}` still sets effort, and the board moves through working and ready. Fix what breaks. Record the checked version next to the v0.130.0 note.
2. **Codex models from Codex.** Add `models_cmd` to the `codex` entry: `codex debug models`, `parse: json`. Only models with `"visibility": "list"` count (the catalog also holds hidden ones such as `codex-auto-review` and `gpt-reserve`). The current `json_path` (`models[].slug`) has no filter, so add one: `models[visibility=list].slug` (one `key=value` per array segment, string equality only). `model_arg_template: ["--model", "{model}"]`. `model_effort` options `[low, medium, high, xhigh, max]`. The static `models:` list shrinks to one `default` entry with no `--model` arg (Codex picks its own default), like `qwen` and `grok` do. It is the fallback when the command fails.
3. **Antigravity models from agy.** Add `models_cmd`: `agy models`, `parse: lines`, `id_regex: "^(\\S+)\\t"` (the "Fetching available models..." line has no tab, so it never matches; no `skip_header`). The effort is part of the slug, so no `model_effort` (same as `cursor`). Static list shrinks to `default`.
4. **Claude labels that cannot go stale.** Claude Code has no model-list command, so keep the aliases and drop version numbers from names: `fable` "Fable (latest)" (new), `opus` "Opus (latest)", `sonnet` "Sonnet (latest)", `haiku` "Haiku (latest)". Effort `[low, medium, high, xhigh, max]` for all four, default `medium` (per code.claude.com/docs/en/model-config).
5. **Antigravity Claude entries** (`claude-sonnet-4-6`, `claude-opus-4-6`, `gpt-oss-120b`, `gemini-3.8-flash`) are removed; detection lists what the account has.

Why shrink the static lists: `MergeModels` shows detected models and then every static model that was not detected, so a stale static entry would keep showing.

### Part 2: the scout (find changes)

- **When:** when the TUI starts and connects, it asks the daemon whether a check is due. The daemon runs one if the last finished check is 24 h old or more (`update_interval_hours`). The time is kept in `~/.local/state/rex/update-state.json`. No rex launch that day, no check that day. At most one check runs at a time.
- **Who runs it:** the daemon, in the background. Its progress reaches the TUI as events.
- **What it runs:**
  ```
  claude -p --model haiku --restricted --tools "WebSearch,WebFetch" \
    --strict-mcp-config --no-session-persistence \
    --output-format json --json-schema '<schema>' '<fixed question>'
  ```
  in an empty temp folder, with the same env rules as a model-list command (only the `claude` tool's `env_pass` names). `--restricted` removes the code-running tools and ignores user, project and local settings, so no hook or plugin runs. `--tools` leaves web search and fetch only. The model is `update_scout_model`.
- **The fixed question** is a constant in the code, not built from anything outside. In plain terms: "For Codex CLI, Claude Code and Antigravity CLI: newest released version, its release date, model ids it offers, reasoning effort levels, and any change to CLI flags rex uses (listed). Answer only in the schema." It includes rex's current values for each tool (from the registry), so the scout reports differences.
- **The answer** must match a JSON schema: per tool, `tool` (enum: `codex`, `claude`, `antigravity`), `version`, `effort_levels`, `flag_changes` (each: `flag` from rex's list of flags it uses, `change` enum `removed` | `renamed`, `new_flag`), and for `claude` only `aliases` (the `--model` aliases, such as `fable`, `opus`). No free-text fields. The scout reports no model ids for Codex or Antigravity: their menus come from the user's own install (Part 1), and web lists are the same for every account, so they would differ every day.

### Part 3: validate (plain code, no AI)

Every field is checked before anything else happens. Any failure drops the whole answer and shows `update rejected`.

- `tool` must be a registry tool id in the enum.
- `version` must match `^\d+\.\d+\.\d+([-.][0-9A-Za-z.]+)?$`.
- Claude aliases must pass `registry.ValidModelID` and match `^[a-z][a-z0-9]{1,15}$`.
- Effort levels must match `^[a-z]{2,12}$`.
- `flag` must be one rex uses for that tool; `new_flag` must match `^--?[a-z][a-z0-9-]{0,40}$`.

Then compare with what rex has now:

- **Version:** against the installed CLI's own `--version` (run like a model-list command: fixed argv, no stdin, timeout). A newer released version is a *version finding*. It needs no config edit, so it never starts the fixer; it shows `update found: codex 0.173.0`, and with `update_install_clis` on runs the vendor updater (Part 5).
- **Config:** effort levels, flag changes and Claude aliases against the merged registry (builtin, then the update overlay, then the user's `tools.yaml`). A difference is a *config finding*; it starts the fixer.
- **Seen before:** `update-state.json` keeps the last check time and a hash of each finding with its outcome (`installed`, `rejected`, `failed`, `shown`). A finding with the same hash is not acted on or shown again. A new hash (the facts changed) is.

No new finding: `no updates`, and the check is done.

### Part 4: the fixer (Antigravity in the background)

- **Where fixes live:** a separate overlay, `~/.config/rex/tools.update.yaml`, owned by rex. The loader merges builtin, then `tools.update.yaml`, then the user's `tools.yaml`, so the user's own file is never edited and always wins. This needs one loader change (a second overlay path).
- rex starts a normal session through the existing `protocol.NewSession`: `ToolID: antigravity`, model `update_fixer_model` (default: the cheapest listed, today `gemini-4-hydrogen-low`), `Name: rex-update`, `TrustFolder: true`, and a `CWD` that is a fresh staging folder under `~/.local/state/rex/update/<timestamp>/` holding a copy of `tools.update.yaml` (empty if none) and `builtin.yaml` for reference.
- The task (`InitialPrompt`) is built by rex from the **validated fields only**, never from web text: "Edit tools.update.yaml in this folder so rex matches these facts: …". It says to touch only that file.
- It shows as a `rex-update` row on the board, like any session, so the user can attach and watch. It never takes focus.
- **Finished:** agy reports idle, done and blocked all as ready, so rex does not trust the state alone. The fixer is finished when the session is ready and the staged `tools.update.yaml` changed and has not changed for 5 s; rex then ends the session. Ready with no change after 60 s: `update failed: no edit`. Over 10 minutes: `update failed: timeout`.
- **Permissions:** the `rex-update` session always skips agy's permission prompts (`skip_permissions_args`), whatever the `skip_permissions` setting says, so it never stalls waiting on nobody. The daemon starts it internally; no wire field asks for this, so no client can turn it on for another session. The task holds only validated fields, and Part 5 discards anything outside the update overlay.
- **First build step:** spawn agy once in a staging folder and list every file it creates there. Gate rule 1 ignores exactly those (if any), nothing else.

**Cleanup:** when the rex binary's version changes (an upgrade), rex deletes `tools.update.yaml` and runs a check at the next launch, so rex's own built-in fixes are never hidden by an old update overlay. A fix still needed is made again.

### Part 5: gate and apply (plain code, no AI)

The staged `tools.update.yaml` is applied only when all of these pass:

1. Only `tools.update.yaml` changed in the staging folder (any other new or changed file fails, except the agy files found in the first build step).
2. The registry loader accepts it: builtin, the staged file, then the user's `tools.yaml`, with the same validation as daemon start.
3. The diff against the current update overlay touches only: `model_effort`, effort blocks, `model_arg_template`, `prompt_args`, `skip_permissions_args`, `resume` and `install_hint` of `codex`, `claude` and `antigravity`; and `models` of `claude` only (a new alias). Any `models` change for `codex` or `antigravity`, and any change to `command`, `env_pass`, `models_cmd`, `detect`, `trust_*`, `status_env`, or a new tool, fails.
4. No value in the diff holds a URL, a shell metacharacter (`;|&$\`<>`), or a path.
5. A secret scan of the staged file: `trufflehog filesystem --no-verification` (skipped with a logged line if trufflehog is not installed).

Pass: copy the current `tools.update.yaml` to `tools.update.yaml.bak`, swap the staged file in atomically, run the same reload as `rex reload`, show `update installed`. Fail: change nothing, keep the staging folder for reading, show `update rejected: <check>`.

With `update_auto_apply` off, rex stops after Part 3 and shows `update found: <tool> <version>` only.

With `update_install_clis` on (default off), after a version finding (once per finding) rex also runs that tool's own self-updater (`codex update`; `claude update`), never a package manager, and shows `installing update` while it runs.

### Part 6: the corner notice

- One line, right-aligned in the header's top row; the usage meter there yields while a notice shows. Lowercase, no trailing period, at most about 40 cells (cut with `…`).
- Lines: `checking updates`, `no updates` (shown 3 s), `update found: codex 0.173.0`, `installing update`, `update installed` (10 s), `update rejected: <check>` (until the next key), `update failed: <reason>` (until the next key).
- An animated glyph leads the line while work runs; `✓` or `✗` once it ends.
- Color: `update_notify_color`, default yellow, any color the theme accepts.
- Glyph: `update_spinner`, any set `spinner` or `waiting_spinner` offers, plus `custom`, which reads `update_spinner_frames` (a list). Each custom frame passes the existing glyph rule (one printable cell, no control, bidi or zero-width characters). Speed: `update_spinner_ms` (default 120, 50–1000). `reduce_motion` shows the first frame still.

### Settings

Section Features (and config.lua). All apply live except where noted.

| ID | Type | Default |
|---|---|---|
| `update_check` | bool | `true` |
| `update_interval_hours` | int 1–168 | `24` |
| `update_scout_model` | string | `haiku` |
| `update_fixer_model` | string | `` (cheapest agy model) |
| `update_auto_apply` | bool | `true` |
| `update_install_clis` | bool | `false` |
| `update_notify_color` | color | `yellow` |
| `update_spinner` | enum | `orbit` |
| `update_spinner_frames` | list | `[]` |
| `update_spinner_ms` | int | `120` |

Display settings (`update_notify_color`, `update_spinner*`) are allowed in a workspace `.rex/config.lua`; the rest are not.

## Decisions

By the user:
- Approach A: rex asks tools for models, and a daily update agent finds and fixes the rest.
- Checked at rex launch, at most once a day.
- Scout uses a cheap model (Haiku). Fixer is an Antigravity session in the background.
- Notice top right, yellow by default (setting), short and lowercase, with a configurable animated glyph.
- A security check against prompt injection; the steps are done by software as much as possible.
- Vendor updaters off by default with a setting; fixes stay in the local `tools.yaml`, no PR.

- The `rex-update` agy session skips its permission prompts (fully automatic), accepting the risk below.

Calls made in writing this (check these):
- The fixer shows as a `rex-update` board row, not hidden.
- Fixes go to a rex-owned overlay, `~/.config/rex/tools.update.yaml`, merged under the user's `tools.yaml`: still local, no rebuild, and the user's file is never edited. Deleted on a rex upgrade.
- The scout reports no model ids for Codex or Antigravity (detection owns those); for Claude it reports aliases.
- Version baseline is the installed CLI's `--version`. A version-only finding never starts the fixer.
- A finding is acted on once (hash in `update-state.json`).
- The fixer runs in a staging folder; rex, not the fixer, writes the real file.
- Default glyph `orbit` (`◜ ◝ ◞ ◟`), 120 ms per frame.
- Notice durations above.

## Known limits

- An overlay cannot remove a built-in model (models merge by id). Model menus for Codex and Antigravity come from detection instead; a stale Claude alias cannot happen. A removed flag can only be replaced, not dropped.
- An update overlay field replaces the built-in field whole until the next rex upgrade deletes the overlay.
- The fixer has a shell with the user's rights and no prompts. Web text never reaches it, but a misbehaving fixer model could still run commands as the user. Accepted by the user for full automation.
- `codex debug models` is a debug command and may change. If it fails, rex shows the `default` entry and the scout reports the drift on the next check.

## Left to the builder

- Event names on the wire for update progress, and where the daemon keeps the check's state machine.
- The exact wording of the fixed question and the JSON schema, within Part 2.
- How the header top row shares space with the usage meter at narrow widths.
- Tests: the `json_path` filter, the validators, the gate's diff rules (one test per rejected field class), the notice line render (golden), and the once-a-day rule with a fake clock.
