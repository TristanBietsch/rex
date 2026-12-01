# New-agent page: analysis of the current design

The page `n` and `:new` open (`internal/surface/tui/newagent*.go`, on by
default through `new_agent_page`). Seven steps: agent, model and effort,
skills, task, context, trust, summary.

Sources: the golden renders of every step (`testdata/golden/newagent_step_*.txtar`
at 120x40, 80x24, 50x20 and 40x12), a live run in an isolated rex (temp HOME,
own socket, no real sessions) at 120x40, 80x24 and 56x22, the page's help
overlay, and the board, settings and help goldens for comparison.

Severity: high makes the page look broken or slows every launch, medium
hurts on some steps or sizes, low is polish.

## Top 5

1. Content sits in the top-left corner and leaves most of the screen blank.
   The task step does the opposite: a box that fills every row.
2. The body looks like no other screen in rex. The board uses sections and
   settings and help use a sidebar. This page reads like a shell installer log.
3. Nothing on the screen stands out. The question for the current step is
   drawn in dim grey, so it is the hardest line to see.
4. The page opens on "step 4/7". The digit keys meant for jumping to a step
   type into the task instead.
5. There are 24 key bindings, and the same key does a different thing on
   each step.

## Layout and spacing

| # | Sev | Problem | Where / evidence | Why it hurts |
|---|-----|---------|------------------|--------------|
| L1 | high | Content hugs the top-left and the rest is empty | 120x40: agent uses 13 of 40 rows, model 11, skills 9, trust 15; 23 to 29 blank rows under each | Content is cramped while most of the screen is empty, so the page looks unfinished |
| L2 | high | The task editor fills the whole screen | 120x40 task: a 110-column box 27 rows tall for a one-line task | The box is the loudest thing on the screen and says nothing; the answers above it shrink to a footnote |
| L3 | med | A fixed 6-column indent at every width; values pushed to the far edge | context rows: file name at column 13, its size at column 118 | The eye travels 100 columns to pair a name with its size |
| L4 | med | Finished steps pile up above the current one | trust step: 5 finished lines above the question; the question moves down each step | You hunt for the question on every screen. At 40x12 the pile pushes the `ask` option off the trust step |
| L5 | low | The summary drops the pile layout | summary golden vs the six steps before it | The last screen has a different structure from the rest |

## Visual hierarchy

