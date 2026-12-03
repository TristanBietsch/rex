package vt10x

import (
	"bufio"
	"fmt"
	"io"
	"io/ioutil"
)

// Terminal represents the virtual terminal emulator.
type Terminal interface {
	// View displays the virtual terminal.
	View

	// Write parses input and writes terminal changes to state.
	io.Writer

	// Parse blocks on read on pty or io.Reader, then parses sequences until
	// buffer empties. State is locked as soon as first rune is read, and unlocked
	// when buffer is empty.
	Parse(bf *bufio.Reader) error
}

// View represents the view of the virtual terminal emulator.
type View interface {
	// String dumps the virtual terminal contents.
	fmt.Stringer

	// Size returns the size of the virtual terminal.
	Size() (cols, rows int)

	// Resize changes the size of the virtual terminal.
	Resize(cols, rows int)

	// Mode returns the current terminal mode.//
	Mode() ModeFlag

	// Title represents the title of the console window.
	Title() string

	// Cell returns the glyph containing the character code, foreground color, and
	// background color at position (x, y) relative to the top left of the terminal.
	Cell(x, y int) Glyph

	// InactiveCell is Cell for the screen buffer not on display (the primary
	// screen while the alternate screen is active). (rex fork addition.)
	InactiveCell(x, y int) Glyph

	// Cursor returns the current position of the cursor.
	Cursor() Cursor

	// SavedCursor returns the cursor DECRC would restore. (rex fork addition.)
	SavedCursor() Cursor

	// ScrollRegion returns the 0-based top and bottom scroll margins.
	// (rex fork addition.)
	ScrollRegion() (top, bottom int)

	// PartialRune returns the start of a UTF-8 rune the last Write ended
	// in, which the next Write completes. (rex fork addition.)
	PartialRune() []byte

	// CursorVisible returns the visible state of the cursor.
	CursorVisible() bool

	// Lock locks the state object's mutex.
	Lock()

	// Unlock resets change flags and unlocks the state object's mutex.
	Unlock()
}

type TerminalOption func(*TerminalInfo)

type TerminalInfo struct {
	w          io.Writer
	cols, rows int
	scrollback func(line []Glyph)
	runeWidth  func(rune) int
}

func WithWriter(w io.Writer) TerminalOption {
	return func(info *TerminalInfo) {
		info.w = w
	}
}

func WithSize(cols, rows int) TerminalOption {
	return func(info *TerminalInfo) {
		info.cols = cols
		info.rows = rows
	}
}

// WithScrollback registers fn to receive each primary-screen line just
// before it is lost off the top: lines scrolled out by a scroll whose region
// starts at the top row (newline/IND at the bottom margin, SU), and rows
// dropped by a resize that shrinks the screen above the cursor. The
// alternate screen and scroll regions that start below the top row never
// feed it. fn gets its own copy with trailing default blanks trimmed. It runs
// with the terminal's lock held, so it must not call back into the terminal.
// (rex fork addition.)
func WithScrollback(fn func(line []Glyph)) TerminalOption {
	return func(info *TerminalInfo) {
		info.scrollback = fn
	}
}

// WithRuneWidth sets how many columns a rune takes. A rune fn gives 2 takes
// two cells (AttrWide, then AttrWideDummy) and advances the cursor by two,
// as on a real terminal; any other width takes one cell. Without it every
// rune takes one cell. Pass the width the renderer uses, so both agree.
// (rex fork addition.)
func WithRuneWidth(fn func(rune) int) TerminalOption {
	return func(info *TerminalInfo) {
		info.runeWidth = fn
	}
}

// New returns a new virtual terminal emulator.
func New(opts ...TerminalOption) Terminal {
	info := TerminalInfo{
		w:    ioutil.Discard,
		cols: 80,
		rows: 24,
	}
	for _, opt := range opts {
		opt(&info)
	}
	return newTerminal(info)
}
