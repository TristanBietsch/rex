package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/catalog/settings"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// modeModel is a board of six rows with the last one selected, a settings
// store and a fake clock the test moves (*now).
func modeModel(t *testing.T, normal bool) (Model, *time.Time) {
	t.Helper()
	var ss []protocol.SessionSummary
	for i := range 6 {
		id := fmt.Sprintf("s%d", i)
		ss = append(ss, protocol.SessionSummary{ID: id, Slug: id, State: protocol.StateNeedsInput})
	}
	m := boardModel(ss...)
	m.Store = settings.NewStore()
	m.StorePath = filepath.Join(t.TempDir(), "config.yaml")
	m.retirer = &fakeRetirer{}
	rows := orderedSessions(m)
	m.SelectedID = rows[len(rows)-1].ID
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	m.Clock = func() time.Time { return now }
	m.boardNormal = normal
	return m, &now
}

// keyAt is one key event at a time offset from the test's start.
type keyAt struct {
	k  tea.KeyMsg
	at int // ms
}

func runKeys(m Model, now *time.Time, keys []keyAt) Model {
	start := *now
	for _, e := range keys {
		*now = start.Add(time.Duration(e.at) * time.Millisecond)
		m, _ = updateKey(m, e.k)
	}
	return m
}

func ks(s string, at ...int) []keyAt {
	out := make([]keyAt, 0, len(at))
	for _, a := range at {
		out = append(out, keyAt{key(s), a})
	}
	return out
}

func TestSpawnHoldDetector(t *testing.T) {
	hold := ks("k", 0, 400, 430, 460, 490, 520) // repeat delay 400 ms, then every 30 ms
	cases := []struct {
		name   string
		keys   []keyAt
		focus  Focus
		moved  int // rows up from the start
		prompt string
	}{
		{name: "tap moves up", keys: ks("k", 0), focus: FocusBoard, moved: 1},
		{name: "two quick taps move twice", keys: ks("k", 0, 150), focus: FocusBoard, moved: 2},
		{name: "fast taps stay taps", keys: ks("k", 0, 160, 320, 480, 640), focus: FocusBoard, moved: 5},
		{name: "hold opens the prompt and restores the row", keys: hold, focus: FocusPrompt},
		{name: "repeats short of hold_ms do not fire", keys: ks("k", 0, 400, 430, 460, 490), focus: FocusBoard, moved: 2},
		{name: "repeats in flight are not typed", keys: append(append([]keyAt{}, hold...), ks("k", 550, 580)...), focus: FocusPrompt},
		{name: "after the drain gap k is typed", keys: append(append([]keyAt{}, hold...), ks("k", 550, 800)...), focus: FocusPrompt, prompt: "k"},
		{name: "batched repeats count", keys: []keyAt{{key("k"), 0}, {key("kkkk"), 400}, {key("kk"), 510}}, focus: FocusPrompt},
		{name: "another key ends the stream", keys: append(ks("k", 0, 400, 430), keyAt{key("j"), 450}, keyAt{key("k"), 470}, keyAt{key("k"), 500}, keyAt{key("k"), 520}), focus: FocusBoard, moved: 3},
		{name: "slow repeat never fires", keys: ks("k", 0, 400, 550, 700, 850), focus: FocusBoard, moved: 5},
	}
	for _, c := range cases {
		for _, normal := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/normal=%v", c.name, normal), func(t *testing.T) {
				m, now := modeModel(t, normal)
				start := indexOfSelected(m)
				m = runKeys(m, now, c.keys)
				require.Equal(t, c.focus, m.Focus)
				require.Equal(t, c.moved, start-indexOfSelected(m))
				require.Equal(t, c.prompt, m.PromptText)
				require.Equal(t, normal, m.boardNormal, "the hold never changes the mode")
			})
		}
	}
}

