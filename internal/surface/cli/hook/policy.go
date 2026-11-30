// Package hook implements `rex hook`, guards that coding-agent harnesses
// call before a tool runs. `rex hook pre-tool-use` reads a Claude Code
// PreToolUse payload and decides, for every rex call in a Bash command,
// whether the agent may run it (pass), must get the user's OK (ask), or may
// not run it at all (deny).
package hook

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/tristanbietsch/rex/internal/surface/cli/core"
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
type Policy struct {
	Own      string
	Sessions func() ([]protocol.SessionSummary, error)
}

// maxDepth bounds how many `bash -c` or `eval` strings CheckBash unwraps
// inside each other; deeper nesting asks.
const maxDepth = 3

// shells run their -c argument as a command line.
var shells = map[string]bool{"bash": true, "sh": true, "zsh": true, "dash": true, "ksh": true, "fish": true}

// launchers run another program from their arguments. The guard looks for a
// rex word among them; appendsArgs marks the ones that add arguments of
// their own (xargs input, find's {}), so the selector is unknown.
var launchers = map[string]bool{
	"env": true, "sudo": true, "doas": true, "nohup": true, "time": true, "command": true,
	"exec": true, "builtin": true, "nice": true, "timeout": true, "stdbuf": true,
	"caffeinate": true, "flock": true, "script": true, "unbuffer": true, "watch": true,
	"ssh": true, "xargs": true, "find": true, "parallel": true,
}
var appendsArgs = map[string]bool{"xargs": true, "find": true, "parallel": true, "watch": true, "ssh": true}

// dynamicWord stands in for a word the guard cannot know before it runs
// ($x, $(...)). It never names a command, a session or a fleet.
const dynamicWord = "\x00dynamic"

var errTooDeep = errors.New("too many nested bash -c or eval strings")

// CheckBash decides a Bash tool command line. A line that does not parse
// asks when it mentions rex and passes otherwise.
func (p Policy) CheckBash(command string) Verdict {
	var v Verdict
	c := &checker{p: p, v: &v}
	if err := c.source(command, 0); err != nil {
		if errors.Is(err, errTooDeep) || strings.Contains(command, "rex") {
			v.add(Ask, "cannot check this command line: "+err.Error())
		}
	}
	return v
}

// checker carries one CheckBash call's verdict and its cached sessions.
type checker struct {
	p        Policy
	v        *Verdict
	loaded   bool
	sessions []protocol.SessionSummary
	loadErr  error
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
	case name == "rex":
		c.rex(args, appended)
	case name == "rex-daemon":
		c.v.add(Deny, "never run rex-daemon directly; the user runs the daemon")
	case (name == "pkill" || name == "killall") && anyContains(args, "rex"):
		c.v.add(Deny, "never signal rex processes")
	case shells[name]:
		if script, ok := dashC(args); ok {
			if script == dynamicWord {
				c.v.add(Ask, name+" -c with a computed command line")
				return nil
			}
			return c.source(script, depth+1)
		}
	case name == "eval":
		return c.source(strings.Join(args, " "), depth+1)
	case launchers[name]:
		for i, a := range args {
			if b := filepath.Base(a); b == "rex" || b == "rex-daemon" {
				return c.call(args[i:], appended || appendsArgs[name], depth)
			}
		}
	}
	return nil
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
		c.spawn(rest)
	case eff == core.EffectSteer:
		c.steer(cmd.Name, rest, appended)
	default:
		c.v.add(Ask, label+": unknown effect "+eff.String())
	}
}

func (c *checker) spawn(rest []string) {
	if v, ok := flagValue(rest, "trust"); ok && v != "false" {
		c.v.add(Deny, "rex new -trust is for a person at a terminal")
		return
	}
	if c.p.Own == "" {
		return
	}
	if fleet, _ := flagValue(rest, "fleet"); !strings.HasPrefix(fleet, c.p.Own) {
		c.v.add(Deny, fmt.Sprintf("rex new needs -fleet %s<name> so the session is marked as yours", c.p.Own))
	}
}

func (c *checker) steer(verb string, rest []string, appended bool) {
	if _, ok := flagValue(rest, "socket"); ok {
		c.v.add(Ask, "rex "+verb+" on another daemon's socket")
		return
	}
	pos := positionals(rest)
	if verb == "fleet" && len(pos) > 0 {
		verb, pos = "fleet "+pos[0], pos[1:]
	}
	if appended || len(pos) == 0 || pos[0] == dynamicWord {
		c.v.add(Ask, "rex "+verb+": cannot tell which session")
		return
	}
	sel := pos[0]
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

// flagValue finds -name, --name, -name=v or --name=v before `--`. A bare
// boolean flag returns "true"; a flag followed by another flag or nothing
// returns "".
func flagValue(args []string, name string) (string, bool) {
	for i, a := range args {
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") {
			continue
		}
		n, v, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if n != name {
			continue
		}
		switch {
		case hasVal:
			return v, true
		case name == "trust":
			return "true", true
		case i+1 < len(args) && !strings.HasPrefix(args[i+1], "-"):
			return args[i+1], true
		}
		return "", true
	}
	return "", false
}

// boolFlags are the flags of steer commands that take no value.
var boolFlags = map[string]bool{"raw": true, "clear": true, "print": true, "agent": true, "no-color": true, "json": true}

// positionals returns the non-flag arguments before `--`, skipping the
// value of every flag that is not a known boolean.
func positionals(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			out = append(out, a)
			continue
		}
		n, _, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !hasVal && !boolFlags[n] {
			i++
		}
	}
	return out
}

func anyContains(args []string, s string) bool {
	for _, a := range args {
		if strings.Contains(a, s) {
			return true
		}
	}
	return false
}
