//go:build linux

package audio

import (
	"encoding/binary"
	"fmt"
	"log/slog"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// On Linux rex loads libasound at runtime instead of linking it, so the
// binary starts on hosts without ALSA (servers, containers, CI) and runs
// muted there. oto links ALSA through cgo, so it is not used on Linux.

// alsaLib is the shared object opened at runtime.
const alsaLib = "libasound.so.2"

// ALSA enum values from alsa/pcm.h.
const (
	sndPCMStreamPlayback     = 0
	sndPCMFormatS16LE        = 2
	sndPCMAccessRWInterleave = 3
	alsaLatencyUS            = 100_000
	// mixFrames is how many frames each write carries (about 23 ms).
	mixFrames = 1024
)

// alsa holds the libasound functions rex calls.
type alsa struct {
	open      func(pcm *uintptr, name string, stream, mode int32) int32
	setParams func(pcm uintptr, format, access int32, channels, rate uint32, softResample int32, latency uint32) int32
	writei    func(pcm uintptr, buf unsafe.Pointer, frames uint64) int64
	recover   func(pcm uintptr, err, silent int32) int32
	strerror  func(err int32) string
}

// loadALSA opens lib and resolves the functions rex needs. It fails, and
// never panics, when the library or a symbol is missing.
func loadALSA(lib string) (*alsa, error) {
	h, err := purego.Dlopen(lib, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", lib, err)
	}
	a := &alsa{}
	for name, fn := range map[string]any{
		"snd_pcm_open":       &a.open,
		"snd_pcm_set_params": &a.setParams,
		"snd_pcm_writei":     &a.writei,
		"snd_pcm_recover":    &a.recover,
		"snd_strerror":       &a.strerror,
	} {
		sym, err := purego.Dlsym(h, name)
		if err != nil {
			return nil, fmt.Errorf("load %s: %w", lib, err)
		}
		purego.RegisterFunc(fn, sym)
	}
	return a, nil
}

// openOutput opens the default ALSA playback device.
func openOutput() (device, error) { return openALSA(alsaLib, "default") }

func openALSA(lib, name string) (device, error) {
	a, err := loadALSA(lib)
	if err != nil {
		return nil, err
	}
	var pcm uintptr
	if rc := a.open(&pcm, name, sndPCMStreamPlayback, 0); rc < 0 {
		return nil, fmt.Errorf("snd_pcm_open %s: %s", name, a.strerror(rc))
	}
	if rc := a.setParams(pcm, sndPCMFormatS16LE, sndPCMAccessRWInterleave,
		channels, sampleRate, 1, alsaLatencyUS); rc < 0 {
		return nil, fmt.Errorf("snd_pcm_set_params: %s", a.strerror(rc))
	}
	d := &alsaDevice{a: a, pcm: pcm}
	d.cond = sync.NewCond(&d.mu)
	go d.loop()
	return d, nil
}

// alsaDevice mixes the samples that are playing into one ALSA stream.
type alsaDevice struct {
	a      *alsa
	pcm    uintptr
	mu     sync.Mutex
	cond   *sync.Cond
	tracks []*track
}

// track is one sample being played.
type track struct {
	pcm  []byte // mono S16LE
	pos  int    // byte offset of the next frame
	gain float64
}

func (d *alsaDevice) play(_ string, pcm []byte, gain float64) {
	if len(pcm) < 2 {
		return
	}
	d.mu.Lock()
	d.tracks = append(d.tracks, &track{pcm: pcm, gain: gain})
	d.mu.Unlock()
	d.cond.Signal()
}

// loop writes mixed audio while a track plays and sleeps while none does.
// The underrun after an idle gap is recovered on the next write.
func (d *alsaDevice) loop() {
	buf := make([]int16, mixFrames*channels)
	for {
		d.mu.Lock()
		for len(d.tracks) == 0 {
			d.cond.Wait()
		}
		var n int
		d.tracks, n = mix(buf, d.tracks)
		d.mu.Unlock()
		d.write(buf[:n])
	}
}

// write sends frames to ALSA, recovering from an underrun or suspend once
// per error. A write that still fails drops the rest of this chunk.
func (d *alsaDevice) write(frames []int16) {
	for len(frames) > 0 {
		n := d.a.writei(d.pcm, unsafe.Pointer(&frames[0]), uint64(len(frames)/channels))
		if n < 0 {
			if rc := d.a.recover(d.pcm, int32(n), 1); rc < 0 { //nolint:gosec // G115: n is a negative errno.
				slog.Debug("audio: alsa write failed", "err", d.a.strerror(rc))
				return
			}
			continue
		}
		frames = frames[int(n)*channels:]
	}
}

// mix sums the next len(out) samples of every track into out, scaled by its
// gain and clipped to int16. It returns the tracks that still have samples
// and how many samples of out it filled (the longest track's share).
func mix(out []int16, tracks []*track) ([]*track, int) {
	acc := make([]float64, len(out))
	filled := 0
	live := tracks[:0]
	for _, t := range tracks {
		i := 0
		for ; i < len(out) && t.pos+1 < len(t.pcm); i++ {
			s := int16(binary.LittleEndian.Uint16(t.pcm[t.pos:])) //nolint:gosec // G115: reinterpret S16LE bits.
			acc[i] += float64(s) * t.gain
			t.pos += 2
		}
		filled = max(filled, i)
		if t.pos+1 < len(t.pcm) {
			live = append(live, t)
		}
	}
	for i := range filled {
		out[i] = int16(max(-32768, min(32767, acc[i])))
	}
	return live, filled
}
