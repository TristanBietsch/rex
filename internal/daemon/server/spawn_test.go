package server

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/catalog/registry"
	"github.com/tristanbietsch/rex/internal/daemon/adapter"
	"github.com/tristanbietsch/rex/internal/daemon/childenv"
)

// legacyArgv is handleNewSession's inline argv construction as it was before
// buildArgv was extracted. The golden test pins buildArgv to it.
func legacyArgv(tool registry.Tool, model registry.Model, effort string, trust, skip []string) []string {
	cmdArgs := append([]string{}, tool.Command...)
	cmdArgs = append(cmdArgs, model.Args...)
	if model.Effort != nil && effort != "" && model.Effort.ArgTemplate != "" {
		rendered := strings.ReplaceAll(model.Effort.ArgTemplate, "{value}", effort)
		cmdArgs = append(cmdArgs, strings.Fields(rendered)...)
	}
	cmdArgs = append(cmdArgs, trust...)
	cmdArgs = append(cmdArgs, skip...)
	if tool.Detect.Kind == "hooks" && tool.Detect.Format == "claude" {
		cmdArgs = append(cmdArgs, adapter.ClaudeHookArgs()...)
	}
	return cmdArgs
}

func TestBuildArgvGoldenEveryBuiltin(t *testing.T) {
	reg, err := registry.Load("")
	require.NoError(t, err)
	n := 0
	for _, tool := range reg.Tools {
		trust := []string{"--trusted", "x y"}
		for _, model := range tool.Models {
			efforts := []string{""}
			if model.Effort != nil {
				efforts = append(efforts, model.Effort.Options...)
			}
			for _, effort := range efforts {
				for _, tr := range [][]string{nil, trust} {
					for _, skip := range []bool{false, true} {
						var skipArgs []string
						if skip {
							skipArgs = tool.SkipPermissionsArgs
						}
						spec := spawnSpec{Tool: tool, Model: model, Effort: effort, CWD: "/w",
							Trust: trustDecision{Args: tr, Trusted: true}, SkipPermissions: skip, HookFile: "/h", SessionID: "sid"}
						require.Equal(t, legacyArgv(tool, model, effort, tr, skipArgs), buildArgv(spec),
							"%s/%s effort=%q trust=%v skip=%v", tool.ID, model.ID, effort, tr, skip)
						n++
					}
				}
			}
		}
	}
	require.Greater(t, n, 50)
}

func TestBuildArgvLiterals(t *testing.T) {
	reg, err := registry.Load("")
	require.NoError(t, err)
	tool, model, ok := reg.FindModel("codex", "gpt-6.2-sol")
	require.True(t, ok)
	require.Equal(t,
		[]string{"codex", "--model", "gpt-6.2-sol", "-c", "model_reasoning_effort=high"},
		buildArgv(spawnSpec{Tool: tool, Model: model, Effort: "high"}))

	tool, model, ok = reg.FindModel("claude", "opus")
	require.True(t, ok)
	got := buildArgv(spawnSpec{Tool: tool, Model: model, Effort: "max", Trust: trustDecision{Args: []string{"--t"}}})
	want := append([]string{}, tool.Command...)
	want = append(want, "--model", "opus", "--effort=max", "--t")
	require.Equal(t, want, got[:len(want)])
	require.Equal(t, adapter.ClaudeHookArgs(), got[len(want):], "hook args come last, before the prompt")
}

func TestChildEnvFor(t *testing.T) {
	hook := registry.Tool{Detect: registry.Detect{Kind: "hooks"}}
	hf := filepath.Join(t.TempDir(), "hooks.log")
	require.Equal(t,
		[]string{adapter.HookFileEnv + "=" + filepath.ToSlash(hf)},
		childEnvFor(spawnSpec{Tool: hook, HookFile: hf, SessionID: "abc"}))

	require.Empty(t,
		childEnvFor(spawnSpec{Tool: registry.Tool{}, HookFile: hf, SessionID: "abc"}),
		"no hook env for tools that are not hook-detected")

	osc := registry.Tool{Detect: registry.Detect{Kind: "heuristic", Status: registry.StatusOSC7501},
		StatusEnv: []string{"AGY_CLI_OSC7501=on"}}
	require.Equal(t, []string{"AGY_CLI_OSC7501=on"},
		childEnvFor(spawnSpec{Tool: osc, HookFile: hf, SessionID: "abc"}),
		"status_env is added, and no hook env")

	osc.StatusEnv = nil
	require.Empty(t,
		childEnvFor(spawnSpec{Tool: osc, HookFile: hf, SessionID: "abc"}),
		"a tool that answers the query needs no env")
}

