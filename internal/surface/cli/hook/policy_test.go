package hook

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// A chain of launchers or wrappers must not make the check take
// exponential time: past a step budget the line asks, well inside the
// harness's hook timeout (a hook that times out lets the call through).
func TestPolicy_StepBudget(t *testing.T) {
	for _, cmd := range []string{
		strings.Repeat("env ", 60) + "rex ls",
		strings.Repeat("nohup env ", 40) + "rex ls",
		strings.Repeat("some-wrapper sh ", 40) + "rex ls",
	} {
		start := time.Now()
		got := policy("mgr-").CheckBash(cmd)
		if d := time.Since(start); d > 2*time.Second {
			t.Fatalf("CheckBash(%.40q…) took %s", cmd, d)
		}
		if got.Decision != Ask {
			t.Errorf("CheckBash(%.40q…) = %v %q, want ask", cmd, got.Decision, got.Reasons)
		}
	}
	if got := policy("mgr-").CheckBash("env env rex ls"); got.Decision != Pass {
		t.Errorf("short chain = %v %q, want pass", got.Decision, got.Reasons)
	}
	// An earlier harmless error (a script that does not parse) must not hide
	// a later exhausted budget or too-deep nesting.
	deep := `bash -c "bash -c \"bash -c 'bash -c \\\"true\\\"'\""`
	for _, cmd := range []string{
		"bash -c 'if' && " + strings.Repeat("env ", 60) + "true",
		"bash -c 'if' && " + deep,
	} {
		if got := policy("mgr-").CheckBash(cmd); got.Decision != Ask {
			t.Errorf("CheckBash(%.40q…) = %v %q, want ask", cmd, got.Decision, got.Reasons)
		}
	}
}

// board is the daemon snapshot the policy tests resolve selectors against.
// ab12 and cd34 belong to the caller (fleet mgr-demo); 4cba and 4cbb do not.
var board = []protocol.SessionSummary{
	{ID: "ab12f780-561d-4432-826a-30a311eac23d", ShortID: "ab12", Slug: "mgr-fix-tests", Fleet: "mgr-demo", State: protocol.StateNeedsInput, WaitReason: protocol.WaitReview},
	{ID: "cd34f780-561d-4432-826a-30a311eac23d", ShortID: "cd34", Slug: "mgr-needs-perm", Fleet: "mgr-demo", State: protocol.StateNeedsInput, WaitReason: protocol.WaitInput},
	{ID: "4cbac700-13ae-4a83-9097-92db4e76fae0", ShortID: "4cba", Slug: "cc.opus.ob-effort-high", State: protocol.StateNeedsInput, WaitReason: protocol.WaitReview},
	{ID: "4cbbc700-13ae-4a83-9097-92db4e76fae0", ShortID: "4cbb", Slug: "other-user-session", Fleet: "team", State: protocol.StateWorking},
}

func policy(own string) Policy {
	return Policy{Own: own, Sessions: func() ([]protocol.SessionSummary, error) { return board, nil }}
}

