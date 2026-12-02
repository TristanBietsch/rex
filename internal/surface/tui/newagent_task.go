package tui

import (
	"bytes"
	"errors"
	"log/slog"
	"os/exec"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// The task step's editor runs while the page shows the task step with room
// for the box. It stops when it exits, when the step is left, on ctrl+],
// when the page closes and when rex quits; every stop removes its temp
// folder. A terminal too small for the box leaves it running, hidden.

// naMinEditRows is the fewest rows (and columns) the editor runs in.
const naMinEditRows = 3

// naEditorReap bounds the wait for a stopped editor's pump, which returns
// once the process is reaped.
const naEditorReap = 2 * time.Second

// naLookPath finds vim for the task box. The tests replace it (TestMain), so
// no test runs the developer's vim.
var naLookPath = exec.LookPath

// naTaskTop is the task step's layout above the box on an h-row page: the
// blank rows under the progress bar, whether the question shows, and the
// blank rows under the question. The spec's gaps (3 under the bar on tall
// pages, 1 else; the question one row above the box, two on tall pages)
// collapse to 0 when the box would get under naMinEditRows rows, and then
// the question goes too (rulings R5, R5b, R5c).
func naTaskTop(h int) (gapBar int, question bool, gapQ int) {
	gapBar, gapQ = 1, 0
	if naTall(h) {
		gapBar, gapQ = 3, 1
	}
	body := pageBodyHeight(h)
	switch {
	case body-naTrackRows-gapBar-1-gapQ-2 >= naMinEditRows:
		return gapBar, true, gapQ
	case body-naTrackRows-1-2 >= naMinEditRows:
		return 0, true, 0
	}
	return 0, false, 0
}

// naTaskBoxInner is the editor's screen in the task box on a w×h page. The
// box spans the progress bar (naTrackSpan) and runs from under the question
// to the last body row, with its border and one blank column each side
// inside. ok is false when fewer than naMinEditRows rows or columns are
// left: no editor runs and the step says the terminal is too small.
func naTaskBoxInner(w, h int) (cols, rows int, ok bool) {
	gapBar, question, gapQ := naTaskTop(h)
	above := naTrackRows + gapBar + gapQ
	if question {
		above++
	}
	cols, rows = naTrackSpan(w)-4, pageBodyHeight(h)-above-2
	return cols, rows, cols >= naMinEditRows && rows >= naMinEditRows
}

// naEditErr is how the task box shows an editor error.
func naEditErr(err error) string { return "✗ editor: " + err.Error() }

// naEditorLive reports whether the task step's editor is running.
func naEditorLive(m Model) bool { return m.NewAgent != nil && m.NewAgent.Editor != nil }

// naLiveEditor is the running editor when gen is its run, else nil: a
// message from an earlier run is dropped.
func naLiveEditor(m Model, gen int64) *naEditor {
	if !naEditorLive(m) || m.NewAgent.Editor.Gen != gen {
		return nil
	}
	return m.NewAgent.Editor
}

// naStartEditor starts the editor on the task, sized to the box. An error
// (no vim, no temp folder) stays in EditErr until enter.
func naStartEditor(m Model) (Model, tea.Cmd) {
	st := m.NewAgent
	cols, rows, ok := naTaskBoxInner(m.layoutSize())
	if !ok {
		return m, nil
	}
	var spec naEditorSpec
	if naEditorOverride == nil {
		s, err := naEditorFor(naLookPath)
		if err != nil {
			st.EditErr = naEditErr(err)
			return m, nil
		}
		spec = s
	}
	m.naEditGen++
	e, cmd, err := startNAEditor(spec, st.Task, cols, rows, m.naEditGen)
	if err != nil {
		st.EditErr = naEditErr(err)
		return m, nil
	}
	st.Editor = e
	return m, cmd
}

// armNAEditor keeps the editor in step with the page, once per message
// (Update): it starts the editor when the focused page shows the task step
// with room for the box and no error waits for enter, gives it the box's
// size, stops it when the step is left, and holds mouse reporting off while
// it runs. A terminal too small for the box leaves it running at its last
// size, so a brief shrink loses nothing typed.
func armNAEditor(m Model) (Model, tea.Cmd) {
	var cmd tea.Cmd
	if st := m.NewAgent; st != nil {
		cols, rows, ok := naTaskBoxInner(m.layoutSize())
		onTask := st.Step == naStepTask && !st.Launching
		switch {
		case st.Editor != nil && !onTask:
			if err := naStopEditor(st); err != nil {
				st.Err = naEditErr(err)
			}
		case st.Editor != nil && ok:
			naResizeEditor(st.Editor, cols, rows)
		case st.Editor != nil:
			// Too small for the box: the editor keeps its last size and
			// what was typed, and the step says so until the box fits.
		case ok && onTask && st.EditErr == "" && m.Focus == FocusNewAgent:
			m, cmd = naStartEditor(m)
		}
	}
	if live := naEditorLive(m); live && m.mouseOn || !live && m.naMouseHeld {
		var mc tea.Cmd
		m.naMouseHeld = live
		m, mc = syncMouse(m, "task editor")
		cmd = tea.Batch(cmd, mc)
	}
	return m, cmd
}

// naResizeEditor gives e a cols×rows screen when its size changed.
func naResizeEditor(e *naEditor, cols, rows int) {
	e.Term.Lock()
	c, r := e.Term.Size()
	e.Term.Unlock()
	if c != cols || r != rows {
		e.Resize(cols, rows)
	}
}

// naEditorMsg handles the editor's messages. A repaint re-arms the
// listener; the exit applies the exit table: Next takes the text and goes
// on, Back goes back, Failed stays on the step with the error until enter
// or esc.
func naEditorMsg(m Model, msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case naEditorOutputMsg:
		if e := naLiveEditor(m, msg.Gen); e != nil {
			return m, e.Listen()
		}
	case naEditorExitMsg:
		e := naLiveEditor(m, msg.Gen)
		if e == nil {
			return m, nil
		}
		st := m.NewAgent
		st.Editor = nil
		naWaitPump(e)
		text, out, err := e.Finish(msg.Exit)
		switch out {
		case naEditNext:
			st.Task = text
			return naAdvance(m)
		case naEditBack:
			return naBack(m)
		case naEditFailed:
			st.EditErr = naEditErr(err)
		}
	}
	return m, nil
}

