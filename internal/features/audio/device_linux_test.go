//go:build linux

package audio

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"
)

func s16(samples ...int16) []byte {
	b := make([]byte, 2*len(samples))
	for i, s := range samples {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(s)) //nolint:gosec // G115: S16LE bits.
	}
	return b
}

// A host without libasound gets an error, not a crash, and the player runs
// muted.
func TestOpenALSAMissingLibrary(t *testing.T) {
	_, err := openALSA("libasound-rex-missing.so.0", "default")
	require.Error(t, err)

	p := newPlayer(Config{Enabled: true, Volume: 1}, func() (device, error) {
		return openALSA("libasound-rex-missing.so.0", "default")
	})
	require.False(t, p.Audible(EventDone))
	p.Play(EventDone)
}

// With libasound installed, the "null" device opens and accepts audio. The
// test skips where the library is absent.
func TestOpenALSANullDevice(t *testing.T) {
	if _, err := loadALSA(alsaLib); err != nil {
		t.Skip("libasound not installed:", err)
	}
	d, err := openALSA(alsaLib, "null")
	require.NoError(t, err)
	d.play("test", s16(1, 2, 3), 1)
	d.(*alsaDevice).write(make([]int16, mixFrames))
}

func TestMix(t *testing.T) {
	a := &track{pcm: s16(100, 200, 300), gain: 1}
	b := &track{pcm: s16(32000, 32000), gain: 0.5}
	c := &track{pcm: s16(32000), gain: 1}
	out := make([]int16, 2)

	live, n := mix(out, []*track{a, b, c})
	require.Equal(t, 2, n)
	// 100+16000+32000 clips to 32767; 200+16000.
	require.Equal(t, []int16{32767, 16200}, out)
	require.Equal(t, []*track{a}, live)

	live, n = mix(out, live)
	require.Equal(t, 1, n)
	require.Equal(t, int16(300), out[0])
	require.Empty(t, live)
}
