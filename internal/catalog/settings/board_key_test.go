package settings

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeBoardKey(t *testing.T) {
	for in, want := range map[string]string{"i": "i", "K": "K", ";": ";", "\ta\t": "a", "esc": "esc", "ctrl+g": "ctrl+g", "f2": "f2"} {
		got, err := normalizeBoardKey(in)
		require.NoError(t, err, in)
		require.Equal(t, want, got)
	}
	for _, in := range []string{"", " ", "\x1b", "Esc", "ctrl g", "a b", "verylongkeynameover16"} {
		_, err := normalizeBoardKey(in)
		require.Error(t, err, "%q", in)
	}
}

func TestBoardModeSettings(t *testing.T) {
	s := NewStore()
	require.Equal(t, "normal", s.Get("board_start_mode"))
	require.Equal(t, "i", s.Get("board_insert_key"))
	require.Equal(t, "esc", s.Get("board_normal_key"))
	require.Equal(t, "k", s.Get("board_spawn_key"))
	require.Equal(t, 500, s.Get("board_spawn_hold_ms"))
	require.Error(t, s.Set("board_insert_key", "two words"))
	require.Error(t, s.Set("board_start_mode", "visual"))
}