func TestSpawnKeyTapMode(t *testing.T) {
	m, now := modeModel(t, true)
	require.NoError(t, m.Store.Set("board_spawn_hold_ms", 0))
	require.NoError(t, m.Store.Set("board_spawn_key", "s"))
	m = runKeys(m, now, ks("s", 0))
	require.Equal(t, FocusPrompt, m.Focus)
	m, _ = updateKey(m, key("esc"))
	require.Equal(t, FocusBoard, m.Focus)
	require.True(t, m.boardNormal, "esc from the prompt goes back to the mode it came from")
}

func TestBoardModeKeys(t *testing.T) {
	type step struct {
		key    string
		normal bool   // mode after the key
		focus  Focus  // focus after the key
		notice string // substring of Notice ("" = none)
	}
	cases := []struct {
		name   string
		normal bool
		search string
		steps  []step
	}{
		{name: "esc locks, i unlocks", steps: []step{{"esc", true, FocusBoard, ""}, {"i", false, FocusBoard, ""}}},
		{name: "i in INSERT does nothing", steps: []step{{"i", false, FocusBoard, ""}}},
		{name: "esc in NORMAL stays", normal: true, steps: []step{{"esc", true, FocusBoard, ""}}},
		{name: "esc clears a search first", search: "foo", steps: []step{{"esc", false, FocusBoard, ""}, {"esc", true, FocusBoard, ""}}},
		{name: "esc cancels a chord first", steps: []step{{"d", false, FocusBoard, ""}, {"esc", false, FocusBoard, ""}, {"esc", true, FocusBoard, ""}}},
		{name: "NORMAL blocks enter", normal: true, steps: []step{{"enter", true, FocusBoard, "NORMAL: i to insert"}}},
		{name: "NORMAL blocks C", normal: true, steps: []step{{"C", true, FocusBoard, "NORMAL"}}},
		{name: "NORMAL blocks r", normal: true, steps: []step{{"r", true, FocusBoard, "NORMAL"}}},
		{name: "NORMAL blocks n", normal: true, steps: []step{{"n", true, FocusBoard, "NORMAL"}}},
		{name: "NORMAL blocks p", normal: true, steps: []step{{"p", true, FocusBoard, "NORMAL"}}},
		{name: "NORMAL blocks x", normal: true, steps: []step{{"x", true, FocusBoard, "NORMAL"}}},
		{name: "NORMAL blocks dd", normal: true, steps: []step{{"d", true, FocusBoard, "NORMAL"}, {"d", true, FocusBoard, "NORMAL"}}},
		{name: "NORMAL blocks cc", normal: true, steps: []step{{"c", true, FocusBoard, "NORMAL"}, {"c", true, FocusBoard, "NORMAL"}}},
		{name: "NORMAL blocks uc", normal: true, steps: []step{{"u", true, FocusBoard, "NORMAL"}, {"c", true, FocusBoard, "NORMAL"}}},
		{name: "NORMAL opens the command bar", normal: true, steps: []step{{":", true, FocusCommand, ""}}},
		{name: "NORMAL opens help", normal: true, steps: []step{{"?", true, FocusHelp, ""}}},
		{name: "INSERT dd still asks", steps: []step{{"d", false, FocusBoard, ""}, {"d", false, FocusConfirmDelete, ""}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, _ := modeModel(t, c.normal)
			m.Search = c.search
			for i, s := range c.steps {
				var cmd tea.Cmd
				m, cmd = updateKey(m, key(s.key))
				require.Equal(t, s.normal, m.boardNormal, "step %d (%s): mode", i, s.key)
				require.Equal(t, s.focus, m.Focus, "step %d (%s): focus", i, s.key)
				if s.notice == "" {
					require.NotContains(t, m.Notice, "NORMAL", "step %d (%s)", i, s.key)
				} else {
					require.Contains(t, m.Notice, s.notice, "step %d (%s)", i, s.key)
					require.Nil(t, cmd, "step %d (%s): a blocked key sends nothing", i, s.key)
					require.Empty(t, m.PendingChord, "step %d (%s): no chord arms", i, s.key)
				}
			}
			if c.search != "" {
				require.Empty(t, m.Search)
			}
		})
	}
}

