package tui

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

// naEditing opens the page through Update, as rex does, with the fake
// editor in mode: the page opens on the task step and the editor starts.
func naEditing(t *testing.T, mode string) Model {
	t.Helper()
	naFakeEditor(t, mode)
	m := naUpdate(naModel(t), key("n"))
	require.Equal(t, FocusNewAgent, m.Focus)
	require.Equal(t, naStepTask, m.NewAgent.Step)
	require.NotNil(t, m.NewAgent.Editor, "the task step starts the editor")
	naStopAtEnd(t, m.NewAgent)
	return m
}

// naStopAtEnd stops whatever editor st runs when the test ends, so no
// process or pump outlives the test.
func naStopAtEnd(t *testing.T, st *NewAgentState) {
	t.Helper()
	t.Cleanup(func() { _ = naStopEditor(st) })
}

// naNext is the editor's next message, as Bubble Tea runs its listener.
func naNext(t *testing.T, e *naEditor) tea.Msg {
	t.Helper()
	got := make(chan tea.Msg, 1)
	go func() { got <- e.Listen()() }()
	select {
	case msg := <-got:
		return msg
	case <-time.After(10 * time.Second):
		e.Kill()
		t.Fatal("the editor sent nothing")
	}
	return nil
}

// naDrawn hands the editor's first repaint to Update.
func naDrawn(t *testing.T, m Model) Model {
	t.Helper()
	msg := naNext(t, m.NewAgent.Editor)
	require.IsType(t, naEditorOutputMsg{}, msg, "the editor draws first")
	return naUpdate(m, msg)
}

// naExited hands the editor's messages to Update until its exit.
func naExited(t *testing.T, m Model) Model {
	t.Helper()
	e := m.NewAgent.Editor
	require.NotNil(t, e)
	for {
		msg := naNext(t, e)
		m = naUpdate(m, msg)
		if _, ok := msg.(naEditorExitMsg); ok {
			return m
		}
	}
}

// naGone checks that editor run e is over: its pump returned (the process
// was reaped) and its temp folder is removed.
func naGone(t *testing.T, e *naEditor) {
	t.Helper()
	select {
	case <-e.pumped:
	default:
		t.Fatal("the editor's pump still runs")
	}
	require.NoDirExists(t, e.dir)
}

func TestNATaskWriteGoesOn(t *testing.T) {
	m := naEditing(t, "write")
	e := m.NewAgent.Editor
	m = naExited(t, m)
	st := m.NewAgent
	require.Equal(t, "edited task", st.Task)
	require.Equal(t, naStepContext, st.Step)
	require.Nil(t, st.Editor)
	require.Empty(t, st.EditErr)
	naGone(t, e)
}

func TestNATaskQuitGoesBack(t *testing.T) {
	t.Run("opened on the agent step: the step before the task", func(t *testing.T) {
		naFakeEditor(t, "quit")
		m := naOpen(t, naModel(t))
		st := m.NewAgent
		m = naAt(m, naStepAgent)
		st.Opened = naStepAgent
		for range naStepCount {
			if st.Step == naStepTask {
				break
			}
			m = naUpdate(m, key("enter"))
		}
		require.Equal(t, naStepTask, st.Step)
		require.NotNil(t, st.Editor, "entering the task step starts the editor")
		naStopAtEnd(t, st)
		e := st.Editor
		m = naExited(t, m)
		want, ok := naStepFrom(m, st, naStepTask, -1)
		require.True(t, ok)
		require.Equal(t, naStepNames[want], naStepNames[m.NewAgent.Step])
		require.Nil(t, m.NewAgent.Editor)
		naGone(t, e)
	})
	t.Run("opened on the task step: the page closes, the draft kept", func(t *testing.T) {
		m := naEditing(t, "quit")
		m.NewAgent.Task = "keep me"
		m = naExited(t, m)
		require.Nil(t, m.NewAgent)
		require.Equal(t, FocusBoard, m.Focus)
		require.NotNil(t, m.newAgentDraft)
		require.Equal(t, "keep me", m.newAgentDraft.Task)
	})
}

