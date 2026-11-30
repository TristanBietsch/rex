# Loop workflows

A **loop** runs one agent session again and again until a goal is met. rex
sends your prompt, waits for the agent to finish its turn, runs a check you
wrote, and sends the follow-up prompt if the check does not pass yet. The
daemon owns the loop, so it keeps going when the TUI is closed.

Loops need an agent that **reports why it is waiting**, so that a permission
prompt can never be mistaken for a finished turn. That is Claude Code (its
hooks) and the tools that report their status over OSC 7501. Any other tool is
refused at `rex loop start` with `loops need an agent that reports why it is
waiting (Claude hooks or OSC 7501 status); <tool> can't, so a loop could answer
its permission prompts`. A tool qualifies when its adapter reports a wait
reason; there is no list.

Only the **repeat** kind exists. Chains of steps (plan, build, review) are
planned, not built. Drive loops from the board (see "On the board" below) or
with `rex loop` ([cli.md](cli.md)). A loop's session is an ordinary session
on the board, with its loop id and turn in `loop_id` and `loop_iter`.

## On and off

Loops are on by default (since 2.1.0). Settings → Features → *Loop workflows*, or
`rex config set loops false`, turns them off. Off means: no loop runs, no loop file is read,
nothing is written under `~/.local/share/rex/loops`, and `rex loop` exits 5
with `off: enable in Settings → Features (rex config set loops true)`. The
daemon reads the setting at every request and follows changes within about
5 s. Switching it off pauses every live loop.

## The loop file

`~/.config/rex/loops/<name>.yaml`. `rex loop new <name>` writes a commented
starter (mode 0600) and opens `$EDITOR` when you run it in a terminal.

```yaml
name: fix-until-green        # must equal the file name
kind: repeat                 # the only kind
tool: claude
model: sonnet
# effort: high
# cwd: /absolute/path        # else `rex loop start -cwd`, else the current folder
prompt: "Run make check and fix the first failure. Stop when it passes."
# followup_prompt: "Run make check again and fix the next failure."   # default: prompt
until:
  check: ["make", "check"]   # argv list, run in the session folder
  check_timeout: 15m         # default 15m, at most 2h
  # marker: '<promise>DONE</promise>'
  max_iterations: 8          # default 10, 1 to 100
  max_minutes: 120           # default 120, 1 to 1440
```

Rules the validator enforces (an invalid file is never run):

- `name` is lowercase letters, digits, `.`, `_`, `-` (at most 64) and equals
  the file name. `kind: chain` is refused as not supported yet.
- `tool` and `model` are required. `cwd`, when set, is absolute without `..`.
- `until` needs a `check`, a `marker`, or both.
- `check` is a **list** of arguments, never a shell string. `check: make check`
  and `check: ["make check"]` are refused. The command runs directly, with no
  shell, in the session folder. To use a shell, write it out yourself
  (`["sh", "-c", "..."]`): that is your choice and your file.
