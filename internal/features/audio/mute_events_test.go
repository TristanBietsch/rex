package audio

import (
	"testing"

	"github.com/stretchr/testify/require"
)

var (
	interactionEvents = []string{EventNav, EventOpen, EventClose, EventCommand, EventFilter}
	everyEvent        = []string{
		EventStartup, EventCreate, EventDone, EventDelete, EventNav, EventOpen, EventClose,
		EventCommand, EventFilter, EventBootOK, EventBootWarn, EventBootFail, EventAttention, EventResume,
	}
)

// playedSet plays every event under a soundset and returns the ones that reached the device.
func playedSet(t *testing.T, set string, tune func(*Player)) (map[string]bool, *Player) {
	t.Helper()
	dev := &fakeDevice{}
	p := newPlayer(Config{Enabled: true, Volume: 1, Soundset: set}, func() (device, error) { return dev, nil })
	tune(p)
	for _, ev := range everyEvent {
		p.Play(ev)
	}
	got := map[string]bool{}
	for _, pl := range dev.all() {
		got[pl.event] = true
	}
	return got, p
}

func TestEventMuteSettings(t *testing.T) {
	for set := range catalogs {
		t.Run(set, func(t *testing.T) {
			base, _ := playedSet(t, set, func(*Player) {})
			require.True(t, base[EventCreate] && base[EventNav], "both on: create and key sounds play")

			noCreate, p := playedSet(t, set, func(p *Player) { p.SetCreateSound(false) })
			want := map[string]bool{}
			for ev := range base {
				want[ev] = ev != EventCreate
			}
			for ev := range base {
				require.Equal(t, want[ev], noCreate[ev], "create off: %s", ev)
			}
			require.False(t, p.Audible(EventCreate))
			require.True(t, p.Audible(EventDone))

			noKeys, p := playedSet(t, set, func(p *Player) { p.SetInteractionSounds(false) })
			muted := map[string]bool{}
			for _, ev := range interactionEvents {
				muted[ev] = true
			}
			for ev := range base {
				require.Equal(t, !muted[ev], noKeys[ev], "interaction off: %s", ev)
			}
			for _, ev := range interactionEvents {
				require.False(t, p.Audible(ev), ev)
			}
			require.True(t, p.Audible(EventCreate))

			// Back on: nothing changed.
			p.SetInteractionSounds(true)
			for _, ev := range interactionEvents {
				require.True(t, p.Audible(ev), ev)
			}
		})
	}
}
