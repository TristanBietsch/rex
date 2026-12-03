package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoad_BuiltinOnly(t *testing.T) {
	reg, err := Load("")
	require.NoError(t, err)

	echo, ok := reg.Find("echo")
	require.True(t, ok)
	require.Equal(t, "Echo (test)", echo.Name)
	require.Len(t, echo.Models, 3)
}

func TestLoad_UserExtends(t *testing.T) {
	wd, _ := os.Getwd()
	user := filepath.Join(wd, "..", "..", "..", "testdata", "tools-user.yaml")

	reg, err := Load(user)
	require.NoError(t, err)

	echo, _ := reg.Find("echo")
	require.Len(t, echo.Models, 4) // 3 builtin + 1 user-extra

	user2, ok := reg.Find("usertool")
	require.True(t, ok)
	require.Equal(t, "#FF00FF", user2.Color)
}

func TestLoad_BadYAMLFails(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "bad.yaml")
	require.NoError(t, os.WriteFile(tmp, []byte("tools: [oops"), 0o600))
	_, err := Load(tmp)
	require.Error(t, err)
}

func TestLoad_RealToolsPresent(t *testing.T) {
	reg, err := Load("")
	require.NoError(t, err)
	for _, id := range []string{"claude", "codex", "antigravity", "ollama", "qwen", "cursor", "grok", "deepseek", "kimi"} {
		_, ok := reg.Find(id)
		require.True(t, ok, "tool %s missing", id)
	}
}

func TestLoad_OptInDefaults(t *testing.T) {
	reg, err := Load("")
	require.NoError(t, err)
	for _, id := range []string{"deepseek", "kimi"} {
		tool, ok := reg.Find(id)
		require.True(t, ok)
		require.NotNil(t, tool.EnabledByDefault, "tool %s should have explicit enabled_by_default", id)
		require.False(t, *tool.EnabledByDefault, "tool %s should be opt-in", id)
	}
}

func TestValidate_HeuristicWithoutDoneRegex(t *testing.T) {
	tools := []Tool{{
		ID: "t1", Models: []Model{{ID: "m1"}},
		Detect: Detect{Kind: "heuristic", PromptRegex: "> ", IdleMs: 100},
	}}
	require.NoError(t, validate(tools))
}

func TestValidate_HeuristicWithValidDoneRegex(t *testing.T) {
	tools := []Tool{{
		ID: "t1", Models: []Model{{ID: "m1"}},
		Detect: Detect{Kind: "heuristic", PromptRegex: "> ", DoneRegex: "^✓ done$", IdleMs: 100},
	}}
	require.NoError(t, validate(tools))
}

func TestValidate_HeuristicWithInvalidDoneRegex(t *testing.T) {
	tools := []Tool{{
		ID: "t1", Models: []Model{{ID: "m1"}},
		Detect: Detect{Kind: "heuristic", PromptRegex: "> ", DoneRegex: "[unclosed", IdleMs: 100},
	}}
	err := validate(tools)
	require.Error(t, err)
	require.Contains(t, err.Error(), "done_regex")
}

const effortYAML = `tools:
  - id: claude
    models:
      - id: opus
        name: Opus
        effort:
          options: [low, medium, high]
          default: %s
          arg_template: "--effort={value}"
`

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
}

func opusDefault(t *testing.T, reg *Registry) string {
	t.Helper()
	_, m, ok := reg.FindModel("claude", "opus")
	require.True(t, ok)
	return m.Effort.Default
}

func TestLoadWithOverlay_Order(t *testing.T) {
	dir := t.TempDir()
	upd, usr := filepath.Join(dir, "u.yaml"), filepath.Join(dir, "t.yaml")
	writeFile(t, upd, fmt.Sprintf(effortYAML, "high"))
	writeFile(t, usr, fmt.Sprintf(effortYAML, "low"))

	base, err := LoadWithOverlay("", "")
	require.NoError(t, err)
	require.Equal(t, "medium", opusDefault(t, base))

	reg, err := LoadWithOverlay(upd, "")
	require.NoError(t, err)
	require.Equal(t, "high", opusDefault(t, reg))

	reg, err = LoadWithOverlay(upd, usr)
	require.NoError(t, err)
	require.Equal(t, "low", opusDefault(t, reg))
}

func TestLoad_ReadsSiblingUpdateOverlay(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "tools.yaml"), "tools: []\n")
	writeFile(t, filepath.Join(dir, UpdateOverlayName), "tools:\n  - id: claude\n    models:\n      - id: fable2\n        name: Fable 2\n        args: [\"--model\", \"fable2\"]\n")

	reg, err := Load(filepath.Join(dir, "tools.yaml"))
	require.NoError(t, err)
	_, _, ok := reg.FindModel("claude", "fable2")
	require.True(t, ok)
}

func TestLoadWithOverlay_MissingUpdateFile(t *testing.T) {
	dir := t.TempDir()
	reg, err := LoadWithOverlay(filepath.Join(dir, "nope.yaml"), filepath.Join(dir, "nada.yaml"))
	require.NoError(t, err)
	_, ok := reg.Find("claude")
	require.True(t, ok)
}
