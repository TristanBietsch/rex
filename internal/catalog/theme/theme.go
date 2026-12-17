// Package theme holds the semantic color palettes shared by the TUI and the
// CLI.
//
// A Palette names a color by meaning (text, state, feedback) rather than by
// widget. Values are strings so they work with lipgloss.Color unchanged:
// "#RRGGBB", an ANSI index "0"-"255", or "" for the terminal default.
package theme

import (
	"slices"
	"sort"
)

// Palette is one named color scheme.
type Palette struct {
	Name string
	Dark bool
	// Bg is the assumed terminal background. It is never painted; it exists
	// for caret and contrast decisions. Bg, Fg and BgSel are empty in a
	// scheme that leaves them to the terminal ("ansi").
	Bg, Fg, FgDim, FgMuted string
	BgSel, Border          string
	// SelBar draws the selected board row as one full-width bar of this
	// color, with SelBarFg as its text (empty: the terminal's own). An empty
	// SelBar, as in every shipped theme, keeps the marker-only selection.
	SelBar, SelBarFg string
	BorderFocus      string
	// Accent marks the prompt arrow, the focused input and command names in
	// help. The logo takes Fg.
	Accent string
	// Per-state colors, matching the TUI legend.
	Working, Queued, Needs, Done, Failed, Crashed string
	// Feedback colors; they default to the state color of the same meaning.
	Warn, Danger, Success, Info string
	Fleet                       []string
	// Cyber paints the sh wait label and the spend $ on board rows: Pantone
	// Cyber Yellow (14-0760), darkened where the background is light.
	Cyber string
	// SelReverse draws the selection in reverse video instead of BgSel.
	SelReverse bool
	// Faint draws FgDim, FgMuted and Border faint (SGR 2) on the terminal
	// default color: for a scheme that has no color of its own for them.
	Faint bool
	// Glyphs overrides the state markers; empty fields keep the built-in
	// ones. Only user theme files set it.
	Glyphs Glyphs
}

// DefaultName is the palette used when a name is unknown or unset.
const DefaultName = "default"

// Builtin maps scheme names to palettes. Treat it as read-only; use Get for a
// copy that is safe to modify.
var Builtin = map[string]Palette{
	"default":       modern,
	"classic":       classic,
	"noir":          noir,
	"paper":         paper,
	"high-contrast": highContrast,
	"ansi":          ansi,
}

// Names returns every scheme rex ships, the Go built-ins and the bundled
// themes, in sorted order.
func Names() []string {
	names := make([]string, 0, len(Builtin)+len(Bundled))
	for n := range Builtin {
		names = append(names, n)
	}
	for n := range Bundled {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// builtinNames returns only the Go built-in names, sorted: the themes a file
// may extend.
func builtinNames() []string {
	names := make([]string, 0, len(Builtin))
	for n := range Builtin {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Get returns a copy of the named palette: a Go built-in, else a bundled
// theme. An unknown name returns the default palette and false. AutoName
// returns the default palette and true.
func Get(name string) (Palette, bool) {
	p, ok := Builtin[name]
	if !ok {
		p, ok = Bundled[name]
	}
	if !ok {
		p = Builtin[DefaultName]
		ok = name == AutoName // auto without a terminal to ask: the dark default
	}
	p.Fleet = slices.Clone(p.Fleet)
	return p, ok
}
