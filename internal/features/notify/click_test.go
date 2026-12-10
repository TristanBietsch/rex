package notify

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/catalog/settings"
)

// fakeApps makes only the given app paths count as installed, on goos.
func fakeApps(t *testing.T, goos string, installed ...string) {
	t.Helper()
	oldGOOS, oldExists := clickGOOS, appExists
	clickGOOS = goos
	appExists = func(p string) bool {
		for _, i := range installed {
			if i == p {
				return true
			}
		}
		return false
	}
	t.Cleanup(func() { clickGOOS, appExists = oldGOOS, oldExists })
}

func TestClickApp(t *testing.T) {
	const term = "/System/Applications/Utilities/Terminal.app"
	fakeApps(t, "darwin", "/Applications/Ghostty.app", "/Applications/iTerm.app", term)
	require.Equal(t, "com.mitchellh.ghostty", ClickApp("auto"), "Ghostty comes first")
	require.Equal(t, "com.googlecode.iterm2", ClickApp("iTerm"))
	require.Equal(t, "com.example.Term", ClickApp("com.example.Term"))
	require.Equal(t, "", ClickApp("off"))

	fakeApps(t, "darwin", term)
	require.Equal(t, "com.apple.Terminal", ClickApp("auto"), "Terminal when nothing else is installed")

	fakeApps(t, "darwin")
	require.Equal(t, "", ClickApp("auto"))

	fakeApps(t, "linux", "/Applications/Ghostty.app")
	require.Equal(t, "", ClickApp("ghostty"), "macOS only")
}

// TestClickApp_PresetsMatchSetting keeps the setting's presets and the
// names ClickApp knows equal.
func TestClickApp_PresetsMatchSetting(t *testing.T) {
	names := []string{"auto", "off"}
	for _, a := range terminalApps {
		names = append(names, a.name)
	}
	require.Equal(t, settings.NotifyClickApps, names)
}

// TestNotifier_ClickReachesTheNote: the configured app rides on every note,
// and terminal-notifier activates it.
func TestNotifier_ClickReachesTheNote(t *testing.T) {
	fakeApps(t, "darwin", "/Applications/Ghostty.app")
	st := settings.NewStore()
	require.NoError(t, st.Set("notify_desktop", true))
	c := ConfigFrom(st)
	require.Equal(t, "com.mitchellh.ghostty", c.Click)

	n, ss, fp := newTest(t, c)
	s := sum("abcd1", "done", "")
	ss.set(s)
	n.Changed(s.ID)
	note := next(t, fp)
	require.Equal(t, "com.mitchellh.ghostty", note.Activate)
	require.Equal(t, []string{"-title", note.Title, "-message", note.Body, "-group", "rex-session:abcd1", "-activate", "com.mitchellh.ghostty"},
		terminalNotifierArgs(note))
}
