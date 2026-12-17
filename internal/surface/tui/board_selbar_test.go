package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/catalog/theme"
)

// A theme that sets sel_bar draws the selected row as one bar: full width,
// one color pair, same text. Every other line, and every line of a theme
// without sel_bar, is untouched.
func TestSelBar_SelectedRowIsOneFullWidthBar(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(prev)
	base := livePalette
	defer applyPalette(base)

	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	const width = 120
	m := layoutModel(now, width, layoutSessions(now)...)
	m.SelectedID = m.Sessions[0].ID

	plainPalette, _ := theme.Get(theme.DefaultName)
	applyPalette(plainPalette)
	require.False(t, selBarOn, "no shipped theme turns the bar on")
	off := strings.Split(renderBoard(m, width, 0), "\n")

	barPalette := plainPalette
	barPalette.SelBar, barPalette.SelBarFg = "#FFB81C", "#000000"
	applyPalette(barPalette)
	on := strings.Split(renderBoard(m, width, 0), "\n")

	require.Len(t, on, len(off))
	open := strings.TrimSuffix(styleSelBar.Render("x"), "x\x1b[0m")
	require.NotEmpty(t, open)
	bars := 0
	for i := range on {
		if on[i] == off[i] {
			continue
		}
		bars++
		require.True(t, strings.HasPrefix(on[i], open), "the bar starts at column 0: %q", on[i])
		require.Equal(t, 1, strings.Count(on[i][len(open):], "\x1b["), "one reset, no other color: %q", on[i])
		require.Equal(t, width, ansi.StringWidth(on[i]), "the bar spans the board")
		require.Equal(t, strings.TrimRight(ansi.Strip(off[i]), " "), strings.TrimRight(ansi.Strip(on[i]), " "), "same text")
	}
	require.Equal(t, 1, bars, "only the selected row changes")
}

func TestSelBar_ThemeTokens(t *testing.T) {
	p, warns, err := theme.Parse("mine", []byte("colors:\n  sel_bar: \"#FFB81C\"\n  sel_bar_fg: \"#000\"\n"))
	require.NoError(t, err)
	require.Empty(t, warns)
	require.Equal(t, "#FFB81C", p.SelBar)
	require.Equal(t, "#000000", p.SelBarFg)

	_, warns, err = theme.Parse("mine", []byte("colors:\n  sel_bar: \"#FFB81C\"\n  sel_bar_fg: \"#F0C05A\"\n"))
	require.NoError(t, err)
	require.Len(t, warns, 1)
	require.Contains(t, warns[0], "sel_bar_fg")

	for name, b := range theme.Builtin {
		require.Empty(t, b.SelBar, "%s keeps the marker-only selection", name)
	}
}