// pasteEnd ends a bracketed paste.
var pasteEnd = []byte("\x1b[201~")

// naPasteNotReady refuses a paste the editor has not asked to get bracketed.
const naPasteNotReady = "✗ the editor is not ready for a paste; paste again"

// naEditorKey sends a key or a bracketed paste to the running editor,
// unless the terminal is too small to show it. ctrl+] instead kills it,
// keeps the text it last wrote and goes back as :q does.
func naEditorKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	if k.Type != tea.KeyCtrlCloseBracket {
		if _, _, ok := naTaskBoxInner(m.layoutSize()); !ok {
			if k.Paste {
				m.NewAgent.Err = naPasteNotReady // never drop a paste silently
			}
			return m, nil // hidden: a key would act on text the user cannot see
		}
		e := m.NewAgent.Editor
		m.NewAgent.Err = "" // an error stays until the next key
		b := keyToBytes(k)
		switch {
		case k.Paste && !e.BracketedPaste():
			// Raw, an ESC in it leaves insert mode and the rest runs as vim
			// commands: never send it.
			m.NewAgent.Err = naPasteNotReady
			return m, nil
		case k.Paste:
			// An end marker inside would close the bracket early; removing
			// one can join another, so repeat until none is left.
			for bytes.Contains(b, pasteEnd) {
				b = bytes.ReplaceAll(b, pasteEnd, nil)
			}
			b = slices.Concat([]byte("\x1b[200~"), b, pasteEnd)
		case k.Alt && !k.Paste && len(b) > 0:
			// An ESC read together with the next key comes as alt+key.
			b = slices.Concat([]byte{0x1b}, b)
		}
		_ = e.Write(b) // an editor that is gone sends its exit
		return m, nil
	}
	err := naStopEditor(m.NewAgent)
	m, cmd := naBack(m)
	if err != nil {
		if m.NewAgent != nil {
			m.NewAgent.Err = naEditErr(err)
		} else {
			m.Err = naEditErr(err)
		}
	}
	return m, cmd
}

// naStopEditor ends st's running editor from outside: it kills it, waits
// for it, removes its folder and keeps the text it last wrote as the task.
// The error says why a written text was not kept (binary, too big,
// unreadable). With no editor running it does nothing.
func naStopEditor(st *NewAgentState) error {
	if st == nil || st.Editor == nil {
		return nil
	}
	e := st.Editor
	st.Editor = nil
	e.Kill()
	naWaitPump(e)
	after, _ := naStampOf(e.path)
	wrote := naWritten(e.before, after)
	text, _, err := e.Finish(naEditExit{Signaled: true})
	if !errors.Is(err, errNAKilled) {
		return err
	}
	if wrote {
		st.Task = text
	}
	return nil
}

// naStopLive stops the editor run started last (naLive), if it still
// runs, and removes its folder. A run that already finished just loses its
// folder again.
func naStopLive() {
	naLive.Lock()
	e := naLive.e
	naLive.e = nil
	naLive.Unlock()
	_ = naStopEditor(&NewAgentState{Editor: e})
}

// naWaitPump waits, up to naEditorReap, for e's pump to return.
func naWaitPump(e *naEditor) {
	t := time.NewTimer(naEditorReap)
	defer t.Stop()
	select {
	case <-e.pumped:
	case <-t.C:
		slog.Warn("tui: task editor still running after it was stopped")
	}
}
