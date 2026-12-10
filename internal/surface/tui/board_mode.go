package tui

import (
	"log/slog"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/tristanbietsch/rex/internal/runtime/paths"
)

// The board has two modes, vim style. INSERT is the full board. NORMAL is
// locked: keys that move, filter, search, show help or open the command bar
// work; keys that attach to, kill, mark, delete, rename, spawn or pause a
// session do nothing until board_insert_key (i). board_normal_key (esc)
// locks it again. The mode is read only while Focus is FocusBoard, so it
// survives pages, overlays, the λ prompt and the attach popup.
//
// Model.boardNormal is false for INSERT, so a Model built without the boot
// hand-off (tests) is the board as it always was; handOffToBoard applies
// board_start_mode.

// Defaults of the board mode settings, used when one is unset or refused.
const (
	defaultInsertKey   = "i"
	defaultNormalKey   = "esc"
	defaultSpawnKey    = "k"
	defaultSpawnHoldMs = 500
)

// Hold detection. Terminals send no key release, so a held key is its
// auto-repeat stream: the OS waits its repeat delay (about 225-660 ms) and
// then repeats every 30-90 ms. A tap is a single key, and fast taps come
// 125 ms or more apart.
const (
	// holdFirstGapMax is the longest wait for the first repeat after the
	// first press.
	holdFirstGapMax = 800 * time.Millisecond
	// holdRepeatGapMax is the longest gap between two later repeats; a
	// longer one is a new tap.
	holdRepeatGapMax = 120 * time.Millisecond
	// holdDrainGap: after the prompt opens, repeats still in flight are
	// dropped until the key has been quiet this long.
	holdDrainGap = 150 * time.Millisecond
	// holdMinEvents is the fewest key events a hold needs, so two taps on a
	// slow-repeat OS never fire it.
	holdMinEvents = 3
)

// holdState follows one stream of spawn-key events.
type holdState struct {
	start, last time.Time
	count       int    // events in this stream; 0 = no stream
	prevSel     string // selection before the stream's first press
	drainUntil  time.Time
}

// modeKeys are the board mode keys in effect.
type modeKeys struct {
	insert, normal, spawn string
	holdMs                int
}

// spawnLabel is how the help line and prompt name the quick spawn key.
func (k modeKeys) spawnLabel() string {
	if k.holdMs > 0 {
		return "hold " + k.spawn
	}
	return k.spawn
}

// normalAllowed are the board keys NORMAL mode lets through: moving,
// jumping, views, filters, search, help, settings, the loops list, the
// command bar, quit and the z (hide/show section) chord.
var normalAllowed = map[string]bool{
	"j": true, "down": true, "k": true, "up": true, "g": true, "G": true,
	"tab": true, "1": true, "2": true, "3": true, "4": true,
	"v": true, "t": true, "/": true, "?": true, "S": true, "L": true,
	":": true, "ctrl+c": true, "z": true, "esc": true,
}

// tapSafeKeys are bound board keys a held spawn key may share: their tap
// is one harmless step, undone when the hold fires.
var tapSafeKeys = map[string]bool{"j": true, "k": true}

// reservedBoardKeys is every key a board binding or chord uses.
func reservedBoardKeys() map[string]bool {
	r := map[string]bool{"ctrl+c": true}
	for _, b := range bindings {
		if b.Ctx&ctxBoard == 0 || len(b.Press) == 0 {
			continue
		}
		if _, chord := boardChords[b.Press[0]]; chord && len(b.Press) == 2 {
			r[b.Press[0]] = true
			continue
		}
		for _, p := range b.Press {
			r[p] = true
		}
	}
	return r
}

