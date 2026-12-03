package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/wire/client"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// naUpdate sends msg through Model.Update, as the program would.
func naUpdate(m Model, msg tea.Msg) Model {
	next, _ := m.Update(msg)
	return next.(Model)
}

// naCtrlS presses ctrl+s. ctrl+s never launches from the task step, so from
// there it goes to the review first.
func naCtrlS(m Model) (Model, tea.Cmd) {
	if m.NewAgent.Step == naStepTask {
		m = naAt(m, naStepReview)
	}
	return naKey(m, tea.KeyMsg{Type: tea.KeyCtrlS})
}

// naLaunch adds task to the task and presses ctrl+s; the page must start
// launching.
func naLaunch(t *testing.T, m Model, task string) (Model, tea.Cmd) {
	t.Helper()
	m.NewAgent.Task += task
	m, cmd := naCtrlS(m)
	require.NotNil(t, cmd, "ctrl+s launches")
	require.NotNil(t, m.NewAgent, "the page stays open until the daemon answers")
	require.True(t, m.NewAgent.Launching)
	return m, cmd
}

// naReq is the request the page would send now, through the trust step.
func naReq(t *testing.T, m Model) (Model, protocol.NewSession, bool) {
	t.Helper()
	cwd := spawnCWD(m)
	req, err := m.NewAgent.request(cwd, nil)
	require.NoError(t, err)
	return newAgentTrustRequest(m, cwd, req)
}

// TestNewAgent_TrustChoicesMatchWizard runs P2's trust cases through the
// page: the same offers, the same refusals, and nothing trusted unless asked.
func TestNewAgent_TrustChoicesMatchWizard(t *testing.T) {
	t.Run("this session trusts the folder; ask undoes it", func(t *testing.T) {
		m := naOpen(t, naModel(t))
		_, req, ok := naReq(t, m)
		require.True(t, ok)
		require.False(t, req.TrustFolder, "nothing is trusted unless the user acts")
		m = naChooseTrust(t, m, trustSession)
		m, req, ok = naReq(t, m)
		require.True(t, ok)
		require.True(t, req.TrustFolder)
		require.Empty(t, m.Store.String("auto_trust_dirs"), "per-session trust saves nothing")
		m = naChooseTrust(t, m, trustAsk)
		_, req, _ = naReq(t, m)
		require.False(t, req.TrustFolder)
	})
	t.Run("always saves the repo folder at launch", func(t *testing.T) {
		m := naOpen(t, naModel(t))
		m = naChooseTrust(t, m, trustAlways)
		require.Empty(t, m.Store.String("auto_trust_dirs"), "nothing is written until launch")
		m, req, ok := naReq(t, m)
		require.True(t, ok)
		require.True(t, req.TrustFolder)
		require.Equal(t, "~/dev/proj", m.Store.String("auto_trust_dirs"))
	})
	t.Run("the trust step names the exact folders", func(t *testing.T) {
		m := naOpen(t, naModel(t))
		m.Width, m.Height = 120, 40
		m = naAt(m, naStepTrust)
		out := ansi.Strip(m.View())
		require.Contains(t, out, "Trust ~/dev/proj?", "the session's folder, in the question")
		for _, row := range []string{"Ask me", "Trust for this session", "Always trust this folder"} {
			require.Contains(t, out, row)
		}
		m, _ = naKey(m, key("j"))
		m, _ = naKey(m, key(" "))
		require.Contains(t, ansi.Strip(m.View()), "●  Trust for this session", "the chosen row is marked")
		for _, sz := range []goldenSize{{120, 40}, {80, 24}, {60, 20}, {59, 20}, {50, 20}, {40, 12}} {
			m.Width, m.Height = sz.w, sz.h
			lines := strings.Split(m.View(), "\n")
			require.Len(t, lines, sz.h, "%dx%d", sz.w, sz.h)
			for _, l := range lines {
				require.LessOrEqual(t, ansi.StringWidth(l), sz.w, "%dx%d %q", sz.w, sz.h, ansi.Strip(l))
			}
		}
	})
	t.Run("a covered folder needs nothing", func(t *testing.T) {
		m := naOpen(t, naModel(t))
		require.NoError(t, m.Store.Set("auto_trust_dirs", spawnCWD(m)))
		require.True(t, naSkipped(m, m.NewAgent, naStepTrust), "nothing to choose")
		_, req, ok := naReq(t, m)
		require.True(t, ok)
		require.False(t, req.TrustFolder, "already covered: nothing to ask the daemon")
	})
	t.Run("the home folder is passed over: it can never be trusted", func(t *testing.T) {
		m := naOpen(t, naModel(t))
		home, err := os.UserHomeDir()
		require.NoError(t, err)
		t.Chdir(home)
		require.True(t, naSkipped(m, m.NewAgent, naStepTrust), "nothing to choose")
		m = naAt(m, naStepContext)
		m, _ = naKey(m, key("enter"))
		require.Equal(t, naStepReview, m.NewAgent.Step, "the trust step is passed over")
		require.Equal(t, trustAsk, m.NewAgent.Trust)
		_, req, ok := naReq(t, m)
		require.True(t, ok)
		require.False(t, req.TrustFolder)
		require.Empty(t, m.Store.String("auto_trust_dirs"))
	})
	t.Run("always without settings fails the launch on the page", func(t *testing.T) {
		m := naOpen(t, naModel(t))
		m = naChooseTrust(t, m, trustAlways)
		m.Store = nil
		m.NewAgent.Task += "task"
		m, cmd := naCtrlS(m)
		require.Nil(t, cmd, "nothing is sent")
		require.Equal(t, naStepReview, m.NewAgent.Step, "a trust failure lands on the review")
		require.Equal(t, FocusNewAgent, m.Focus)
		require.False(t, m.NewAgent.Launching)
		require.Empty(t, m.Err)
		require.Contains(t, m.NewAgent.Err, "✗ trust: settings are not loaded")
		require.Empty(t, m.PendingSelectSlug)
	})
}

