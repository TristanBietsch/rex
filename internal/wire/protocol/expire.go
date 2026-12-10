package protocol

import "time"

// Expiry bounds (SessionSummary.ExpireAfterS, NewSession.ExpireAfterS,
// SetExpire). The same as the retire ttl bounds.
const (
	MinExpireAfter = 10 * time.Second
	MaxExpireAfter = 365 * 24 * time.Hour
)

// ValidExpireAfter reports whether d is an expiry the daemon accepts.
func ValidExpireAfter(d time.Duration) bool { return d >= MinExpireAfter && d <= MaxExpireAfter }

// ExpireDeadline is when the session's expiry fires if nothing changes:
// ExpireAfterS after the later of LastEventAt and ExpireFrom. Zero when the
// session has no expiry. It is the one definition the daemon and the CLI
// share.
func (s SessionSummary) ExpireDeadline() time.Time {
	if s.ExpireAfterS <= 0 {
		return time.Time{}
	}
	from := s.LastEventAt
	if s.ExpireFrom.After(from) {
		from = s.ExpireFrom
	}
	return from.Add(time.Duration(s.ExpireAfterS) * time.Second)
}

// ExpireArmed reports whether the expiry timer runs: an expiry is set, the
// session is not marked done or owned by a loop, and it is settled (waiting
// for review, or exited). A busy session, one asking a question and one
// whose wait reason is unknown never expire.
func (s SessionSummary) ExpireArmed() bool {
	if s.ExpireAfterS <= 0 || !s.RetireAt.IsZero() || s.LoopID != "" {
		return false
	}
	switch s.State {
	case StateNeedsInput:
		return s.WaitReason == WaitReview
	case StateDone, StateFailed, StateCrashed:
		return true
	case StateQueued, StateWorking:
	}
	return false
}

// ExpiresIn is the time left at now before the expiry fires (0 when
// overdue); ok is false when the timer is not armed.
func (s SessionSummary) ExpiresIn(now time.Time) (left time.Duration, ok bool) {
	if !s.ExpireArmed() {
		return 0, false
	}
	return max(s.ExpireDeadline().Sub(now), 0), true
}
