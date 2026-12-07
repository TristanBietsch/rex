# Proposal: Muse as a rex agent

Date: 2026-12-06. Nothing was installed or run. Muse behaviour below comes from documents, not a live session.

## Recommendation

**Add later, about 1.5 days.** The fit is good: Muse reports state on OSC 7501, which rex already reads, and it can list its own models. Two things come first:

1. The owner decides whether to pay Meta. Muse bills outside the Claude and ChatGPT subscriptions.
2. Someone with a Muse login captures the real screens (trust dialog, working, approval, signed out, exit) and tests the flags. R02 did this before writing any entry.

## 1. What Muse is

"Muse" here is **Muse Code**, Meta's terminal coding agent ([overview](https://dev.meta.ai/docs/muse-code)). The local superpowers `muse-tools.md` only maps tool names (`read_file`, `bash`, `subagent_spawn`, ...). Matching it to Muse Code is an inference.

| Item | Finding |
|---|---|
| License | CLI license not found. SDK `@muse-code/sdk` is MIT ([npm](https://registry.npmjs.org/@muse-code/sdk)) |
| Platforms | macOS, Linux, Windows ([overview](https://dev.meta.ai/docs/muse-code)) |
| Install | `curl -fsSL https://dev.meta.ai/install.sh \| bash`; Windows `irm https://dev.meta.ai/install.ps1 \| iex` ([overview](https://dev.meta.ai/docs/muse-code)). Not run |
| Version | 1.4.25 ([changelog](https://dev.meta.ai/docs/muse-code/changelog)). CLI release date not found; the SDK of the same number was published 2026-11-21 (npm) |
| Billing | Meta subscription or pay-as-you-go `META_API_KEY` ([auth](https://dev.meta.ai/docs/muse-code/auth), [subscriptions](https://dev.meta.ai/docs/muse-code/subscriptions)). No Claude or ChatGPT sign-in found. **So yes, it bills separately** |
| Price (third party, unconfirmed) | $5 / $15 / $50 / $200 per month ([aipricing](https://www.aipricing.guru/muse-code-subscription-pricing/)); API $1.25 in, $4.25 out per M tokens ([codersera](https://codersera.com/blog/how-to-install-muse-code-cli-2026/)) |

## 2. CLI surface

Doc pages are under `https://dev.meta.ai/docs/muse-code/`. "3P" means third party.

| Need | Muse | Source |
|---|---|---|
| Interactive | `muse` | [overview](https://dev.meta.ai/docs/muse-code) |
| Initial prompt | `muse "<prompt>"` stays interactive: **verify** | 3P codersera |
| Headless | `muse exec "<prompt>"`, `--json` for JSONL | [extending](https://dev.meta.ai/docs/muse-code/extending) |
| Model flag | `--model <id>`; ids include `muse-spark-1.2` (CLI default) | [configuration](https://dev.meta.ai/docs/muse-code/configuration), [models](https://dev.meta.ai/docs/models) |
| List models | `muse exec --list-models`, one id per line | [changelog](https://dev.meta.ai/docs/muse-code/changelog) 1.4.24 |
| Effort | `--reasoning-effort`, up to `max`/`ultra`, default `high`; Meta rejects `none` | [configuration](https://dev.meta.ai/docs/muse-code/configuration) |
| Resume | `muse resume <uuid>`, `--resume`, `--continue`. No documented way to preassign an id | changelog; 3P [AgEnD](https://github.com/songsid/AgEnD/pull/827) |
| Trust | First open asks; saved per workspace root. `--trust-workspace` skips it; whether it is saved is not stated | [permissions](https://dev.meta.ai/docs/muse-code/permissions) |
| Status | OSC 7501 working / waiting / idle, also in tmux | [changelog](https://dev.meta.ai/docs/muse-code/changelog) |
| Hooks | Claude-like events (`SessionStart`, `PermissionRequest`, `Stop`, ...); configured in `~/.config/muse/settings.json` or `.muse/hooks.json`. No per-run flag found | [extending](https://dev.meta.ai/docs/muse-code/extending) |
| MCP | `mcp_servers` in settings.json; a failed server aborts by default | [extending](https://dev.meta.ai/docs/muse-code/extending) |
| Permissions | `--approval-mode on-request\|untrusted\|never`, `--disable-approval`, `--disable-sandbox`, `--yolo`. Default profile is Auto-review | [permissions](https://dev.meta.ai/docs/muse-code/permissions) |

**Status choice.** rex gives `claude` hooks injected per spawn with `--settings` (`internal/daemon/adapter/adapter.go:49-54`, only `claude` format; `docs/registry.md:95-121`). Muse has no per-run hook flag that we found, so hooks would mean writing the user's global config. Use the other path, like `qwen` and `grok`: `kind: heuristic` plus `status: osc7501` (`docs/registry.md:88-93`), with footer regexes as fallback, as `codex` and `cursor` rely on entirely (`builtin.yaml:111-116`, `390-394`).

Screen strings, 3P and unverified: working `esc to interrupt`; approval `Would you like to run the following command?` ([AgEnD 3588](https://github.com/songsid/AgEnD/issues/3588)); trust `Do you trust this workspace?`; idle composer `Type @ to search` ([ntm 354](https://github.com/Dicklesworthstone/ntm/issues/354)). The composer stays visible while working, so `busy_regex` is required.

## 3. Adding it to rex

### Draft entry for `internal/catalog/registry/builtin.yaml` (after `grok`, line 456)

Untested. Fields follow `docs/registry.md:54-77`.

```yaml
  - id: muse
    name: "Muse Code"
    category: paid
    enabled_by_default: true          # gated on installed + extra_agents
    command: ["muse"]
    env_pass: []                      # no META_API_KEY: avoids surprise API billing
    install_hint: "see https://dev.meta.ai/docs/muse-code"
    prompt_args: ["{prompt}"]         # verify it stays interactive
    skip_permissions_args: ["--disable-approval"]   # keeps the sandbox; not --yolo
    detect:
      kind: heuristic
      prompt_regex: "Type @ to search|Would you like to run the following command\\?|Do you trust this workspace\\?"
      busy_regex: "esc to interrupt"
      idle_ms: 1200
      status: osc7501
    status_env: ["MUSE_CONTRIBUTOR_MODE=0", "MUSE_NO_AUTO_UPDATE=1"]
    # login_regex: from capture
    # resume: from capture
    models_cmd:
      args: ["exec", "--list-models"]
      parse: lines
      id_regex: "^(\\S+)$"
      timeout_ms: 8000
    model_arg_template: ["--model", "{model}"]
    model_effort: &museEffort         # or repeat the block, as grok does
      options: [low, medium, high, xhigh, max]
      default: high
      arg_template: "--reasoning-effort={value}"
    icon: "?"                         # pick in build; glyph tests enforce the rules
    color: "#0866FF"
    models:
      - id: default
        name: "Default model"
        effort: *museEffort
```

Notes:

- `status_env` is meant for turning on the status channel (`docs/registry.md:65`). Using it for privacy switches works mechanically but stretches its purpose. `MUSE_NO_AUTO_UPDATE` is 3P only.
- No `trust_args`: rex never saves trust globally for `grok` or `cursor` (`docs/registry.md:248`). Do the same until `--trust-workspace` is shown to be session-only. No `trust_prompt` either; the user answers once.
- `resume`: likely `args: ["--resume", "{id}"]` with a `capture_regex` for the exit line. rex needs a canonical UUID (`docs/registry.md:214`); Muse uses UUIDs.

### Other files

| File | Change |
|---|---|
| `internal/catalog/registry/models.go:283-288` | add `muse` to `ExtraAgentIDs` and comments. This also covers `setup/agents.go:39-46`, `tui/tool_pickers.go:80-81`, `tui/filter.go:45-59`, `tui/setup_wizard.go:292-299` |
| `internal/catalog/settings/registry.go:323-330` | name Muse in the `extra_agents` and `model_autodetect` help |
| `internal/surface/tui/attach.go:126`, `internal/surface/cli/session/attach.go:54` | add `muse` to the repaint maps (if it is a full-screen TUI) |
| `internal/surface/cli/setup/doctor.go` | check the tool row appears (R02 follow-up commit `67f052ff`) |
| Tests: `registry/builtin_agents_test.go`, `glyphs_test.go:45`, `loader_test.go:47`, `models_test.go`, `daemon/adapter/builtin_tools_test.go` | entry, glyph, id list, model-list fixture, idle/busy/approval fixtures |
| TUI goldens (`wizard_all_agents`, `wizard_models`, `newagent_step_agent`, `settings`) | regenerate where they change |
| `docs/registry.md:129-135, 162, 239-268`, `docs/settings.md:159-160`, `docs/tui.md`, `docs/cli.md:679`, `README.md:3`, `CHANGELOG.md` | document |

No change to the wire protocol, loader or adapters is expected.

**Overlay.** `tools.update.yaml` is not the way to add Muse: the update agent rejects any new tool (`docs/plans/update-agent.md:111`). For a trial with no code change, put a full entry in `~/.config/rex/tools.yaml` (merged last, `docs/registry.md:41-52`). `enabled_by_default` does not merge from there, and Muse would not be gated by `extra_agents`.

**R02 precedent.** Merge `3d23dba5` (72 files) added `qwen`, `cursor`, `grok`; its plan is `docs/plans/r2/R02-more-agents-model-detect.md` at that commit (no longer in the tree). Most of that size was new machinery (OSC 7501, `models_cmd`, installed detection) that Muse reuses.

**Model auto-detect: yes, on paper.** `muse exec --list-models` fits `models_cmd` with `parse: lines` (`docs/registry.md:145-160`). To check: it finishes within the timeout, prints nothing else on stdout, and fails cleanly when signed out.

## 4. Risks

**Security and privacy**

- **Training on your code.** Subscriptions default to Contributor mode, which lets Meta train on prompts, code and files, and a new computer's first interactive session turns it on ([subscriptions](https://dev.meta.ai/docs/muse-code/subscriptions)). The draft sets `MUSE_CONTRIBUTOR_MODE=0` for rex sessions. Also turn it off in Muse itself.
- **Telemetry** and web search are on by default. Telemetry is off only with `telemetry.enabled: false` in `settings.json` ([configuration](https://dev.meta.ai/docs/muse-code/configuration)); rex should not edit that file.
- **`--yolo`** removes approval and sandbox and trusts the workspace, which loads the checkout's instructions ([permissions](https://dev.meta.ai/docs/muse-code/permissions)). rex should not use it.
- **`--disable-approval`** still means no prompts; the sandbox is the only guard. MCP tools and hooks run outside the sandbox ([extending](https://dev.meta.ai/docs/muse-code/extending)).
- **Default mode** (Auto-review) approves some actions without asking.
- **Committed project memory** is read even in an untrusted workspace ([configuration](https://dev.meta.ai/docs/muse-code/configuration)): a prompt-injection path.
- Retention period not found. No security advisories found; no CVE database was queried.

**Stability**

- Very fast releases (several 1.4.x versions) and background auto-update, so footer regexes can break.
- Open reports: resumed `serve` sessions, MCP schema HTTP 400, Windows status stuck on "working" ([SDK issues](https://github.com/meta-models/muse-code-sdk/issues)).

**rex rules:** none broken if the entry has no global trust write, no hook install into `~/.config/muse`, and no `--yolo`. rex shows `install_hint` and never runs it (`docs/registry.md:69`), so the `curl | bash` installer stays a manual step.

## 5. Plan and size

| Step | Days |
|---|---|
| Live capture and flag checks (needs login) | 0.5 |
| Entry, `ExtraAgentIDs`, tests, goldens | 0.5 |
| Docs, `make check`, one live run through the board | 0.5 |
| **Total** | **1.5** |

Capture checklist: positional prompt stays interactive; OSC 7501 reports after rex's query reply; `exec --list-models` output; `--resume <uuid>` and the exit text; `--trust-workspace` persistence; signed-out screen; whether `--disable-approval` works with the interactive UI.

Skip for now: hook-based state, auto-trust, usage tracking, adding Muse to the update scout.
