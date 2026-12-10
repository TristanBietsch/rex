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
	"slices"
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
	"setsid": true, "ionice": true, "chrt": true, "taskset": true, "unshare": true, "chroot": true,
	"systemd-run": true, "strace": true, "ltrace": true, "busybox": true, "tmux": true, "screen": true,
	"firejail": true, "pkexec": true, "xvfb-run": true, "expect": true,
}

// jobReaders run command lines read from stdin or a file the guard cannot
// see (echo 'rex ...' | at now), except in a form that only lists, shows
// or removes jobs (see listsJobs).
var jobReaders = map[string][]string{
	"at": {"-l", "-r", "-d", "-c"}, "batch": {}, "crontab": {"-l", "-r"},
}

// listsJobs reports whether a job reader's arguments are exactly a list,
// show or remove form: crontab [-u USER] -l|-r, or at -l|-r|-d|-c followed
// only by job numbers. Anything else (another flag, a flag value that
// looks like -l, a file) may install a job.
func listsJobs(name string, args []string) bool {
	if name == "crontab" && len(args) >= 2 && args[0] == "-u" {
		args = args[2:]
	}
	if len(args) == 0 || !slices.Contains(jobReaders[name], args[0]) {
		return false
	}
	for _, a := range args[1:] {
		if name == "crontab" || strings.Trim(a, "0123456789") != "" {
			return false
		}
	}
	return true
}

var appendsArgs = map[string]bool{"xargs": true, "find": true, "parallel": true, "watch": true, "ssh": true}

// readers take their arguments as data and never run a program or command
// named in them, so a rex word there is not a rex call. go and make run
// code from files, which is out of reach like any script. Any other command
// the guard does not know is read as a possible wrapper.
var readers = map[string]bool{
	"grep": true, "egrep": true, "fgrep": true, "rg": true, "ag": true, "ack": true,
	"echo": true, "printf": true, "cat": true, "bat": true, "less": true, "more": true,
	"head": true, "tail": true, "ls": true, "lsd": true, "cd": true, "pushd": true,
	"wc": true, "jq": true, "yq": true, "test": true, "[": true,
	"man": true, "which": true, "type": true, "file": true, "stat": true, "diff": true,
	"cmp": true, "sort": true, "uniq": true, "cut": true, "tr": true, "tee": true,
	"touch": true, "mkdir": true, "cp": true, "mv": true, "rm": true, "ln": true,
	"go": true, "make": true,
}

// optionExec are readers that can also run a command from an option: git
// -c core.pager=…, --config-env, an alias or vim command starting with !,
// vim -c/--cmd/+cmd. Their option values are checked; their other
// arguments are data.
var optionExec = map[string][]string{
	"git": {"-c", "--config-env", "--exec-path"}, "gh": {},
	"vim": {"-c", "--cmd", "+"}, "nvim": {"-c", "--cmd", "+"}, "vi": {"-c", "--cmd", "+"}, "view": {"-c", "--cmd", "+"},
}

// interpreters run inline code from a flag (python -c, perl -e, ...), or
// from a subcommand (deno eval). Names are matched without a version
// suffix (python3.12 is python). The awk and sed family and pwsh always
// take a program inline (unless awk gets -f).
var interpreters = map[string][]string{
	"python": {"c"}, "perl": {"e", "E"}, "ruby": {"e"},
	"node": {"e", "-eval", "p", "-print"}, "bun": {"e", "-eval"}, "php": {"r"},
	"osascript": {"e"}, "lua": {"e"}, "deno": {"eval"}, "rscript": {"e"},
	"awk": nil, "gawk": nil, "mawk": nil, "nawk": nil, "sed": nil, "gsed": nil,
	"pwsh": nil, "powershell": nil,
}

// dynamicWord stands in for a word the guard cannot know before it runs
// ($x, $(...)); patternWord for a command name the shell expands from a
// glob or brace pattern. Neither ever names a command, a session or a fleet.
const (
	dynamicWord = "\x00dynamic"
	patternWord = "\x00pattern"
)

var (
	errTooDeep    = errors.New("too many nested bash -c or eval strings")
	errTooComplex = errors.New("too many commands to check in time")
)

// maxSteps bounds the calls one check may decide. Launchers and wrappers
// are read from every start position, so a long chain (env env env …)
// would otherwise take exponential time and outlast the harness's hook
// timeout, which lets the call through.
const maxSteps = 2000

// stop reports whether err ends the whole check (too deep or too complex).
func stop(err error) bool { return errors.Is(err, errTooDeep) || errors.Is(err, errTooComplex) }

