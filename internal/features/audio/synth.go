package audio

import "math"

const (
	sampleRate = 44100
	channels   = 1
)

// tone is one sine burst with an exponential decay envelope.
type tone struct {
	freq    float64 // Hz
	durMs   int
	decayMs float64 // τ
}

// whoosh is noise band-passed around a center that glides from → to Hz. It
// swells in over attackMs, then decays with τ decayMs: an airy "swoosh", like
// a card sliding into place (Fantastical's event-added sound). hold > 1 keeps
// each output sample for hold samples, crushing it to 8-bit grit.
type whoosh struct {
	from, to float64 // band center, Hz
	durMs    int
	attackMs float64
	decayMs  float64 // τ after the peak
	hold     int
}

// burst groups concurrent tones and whooshes (overlay).
type burst struct {
	tones []tone
	air   []whoosh
}

// bakeSequence concatenates burst PCMs in time.
func bakeSequence(bursts ...burst) []byte {
	var out []byte
	for _, b := range bursts {
		out = append(out, renderBurst(b)...)
	}
	return out
}

// renderBurst renders one burst: the longest tone defines the duration; shorter
// overlay tones are mixed in starting at sample 0.
func renderBurst(b burst) []byte {
	if len(b.tones) == 0 && len(b.air) == 0 {
		return nil
	}
	maxDur := 0
	for _, t := range b.tones {
		maxDur = max(maxDur, t.durMs)
	}
	for _, w := range b.air {
		maxDur = max(maxDur, w.durMs)
	}
	totalSamples := sampleRate * maxDur / 1000
	mixed := make([]float64, totalSamples)
	for _, t := range b.tones {
		nSamples := sampleRate * t.durMs / 1000
		tau := t.decayMs * float64(sampleRate) / 1000
		for i := 0; i < nSamples; i++ {
			env := math.Exp(-float64(i) / tau)
			sine := math.Sin(2 * math.Pi * t.freq * float64(i) / float64(sampleRate))
			mixed[i] += sine * env
		}
	}
	for _, w := range b.air {
		mixWhoosh(mixed, w)
	}
	pcm := make([]byte, totalSamples*2)
	for i, v := range mixed {
		// Soft clip via tanh; -0.5 headroom so multi-tone overlays don't saturate.
		s := int16(math.Tanh(v) * 32767 * 0.5)
		pcm[i*2] = byte(s)        //nolint:gosec // G115: deliberate truncation, low byte of little-endian int16 PCM.
		pcm[i*2+1] = byte(s >> 8) //nolint:gosec // G115: deliberate truncation, high byte of little-endian int16 PCM.
	}
	return pcm
}

// mixWhoosh adds w into mixed: xorshift noise (fixed seed, so a bake is
// repeatable) through a Chamberlin state-variable band-pass whose center
// glides exponentially from w.from to w.to.
func mixWhoosh(mixed []float64, w whoosh) {
	n := sampleRate * w.durMs / 1000
	attack := w.attackMs * float64(sampleRate) / 1000
	tau := w.decayMs * float64(sampleRate) / 1000
	seed := uint32(0x9e3779b9)
	var low, band, held float64
	for i := 0; i < n; i++ {
		seed ^= seed << 13
		seed ^= seed >> 17
		seed ^= seed << 5
		in := float64(seed)/(1<<31) - 1
		fc := w.from * math.Pow(w.to/w.from, float64(i)/float64(n))
		f := 2 * math.Sin(math.Pi*fc/sampleRate)
		low += f * band
		band += f * (in - low - band) // damping 1: a wide, airy band
		if w.hold <= 1 || i%w.hold == 0 {
			held = band
		}
		env := math.Exp(-(float64(i) - attack) / tau)
		if float64(i) < attack {
			env = (float64(i) / attack) * (float64(i) / attack) // swell in
		}
		mixed[i] += 2 * held * env // 2: band-passed noise is quieter than a sine
	}
}
