package audio

// evangelionCatalog is an anime mecha cockpit / NERV-terminal soundset —
// brighter digital chirps, FM-style overtone partials, sweeps and alert edges.
// Centered higher than the factorio set to read as "synthetic interface".
func evangelionCatalog() map[string][]burst {
	return map[string][]burst{
		// Magi boot scan: ascending arpeggio with shimmer overtone on the apex.
		EventStartup: {
			{tones: []tone{{523, 50, 30}}},
			{tones: []tone{{784, 50, 30}}},
			{tones: []tone{{1047, 90, 55}, {2093, 50, 25}}},
		},
		// Uplink: a bright high swoosh resolves into the tight perfect-fifth
		// chirp (data engaged).
		EventCreate: {
			{air: []whoosh{{from: 1600, to: 5000, durMs: 110, attackMs: 80, decayMs: 25}}},
			{tones: []tone{{1568, 20, 14}, {3136, 12, 6}}},
			{tones: []tone{{2349, 26, 16}, {4699, 14, 7}}},
		},
		// Objective confirmed: rising fanfare with bright harmonic.
		EventDone: {
			{tones: []tone{{1318, 50, 35}, {2637, 30, 18}}},
			{tones: []tone{{1976, 90, 60}, {3951, 50, 25}}},
		},
		// Pattern blue / deletion alarm: pulsed mid descends to a low klaxon
		// bed — distinct alert character vs the factorio "thunk".
		EventDelete: {
			{tones: []tone{{1760, 18, 10}, {880, 18, 12}}},
			{tones: []tone{{880, 24, 14}}},
			{tones: []tone{{440, 60, 40}, {220, 80, 60}}},
			{tones: []tone{{147, 140, 110}, {220, 60, 45}}},
		},
		// HUD cursor tick: single sharp digital blip.
		EventNav: {
			{tones: []tone{{2349, 8, 5}}},
		},
		// Panel slides open: rising duo with sparkle.
		EventOpen: {
			{tones: []tone{{587, 26, 16}, {1175, 14, 8}}},
			{tones: []tone{{1175, 30, 18}, {2349, 16, 9}}},
		},
		// Panel slides closed: inverse — falling duo, sparkle leads.
		EventClose: {
			{tones: []tone{{1175, 26, 16}, {2349, 14, 8}}},
			{tones: []tone{{587, 30, 18}}},
		},
		// Command issued: rapid 4-step rising telegraph (status: directive).
		EventCommand: {
			{tones: []tone{{1568, 14, 9}}},
			{tones: []tone{{1865, 14, 9}}},
			{tones: []tone{{2093, 14, 9}}},
			{tones: []tone{{2349, 22, 14}, {4699, 12, 6}}},
		},
		// Filter engaged: two-step ping ratchet, harmonic on resolve.
		EventFilter: {
			{tones: []tone{{1318, 12, 7}}},
			{tones: []tone{{1976, 24, 15}, {2637, 14, 7}}},
		},
		// Boot OK: high FM blip — NERV terminal "row checked".
		EventBootOK: {
			{tones: []tone{{2349, 20, 12}, {4699, 10, 5}}},
		},
		// Boot WARN: softer off-tuned blip with a slight tail.
		EventBootWarn: {
			{tones: []tone{{1568, 30, 22}, {1175, 20, 14}}},
		},
		// Boot FAIL: descending dissonant pair, klaxon edge, distinct from EventDelete.
		EventBootFail: {
			{tones: []tone{{880, 30, 18}, {1318, 18, 10}}},
			{tones: []tone{{440, 90, 70}, {220, 60, 45}}},
		},
		// Attention: incoming-transmission ping — high/low/high with shimmer.
		EventAttention: {
			{tones: []tone{{2093, 24, 14}, {4186, 12, 6}}},
			{tones: []tone{{1568, 24, 14}}},
			{tones: []tone{{2093, 50, 35}, {4186, 24, 12}}},
		},
		// Resume: sync re-established — quick rising fifth blip.
		EventResume: {
			{tones: []tone{{1760, 14, 9}}},
			{tones: []tone{{2637, 20, 12}, {5274, 10, 5}}},
		},
	}
}
