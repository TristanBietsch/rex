package audio

import (
	"testing"

	"github.com/stretchr/testify/require"
)

var allEvents = []string{
	EventStartup, EventCreate, EventDone, EventDelete,
	EventNav, EventOpen, EventClose, EventCommand, EventFilter,
	EventBootOK, EventBootWarn, EventBootFail,
	EventAttention, EventResume,
}

// TestBakeNonEmpty verifies that every catalog renders non-empty PCM for every
// event. Doesn't open an audio device (CI-safe).
func TestBakeNonEmpty(t *testing.T) {
	for name := range catalogs {
		t.Run(name, func(t *testing.T) {
			p := &Player{pcm: make(map[string][]byte)}
			p.bake(name)
			for _, ev := range allEvents {
				b, ok := p.pcm[ev]
				require.True(t, ok, "no pcm for %s in %s", ev, name)
				require.Greater(t, len(b), 0, "pcm empty for %s in %s", ev, name)
			}
		})
	}
}

// TestStateChangeEventsDistinct verifies the session state-change sounds exist
// in every soundset and don't alias each other or EventDone — they must be
// tellable apart by ear.
func TestStateChangeEventsDistinct(t *testing.T) {
	for name := range catalogs {
		t.Run(name, func(t *testing.T) {
			p := &Player{pcm: make(map[string][]byte)}
			p.bake(name)
			attention, resume, done := p.pcm[EventAttention], p.pcm[EventResume], p.pcm[EventDone]
			require.NotEmpty(t, attention)
			require.NotEmpty(t, resume)
			require.NotEqual(t, attention, resume)
			require.NotEqual(t, attention, done)
			require.NotEqual(t, resume, done)
		})
	}
}

// TestPlayDegradedNoop ensures Play does nothing when the player isn't enabled.
func TestPlayDegradedNoop(t *testing.T) {
	p := &Player{pcm: make(map[string][]byte)}
	p.bake(SoundsetFactorio)
	p.Play(EventStartup)
}

// TestNewDisabledIsNoop covers the explicit-disabled path.
func TestNewDisabledIsNoop(t *testing.T) {
	p := New(Config{Enabled: false})
	require.NotNil(t, p)
	require.Nil(t, p.dev, "muted start opens no device")
	p.Play(EventStartup)
}

// TestSetSoundsetRebakes verifies that swapping the catalog replaces PCM.
func TestSetSoundsetRebakes(t *testing.T) {
	p := &Player{pcm: make(map[string][]byte)}
	p.bake(SoundsetFactorio)
	factorioDelete := p.pcm[EventDelete]
	p.SetSoundset(SoundsetEvangelion)
	require.Equal(t, SoundsetEvangelion, p.soundset)
	require.NotEqual(t, factorioDelete, p.pcm[EventDelete])
}

// TestSetSoundsetIgnoresOff confirms "off" / unknown names don't wipe state.
func TestSetSoundsetIgnoresOff(t *testing.T) {
	p := &Player{pcm: make(map[string][]byte)}
	p.bake(SoundsetFactorio)
	p.SetSoundset(SoundsetOff)
	require.Equal(t, SoundsetFactorio, p.soundset)
	p.SetSoundset("does-not-exist")
	require.Equal(t, SoundsetFactorio, p.soundset)
}

// TestCreateSoundsDistinct verifies every soundset has its own create sound.
func TestCreateSoundsDistinct(t *testing.T) {
	seen := map[string]string{}
	for name := range catalogs {
		p := &Player{pcm: make(map[string][]byte)}
		p.bake(name)
		create := string(p.pcm[EventCreate])
		other, dup := seen[create]
		require.False(t, dup, "%s and %s share a create sound", name, other)
		seen[create] = name
	}
}

// TestWhooshAudibleAndRepeatable checks a whoosh renders its full length, is
// loud enough to hear, and bakes the same every time (fixed noise seed).
func TestWhooshAudibleAndRepeatable(t *testing.T) {
	b := burst{air: []whoosh{{from: 500, to: 4000, durMs: 100, attackMs: 70, decayMs: 20}}}
	pcm := renderBurst(b)
	require.Len(t, pcm, sampleRate*100/1000*2)
	require.Equal(t, pcm, renderBurst(b))
	var peak int16
	for i := 0; i+1 < len(pcm); i += 2 {
		s := int16(pcm[i]) | int16(pcm[i+1])<<8
		peak = max(peak, s, -s)
	}
	require.Greater(t, peak, int16(3000), "whoosh too quiet to hear")
}

// TestSignalHasOneSoundPerSessionEvent checks the signal set gives every
// session event (needs you, done, failed, resume) its own sound.
func TestSignalHasOneSoundPerSessionEvent(t *testing.T) {
	p := &Player{pcm: make(map[string][]byte)}
	p.bake(SoundsetSignal)
	seen := map[string]string{}
	for _, ev := range []string{EventAttention, EventDone, EventFailed, EventResume} {
		b := p.pcm[ev]
		require.NotEmpty(t, b, ev)
		other, dup := seen[string(b)]
		require.False(t, dup, "%s and %s share a sound", ev, other)
		seen[string(b)] = ev
	}
}
