package settings

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeNotifyEvents(t *testing.T) {
	got, err := normalizeNotifyEvents(" Failed, input,failed ,")
	require.NoError(t, err)
	require.Equal(t, "input,failed", got)
	got, err = normalizeNotifyEvents("")
	require.NoError(t, err)
	require.Equal(t, "", got)
	_, err = normalizeNotifyEvents("input,expired")
	require.ErrorContains(t, err, `unknown event "expired"`)
}

func TestQuietHours(t *testing.T) {
	got, err := normalizeQuietHours("22:00-7:30")
	require.NoError(t, err)
	require.Equal(t, "22:00-07:30", got)
	got, err = normalizeQuietHours(" ")
	require.NoError(t, err)
	require.Equal(t, "", got)
	for _, bad := range []string{"22:00", "24:00-07:00", "22:60-07:00", "07:00-07:00", "ab-cd", "22:00-07:00x"} {
		_, err := normalizeQuietHours(bad)
		require.Error(t, err, bad)
	}

	st := NewStore()
	require.Error(t, st.Set("notify_quiet_hours", "late"))
	require.NoError(t, st.Set("notify_quiet_hours", "9:00-17:00"))
	require.Equal(t, "09:00-17:00", st.String("notify_quiet_hours"))
	require.Error(t, st.Set("notify_events", "nope"))
	require.Error(t, st.Set("notify_gap", 601))
}

func TestNormalizeNotifyClickApp(t *testing.T) {
	for in, want := range map[string]string{"Ghostty": "ghostty", "AUTO": "auto", "off": "off", "com.mitchellh.ghostty": "com.mitchellh.ghostty"} {
		got, err := normalizeNotifyClickApp(in)
		require.NoError(t, err, in)
		require.Equal(t, want, got, in)
	}
	for _, bad := range []string{"", "notepad", "com.x;rm", "a b.c"} {
		_, err := normalizeNotifyClickApp(bad)
		require.Error(t, err, bad)
	}
	require.Equal(t, "auto", NewStore().String("notify_click_app"))
}
