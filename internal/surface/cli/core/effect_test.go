package core

import (
	"strings"
	"testing"
)

// Every command must say what it does, so a guard never meets a command
// whose effect it has to guess.
func TestCommands_EveryCommandHasAnEffect(t *testing.T) {
	for _, c := range Commands {
		if c.Effect == EffectUnset {
			t.Errorf("command %q has no Effect", c.Name)
		}
		for sub, e := range c.SubEffects {
			if e == EffectUnset {
				t.Errorf("command %q subcommand %q has no Effect", c.Name, sub)
			}
		}
	}
}

// A command whose synopsis lists subcommands ("start|stop|…") must give
// each one an effect, so a new subcommand cannot inherit a weaker one.
func TestCommands_ListedSubcommandsHaveEffects(t *testing.T) {
	for _, c := range Commands {
		first, _, _ := strings.Cut(c.Args, " ")
		if !strings.Contains(first, "|") {
			continue
		}
		for _, sub := range strings.Split(first, "|") {
			if _, ok := c.SubEffects[sub]; !ok {
				t.Errorf("command %q lists subcommand %q in Args but SubEffects has no entry", c.Name, sub)
			}
		}
	}
}

func TestEffectOf(t *testing.T) {
	cases := []struct {
		args []string
		verb string
		want Effect
	}{
		{nil, "", EffectInteractive},
		{[]string{"--quiet-boot"}, "", EffectInteractive},
		{[]string{"ls"}, "ls", EffectRead},
		{[]string{"-o", "json", "ls"}, "ls", EffectRead},
		{[]string{"--agent", "rm", "ab12", "-force"}, "rm", EffectRemove},
		{[]string{"-h"}, "", EffectRead},
		{[]string{"help", "rm"}, "", EffectRead},
		{[]string{"--version"}, "", EffectRead},
		{[]string{"rm", "-h"}, "rm", EffectRead},
		{[]string{"reply", "ab12", "--", "-h"}, "reply", EffectSteer},
		{[]string{"new", "-tool", "claude", "--", "hi"}, "new", EffectSpawn},
		{[]string{"reply", "ab12", "--", "hi"}, "reply", EffectSteer},
		{[]string{"retire", "ab12"}, "done", EffectRemove},
		{[]string{"unretire", "ab12"}, "undone", EffectSteer},
		// An expiry ends the session later, so it is a removal; only
		// `<sel> off`, which ends nothing, is a steer.
		{[]string{"expire", "ab12", "off"}, "expire", EffectSteer},
		{[]string{"expire", "ab12", "off", "-o", "json", "--agent"}, "expire", EffectSteer},
		{[]string{"expire", "ab12", "30m"}, "expire", EffectRemove},
		{[]string{"expire", "ab12", "1s"}, "expire", EffectRemove},
		{[]string{"expire", "ab12"}, "expire", EffectRemove},
		{[]string{"expire", "-o", "json", "ab12", "off"}, "expire", EffectRemove},
		{[]string{"expire", "ab12", "off", "1s"}, "expire", EffectRemove},
		{[]string{"expire", "ab12", "off", "--", "1s"}, "expire", EffectRemove},
		{[]string{"expire", "ab12", "off", "-x"}, "expire", EffectRemove},
		{[]string{"expire", "ab12", "OFF"}, "expire", EffectRemove},
		{[]string{"prune", "-yes"}, "prune", EffectRemove},
		{[]string{"prune", "-dry-run"}, "prune", EffectRead},
		{[]string{"prune", "-dry-run", "-yes"}, "prune", EffectRemove},
		{[]string{"daemon", "status"}, "daemon", EffectRead},
		{[]string{"daemon", "stop"}, "daemon", EffectAdmin},
		{[]string{"daemon"}, "daemon", EffectAdmin},
		{[]string{"config", "get", "x"}, "config", EffectRead},
		{[]string{"config", "set", "x", "y"}, "config", EffectAdmin},
		{[]string{"trust", "-ls"}, "trust", EffectRead},
		{[]string{"trust", "-rm", "/tmp", "-ls"}, "trust", EffectAdmin},
		{[]string{"trust", "/tmp"}, "trust", EffectAdmin},
		{[]string{"fleet", "ls"}, "fleet", EffectRead},
		{[]string{"fleet", "set", "ab12", "x"}, "fleet", EffectSteer},
		{[]string{"loop", "ls"}, "loop", EffectRead},
		{[]string{"loop", "start", "x"}, "loop", EffectAdmin},
		{[]string{"onboard", "-check"}, "onboard", EffectRead},
		{[]string{"onboard"}, "onboard", EffectInteractive},
		{[]string{"update", "-check"}, "update", EffectRead},
		{[]string{"update"}, "update", EffectAdmin},
		{[]string{"attach", "ab12"}, "attach", EffectInteractive},
		{[]string{"hook", "pre-tool-use"}, "hook", EffectRead},
		// A read-only flag counts only when every use of it is true.
		{[]string{"update", "-check=false"}, "update", EffectAdmin},
		{[]string{"uninstall", "-dry-run=false"}, "uninstall", EffectAdmin},
		{[]string{"prune", "-dry-run=true"}, "prune", EffectRead},
		{[]string{"prune", "-dry-run", "-dry-run=false"}, "prune", EffectRemove},
		{[]string{"trust", "-ls=0"}, "trust", EffectAdmin},
		// Help counts only as the first argument: later, -h may be a flag's value.
		{[]string{"new", "-name", "-h", "--", "x"}, "new", EffectSpawn},
		{[]string{"rm", "ab12", "-h"}, "rm", EffectRemove},
		{[]string{"rm", "--help"}, "rm", EffectRead},
		// A subcommand counts only after nothing but output flags; any other
		// flag may take the next word as its value, so the strict Effect applies.
		{[]string{"loop", "-cwd", "ls", "start", "x"}, "loop", EffectAdmin},
		{[]string{"config", "-o", "json", "get", "k"}, "config", EffectRead},
		{[]string{"config", "--socket=/tmp/s", "list"}, "config", EffectRead},
		{[]string{"daemon", "-x", "status"}, "daemon", EffectAdmin},
	}
	for _, tc := range cases {
		cmd, _, got, ok := EffectOf(tc.args)
		if !ok {
			t.Errorf("EffectOf(%q): not found", tc.args)
			continue
		}
		if got != tc.want || cmd.Name != tc.verb {
			t.Errorf("EffectOf(%q) = %q %v, want %q %v", tc.args, cmd.Name, got, tc.verb, tc.want)
		}
	}
}

