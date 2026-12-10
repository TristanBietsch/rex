package server

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/daemon/state"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// expireT0 is the fake clock's start in startRetireServer.
var expireT0 = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

func expiringSession(id string, st protocol.State, reason string) *state.Session {
	return &state.Session{ID: id, ShortID: id, Slug: id, ToolID: "echo", State: st, WaitReason: reason,
		StartedAt: expireT0, LastEventAt: expireT0, ExpireAfter: 10 * time.Minute}
}

func TestExpireSweep_MarksIdleSettledSessionsDone(t *testing.T) {
	e := startRetireServer(t,
		expiringSession("review", protocol.StateNeedsInput, protocol.WaitReview),
		expiringSession("ended", protocol.StateDone, ""),
		expiringSession("ask", protocol.StateNeedsInput, protocol.WaitInput),
		expiringSession("busy", protocol.StateWorking, ""))
	conn, _, r := e.dial(t)

	e.clock.Advance(10*time.Minute - time.Second)
	e.srv.sweepExpired()
	for _, id := range []string{"review", "ended", "ask", "busy"} {
		sess, _ := e.store.Get(id)
		require.True(t, sess.Summary().RetireAt.IsZero(), "%s: not due yet", id)
	}

	e.clock.Advance(time.Second)
	e.srv.sweepExpired()
	now := e.clock.Now()
	for _, id := range []string{"review", "ended"} {
		sum := mustSession(t, e, id)
		require.True(t, now.Add(DefaultRetireTTL).Equal(sum.RetireAt), "%s: marked with the retire window", id)
		require.True(t, now.Equal(sum.RetiredAt), id)
		require.Zero(t, sum.ExpireAfterS, "%s: one shot", id)
		meta, err := state.LoadMeta(e.dir, id)
		require.NoError(t, err)
		require.False(t, meta.RetireAt.IsZero(), "%s: mark persisted", id)
		require.Zero(t, meta.ExpireAfter, id)
	}
	for _, id := range []string{"ask", "busy"} {
		sum := mustSession(t, e, id)
		require.True(t, sum.RetireAt.IsZero(), "%s: never expires", id)
		require.EqualValues(t, 600, sum.ExpireAfterS, "%s: expiry kept", id)
	}

	env := waitEvent(t, conn, r, func(env protocol.Envelope) bool {
		if env.Type != protocol.EventSessionUpdated {
			return false
		}
		var u protocol.SessionUpdated
		_ = json.Unmarshal(env.Data, &u)
		_, ok := u.Patch["retire_at"]
		return ok
	})
	var u protocol.SessionUpdated
	require.NoError(t, json.Unmarshal(env.Data, &u))
	for _, k := range []string{"retire_at", "retired_at", "expire_after_s", "expire_from"} {
		require.Contains(t, u.Patch, k)
	}
	require.Nil(t, u.Patch["expire_from"])
}

func TestExpireSweep_DryRunChangesNothing(t *testing.T) {
	e := startRetireServerCfg(t, func(c *Config) { c.ExpireDryRun = func() bool { return true } },
		expiringSession("a", protocol.StateDone, ""))
	e.clock.Advance(time.Hour)
	e.srv.sweepExpired()
	e.srv.sweepExpired() // logs once per deadline
	sum := mustSession(t, e, "a")
	require.True(t, sum.RetireAt.IsZero())
	require.EqualValues(t, 600, sum.ExpireAfterS)
}

func TestSetExpire_Intent(t *testing.T) {
	e := startRetireServer(t, doneSession("a"))
	conn, w, r := e.dial(t)

	code, msg := call(t, conn, w, r, protocol.IntentSetExpire, protocol.SetExpire{SessionID: "a", ExpireAfterS: 1800})
	require.Empty(t, code, msg)
	sum := mustSession(t, e, "a")
	require.EqualValues(t, 1800, sum.ExpireAfterS)
	require.True(t, e.clock.Now().Equal(sum.ExpireFrom), "timer restarts now")
	meta, err := state.LoadMeta(e.dir, "a")
	require.NoError(t, err)
	require.Equal(t, 30*time.Minute, meta.ExpireAfter, "persisted")

	code, msg = call(t, conn, w, r, protocol.IntentSetExpire, protocol.SetExpire{SessionID: "a"})
	require.Empty(t, code, msg)
	require.Zero(t, mustSession(t, e, "a").ExpireAfterS, "0 clears")

	code, _ = call(t, conn, w, r, protocol.IntentSetExpire, protocol.SetExpire{SessionID: "a", ExpireAfterS: 1})
	require.Equal(t, protocol.ErrCodeBadIntent, code)
	code, _ = call(t, conn, w, r, protocol.IntentSetExpire, protocol.SetExpire{SessionID: "a", ExpireAfterS: -5})
	require.Equal(t, protocol.ErrCodeBadIntent, code)
	code, _ = call(t, conn, w, r, protocol.IntentSetExpire, protocol.SetExpire{SessionID: "zz", ExpireAfterS: 60})
	require.Equal(t, protocol.ErrCodeUnknownSession, code)
}

func TestNewSession_ExpiryDefaultIsForFleetSessions(t *testing.T) {
	e := startRetireServerCfg(t, func(c *Config) { c.ExpireDefault = func() time.Duration { return time.Hour } })
	conn, w, r := e.dial(t)
	spawn := func(slug, fleet string, expireS int64) (string, string) {
		return call(t, conn, w, r, protocol.IntentNewSession, protocol.NewSession{
			ToolID: "echo", ModelID: "short", Slug: slug, CWD: e.dir, Fleet: fleet, ExpireAfterS: expireS})
	}
	for _, c := range []struct {
		slug, fleet string
		expireS     int64
		want        time.Duration
	}{
		{"fleet-default", "mgr-x", 0, time.Hour},
		{"no-fleet", "", 0, 0},
		{"fleet-off", "mgr-x", -1, 0},
		{"explicit", "", 120, 2 * time.Minute},
	} {
		code, msg := spawn(c.slug, c.fleet, c.expireS)
		require.Empty(t, code, msg)
		got := time.Duration(sessionBySlug(t, e, c.slug).ExpireAfterS) * time.Second
		require.Equal(t, c.want, got, c.slug)
	}
	code, _ := spawn("too-short", "", 5)
	require.Equal(t, protocol.ErrCodeBadIntent, code)
}

func mustSession(t *testing.T, e *retireEnv, id string) protocol.SessionSummary {
	t.Helper()
	sess, ok := e.store.Get(id)
	require.True(t, ok, id)
	return sess.Summary()
}

func sessionBySlug(t *testing.T, e *retireEnv, slug string) protocol.SessionSummary {
	t.Helper()
	for _, s := range e.store.Snapshot() {
		if s.Slug == slug {
			return s
		}
	}
	t.Fatalf("no session %s", slug)
	return protocol.SessionSummary{}
}