func TestNewAgent_LaunchKeepsPageUntilAnswer(t *testing.T) {
	m := naOpen(t, naModel(t))
	m.Width, m.Height = 80, 24
	m, _ = naLaunch(t, m, "fix the bug")
	require.Equal(t, FocusNewAgent, m.Focus)
	require.NotEmpty(t, m.PendingSelectSlug)
	require.Contains(t, naView(m), "starting…")

	// Keys other than esc do nothing while it starts.
	m = naType(m, "zz")
	require.Equal(t, "fix the bug", m.NewAgent.Task)
	m, cmd := naKey(m, tea.KeyMsg{Type: tea.KeyCtrlS})
	require.Nil(t, cmd, "no second launch")
	m, cmd = naKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("pasted"), Paste: true})
	require.Nil(t, cmd)
	require.Equal(t, "fix the bug", m.NewAgent.Task)

	for _, sz := range []goldenSize{{120, 40}, {80, 24}, {50, 20}} {
		m.Width, m.Height = sz.w, sz.h
		lines := strings.Split(m.View(), "\n")
		require.Len(t, lines, sz.h)
		require.Contains(t, ansi.Strip(m.View()), "starting…", "%dx%d", sz.w, sz.h)
		for _, l := range lines {
			require.LessOrEqual(t, ansi.StringWidth(l), sz.w)
		}
	}

	// esc closes the page and keeps the draft.
	m, _ = naKey(m, key("esc"))
	require.Equal(t, FocusBoard, m.Focus)
	require.NotNil(t, m.newAgentDraft)
	require.Equal(t, "fix the bug", m.newAgentDraft.Task)
}

