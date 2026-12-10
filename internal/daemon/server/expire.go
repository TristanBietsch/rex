package server

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// An expiry marks a session done, as Retire does, once it has been settled
// and unchanged for its expiry (protocol.SessionSummary.ExpireArmed and
// ExpireDeadline). The retire reaper then clears it after the usual retire
// window. Expiry itself never deletes anything.

// sweepExpired marks done every session whose expiry is due. It runs in the
// retire reaper, before sweepRetired, and pauses with it during a hot
// restart.
func (s *Server) sweepExpired() {
	if s.hotActive.Load() {
		return
	}
	now := s.now().Round(0).UTC()
	dry := s.cfg.ExpireDryRun != nil && s.cfg.ExpireDryRun()
	for _, sum := range s.cfg.Store.Snapshot() {
		if !sum.ExpireArmed() || sum.ExpireDeadline().After(now) {
			continue
		}
		if dry {
			s.noteExpireDryRun(sum, now)
			continue
		}
		s.expire(sum.ID, now)
	}
}

// expire marks one due session done. The store re-checks the timer under
// the session lock, so a session that changed since the snapshot is left.
func (s *Server) expire(id string, now time.Time) {
	sess, ok := s.cfg.Store.Get(id)
	if !ok {
		return
	}
	before := sess.Summary()
	retireAt := now.Add(s.RetireDefaultTTL())
	marked, err := s.cfg.Store.ExpireMark(id, now, retireAt)
	if err != nil || !marked {
		return
	}
	s.commit(sess, map[string]any{"retire_at": retireAt, "retired_at": now, "expire_after_s": 0, "expire_from": nil})
	slog.Info("expire: idle; marked done", "session", id, "slug", before.Slug, "fleet", before.Fleet,
		"state", before.State, "wait_reason", before.WaitReason,
		"overdue_ms", now.Sub(before.ExpireDeadline()).Milliseconds(),
		"expire_after_s", before.ExpireAfterS, "retire_at", retireAt)
}

// noteExpireDryRun logs once per deadline what the sweep would have done.
func (s *Server) noteExpireDryRun(sum protocol.SessionSummary, now time.Time) {
	deadline := sum.ExpireDeadline()
	s.expireDryMu.Lock()
	defer s.expireDryMu.Unlock()
	if s.expireDryLogged == nil {
		s.expireDryLogged = map[string]time.Time{}
	}
	if s.expireDryLogged[sum.ID].Equal(deadline) {
		return
	}
	s.expireDryLogged[sum.ID] = deadline
	slog.Info("expire: dry run; would mark done", "session", sum.ID, "slug", sum.Slug, "fleet", sum.Fleet,
		"state", sum.State, "expire_after_s", sum.ExpireAfterS, "overdue_ms", now.Sub(deadline).Milliseconds())
}

// newSessionExpiry resolves NewSession.ExpireAfterS: positive is explicit
// (checked), negative is none, 0 is the expire_after_minutes default for a
// session in a fleet and none otherwise.
func (s *Server) newSessionExpiry(p protocol.NewSession) (time.Duration, error) {
	switch {
	case p.ExpireAfterS < 0:
		return 0, nil
	case p.ExpireAfterS > 0:
		d := time.Duration(p.ExpireAfterS) * time.Second
		if !protocol.ValidExpireAfter(d) {
			return 0, errExpireRange
		}
		return d, nil
	case p.Fleet != "" && s.cfg.ExpireDefault != nil:
		if d := s.cfg.ExpireDefault(); protocol.ValidExpireAfter(d) {
			return d, nil
		}
	}
	return 0, nil
}

var errExpireRange = fmt.Errorf("expire_after_s out of range (%s..%s)", protocol.MinExpireAfter, protocol.MaxExpireAfter)

func handleSetExpire(c *client, env protocol.Envelope) (outcome, error) {
	p, err := decodeSessionIntent(env, func(p protocol.SetExpire) string { return p.SessionID })
	if err != nil {
		return outcome{}, err
	}
	after := time.Duration(p.ExpireAfterS) * time.Second
	if p.ExpireAfterS != 0 && !protocol.ValidExpireAfter(after) {
		return outcome{}, replyErr(protocol.ErrCodeBadIntent, errExpireRange)
	}
	srv := c.srv
	sess, ok := srv.cfg.Store.Get(p.SessionID)
	if !ok {
		return outcome{}, replyMsg(protocol.ErrCodeUnknownSession, "session not found")
	}
	now := srv.now().Round(0).UTC()
	changed, err := srv.cfg.Store.SetExpire(p.SessionID, after, now)
	if err != nil {
		return outcome{}, replyErr(protocol.ErrCodeUnknownSession, err)
	}
	var from any
	if after > 0 {
		from = now
	}
	// Broadcast even when unchanged: the CLI waits on the patch.
	srv.commit(sess, map[string]any{"expire_after_s": p.ExpireAfterS, "expire_from": from})
	sum := sess.Summary()
	slog.Info("expire: set", "session", p.SessionID, "slug", sum.Slug, "fleet", sum.Fleet,
		"expire_after_s", p.ExpireAfterS, "changed", changed, "req_id", env.ID)
	return outcome{sessionID: p.SessionID}, nil
}