func TestNATaskFromReviewReturns(t *testing.T) {
	for _, mode := range []string{"write", "quit"} {
		t.Run(mode, func(t *testing.T) {
			naFakeEditor(t, mode)
			m := naOpen(t, naModel(t))
			st := m.NewAgent
			m = naAt(m, naStepReview)
			i := slices.Index(naSumTargets(m, st), naStepTask)
			require.GreaterOrEqual(t, i, 0, "the review has a task row")
			st.ReviewRow = i
			m = naUpdate(m, key("enter"))
			require.Equal(t, naStepTask, st.Step)
			require.NotNil(t, st.Editor, "the jump starts the editor")
			naStopAtEnd(t, st)
			m = naExited(t, m)
			require.Equal(t, naStepNames[naStepReview], naStepNames[m.NewAgent.Step])
		})
	}
}

func TestNATaskKeysReachEditor(t *testing.T) {
	m := naEditing(t, "keys")
	m = naDrawn(t, m)
	keys := []tea.KeyMsg{
		{Type: tea.KeyRunes, Runes: []rune("a?")},
		{Type: tea.KeyEnter},
		{Type: tea.KeyEsc},
		{Type: tea.KeyCtrlC},
		{Type: tea.KeyCtrlS},
	}
	for _, k := range keys {
		m = naUpdate(m, k)
		require.Equal(t, FocusNewAgent, m.Focus, "%s", k)
		require.Equal(t, naStepNames[naStepTask], naStepNames[m.NewAgent.Step], "%s stays on the task step", k)
		require.NotNil(t, m.NewAgent.Editor, "%s", k)
		require.False(t, m.NewAgent.Launching, "%s does not launch", k)
	}
	require.Equal(t, strconv.Quote("a?\r\x1b\x03\x13"), naKeysGot(t, m))
}

// naKeysGot ends the keys fake's input and returns what it read, quoted.
func naKeysGot(t *testing.T, m Model) string {
	t.Helper()
	m = naUpdate(m, tea.KeyMsg{Type: tea.KeyCtrlD}) // the fake's end of input
	m = naExited(t, m)
	_, got, ok := strings.Cut(m.NewAgent.Task, " ")
	require.True(t, ok, "the fake wrote %q", m.NewAgent.Task)
	return got
}

// Bubble Tea reads an ESC and the key after it, arriving in one read, as
// alt+key: in tmux a fast <Esc>:wq comes as alt+: then wq. vim must still
// get the ESC first, or it stays in insert mode and types ":wq".
func TestNATaskAltKeySendsEsc(t *testing.T) {
	m := naDrawn(t, naEditing(t, "keys"))
	m = naUpdate(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(":"), Alt: true})
	m = naUpdate(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("wq")})
	m = naUpdate(m, tea.KeyMsg{Type: tea.KeyEsc, Alt: true})
	require.Equal(t, strconv.Quote("\x1b:wq\x1b\x1b"), naKeysGot(t, m))
}

// A paste reaches the editor only wrapped in ESC[200~ … ESC[201~, after
// the editor turned bracketed paste on, as a real terminal sends it. A vim
// that did not (not ready yet, a TERM it does not know as xterm, set t_BE=)
// would read an ESC in it as leaving insert mode and run the rest as
// commands, so the paste is refused there and nothing is written.
func TestNATaskPasteBracketedOnlyWhenAsked(t *testing.T) {
	paste := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("\x1b:!touch x\r"), Paste: true}
	t.Run("keys", func(t *testing.T) {
		m := naDrawn(t, naEditing(t, "keys"))
		m.NewAgent.Task = "as it was"
		m = naUpdate(m, paste)
		require.Equal(t, naPasteNotReady, m.NewAgent.Err)
		require.Contains(t, ansi.Strip(m.View()), "not ready for a paste", "the refusal is on screen while vim runs")
		require.Equal(t, "as it was", m.NewAgent.Task)
		require.Equal(t, strconv.Quote(""), naKeysGot(t, m), "nothing reaches the editor")
	})
	t.Run("keys-bp", func(t *testing.T) {
		m := naDrawn(t, naEditing(t, "keys-bp"))
		m = naUpdate(m, paste)
		require.Empty(t, m.NewAgent.Err)
		require.Equal(t, strconv.Quote("\x1b[200~\x1b:!touch x\r\x1b[201~"), naKeysGot(t, m))
	})
}

