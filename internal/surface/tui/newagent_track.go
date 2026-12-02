package tui

import (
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
// accent and bold, earlier ones dim, later and skipped ones muted.
func naTrackStyle(m Model, st *NewAgentState, s naStep) lipgloss.Style {
	switch {
	case s == st.Step:
		return styleAccent.Bold(true)
	case naSkipped(m, st, s), s > st.Step:
		return styleMuted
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
// centered under their dots, the current one accent and bold. Names that
// would run into the one before are left out.
func naSlider(st *NewAgentState, lw int) []string {
	blank := strings.Repeat(" ", max(lw, 0))
	opts := st.selection().effortOptions()
	n := len(opts)
	if n == 0 {
		return []string{blank, blank, blank}
	}
	c := min(max(st.EffortIdx, 0), n-1)
	step := max((lw-8)/max(n-1, 1), 2)
	var dots, names strings.Builder
	used, nameEnd := 0, 0
	for i, o := range opts {
		x := 4 + i*step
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
		name := protocol.FlattenDisplayText(o)
		nw := ansi.StringWidth(name)
		need := 0 // a space after the name before it
		if nameEnd > 0 {
			need = 1
		}
		if nx := x - nw/2; nx >= nameEnd+need && nx+nw <= lw {
			ns := styleDim
			if i == c {
				ns = styleAccent.Bold(true)
			}
			names.WriteString(strings.Repeat(" ", nx-nameEnd) + ns.Render(name))
			nameEnd = nx + nw
		}
	}
	dots.WriteString(strings.Repeat(" ", max(lw-used, 0)))
	names.WriteString(strings.Repeat(" ", max(lw-nameEnd, 0)))
	return []string{dots.String(), blank, names.String()}
}
