package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/require"
)

func TestNATrack(t *testing.T) {
	m := naOpen(t, naModel(t))
	st := m.NewAgent
	m = naAt(m, naStepEffort)
	require.False(t, naSkipped(m, st, naStepEffort), "the default model has efforts")

	t.Run("120 columns: every name over a 96-column bar", func(t *testing.T) {
		lines := naTrack(m, st, 120)
		require.Len(t, lines, 2)
		for _, l := range lines {
			require.Equal(t, 120, ansi.StringWidth(l))
		}
		bar := ansi.Strip(lines[1])
		want := strings.Repeat(" ", 12) + strings.Repeat("━", 3*12) + strings.Repeat("─", 5*12) + strings.Repeat(" ", 12)
		require.Equal(t, want, bar)
		names := ansi.Strip(lines[0])
		for _, n := range naStepNames {
			require.Contains(t, names, n)
		}
		// effort, the third column (12+24..12+36), is centered in it.
		require.Equal(t, 12+24+(12-len("effort"))/2, strings.Index(names, "effort"))
	})

	t.Run("50 columns: only the current name", func(t *testing.T) {
		lines := naTrack(m, st, 50)
		require.Len(t, lines, 2)
		for _, l := range lines {
			require.Equal(t, 50, ansi.StringWidth(l))
		}
		require.Equal(t, "effort", strings.TrimSpace(ansi.Strip(lines[0])))
		_, colW := naTrackX(50)
		bar := strings.TrimSpace(ansi.Strip(lines[1]))
		require.Equal(t, strings.Repeat("━", 3*colW)+strings.Repeat("─", 5*colW), bar, "the bar is drawn in full")
	})

	t.Run("styles: current accent bold, done dim, later and skipped muted", func(t *testing.T) {
		prev := lipgloss.ColorProfile()
		lipgloss.SetColorProfile(termenv.ANSI256)
		t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
		line := naTrack(m, st, 120)[0]
		require.Contains(t, line, naTrackStyle(m, st, naStepEffort).Render("effort"))
		require.Contains(t, line, styleDim.Render("agent"))
		require.Contains(t, line, styleMuted.Render("review"))
		require.Equal(t, styleAccent.Bold(true).Render("x"), naTrackStyle(m, st, naStepEffort).Render("x"))
	})

	t.Run("a skipped step is muted, not dim", func(t *testing.T) {
		prev := lipgloss.ColorProfile()
		lipgloss.SetColorProfile(termenv.ANSI256)
		t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
		m := naSkillLibModel(t)
		m.DaemonTools = naPlainModelTools(t)
		m = naAt(naOpen(t, m), naStepModel)
		m = navPress(m, "g", "g")
		st := m.NewAgent
		require.True(t, naSkipped(m, st, naStepEffort))
		m = naAt(m, naStepTask)
		line := naTrack(m, st, 120)[0]
		require.Contains(t, line, styleMuted.Render("effort"))
		require.NotContains(t, line, styleDim.Render("effort"))
		require.Contains(t, line, styleDim.Render("model"), "a done step is dim")
	})
}

// The bar sits on the first row under the header rule, three blank rows
// under it on a tall page and one on a short one; the header has no step
// count, only "starting…" while launching.
func TestNATrackLayout(t *testing.T) {
	for _, sz := range []goldenSize{{120, 40}, {80, 24}} {
		m := naAt(naOpen(t, naModel(t)), naStepModel)
		m.Width, m.Height = sz.w, sz.h
		lines := strings.Split(ansi.Strip(m.View()), "\n")
		require.Len(t, lines, sz.h)
		require.NotContains(t, lines[1], "step", "%dx%d: no step count", sz.w, sz.h)
		track := naTrack(m, m.NewAgent, sz.w)
		require.Equal(t, ansi.Strip(track[0]), lines[3], "%dx%d: names under the rule", sz.w, sz.h)
		require.Equal(t, ansi.Strip(track[1]), lines[4], "%dx%d: then the bar", sz.w, sz.h)
		gap := naGapBar(sz.h)
		for i := range gap {
			require.Empty(t, strings.TrimSpace(lines[5+i]), "%dx%d: blank row %d under the bar", sz.w, sz.h, i)
		}
		require.NotEmpty(t, strings.TrimSpace(lines[5+gap]), "%dx%d: the step starts after the gap", sz.w, sz.h)
	}
	m := naOpen(t, naModel(t))
	m.NewAgent.Launching = true
	head := strings.Split(ansi.Strip(m.View()), "\n")[1]
	require.True(t, strings.HasSuffix(strings.TrimRight(head, " "), "starting…"), "%q", head)
}