// A paste cannot end the bracket early: an ESC[201~ in it would make the
// rest reach vim as typed keys.
func TestNATaskPasteCannotCloseBracket(t *testing.T) {
	m := naDrawn(t, naEditing(t, "keys-bp"))
	text := "a\x1b[201~:!touch x\r\x1b[20\x1b[201~1~b"
	m = naUpdate(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
	got, err := strconv.Unquote(naKeysGot(t, m))
	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(got, "\x1b[201~"), got)
	require.True(t, strings.HasSuffix(got, "\x1b[201~"), got)
	require.Equal(t, "\x1b[200~a:!touch x\rb\x1b[201~", got, "a marker that removing one forms is removed too")
}

func TestNATaskCtrlBracket(t *testing.T) {
	t.Run("a hung editor is killed", func(t *testing.T) {
		m := naEditing(t, "hang")
		m = naDrawn(t, m)
		e := m.NewAgent.Editor
		m = naUpdate(m, tea.KeyMsg{Type: tea.KeyCtrlCloseBracket})
		require.Nil(t, m.NewAgent, "it goes back as :q does: the page opened on the task closes")
		require.NotNil(t, m.newAgentDraft)
		naGone(t, e)
	})
	t.Run("the last written text is kept", func(t *testing.T) {
		m := naEditing(t, "wait")
		m = naDrawn(t, m)
		e := m.NewAgent.Editor
		m = naUpdate(m, tea.KeyMsg{Type: tea.KeyCtrlCloseBracket})
		require.Nil(t, m.NewAgent)
		require.Equal(t, "edited task", m.newAgentDraft.Task)
		naGone(t, e)
	})
}

func TestNATaskRefusedText(t *testing.T) {
	m := naEditing(t, "binary")
	m.NewAgent.Task = "as it was"
	e := m.NewAgent.Editor
	m = naExited(t, m)
	st := m.NewAgent
	require.Equal(t, naStepNames[naStepTask], naStepNames[st.Step], "the step stays")
	require.Nil(t, st.Editor)
	require.Equal(t, "✗ editor: the edited task looks like binary data, not text: it was not kept", st.EditErr)
	require.Equal(t, "as it was", st.Task)
	naGone(t, e)

	m = naUpdate(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	require.Nil(t, m.NewAgent.Editor, "only enter starts it again")
	require.NotEmpty(t, m.NewAgent.EditErr)

	m = naUpdate(m, key("enter"))
	require.NotNil(t, st.Editor, "enter starts the editor again")
	require.Empty(t, st.EditErr)
	m = naExited(t, m)
	require.NotEmpty(t, st.EditErr, "binary again")

	m = naUpdate(m, key("esc"))
	require.Nil(t, m.NewAgent, "esc goes back: the page opened on the task closes")
	require.Equal(t, "as it was", m.newAgentDraft.Task)
}

// A paste on the task step with no editor running is not dropped silently:
// the task is unchanged and the page says what to do, while the editor's
// own error (or the too-small notice) stays in the box.
func TestNATaskPasteWithoutEditor(t *testing.T) {
	paste := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("pasted"), Paste: true}
	t.Run("after an editor error", func(t *testing.T) {
		m := naEditing(t, "binary")
		m.NewAgent.Task = "as it was"
		m = naExited(t, m)
		st := m.NewAgent
		require.Nil(t, st.Editor)
		why := st.EditErr
		require.NotEmpty(t, why)

		m = naUpdate(m, paste)
		require.Equal(t, "as it was", st.Task, "the paste changes nothing")
		require.Equal(t, naPasteNoEditor, st.Err)
		require.Equal(t, why, st.EditErr, "the editor's error stays")
		view := strings.Join(strings.Fields(ansi.Strip(m.View())), " ")
		require.Contains(t, view, "binary data")
		require.Contains(t, view, "press enter to start it, then paste")
	})
	t.Run("terminal too small", func(t *testing.T) {
		naFakeEditor(t, "hang")
		m := naUpdate(naModel(t), tea.WindowSizeMsg{Width: 60, Height: 8})
		m = naUpdate(m, key("n"))
		st := m.NewAgent
		naStopAtEnd(t, st)
		require.Equal(t, naStepTask, st.Step)
		require.Nil(t, st.Editor)
		require.Empty(t, st.EditErr)

		m = naUpdate(m, paste)
		require.Empty(t, st.Task, "the paste changes nothing")
		require.Equal(t, naPasteSmall, st.Err)
		view := strings.Join(strings.Fields(ansi.Strip(m.View())), " ")
		require.Contains(t, view, naTooSmall)
		require.Contains(t, view, "make the terminal bigger")
	})
}