func TestNewAgent_LaunchErrorKeepsDraft(t *testing.T) {
	failures := map[string]func(Model) tea.Msg{
		"launched": func(m Model) tea.Msg {
			return newAgentLaunchedMsg{Err: errors.New("daemon is not running (rex daemon start)"), gen: m.NewAgent.launchGen}
		},
	}
	for name, fail := range failures {
		t.Run(name, func(t *testing.T) {
			m := naOpen(t, naModel(t))
			m.Width, m.Height = 80, 24
			m = naCtxPaste(m, nLines(12))
			m, _ = naLaunch(t, m, "fix it")
			task := m.NewAgent.Task
			m = naUpdate(m, fail(m))
			require.Equal(t, FocusNewAgent, m.Focus, "a failure never closes the page")
			st := m.NewAgent
			require.False(t, st.Launching)
			require.Equal(t, task, st.Task)
			require.Len(t, st.Items, 1)
			require.Equal(t, "✗ launch failed: daemon is not running (rex daemon start). Your draft is kept.", st.Err)
			require.Empty(t, m.Err, "not a board error too")
			require.Empty(t, m.PendingSelectSlug)
			flat := strings.Join(strings.Fields(naView(m)), " ")
			require.Contains(t, flat, "✗ launch failed: daemon is not running (rex daemon start). Your draft is kept.",
				"wrapped at a word, never cut")

			// The next key clears it, and a retry launches again.
			m, _ = naKey(m, tea.KeyMsg{Type: tea.KeyEnd})
			require.Empty(t, m.NewAgent.Err)
			m, cmd := naKey(m, tea.KeyMsg{Type: tea.KeyCtrlS})
			require.NotNil(t, cmd)
			require.True(t, m.NewAgent.Launching)
		})
	}

	t.Run("after esc the board says it", func(t *testing.T) {
		m := naOpen(t, naModel(t))
		m, _ = naLaunch(t, m, "fix it")
		gen := m.NewAgent.launchGen
		m, _ = naKey(m, key("esc"))
		m = naUpdate(m, newAgentLaunchedMsg{Err: errors.New("bad model"), gen: gen})
		require.Equal(t, "launch failed: bad model. Your draft is kept (n reopens it).", m.Err)
		require.NotNil(t, m.newAgentDraft)
		require.False(t, m.newAgentDraft.Launching)
		m = naOpen(t, m)
		require.Equal(t, "fix it", m.NewAgent.Task)
	})

	t.Run("a stale answer is ignored", func(t *testing.T) {
		m := naOpen(t, naModel(t))
		m, _ = naLaunch(t, m, "fix it")
		m = naUpdate(m, newAgentLaunchedMsg{Err: errors.New("old"), gen: m.NewAgent.launchGen + 100})
		require.True(t, m.NewAgent.Launching)
		require.Empty(t, m.NewAgent.Err)
		require.Empty(t, m.Err)
	})
}

func TestNewAgent_LaunchSuccessClearsDraft(t *testing.T) {
	m := naOpen(t, naModel(t))
	m, _ = naLaunch(t, m, "fix the bug")
	slug := m.PendingSelectSlug
	want := m.NewAgent.choice()
	require.Nil(t, m.lastSpawn, "remembered only once it started")
	m = naUpdate(m, newAgentLaunchedMsg{Slug: slug, gen: m.NewAgent.launchGen})
	require.Equal(t, FocusBoard, m.Focus)
	require.Nil(t, m.NewAgent)
	require.Nil(t, m.newAgentDraft, "a launch clears the draft")
	require.Equal(t, &want, m.lastSpawn)
	require.Empty(t, m.Err)

	// The new card is selected when it arrives.
	m = m.selectIfPending(protocol.SessionSummary{ID: "s-new", Slug: slug})
	require.Equal(t, "s-new", m.SelectedID)

	// After esc, a success still clears the draft.
	m = naOpen(t, m)
	m, _ = naLaunch(t, m, "second")
	gen := m.NewAgent.launchGen
	m, _ = naKey(m, key("esc"))
	require.NotNil(t, m.newAgentDraft)
	m = naUpdate(m, newAgentLaunchedMsg{Slug: "x", gen: gen})
	require.Nil(t, m.newAgentDraft)
}