// boardKeysOf reads the mode keys from the settings. A key that clashes
// with another board key (or with another mode key) is refused: its
// default is used and problem says why.
func boardKeysOf(m Model) (keys modeKeys, problem string) {
	keys = modeKeys{insert: defaultInsertKey, normal: defaultNormalKey, spawn: defaultSpawnKey, holdMs: defaultSpawnHoldMs}
	if m.Store == nil {
		return keys, ""
	}
	str := func(id string) string { s, _ := m.Store.Get(id).(string); return s }
	if v, ok := m.Store.Get("board_spawn_hold_ms").(int); ok && v >= 0 {
		keys.holdMs = v
	}
	reserved := reservedBoardKeys()
	refuse := func(id, v, why string) {
		if problem == "" {
			problem = id + " " + v + ": " + why + "; using the default"
		}
	}
	if v := str("board_insert_key"); v != "" && v != keys.insert {
		if reserved[v] || v == "esc" {
			refuse("board_insert_key", v, "another board key uses it")
		} else {
			keys.insert = v
		}
	}
	if v := str("board_normal_key"); v != "" && v != keys.normal {
		if reserved[v] || v == keys.insert {
			refuse("board_normal_key", v, "another board key uses it")
		} else {
			keys.normal = v
		}
	}
	if v := str("board_spawn_key"); v != "" {
		switch {
		case v == keys.insert || v == keys.normal:
			refuse("board_spawn_key", v, "a mode key uses it")
		case reserved[v] && (keys.holdMs == 0 || !tapSafeKeys[v]):
			refuse("board_spawn_key", v, "another board key uses it (only j or k may be shared, and only when held)")
			keys.holdMs = defaultSpawnHoldMs
		default:
			keys.spawn = v
		}
	}
	if keys.holdMs == 0 && reserved[keys.spawn] {
		// The spawn key fell back to k while hold_ms is 0: a tap must stay a
		// move, so it is held.
		keys.holdMs = defaultSpawnHoldMs
	}
	return keys, problem
}

// applyStartMode sets the board mode from board_start_mode (the boot
// hand-off).
func applyStartMode(m Model) Model {
	mode := "normal"
	if m.Store != nil {
		if v, ok := m.Store.Get("board_start_mode").(string); ok && v != "" {
			mode = v
		}
	}
	m.boardNormal = mode != "insert"
	return m
}

// boardModeKey runs a board key through the mode layer before the board's
// own handling: the spawn-key hold, the mode keys and NORMAL's lock. done
// says the key was used up; otherwise k (a held key's first press trimmed
// to one rune) goes on to the board.
func boardModeKey(m Model, k tea.KeyMsg) (Model, tea.KeyMsg, tea.Cmd, bool) {
	keys, problem := boardKeysOf(m)
	if problem != "" && m.Err == "" {
		slog.Warn("tui: board key setting refused", "problem", problem)
		m.Err = problem
	}
	if n := spawnCount(k, keys.spawn); n > 0 {
		var done bool
		if m, k, done = spawnKey(m, k, keys, n); done {
			return m, k, nil, true
		}
	} else {
		m.hold.count = 0
	}
	name := k.String()
	if name == keys.normal {
		if m.PendingChord != "" {
			// esc first cancels a half-typed chord.
			m.PendingChord, m.Notice = "", ""
			return m, k, nil, true
		}
		if name == "esc" && m.Search != "" {
			return m, k, nil, false // the board clears the search
		}
		m.boardNormal, m.Notice = true, ""
		return m, k, nil, true
	}
	if name == keys.insert && m.boardNormal {
		m.boardNormal, m.Notice = false, ""
		return m, k, nil, true
	}
	if m.boardNormal && !normalLets(m, name) {
		m.PendingChord = ""
		m.Notice = "NORMAL: " + keys.insert + " to insert"
		return m, k, nil, true
	}
	return m, k, nil, false
}

// normalLets reports whether NORMAL mode passes name to the board. With a z
// chord armed its second key (h, 0-9) passes too.
func normalLets(m Model, name string) bool {
	if normalAllowed[name] {
		return true
	}
	return m.PendingChord == "z" && (name == "h" || (len(name) == 1 && name[0] >= '0' && name[0] <= '9'))
}

