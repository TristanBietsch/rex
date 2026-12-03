package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// The review step: one row per step, each opening its step on enter (and
// leaving that step returns here), and the Launch button under the rows.
// The cursor opens on Launch.

// naReviewKeyW is the review's name column: a row's text starts one column
// into the list, so its value starts at the list's column 12.
const naReviewKeyW = 11

// naLaunchW is the Launch button's width.
const naLaunchW = 22

// naLaunchLabel is the Launch button's words while nothing is starting.
const naLaunchLabel = "▶  Launch"

// naSeg is a run of text in one style.
type naSeg struct {
	Text  string
	Style lipgloss.Style
}

// naTrustWord is the trust step's word on the review: the choice, or
// "trusted" for a covered folder.
func naTrustWord(m Model, st *NewAgentState) string {
	if trustOfferFor(m, spawnCWD(m)).Covered != "" {
		return "trusted"
	}
	switch st.Trust {
	case trustSession:
		return "this session"
	case trustAlways:
		return "always"
	case trustAsk:
	}
	return "ask"
}

// naReviewValue is step s's value on the review, room cells at most for
// the task's first line and its line count.
func naReviewValue(m Model, st *NewAgentState, s naStep, room int) []naSeg {
	sel := st.selection()
	dim := func(t string) []naSeg { return []naSeg{{t, styleDim}} }
	primary := func(t string) []naSeg { return []naSeg{{protocol.FlattenDisplayText(t), stylePrimary}} }
	switch s {
	case naStepAgent:
		if naToolsLoading(m) {
			return dim("checking which agents are installed…")
		}
		t := sel.selectedTool()
		var out []naSeg
		if t.Icon != "" {
			out = append(out, naSeg{protocol.FlattenDisplayText(t.Icon) + " ", brandStyle(t.Color).Bold(true)})
		}
		return append(out, primary(t.Name)...)
	case naStepModel:
		md := sel.selectedModel()
		name := md.Name
		if name == "" {
			name = md.ID
		}
		if name == "" {
			return dim("default")
		}
		return primary(name)
	case naStepEffort:
		if e := sel.currentEffort(); e != "" {
			return primary(e)
		}
		return dim("n/a")
	case naStepSkills:
		names := sel.chosenSkills()
		if len(names) == 0 {
			return dim("none")
		}
		return primary(strings.Join(names, ", "))
	case naStepTask:
		task := strings.TrimSpace(st.Task)
		if task == "" {
			return dim("empty")
		}
		more := ""
		if n := strings.Count(task, "\n"); n > 0 {
			more = " +" + naLines(n)
		}
		first := ansi.Truncate(protocol.FlattenDisplayText(taskTitle(task)), max(room-ansi.StringWidth(more), 1), "…")
		return []naSeg{{first, stylePrimary}, {more, styleMuted}}
	case naStepContext:
		if len(st.Items) == 0 {
			return dim("none")
		}
		return primary(naItemsTotal(st.Items))
	case naStepTrust:
		return primary(naTrustWord(m, st))
	case naStepReview, naStepCount:
	}
	return nil
}

// naReviewRow is one review row lw (the list column plus four) wide,
// starting two columns left of the list column, as naRow draws a list row:
// the name muted, then the value. A step that does not apply is dimmed and
// never under the cursor.
func naReviewRow(cur, skipped bool, name string, segs []naSeg, lw int) string {
	sel := func(s lipgloss.Style) lipgloss.Style {
		if cur {
			return selectedStyle(s).Bold(true)
		}
		return s
	}
	gap := func(n int) string { return sel(lipgloss.NewStyle()).Render(strings.Repeat(" ", max(n, 0))) }
	var b strings.Builder
	b.WriteString(gap(1))
	if cur {
		b.WriteString(sel(styleAccent).Render("▸"))
	} else {
		b.WriteString(" ")
	}
	b.WriteString(gap(1))
	b.WriteString(sel(styleMuted).Render(padRight(name, naReviewKeyW)))
	used, end := 3+naReviewKeyW, lw-2
	for _, sg := range segs {
		if end-used <= 0 {
			break
		}
		t := ansi.Truncate(sg.Text, end-used, "…")
		style := sg.Style
		if skipped {
			style = styleDim
		}
		b.WriteString(sel(style).Render(t))
		used += ansi.StringWidth(t)
	}
	b.WriteString(gap(lw - used))
	return b.String()
}