// CheckBash decides a Bash tool command line. A line that does not parse
// asks when it mentions rex and passes otherwise.
func (p Policy) CheckBash(command string) Verdict {
	var v Verdict
	c := &checker{p: p, v: &v, mentionsRex: strings.Contains(command, "rex")}
	if err := c.source(command, 0); err != nil && !stop(err) {
		c.unreadable("cannot check this command line: " + err.Error())
	}
	// Sticky: a part of the line the guard stopped reading always asks,
	// whatever error came back first.
	if c.tooDeep {
		v.add(Ask, "cannot check this command line: "+errTooDeep.Error())
	}
	if c.steps > maxSteps {
		v.add(Ask, "cannot check this command line: "+errTooComplex.Error())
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
	// fed is true while deciding a call whose stdin comes from a heredoc,
	// a here-string or a < redirect.
	fed bool
	// steps counts the calls decided so far, bounded by maxSteps; tooDeep
	// records nesting past maxDepth. CheckBash asks when either is hit.
	steps    int
	tooDeep  bool
	loaded   bool
	sessions []protocol.SessionSummary
	loadErr  error
}

func (c *checker) source(src string, depth int) error {
	if depth > maxDepth {
		c.tooDeep = true
		return errTooDeep
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
	if err != nil {
		return err
	}
	var inner error
	fed := map[*syntax.CallExpr]bool{}
	syntax.Walk(f, func(n syntax.Node) bool {
		if st, ok := n.(*syntax.Stmt); ok {
			c.redirects(st, fed)
			return true
		}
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
		prev := c.fed
		c.fed = fed[ce]
		if err := c.call(words, false, depth); err != nil && inner == nil {
			inner = err
		}
		c.fed = prev
		return true
	})
	return inner
}

// redirects notes a statement whose command reads stdin from a heredoc, a
// here-string or a file, and under -strict asks when a heredoc or
// here-string body mentions rex: that text is input the argument rules
// never see.
func (c *checker) redirects(st *syntax.Stmt, fed map[*syntax.CallExpr]bool) {
	for _, r := range st.Redirs {
		var body *syntax.Word
		switch r.Op {
		case syntax.Hdoc, syntax.DashHdoc:
			body = r.Hdoc
		case syntax.WordHdoc:
			body = r.Word
		case syntax.RdrIn:
		default:
			continue
		}
		if ce, ok := st.Cmd.(*syntax.CallExpr); ok {
			fed[ce] = true
		}
		if c.p.Strict && body != nil && strings.Contains(rawText(body), "rex") {
			c.v.add(Ask, "a heredoc or here-string mentions rex; strict mode asks")
		}
	}
}

// rawText is a word's literal text, expansions left out, for a search.
func rawText(w *syntax.Word) string {
	var b strings.Builder
	var parts func([]syntax.WordPart)
	parts = func(ps []syntax.WordPart) {
		for _, p := range ps {
			switch p := p.(type) {
			case *syntax.Lit:
				b.WriteString(p.Value)
			case *syntax.SglQuoted:
				b.WriteString(sglText(p))
			case *syntax.DblQuoted:
				parts(p.Parts)
			}
		}
	}
	parts(w.Parts)
	return b.String()
}

// call decides one simple command. appended says another program adds
// arguments to it (xargs, find -exec).
func (c *checker) call(words []string, appended bool, depth int) error {
	if c.steps++; c.steps > maxSteps {
		return errTooComplex
	}
	name := filepath.Base(words[0])
	args := words[1:]
	// Strict backstop: a command other than rex that takes rex in its
	// arguments may run it in a way no rule below knows (rg --pre, git
	// rebase -x, sort --compress-program), so it asks. The rules below
	// still run and may decide more strictly.
	if c.p.Strict && name != "rex" && mentionRex(args) {
		c.v.add(Ask, name+" takes rex in its arguments; strict mode asks")
	}
	switch {
	case words[0] == patternWord:
		c.v.add(Ask, "a command name built from a glob or brace pattern")
	case words[0] == dynamicWord:
		c.unreadable("a command name only known at run time")
	case name == "rex":
		c.rex(args, appended)
	case name == "rex-daemon":
		c.v.add(Deny, "never run rex-daemon directly; the user runs the daemon")
	case (name == "pkill" || name == "killall") && mentionRex(args):
		c.v.add(Deny, "never signal rex processes")
	case shells[name]:
		if script, ok := dashC(args); ok && script != dynamicWord {
			return c.source(script, depth+1)
		}
		c.unreadable(name + " runs a script, stdin or a computed command line the guard cannot read")
	case sourcing[name]:
		c.unreadable(name + " runs a script the guard cannot read")
	case interpreter(name) != "":
		// A rex word anywhere in its arguments asks, however the flags are
		// written; otherwise inline code is code the guard cannot read.
		switch {
		case mentionRex(args):
			c.v.add(Ask, name+" code or arguments mention rex")
		case hasInlineCode(interpreter(name), args):
			c.unreadable(name + " runs inline code the guard cannot read")
		case c.fed || !hasScriptFile(args):
			c.unreadable(name + " reads code from stdin or a heredoc the guard cannot read")
		}
	case optionExec[name] != nil:
		// Every such option counts. Its value is read as the command line
		// a shell will run, so escapes such as r\ex are undone.
		values := execOptions(name, args)
		for _, v := range values {
			if strings.Contains(v, "rex") {
				c.v.add(Ask, name+" runs a command from an option that mentions rex")
			}
			if err := c.source(v, depth+1); err != nil {
				if stop(err) {
					return err
				}
				c.unreadable(name + " runs a command from an option the guard cannot read")
			}
		}
		if len(values) > 0 {
			c.unreadable(name + " runs a command from an option the guard cannot read")
		}
	case name == "eval":
		return c.source(strings.Join(args, " "), depth+1)
	case jobReaders[name] != nil:
		if !listsJobs(name, args) {
			c.unreadable(name + " runs commands from stdin or a file the guard cannot read")
		}
	case launchers[name]:
		// expect runs Tcl (a script, stdin or -c), which can build a
		// command name the shell reading below never sees.
		if name == "expect" {
			c.unreadable("expect runs Tcl the guard cannot read")
		}
		// Both readings count: the argv one below and, for a launcher that
		// hands a shell one string, at least an ask when rex is in it.
		if shellString(name, args) && mentionRex(args) {
			c.v.add(Ask, name+" hands its arguments to a shell as one string")
		}
		// Every start position counts, so a later program is not hidden
		// behind an earlier one.
		for i, a := range args {
			if knownProgram(a) {
				if err := c.call(args[i:], appended || appendsArgs[name], depth); err != nil {
					return err
				}
			}
		}
		// script -c, env -S, ssh and watch take a whole command line as one
		// argument: read every argument that holds more than one word.
		for _, a := range args {
			if strings.ContainsAny(a, " \t\n") {
				if err := c.source(a, depth+1); err != nil {
					if stop(err) {
						return err
					}
					c.unreadable(name + " runs a command line the guard cannot read")
				}
			}
		}
	case !readers[name]:
		// An unknown command may be a wrapper: a rex program among its
		// arguments starts a rex call whose arguments it may change.
		// Every start position counts, as for launchers.
		for i, a := range args {
			if b := filepath.Base(a); rexProgramAt(args, i) || shells[b] || sourcing[b] || b == "eval" || launchers[b] {
				if err := c.call(args[i:], true, depth); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// rexProgramAt reports whether args[i] runs rex: rex-daemon by name, or a
// word whose last part is rex followed by a rex command or flag. A path like
// ~/dev/rex with nothing after it is a folder, not the program.
func rexProgramAt(args []string, i int) bool {
	switch filepath.Base(args[i]) {
	case "rex-daemon":
		return true
	case "rex":
		if i+1 >= len(args) {
			return false
		}
		next := args[i+1]
		_, known := core.FindCommand(next)
		// A computed word or a glob may expand to a rex command.
		return known || strings.HasPrefix(next, "-") || next == "help" ||
			next == dynamicWord || next == patternWord || strings.ContainsAny(next, "*?[{")
	}
	return false
}

// interpreter returns an interpreter's family from a command name, without
// a version suffix (python3.12 and python3 are python), or "".
func interpreter(name string) string {
	n := strings.ToLower(strings.TrimRight(name, "0123456789.-"))
	if _, ok := interpreters[n]; ok {
		return n
	}
	return ""
}

// hasInlineCode reports whether an interpreter's arguments carry code to
// run, read the way the interpreter reads its flags: a short flag anywhere
// in a cluster (-c, -Ic, -cCODE), a long flag alone or with =value
// (--eval, --eval=CODE), or a subcommand (deno eval). The awk and sed
// family and pwsh always run an inline program, except awk -f.
func hasInlineCode(family string, args []string) bool {
	switch family {
	case "sed", "gsed", "pwsh", "powershell":
		return len(args) > 0
	case "awk", "gawk", "mawk", "nawk":
		// Fail closed: only -f FILE, -v VAR=VALUE and -F SEP (bare or
		// attached) leave the program in a file. Any other flag may carry
		// program text (-e, --source and their abbreviations).
		file := false
		for i := 0; i < len(args); i++ {
			a := args[i]
			if !strings.HasPrefix(a, "-") || a == "-" || a == "--" {
				continue
			}
			switch {
			case a == "-f" || a == "-v" || a == "-F":
				file = file || a == "-f"
				i++ // the flag's value
			case strings.HasPrefix(a, "-f") && !strings.HasPrefix(a, "--"):
				file = true
			case (strings.HasPrefix(a, "-v") || strings.HasPrefix(a, "-F")) && !strings.HasPrefix(a, "--"):
			default:
				return true
			}
		}
		return !file && len(args) > 0
	}
	for i, a := range args {
		if a == "--" {
			break
		}
		for _, f := range interpreters[family] {
			switch {
			case !strings.HasPrefix(f, "-") && len(f) > 1: // subcommand
				if i == 0 && a == f {
					return true
				}
			case strings.HasPrefix(f, "-"): // long flag
				if a == "-"+f || strings.HasPrefix(a, "-"+f+"=") {
					return true
				}
			case strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a[1:], f):
				return true
			}
		}
	}
	return false
}

// execOptions returns the value of every option through which a reader
// can run a command (git -c, vim -c/--cmd/+cmd), or for git and gh an
// argument that is a shell alias (starts with !).
func execOptions(name string, args []string) []string {
	var raw []string
	for i, a := range args {
		if (name == "git" || name == "gh") && strings.Contains(a, "!") {
			raw = append(raw, a)
			continue
		}
		for _, f := range optionExec[name] {
			switch {
			case f == "+" && strings.HasPrefix(a, "+"):
				raw = append(raw, a[1:])
			case f != "+" && a == f && i+1 < len(args):
				raw = append(raw, args[i+1])
			case f != "+" && strings.HasPrefix(a, f+"="):
				raw = append(raw, a[len(f)+1:])
			case f == "-c" && name == "git" && strings.HasPrefix(a, "-c") && len(a) > 2:
				raw = append(raw, a[2:])
			}
		}
	}
	// git -c key=value runs value; an alias or a vim command runs what
	// follows its !.
	values := make([]string, 0, len(raw))
	for _, v := range raw {
		if name == "git" {
			if _, after, ok := strings.Cut(v, "="); ok {
				v = after
			}
		}
		if i := strings.IndexByte(v, '!'); i >= 0 {
			v = v[i+1:]
		}
		if !slices.Contains(values, v) { // an alias after -c is found twice
			values = append(values, v)
		}
	}
	return values
}

// knownProgram reports whether a word names a program call can decide, so
// a launcher's command starts there.
func knownProgram(w string) bool {
	if w == dynamicWord || w == patternWord {
		return true
	}
	b := filepath.Base(w)
	return b == "rex" || b == "rex-daemon" || b == "pkill" || b == "killall" || b == "eval" ||
		shells[b] || sourcing[b] || launchers[b] || jobReaders[b] != nil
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

// spawn reads rex new's flags with rex new's own flag set. -expire with
// anything but off schedules the session's removal, so it asks like any
// removal (rex done, rex expire <sel> 30m).
func (c *checker) spawn(rest []string, appended bool) {
	fleet, trust, expire, err := session.ParseNewFlags(rest)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return // rex new only prints its help
	case err != nil:
		c.v.add(Deny, "rex new: cannot read its flags ("+err.Error()+")")
	case trust:
		c.v.add(Deny, "rex new -trust is for a person at a terminal")
	case c.p.Own != "" && (appended || !strings.HasPrefix(fleet, c.p.Own)):
		c.v.add(Deny, fmt.Sprintf("rex new needs -fleet %s<name> so the session is marked as yours", c.p.Own))
	case expire != "" && expire != "off":
		c.v.add(Ask, "rex new -expire ends the session later; the user confirms each one")
	case appended:
		c.v.add(Ask, "rex new with arguments added by another program (they could set -expire)")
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
				b.WriteString(sglText(p))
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

// mentionRex reports whether any argument contains the text "rex".
func mentionRex(args []string) bool {
	for _, a := range args {
		if strings.Contains(a, "rex") {
			return true
		}
	}
	return false
}

// shellString reports whether a launcher joins its arguments into one
// string that a shell or Tcl splits again (ssh, watch, script, parallel, su, expect,
// env -S, flock -c), so no single argument shows what runs.
func shellString(name string, args []string) bool {
	switch name {
	case "ssh", "watch", "script", "parallel", "su", "runuser", "expect":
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

// hasScriptFile reports whether an interpreter's arguments name a script
// to run: a first non-flag argument that is not stdin (- or /dev/stdin)
// and not computed. With none, it reads code from stdin or a heredoc.
func hasScriptFile(args []string) bool {
	for _, a := range args {
		if strings.HasPrefix(a, "-") && a != "-" {
			continue
		}
		return a != "-" && a != "/dev/stdin" && a != dynamicWord && a != patternWord
	}
	return false
}