func TestPolicy_CheckBash(t *testing.T) {
	cases := []struct {
		cmd  string
		want Decision
	}{
		// Read-only rex calls and commands that only mention rex pass.
		{"rex ls", Pass},
		{"rex ls -o json | jq .", Pass},
		{"rex status; rex log ab12 -n 50", Pass},
		{"rex -o json ls", Pass},
		{"rex wait 4cba -until needs_input -timeout 10m", Pass},
		{"rex export 4cba -o txt | tail -40", Pass},
		{"rex daemon status", Pass},
		{"rex trust -ls", Pass},
		{"rex config get max_concurrent_sessions", Pass},
		{"rex loop ls", Pass},
		{"rex fleet ls", Pass},
		{"rex prune -dry-run", Pass},
		{"rex --help", Pass},
		{"rex rm -h", Pass},
		{"cd ~/dev/rex && go build ./...", Pass},
		{"grep -rn rex README.md", Pass},
		{"cat > notes.md <<'EOF'\nrex rm ab12 -force\nEOF", Pass},
		{"echo 'rex rm ab12 -force'", Pass},
		// Spawning: only into the caller's fleet, never with -trust.
		{"rex new -tool claude -model haiku -fleet mgr-t -- hi", Pass},
		{"rex new -tool claude -model haiku -fleet=mgr-t -cwd /tmp -- hi", Pass},
		// -expire with a duration schedules the session's removal: the user
		// confirms it, as for rex done. -expire off removes nothing.
		{"rex new -tool claude -model haiku -fleet mgr-t -expire 30m -- hi", Ask},
		{"rex new -tool claude -model haiku -fleet mgr-t -expire=1s -- hi", Ask},
		{"rex new -tool claude -model haiku -fleet mgr-t --expire 2h -- hi", Ask},
		{"rex new -tool claude -model haiku -fleet mgr-t -expire $X -- hi", Ask},
		{"rex new -tool claude -model haiku -fleet mgr-t -expire 30m -expire off -- hi", Pass}, // the last one wins, as in rex new
		{"rex new -tool claude -model haiku -fleet mgr-t -expire off -- hi", Pass},
		{"rex new -tool claude -model haiku -fleet mgr-t -- -expire 30m", Pass}, // prompt text, not a flag
		{"rex new -tool claude -model haiku -expire 30m -- hi", Deny},
		{"rex new -tool claude -model haiku --fleet mgr-t < brief.txt", Pass},
		{"rex new -tool claude -model haiku < brief.txt", Deny},
		{"rex new -tool claude -fleet team -- hi", Deny},
		{`rex new -tool claude -fleet "$F" -- hi`, Deny},
		{"rex new -tool claude -fleet mgr-t -trust -- hi", Deny},
		// Ending or deleting sessions always asks, mine or not.
		{"rex rm ab12 -force", Ask},
		{"rex prune -yes", Ask},
		{"ls; rex prune -yes", Ask},
		{"rex done ab12", Ask},
		{"rex retire ab12", Ask},
		{"rex complete ab12", Ask},
		{"rex archive ab12", Ask},
		{"rex undo ab12 -turns 1 -yes", Ask},
		{"rex --agent rm ab12 -force", Ask},
		{"REX_AGENT=1 rex rm ab12 -force", Ask},
		{"/Users/x/.local/bin/rex rm ab12 -force", Ask},
		{"echo ab12 | xargs rex rm -force", Ask},
		{`bash -c "rex rm ab12 -force"`, Ask},
		{`sh -c 'rex ls && rex rm ab12 -force'`, Ask},
		{`eval "rex rm ab12 -force"`, Ask},
		{"x=$(rex rm ab12 -force)", Ask},
		{"x=`rex rm ab12 -force`", Ask},
		{"for i in ab12; do rex rm $i -force; done", Ask},
		{"f() { rex rm \"$1\" -force; }; f ab12", Ask},
		{"nohup env FOO=1 rex rm ab12 -force &", Ask},
		{"timeout 10 rex rm ab12 -force", Ask},
		{"find . -name x -exec rex rm {} -force \\;", Ask},
		// Steering: pass on the caller's sessions, ask on anyone else's,
		// ask on a session that shows a prompt or question.
		{"rex reply ab12 -- run the tests again", Pass},
		{"rex reply mgr-fix-tests -- hi", Pass},
		{"rex reply ab12f780-561d-4432-826a-30a311eac23d -- hi", Pass},
		{"printf 'more\\n' | rex send ab12", Pass},
		{"rex name ab12 -- better name", Pass},
		{"rex name -clear ab12", Ask}, // a flag before the selector could take it as its value
		{"rex fleet set ab12 mgr-other", Pass},
		{"rex undone ab12", Pass},
		// An expiry removes the session later, even the caller's own: ask,
		// as for rex done. Clearing one (off) is a steer.
		{"rex expire ab12 off", Pass},
		{"rex expire ab12 off -o json", Pass},
		{"rex expire 4cba off", Ask}, // not the caller's session
		{"rex expire ab12 30m", Ask},
		{"rex expire ab12 1s", Ask},
		{"rex expire 4cba 30m", Ask},
		{"rex expire ab12 $D", Ask},
		{"rex expire -o json ab12 off", Ask}, // only <sel> off first is read as off
		{"rex expire -socket /tmp/other.sock ab12 off", Ask},
		{"rex expire ab12 off -socket /tmp/other.sock", Ask},
		{"rex reply cd34 -- 1", Ask},
		{"rex send cd34", Ask},
		{"rex reply 4cba -- yes", Ask},
		{"rex send 4cba", Ask},
		{"rex reply 4cb -- yes", Ask},
		{"rex reply zzzz -- hi", Ask},
		{"rex reply $ID -- hi", Ask},
		{"rex reply -socket /tmp/other.sock ab12 -- hi", Ask},
		{"rex reply", Ask},
		{"rex resume 4cba", Ask},
		{"rex name 4cba x", Ask},
		{"rex rename 4cba mine-now", Ask},
		{"rex fleet set 4cba mgr-mine-now", Ask},
		{"rex fleet unset 4cbb", Ask},
		// A fleet subcommand the guard cannot read asks, as a flag there does:
		// only a literal set or unset has the selector first.
		{"rex fleet $X ab12 mgr-other", Ask},
		{`rex fleet "$X" ab12 mgr-other`, Ask},
		{"rex fleet s* ab12 mgr-other", Ask},
		{"rex fleet $(echo set) ab12 mgr-other", Ask},
		{"rex fleet frob ab12 mgr-other", Ask},
		{"rex frobnicate", Ask},
		{"$REX rm ab12", Pass}, // the guard cannot see through a variable command name
		// Daemon, setup, trust, settings, loops and interactive commands: deny.
		{"rex", Deny},
		{"rex attach ab12", Deny},
		{"rex here", Deny},
		{"rex daemon stop", Deny},
		{"rex daemon restart", Deny},
		{"rex daemon", Deny},
		{"rex reload", Deny},
		{"rex update", Deny},
		{"rex upgrade", Deny},
		{"rex uninstall", Deny},
		{"rex setup -yes", Deny},
		{"rex trust -rm /tmp", Deny},
		{"rex trust ~/dev/api", Deny},
		{"rex config set skip_permissions true", Deny},
		{"rex loop start fix", Deny},
		{"rex onboard", Deny},
		{"rex-daemon -socket /tmp/x.sock", Deny},
		{"/usr/local/bin/rex-daemon", Deny},
		{"pkill -f rex-daemon", Deny},
		{"killall rex", Deny},
		// The strictest decision across a compound command wins.
		{"rex ls && rex daemon stop && rex rm ab12 -force", Deny},
		{"rex reply ab12 -- ok; rex rm ab12 -force", Ask},
		// A command that does not parse but names rex asks.
		{"rex reply ab12 -- 'oops", Ask},
		{"echo 'oops", Pass},
	}
	p := policy("mgr-")
	for _, tc := range cases {
		if got := p.CheckBash(tc.cmd); got.Decision != tc.want {
			t.Errorf("CheckBash(%q) = %v %q, want %v", tc.cmd, got.Decision, got.Reasons, tc.want)
		}
	}
}

