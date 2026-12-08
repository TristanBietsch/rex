//go:build !linux

package audio

import (
	"bytes"
	"log/slog"
	"time"

	"github.com/ebitengine/oto/v3"
)

// openOutput opens the process's one oto context.
func openOutput() (device, error) {
	op := &oto.NewContextOptions{
		SampleRate:   sampleRate,
		ChannelCount: channels,
		Format:       oto.FormatSignedInt16LE,
	}
	ctx, ready, err := oto.NewContext(op)
	if err != nil {
		return nil, err
	}
	<-ready
	return otoDevice{ctx}, nil
}

// otoDevice plays samples on an oto context.
type otoDevice struct{ ctx *oto.Context }

// play is fire-and-forget: a goroutine keeps the oto player alive until the
// sample ends.
func (d otoDevice) play(event string, pcm []byte, gain float64) {
	go func() {
		pl := d.ctx.NewPlayer(bytes.NewReader(pcm))
		pl.SetVolume(gain)
		pl.Play()
		// Keep the player alive until playback finishes; oto v3.4+ auto-cleans on GC.
		for pl.IsPlaying() {
			time.Sleep(10 * time.Millisecond)
		}
		slog.Debug("audio: playback finished", "event", event)
	}()
}