// spawnCount is how many presses of the spawn key k carries: Bubble Tea
// delivers repeats that pile up in one read as one rune run ("kkk"). A
// paste or an Alt key is never the spawn key.
func spawnCount(k tea.KeyMsg, key string) int {
	if k.Paste || k.Alt {
		return 0
	}
	if k.Type == tea.KeyRunes && utf8.RuneCountInString(key) == 1 {
		r, _ := utf8.DecodeRuneInString(key)
		for _, x := range k.Runes {
			if x != r {
				return 0
			}
		}
		return len(k.Runes)
	}
	if k.String() == key {
		return 1
	}
	return 0
}

// spawnKey follows the spawn key's event stream (see holdState). The first
// two events are taps and go on to the board (k moves up). Later events
// within holdRepeatGapMax are repeats and are swallowed; once the stream
// has holdMinEvents events and lasted holdMs, the selection goes back to
// where the stream started and the λ prompt opens. With holdMs 0 a press
// opens the prompt at once.
func spawnKey(m Model, k tea.KeyMsg, keys modeKeys, n int) (Model, tea.KeyMsg, bool) {
	if keys.holdMs == 0 {
		return openQuickPrompt(m), k, true
	}
	now := m.now()
	if now.Before(m.hold.drainUntil) {
		m.hold.drainUntil = now.Add(holdDrainGap)
		return m, k, true
	}
	gap := now.Sub(m.hold.last)
	m.hold.last = now
	switch {
	case m.hold.count == 0 || (m.hold.count == 1 && gap > holdFirstGapMax) || (m.hold.count >= 2 && gap > holdRepeatGapMax):
		m.hold.start, m.hold.prevSel, m.hold.count = now, m.SelectedID, n
	case m.hold.count == 1:
		m.hold.count += n // a second tap, or the first repeat: it moves either way
	default:
		m.hold.count += n
		if m.hold.count >= holdMinEvents && now.Sub(m.hold.start) >= time.Duration(keys.holdMs)*time.Millisecond {
			m.SelectedID = m.hold.prevSel
			m = ensureVisible(m)
			m.hold = holdState{drainUntil: now.Add(holdDrainGap)}
			slog.Debug("tui: spawn key held — quick-spawn prompt")
			return openQuickPrompt(m), k, true
		}
		return m, k, true // a repeat: no move
	}
	if k.Type == tea.KeyRunes && len(k.Runes) > 1 {
		k.Runes = k.Runes[:1] // one step per tap, however many runes piled up
	}
	return m, k, false
}

// openQuickPrompt focuses the λ prompt (quick spawn).
func openQuickPrompt(m Model) Model {
	m.Focus = FocusPrompt
	m.PendingChord = ""
	m.Err = ""
	return m
}

// boardModesNoticeFile marks that the board-modes notice was shown once.
func boardModesNoticeFile() (string, error) {
	dir, err := paths.DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "board-modes-seen"), nil
}

// boardModesNotice is the first-run notice: the board starts locked, and
// quick spawn moved off i.
func boardModesNotice(keys modeKeys) string {
	return "board modes: NORMAL is locked, " + keys.insert + " unlocks (INSERT), " + keys.normal + " locks again; quick spawn is now " + keys.spawnLabel()
}

// firstRunModesNotice sets the one-time board-modes notice, once per
// install (marker under the data dir). A marker that cannot be written
// shows the notice again next start, which is harmless.
func firstRunModesNotice(m Model) Model {
	path, err := boardModesNoticeFile()
	if err != nil {
		return m
	}
	if _, err := os.Stat(path); err == nil {
		return m
	}
	keys, _ := boardKeysOf(m)
	m.Notice = boardModesNotice(keys)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err == nil {
		_ = os.WriteFile(path, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600)
	}
	return m
}
