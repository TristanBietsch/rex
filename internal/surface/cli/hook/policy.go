// Package hook implements `rex hook`, guards that coding-agent harnesses
// call before a tool runs. `rex hook pre-tool-use` reads a Claude Code
// PreToolUse payload and decides, for every rex call in a Bash command,
// whether the agent may run it (pass), must get the user's OK (ask), or may
// not run it at all (deny).
//
// The guard never guesses how rex or the shell will read a command line.
// Where it cannot be sure (a flag of unknown arity, a script it cannot see,
// a command name built at run time) it takes the stricter reading.
package hook

import (
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/tristanbietsch/rex/internal/surface/cli/core"
	"github.com/tristanbietsch/rex/internal/surface/cli/session"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// Decision is the guard's answer for one tool call, from least to most
// strict.
type Decision int

// Decisions.
const (
	// Pass lets the normal permission rules decide.
	Pass Decision = iota
	// Ask makes the harness ask the user, even in an auto-approve mode.
	Ask
	// Deny blocks the call and tells the agent why.
	Deny
)

func (d Decision) String() string {
	switch d {
	case Pass:
		return "pass"
	case Ask:
		return "ask"
	case Deny:
		return "deny"
	}
	return fmt.Sprintf("Decision(%d)", int(d))
}

// Verdict is the strictest Decision across every rex call in a command,
// with one reason per call that reached it.
type Verdict struct {
	Decision Decision
	Reasons  []string
}

func (v *Verdict) add(d Decision, reason string) {
	if d > v.Decision {
		v.Decision, v.Reasons = d, nil
	}
	if d == v.Decision && d != Pass {
		v.Reasons = append(v.Reasons, reason)
	}
}

// Policy decides rex calls for one caller.
//
// Own is the fleet prefix that marks the caller's own sessions. When set,
// `rex new` must put the session in a fleet with that prefix, and any write
// to a session outside it asks. When empty, every session counts as the
// caller's.
//
// Sessions returns the daemon's sessions. CheckBash calls it at most once,
// and only when a call needs to resolve a selector; an error makes those
// calls ask.
//
// Strict asks for every command the guard cannot read (a shell running a
// script or stdin, source, a command name built at run time) even when
// the line never mentions rex. Without it those ask only when the line
// mentions rex, which a name like ${x}ex can avoid.
type Policy struct {
	Own      string
	Strict   bool
	Sessions func() ([]protocol.SessionSummary, error)
}

// maxDepth bounds how many `bash -c` or `eval` strings CheckBash unwraps
// inside each other; deeper nesting asks.
const maxDepth = 3

// shells run their -c argument as a command line; without -c they run a
// script file or stdin, which the guard cannot see. source and . do the
// same in the current shell.
var shells = map[string]bool{"bash": true, "sh": true, "zsh": true, "dash": true, "ksh": true, "fish": true}
var sourcing = map[string]bool{"source": true, ".": true}

// launchers run another program from their arguments. The guard re-reads
// the command line from the first argument that names a program it knows;
// appendsArgs marks the launchers that add arguments of their own (xargs
// input, find's {}), so the selector is unknown.
var launchers = map[string]bool{
	"env": true, "sudo": true, "doas": true, "nohup": true, "time": true, "command": true,
	"exec": true, "builtin": true, "nice": true, "timeout": true, "stdbuf": true,
	"caffeinate": true, "flock": true, "script": true, "unbuffer": true, "watch": true,
	"ssh": true, "xargs": true, "find": true, "parallel": true, "su": true, "runuser": true,
}
var appendsArgs = map[string]bool{"xargs": true, "find": true, "parallel": true, "watch": true, "ssh": true}

// dynamicWord stands in for a word the guard cannot know before it runs
// ($x, $(...)); patternWord for a command name the shell expands from a
// glob or brace pattern. Neither ever names a command, a session or a fleet.
const (
	dynamicWord = "\x00dynamic"
	patternWord = "\x00pattern"
)

var errTooDeep = errors.New("too many nested bash -c or eval strings")

// CheckBash decides a Bash tool command line. A line that does not parse
// asks when it mentions rex and passes otherwise.
func (p Policy) CheckBash(command string) Verdict {
	var v Verdict
	c := &checker{p: p, v: &v, mentionsRex: strings.Contains(command, "rex")}
	if err := c.source(command, 0); err != nil {
		if errors.Is(err, errTooDeep) {
			v.add(Ask, "cannot check this command line: "+err.Error())
		} else {
			c.unreadable("cannot check this command line: " + err.Error())
		}
	}
	return v
}

// unreadable records code the guard cannot read: it asks in strict mode,
// or when the line mentions rex.
func (c *checker) unreadable(reason string) {
	if c.p.Strict || c.mentionsRex {
		c.v.add(Ask, reason)
	}
}

// checker carries one CheckBash call's verdict and its cached sessions.
// mentionsRex says the whole command line contains "rex" somewhere, which
// decides the calls the guard cannot read (a script, a computed name).
type checker struct {
	p           Policy
	v           *Verdict
	mentionsRex bool
	loaded      bool
	sessions    []protocol.SessionSummary
	loadErr     error
}

func (c *checker) source(src string, depth int) error {
	if depth > maxDepth {
		return errTooDeep
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
	if err != nil {
		return err
	}
	var inner error
	syntax.Walk(f, func(n syntax.Node) bool {
		ce, ok := n.(*syntax.CallExpr)
		if !ok || len(ce.Args) == 0 {
			return true
		}
		words := make([]string, len(ce.Args))
		for i, w := range ce.Args {
			words[i] = wordText(w)
		}
		if isPattern(ce.Args[0]) {
			words[0] = patternWord
		}
		if err := c.call(words, false, depth); err != nil && inner == nil {
			inner = err
		}
		return true
	})
	return inner
}

// call decides one simple command. appended says another program adds
// arguments to it (xargs, find -exec).
func (c *checker) call(words []string, appended bool, depth int) error {
	name := filepath.Base(words[0])
	args := words[1:]
	switch {
	case words[0] == patternWord:
		c.v.add(Ask, "a command name built from a glob or brace pattern")
	case words[0] == dynamicWord:
		c.unreadable("a command name only known at run time")
	case name == "rex":
		c.rex(args, appended)
	case name == "rex-daemon":
		c.v.add(Deny, "never run rex-daemon directly; the user runs the daemon")
	case (name == "pkill" || name == "killall") && anyContains(args, "rex"):
		c.v.add(Deny, "never signal rex processes")
	case shells[name]:
		if script, ok := dashC(args); ok && script != dynamicWord {
			return c.source(script, depth+1)
		}
		c.unreadable(name + " runs a script, stdin or a computed command line the guard cannot read")
	case sourcing[name]:
		c.unreadable(name + " runs a script the guard cannot read")
	case name == "eval":
		return c.source(strings.Join(args, " "), depth+1)
	case launchers[name]:
		// Both readings count: the argv one below and, for a launcher that
		// hands a shell one string, at least an ask when rex is in it.
		if shellString(name, args) && anyContains(args, "rex") {
			c.v.add(Ask, name+" hands its arguments to a shell as one string")
		}
		for i, a := range args {
			if knownProgram(a) {
				if err := c.call(args[i:], appended || appendsArgs[name], depth); err != nil {
					return err
				}
				break
			}
		}
		// script -c, env -S, ssh and watch take a whole command line as one
		// argument: read every argument that holds more than one word.
		for _, a := range args {
			if strings.ContainsAny(a, " \t\n") {
				if err := c.source(a, depth+1); err != nil {
					if errors.Is(err, errTooDeep) {
						return err
					}
					c.unreadable(name + " runs a command line the guard cannot read")
				}
			}
		}
	}
	return nil
}

// knownProgram reports whether a word names a program call can decide, so
// a launcher's command starts there.
func knownProgram(w string) bool {
	if w == dynamicWord || w == patternWord {
		return true
	}
	b := filepath.Base(w)
	return b == "rex" || b == "rex-daemon" || b == "pkill" || b == "killall" || b == "eval" ||
		shells[b] || sourcing[b] || launchers[b]
}

// rex decides one rex invocation; args excludes the program name.
func (c *checker) rex(args []string, appended bool) {
	cmd, rest, eff, found := core.EffectOf(args)
	label := "rex " + cmd.Name
	switch {
	case !found:
		c.v.add(Ask, "rex "+strings.Join(args, " ")+": not a command the guard knows")
	case appended && cmd.Name == "" && eff == core.EffectInteractive:
		c.v.add(Ask, "rex with arguments added by another program")
	case eff == core.EffectRead:
	case eff == core.EffectInteractive:
		c.v.add(Deny, strings.TrimSpace(label+" needs a person at a terminal"))
	case eff == core.EffectAdmin:
		c.v.add(Deny, label+" changes the daemon, settings or install; the user runs it")
	case eff == core.EffectRemove:
		c.v.add(Ask, label+" ends or deletes sessions; the user confirms each one")
	case eff == core.EffectSpawn:
		c.spawn(rest, appended)
	case eff == core.EffectSteer:
		c.steer(cmd.Name, rest, appended)
	default:
		c.v.add(Ask, label+": unknown effect "+eff.String())
	}
}

// spawn reads rex new's flags with rex new's own flag set.
func (c *checker) spawn(rest []string, appended bool) {
	fleet, trust, err := session.ParseNewFlags(rest)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return // rex new only prints its help
	case err != nil:
		c.v.add(Deny, "rex new: cannot read its flags ("+err.Error()+")")
	case trust:
		c.v.add(Deny, "rex new -trust is for a person at a terminal")
	case c.p.Own != "" && (appended || !strings.HasPrefix(fleet, c.p.Own)):
		c.v.add(Deny, fmt.Sprintf("rex new needs -fleet %s<name> so the session is marked as yours", c.p.Own))
	}
}

// steer allows a write only to a session named by the first argument after
// the verb (after set or unset for fleet): a flag before the selector could
// take the next word as its value, so that form asks. Any -socket asks too,
// since it points rex at a daemon the guard did not read.
func (c *checker) steer(verb string, rest []string, appended bool) {
	for _, a := range rest {
		if a == "--" {
			break
		}
		if n, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "="); strings.HasPrefix(a, "-") && n == "socket" {
			c.v.add(Ask, "rex "+verb+" on another daemon's socket")
			return
		}
	}
	if verb == "fleet" {
		// Only a spelled-out set or unset takes the selector first. A flag, a
		// word known only at run time ($x, $(...)), a pattern or any other
		// word could be a subcommand that reads its arguments differently.
		if len(rest) == 0 || (rest[0] != "set" && rest[0] != "unset") {
			c.v.add(Ask, "rex fleet: put set or unset first, spelled out")
			return
		}
		verb, rest = "fleet "+rest[0], rest[1:]
	}
	if appended || len(rest) == 0 || strings.HasPrefix(rest[0], "-") || rest[0] == dynamicWord {
		c.v.add(Ask, "rex "+verb+": cannot tell which session (put the selector first)")
		return
	}
	sel := rest[0]
	sessions, err := c.load()
	if err != nil {
		c.v.add(Ask, fmt.Sprintf("rex %s %s: cannot list sessions (%v)", verb, sel, err))
		return
	}
	s, err := core.ResolveInSnapshot(sessions, sel)
	if err != nil {
		c.v.add(Ask, fmt.Sprintf("rex %s %s: %v", verb, sel, err))
		return
	}
	who := s.ShortID + " (" + s.Slug + ")"
	switch {
	case c.p.Own != "" && !strings.HasPrefix(s.Fleet, c.p.Own):
		c.v.add(Ask, fmt.Sprintf("rex %s %s: not in fleet %s*; the user's session", verb, who, c.p.Own))
	case (verb == "reply" || verb == "send") && s.WaitReason == protocol.WaitInput:
		c.v.add(Ask, fmt.Sprintf("rex %s %s: the session shows a permission prompt or question; the user answers it", verb, who))
	}
}

