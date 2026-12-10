package state

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

func TestStore_SetExpire(t *testing.T) {
	s := NewStore()
	addSession(t, s, "a", protocol.StateNeedsInput)
	events, cancel := collect(s)
	defer cancel()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	changed, err := s.SetExpire("a", 30*time.Minute, now)
	require.NoError(t, err)
	require.True(t, changed)
	sum := mustGet(t, s, "a").Summary()
	require.EqualValues(t, 1800, sum.ExpireAfterS)
	require.True(t, now.Equal(sum.ExpireFrom))

	// The same expiry again still restarts the timer.
	changed, err = s.SetExpire("a", 30*time.Minute, now.Add(time.Minute))
	require.NoError(t, err)
	require.True(t, changed)
	require.True(t, now.Add(time.Minute).Equal(mustGet(t, s, "a").Summary().ExpireFrom))

	changed, err = s.SetExpire("a", 0, now)
	require.NoError(t, err)
	require.True(t, changed)
	sum = mustGet(t, s, "a").Summary()
	require.Zero(t, sum.ExpireAfterS)
	require.True(t, sum.ExpireFrom.IsZero())

	changed, err = s.SetExpire("a", 0, now)
	require.NoError(t, err)
	require.False(t, changed, "already off")

	_, err = s.SetExpire("missing", time.Minute, now)
	require.Error(t, err)
	require.Empty(t, events(), "callers persist then broadcast")
}

func TestStore_ExpireMark(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	retireAt := t0.Add(7 * 24 * time.Hour)
	newSess := func(st protocol.State, reason string) *Store {
		s := NewStore()
		require.NoError(t, s.Add(&Session{ID: "a", ShortID: "a", Slug: "a", State: st, WaitReason: reason,
			LastEventAt: t0, ExpireAfter: 10 * time.Minute}))
		return s
	}

	t.Run("fires at the deadline, once", func(t *testing.T) {
		s := newSess(protocol.StateNeedsInput, protocol.WaitReview)
		marked, err := s.ExpireMark("a", t0.Add(10*time.Minute-time.Second), retireAt)
		require.NoError(t, err)
		require.False(t, marked, "not yet")

		now := t0.Add(10 * time.Minute)
		marked, err = s.ExpireMark("a", now, retireAt)
		require.NoError(t, err)
		require.True(t, marked)
		sum := mustGet(t, s, "a").Summary()
		require.True(t, retireAt.Equal(sum.RetireAt))
		require.True(t, now.Equal(sum.RetiredAt))
		require.Zero(t, sum.ExpireAfterS, "one shot")
		require.True(t, sum.ExpireFrom.IsZero())

		marked, err = s.ExpireMark("a", now.Add(time.Hour), retireAt)
		require.NoError(t, err)
		require.False(t, marked)
	})

	for _, c := range []struct {
		name   string
		state  protocol.State
		reason string
	}{
		{"question", protocol.StateNeedsInput, protocol.WaitInput},
		{"unknown reason", protocol.StateNeedsInput, ""},
		{"working", protocol.StateWorking, ""},
		{"queued", protocol.StateQueued, ""},
	} {
		t.Run("never "+c.name, func(t *testing.T) {
			s := newSess(c.state, c.reason)
			marked, err := s.ExpireMark("a", t0.Add(24*time.Hour), retireAt)
			require.NoError(t, err)
			require.False(t, marked)
			require.True(t, mustGet(t, s, "a").Summary().RetireAt.IsZero())
		})
	}

	t.Run("activity moves the deadline", func(t *testing.T) {
		s := newSess(protocol.StateDone, "")
		require.NoError(t, s.UpdateLastLine("a", "new output"))
		marked, err := s.ExpireMark("a", t0.Add(10*time.Minute), retireAt)
		require.NoError(t, err)
		require.False(t, marked, "last_event_at moved to now, past t0")
	})

	t.Run("already marked keeps its deadline", func(t *testing.T) {
		s := newSess(protocol.StateDone, "")
		first := t0.Add(time.Hour)
		_, err := s.SetRetire("a", first, t0)
		require.NoError(t, err)
		marked, err := s.ExpireMark("a", t0.Add(24*time.Hour), retireAt)
		require.NoError(t, err)
		require.False(t, marked)
		require.True(t, first.Equal(mustGet(t, s, "a").Summary().RetireAt))
	})

	t.Run("missing", func(t *testing.T) {
		_, err := NewStore().ExpireMark("nope", t0, retireAt)
		require.Error(t, err)
	})
}

// A wait reason change is not activity (last_event_at stays), but it does
// restart an expiry timer, so a question that turns into a review waits the
// full expiry again.
func TestStore_SetWaitReasonRestartsExpiry(t *testing.T) {
	s := NewStore()
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, s.Add(&Session{ID: "a", ShortID: "a", Slug: "a", State: protocol.StateNeedsInput,
		LastEventAt: t0, ExpireAfter: time.Minute}))
	events, cancel := collect(s)
	defer cancel()

	require.NoError(t, s.SetWaitReason("a", protocol.WaitReview))
	sum := mustGet(t, s, "a").Summary()
	require.True(t, sum.LastEventAt.Equal(t0))
	require.True(t, sum.ExpireFrom.After(t0))
	got := events()
	require.Len(t, got, 1)
	require.Equal(t, "review", got[0].Patch["wait_reason"])
	require.Contains(t, got[0].Patch, "expire_from")
}

func TestMeta_RoundTripsExpiry(t *testing.T) {
	dir := t.TempDir()
	from := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	sess := &Session{ID: "id1", ShortID: "id1", Slug: "x", State: protocol.StateDone,
		StartedAt: from, ExpireAfter: 45 * time.Minute, ExpireFrom: from}
	require.NoError(t, WriteMeta(dir, sess))
	got, err := LoadMeta(dir, sess.ID)
	require.NoError(t, err)
	require.Equal(t, 45*time.Minute, got.ExpireAfter)
	require.True(t, from.Equal(got.ExpireFrom))

	// An out-of-range expiry in meta.json is dropped, not trusted.
	sess.ExpireAfter = time.Second
	require.NoError(t, WriteMeta(dir, sess))
	got, err = LoadMeta(dir, sess.ID)
	require.NoError(t, err)
	require.Zero(t, got.ExpireAfter)
	require.True(t, got.ExpireFrom.IsZero())
}

func mustGet(t *testing.T, s *Store, id string) *Session {
	t.Helper()
	sess, ok := s.Get(id)
	require.True(t, ok)
	return sess
}
