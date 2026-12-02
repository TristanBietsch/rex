package tui

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/catalog/settings"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// spawnTrustWizard isolates HOME, makes ~/dev/proj (a checkout with a sub
// folder), starts in the sub folder and returns a model with the new-agent
// page open and a store saved under the temp config path.
func spawnTrustWizard(t *testing.T) (m Model, home, proj, sub string) {
	t.Helper()
	home = t.TempDir()
	if r, err := filepath.EvalSymlinks(home); err == nil {
		home = r
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	proj = filepath.Join(home, "dev", "proj")
	sub = filepath.Join(proj, "pkg")
	require.NoError(t, os.MkdirAll(filepath.Join(proj, ".git"), 0o700))
	require.NoError(t, os.MkdirAll(sub, 0o700))
	t.Chdir(sub)
	m = boardModel()
	m.Width, m.Height = 120, 40
	m.DaemonTools, m.toolsKnown = daemonTools(t, "claude", "codex"), true
	m.Store = settings.NewStore()
	m.StorePath = filepath.Join(home, "config.yaml")
	m.reloader = func(context.Context, string) error { return nil } // never a real daemon
	m = naOpen(t, m)
	return m, home, proj, sub
}

// trustText is the page's trust step (question and rows) as plain text,
// whatever step the page is on.
func trustText(m Model) string {
	st := m.NewAgent
	back := st.Step
	st.Step = naStepTrust
	defer func() { st.Step = back }()
	return ansi.Strip(strings.Join(naListPage(m, st, 120, 35), "\n"))
}

// naChooseTrust picks mode on the trust step as space does, then comes back
// to the step the page was on.
func naChooseTrust(t *testing.T, m Model, mode wizTrustMode) Model {
	t.Helper()
	back := m.NewAgent.Step
	m = naAt(m, naStepTrust)
	_, rows := naTrustChoices(m, m.NewAgent)
	i := slices.Index(rows, mode)
	require.GreaterOrEqual(t, i, 0, "the trust step offers %v", mode)
	m.NewAgent.TrustCur = i
	m = sendKey(m, key(" "))
	require.Equal(t, mode, m.NewAgent.Trust)
	return naAt(m, back)
}

func launchReq(t *testing.T, m Model) (Model, protocol.NewSession, bool) {
	t.Helper()
	cwd, err := os.Getwd()
	require.NoError(t, err)
	req, err := m.NewAgent.request(cwd, nil)
	require.NoError(t, err)
	return newAgentTrustRequest(m, cwd, req)
}

func TestNewAgentTrust_SessionSendsTrustFolder(t *testing.T) {
	m, _, _, _ := spawnTrustWizard(t)
	_, req, ok := launchReq(t, m)
	require.True(t, ok)
	require.False(t, req.TrustFolder, "nothing is trusted unless the user acts")

	m = naChooseTrust(t, m, trustSession)
	require.Empty(t, m.Err)
	m, req, ok = launchReq(t, m)
	require.True(t, ok)
	require.True(t, req.TrustFolder)
	require.Empty(t, m.Store.String("auto_trust_dirs"), "per-session trust saves nothing")

	// Picking ask turns it off again.
	m = naChooseTrust(t, m, trustAsk)
	_, req, _ = launchReq(t, m)
	require.False(t, req.TrustFolder)
}

func TestNewAgentTrust_AlwaysAppendsAndTrusts(t *testing.T) {
	m, _, _, _ := spawnTrustWizard(t)
	m = naChooseTrust(t, m, trustAlways)
	require.Empty(t, m.Err)
	require.Empty(t, m.Store.String("auto_trust_dirs"), "nothing is written until launch")

	m, req, ok := launchReq(t, m)
	require.True(t, ok)
	require.True(t, req.TrustFolder, "this session is trusted at once")
	require.Equal(t, "~/dev/proj", m.Store.String("auto_trust_dirs"), "the repo folder, not its parent")

	saved := settings.NewStore()
	require.NoError(t, saved.Load(m.StorePath))
	require.Equal(t, "~/dev/proj", saved.String("auto_trust_dirs"))
}

func TestNewAgentTrust_LineShowsExactPaths(t *testing.T) {
	m, _, _, _ := spawnTrustWizard(t)
	out := trustText(m)
	require.Contains(t, out, "Trust ~/dev/proj/pkg?", "this session trusts the folder it starts in")
	require.Contains(t, out, "Ask me")
	require.Contains(t, out, "Trust for this session")
	require.Contains(t, out, "Always trust ~/dev/proj", "always trusts the repo folder")
	require.NotContains(t, out, "auto_trust_dirs")
}

func TestNewAgentTrust_CoveredFolderShowsTrusted(t *testing.T) {
	m, _, proj, _ := spawnTrustWizard(t)
	require.NoError(t, m.Store.Set("auto_trust_dirs", proj))
	require.True(t, naSkipped(m, m.NewAgent, naStepTrust), "nothing to choose: the step is skipped")

	_, req, ok := launchReq(t, m)
	require.True(t, ok)
	require.False(t, req.TrustFolder, "already covered: nothing to ask the daemon")
}

func TestNewAgentTrust_HomeFolderCannotBeTrusted(t *testing.T) {
	m, home, _, _ := spawnTrustWizard(t)
	t.Chdir(home)
	require.True(t, naSkipped(m, m.NewAgent, naStepTrust), "nothing to choose: the step is skipped")

	// A choice left from another folder trusts nothing and saves nothing.
	m.NewAgent.Trust = trustSession
	_, req, _ := launchReq(t, m)
	require.False(t, req.TrustFolder)
	m.NewAgent.Trust = trustAlways
	_, req, _ = launchReq(t, m)
	require.False(t, req.TrustFolder)
	require.Empty(t, m.Store.String("auto_trust_dirs"))
}

func TestNewAgentTrust_AlwaysWithoutStoreFailsLaunch(t *testing.T) {
	m, _, _, _ := spawnTrustWizard(t)
	m = naChooseTrust(t, m, trustAlways)
	m.Store = nil
	m, _, ok := launchReq(t, m)
	require.False(t, ok)
	require.Contains(t, m.Err, "trust")
}

func TestCommandTrust_AddsSuggestionForCwd(t *testing.T) {
	m, _, proj, _ := spawnTrustWizard(t)
	m.NewAgent, m.Focus = nil, FocusBoard
	m, _ = executeCommand(m, "trust")
	require.Empty(t, m.Err)
	require.Equal(t, "~/dev/proj", m.Store.String("auto_trust_dirs"))
	require.Contains(t, m.Notice, proj)

	m, _ = executeCommand(m, "trust")
	require.Contains(t, m.Notice, "already trusted")
}

func TestCommandTrust_UsesSelectedSessionFolder(t *testing.T) {
	m, home, _, _ := spawnTrustWizard(t)
	other := filepath.Join(home, "dev", "other")
	require.NoError(t, os.MkdirAll(filepath.Join(other, ".git"), 0o700))
	m.NewAgent, m.Focus = nil, FocusBoard
	m.Sessions = []protocol.SessionSummary{{ID: "a", Slug: "a", CWD: filepath.Join(other, "x")}}
	m.SelectedID = "a"
	m, _ = executeCommand(m, "trust")
	require.Empty(t, m.Err)
	require.Equal(t, "~/dev/other", m.Store.String("auto_trust_dirs"))
}

func TestCommandTrust_InvalidPathShowsError(t *testing.T) {
	m, home, _, _ := spawnTrustWizard(t)
	m.NewAgent, m.Focus = nil, FocusBoard
	for _, arg := range []string{home, filepath.Dir(home), "rel/dir", "~/x/../y"} {
		m.Err, m.Notice = "", ""
		m, _ = executeCommand(m, "trust "+arg)
		require.Contains(t, m.Err, "trust:", arg)
		require.Empty(t, m.Store.String("auto_trust_dirs"), arg)
	}
	m, _ = executeCommand(m, "trust a b")
	require.Contains(t, m.Err, "usage")
}

func TestCommandTrust_InHomeNeedsAPath(t *testing.T) {
	m, home, _, _ := spawnTrustWizard(t)
	t.Chdir(home)
	m.NewAgent, m.Focus = nil, FocusBoard
	m, _ = executeCommand(m, "trust")
	require.Contains(t, m.Err, "trust:")
	require.Empty(t, m.Store.String("auto_trust_dirs"))
}

// A pasted path can carry escapes or other control characters; :trust drops
// them, as the setup wizard's folder field does, so they never reach
// config.yaml or the status line.
func TestCommandTrust_StripsControlCharacters(t *testing.T) {
	m, _, proj, _ := spawnTrustWizard(t)
	m.NewAgent, m.Focus = nil, FocusBoard
	m, _ = executeCommand(m, "trust \x1b[31m~/dev/\x07proj\x1b[0m")
	require.Empty(t, m.Err)
	require.Equal(t, "~/dev/proj", m.Store.String("auto_trust_dirs"))
	require.Contains(t, m.Notice, proj)
	require.NotContains(t, m.Notice, "\x1b")
}

// On a workspace board a session starts at the workspace root, so the trust
// line offers (and "always" saves) the workspace's repo folder, not the folder
// the TUI was started in.
func TestNewAgentTrust_WorkspaceBoardTrustsWorkspaceRoot(t *testing.T) {
	m, home, _, _ := spawnTrustWizard(t)
	ws := filepath.Join(home, "dev", "other")
	require.NoError(t, os.MkdirAll(filepath.Join(ws, ".git"), 0o700))
	require.NoError(t, m.Store.Set("workspaces", true))
	m.WS = &WorkspaceScope{ID: "w1", Name: "other", Root: ws}

	out := trustText(m)
	require.Contains(t, out, "Trust ~/dev/other?")
	require.NotContains(t, out, "~/dev/proj")

	m = naChooseTrust(t, m, trustAlways)
	require.Empty(t, m.Err)
	req0, err := m.NewAgent.request(spawnCWD(m), nil)
	require.NoError(t, err)
	m, req, ok := newAgentTrustRequest(m, spawnCWD(m), req0)
	require.True(t, ok)
	require.True(t, req.TrustFolder)
	require.Equal(t, ws, req.CWD)
	require.Equal(t, "~/dev/other", m.Store.String("auto_trust_dirs"))
}

// A folder name is not trusted text: a checkout can hold a folder whose name
// carries an escape sequence. The trust line must not send it raw to the
// terminal.
func TestNewAgentTrust_TrustLineFlattensFolderName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("control characters are not legal in Windows folder names")
	}
	m, _, proj, _ := spawnTrustWizard(t)
	evil := filepath.Join(proj, "x\x1b]0;pwned\x07y")
	require.NoError(t, os.MkdirAll(evil, 0o700))
	t.Chdir(evil)
	out := trustText(m)
	require.NotContains(t, out, "\x1b]0;", "an OSC from a folder name reaches the terminal")
	require.NotContains(t, out, "\x07")
}