func TestNewAgent_LaunchRevalidates(t *testing.T) {
	t.Run("a link swapped outside after add", func(t *testing.T) {
		m := naModel(t)
		root := naFiles(t, map[string]string{"a.go": "package a\n"})
		outside := filepath.Join(t.TempDir(), "key.txt")
		require.NoError(t, os.WriteFile(outside, []byte("k"), 0o600))
		link := filepath.Join(root, "notes.txt")
		if err := os.Symlink(filepath.Join(root, "a.go"), link); err != nil {
			t.Skip("symlinks unavailable:", err)
		}
		m = naIndexed(t, m)
		require.NoError(t, addPath(m.NewAgent, "notes.txt", false))
		require.NoError(t, os.Remove(link))
		require.NoError(t, os.Symlink(outside, link))

		m.NewAgent.Task += "read the notes"
		m, cmd := naCtrlS(m)
		require.Nil(t, cmd, "nothing is sent")
		require.False(t, m.NewAgent.Launching)
		require.Contains(t, m.NewAgent.Err, "✗ notes.txt links to ")
		require.Contains(t, m.NewAgent.Err, "outside ~/dev/proj")
		require.Empty(t, m.PendingSelectSlug)
	})
	t.Run("a file gone since it was added", func(t *testing.T) {
		m := naModel(t)
		root := naFiles(t, map[string]string{"a.go": "package a\n"})
		m = naIndexed(t, m)
		require.NoError(t, addPath(m.NewAgent, "a.go", false))
		require.NoError(t, os.Remove(filepath.Join(root, "a.go")))
		m, cmd := naCtrlS(m)
		require.Nil(t, cmd)
		require.Contains(t, m.NewAgent.Err, "✗ a.go does not exist (any more).")
	})
	t.Run("a draft reopened under another folder", func(t *testing.T) {
		m := naModel(t)
		naFiles(t, map[string]string{"a.go": "package a\n"})
		m = naIndexed(t, m)
		require.NoError(t, addPath(m.NewAgent, "a.go", false))
		m, _ = naKey(m, key("esc"))

		home, err := os.UserHomeDir()
		require.NoError(t, err)
		other := filepath.Join(home, "dev", "other")
		require.NoError(t, os.MkdirAll(other, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(other, "a.go"), []byte("package b\n"), 0o600))
		t.Chdir(other)
		m = naOpen(t, m)
		m, cmd := naCtrlS(m)
		require.Nil(t, cmd, "the same name in another folder is another file")
		require.Contains(t, m.NewAgent.Err, "✗ a.go was added in ~/dev/proj; new agents now start in ~/dev/other.")
		require.Len(t, m.NewAgent.Items, 1, "the draft is kept")
	})
}

func TestNewAgent_PTYPasteCap(t *testing.T) {
	m := naModel(t)
	m.DaemonTools = daemonTools(t, "claude", "ollama")
	m.lastSpawn = &quickChoice{Tool: "ollama"}
	m = naOpen(t, m)
	require.Equal(t, "ollama", m.NewAgent.choice().Tool)
	m = naCtxPaste(m, strings.Repeat("0123456789abcde\n", 17<<10/16))
	require.Len(t, m.NewAgent.Items, 1)

	m, cmd := naKey(m, tea.KeyMsg{Type: tea.KeyCtrlS})
	require.Nil(t, cmd, "over 16 KB is refused for a prompt_paste agent")
	require.False(t, m.NewAgent.Launching)
	require.Contains(t, m.NewAgent.Err, "✗ the prompt is 17 KB; Ollama takes it as a terminal paste and the limit for that is 16 KB.")
	require.Contains(t, m.NewAgent.Err, "\n", "with a hint line")

	// The same draft fits another agent's 96 KB.
	m.NewAgent.choose(quickChoice{Tool: "claude"})
	m, cmd = naKey(m, tea.KeyMsg{Type: tea.KeyCtrlS})
	require.NotNil(t, cmd)
	require.True(t, m.NewAgent.Launching)
}

func TestNewAgent_PromptCapInKB(t *testing.T) {
	m := naOpen(t, naModel(t))
	m = naCtxPaste(m, strings.Repeat("x", 32<<10-1))
	m = naPaste(m, strings.Repeat("y", 32<<10-1))
	m.NewAgent.Task += strings.Repeat("t", 34<<10)
	m, cmd := naKey(m, tea.KeyMsg{Type: tea.KeyCtrlS})
	require.Nil(t, cmd)
	lines := strings.Split(m.NewAgent.Err, "\n")
	require.Equal(t, "✗ the prompt is 98 KB; the limit is 96 KB.", lines[0])
	require.Equal(t, "Save big pastes to a file in the workspace and import them (ctrl+o).", lines[1])
	require.NotContains(t, m.NewAgent.Err, "bytes")
	require.NotContains(t, m.NewAgent.Err, "too big")
}

