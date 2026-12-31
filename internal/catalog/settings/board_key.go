package settings

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// normalizeBoardKey is the Normalize func of the board mode keys
// (board_insert_key, board_normal_key, board_spawn_key). A value is one key
// as Bubble Tea names it: a single printable character ("i", "K", ";") or a
// lowercase name ("esc", "tab", "f2", "ctrl+g"). Whether the key clashes
// with another board key is checked by the TUI, which owns the key table.
func normalizeBoardKey(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", errors.New("must be one key, e.g. i, esc or ctrl+g")
	}
	if utf8.RuneCountInString(v) == 1 {
		r, _ := utf8.DecodeRuneInString(v)
		if !unicode.IsPrint(r) || unicode.IsSpace(r) {
			return "", fmt.Errorf("%U is not a printable key", r)
		}
		return v, nil
	}
	if len(v) > 16 {
		return "", errors.New("key name is too long")
	}
	for _, r := range v {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '+' {
			return "", fmt.Errorf("%q is not a key name: use one character or a lowercase name like esc, f2, ctrl+g", v)
		}
	}
	return v, nil
}
