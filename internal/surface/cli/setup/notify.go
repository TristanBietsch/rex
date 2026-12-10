package setup

import (
	"flag"
	"slices"
	"strings"
	"time"

	"github.com/tristanbietsch/rex/internal/catalog/settings"
	"github.com/tristanbietsch/rex/internal/features/audio"
	"github.com/tristanbietsch/rex/internal/features/notify"
	"github.com/tristanbietsch/rex/internal/surface/cli/core"
)

// soundPlayer is the subset of *audio.Player rex notify test uses.
type soundPlayer interface {
	Play(event string)
	Audible(event string) bool
}

// Test seams: the poster, the player and how long to let a sound play
// before the process exits (playback is asynchronous).
var (
	notifyPoster = func() notify.Poster { return notify.Detect() }
	notifyPlayer = func(c audio.Config) soundPlayer { return audio.New(c) }
	notifyWait   = 1500 * time.Millisecond
)

// soundFor is the board sound of a notify event.
func soundFor(k notify.Kind) string {
	switch k {
	case notify.KindDone:
		return audio.EventDone
	case notify.KindFailed, notify.KindCrashed:
		return audio.EventFailed
	case notify.KindInput, notify.KindReview:
	}
	return audio.EventAttention
}

type notifyTestData struct {
	Event         string `json:"event"`
	Backend       string `json:"backend"`
	Sound         string `json:"sound"`
	Soundset      string `json:"soundset"`
	NotifyDesktop bool   `json:"notify_desktop"`
	// Click is the bundle id a click brings to the front; "" for none.
	Click string `json:"click"`
}

// RunNotify dispatches: rex notify test [event]
func RunNotify(args []string) error {
	if len(args) > 0 && core.IsHelpArg(args[0]) {
		return core.RunGroupHelp("notify", args[1:])
	}
	if len(args) == 0 || args[0] != "test" {
		return core.Errorf(core.ExitInvalidArgs, "rex notify test", "notify: subcommand required (test)")
	}
	return notifyTest(args[1:])
}

func notifyTest(args []string) error {
	flags := flag.NewFlagSet("notify test", flag.ContinueOnError)
	out := core.AddOutputFlags(flags, core.AllFormats)
	pos, err := out.Parse(flags, args)
	if err != nil {
		return err
	}
	kind := notify.KindInput
	switch {
	case len(pos) > 1:
		return core.Errorf(core.ExitInvalidArgs, "rex notify test input", "notify test: at most one event")
	case len(pos) == 1:
		if !slices.Contains(settings.NotifyEventIDs, pos[0]) {
			return core.Errorf(core.ExitInvalidArgs, "rex notify test input", "notify test: unknown event %q (use %s)",
				pos[0], strings.Join(settings.NotifyEventIDs, ", "))
		}
		kind = notify.Kind(pos[0])
	}
	st, _, err := settings.LoadDefault()
	if err != nil || st == nil {
		st = settings.NewStore() // a broken config still gets a test, with defaults
	}

	note := notify.Sample(kind)
	note.Activate = notify.ClickApp(st.String("notify_click_app"))
	backend, postErr := notifyPoster().Post(note)
	sound, soundset := playTestSound(st, soundFor(kind))
	if postErr != nil {
		return core.Errorf(core.ExitGeneric, "rex doctor", "notify test: no notification posted (sound: %s): %w", sound, postErr)
	}

	on, _ := st.Get("notify_desktop").(bool)
	line := core.Line{Tone: core.ToneOK, Glyph: core.Out().Glyphs.OK, Text: "posted " + string(kind) + " via " + backend + "; sound: " + sound, Txt: backend}
	view := core.ActionView(line,
		core.Field{Key: "event", Val: string(kind)}, core.Field{Key: "backend", Val: backend},
		core.Field{Key: "sound", Val: sound}, core.Field{Key: "notify_desktop", Val: on},
		core.Field{Key: "click", Val: note.Activate})
	if backend == "osascript" {
		view = append(view, core.Note{Tone: core.ToneDim, Text: "Nothing shown? Allow notifications for Script Editor in System Settings → Notifications. A click opens Script Editor: install terminal-notifier for grouping and for notify_click_app."})
	}
	if !on {
		view = append(view, core.Hint{Cmd: "rex config set notify_desktop true", Text: "the daemon posts only with notify_desktop on"})
	}
	return core.Out().Emit(core.Result{
		Cmd:  "notify",
		Data: notifyTestData{Event: string(kind), Backend: backend, Sound: sound, Soundset: soundset, NotifyDesktop: on, Click: note.Activate},
		View: view,
	})
}

// playTestSound plays ev from the configured soundset and waits for it to
// end. sound is "played" or why it did not play.
func playTestSound(st *settings.Store, ev string) (sound, soundset string) {
	soundset = st.String("soundset")
	on, _ := st.Get("sound_enabled").(bool)
	switch {
	case !on:
		return "off (sound_enabled)", soundset
	case soundset == audio.SoundsetOff || soundset == "":
		return "off (soundset off)", soundset
	}
	p := notifyPlayer(audio.Config{Enabled: true, Volume: settings.VolumeGain(st.Get("master_volume")), Soundset: soundset})
	if !p.Audible(ev) {
		return "silent (no audio device, volume 0, or " + soundset + " has no " + ev + " sound)", soundset
	}
	p.Play(ev)
	time.Sleep(notifyWait)
	return "played " + soundset + "/" + ev, soundset
}
