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

// naSkippedEffort is the page on step s with the plain model picked, so the
// effort step is skipped.
func naSkippedEffort(t *testing.T, s naStep) Model {
	t.Helper()
	m := naSkillLibModel(t)
	m.DaemonTools = naPlainModelTools(t)
	m = naAt(naOpen(t, m), naStepModel)
	m = navPress(m, "g", "g")
	require.True(t, naSkipped(m, m.NewAgent, naStepEffort))
	return naAt(m, s)
}

// A skipped step does not change the bar: ━ runs through the current
// column whether a skipped step lies before it or after it.
func TestNATrackBarSkipped(t *testing.T) {
	m := naSkippedEffort(t, naStepTask)
	bar := ansi.Strip(naTrack(m, m.NewAgent, 120)[1])
	require.Equal(t, strings.Repeat(" ", 12)+strings.Repeat("━", 5*12)+strings.Repeat("─", 3*12)+strings.Repeat(" ", 12), bar,
		"skipped effort before the task is under ━")

	m = naAt(m, naStepModel)
	bar = ansi.Strip(naTrack(m, m.NewAgent, 120)[1])
	require.Equal(t, strings.Repeat(" ", 12)+strings.Repeat("━", 2*12)+strings.Repeat("─", 6*12)+strings.Repeat(" ", 12), bar,
		"skipped effort after the model is under ─")
}

// A span not divisible by 8: the columns take span/8 each, the leftover is
// split around them, and both rows stay exactly the page wide.
func TestNATrackUnevenSpan(t *testing.T) {
	m := naAt(naOpen(t, naModel(t)), naStepEffort)
	st := m.NewAgent
	x0, colW := naTrackX(61)
	require.Equal(t, 53, naTrackSpan(61))
	require.Equal(t, 6, colW)
	require.Equal(t, (61-53)/2+(53-6*8)/2, x0)
	bar := ansi.Strip(naTrack(m, st, 61)[1])
	require.Equal(t, strings.Repeat(" ", x0)+strings.Repeat("━", 3*colW)+strings.Repeat("─", 5*colW)+strings.Repeat(" ", 61-x0-8*colW), bar)

	for w := 1; w <= 130; w++ {
		span := max(naTrackSpan(w), 0)
		x0, colW := naTrackX(w)
		require.Less(t, span-8*colW, 8, "w=%d: the columns fill the span but for the remainder", w)
		require.GreaterOrEqual(t, x0, (w-span)/2, "w=%d: the columns start inside the span", w)
		require.LessOrEqual(t, x0+8*colW, (w-span)/2+span, "w=%d: the columns end inside the span", w)
		for i, l := range naTrack(m, st, w) {
			require.Equal(t, w, ansi.StringWidth(l), "w=%d row %d", w, i)
		}
		bar := ansi.Strip(naTrack(m, st, w)[1])
		require.Equal(t, 8*colW, strings.Count(bar, "━")+strings.Count(bar, "─"), "w=%d: the bar is every column", w)
	}
}

// Row 1 has every name once a column holds the longest name ("context")
// plus one, 8 columns, a span of 64, a 72-column page; one column less
// and it has the current name alone.
func TestNATrackNamesCutoff(t *testing.T) {
	m := naAt(naOpen(t, naModel(t)), naStepEffort)
	st := m.NewAgent
	_, colW := naTrackX(72)
	require.Equal(t, len("context")+1, colW)
	names := ansi.Strip(naTrack(m, st, 72)[0])
	for _, n := range naStepNames {
		require.Contains(t, names, n, "72 columns")
	}

	_, colW = naTrackX(71)
	require.Equal(t, len("context"), colW)
	require.Equal(t, "effort", strings.TrimSpace(ansi.Strip(naTrack(m, st, 71)[0])), "71 columns")
}

// Under high-contrast and ansi the current, done and later/skipped names
// and the two bar halves each have their own SGR. In ansi dim and muted are
// both faint, so a done name is primary there: a skipped step before the
// current one must not look done.
func TestNATrackThemes(t *testing.T) {
	t.Cleanup(func() { applyTheme("default") })
	m := naSkippedEffort(t, naStepTask)
	st := m.NewAgent
	sgr := func(s string) string { return s[:strings.Index(s, "m")+1] }
	for _, name := range []string{"high-contrast", "ansi"} {
		applyTheme(name)
		withProfile(termenv.TrueColor, func() {
			lines := naTrack(m, st, 120)
			doneSt := styleDim
			if name == "ansi" {
				doneSt = stylePrimary
			}
			cur, done := styleAccent.Bold(true).Render("task"), doneSt.Render("model")
			skipped, later := styleMuted.Render("effort"), styleMuted.Render("review")
			require.Contains(t, lines[0], cur, name)
			require.Contains(t, lines[0], done, "%s: done", name)
			require.Contains(t, lines[0], skipped, "%s: skipped", name)
			require.Contains(t, lines[0], later, "%s: later", name)
			require.NotEqual(t, sgr(cur), sgr(done), "%s: current vs done", name)
			require.NotEqual(t, sgr(cur), sgr(later), "%s: current vs later", name)
			require.NotEqual(t, sgr(done), sgr(skipped), "%s: done vs skipped", name)

			bar, rest := styleAccent.Render(strings.Repeat("━", 5*12)), styleBorderFg.Render(strings.Repeat("─", 3*12))
			require.Contains(t, lines[1], bar+rest, name)
			require.NotEqual(t, sgr(bar), sgr(rest), "%s: bar halves", name)
		})
	}
}

// A completed step after the current one (after H) looks done, so the bar
// shows how far L goes.
func TestNATrackCompletedAhead(t *testing.T) {
	t.Cleanup(func() { applyTheme("default") })
	m := naEnterWalk(t, naOpen(t, naModel(t)), naStepContext, naStepTrust)
	m = naHL(t, m, "H", naStepContext, naStepTask)
	st := m.NewAgent
	for _, name := range []string{"default", "ansi"} {
		applyTheme(name)
		withProfile(termenv.TrueColor, func() {
			done := naTrackStyle(m, st, naStepModel).Render("x")
			require.Equal(t, done, naTrackStyle(m, st, naStepContext).Render("x"), "%s: context is completed", name)
			require.NotEqual(t, done, naTrackStyle(m, st, naStepTrust).Render("x"), "%s: trust is not", name)
		})
	}
}