func (c *checker) load() ([]protocol.SessionSummary, error) {
	if !c.loaded {
		c.loaded = true
		if c.p.Sessions == nil {
			c.loadErr = errors.New("no session source")
		} else {
			c.sessions, c.loadErr = c.p.Sessions()
		}
	}
	return c.sessions, c.loadErr
}

// wordText is a shell word's literal value with quotes removed, or
// dynamicWord when part of it is only known at run time.
func wordText(w *syntax.Word) string {
	var b strings.Builder
	dynamic := false
	var parts func([]syntax.WordPart, bool)
	parts = func(ps []syntax.WordPart, quoted bool) {
		for _, p := range ps {
			switch p := p.(type) {
			case *syntax.Lit:
				b.WriteString(unescape(p.Value, quoted))
			case *syntax.SglQuoted:
				b.WriteString(p.Value)
			case *syntax.DblQuoted:
				parts(p.Parts, true)
			default:
				dynamic = true
			}
		}
	}
	parts(w.Parts, false)
	if dynamic {
		return dynamicWord
	}
	return b.String()
}

// isPattern reports whether an unquoted part of a word is a glob (* ? [)
// or a brace expansion ({a,b} or {1..3}), which the shell expands before
// running it.
func isPattern(w *syntax.Word) bool {
	for _, p := range w.Parts {
		lit, ok := p.(*syntax.Lit)
		if !ok {
			continue
		}
		v := lit.Value
		if strings.ContainsAny(v, "*?[") {
			return true
		}
		if i := strings.IndexByte(v, '{'); i >= 0 && (strings.Contains(v[i:], ",") || strings.Contains(v[i:], "..")) {
			return true
		}
	}
	return false
}