// naReviewBody is the review's rows in at most rows rows, cw the list
// column's width: a blank row between them when they all fit that way,
// else windowed on the cursor (on the last row while Launch has it).
func naReviewBody(m Model, st *NewAgentState, cw, rows int) []string {
	if rows <= 0 {
		return nil
	}
	targets := naSumTargets(m, st)
	cur := -1
	lines := make([]string, 0, int(naStepReview))
	ti := 0
	for s := range naStepReview {
		skipped := ti >= len(targets) || targets[ti] != s
		on := !skipped && st.ReviewRow == ti
		if on {
			cur = len(lines)
		}
		lines = append(lines, naReviewRow(on, skipped, naStepNames[s], naReviewValue(m, st, s, cw-naReviewKeyW-1), cw+4))
		if !skipped {
			ti++
		}
	}
	if cur < 0 {
		cur = len(lines) - 1
	}
	if 2*len(lines)-1 <= rows {
		st.sumView.Key, st.sumView.Top, st.sumView.H = "sum", 0, len(lines)
		spaced := make([]string, 0, 2*len(lines))
		for i, l := range lines {
			if i > 0 {
				spaced = append(spaced, "")
			}
			spaced = append(spaced, l)
		}
		return spaced
	}
	return st.sumView.window("sum", lines, cur, rows, "   ")
}

// naLaunchButton is the Launch button, naLaunchW wide: a box three rows
// tall on a tall terminal, else one row in brackets, the label centered.
// With the cursor on it, it fills with the accent color.
func naLaunchButton(on, tall bool, label string) []string {
	inner := naLaunchW - 2
	lw := ansi.StringWidth(label)
	left := max((inner-lw)/2, 0)
	text := strings.Repeat(" ", left) + ansi.Truncate(label, inner, "") + strings.Repeat(" ", max(inner-lw-left, 0))
	fill, border := stylePrimary.Bold(true), styleBorderFg
	if on {
		fill, border = styleAccent.Bold(true).Reverse(true), styleAccent
	}
	if !tall {
		return []string{border.Render("[") + fill.Render(text) + border.Render("]")}
	}
	return []string{
		border.Render("╭" + strings.Repeat("─", inner) + "╮"),
		border.Render("│") + fill.Render(text) + border.Render("│"),
		border.Render("╰" + strings.Repeat("─", inner) + "╯"),
	}
}

// naReviewLines is the review's page body for a w wide, bh tall area: the
// question, the rows, and under them the Launch button centered on the
// page (▸ left of it under the cursor) with the launch's error under it,
// in full: its lines come out of the rows' share. On a short page the
// blank rows go first, then the notices, then the question, so the button
// and the error stay.
func naReviewLines(m Model, st *NewAgentState, w, bh int) []string {
	_, ph := helpSize(m)
	cw := naListWidth(w)
	cx := max((w-cw)/2, 2)
	rw := max(naTrackSpan(w), 1)
	rx := max((w-rw)/2, 0)

	onLaunch := st.ReviewRow >= len(naSumTargets(m, st))
	label := naLaunchLabel
	if st.Launching {
		label = naSpinner(m) + "  starting…"
	}
	btn := naLaunchButton(onLaunch, naTall(ph), label)
	bx := max((w-naLaunchW)/2, 2)
	for i, l := range btn {
		mark := "  "
		if onLaunch && i == len(btn)/2 {
			mark = styleAccent.Bold(true).Render("▸") + " "
		}
		btn[i] = strings.Repeat(" ", bx-2) + mark + l
	}
	errs := naErrLines(st, rw)
	tail := append(append([]string{""}, btn...), indentLines(errs, rx)...)

	q := []string{strings.Repeat(" ", cx) + stylePrimary.Bold(true).Render(ansi.Truncate(naQuestion(m, st), cw, "…"))}
	notices := indentLines(naNotice(st), cx)
	gapQ := naGapQ(ph)
	area := func() int { return bh - len(q) - len(notices) - gapQ - len(tail) }
	if area() < 1 {
		gapQ = 0
	}
	if area() < 1 {
		notices = nil
	}
	if area() < 1 {
		q = nil
	}
	if area() < 1 {
		tail = tail[1:]
	}
	// Still too tall: keep the error's first line (the ✗) and its end, … in the mark's slot for the lines cut between.
	if cut := min(-area(), len(errs)-2); cut > 0 {
		kept := append([]string{errs[0], strings.Replace(errs[1+cut], "  ", "… ", 1)}, errs[2+cut:]...)
		tail = append(tail[:len(tail)-len(errs)], indentLines(kept, rx)...)
	}
	lines := append(append(q, notices...), make([]string, gapQ)...)
	lines = append(lines, indentLines(naReviewBody(m, st, cw, area()), cx-2)...)
	return naClip(append(lines, tail...), w)
}