| # | Sev | Problem | Where / evidence | Why it hurts |
|---|-----|---------|------------------|--------------|
| V1 | high | No hierarchy: the step name, its question and the options share one size and weight | `› trust    trust this folder?`: the question is `FgDim` (#8B91A1); the step name gets only a thin `BgSel` highlight | The most important line on the screen is the least visible |
| V2 | med | Six different ways to mark something | `✓` `–` `›` `▸` `[x]` `( )` `(•)` `[max]` plus agent glyphs `✻ ❀ ⌂ ◮ ⍁` | `▸`, `(•)` and `[max]` all mean "selected", each drawn differently |
| V3 | med | Effort is a second control on the model step | `effort  low  medium  high  xhigh  [max]`; `j/k` picks the model, `h/l` the effort | Two controls with two pairs of keys on one screen. Brackets alone mark the choice |
| V4 | low | The task box is the only boxed widget on any rex page | square `┌┐` box; the board has none and settings and help use pane rules | A one-off look that matches nothing else |

## Flow and steps

| # | Sev | Problem | Where / evidence | Why it hurts |
|---|-----|---------|------------------|--------------|
| F1 | high | Opens in the middle: `step 4/7`, with steps 1 to 3 already filled | live: `n` opens on the task | It feels like you skipped something. A new user never sees the agent choice. The fast path is right, but it is framed as step 4 of 7 |
| F2 | high | Seven full screens for what is usually one sentence | optional skills, context and trust steps each take a screen and an `enter` | Every launch walks past screens with nothing to decide. In a folder that is not a project, the trust step offers one forced option (`ask`) |
| F3 | med | `esc` does five different things | docs: close the innermost element, back to the summary after a jump, close on the step the page opened on, else back a step. Live: `ctrl+g` to agent, then `esc esc` closed the page instead of going back to the summary | You cannot predict what `esc` will do. The footer shows `esc close` on one visit to a step and `esc back` on the next |
| F4 | med | Context is added in two places | `@`, paste and `ctrl+o` work on the task step; the list lives on the context step; the import picker replaces the task editor | Unclear where context belongs, or where to find what you added |
| F5 | med | The summary is a wall of rows with debug output | 9 key/value rows, context sub-rows, a slug and a `$ rex new …` line cut off mid-path at every width | Reviewing should take one glance. The command line and the slug are internals |
| F6 | low | Steps that do not apply still show | `– skills   not available` in the pile and in the summary | Noise about features you did not ask for |

## Keys

| # | Sev | Problem | Where / evidence | Why it hurts |
|---|-----|---------|------------------|--------------|
| K1 | high | Digit keys type into the task | live: on the task step, `7` then `2` added `72` to the task text | The page opens on the task, so the `1` to `7` jump never works from where you start, and it changes your text without a word |
| K2 | high | 24 bindings, and keys change meaning per step | help overlay: 24 rows. `enter` means next, preview, launch or edit row; `space` toggles or picks; `e` edits a row while `ctrl+e` opens the editor; `x`/`d`/`delete` all remove | Too much to learn for a form you fill in many times a day |
| K3 | med | The footer drops hints at narrow widths and reorders them | 56 cols: `@ file`, `ctrl+o import` and `tab next` disappear with no `? more`; model at 50 cols: `j/k model · esc back · ? help · / filter` | The main action moves around, and lost keys are not signposted |
| K4 | low | Trust has hidden shortcuts, and `enter` does not pick | `ctrl+t` / `ctrl+a` change trust from any step; on the trust list `enter` moves on and never picks, only `space` does | A radio list where `enter` ignores the highlighted row surprises people |

## Wording

| # | Sev | Problem | Where / evidence | Why it hurts |
|---|-----|---------|------------------|--------------|
| W1 | med | Config keys and internals in the UI | `auto_trust_dirs`, `slug`, `prompt 50 B of 96 KB`, `paste 1`, `effort xhigh` | Reads like a debug screen |
| W2 | low | Mixed voice in step prompts | "pick an agent", "what should it do?", "review, then launch", "add files or paste (optional)" | Each step sounds different |
| W3 | low | The task placeholder sits on the line under the cursor | empty task: cursor on row 1, "describe the task…" on row 2 | Looks like a stray blank line |

## Narrow sizes and errors

| # | Sev | Problem | Where / evidence | Why it hurts |
|---|-----|---------|------------------|--------------|
| N1 | med | The task editor wraps mid-word | 50x20: `see the pa` / `ste.`, `[` / `paste 1 · 38 lines]` | Your own text is hard to read back |
| N2 | med | Errors are cut off | 40x12: `✗ launch failed: the daemon answered that the session cap i…` | The cause of the failure is the part that gets cut |
| N3 | low | Options are cut off | 40x12 trust: `always: saves ~/dev/rex to au…` | You cannot read what a choice does before picking it |

## Consistency with the rest of rex

| # | Sev | Problem | Where / evidence | Why it hurts |
|---|-----|---------|------------------|--------------|
| C1 | high | The body language matches no other screen | board: UPPERCASE bold section titles (`READY  1`) with calm rows. Settings and help: a `SECTIONS │ rows` sidebar with values right-aligned. New agent: a lowercase installer log | Header and footer are shared (`pageHeader` / `pageFooter` in `page.go`); the body is the odd one out |
| C2 | med | The selected row looks different | settings: a full-width `BgSel` bar plus an accent `▸`. New agent: the background covers only the text (`this session only`), and the current step's label gets one too | The same idea is drawn two ways |
| C3 | low | Title case changes inside the page | step names are lowercase; the import picker's `IMPORT` is uppercase, like the board's sections | The page mixes two title styles |

## What works (keep it)

- The shared header and footer: `∴ REX › NEW AGENT`, folder, step count, hint row.
- The fast path (`n`, type, `enter` … launch) and a draft kept across closes.
- Real data: installed agents, models the tool reported, the exact folder a
  trust choice covers, the prompt size against the cap, the secret-file check.
- Accessibility: every state has a glyph or a word besides its color, and the
  high-contrast and ansi themes render correctly.
- Golden tests of every step at four sizes. A redesign can reuse that harness.

## What the redesign has to solve

1. Fill the page on purpose: one centered column with blank rows between
   groups, and a task editor sized to the text.
2. Make one thing loudest on each page: the question, then the choices, then
   the hints.
3. Use the board's and settings' visual language: section titles, the
   full-width selection bar, one marker system.
4. Keep the fast path without "step 4/7". Optional steps cost nothing
   when you skip them.
5. Use a small, stable key set: `enter` confirms, `esc` goes back, and step
   jumps never type into text.

Separately: the old popup wizard's golden (`wizard.txtar`, 80x24) shows a column
of `…` along its right edge, which looks like a width bug. It is out of scope
here.
