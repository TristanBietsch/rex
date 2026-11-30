package core

import (
	"slices"
	"strings"
)

// Effect says what a command can change. Guards such as `rex hook
// pre-tool-use` decide from it whether an agent may run a command, so every
// entry in Commands sets one (TestCommands_EveryCommandHasAnEffect) and every
// subcommand its synopsis lists gets one too
// (TestCommands_ListedSubcommandsHaveEffects).
type Effect uint8

// Command effects, from harmless to most sensitive.
const (
	// EffectUnset is the zero value; no command may keep it.
	EffectUnset Effect = iota
	// EffectRead reads state or prints; it changes no session and no setting.
	EffectRead
	// EffectSteer writes to one existing session: input, name, slug, fleet,
	// a pending done, or a respawn.
	EffectSteer
	// EffectSpawn starts a new session.
	EffectSpawn
	// EffectRemove ends, deletes or rewinds sessions, or restores their
	// folders.
	EffectRemove
	// EffectAdmin changes the daemon, settings, trust, loops, workspaces or
	// the install.
	EffectAdmin
	// EffectInteractive needs a person at a terminal.
	EffectInteractive
)

var effectNames = [...]string{"unset", "read", "steer", "spawn", "remove", "admin", "interactive"}

func (e Effect) String() string {
	if int(e) < len(effectNames) {
		return effectNames[e]
	}
	return "unknown"
}

// helpVerbs print help or the version from the dispatcher; they are not in
// Commands.
var helpVerbs = map[string]bool{"help": true, "-h": true, "--help": true, "-help": true, "--version": true, "-v": true}

// valueFlags take the next argument as their value on every command, so
// EffectOf does not mistake that value for a subcommand.
var valueFlags = map[string]bool{"socket": true, "o": true, "output": true}

// outputOnlyFlags change how a command prints, never what it does.
var outputOnlyFlags = map[string]bool{"socket": true, "o": true, "output": true, "agent": true, "no-color": true, "json": true}

// EffectOf finds the command a rex argument list (without the program name)
// runs and what it does. It skips leading output flags the way main does and
// returns the subcommand's effect when the command lists one. -h or --help
// before `--`, and a command's read-only flags on their own (prune -dry-run,
// trust -ls), give EffectRead. The bare board and --quiet-boot return a zero
// Command with EffectInteractive. rest is the arguments after the verb;
// found is false for a verb rex does not know.
func EffectOf(args []string) (cmd Command, rest []string, eff Effect, found bool) {
	args, _, err := stripGlobalFlags(args)
	if err != nil {
		return Command{}, nil, EffectUnset, false
	}
	if len(args) == 0 || args[0] == "--quiet-boot" {
		return Command{}, nil, EffectInteractive, true
	}
	if helpVerbs[args[0]] {
		return Command{}, args[1:], EffectRead, true
	}
	cmd, ok := FindCommand(args[0])
	if !ok {
		return Command{}, nil, EffectUnset, false
	}
	rest = args[1:]
	flags, positional := splitArgs(rest)
	if slices.ContainsFunc(flags, func(f string) bool { return f == "h" || f == "help" }) || cmd.readOnly(flags, positional) {
		return cmd, rest, EffectRead, true
	}
	if len(positional) > 0 {
		if e, ok := cmd.SubEffects[positional[0]]; ok {
			return cmd, rest, e, true
		}
	}
	return cmd, rest, cmd.Effect, true
}

// readOnly reports whether flags are only the command's ReadFlags (plus
// output flags) with no positional argument, as in `prune -dry-run`.
func (c Command) readOnly(flags, positional []string) bool {
	if len(c.ReadFlags) == 0 || len(positional) > 0 {
		return false
	}
	seen := false
	for _, f := range flags {
		switch {
		case slices.Contains(c.ReadFlags, f):
			seen = true
		case !outputOnlyFlags[f]:
			return false
		}
	}
	return seen
}

// splitArgs returns the flag names (dashes and "=value" removed) and the
// positional arguments before `--`. The value of a flag in valueFlags is
// skipped; other flags are taken to be booleans.
func splitArgs(args []string) (flags, positional []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			positional = append(positional, a)
			continue
		}
		name, _, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		flags = append(flags, name)
		if valueFlags[name] && !hasVal {
			i++
		}
	}
	return flags, positional
}