// Without -own every session counts as the caller's: steering passes unless
// the session shows a prompt, and new needs no fleet.
func TestPolicy_NoOwner(t *testing.T) {
	p := policy("")
	for cmd, want := range map[string]Decision{
		"rex reply 4cba -- yes":          Pass,
		"rex reply cd34 -- 1":            Ask,
		"rex new -tool claude -- hi":     Pass,
		"rex new -trust -- hi":           Deny,
		"rex rm 4cba -force":             Ask,
		"rex daemon stop":                Deny,
		"rex fleet set 4cba mgr-x":       Pass,
		"echo hi | xargs rex reply 4cba": Ask,
		// An expiry is a removal whoever owns the session.
		"rex new -tool claude -expire 30m -- hi":       Ask,
		"rex new -tool claude -expire off -- hi":       Pass,
		"echo -expire 1s | xargs rex new -tool claude": Ask,
		"rex expire 4cba 30m":                          Ask,
		"rex expire 4cba off":                          Pass,
	} {
		if got := p.CheckBash(cmd); got.Decision != want {
			t.Errorf("CheckBash(%q) = %v %q, want %v", cmd, got.Decision, got.Reasons, want)
		}
	}
}

// When the daemon cannot be asked, steering fails closed; commands that need
// no lookup still decide.
func TestPolicy_SessionsUnavailable(t *testing.T) {
	calls := 0
	p := Policy{Own: "mgr-", Sessions: func() ([]protocol.SessionSummary, error) {
		calls++
		return nil, errors.New("daemon down")
	}}
	if got := p.CheckBash("rex reply ab12 -- hi; rex send ab12"); got.Decision != Ask {
		t.Fatalf("reply with daemon down = %v, want ask", got.Decision)
	}
	if calls != 1 {
		t.Errorf("Sessions called %d times, want 1", calls)
	}
	if got := p.CheckBash("rex ls"); got.Decision != Pass {
		t.Errorf("ls with daemon down = %v, want pass", got.Decision)
	}
}

func TestPolicy_ReasonsNameTheCall(t *testing.T) {
	got := policy("mgr-").CheckBash("rex reply 4cba -- yes")
	if len(got.Reasons) != 1 || !strings.Contains(got.Reasons[0], "4cba") || !strings.Contains(got.Reasons[0], "cc.opus.ob-effort-high") {
		t.Fatalf("reasons = %q", got.Reasons)
	}
}

func TestPolicy_DeeplyNestedShellAsks(t *testing.T) {
	cmd := `bash -c "bash -c \"bash -c 'bash -c \\\"rex ls\\\"'\""`
	if got := policy("mgr-").CheckBash(cmd); got.Decision != Ask {
		t.Fatalf("nested = %v %q, want ask", got.Decision, got.Reasons)
	}
}

