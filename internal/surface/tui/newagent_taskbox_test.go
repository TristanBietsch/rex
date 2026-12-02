package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/hinshun/vt10x"
	"github.com/stretchr/testify/require"
)

// naBoxEditor is an editor with no process: its screen fed text, its last
// report r.
func naBoxEditor(t *testing.T, cols, rows int, text string, r naEditReport) *naEditor {
	t.Helper()
	term := vt10x.New(vt10x.WithSize(cols, rows))
	_, err := term.Write([]byte(text))
	require.NoError(t, err)
	return &naEditor{Term: term, report: r}
}

// naBoxPlain is the box's lines with every escape stripped.
func naBoxPlain(m Model, st *NewAgentState, w, h int) []string {
	box := naTaskBox(m, st, w, h)
	out := make([]string, len(box))
	for i, l := range box {
		out[i] = ansi.Strip(l)
	}
	return out
}

func TestNATaskBox(t *testing.T) {
	m := naAt(naOpen(t, naModel(t)), naStepTask)
	st := m.NewAgent
	st.EditErr = "" // TestMain finds no vim
	w, h := 100, 30
	cols, rows, ok := naTaskBoxInner(w, h)
	require.True(t, ok)
	rw := naTrackSpan(w)
	st.Editor = naBoxEditor(t, cols, rows, "fix the flaky test", naEditReport{Mode: "i", Line: 5, Col: 61})

	box := naTaskBox(m, st, w, rows+2)
	require.Len(t, box, rows+2)
	for _, l := range box {
		require.Equal(t, rw, ansi.StringWidth(l), "%q", ansi.Strip(l))
	}
	plain := naBoxPlain(m, st, w, rows+2)
	top, bottom := plain[0], plain[len(plain)-1]
	require.Equal(t, "╭"+strings.Repeat("─", rw-2)+"╮", top, "rounded")
	require.True(t, strings.HasPrefix(bottom, "╰─ INSERT ─"), bottom)
	require.True(t, strings.HasSuffix(bottom, "─ 5,61 ─╯"), bottom)
	require.Equal(t, "│ fix the flaky test", strings.TrimRight(plain[1], " │"), "one blank column inside the border")
	require.True(t, strings.HasSuffix(plain[1], " │"))

	for mode, word := range map[string]string{"n": " NORMAL ", "v": " VISUAL ", "V": " VISUAL ", "\x16": " VISUAL ", "R": " REPLACE "} {
		st.Editor.report = naEditReport{Mode: mode, Line: 1, Col: 1}
		b := naBoxPlain(m, st, w, rows+2)
		require.True(t, strings.HasPrefix(b[len(b)-1], "╰─"+word+"─"), "mode %q: %s", mode, b[len(b)-1])
	}
	st.Editor.report = naEditReport{Mode: "c", Line: 2, Col: 3}
	b := naBoxPlain(m, st, w, rows+2)
	require.True(t, strings.HasPrefix(b[len(b)-1], "╰──"), "command-line mode has no word: %s", b[len(b)-1])
	require.True(t, strings.HasSuffix(b[len(b)-1], "─ 2,3 ─╯"))

	st.Editor.report = naEditReport{}
	b = naBoxPlain(m, st, w, rows+2)
	require.Equal(t, "╰"+strings.Repeat("─", rw-2)+"╯", b[len(b)-1], "no report: a plain border")

	st.Editor = nil
	st.EditErr = "✗ editor: it quit at once"
	b = naBoxPlain(m, st, w, rows+2)
	all := strings.Join(b, "\n")
	require.Contains(t, all, "│ ✗ editor: it quit at once")
	require.Contains(t, all, "enter start vim again · esc close")
	require.Equal(t, "╰"+strings.Repeat("─", rw-2)+"╯", b[len(b)-1])
}

// A long editor error in a small box: the hint wraps and stays whole, the
// error takes the rows left and is cut with "…".
func TestNATaskBoxLongEditErr(t *testing.T) {
	m := naAt(naOpen(t, naModel(t)), naStepTask)
	st := m.NewAgent
	st.Editor = nil
	st.EditErr = "✗ editor: vim could not start because the terminal reported an unknown type and no fallback worked"
	w, h := 40, 6
	rw := naTrackSpan(w)
	box := naTaskBox(m, st, w, h)
	require.Len(t, box, h)
	for _, l := range box {
		require.Equal(t, rw, ansi.StringWidth(l), "%q", ansi.Strip(l))
	}
	var inner []string
	for _, l := range naBoxPlain(m, st, w, h)[1 : h-1] {
		inner = append(inner, strings.TrimSpace(strings.Trim(l, "│")))
	}
	joined := strings.Join(inner, " ")
	require.Contains(t, joined, "enter start vim again · esc close", "%q", inner)
	require.True(t, strings.HasSuffix(inner[0], "…"), "error cut: %q", inner)
}

// The task step: the question two columns in from the bar's edge, the box
// lined up with the bar and running to the last body row.
func TestNATaskPage(t *testing.T) {
	for _, sz := range []goldenSize{{100, 30}, {80, 24}} {
		m := naAt(naOpen(t, naModel(t)), naStepTask)
		m.Width, m.Height = sz.w, sz.h
		st := m.NewAgent
		st.EditErr = ""
		cols, rows, ok := naTaskBoxInner(sz.w, sz.h)
		require.True(t, ok)
		st.Editor = naBoxEditor(t, cols, rows, "hello", naEditReport{})
		bh := pageBodyHeight(sz.h)
		lines := naBodyLines(m, st, sz.w, bh)
		rx := (sz.w - naTrackSpan(sz.w)) / 2
		qi, bi := -1, -1
		for i, l := range lines {
			p := ansi.Strip(l)
			if strings.TrimSpace(p) == "What should it do?" {
				qi = i
				require.Equal(t, rx+2, strings.Index(p, "W"), "%dx%d: question at rx+2", sz.w, sz.h)
			}
			if bi < 0 && strings.Contains(p, "╭") {
				bi = i
				require.Equal(t, rx, strings.Index(p, "╭"), "%dx%d: box at rx", sz.w, sz.h)
			}
		}
		require.GreaterOrEqual(t, qi, 0)
		gap := 0
		if naTall(sz.h) {
			gap = 1
		}
		require.Equal(t, qi+1+gap, bi, "%dx%d: rows between question and box", sz.w, sz.h)
		require.Len(t, lines, bh)
		require.Contains(t, ansi.Strip(lines[bh-1]), "╰", "%dx%d: the box ends on the last body row", sz.w, sz.h)
		require.Equal(t, rows+2, bh-bi, "the box holds the editor's screen")
	}

	m := naAt(naOpen(t, naModel(t)), naStepTask)
	m.Width, m.Height = 40, 8
	require.Contains(t, naView(m), "terminal too small")
}