func TestNewAgent_RequestCarriesSummary(t *testing.T) {
	m := naModel(t)
	naFiles(t, map[string]string{"a.go": "package a\n", "pkg/b.go": "package b\n"})
	m = naIndexed(t, m)
	st := m.NewAgent
	require.NoError(t, addPath(st, "a.go", false))
	require.NoError(t, addPath(st, "pkg/", false))
	m = naCtxPaste(m, nLines(12))
	m.NewAgent.Task = "fix"
	req, err := m.NewAgent.request(spawnCWD(m), nil)
	require.NoError(t, err)
	require.Equal(t, []protocol.ContextRef{
		{Kind: "file", Name: "a.go", Bytes: 10},
		{Kind: "dir", Name: "pkg", Bytes: 0},
		{Kind: "paste", Name: "paste 1", Bytes: m.NewAgent.Items[2].Bytes},
	}, req.ContextSummary)
	require.Contains(t, req.InitialPrompt, "Context from rex (read before starting):\n- file: a.go\n- dir: pkg/ (1 files)")
	require.Contains(t, req.InitialPrompt, `<pasted name="paste 1" lines="12">`)
	require.Equal(t, spawnCWD(m), req.CWD)
}

func TestNewAgent_ContextLoadingRow(t *testing.T) {
	m := naOpen(t, naModel(t)) // the walk never comes back
	m.Width, m.Height = 80, 24
	m.NewAgent.indexCount.Store(3812)
	m = naAt(m, naStepContext)
	out := naView(m)
	require.Contains(t, out, "indexing workspace… 3,812 files")
	require.Contains(t, out, "(picker usable after)")

	m.NewAgent.Indexing = false
	out = naView(m)
	require.Contains(t, out, "+ add files and folders")
	require.Contains(t, out, "ctrl+o add")
	require.NotContains(t, out, "indexing workspace")
}

// naFakeSpawner is the daemon side of a launch.
type naFakeSpawner struct {
	doErr   error
	sent    []protocol.NewSession
	doCalls int
}

func (f *naFakeSpawner) Do(_ context.Context, intent string, payload any) (protocol.Envelope, error) {
	f.doCalls++
	if f.doErr != nil {
		return protocol.Envelope{}, f.doErr
	}
	return protocol.Envelope{Type: protocol.EventAck}, nil
}

func (f *naFakeSpawner) NewSession(req protocol.NewSession) error {
	f.sent = append(f.sent, req)
	return nil
}

func TestNewAgentLaunchCmd(t *testing.T) {
	msg := naLaunchCmd(nil, protocol.NewSession{Slug: "a"}, 1)()
	got, ok := msg.(newAgentLaunchedMsg)
	require.True(t, ok)
	require.EqualError(t, got.Err, "daemon is not running (rex daemon start)")

	ok1 := naSpawn(context.Background(), &naFakeSpawner{}, protocol.NewSession{Slug: "s"})
	require.NoError(t, ok1)

	refused := naSpawn(context.Background(), &naFakeSpawner{doErr: &client.Error{Code: protocol.ErrCodeBadIntent, Message: "unknown tool"}}, protocol.NewSession{})
	require.EqualError(t, refused, "unknown tool")

	slow := naSpawn(context.Background(), &naFakeSpawner{doErr: context.DeadlineExceeded}, protocol.NewSession{})
	require.ErrorContains(t, slow, "no answer from rex-daemon in 30s")

	closed := naSpawn(context.Background(), &naFakeSpawner{doErr: client.ErrClosed}, protocol.NewSession{})
	require.EqualError(t, closed, "daemon is not running (rex daemon start)")

	// A daemon without acks gets the request the old way.
	old := &naFakeSpawner{doErr: client.ErrNoAcks}
	require.NoError(t, naSpawn(context.Background(), old, protocol.NewSession{Slug: "s"}))
	require.Len(t, old.sent, 1)

	// An empty slug is "session", as the wizard sends it.
	empty := &naFakeSpawner{doErr: client.ErrNoAcks}
	require.NoError(t, naSpawn(context.Background(), empty, protocol.NewSession{}))
	require.Equal(t, "session", empty.sent[0].Slug)
}

