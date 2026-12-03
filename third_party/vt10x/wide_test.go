package vt10x

import "testing"

// testWidth is 2 for the runes the tests use as wide, else 1.
func testWidth(r rune) int {
	if r == '😀' || r == '中' {
		return 2
	}
	return 1
}

// wideTerm is a cols×rows terminal that knows the wide test runes.
func wideTerm(cols, rows int) Terminal {
	return New(WithSize(cols, rows), WithRuneWidth(testWidth))
}

// A wide rune takes its cell and a dummy after it, and the cursor moves two
// columns, so text after it lands where the app put it.
func TestWideRuneTakesTwoCells(t *testing.T) {
	term := wideTerm(10, 2)
	writeTerm(t, term, "😀 x")
	if g := term.Cell(0, 0); g.Char != '😀' || g.Mode&AttrWide == 0 {
		t.Fatalf("cell 0 = %q mode %b, want the wide rune", g.Char, g.Mode)
	}
	if g := term.Cell(1, 0); g.Char != 0 || g.Mode&AttrWideDummy == 0 {
		t.Fatalf("cell 1 = %q mode %b, want the dummy", g.Char, g.Mode)
	}
	if c := term.Cell(2, 0).Char; c != ' ' {
		t.Fatalf("cell 2 = %q, want the space", c)
	}
	if c := term.Cell(3, 0).Char; c != 'x' {
		t.Fatalf("cell 3 = %q, want x", c)
	}
	if cur := term.Cursor(); cur.X != 4 {
		t.Fatalf("cursor x = %d, want 4", cur.X)
	}
}

// Without WithRuneWidth every rune takes one cell, as before.
func TestNoRuneWidthOneCellPerRune(t *testing.T) {
	term := New(WithSize(10, 2))
	writeTerm(t, term, "😀x")
	if c := term.Cell(1, 0).Char; c != 'x' {
		t.Fatalf("cell 1 = %q, want x", c)
	}
}

// A wide rune with one column left wraps first and marks the wrap.
func TestWideRuneWrapsAtTheEdge(t *testing.T) {
	term := wideTerm(4, 2)
	writeTerm(t, term, "abc中")
	if g := term.Cell(3, 0); g.Mode&AttrWrap == 0 {
		t.Fatalf("cell 3 mode %b, want the wrap mark", g.Mode)
	}
	if c := term.Cell(0, 1).Char; c != '中' {
		t.Fatalf("row 1 starts with %q, want 中", c)
	}
	if cur := term.Cursor(); cur.X != 2 || cur.Y != 1 {
		t.Fatalf("cursor = %d,%d, want 2,1", cur.X, cur.Y)
	}
}

// Overwriting either half of a wide rune blanks the other half.
func TestOverwriteHalfOfWideRune(t *testing.T) {
	term := wideTerm(6, 1)
	writeTerm(t, term, "中\x1b[1Gx")
	if g := term.Cell(1, 0); g.Char != ' ' || g.Mode&AttrWideDummy != 0 {
		t.Fatalf("left half overwritten: cell 1 = %q mode %b, want a plain space", g.Char, g.Mode)
	}
	term = wideTerm(6, 1)
	writeTerm(t, term, "中\x1b[2Gx")
	if g := term.Cell(0, 0); g.Char != ' ' || g.Mode&AttrWide != 0 {
		t.Fatalf("right half overwritten: cell 0 = %q mode %b, want a plain space", g.Char, g.Mode)
	}
}

// String leaves the dummy out, so it reads as the screen shows.
func TestStringSkipsWideDummy(t *testing.T) {
	term := wideTerm(3, 1)
	writeTerm(t, term, "中x")
	if got := term.String(); got != "中x\n" {
		t.Fatalf("String = %q, want %q", got, "中x\n")
	}
}

// An erase or a resize that takes one half of a wide rune blanks the other,
// as a terminal erases the whole rune.
func TestWideRuneSplitHalfIsBlanked(t *testing.T) {
	term := wideTerm(4, 1)
	writeTerm(t, term, "ab中\x1b[3G\x1b[1K") // erase to the rune's left half
	if g := term.Cell(3, 0); g.Char != ' ' || g.Mode&AttrWideDummy != 0 {
		t.Fatalf("erase: cell 3 = %q mode %b, want a plain space", g.Char, g.Mode)
	}
	term = wideTerm(4, 1)
	writeTerm(t, term, "ab中")
	term.Resize(3, 1) // cuts the dummy off
	if g := term.Cell(2, 0); g.Char != ' ' || g.Mode&AttrWide != 0 {
		t.Fatalf("resize: cell 2 = %q mode %b, want a plain space", g.Char, g.Mode)
	}
}