// Keys NORMAL lets through do exactly what they do in INSERT.
func TestNormalModeAllowedKeysMatchInsert(t *testing.T) {
	for _, seq := range [][]string{{"j"}, {"down"}, {"up"}, {"g"}, {"G"}, {"tab"}, {"1"}, {"4"}, {"v"}, {"t"}, {"/"}, {"?"}, {"S"}, {"L"}, {":"}, {"z", "h"}, {"z", "1"}, {"z", "0"}} {
		t.Run(strings.Join(seq, ""), func(t *testing.T) {
			ins, _ := modeModel(t, false)
			nor, _ := modeModel(t, true)
			for _, k := range seq {
				ins, _ = updateKey(ins, key(k))
				nor, _ = updateKey(nor, key(k))
			}
			require.Equal(t, ins.Focus, nor.Focus)
			require.Equal(t, ins.SelectedID, nor.SelectedID)
			require.Equal(t, ins.Detailed, nor.Detailed)
			require.Equal(t, ins.Filter, nor.Filter)
			require.Equal(t, ins.Hidden, nor.Hidden)
			require.NotContains(t, nor.Notice, "NORMAL")
			require.True(t, nor.boardNormal)
		})
	}
}

// An Alt key (ESC + rune in one read) is never esc followed by the rune.
func TestAltKeyIsNotAModeSwitch(t *testing.T) {
	m, _ := modeModel(t, true)
	m, _ = updateKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}, Alt: true})
	require.True(t, m.boardNormal)
	m, _ = modeModel(t, false)
	m, _ = updateKey(m, tea.KeyMsg{Type: tea.KeyEsc, Alt: true})
	require.False(t, m.boardNormal, "alt+esc is not esc")
}

func TestNormalModeDoubleClickDoesNotAttach(t *testing.T) {
	m, _ := modeModel(t, true)
	id := orderedSessions(m)[0].ID
	m, _ = clickRow(m, id)
	m, cmd := clickRow(m, id)
	require.Nil(t, cmd)
	require.Nil(t, m.Attach)
	require.Equal(t, FocusBoard, m.Focus)
	require.Equal(t, id, m.SelectedID, "the click still selects")
	require.Contains(t, m.Notice, "NORMAL")
}

func TestBoardKeySettings(t *testing.T) {
	cases := []struct {
		name    string
		set     map[string]any
		want    modeKeys
		problem string
	}{
		{name: "defaults", want: modeKeys{"i", "esc", "k", 500}},
		{name: "free keys", set: map[string]any{"board_insert_key": "a", "board_normal_key": "ctrl+g", "board_spawn_key": "s", "board_spawn_hold_ms": 0}, want: modeKeys{"a", "ctrl+g", "s", 0}},
		{name: "insert on a board key", set: map[string]any{"board_insert_key": "n"}, want: modeKeys{"i", "esc", "k", 500}, problem: "board_insert_key n"},
		{name: "normal on a board key", set: map[string]any{"board_normal_key": "enter"}, want: modeKeys{"i", "esc", "k", 500}, problem: "board_normal_key enter"},
		{name: "tap on k refused", set: map[string]any{"board_spawn_hold_ms": 0}, want: modeKeys{"i", "esc", "k", 500}, problem: "board_spawn_key k"},
		{name: "hold on j allowed", set: map[string]any{"board_spawn_key": "j"}, want: modeKeys{"i", "esc", "j", 500}},
		{name: "hold on a chord key refused", set: map[string]any{"board_spawn_key": "d"}, want: modeKeys{"i", "esc", "k", 500}, problem: "board_spawn_key d"},
		{name: "spawn on the insert key refused", set: map[string]any{"board_spawn_key": "i"}, want: modeKeys{"i", "esc", "k", 500}, problem: "board_spawn_key i"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, _ := modeModel(t, false)
			for id, v := range c.set {
				require.NoError(t, m.Store.Set(id, v))
			}
			got, problem := boardKeysOf(m)
			require.Equal(t, c.want, got)
			if c.problem == "" {
				require.Empty(t, problem)
			} else {
				require.Contains(t, problem, c.problem)
			}
		})
	}
}