// Command lines that read differently to the guard and to rex or the shell
// must not pass: each of these was a bypass of an earlier version.
func TestPolicy_NoParserDifferential(t *testing.T) {
	cases := []struct {
		cmd  string
		want Decision
	}{
		// rex new is parsed with rex's own flag set: arity, duplicates, bools.
		{"rex new -tool claude -name -h -- x", Deny},
		{"rex new -tool claude -name -fleet mgr-x -- hi", Deny},
		{"rex new -tool claude -fleet mgr-x -fleet other -- hi", Deny},
		{"rex new -tool claude -fleet other -fleet mgr-x -- hi", Pass},
		{"rex new -tool claude -fleet mgr-x -trust=false -- hi", Pass},
		{"rex new -tool claude -fleet mgr-x -trust=1 -- hi", Deny},
		{"rex new -tool claude -fleet mgr-x -bogus -- hi", Deny},
		{"rex new -tool claude -fleet mgr-x hello -fleet team", Deny},
		{"rex new -h", Pass},
		// Read-only flags count only when true.
		{"rex update -check=false", Deny},
		{"rex uninstall -dry-run=false", Deny},
		{"rex prune -dry-run=false", Ask},
		// The selector must come first; -socket anywhere asks.
		{"rex reply -raw 4cba -- yes", Ask},
		{"rex reply ab12 --socket=/tmp/other.sock -- hi", Ask},
		{"rex fleet set -o json 4cba mgr-x", Ask},
		// Launchers reach shells, eval and kill commands too.
		{`env bash -c "rex rm ab12 -force"`, Ask},
		{`nohup sh -c 'rex daemon stop'`, Deny},
		{"sudo pkill -f rex-daemon", Deny},
		{"env eval rex rm ab12 -force", Ask},
		{`xargs -I{} sh -c 'rex reply {} -- hi'`, Ask},
		// A shell reading a script, stdin or a heredoc cannot be checked.
		{"echo 'rex rm ab12 -force' | sh", Ask},
		{"bash <<'EOF'\nrex daemon stop\nEOF", Ask},
		{`bash <<< "rex rm ab12 -force"`, Ask},
		{"source ./rex-cleanup.sh", Ask},
		{". ./rex-cleanup.sh", Ask},
		{"bash ./build.sh", Pass},
		// A command name built at run time.
		{"re? rm ab12 -force", Ask},
		{"{rex,} daemon stop", Ask},
		{"/usr/local/bin/r*x ls", Ask},
		{"REX=rex; $REX rm ab12 -force", Ask},
		{"$EDITOR notes.md", Pass},
	}
	p := policy("mgr-")
	for _, tc := range cases {
		if got := p.CheckBash(tc.cmd); got.Decision != tc.want {
			t.Errorf("CheckBash(%q) = %v %q, want %v", tc.cmd, got.Decision, got.Reasons, tc.want)
		}
	}
}

// Launchers that take a whole command line as one argument (script -c,
// env -S, ssh, watch) have that line read too.
func TestPolicy_LauncherCommandStrings(t *testing.T) {
	p := policy("mgr-")
	for cmd, want := range map[string]Decision{
		`script -q -c "rex rm ab12 -force" /dev/null`: Ask,
		`env -S "rex daemon stop"`:                    Deny,
		`ssh host 'rex rm ab12 -force'`:               Ask,
		`watch -n 5 'rex daemon stop'`:                Deny,
		`ssh host 'cd /srv && rex ls'`:                Ask, // ssh re-splits its string
		`ssh host uptime`:                             Pass,
	} {
		if got := p.CheckBash(cmd); got.Decision != want {
			t.Errorf("CheckBash(%q) = %v %q, want %v", cmd, got.Decision, got.Reasons, want)
		}
	}
}

// Strict asks for any code the guard cannot read, whether or not the line
// mentions rex; the default asks only when it does.
func TestPolicy_Strict(t *testing.T) {
	strict := policy("mgr-")
	strict.Strict = true
	loose := policy("mgr-")
	cases := []struct {
		cmd           string
		strict, loose Decision
	}{
		{"bash ./build.sh", Ask, Pass},
		{"echo hi | sh", Ask, Pass},
		{"source ~/.zshrc", Ask, Pass},
		{"$EDITOR notes.md", Ask, Pass},
		{"x=r; ${x}ex rm ab12 -force", Ask, Pass},
		{`bash -c "$CMD"`, Ask, Pass},
		{"ls -la && go test ./...", Pass, Pass},
		{"rex ls", Pass, Pass},
		{"rex rm ab12 -force", Ask, Ask},
	}
	for _, tc := range cases {
		if got := strict.CheckBash(tc.cmd); got.Decision != tc.strict {
			t.Errorf("strict CheckBash(%q) = %v %q, want %v", tc.cmd, got.Decision, got.Reasons, tc.strict)
		}
		if got := loose.CheckBash(tc.cmd); got.Decision != tc.loose {
			t.Errorf("default CheckBash(%q) = %v %q, want %v", tc.cmd, got.Decision, got.Reasons, tc.loose)
		}
	}
}

