# Glossary

Project-specific terms. Alphabetical. See [index.md](index.md) for documentation map.

## adapter

Output classifier that maps PTY bytes to a session state (`working`, `needs_input`, `done`). Selected per tool in the registry.

## board

TUI kanban view: sessions grouped into Ready, Waiting, Working and Done sections. See [tui.md](tui.md).

## daemon

The `rex-daemon` process. Owns the Unix socket, session store, and one PTY supervisor per session.

## description

One-line activity summary on a session row. Optional. Produced by the local summarizer (Ollama) when enabled.

## expiry

Per-session idle timer (`rex expire`, `rex new -expire`, `expire_after_minutes` for fleet sessions). Once the session has been settled (waiting for review, or exited) and unchanged that long, the daemon **marks it done**, which then clears it after `retire_after_hours`. Paused while the session works or asks a question. Fires once. `expire_after_s` and `expire_from` on the wire.

## fleet

Named label on a session. Groups related work. Set with `rex fleet set` or at spawn time.

## intent

Client message sent to the daemon over the socket. JSON envelope with `kind: "Intent"`.

## long-running badge

Small row column (`▴ 42m`) on sessions that have been `working` without a break for 10+ minutes; color tiers escalate at 30 min, 2 h, 6 h. Driven by `working_since`.

## mark done

User action (`cc`, `rex done`) that schedules a session to be cleared after `retire_after_hours` without stopping it. Called **retire** on the wire (`Retire` / `retire_at`) to keep it distinct from the `done` state. Typing into the session cancels it. The board moves a marked session to Completed with a `done <time>` badge (`retired_at` on the wire).

## name

User-chosen display label shown instead of the slug on the board. Free text, max 64 characters; never a selector.

## overview

One line at the top of the board, the `:overview` overlay and `rex overview`: which sessions need you, which are ready for review, which failed, work or finished. The counts and lists come from rules over session fields; only the one-line headline is written by the local summary model, when `overview_enabled` is on. Not the `fleet` label. See [tui.md](tui.md).

## ready for review

An overview bucket: a session that is `done` and not marked done, or a Claude session that finished a turn (`wait_reason: review`) and whose last line is not a question. See [tui.md](tui.md).

## registry

Merged tool catalog: embedded `builtin.yaml` plus optional `~/.config/rex/tools.yaml`.

## selector

Argument that identifies one session: full UUID, exact slug, or hex short id (prefix match on session id).

## session

One agent child process with metadata (`meta.json`) and an append-only transcript (`transcript.log`).

## short_id

Display id derived from the session UUID (typically four hex characters).

## slug

Human-readable session handle (kebab-case) used as a selector. Unique across every session the daemon holds (any state, until removed): `NewSession` and `Rename` to a slug another session uses are rejected with `bad_intent` (`slug "x" already in use by <short_id>`). No whitespace or control characters. Sessions restored from an older daemon may still share a slug; selectors then report ambiguity (use the short id, or rename one). For a free-text label use **name**.

## snapshot

Full session list sent to a client immediately after `Hello`.

## soundset

Named set of UI sounds (`factorio`, `evangelion`, `bell`, `chiptune`, or `off`).

## store

In-memory session map inside the daemon. Authoritative while the daemon runs.

## summarizer

Background worker that calls Ollama to update session descriptions.

## tool

Registry entry for an agent CLI (`tool_id`, command line, models, state detection).

## transcript

Raw PTY output appended to `transcript.log` under the session directory.

## TUI

Terminal UI started by `rex` with no subcommand.

## UDS

Unix domain socket. Carries newline-delimited JSON. Default path: [paths.md](paths.md).

## wizard

Interactive first-time setup (`rex setup`), or, with `new_agent_page` off, the popup flow that starts a session from the TUI. By default new sessions start from the new-agent page.