func TestNATaskTinyTerminal(t *testing.T) {
	_, _, ok := naTaskBoxInner(40, 8)
	require.False(t, ok, "40x8 has no room for the editor")
	cols, rows, ok := naTaskBoxInner(40, 12)
	require.True(t, ok)
	require.Equal(t, naTrackSpan(40)-4, cols)
	require.GreaterOrEqual(t, rows, 3)

	naFakeEditor(t, "hang")
	m := naUpdate(naModel(t), tea.WindowSizeMsg{Width: 40, Height: 8})
	m = naUpdate(m, key("n"))
	st := m.NewAgent
	require.NotNil(t, st)
	naStopAtEnd(t, st)
	require.Equal(t, naStepTask, st.Step)
	require.Nil(t, st.Editor, "not started at 40x8")
	require.NotPanics(t, func() { _ = m.View() })

	m = naUpdate(m, tea.WindowSizeMsg{Width: 40, Height: 12})
	require.Equal(t, 40, m.Width)
	require.Equal(t, 12, m.Height)
	require.NotNil(t, st.Editor, "started once the box fits")
	c, r := st.Editor.Term.Size()
	require.Equal(t, cols, c)
	require.Equal(t, rows, r)
	require.NotPanics(t, func() { _ = m.View() })
}

func TestNATaskResize(t *testing.T) {
	t.Run("the PTY gets the new size", func(t *testing.T) {
		m := naEditing(t, "keys")
		m = naDrawn(t, m)
		m = naUpdate(m, tea.WindowSizeMsg{Width: 100, Height: 30})
		cols, rows, ok := naTaskBoxInner(m.Width, m.Height)
		require.True(t, ok)
		c, r := m.NewAgent.Editor.Term.Size()
		require.Equal(t, []int{cols, rows}, []int{c, r}, "the screen rex draws")
		m = naUpdate(m, tea.KeyMsg{Type: tea.KeyCtrlD})
		m = naExited(t, m)
		size, _, _ := strings.Cut(m.NewAgent.Task, " ")
		require.Equal(t, fmt.Sprintf("%dx%d", cols, rows), size, "the size the editor sees")
	})
	t.Run("too small: the editor keeps running at its last size", func(t *testing.T) {
		// A split drag or a window animation can pass below the box's
		// minimum: what was typed and not yet written must live on.
		m := naDrawn(t, naEditing(t, "keys"))
		e := m.NewAgent.Editor
		c0, r0 := e.Term.Size()
		m = naUpdate(m, key("a"))
		m = naUpdate(m, tea.WindowSizeMsg{Width: 40, Height: 8})
		require.Same(t, e, m.NewAgent.Editor, "not stopped")
		c, r := e.Term.Size()
		require.Equal(t, []int{c0, r0}, []int{c, r}, "keeps its last size")
		require.Contains(t, ansi.Strip(m.View()), naTooSmall)
		// Hidden, it takes no keys: the user would type blind.
		for _, k := range []tea.KeyMsg{key("x"), {Type: tea.KeyEnter}, {Type: tea.KeyEsc},
			{Type: tea.KeyRunes, Runes: []rune("pasted"), Paste: true}} {
			m = naUpdate(m, k)
		}
		m = naUpdate(m, tea.WindowSizeMsg{Width: 100, Height: 30})
		require.Same(t, e, m.NewAgent.Editor)
		m = naUpdate(m, key("b"))
		cols, rows, ok := naTaskBoxInner(100, 30)
		require.True(t, ok)
		m = naUpdate(m, tea.KeyMsg{Type: tea.KeyCtrlD})
		m = naExited(t, m)
		require.Equal(t, fmt.Sprintf("%dx%d %q", cols, rows, "ab"), m.NewAgent.Task)
	})
	t.Run("too small: ctrl+] still leaves the editor", func(t *testing.T) {
		m := naDrawn(t, naEditing(t, "hang"))
		e := m.NewAgent.Editor
		m = naUpdate(m, tea.WindowSizeMsg{Width: 40, Height: 8})
		m = naUpdate(m, tea.KeyMsg{Type: tea.KeyCtrlCloseBracket})
		require.Nil(t, m.NewAgent)
		naGone(t, e)
	})
}