// fleet's subcommand must come first: a flag before it could leave the
// guard resolving the subcommand word as the selector.
func TestPolicy_FleetSubcommandFirst(t *testing.T) {
	sessions := append([]protocol.SessionSummary{
		{ID: "5e7f0000-0000-4000-8000-000000000000", ShortID: "5e7f", Slug: "set", Fleet: "mgr-demo", State: protocol.StateNeedsInput, WaitReason: protocol.WaitReview},
	}, board...)
	p := Policy{Own: "mgr-", Sessions: func() ([]protocol.SessionSummary, error) { return sessions, nil }}
	for cmd, want := range map[string]Decision{
		"rex fleet --agent set 4cba mgr-x": Ask,
		"rex fleet -o json set ab12 mgr-x": Ask,
		"rex fleet set ab12 mgr-x":         Pass,
		"rex fleet set 4cba mgr-x":         Ask,
	} {
		if got := p.CheckBash(cmd); got.Decision != want {
			t.Errorf("CheckBash(%q) = %v %q, want %v", cmd, got.Decision, got.Reasons, want)
		}
	}
}

// Launchers that hand their arguments to a shell as one string (ssh, watch,
// script, parallel, flock -c, env -S, su) re-split them, so a rex word in
// their arguments asks at least, and both readings count.
func TestPolicy_ShellStringLaunchers(t *testing.T) {
	p := policy("mgr-")
	for cmd, want := range map[string]Decision{
		`ssh host bash -c "'rex rm ab12 -force'"`: Ask,
		`env -S 'rex rm ab12 -force' rex ls`:      Ask,
		`parallel 'rex rm {} -force' ::: ab12`:    Ask,
		`flock /tmp/l -c 'rex daemon stop'`:       Deny,
		// Quoting, an attached option value and a host do not hide the word.
		`flock /tmp/l -c "re""x rm ab12 -force"`:      Ask,
		`script -q /dev/null -c "r'e'x rm ab12"`:      Ask,
		`env -S"rex rm ab12 -force"`:                  Ask,
		`env --split-string="rex rm ab12"`:            Ask,
		`ssh localhost rex rm ab12`:                   Ask,
		`ssh host rex daemon stop`:                    Deny,
		`watch rex status`:                            Ask,
		`su -c 'rex rm ab12 -force' me`:               Ask,
		`timeout 10 rex wait ab12 -until needs_input`: Pass,
		`env FOO=1 rex ls`:                            Pass,
		`nohup rex wait ab12 -until needs_input &`:    Pass,
	} {
		if got := p.CheckBash(cmd); got.Decision != want {
			t.Errorf("CheckBash(%q) = %v %q, want %v", cmd, got.Decision, got.Reasons, want)
		}
	}
}

// A shell-string launcher's arguments are read again joined, the way the
// shell that receives them sees them: escapes and quotes are undone, and
// the command may start after the launcher's own options and host.
func TestPolicy_ShellStringJoined(t *testing.T) {
	p := policy("mgr-")
	for cmd, want := range map[string]Decision{
		`ssh host "r\ex rm ab12 -force"`:             Ask,
		`env -iS 'rex daemon stop'`:                  Deny,
		`ssh -p 22 host 'bash -c "rex daemon stop"'`: Deny,
		`ssh host 'r\e\x daemon stop'`:               Deny,
		`watch -n 5 "re""x daemon stop"`:             Deny,
		`env -iS 'rex ls'`:                           Ask, // -S in a cluster
		`ssh host ls`:                                Pass,
		`ssh -p 22 host 'tail -f /var/log/app.log'`:  Pass,
	} {
		if got := p.CheckBash(cmd); got.Decision != want {
			t.Errorf("CheckBash(%q) = %v %q, want %v", cmd, got.Decision, got.Reasons, want)
		}
	}
}

// GNU env accepts any unique prefix of a long option, so --split and --s
// mean --split-string.
func TestPolicy_EnvSplitStringAbbreviations(t *testing.T) {
	p := policy("mgr-")
	for cmd, want := range map[string]Decision{
		`env --split 'rex ls'`:            Ask,
		`env --s='rex ls'`:                Ask,
		`env --split-string='rex ls'`:     Ask,
		`env --unset=FOO rex ls`:          Pass,
		`env --ignore-environment rex ls`: Pass,
	} {
		if got := p.CheckBash(cmd); got.Decision != want {
			t.Errorf("CheckBash(%q) = %v %q, want %v", cmd, got.Decision, got.Reasons, want)
		}
	}
}

