package summarizer

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// minScreenFields is the fewest whitespace-separated words a screen needs
// before it is worth a model call. With less, a small model fills the gap
// with invented work.
const minScreenFields = 3

// enoughText reports whether text has enough words to summarize.
func enoughText(text string) bool { return len(strings.Fields(text)) >= minScreenFields }

var numberRe = regexp.MustCompile(`\d+`)

// grounded reports whether every specific token of line (a number, a path, a
// file name, an identifier or a capitalized name) appears in the input the
// summary was built from. A line that names something the screen and task do
// not show was invented by the model and must not reach the board.
func grounded(line string, in Input) bool {
	src := in.Text + "\n" + in.Task
	lower := strings.ToLower(src)
	nums := map[string]bool{}
	for _, n := range numberRe.FindAllString(src, -1) {
		nums[strings.TrimLeft(n, "0")] = true
	}
	clauseStart := true
	for _, f := range strings.Fields(line) {
		tok := strings.Trim(f, "\"'`()[]{},;:!?.—–…")
		start := clauseStart
		last, _ := utf8.DecodeLastRuneInString(f)
		clauseStart = strings.ContainsRune(":;.—–", last)
		if tok == "" {
			continue
		}
		if isDigits(tok) {
			if !nums[strings.TrimLeft(tok, "0")] {
				return false
			}
			continue
		}
		if specific(tok, start) && !strings.Contains(lower, strings.ToLower(tok)) {
			return false
		}
	}
	return true
}

func isDigits(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// specific reports whether tok names something concrete: it holds a digit,
// a path or file separator, an underscore or a placeholder bracket, an
// upper-case letter past its first (listsJobs, PR), or it is capitalized
// where a clause does not start (Stripe).
func specific(tok string, clauseStart bool) bool {
	if strings.ContainsAny(tok, "0123456789/._<>") {
		return true
	}
	_, size := utf8.DecodeRuneInString(tok)
	if strings.ContainsFunc(tok[size:], unicode.IsUpper) {
		return true
	}
	return !clauseStart && strings.ContainsFunc(tok[:size], unicode.IsUpper)
}

// screenMarks are the bullets and gutters agent TUIs put before a line.
const screenMarks = " \t⏺⎿●•◦✻✽✶✳✢└├│❯›>*-·"

// lastLine is what is stored instead of an ungrounded reply: the newest line
// of screen with words in it. A session waiting for the user prefers its
// newest question, because the last line is often a menu option.
func lastLine(screen string, waiting bool) string {
	lines := strings.Split(screen, "\n")
	slices.Reverse(lines)
	last := ""
	for _, l := range lines {
		l = strings.TrimLeft(strings.TrimSpace(l), screenMarks)
		if letterCount(l) < 3 {
			continue
		}
		if !waiting || strings.HasSuffix(l, "?") {
			return l
		}
		if last == "" {
			last = l
		}
	}
	return last
}