func TestEffectOf_UnknownVerb(t *testing.T) {
	if _, _, _, ok := EffectOf([]string{"frobnicate"}); ok {
		t.Fatal("EffectOf(frobnicate) found a command")
	}
}

func TestEffectOf_RestStartsAfterVerb(t *testing.T) {
	_, rest, _, _ := EffectOf([]string{"-o", "json", "reply", "ab12", "--", "hi"})
	if strings.Join(rest, " ") != "ab12 -- hi" {
		t.Fatalf("rest = %q", rest)
	}
}

func TestEffectOf_OutputFlagsAndEdges(t *testing.T) {
	cases := []struct {
		args []string
		want Effect
	}{
		{[]string{"daemon", "--agent", "status"}, EffectRead},
		{[]string{"daemon", "--no-color", "-o=json", "logs"}, EffectRead},
		{[]string{"daemon", "--", "status"}, EffectAdmin},
		{[]string{"prune", "--agent", "-o", "json", "-dry-run"}, EffectRead},
		{[]string{"prune", "-dry-run", "--", "x"}, EffectRead},
		{[]string{"prune", "-dry-run", "-x"}, EffectRemove},
		{[]string{"trust", "-ls", "/tmp"}, EffectAdmin},
		{[]string{"prune"}, EffectRemove},
	}
	for _, tc := range cases {
		if _, _, got, _ := EffectOf(tc.args); got != tc.want {
			t.Errorf("EffectOf(%q) = %v, want %v", tc.args, got, tc.want)
		}
	}
	if _, _, _, ok := EffectOf([]string{"-o"}); ok {
		t.Error("EffectOf(-o) with no value found a command")
	}
}

func TestEffect_String(t *testing.T) {
	for e, want := range map[Effect]string{EffectUnset: "unset", EffectRead: "read", EffectInteractive: "interactive", Effect(99): "unknown"} {
		if got := e.String(); got != want {
			t.Errorf("Effect(%d).String() = %q, want %q", e, got, want)
		}
	}
}