// A saved trust folder must reach the running daemon at once, as a Settings
// page edit does: with live_reload off it would otherwise never apply, while
// the notice says new sessions skip the dialog.
func TestTrustSave_TellsDaemonToReload(t *testing.T) {
	m, _, _, _ := spawnTrustWizard(t)
	m.Socket = "/tmp/rex-test.sock"
	var got []string
	m.reloader = func(_ context.Context, socket string) error { got = append(got, socket); return nil }

	board := m
	board.NewAgent, board.Focus = nil, FocusBoard
	board, _ = executeCommand(board, "trust")
	require.Empty(t, board.Err)
	require.Equal(t, []string{"/tmp/rex-test.sock"}, got, ":trust reloads the daemon")

	got = nil
	m.Store = settings.NewStore()
	m = naChooseTrust(t, m, trustAlways)
	_, _, ok := launchReq(t, m)
	require.True(t, ok)
	require.Equal(t, []string{"/tmp/rex-test.sock"}, got, "always reloads the daemon")
}

// TestNewAgentTrust_LongPathsKeepTheirEnd: a long folder is cut in the
// middle, never at the end, so each folder's own name stays on screen and
// a subfolder never reads the same as its repo (bug #23).
func TestNewAgentTrust_LongPathsKeepTheirEnd(t *testing.T) {
	const repoName = "a-very-long-repository-name-for-testing-truncation"
	home := t.TempDir()
	if r, err := filepath.EvalSymlinks(home); err == nil {
		home = r
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	proj := filepath.Join(home, "dev", repoName)
	sub := filepath.Join(proj, "internal", "surface", "tui", "deeply", "nested", "pkg")
	require.NoError(t, os.MkdirAll(filepath.Join(proj, ".git"), 0o700))
	require.NoError(t, os.MkdirAll(sub, 0o700))
	t.Chdir(sub)

	for _, size := range [][2]int{{50, 20}, {120, 40}} {
		w, h := size[0], size[1]
		m := boardModel()
		m.Width, m.Height = w, h
		m.DaemonTools, m.toolsKnown = daemonTools(t, "claude", "codex"), true
		m.Store = settings.NewStore()
		m.StorePath = filepath.Join(home, "config.yaml")
		m.reloader = func(context.Context, string) error { return nil } // never a real daemon
		m = naAt(naOpen(t, m), naStepTrust)
		o, modes := naTrustChoices(m, m.NewAgent)
		require.Equal(t, sub, o.SessionDir)
		require.Equal(t, proj, o.AlwaysDir)
		require.Equal(t, []wizTrustMode{trustAsk, trustSession, trustAlways}, modes)
		m.NewAgent.TrustCur = 2 // the "always" row: the adds line shows

		lines := strings.Split(naView(m), "\n")
		find := func(prefix string) string {
			for _, l := range lines {
				if s := strings.TrimSpace(strings.TrimLeft(l, " ▸○●")); strings.HasPrefix(s, prefix) {
					return s
				}
			}
			t.Fatalf("%dx%d: no line starts %q in\n%s", w, h, prefix, strings.Join(lines, "\n"))
			return ""
		}
		q := strings.TrimSuffix(strings.TrimPrefix(find("Trust "), "Trust "), "?")
		row := strings.TrimPrefix(find("Always trust "), "Always trust ")
		adds := find("adds ")
		require.True(t, strings.HasSuffix(adds, " to trusted folders"), "%dx%d: %q", w, h, adds)
		adds = strings.TrimSuffix(strings.TrimPrefix(adds, "adds "), " to trusted folders")

		require.True(t, strings.HasSuffix(q, "/nested/pkg"), "%dx%d question keeps the folder's name: %q", w, h, q)
		for _, got := range []string{row, adds} {
			// The repo's name (50 columns) is wider than the 64-column list
			// leaves it, so the row and line keep as much of its end as fit.
			_, end, ok := strings.Cut(got, "…")
			require.True(t, ok, "%dx%d %q", w, h, got)
			full := "/" + repoName
			require.Equal(t, full[max(len(full)-len(end), 0):], end, "%dx%d %q ends with the repo's name", w, h, got)
			require.GreaterOrEqual(t, len(end), 10, "%dx%d %q", w, h, got)
		}
		t.Logf("%dx%d: Trust %s? | Always trust %s | adds %s", w, h, q, row, adds)
		require.NotEqual(t, q, row, "%dx%d: the session and always folders read differently", w, h)
		for i, l := range lines {
			require.LessOrEqual(t, ansi.StringWidth(l), w, "%dx%d line %d: %q", w, h, i, l)
		}
	}
}

func TestNaFitDir(t *testing.T) {
	for _, tc := range []struct {
		dir  string
		w    int
		want string
	}{
		{"~/dev/rex", 20, "~/dev/rex"},
		{"~/dev/rex", 9, "~/dev/rex"},
		{"~/dev/a-long-name/x/y/pkg", 16, "~/dev/a-…x/y/pkg"},
		{"~/dev/repo-name-here", 10, "…name-here"},
		{"~/dev/日本語/pkg", 10, "~/dev…/pkg"},
		{"~/dev/日本語/pkg", 12, "~/dev/…/pkg"}, // 語 straddles the cut: dropped whole
		{"~/dev/x", 1, "…"},
		{"~/dev/x", 0, ""},
	} {
		got := naFitDir(tc.dir, tc.w)
		require.Equal(t, tc.want, got, "naFitDir(%q, %d)", tc.dir, tc.w)
		require.LessOrEqual(t, ansi.StringWidth(got), max(tc.w, 0))
	}
}