// A command the guard does not know may still run rex from its arguments
// (setsid, strace, taskset, chroot, systemd-run, tmux, screen, or any other
// wrapper): an argument that is the rex program starts a command, read as
// if another program added arguments to it. Commands that only read their
// arguments as data (grep, git, cat) are not wrappers.
func TestPolicy_UnknownWrappers(t *testing.T) {
	p := policy("mgr-")
	for cmd, want := range map[string]Decision{
		"setsid rex rm ab12 -force":                Ask,
		"strace -f rex daemon stop":                Deny,
		"taskset -c 0 rex rm ab12 -force":          Ask,
		"chroot / rex daemon stop":                 Deny,
		"systemd-run --user rex rm ab12 -force":    Ask,
		"screen -dm rex daemon stop":               Deny,
		"tmux new-session -d 'rex rm ab12 -force'": Ask,
		"some-wrapper rex rm ab12 -force":          Ask,
		"some-wrapper rex reply ab12 -- hi":        Ask,
		"some-wrapper rex ls":                      Pass,
		"setsid rex wait ab12 -until needs_input":  Pass,
		"grep -rn rex README.md":                   Pass,
		"git -C ~/dev/rex log --oneline -3":        Pass,
		"cat ~/dev/rex/README.md":                  Pass,
		"echo rex rm ab12 -force":                  Pass,
		"gh pr view 44 --repo TristanBietsch/rex":  Pass,
		"code /Users/x/Documents/dev/rex":          Pass,
		"some-tool ~/Documents/dev/rex":            Pass,
		"foo sh -c 'rex daemon stop'":              Deny,
		"foo eval rex rm ab12 -force":              Ask,
	} {
		if got := p.CheckBash(cmd); got.Decision != want {
			t.Errorf("CheckBash(%q) = %v %q, want %v", cmd, got.Decision, got.Reasons, want)
		}
	}
}

// Inline code given to an interpreter (python -c, perl -e, node -e, ...) is
// code the guard cannot read: it asks when the line mentions rex, and
// always under -strict. A script file is out of reach in both modes.
func TestPolicy_InterpreterInlineCode(t *testing.T) {
	strict := policy("mgr-")
	strict.Strict = true
	loose := policy("mgr-")
	cases := []struct {
		cmd           string
		strict, loose Decision
	}{
		{`python3 -c "import os; os.system('rex rm ab12 -force')"`, Ask, Ask},
		{`perl -e 'system("rex daemon stop")'`, Ask, Ask},
		{`node -e "require('child_process').execSync('rex rm x')"`, Ask, Ask},
		{`ruby -e 'system("rex rm ab12")'`, Ask, Ask},
		{`osascript -e 'do shell script "rex rm ab12"'`, Ask, Ask},
		{`deno eval "Deno.run({cmd: ['rex', 'rm', 'x']})"`, Ask, Ask},
		{`python3 -Ic 'print(1)'`, Ask, Pass},
		{`python3 -c "$CODE"`, Ask, Pass},
		{`python3 script.py`, Pass, Pass},
		{`node build.js`, Pass, Pass},
		// Flags read the way the interpreter reads them.
		{`python3 -cprint(1)`, Ask, Pass},
		{`python3.12 -c 'import os; os.system("rex rm x")'`, Ask, Ask},
		{`node --eval="require('child_process').execSync('rex rm x')"`, Ask, Ask},
		{`awk 'BEGIN { system("rex rm ab12") }'`, Ask, Ask},
		{`sed 's/x/rex rm ab12/e' f.txt`, Ask, Ask},
		{`pwsh -Command 'rex rm ab12'`, Ask, Ask},
		{`Rscript -e 'system("rex rm x")'`, Ask, Ask},
		{`awk '{ print $1 }' f.txt`, Ask, Pass},
		{`python3 -u script.py`, Pass, Pass},
	}
	for _, tc := range cases {
		if got := strict.CheckBash(tc.cmd); got.Decision != tc.strict {
			t.Errorf("strict CheckBash(%q) = %v %q, want %v", tc.cmd, got.Decision, got.Reasons, tc.strict)
		}
		if got := loose.CheckBash(tc.cmd); got.Decision != tc.loose {
			t.Errorf("default CheckBash(%q) = %v %q, want %v", tc.cmd, got.Decision, got.Reasons, tc.loose)
		}
	}
}