func TestRefusedBoardKeyShowsError(t *testing.T) {
	m, _ := modeModel(t, true)
	require.NoError(t, m.Store.Set("board_insert_key", "n"))
	m, _ = updateKey(m, key("i"))
	require.False(t, m.boardNormal, "the default i still works")
	require.Contains(t, m.Err, "board_insert_key n")
}

func TestConfiguredInsertKey(t *testing.T) {
	m, _ := modeModel(t, true)
	require.NoError(t, m.Store.Set("board_insert_key", "a"))
	m, _ = updateKey(m, key("i"))
	require.True(t, m.boardNormal)
	require.Contains(t, m.Notice, "NORMAL: a to insert")
	m, _ = updateKey(m, key("a"))
	require.False(t, m.boardNormal)
}

func TestApplyStartMode(t *testing.T) {
	m, _ := modeModel(t, false)
	require.True(t, applyStartMode(m).boardNormal, "default is normal")
	require.NoError(t, m.Store.Set("board_start_mode", "insert"))
	require.False(t, applyStartMode(m).boardNormal)
	require.True(t, applyStartMode(Model{}).boardNormal, "no store: normal")
}

func TestFirstRunModesNoticeOnce(t *testing.T) {
	path, err := boardModesNoticeFile()
	require.NoError(t, err)
	_ = os.Remove(path)
	t.Cleanup(func() { _ = os.Remove(path) })
	m, _ := modeModel(t, true)
	m = firstRunModesNotice(m)
	require.Contains(t, m.Notice, "i unlocks")
	require.Contains(t, m.Notice, "esc locks again")
	require.Contains(t, m.Notice, "hold k")
	m.Notice = ""
	require.Empty(t, firstRunModesNotice(m).Notice, "shown once")
}

func TestModeIndicator(t *testing.T) {
	m, _ := modeModel(t, true)
	prompt := ansi.Strip(renderPrompt(m, 120))
	require.Contains(t, prompt, "-- NORMAL --")
	require.Contains(t, prompt, "i to insert · hold k for a new session")
	require.Contains(t, ansi.Strip(renderHelpLine(m, 120)), "i insert · j k move · tab next · ? more")

	m.boardNormal = false
	require.Contains(t, ansi.Strip(renderPrompt(m, 120)), "-- INSERT --")
	require.Contains(t, ansi.Strip(renderHelpLine(m, 120)), "enter open · hold k new · cc done")

	require.NoError(t, m.Store.Set("show_help_bar", false))
	require.Contains(t, ansi.Strip(renderPrompt(m, 120)), "-- INSERT --", "the badge stays with the help bar off")

	require.NoError(t, m.Store.Set("board_spawn_key", "s"))
	require.NoError(t, m.Store.Set("board_spawn_hold_ms", 0))
	require.Contains(t, ansi.Strip(renderPrompt(m, 120)), "s to describe a task")
}

func TestSpawnCommand(t *testing.T) {
	m, _ := modeModel(t, true)
	m = typeCommand(m, "spawn")
	require.Equal(t, FocusPrompt, m.Focus)

	m, _ = modeModel(t, true)
	require.NoError(t, m.Store.Set("default_spawn_tool", "claude"))
	fake := &recordingClient{}
	m.spawner = fake
	m.Focus, m.CmdText = FocusCommand, "spawn fix the build"
	m, cmd := updateKey(m, key("enter"))
	require.NotNil(t, cmd)
	_ = cmd()
	require.NotNil(t, fake.last)
	require.Equal(t, "fix the build", fake.last.InitialPrompt)
	require.True(t, m.boardNormal)
}
