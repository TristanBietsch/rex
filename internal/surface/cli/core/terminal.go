package core

import "github.com/tristanbietsch/rex/internal/wire/protocol"

// agentCallerEnv are variables coding agents set for the commands they run.
// CLAUDE_CODE_ENTRYPOINT is checked too because cli_agent_auto off hides
// CLAUDECODE from the Printer's environment.
var agentCallerEnv = []string{
	"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT",
	"CODEX_SANDBOX", "CODEX_SANDBOX_NETWORK_DISABLED", "CODEX_THREAD_ID",
	"GEMINI_CLI", "CURSOR_AGENT",
}

// RequireTerminal refuses a command that grants trust (a trust setting,
// rex trust, rex new -trust) unless a person runs it at a terminal: text
// output, stdin and stdout terminals, and none of agentCallerEnv set, since
// a pty wrapper such as script gives an agent's command terminals. Agent
// mode, -o, pipes and an agent's environment exit 6 (needs_terminal). It is
// a speed bump, not a sandbox: an agent that clears those variables and runs
// rex under a pty gets past it, and config.yaml is a file the agent can
// edit. cmd names the command in the message; rerun is what to run yourself.
func RequireTerminal(cmd, rerun string) error {
	p := Out()
	if p.Format != FormatText || !p.InTTY || !p.OutTTY {
		return Errorf(ExitOperationRefused, "", "%s: only at a terminal (not in agent mode, -o or a pipe); run %s yourself",
			cmd, protocol.FlattenDisplayText(rerun)).WithID("needs_terminal")
	}
	for _, name := range agentCallerEnv {
		if p.env.Getenv(name) != "" {
			return Errorf(ExitOperationRefused, "", "%s: only at a terminal, not from an agent (%s is set); run %s yourself",
				cmd, name, protocol.FlattenDisplayText(rerun)).WithID("needs_terminal")
		}
	}
	return nil
}
