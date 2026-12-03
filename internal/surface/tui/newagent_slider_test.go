package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/catalog/registry"
)

// naSliderAt is naSlider for a model with the given effort levels, the
// cursor on level c, on a page w columns wide.
func naSliderAt(opts []string, c, w int) []string {
	st := &NewAgentState{
		Tools:     []registry.Tool{{Models: []registry.Model{{Effort: &registry.Effort{Options: opts}}}}},
		EffortIdx: c,
	}
	return naSlider(st, naListWidth(w))
}

func TestNASliderNamesPicked(t *testing.T) {
	five := []string{"low", "medium", "high", "xhigh", "max"}
	seven := []string{"minimal", "low", "medium", "high", "xhigh", "max", "ultra"}
	for _, tc := range []struct {
		opts []string
		w    int
		cs   []int
	}{
		{five, 40, []int{0, 1, 2, 3, 4}},
		{seven, 50, []int{1, 3}},
		{seven, 20, []int{0, 1, 2, 3, 4, 5, 6}},
		{five, 13, []int{0, 1, 2, 3, 4}}, // lw 1: the dots do not fit
	} {
		lw := naListWidth(tc.w)
		for _, c := range tc.cs {
			lines := naSliderAt(tc.opts, c, tc.w)
			for _, l := range lines {
				require.Equal(t, lw, ansi.StringWidth(l), "w=%d c=%d %q", tc.w, c, ansi.Strip(l))
			}
			names := ansi.Strip(lines[2])
			if len(tc.opts[c]) <= lw {
				require.Regexp(t, `(^| )`+tc.opts[c]+`( |$)`, names, "w=%d picked %s", tc.w, tc.opts[c])
			}
			require.Contains(t, lines[2], styleAccent.Bold(true).Render(ansi.Truncate(tc.opts[c], lw, "…")), "the picked name is accent and bold")
			require.Contains(t, ansi.Strip(lines[0]), "●", "w=%d c=%d the picked dot shows", tc.w, c)
		}
	}
}

func TestNASliderWideUnchanged(t *testing.T) {
	five := []string{"low", "medium", "high", "xhigh", "max"}
	want := []string{
		"    ●━━━━━━━━━━━━━○━━━━━━━━━━━━━○━━━━━━━━━━━━━○━━━━━━━━━━━━━○   ",
		"                                                                ",
		"   low         medium         high          xhigh          max  ",
	}
	got := naSliderAt(five, 0, 120)
	for i := range want {
		require.Equal(t, want[i], ansi.Strip(got[i]))
	}
	require.Equal(t, strings.Join(want[2:], ""), ansi.Strip(naSliderAt(five, 3, 120)[2]))
}
