package core

import (
	"slices"
	"strconv"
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

// helpFlags print a command's help when they come first after the verb.
var helpFlags = map[string]bool{"-h": true, "--help": true, "-help": true, "--h": true}

// outputValueFlags take the next argument as their value on every command;
// outputBoolFlags take none. Both change how a command prints or which
// daemon it talks to, never what it does.
var (
	outputValueFlags = map[string]bool{"socket": true, "o": true, "output": true}
	outputBoolFlags  = map[string]bool{"agent": true, "no-color": true, "json": true}
)

// EffectOf finds the command a rex argument list (without the program name)
// runs and what it does. It skips leading output flags the way main does.
//
// It never guesses which of a command's own flags take a value, since a
// guess could read a flag's value as a subcommand or as -h. So:
//   - -h or --help counts as help only as the first argument after the verb;
//   - a subcommand's effect applies only when nothing but output flags comes
//     before the subcommand; otherwise the command's Effect, its strictest;
//   - ReadFlags make a command read-only only alone (with output flags and
//     no positional argument) and only when every use is true
//     (prune -dry-run, not prune -dry-run=false).
//
// The bare board and --quiet-boot return a zero Command with
// EffectInteractive. rest is the arguments after the verb; found is false
// for a verb rex does not know.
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
	if len(rest) > 0 && helpFlags[rest[0]] || cmd.readOnly(rest) {
		return cmd, rest, EffectRead, true
	}
	if sub, ok := subcommand(rest); ok {
		if e, ok := cmd.SubEffects[sub]; ok {
			return cmd, rest, e, true
		}
	}
	if cmd.OffSteers && selectorOff(rest) {
		return cmd, rest, EffectSteer, true
	}
	return cmd, rest, cmd.Effect, true
}

// selectorOff reports whether rest is a selector, the literal off, and
// then only output flags. Any other shape, a flag first included, is read
// the strict way.
func selectorOff(rest []string) bool {
	if len(rest) < 2 || strings.HasPrefix(rest[0], "-") || rest[1] != "off" {
		return false
	}
	for i := 2; i < len(rest); i++ {
		a := rest[i]
		if !strings.HasPrefix(a, "-") || a == "-" || a == "--" {
			return false
		}
		name, _, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		switch {
		case outputValueFlags[name]:
			if !hasVal {
				i++
			}
		case outputBoolFlags[name]:
		default:
			return false
		}
	}
	return true
}

// subcommand returns the first argument after any leading output flags,
// when it is not a flag itself. Another flag before it makes ok false: its
// arity is unknown here, so the word after it could be its value.
func subcommand(rest []string) (string, bool) {
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if a == "--" {
			return "", false
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			return a, true
		}
		name, _, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		switch {
		case outputValueFlags[name]:
			if !hasVal {
				i++
			}
		case outputBoolFlags[name]:
		default:
			return "", false
		}
	}
	return "", false
}

// readOnly reports whether rest is only the command's ReadFlags, each one
// bare or set to true, plus output flags, with no positional argument.
func (c Command) readOnly(rest []string) bool {
	if len(c.ReadFlags) == 0 {
		return false
	}
	seen := false
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			return false
		}
		name, val, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		switch {
		case slices.Contains(c.ReadFlags, name):
			if hasVal {
				if b, err := strconv.ParseBool(val); err != nil || !b {
					return false
				}
			}
			seen = true
		case outputValueFlags[name]:
			if !hasVal {
				i++
			}
		case outputBoolFlags[name]:
		default:
			return false
		}
	}
	return seen
}