// git, gh, vim and nvim can run a command from their options (git -c
// core.pager=…, gh alias '!…', vim -c '!…'), so a rex word in such an
// option asks; as plain readers of paths they pass. A path whose last
// part is rex only counts as the rex program when it looks like one.
func TestPolicy_OptionExecAndRexPaths(t *testing.T) {
	strict := policy("mgr-")
	strict.Strict = true
	for cmd, want := range map[string]Decision{
		`git -c core.pager='rex rm ab12 -force' log`: Ask,
		`git -c alias.x='!rex daemon stop' x`:        Deny, // the alias runs rex daemon stop
		`gh alias set x '!rex rm ab12'`:              Ask,
		`vim -c '!rex rm ab12'`:                      Ask,
		`nvim '+!rex rm ab12'`:                       Ask,
		// Strict asks whenever another command takes rex in its arguments;
		// TestPolicy_UnknownWrappers shows these pass by default.
		"git -C ~/Documents/dev/rex status":                     Ask,
		"gh pr view 44 --repo TristanBietsch/rex":               Ask,
		"code /Users/x/Documents/dev/rex":                       Ask,
		"some-tool ~/Documents/dev/rex":                         Ask,
		"some-tool ~/.local/bin/rex rm ab12":                    Ask,
		"some-tool ./rex rm ab12":                               Ask,
		"/Users/x/.claude/skills/rex/scripts/fleet.sh":          Pass,
		"/Users/x/.claude/skills/rex/scripts/await.sh ab12 30m": Pass,
	} {
		if got := strict.CheckBash(cmd); got.Decision != want {
			t.Errorf("strict CheckBash(%q) = %v %q, want %v", cmd, got.Decision, got.Reasons, want)
		}
	}
}

// Every exec option counts, not only the first, and its value is read as
// the command line the shell will run (escapes undone); a computed word
// after rex in a wrapper's arguments is a rex call.
func TestPolicy_EveryExecOptionAndComputedVerb(t *testing.T) {
	p := policy("mgr-")
	for cmd, want := range map[string]Decision{
		`git -c a=b -c core.pager='r\ex rm ab12' log`:      Ask,
		`vim -c 'set nu' -c '!r\ex daemon stop'`:           Deny,
		`git -c alias.x='!r\ex daemon stop' x`:             Deny,
		`some-tool rex "$SUB" ab12`:                        Ask,
		`some-tool rex re?? ab12`:                          Ask,
		`git -c user.name='Jo Doe' -c core.editor=vim log`: Pass,
	} {
		if got := p.CheckBash(cmd); got.Decision != want {
			t.Errorf("CheckBash(%q) = %v %q, want %v", cmd, got.Decision, got.Reasons, want)
		}
	}
}

// The strict backstop: any command other than rex whose arguments mention
// rex asks, and an interpreter with no script file (code from stdin or a
// heredoc) asks. It covers exec options the guard does not list (rg --pre,
// git rebase -x, sort --compress-program) without listing them.
func TestPolicy_StrictBackstop(t *testing.T) {
	strict := policy("mgr-")
	strict.Strict = true
	loose := policy("mgr-")
	cases := []struct {
		cmd           string
		strict, loose Decision
	}{
		{"rg --pre 'rex rm ab12' pattern .", Ask, Pass},
		{"git rebase -x 'rex rm ab12' HEAD~3", Ask, Pass},
		{"git bisect run rex daemon stop", Ask, Pass},
		{"sort --compress-program=rex f.txt", Ask, Pass},
		{"python3 <<'EOF'\nimport os\nos.system('rex rm ab12')\nEOF", Ask, Ask},
		{"echo 'print(1)' | python3", Ask, Pass},
		{"awk -f prog.awk -e 'BEGIN { print 1 }'", Ask, Pass},
		{"rex ls -o json | jq '.data[].slug'", Pass, Pass},
		{"python3 script.py", Pass, Pass},
		{"/Users/x/.claude/skills/rex/scripts/result.sh ab12", Pass, Pass},
		// A heredoc or here-string body is input the backstop must see.
		{"python3 -W x <<'EOF'\nimport os\nos.system('rex rm ab12')\nEOF", Ask, Ask},
		{"cat > notes.md <<'EOF'\nrex rm ab12 -force\nEOF", Ask, Pass},
		{"python3 -X dev <<< 'print(1)'", Ask, Pass}, // code from a here-string
		// awk: any flag beyond -f/-v/-F may carry an inline program.
		{`awk --sour='BEGIN { print 1 }' -f p.awk`, Ask, Pass},
		{"awk -f p.awk -v n=1 data.txt", Pass, Pass},
		// An unknown wrapper is read from every start position.
		{"foo sh -c 'echo hi' rex daemon stop", Deny, Deny},
	}
	for _, tc := range cases {
		if got := strict.CheckBash(tc.cmd); got.Decision != tc.strict {
			t.Errorf("strict CheckBash(%q) = %v %q, want %v", tc.cmd, got.Decision, got.Reasons, tc.strict)
		}
		if got := loose.CheckBash(tc.cmd); got.Decision != tc.loose {
			t.Errorf("default CheckBash(%q) = %v %q, want %v", tc.cmd, got.Decision, got.Reasons, tc.loose)
		}
	}
}