- `marker` is a regex that must match a **whole line** of the agent's output
  (surrounding spaces ignored). A sentence that quotes the marker ("I will
  print DONE when finished") does not match. Claude Code prints its text after
  a bullet, so match the bullet too: `'(?:[●⏺] )?<promise>DONE</promise>'`. The
  marker may not match an empty line or any line of your own prompts (the
  agent echoes them).
- The caps above are enforced; unknown keys are errors.

Files are read only from `~/.config/rex/loops/`. A **symlink**, a file that
is not yours, and a **group- or world-writable** file are refused, because
the file decides what the daemon runs (`chmod 600` fixes the last one). The
daemon copies the validated definition into the loop's state, so editing the
file later does not change a loop that already started.

## On the board

With `loops` on, a loop's session row starts its text with the loop marker
(`↻`, one cell; a theme can change it with `glyphs: loop:`), the turn and the
cap, and the loop's state:

```
 ⠋  fixer   ↻ 3/8 running · make check green
 ⚑  docs    ↻ 2/5 paused: needs you · tidy the docs
```

States read `running`, `paused` (with why: `needs you`, `you typed`, `daemon
restarted`, `session ended`, `state changed`, `send failed`, `loops off`; a
bare `paused` is your own pause), `done`, `capped: max iterations` or
`capped: max minutes`, `failed` and `stopped`. A finished loop keeps its
chip until the daemon deletes it (7 days); after that the row shows the turn
alone (`↻ 3`). With `loops` off no row shows a marker.

| Key | Command | What it does |
|---|---|---|
| `p` | `:loop pause [sel]` / `:loop resume [sel]` | `p` pauses the selected row's loop, and resumes it when it is paused. Pausing leaves the session running |
| `x` | `:loop stop [sel]` | Ends the loop for good after a `y` / `N` question. The agent keeps running; rex only stops re-sending |
| `L` | `:loops` | Lists the loops |

`sel` is a session (short id, slug or full id); with none, the selected row.
A row that is not a loop session says so on the status line, and a loop that
already ended only gets a notice. Pause and resume ask nothing: they are
cheap to undo. With `loops` off the keys and commands answer `off: enable in
Settings → Features (rex config set loops true)`, and the help overlay marks
their rows `(off)`. An old daemon answers a loop key with `rex-daemon is older
than rex and does not support PauseLoop; restart it with 'rex daemon
restart'`.

**The loops overlay** (`L` or `:loops`) lists every loop the daemon knows,
live ones first, newest first in each group:

```
 › ↻ fix-until-green  running            3/8  12m/120m  check exit 1
   ↻ tidy-docs        paused: needs you  2/5  5m/60m    no check yet
```

Columns: name, state, turn over `max_iterations`, running time over
`max_minutes` (a running loop's time keeps counting between daemon updates;
a paused loop's is frozen), and the last check (`no check yet`, `check
passed`, `check exit N`). The selected loop's notice (a cap reached, a
shared folder) shows under it. `j`/`k` select, `p` pauses or resumes, `x`
stops (after the question), `enter` selects the loop's session on the board,
`esc` or `q` closes.

## What happens in a loop

1. `rex loop start <name>` spawns the session through the normal spawn path
   (so `auto_trust_dirs`, `skip_permissions` and the concurrency cap apply)
   with `prompt` as its first prompt. That is turn 1.
2. A **turn ends** when the session reports a finished turn (a Claude Code
   `Stop` hook, `wait_reason` `review`) and its last line is not a question.
   Nothing else counts: a session that does not say why it is waiting is never
   treated as finished.
3. The daemon looks for a whole-line marker in the session's latest output
   (the agent's echo of your own prompts is ignored, even when the terminal
   wrapped it), then runs `check` in the session folder (own process group,
   killed with its children at `check_timeout`, output captured to the loop
   log, at most 64 KiB per run). **Check exits 0, or the marker matches: the
   loop is `done`.** A check that times out counts as not passed; one that
   cannot start (command not found) ends the loop as `failed`. A check that
   exits 0 but leaves a child holding its output counts as passed, and the
   child is killed.
4. Otherwise, if `max_iterations` turns have run, the loop is `capped` and
   says so (`notice`). Else, if the session **still** sits at a finished turn
   (the daemon looks again right before sending, because the agent or you may
   have moved on while the check ran), `followup_prompt` is typed into the
   session and the turn counter goes up. If it is working or at a prompt
   instead, nothing is sent and the loop waits for the next turn end.
   `max_minutes` of **running** time (pauses and daemon downtime do not count)
   also ends the loop as `capped`; nothing is sent once those minutes are
   spent, not even for a turn end already in line, and a loop resumed over its
   limit is capped at once. A capped, stopped or done loop leaves its
   session running.

States: `running`, `paused`, `done`, `capped`, `stopped`, `failed`.

## It never answers for you

- **A permission or a question pauses the loop.** If the session needs input
  for any reason other than a finished turn (an approval, a question, or a
  last line ending in `?`), the loop pauses (`needs_input`), the session
  shows in Needs you, and rex sends nothing. When you answer and the agent
  finishes its turn, the loop carries on by itself.
- **Switching the feature off never kills an agent.** Loop sessions belong
  to the daemon like any session; turning `loops` off pauses the loops
  (`feature_off`) and leaves the sessions running.
- **Your keystrokes win.** Any input a client sends to the session
  (typing in an attached terminal, `rex reply`, `rex send`; not the automatic
  redraw nudge) pauses re-sends (`user_input`) until the agent has worked and
  gone idle again. If you type a draft and never send it, the loop waits;
  `rex loop resume` ends the wait. The text, the delay and the Enter of a
  loop's prompt are sent under a per-session lock that your keystrokes also
  take, so they never interleave. The text and Enter go to the session as one
  unit on its single PTY writer, so no client byte, Lua send or terminal
  status reply (OSC 7501) is written between them. The daemon checks the
  session again right before the text and again right before the Enter: if a prompt appeared or
  you typed in between, the Enter is not sent, the loop pauses
  (`state_changed`, or `user_input`) and the text it typed stays in the
  input box, so clear it before you answer.
- **Lua input is not your input.** `rex.send` from `init.lua` goes through the
  same lock (it never lands inside a loop's send) but does not count as you
  typing, so a loop does not hold back for it. A Lua hook that types into a
  loop's session is a script you wrote; keep it off loop sessions.

## Limits and restarts

- At most **2** loops are live (running or paused) at once; a third
  `rex loop start` fails with `too many loops`. Starting a loop in a folder
  another live loop uses gives a notice, since they may edit the same files.
- Loop state is `~/.local/share/rex/loops/<id>.json` (0600) and the log
  `<id>.log`. Finished loops are deleted after 7 days.
- **A daemon restart leaves every loop paused** (`daemon_restart`), never
  resumed, including loops that were only waiting for you. `rex loop resume
  <id>` respawns the session in place when its tool can resume (the same rule
  as `rex resume`). It never types into an idle session on its own: it
  continues at a finished turn it already shows, otherwise at the agent's next
  real turn end. After a restart the respawned agent is idle and shows no
  reason, so give it a nudge (`rex reply`) for the loop to pick up.
- A turn shorter than the daemon's state poll may be missed; the loop then
  waits until the next turn. `max_minutes` still ends it.

See also: [cli.md](cli.md#rex-loop), [protocol.md](protocol.md), SECURITY.md.
