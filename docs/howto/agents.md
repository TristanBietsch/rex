# Drive rex from an agent

rex has a mode for LLM agents: one line per record, no color, no prompts,
one error line on stderr. It turns on by itself inside Claude Code (a Bash
tool call, where `CLAUDECODE=1` and stdout is not a terminal) and with
`REX_AGENT=1` or `--agent` anywhere else.

## Let the agent find the card

`rex agent-help` prints a card of about 30 lines: the line format, exit
codes, the commands to read and write with, and the interactive ones to
avoid. `rex --help` prints the same card in agent mode.

## Agents that rex starts

This page is for agents you run yourself, outside rex. An agent that rex
started cannot use rex: the daemon refuses every command from inside a
rex session, and from anything the agent runs, with exit `6`
(`in_session`). See [SECURITY.md](../../SECURITY.md).

## Cloud agents

A cloud agent runs on Anthropic's infrastructure, not on your machine. rex cannot drive it: the daemon socket is local and the agent has no PTY here. Start it as a cloud scheduled task from Claude Code and follow it through its run log.

Use the cloud for a task that stands alone: a read-only probe, an analysis of a GitHub repo, anything that needs no local files. Use a local rex session when the task needs your files, a worktree or a skill from your library.

1. Run `/schedule` in Claude Code and describe the task. Name the environment (Default), the model and any repos. Write the prompt so it works with no other context, because the cloud agent starts empty.
2. Confirm the run time. A one-time run takes a UTC time in the future.
3. After it fires, read the result with `list_runs` and `get_run_log` through the same skill, or open the link `/schedule` prints.

Check these before you rely on it:

- Cloud sessions count against your plan's usage limits. There is no separate VM charge.
- Organizations with zero data retention, HIPAA or customer-managed encryption keys cannot use them, and neither can sessions on Bedrock or Vertex.
- Cloning and pull requests need GitHub. A repo on another host goes up as a git bundle and cannot be pushed back.
- The Default environment has limited network access.
- Do not use the Agent tool's `isolation: "remote"` to reach the cloud. In testing it ran on the local machine.

rex marks every session of a daemon that itself runs in a cloud environment (`CLAUDE_CODE_REMOTE=true`), and the board shows `☁` on those rows. See [tui.md](../tui.md#row-columns).

## Paste into your CLAUDE.md or AGENTS.md

rex never writes to your files. This snippet is enough:

```md
## Supervising coding agents with rex

Run `rex agent-help` once for the usage card. Output is one `kind key=value`
line per record and ends in `ok cmd=<c> …` on stdout; an error is one
`error code=N kind=K msg=… hint=…` line on stderr. Read with `rex ls`,
`rex status`, `rex log <sel> -n 50`; wait with `rex wait <sel> -until
needs_input -timeout 10m`; start with `rex new -tool claude -model opus --
"<prompt>"`; answer with `rex reply <sel> -- "<text>"`. Destructive commands
need `-force`/`-yes` (`rex rm <sel> -force`). Never run bare `rex`,
`rex attach` or `rex setup` without `-yes`: they are interactive and exit 5
here. `rex errors -n 5` shows why a recent command failed.
```

## Guard an agent that drives rex

An agent you run can use every rex command you can. To have Claude Code
ask you before it deletes sessions or types into one that is not its own,
add `rex hook pre-tool-use` as a PreToolUse hook, in `.claude/settings.json`
or in a skill's `hooks` frontmatter:

```json
{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [{ "type": "command", "command": "rex hook pre-tool-use -own mgr- -strict" }]
      }
    ]
  }
}
```

The hook reads every rex call in the Bash command line, including those
inside pipes, `&&`, `$(…)`, loops and `bash -c` or `eval` strings, and
the strictest decision wins:

| Calls | Decision |
|---|---|
| Reads: `ls`, `status`, `log`, `wait`, `export`, `-h`, `prune -dry-run` | pass |
| `rm`, `prune`, `done`, `complete`, `archive`, `undo`, `redo` | ask |
| `expire <sel> <duration>` and `new -expire <duration>`: an expiry ends the session later, even the caller's own | ask |
| `reply`, `send`, `name`, `rename`, `resume`, `undone`, `expire <sel> off`, `fleet set` to a session outside the `-own` fleet | ask |
| `reply` or `send` to a session showing a permission prompt or a question | ask |
| A selector it cannot resolve or that is not the first argument, a `-socket`, an unknown command | ask |
| A shell reading a script, stdin or a heredoc, `source`, or a command name from a variable, glob or brace pattern, in a line that mentions rex | ask |
| `ssh`, `watch`, `script`, `parallel`, `su`, `env -S` or `flock -c` with rex in its arguments (they hand a shell one string), and `fleet` with anything but a spelled-out `set` or `unset` as its subcommand (a flag, `$x`, a pattern, an unknown word) | ask |
| A rex call behind a wrapper (`setsid`, `strace`, `taskset`, `chroot`, `systemd-run`, `tmux`, `screen`, or any command not known to only read its arguments) | as if the wrapper may add arguments: writes ask |
| Inline interpreter code (`python -c`, `perl -e`, `node -e`, `ruby -e`, `awk`, `sed`, `pwsh`, `Rscript -e`, `osascript -e`, `deno eval`) with rex in its arguments; with `-strict`, any inline code | ask |
| A command run from an option (`git -c core.pager=…`, a `!` alias in git or gh, `vim -c`/`+cmd`) that mentions rex; with `-strict`, any such option | ask |
| `new` without `-fleet <own prefix>…`, or with `-trust` | deny |
| `daemon stop`, `reload`, `upgrade`, `update`, `uninstall`, `setup`, `trust`, `config set`, `loop start`, `attach`, the board, `rex-daemon`, `pkill`/`killall` of rex | deny |

`-strict` asks for every command the hook cannot read (a shell running a
script or stdin, `source`, a command name built at run time, inline or
stdin interpreter code), not only in lines that mention rex; a name such
as `${x}ex` gets past the default. It also asks whenever a command other
than rex takes rex in its arguments, which covers ways to run a command
that no rule lists (`rg --pre`, `git rebase -x`, `sort
--compress-program`). Use it for an agent whose job is driving rex: plain
`rex …` calls and scripts run by path still pass.

`ask` makes Claude Code show you a permission prompt even in its
auto-approve modes. Without `-own`, every session counts as the agent's:
only the prompt rule and the destructive and admin rules apply.

The hook asks the daemon for the board only when a call names a session;
if the daemon cannot be reached, those calls ask. It reads `rex new` with
rex new's own flag set, and it takes the stricter reading wherever rex or
the shell could read a line differently. It is a guard against mistakes,
not a sandbox: it cannot see a rex call in a script file run by a line
that does not mention rex, behind a variable set in an earlier command,
or in another program. See
[SECURITY.md](../../SECURITY.md).

## Exit codes

`0` ok, `1` error (also `rex status` when a session needs input), `2` not
found, `3` ambiguous selector, `4` daemon not running, `5` bad arguments,
`6` refused (needs `-force`/`-yes`, or run from inside a rex session),
`7` timeout.

## Turning it off

`REX_AGENT=0` for one run; `cli_agent_auto: false` in Settings, Features to
stop the automatic switch; an explicit `-o text` or `-o json` always wins.
See [../cli.md](../cli.md#agent-mode).
