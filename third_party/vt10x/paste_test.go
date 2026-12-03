package vt10x

import "testing"

// The rex task editor wraps a paste in ESC[200~ … ESC[201~ only while the
// program asked for it with DECSET 2004, as a real terminal does.
func TestBracketedPasteMode(t *testing.T) {
	term := New(WithSize(4, 2))
	if term.Mode()&ModeBracketedPaste != 0 {
		t.Fatal("bracketed paste is on before the program asked")
	}
	for _, step := range []struct {
		seq  string
		want bool
	}{
		{"\x1b[?2004h", true},
		{"\x1b[?2004l", false},
	} {
		if _, err := term.Write([]byte(step.seq)); err != nil {
			t.Fatal(err)
		}
		if got := term.Mode()&ModeBracketedPaste != 0; got != step.want {
			t.Fatalf("after %q: bracketed paste %v, want %v", step.seq, got, step.want)
		}
	}
}