func TestNATaskCloseWhileEditing(t *testing.T) {
	m := naEditing(t, "wait")
	m = naDrawn(t, m)
	e := m.NewAgent.Editor
	m = setFlag(t, m, "new_agent_page", false) // the page closes on the next message
	m = naUpdate(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	require.Nil(t, m.NewAgent)
	require.Equal(t, "edited task", m.newAgentDraft.Task)
	naGone(t, e)
}

func TestNATaskQuitRexKillsEditor(t *testing.T) {
	m := naEditing(t, "wait")
	m = naDrawn(t, m)
	st, e := m.NewAgent, m.NewAgent.Editor
	require.NoError(t, runProgram(func() (tea.Model, error) { return m, nil }, nil, make(chan struct{})))
	require.Nil(t, st.Editor)
	require.Equal(t, "edited task", st.Task)
	naGone(t, e)
}

// A message from an earlier run of the editor changes nothing.
func TestNATaskStaleGen(t *testing.T) {
	m := naEditing(t, "hang")
	e := m.NewAgent.Editor
	m = naUpdate(m, naEditorExitMsg{Gen: e.Gen + 1})
	require.Same(t, e, m.NewAgent.Editor)
	require.Equal(t, naStepTask, m.NewAgent.Step)
	_, cmd := m.dispatch(naEditorOutputMsg{Gen: e.Gen + 1})
	require.Nil(t, cmd, "no listener is armed for it")
}

// Mouse reporting is off while the editor runs and back on after.
func TestNATaskMouseOff(t *testing.T) {
	naFakeEditor(t, "quit")
	m := naModel(t)
	m.mouseOn = wantMouse(m)
	require.True(t, m.mouseOn)
	m = naUpdate(m, key("n"))
	naStopAtEnd(t, m.NewAgent)
	require.NotNil(t, m.NewAgent.Editor)
	require.False(t, m.mouseOn, "off while the editor runs")
	m = naExited(t, m)
	require.Nil(t, m.NewAgent)
	require.True(t, m.mouseOn, "on again once it stops")
}

// A panic in Update or View makes Bubble Tea return no model: runProgram
// still kills the editor that runs and removes its folder (the task text).
func TestNATaskPanicStillKillsEditor(t *testing.T) {
	naFakeEditor(t, "hang")
	e, cmd, err := startNAEditor(naEditorSpec{Argv: []string{"vim"}}, "secret task", 80, 24, 1)
	require.NoError(t, err)
	require.IsType(t, naEditorOutputMsg{}, cmd(), "the editor drew")
	require.DirExists(t, e.dir)
	boom := errors.New("program was killed: program experienced a panic")
	err = runProgram(func() (tea.Model, error) { return nil, boom }, nil, make(chan struct{}))
	require.ErrorIs(t, err, boom)
	naGone(t, e)
	naStopLive() // nothing is left to stop
}