func TestNewAgent_OtherSpawnErrorLeavesLaunchingDraft(t *testing.T) {
	m := naOpen(t, naModel(t))
	m, _ = naLaunch(t, m, "fix it")
	gen := m.NewAgent.launchGen
	m, _ = naKey(m, key("esc"))
	require.True(t, m.newAgentDraft.Launching)
	slug := m.PendingSelectSlug
	require.NotEmpty(t, slug)

	m = naUpdate(m, CmdErrMsg{Op: "spawn", Err: errors.New("quick spawn failed")})
	require.Equal(t, "spawn: quick spawn failed", m.Err, "reported under its own name")
	require.True(t, m.newAgentDraft.Launching, "the draft's launch is still pending")
	require.Equal(t, slug, m.PendingSelectSlug)

	m = naUpdate(m, newAgentLaunchedMsg{Slug: slug, gen: gen})
	require.Nil(t, m.newAgentDraft, "the real answer still lands")
}

func TestNewAgent_PlainPasteRefusesNewlines(t *testing.T) {
	m := naModel(t)
	m.DaemonTools = daemonTools(t, "claude", "ollama")
	m.lastSpawn = &quickChoice{Tool: "ollama"}
	m = naOpen(t, m)
	require.Equal(t, "ollama", m.NewAgent.choice().Tool)

	// A one-line task with no context launches.
	m.NewAgent.Task += "explain the build"
	_, req, ok := naReq(t, m)
	require.True(t, ok)
	require.Equal(t, "explain the build", req.InitialPrompt)

	// A second line is refused before anything launches.
	m.NewAgent.Task += "\nthen fix it"
	m, cmd := naCtrlS(m)
	require.Nil(t, cmd)
	require.False(t, m.NewAgent.Launching)
	require.True(t, strings.HasPrefix(m.NewAgent.Err, "✗ "), m.NewAgent.Err)
	require.Contains(t, m.NewAgent.Err, "Ollama takes the prompt as typed lines")
	require.Contains(t, m.NewAgent.Err, "one-line task")
	require.Contains(t, m.NewAgent.Err, "another agent")

	// Context makes the prompt multi-line too.
	m.NewAgent.Task = "explain"
	m = naCtxPaste(m, nLines(9))
	m, cmd = naCtrlS(m)
	require.Nil(t, cmd)
	require.Contains(t, m.NewAgent.Err, "takes the prompt as typed lines")

	// The same draft launches with an agent that takes argv or a bracketed paste.
	m.NewAgent.choose(quickChoice{Tool: "claude"})
	m, cmd = naCtrlS(m)
	require.NotNil(t, cmd)
	require.True(t, m.NewAgent.Launching)
}

