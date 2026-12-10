package audio

// rest is a silent gap between notes (a 0 Hz tone renders silence).
func rest(ms int) burst { return burst{tones: []tone{{0, ms, 1}}} }

// note is one soft tone with a quiet fifth above it, the signal set's voice.
func note(freq float64, durMs int, decayMs float64) burst {
	return burst{tones: []tone{{freq, durMs, decayMs}, {freq * 1.5, durMs / 2, decayMs / 3}}}
}

// signalCatalog is the desktop-notification soundset: few, clear notes,
// one shape per session event so each can be told apart without looking.
// Rising means "come look", falling means "something went wrong", a
// resolved arpeggio means "finished". Original, synthesized at bake time.
func signalCatalog() map[string][]burst {
	return map[string][]burst{
		// Needs you: a rising major third, repeated once, short gap.
		EventAttention: {
			note(784, 70, 45), note(988, 110, 70),
			rest(90),
			note(784, 60, 40), note(988, 120, 80),
		},
		// Finished: G, B, D, G, the last one held.
		EventDone: {
			note(784, 60, 40), note(988, 60, 40), note(1175, 60, 40),
			note(1568, 220, 140),
		},
		// Failed or crashed: two falling low notes, a tritone apart.
		EventFailed: {
			note(415, 120, 80), rest(40), note(294, 260, 170),
		},
		// Picked back up: one soft note.
		EventResume: {note(659, 50, 28)},
		EventStartup: {
			note(523, 50, 32), note(784, 120, 80),
		},
		EventCreate: {
			{air: []whoosh{{from: 1200, to: 2600, durMs: 120, attackMs: 90, decayMs: 22}}},
			note(880, 50, 30),
		},
		EventDelete:   {note(494, 40, 26), note(392, 70, 45)},
		EventNav:      {{tones: []tone{{1319, 6, 4}}}},
		EventOpen:     {note(698, 25, 15)},
		EventClose:    {note(587, 25, 15)},
		EventCommand:  {note(880, 12, 7), note(1047, 16, 9)},
		EventFilter:   {note(1047, 14, 8)},
		EventBootOK:   {note(1175, 12, 7)},
		EventBootWarn: {note(698, 30, 20)},
		EventBootFail: {note(415, 40, 26), note(294, 60, 40)},
	}
}
