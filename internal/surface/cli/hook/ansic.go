package hook

import (
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// sglText is a single-quoted part's value, with the escapes of ANSI-C
// quoting ($'...') decoded, so $'\x72ex' reads as rex.
func sglText(q *syntax.SglQuoted) string {
	if q.Dollar {
		return ansiC(q.Value)
	}
	return q.Value
}

// ansiC decodes the backslash escapes of a $'...' string the way bash
// does: \a \b \e \E \f \n \r \t \v \\ \' \" \?, \NNN octal, \xHH, \uHHHH
// and \UHHHHHHHH. Any other escape stays as written, \cX included: bash
// versions disagree on it, so CheckBash asks on it instead (ctrlEscape).
// The value ends at a decoded NUL, as in bash, since a C string ends there.
func ansiC(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	// digits reads up to max digits in base from s[from:] and returns
	// their value and count.
	digits := func(from, max int, base rune) (rune, int) {
		var n rune
		k := 0
		for ; k < max && from+k < len(s); k++ {
			d := digitVal(s[from+k])
			if d < 0 || d >= base {
				break
			}
			n = n*base + d
		}
		return n, k
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch c := s[i]; c {
		case 'a':
			b.WriteByte('\a')
		case 'b':
			b.WriteByte('\b')
		case 'e', 'E':
			b.WriteByte(0x1b)
		case 'f':
			b.WriteByte('\f')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'v':
			b.WriteByte('\v')
		case '\\', '\'', '"', '?':
			b.WriteByte(c)
		case '0', '1', '2', '3', '4', '5', '6', '7':
			n, k := digits(i, 3, 8)
			b.WriteByte(byte(n)) //nolint:gosec // bash keeps the low 8 bits (\777)
			i += k - 1
		case 'x', 'u', 'U':
			width := map[byte]int{'x': 2, 'u': 4, 'U': 8}[c]
			n, k := digits(i+1, width, 16)
			switch {
			case k == 0:
				b.WriteByte('\\')
				b.WriteByte(c)
			case c == 'x':
				b.WriteByte(byte(n)) //nolint:gosec // two hex digits fit a byte
			default:
				b.WriteRune(n)
			}
			i += k
		default:
			b.WriteByte('\\')
			b.WriteByte(c)
		}
	}
	out := b.String()
	if i := strings.IndexByte(out, 0); i >= 0 {
		out = out[:i]
	}
	return out
}

// ctrlEscape reports whether a $'...' value holds a \cX escape. bash 3.2
// and 5.3 decode \c\\, \c? and a trailing \c differently, and \c@ ends
// the word, so the guard cannot know what such a word runs.
func ctrlEscape(s string) bool {
	for i := 0; i+1 < len(s); i++ {
		if s[i] == '\\' {
			if s[i+1] == 'c' {
				return true
			}
			i++
		}
	}
	return false
}

// digitVal is a hex digit's value, or -1.
func digitVal(c byte) rune {
	switch {
	case c >= '0' && c <= '9':
		return rune(c - '0')
	case c >= 'a' && c <= 'f':
		return rune(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return rune(c-'A') + 10
	}
	return -1
}