// The agent is not told its session id: an id in the environment is a
// handle for driving the session through rex.
func TestChildEnvFor_NoSessionID(t *testing.T) {
	for _, tool := range []registry.Tool{
		{},
		{Detect: registry.Detect{Kind: "hooks"}},
		{Detect: registry.Detect{Kind: "heuristic", Status: registry.StatusOSC7501}, StatusEnv: []string{"X=1"}},
	} {
		for _, kv := range childEnvFor(spawnSpec{Tool: tool, HookFile: "/h", SessionID: "abc"}) {
			require.NotContains(t, kv, "REX_SESSION_ID")
		}
	}
}

// Only tools on the OSC 7501 channel lose the tmux / terminal-program vars.
func TestChildEnvDropFor(t *testing.T) {
	osc := registry.Tool{Detect: registry.Detect{Kind: "heuristic", Status: registry.StatusOSC7501}}
	require.Equal(t, []string{"TMUX", "TMUX_PANE", "TERM_PROGRAM", "TERM_PROGRAM_VERSION"},
		childEnvDropFor(spawnSpec{Tool: osc}))
	require.Empty(t, childEnvDropFor(spawnSpec{Tool: registry.Tool{Detect: registry.Detect{Kind: "heuristic"}}}))
	require.Empty(t, childEnvDropFor(spawnSpec{Tool: registry.Tool{Detect: registry.Detect{Kind: "hooks", Format: "claude"}}}))
}

func TestBuildArgvSkipPermissions(t *testing.T) {
	reg, err := registry.Load("")
	require.NoError(t, err)
	for _, id := range []string{"claude", "antigravity", "echo"} {
		tool, ok := reg.Find(id)
		require.True(t, ok)
		model := tool.Models[0]
		off := buildArgv(spawnSpec{Tool: tool, Model: model})
		require.NotContains(t, off, "--dangerously-skip-permissions", "%s: setting off", id)
		on := buildArgv(spawnSpec{Tool: tool, Model: model, SkipPermissions: true, Trust: trustDecision{Trusted: true}})
		untrusted := buildArgv(spawnSpec{Tool: tool, Model: model, SkipPermissions: true})
		trustedOff := buildArgv(spawnSpec{Tool: tool, Model: model, Trust: trustDecision{Trusted: true}})
		require.NotContains(t, untrusted, "--dangerously-skip-permissions", "%s: setting on, folder not trusted", id)
		require.NotContains(t, trustedOff, "--dangerously-skip-permissions", "%s: setting off, folder trusted", id)
		if id == "echo" {
			require.Equal(t, off, on, "echo has no skip_permissions_args")
		} else {
			require.Contains(t, on, "--dangerously-skip-permissions", "%s: setting on, folder trusted", id)
		}
	}
}

func TestChildBaseEnv(t *testing.T) {
	parent := []string{"PATH=/bin", "HOME=/h", "SECRET_X=s1", "ANTHROPIC_API_KEY=k", "EXTRA_A=a", "OTHER=o"}
	tool := registry.Tool{EnvPass: []string{"ANTHROPIC_*"}}

	// nil ChildEnv fails closed: the allowlist with the tool's names only.
	got, dropped := (&Server{}).childBaseEnv(tool, parent)
	require.ElementsMatch(t, []string{"PATH=/bin", "HOME=/h", "ANTHROPIC_API_KEY=k"}, got)
	require.Equal(t, 3, dropped)

	// env_passthrough names reach every tool, next to the tool's own.
	srv := &Server{cfg: Config{ChildEnv: func() childenv.Options {
		return childenv.Options{Mode: childenv.ModeAllowlist, Pass: []string{"EXTRA_A"}, GOOS: runtime.GOOS}
	}}}
	got, _ = srv.childBaseEnv(tool, parent)
	require.ElementsMatch(t, []string{"PATH=/bin", "HOME=/h", "ANTHROPIC_API_KEY=k", "EXTRA_A=a"}, got)
	got, _ = srv.childBaseEnv(registry.Tool{}, parent)
	require.ElementsMatch(t, []string{"PATH=/bin", "HOME=/h", "EXTRA_A=a"}, got)

	// inherit keeps everything.
	srv = &Server{cfg: Config{ChildEnv: func() childenv.Options { return childenv.Options{Mode: childenv.ModeInherit} }}}
	got, dropped = srv.childBaseEnv(tool, parent)
	require.Equal(t, parent, got)
	require.Zero(t, dropped)
}

// The tool's EnvPass is registry data shared across goroutines: building the
// environment must never write into its backing array.
func TestChildBaseEnv_DoesNotMutateToolEnvPass(t *testing.T) {
	backing := make([]string, 8)
	backing[0] = "A"
	tool := registry.Tool{EnvPass: backing[:1]}
	srv := &Server{cfg: Config{ChildEnv: func() childenv.Options {
		return childenv.Options{Mode: childenv.ModeAllowlist, Pass: []string{"B"}}
	}}}
	srv.childBaseEnv(tool, []string{"A=1", "B=2"})
	require.Equal(t, []string{"A"}, tool.EnvPass)
	require.Equal(t, "", backing[1], "spare capacity untouched")
}
