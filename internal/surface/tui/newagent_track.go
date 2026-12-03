package tui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// naTrackRows is the progress bar's height: the step names, then the bar.
const naTrackRows = 2

// naTrackSpan is the progress bar's span on a w-column page (rw in the
// spec's Layout), centered. The task box shares its edges.
func naTrackSpan(w int) int { return min(w-8, 96) }

// naTall reports whether an h-row page gets the tall spacing: three blank
// rows under the progress bar and two under a question, else one and one.
func naTall(h int) bool { return h >= 30 }

// naGapBar is the blank rows under the progress bar on an h-row page.
func naGapBar(h int) int {
	if naTall(h) {
		return 3
	}
	return 1
}

// naTrackX is where the progress bar's first column starts on a w-column
// page, and the columns' width: the span cut into one equal column per
// step, the columns centered in it.
func naTrackX(w int) (x0, colW int) {
	rw := max(naTrackSpan(w), 0)
	colW = rw / int(naStepCount)
	return (w-rw)/2 + (rw-colW*int(naStepCount))/2, colW
}

// naTrackStyle is step s's name in the progress bar: the current step
// accent and bold, earlier and completed ones dim, later and skipped ones
// muted. Where dim and muted are both faint (the ansi theme), earlier and
// completed ones are primary, so a skipped step never looks done.
func naTrackStyle(m Model, st *NewAgentState, s naStep) lipgloss.Style {
	switch {
	case s == st.Step:
		return styleAccent.Bold(true)
	case naSkipped(m, st, s), s > st.Step && !st.Done[s]:
		return styleMuted
	case faintTones:
		return stylePrimary
	}
	return styleDim
}

// naTrack is the progress bar, two lines exactly w wide. Row 1 has each
// step's name centered over its column; when a column is narrower than the
// longest name plus one it has the current step's name alone, centered over
// its column. Row 2 is the bar under every column: ━ in the accent color up
// to and including the current step, ─ in the border color after it.
func naTrack(m Model, st *NewAgentState, w int) []string {
	x0, colW := naTrackX(w)
	longest := 0
	for _, n := range naStepNames {
		longest = max(longest, len(n))
	}
	var names strings.Builder
	used := 0
	put := func(x int, s naStep) {
		name := naStepNames[s]
		x = min(max(x, used), w-len(name))
		if x < used {
			return // no room left for it
		}
		names.WriteString(strings.Repeat(" ", x-used) + naTrackStyle(m, st, s).Render(name))
		used = x + len(name)
	}
	for s := range naStepCount {
		if colW >= longest+1 || s == st.Step {
			put(x0+int(s)*colW+(colW-len(naStepNames[s]))/2, s)
		}
	}
	names.WriteString(strings.Repeat(" ", max(w-used, 0)))

	done := colW * (int(st.Step) + 1)
	rest := colW * (int(naStepCount) - int(st.Step) - 1)
	bar := strings.Repeat(" ", x0) + styleAccent.Render(strings.Repeat("━", done)) +
		styleBorderFg.Render(strings.Repeat("─", rest)) + strings.Repeat(" ", max(w-x0-done-rest, 0))
	return []string{names.String(), bar}
}

// naListWidth is the list column's width on a w-column page (cw in the
// spec's Layout), centered.
func naListWidth(w int) int { return max(min(64, w-12), 1) }

// naSlider is the effort step's slider, three lines lw (the list column)
// wide: one ○ per level joined by ━, the current level ●, the line accent
// up to it and the border color after it; a blank line; the level names
// centered under their dots, the current one accent and bold. The current
// name is placed first (moved in from the edges, cut with … only if wider
// than lw); any other name that would run into one already placed, or past
// an edge, is left out. When the dots do not fit in lw the row scrolls so
// the current dot stays in view; dots past either edge are not drawn.
func naSlider(st *NewAgentState, lw int) []string {
	blank := strings.Repeat(" ", max(lw, 0))
	opts := st.selection().effortOptions()
	n := len(opts)
	if n == 0 {
		return []string{blank, blank, blank}
	}
	c := min(max(st.EffortIdx, 0), n-1)
	step := max((lw-8)/max(n-1, 1), 2)
	off := 0 // the scroll, only when the last dot would fall past lw
	if 4+(n-1)*step >= lw {
		off = max(4+c*step-max(lw-5, lw/2), 0)
	}
	var dots, names strings.Builder
	used := 0
	for i := range opts {
		x := 4 + i*step - off
		if x < 0 {
			continue
		}
		if x >= lw {
			break
		}
		dot, style := "○", styleMuted
		switch {
		case i == c:
			dot, style = "●", styleAccent.Bold(true)
		case i < c:
			style = styleAccent.Bold(true)
		}
		dots.WriteString(strings.Repeat(" ", x-used) + style.Render(dot))
		used = x + 1
		if seg := min(step-1, lw-used); i < n-1 && seg > 0 {
			line := styleBorderFg
			if i < c {
				line = styleAccent
			}
			dots.WriteString(line.Render(strings.Repeat("━", seg)))
			used += seg
		}
	}
	type label struct{ i, x, w int }
	var placed []label
	place := func(i int) {
		nw := ansi.StringWidth(protocol.FlattenDisplayText(opts[i]))
		nx := 4 + i*step - off - nw/2
		if i == c {
			nw = min(nw, lw)
			nx = min(max(nx, 0), lw-nw)
		}
		if nx < 0 || nx+nw > lw {
			return
		}
		for _, p := range placed {
			if nx <= p.x+p.w && p.x <= nx+nw { // overlapping or no space between
				return
			}
		}
		placed = append(placed, label{i, nx, nw})
	}
	place(c)
	for i := range opts {
		if i != c {
			place(i)
		}
	}
	slices.SortFunc(placed, func(a, b label) int { return a.x - b.x })
	nameEnd := 0
	for _, p := range placed {
		ns := styleDim
		if p.i == c {
			ns = styleAccent.Bold(true)
		}
		name := ansi.Truncate(protocol.FlattenDisplayText(opts[p.i]), p.w, "…")
		names.WriteString(strings.Repeat(" ", p.x-nameEnd) + ns.Render(name))
		nameEnd = p.x + p.w
	}
	dots.WriteString(strings.Repeat(" ", max(lw-used, 0)))
	names.WriteString(strings.Repeat(" ", max(lw-nameEnd, 0)))
	return []string{dots.String(), blank, names.String()}
}
