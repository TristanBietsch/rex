package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/hinshun/vt10x"

	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// naPlaceholder is the task box's line while the task is empty and no
// editor is drawn in it.
const naPlaceholder = "no task yet"

// naTooSmall is what the task step says when the box has no room for the
// editor.
const naTooSmall = "terminal too small"

// naTooSmallHint follows naTooSmall when the line has room for it.
const naTooSmallHint = "make the window bigger to keep writing"

// naTaskPage is the task step's body, bh rows on a w-column page: the
// progress bar, the question two columns in from the bar's left edge, and
// the box lined up with the bar, down to the last body row. Without room
// for the editor it says so instead of drawing the box, the page's error
// under it.
func naTaskPage(m Model, st *NewAgentState, w, bh int) []string {
	h := bh + pageChromeRows
	rx := max((w-naTrackSpan(w))/2, 0)
	var lines []string
	_, _, ok := naTaskBoxInner(w, h)
	if !ok {
		if n := naHeadRows(bh); n > 0 {
			lines = append(naTrack(m, st, w), make([]string, n-naTrackRows)...)
		}
		msg := naTooSmall
		if full := msg + " · " + naTooSmallHint; rx+2+ansi.StringWidth(full) <= w {
			msg = full
		}
		msg = styleMuted.Render(msg)
		if st.EditErr != "" {
			msg = styleFailed.Render(st.EditErr)
		}
		lines = append(lines, strings.Repeat(" ", rx+2)+msg)
		return naClip(append(lines, indentLines(naErrLines(st, max(w-rx-2, 1)), rx+2)...), w)
	}
	gapBar, question, gapQ := naTaskTop(h)
	lines = append(naTrack(m, st, w), make([]string, gapBar)...)
	if question {
		q := stylePrimary.Bold(true).Render(naQuestion(m, st))
		if st.Editor != nil && st.Err != "" {
			// The page's error (a refused paste) takes the question's row, so
			// the box, and vim's terminal with it, keeps its size.
			// shortcut: hidden when the page has no question row, upgrade if pastes there must show.
			q = styleFailed.Render(st.Err)
		}
		q = ansi.Truncate(q, max(naTrackSpan(w)-2, 1), "…")
		lines = append(lines, strings.Repeat(" ", rx+2)+q)
	}
	lines = append(lines, make([]string, gapQ)...)
	return naClip(append(lines, indentLines(naTaskBox(m, st, w, bh-len(lines)), rx)...), w)
}

// naClip cuts each line to w columns.
func naClip(lines []string, w int) []string {
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, w, "…")
	}
	return lines
}

// naTaskBox is the task box on a w-column page, h rows tall: a rounded
// border naTrackSpan(w) wide, one blank column inside each side, and in it
// the editor's screen, the editor's error with what enter and esc do (and
// under it the page's error, as naErrLines draws it), or
// the task as plain text while no editor is drawn. The bottom border
// carries the editor's mode and cursor once it reports them.
func naTaskBox(m Model, st *NewAgentState, w, h int) []string {
	rw := max(naTrackSpan(w), 5)
	inner, rows := rw-4, max(h-2, 1)
	var text []string
	switch {
	case st.Editor != nil:
		text = naEditorRows(st.Editor, rows)
	case st.EditErr != "":
		errl := strings.Split(ansi.Wrap(st.EditErr, inner, " "), "\n")
		hint := strings.Split(ansi.Wrap("enter start vim again · esc "+naEscWord(m, st), inner, " "), "\n")
		errs := naErrLines(st, inner) // the page's error: a paste with no editor
		// The hint's and the page error's rows come first; the editor error
		// gets what is left, cut with "…".
		room := rows - len(hint) - 1
		if len(errs) > 0 {
			room -= len(errs) + 1
		}
		if room > 0 && len(errl) > room {
			errl = errl[:room]
			errl[room-1] = ansi.Truncate(errl[room-1], inner-1, "") + "…"
		}
		for _, l := range errl {
			text = append(text, styleFailed.Render(l))
		}
		text = append(text, "")
		for _, l := range hint {
			text = append(text, styleDim.Render(l))
		}
		if len(errs) > 0 {
			text = append(append(text, ""), errs...)
		}
	default:
		text = naTaskText(st, inner, rows)
	}
	border := styleBorderFg
	out := make([]string, 0, rows+2)
	out = append(out, border.Render("╭"+strings.Repeat("─", rw-2)+"╮"))
	for i := range rows {
		l := ""
		if i < len(text) {
			l = ansi.Truncate(text[i], inner, "")
		}
		out = append(out, border.Render("│ ")+padLine(l, inner)+border.Render(" │"))
	}
	return append(out, naBoxBottom(st, rw))
}

// naEditorRows is the editor's screen, at most rows rows, drawn with the
// attach popup's painter, the cursor on it.
func naEditorRows(e *naEditor, rows int) []string {
	e.Term.Lock()
	defer e.Term.Unlock()
	cols, trows := e.Term.Size()
	cur, vis := e.Term.Cursor(), e.Term.CursorVisible()
	p := newGlyphPainter(lipgloss.ColorProfile())
	cells := make([]vt10x.Glyph, cols)
	out := make([]string, 0, min(rows, trows))
	for y := range min(rows, trows) {
		for x := range cols {
			cells[x] = e.Term.Cell(x, y)
		}
		cx := -1
		if vis && cur.Y == y {
			cx = cur.X
		}
		out = append(out, p.row(cells, cx))
	}
	return out
}

// naTaskText is the task as plain text in rows rows of inner columns: its
// first lines, each cut to fit, or the placeholder while it is empty.
func naTaskText(st *NewAgentState, inner, rows int) []string {
	if strings.TrimSpace(st.Task) == "" {
		return []string{styleMuted.Render(ansi.Truncate(naPlaceholder, inner, "…"))}
	}
	var out []string
	for i, l := range strings.SplitN(st.Task, "\n", rows+1) {
		if i == rows {
			break
		}
		out = append(out, ansi.Truncate(protocol.FlattenDisplayText(l), inner, "…"))
	}
	return out
}

// naModeWord is the bottom border's word for vim's mode() value, through a
// fixed mapping: any other value shows nothing.
func naModeWord(mode string) (string, lipgloss.Style) {
	switch mode {
	case "i":
		return " INSERT ", styleAccent.Bold(true)
	case "n":
		return " NORMAL ", styleDim.Bold(true)
	case "v", "V", "\x16":
		return " VISUAL ", styleDim.Bold(true)
	case "R":
		return " REPLACE ", styleDim.Bold(true)
	}
	return "", styleDim
}

// naBoxBottom is the box's bottom border rw wide: plain until the editor
// reports, then its mode word on the left and line,col on the right. What
// does not fit goes: the cursor first, then the word.
func naBoxBottom(st *NewAgentState, rw int) string {
	border := styleBorderFg
	plain := border.Render("╰" + strings.Repeat("─", rw-2) + "╯")
	if st.Editor == nil {
		return plain
	}
	r := st.Editor.Report()
	if r.Mode == "" {
		return plain
	}
	word, ws := naModeWord(r.Mode)
	ruler := " " + strconv.Itoa(r.Line) + "," + strconv.Itoa(r.Col) + " "
	if rw-4-len(word)-len(ruler) < 1 {
		ruler = ""
	}
	if rw-4-len(word)-len(ruler) < 1 {
		return plain
	}
	fill := rw - 4 - len(word) - len(ruler)
	return border.Render("╰─") + ws.Render(word) + border.Render(strings.Repeat("─", fill)) +
		styleMuted.Render(ruler) + border.Render("─╯")
}
