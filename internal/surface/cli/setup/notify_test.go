package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/features/audio"
	"github.com/tristanbietsch/rex/internal/features/notify"
	"github.com/tristanbietsch/rex/internal/surface/cli/core"
)

type fakeNotePoster struct {
	notes []notify.Note
	err   error
}

func (f *fakeNotePoster) Post(n notify.Note) (string, error) {
	f.notes = append(f.notes, n)
	return "fake", f.err
}

type fakeSoundPlayer struct {
	cfg    audio.Config
	played []string
}

func (f *fakeSoundPlayer) Play(ev string)      { f.played = append(f.played, ev) }
func (f *fakeSoundPlayer) Audible(string) bool { return true }

// fakeNotify swaps in the fakes and a json printer writing to the returned
// buffer.
func fakeNotify(t *testing.T, postErr error) (*fakeNotePoster, *fakeSoundPlayer, *bytes.Buffer) {
	t.Helper()
	fp := &fakeNotePoster{err: postErr}
	pl := &fakeSoundPlayer{}
	oldPost, oldPlay, oldWait := notifyPoster, notifyPlayer, notifyWait
	notifyPoster = func() notify.Poster { return fp }
	notifyPlayer = func(c audio.Config) soundPlayer { pl.cfg = c; return pl }
	notifyWait = 0
	t.Cleanup(func() { notifyPoster, notifyPlayer, notifyWait = oldPost, oldPlay, oldWait })
	var out bytes.Buffer
	p, err := core.NewPrinter(core.FormatFlags{Output: "json"}, core.Env{Getenv: func(string) string { return "" }, Width: 80, GOOS: "linux"}, &out, io.Discard)
	require.NoError(t, err)
	core.SetOut(p)
	return fp, pl, &out
}

func TestNotifyTest_PostsAndPlaysEventSound(t *testing.T) {
	fp, pl, out := fakeNotify(t, nil)
	require.NoError(t, RunNotify([]string{"test", "failed"}))

	require.Len(t, fp.notes, 1)
	require.Equal(t, "rex · notify-test", fp.notes[0].Title)
	require.Equal(t, "Failed (exit 1)", fp.notes[0].Body)
	require.Equal(t, []string{audio.EventFailed}, pl.played)
	require.Equal(t, "factorio", pl.cfg.Soundset)

	var got struct {
		Data notifyTestData `json:"data"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	// The click app (auto) depends on the terminals this machine has; it
	// must be the one the note carried.
	click := notify.ClickApp("auto")
	require.Equal(t, click, fp.notes[0].Activate)
	require.Equal(t, notifyTestData{Event: "failed", Backend: "fake", Sound: "played factorio/failed", Soundset: "factorio", Click: click}, got.Data)
}

func TestNotifyTest_ClickAppFromConfig(t *testing.T) {
	installPrinter(false)
	require.NoError(t, RunConfig([]string{"set", "notify_click_app", "com.example.Term"}))
	t.Cleanup(func() { installPrinter(false); _ = RunConfig([]string{"reset", "notify_click_app"}) })
	fp, _, _ := fakeNotify(t, nil)
	require.NoError(t, RunNotify([]string{"test"}))
	want := "com.example.Term"
	if runtime.GOOS != "darwin" {
		want = ""
	}
	require.Equal(t, want, fp.notes[0].Activate)
}

func TestNotifyTest_DefaultsToInput(t *testing.T) {
	fp, pl, _ := fakeNotify(t, nil)
	require.NoError(t, RunNotify([]string{"test"}))
	require.Equal(t, "Needs your input: this is a test", fp.notes[0].Body)
	require.Equal(t, []string{audio.EventAttention}, pl.played)
}

func TestNotifyTest_Errors(t *testing.T) {
	_, pl, _ := fakeNotify(t, errors.New("denied"))
	err := RunNotify([]string{"test", "done"})
	require.ErrorContains(t, err, "no notification posted")
	require.Equal(t, []string{audio.EventDone}, pl.played, "the sound still plays")

	var ee core.ExitError
	require.ErrorAs(t, RunNotify([]string{"test", "expired"}), &ee)
	require.Equal(t, core.ExitInvalidArgs, ee.Code)
	require.ErrorAs(t, RunNotify(nil), &ee)
	require.Equal(t, core.ExitInvalidArgs, ee.Code)
}
