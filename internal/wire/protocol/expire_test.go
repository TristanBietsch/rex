package protocol

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSessionSummary_ExpireTimer(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	review := SessionSummary{State: StateNeedsInput, WaitReason: WaitReview, LastEventAt: t0, ExpireAfterS: 600}
	with := func(f func(*SessionSummary)) SessionSummary { s := review; f(&s); return s }

	cases := []struct {
		name     string
		s        SessionSummary
		armed    bool
		deadline time.Time
	}{
		{"review", review, true, t0.Add(10 * time.Minute)},
		{"done", with(func(s *SessionSummary) { s.State, s.WaitReason = StateDone, "" }), true, t0.Add(10 * time.Minute)},
		{"failed", with(func(s *SessionSummary) { s.State, s.WaitReason = StateFailed, "" }), true, t0.Add(10 * time.Minute)},
		{"crashed", with(func(s *SessionSummary) { s.State, s.WaitReason = StateCrashed, "" }), true, t0.Add(10 * time.Minute)},
		{"later expire_from wins", with(func(s *SessionSummary) { s.ExpireFrom = t0.Add(time.Hour) }), true, t0.Add(70 * time.Minute)},
		{"earlier expire_from loses", with(func(s *SessionSummary) { s.ExpireFrom = t0.Add(-time.Hour) }), true, t0.Add(10 * time.Minute)},
		{"no expiry", with(func(s *SessionSummary) { s.ExpireAfterS = 0 }), false, time.Time{}},
		{"question", with(func(s *SessionSummary) { s.WaitReason = WaitInput }), false, t0.Add(10 * time.Minute)},
		{"unknown reason", with(func(s *SessionSummary) { s.WaitReason = "" }), false, t0.Add(10 * time.Minute)},
		{"working", with(func(s *SessionSummary) { s.State, s.WaitReason = StateWorking, "" }), false, t0.Add(10 * time.Minute)},
		{"queued", with(func(s *SessionSummary) { s.State, s.WaitReason = StateQueued, "" }), false, t0.Add(10 * time.Minute)},
		{"marked done", with(func(s *SessionSummary) { s.RetireAt = t0.Add(time.Hour) }), false, t0.Add(10 * time.Minute)},
		{"loop", with(func(s *SessionSummary) { s.LoopID = "loop-00000001" }), false, t0.Add(10 * time.Minute)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.armed, c.s.ExpireArmed())
			require.True(t, c.deadline.Equal(c.s.ExpireDeadline()), "deadline %v, want %v", c.s.ExpireDeadline(), c.deadline)
		})
	}
}

func TestSessionSummary_ExpiresIn(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s := SessionSummary{State: StateDone, LastEventAt: t0, ExpireAfterS: 600}

	left, ok := s.ExpiresIn(t0.Add(4 * time.Minute))
	require.True(t, ok)
	require.Equal(t, 6*time.Minute, left)

	left, ok = s.ExpiresIn(t0.Add(time.Hour))
	require.True(t, ok)
	require.Zero(t, left, "overdue clamps to 0")

	s.State = StateWorking
	_, ok = s.ExpiresIn(t0)
	require.False(t, ok, "paused")
}

func TestSessionSummary_ExpireWire(t *testing.T) {
	b, err := json.Marshal(SessionSummary{})
	require.NoError(t, err)
	require.NotContains(t, string(b), "expire_after_s")
	require.NotContains(t, string(b), "expire_from")

	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	b, err = json.Marshal(SessionSummary{ExpireAfterS: 1800, ExpireFrom: at})
	require.NoError(t, err)
	require.Contains(t, string(b), `"expire_after_s":1800`)
	require.Contains(t, string(b), `"expire_from":"2026-12-01T12:00:00Z"`)
}

func TestValidExpireAfter(t *testing.T) {
	require.True(t, ValidExpireAfter(MinExpireAfter))
	require.True(t, ValidExpireAfter(MaxExpireAfter))
	require.False(t, ValidExpireAfter(MinExpireAfter-time.Second))
	require.False(t, ValidExpireAfter(MaxExpireAfter+time.Second))
	require.False(t, ValidExpireAfter(0))
}