// ANSI-C quoting ($'...') is decoded the way bash and zsh decode it, so
// an escaped rex is still rex, with or without -strict.
func TestPolicy_ANSICQuoting(t *testing.T) {
	strict := policy("mgr-")
	strict.Strict = true
	loose := policy("mgr-")
	cases := []struct {
		cmd           string
		strict, loose Decision
	}{
		{`$'\x72ex' rm -all`, Ask, Ask},
		{`$'r\145x' trust`, Deny, Deny},
		{`$'rex' daemon stop`, Deny, Deny},
		{`$'\x72ex' daemon stop`, Deny, Deny},
		{`$'rex' daemon stop`, Deny, Deny},
		{`$'\U00000072ex' daemon stop`, Deny, Deny},
		{`$'\x72ex\0junk' daemon stop`, Deny, Deny}, // bash ends the word at NUL
		{`$'\x72ex' send other "yes"`, Ask, Ask},
		{`script -q /dev/null $'\x72ex' trust /dir`, Deny, Deny},
		{`cat <<< $'\x72ex rm ab12'`, Ask, Pass},
		{`echo $'a\tb'`, Pass, Pass},
		{`$'\x72ex' ls`, Pass, Pass},
	}
	for _, tc := range cases {
		if got := strict.CheckBash(tc.cmd); got.Decision != tc.strict {
			t.Errorf("strict CheckBash(%q) = %v %q, want %v", tc.cmd, got.Decision, got.Reasons, tc.strict)
		}
		if got := loose.CheckBash(tc.cmd); got.Decision != tc.loose {
			t.Errorf("default CheckBash(%q) = %v %q, want %v", tc.cmd, got.Decision, got.Reasons, tc.loose)
		}
	}
}

func TestAnsiC(t *testing.T) {
	for in, want := range map[string]string{
		`rex`:            "rex",
		`\x72ex`:         "rex",
		`r\145x`:         "rex",
		`r\U00000065x`:   "rex",
		`a\tb\n`:         "a\tb\n",
		`\\\'\"\?`:       `\'"?`,
		`\e\E\a\b\f\r\v`: "\x1b\x1b\a\b\f\r\v",
		`\cA\c[`:         "\x01\x1b",
		`\q`:             `\q`,
		`\x`:             `\x`,
		`re\0x`:          "re",
		`\x72\x657`:      "re7",
	} {
		if got := ansiC(in); got != want {
			t.Errorf("ansiC(%q) = %q, want %q", in, got, want)
		}
	}
}

// expect runs Tcl that can spawn rex; at, batch and crontab run command
// lines read from stdin or a file the guard cannot see. A line that names
// rex asks even without -strict.
func TestPolicy_SchedulersAndExpect(t *testing.T) {
	strict := policy("mgr-")
	strict.Strict = true
	loose := policy("mgr-")
	cases := []struct {
		cmd           string
		strict, loose Decision
	}{
		{`expect -c 'spawn rex trust /tmp/x; interact'`, Deny, Deny},
		{`expect -c "spawn rex daemon stop"`, Deny, Deny},
		{`expect -f - <<< 'spawn rex rm ab12'`, Ask, Ask},
		{`echo 'rex trust /tmp/x' | at now`, Ask, Ask},
		{`echo 'rex trust /tmp/x' | batch`, Ask, Ask},
		{`(crontab -l; echo '* * * * * rex trust /tmp/x') | crontab -`, Ask, Ask},
		{`crontab jobs.txt`, Ask, Pass},
		{`echo 'make' | at now + 1 minute`, Ask, Pass},
		{`echo 'rex rm ab12' | sudo crontab -`, Ask, Ask},
		{`crontab -l`, Pass, Pass},
		{`at -l`, Pass, Pass},
		{`at -r 12 14`, Pass, Pass},
		{`crontab -u bob -l`, Pass, Pass},
		// A flag value that looks like a list flag still installs a job.
		{`echo 'rex trust /tmp/x' | at -q -l now`, Ask, Ask},
		{`echo 'rex trust /tmp/x' | crontab -u -l -`, Ask, Ask},
		{`at -l -f job.sh`, Ask, Pass},
		// expect runs Tcl, which can build a name no shell reading sees.
		{`expect script.exp`, Ask, Pass},
		{`expect -c 'spawn ls; interact'`, Ask, Pass},
		{`expect -c 'set c [string map {Q r} Qex]; spawn $c trust /d'`, Ask, Pass},
	}
	for _, tc := range cases {
		if got := strict.CheckBash(tc.cmd); got.Decision != tc.strict {
			t.Errorf("strict CheckBash(%q) = %v %q, want %v", tc.cmd, got.Decision, got.Reasons, tc.strict)
		}
		if got := loose.CheckBash(tc.cmd); got.Decision != tc.loose {
			t.Errorf("default CheckBash(%q) = %v %q, want %v", tc.cmd, got.Decision, got.Reasons, tc.loose)
		}
	}
}