// unescape removes shell backslash escapes: any escaped character outside
// double quotes, and only \$ \` \" \\ and \newline inside them.
func unescape(s string, quoted bool) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (!quoted || strings.IndexByte("$`\"\\\n", s[i+1]) >= 0) {
			i++
			if s[i] == '\n' {
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// dashC returns the command line a shell runs with -c (or -lc, -ec, ...).
func dashC(args []string) (string, bool) {
	for i, a := range args {
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "c") && i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

func anyContains(args []string, s string) bool {
	for _, a := range args {
		if strings.Contains(a, s) {
			return true
		}
	}
	return false
}

// shellString reports whether a launcher joins its arguments into one
// string that a shell splits again (ssh, watch, script, parallel, su,
// env -S, flock -c), so no single argument shows what runs.
func shellString(name string, args []string) bool {
	switch name {
	case "ssh", "watch", "script", "parallel", "su", "runuser":
		return true
	case "env":
		for _, a := range args {
			// -S alone or in a cluster (-iS), or --split-string[=…] and any
			// prefix of it, which GNU env accepts (--split, --s).
			if long, ok := strings.CutPrefix(a, "--"); ok {
				name, _, _ := strings.Cut(long, "=")
				if name != "" && strings.HasPrefix("split-string", name) { //nolint:gocritic // name is the abbreviation, so it is the prefix
					return true
				}
			} else if strings.HasPrefix(a, "-") && strings.Contains(a, "S") {
				return true
			}
		}
	case "flock":
		for _, a := range args {
			if a == "-c" || strings.HasPrefix(a, "--command") {
				return true
			}
		}
	}
	return false
}