// TestNewAgent_DraftFromAnotherFolder: a draft with files from one folder,
// reopened while new agents start in another, says so, keeps its preview
// on the old folder, refuses mixing in new paths, and goes back to normal
// once the old ones are gone (final review I1).
func TestNewAgent_DraftFromAnotherFolder(t *testing.T) {
	m := naModel(t)
	naFiles(t, map[string]string{"a.go": "package old\n"})
	m = naIndexed(t, m)
	require.NoError(t, addPath(m.NewAgent, "a.go", false))
	m, _ = naClose(m)

	home, err := os.UserHomeDir()
	require.NoError(t, err)
	other := filepath.Join(home, "dev", "other")
	require.NoError(t, os.MkdirAll(filepath.Join(other, ".git"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(other, "a.go"), []byte("package newer\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(other, "b.go"), []byte("package b\n"), 0o600))
	t.Chdir(other)
	m = naIndexed(t, m)
	st := m.NewAgent
	require.Len(t, st.Items, 1)

	// The page names the old folder, as a warning line.
	m.Width, m.Height = 80, 24
	m = naAt(m, naStepContext)
	v := ansi.Strip(m.View())
	require.Contains(t, v, "! ")
	require.Contains(t, v, "~/dev/proj")

	// The preview reads the item from the folder it was added in.
	naGo(m, naStepContext)
	st.ItemIdx = 0
	m, _ = naKey(m, key("p"))
	require.Contains(t, strings.Join(m.NewAgent.PrevLines, "\n"), "package old")
	m, _ = naKey(m, key("esc"))

	// A new path is refused while old ones are there; it is never blamed
	// on the old folder.
	err = addPath(st, "b.go", false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "~/dev/proj")
	require.Contains(t, err.Error(), "~/dev/other")
	require.Len(t, st.Items, 1)

	// Launch names the old item and folder.
	m, cmd := naKey(m, tea.KeyMsg{Type: tea.KeyCtrlS})
	require.Nil(t, cmd)
	require.Contains(t, m.NewAgent.Err, "✗ a.go was added in ~/dev/proj")

	// Removing the old item resets the folder: the notice goes, b.go adds
	// and launches here.
	require.Equal(t, naStepContext, m.NewAgent.Step, "a path error on launch goes to the context step")
	m, _ = naKey(m, key("x"))
	require.Empty(t, st.Items)
	require.Equal(t, st.Root, st.ItemsRoot)
	require.NotContains(t, ansi.Strip(m.View()), "~/dev/proj")
	require.NoError(t, addPath(st, "b.go", false))
	m.NewAgent.Err = ""
	m.NewAgent.Task += "read b"
	m, cmd = naKey(m, tea.KeyMsg{Type: tea.KeyCtrlS})
	require.NotNil(t, cmd, m.NewAgent.Err)
	require.True(t, m.NewAgent.Launching)
}

func TestNewAgent_ClearingTheDraftResetsItemsRoot(t *testing.T) {
	m := naModel(t)
	naFiles(t, map[string]string{"a.go": "package a\n"})
	m = naIndexed(t, m)
	st := m.NewAgent
	require.NoError(t, addPath(st, "a.go", false))
	st.ItemsRoot = filepath.Join(t.TempDir(), "elsewhere")
	m = naAt(m, naStepContext)
	m, _ = naKey(m, key("x")) // removing the last file item resets the folder
	require.Empty(t, m.NewAgent.Items)
	require.Equal(t, m.NewAgent.Root, m.NewAgent.ItemsRoot)
}

// :new! during a launch left with esc is refused, so a fresh page can never
// send a second NewSession while the first waits, and the first launch's
// answer still lands on its draft (#20).
func TestNewAgent_NewBangRefusedWhileLaunching(t *testing.T) {
	for _, fail := range []bool{false, true} {
		m := naOpen(t, naModel(t))
		m, _ = naLaunch(t, m, "fix it")
		gen, slug := m.NewAgent.launchGen, m.PendingSelectSlug
		m, _ = naKey(m, key("esc"))

		m, cmd := executeCommand(m, "new!")
		require.Nil(t, cmd, "nothing opens, nothing is sent")
		require.Nil(t, m.NewAgent)
		require.Equal(t, FocusBoard, m.Focus)
		require.Contains(t, m.Err, "still starting")
		require.NotNil(t, m.newAgentDraft, "the launching draft is kept")
		require.True(t, m.newAgentDraft.Launching)
		require.Equal(t, slug, m.PendingSelectSlug)

		// n brings the launching page back; ctrl+s there sends nothing.
		m = naOpen(t, m)
		m, cmd = naKey(m, tea.KeyMsg{Type: tea.KeyCtrlS})
		require.Nil(t, cmd, "no second NewSession")

		var err error
		if fail {
			err = errors.New("boom")
		}
		m = naUpdate(m, newAgentLaunchedMsg{Slug: slug, Err: err, gen: gen})
		if fail {
			require.Contains(t, m.NewAgent.Err, "launch failed: boom")
			require.Empty(t, m.PendingSelectSlug)
			require.Equal(t, pendingSpawn{}, m.PendingSpawn)
		} else {
			require.Nil(t, m.NewAgent, "success closes the page")
			require.Nil(t, m.newAgentDraft)
			require.Equal(t, slug, m.PendingSelectSlug, "the new card is selected when it arrives")
		}
	}
}
