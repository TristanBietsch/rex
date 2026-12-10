// Package state owns the in-memory session set and persistence to disk.
package state

import (
	"slices"
	"sync"
	"time"

	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// Session is the daemon's view of a live or terminated session.
type Session struct {
	ID            string
	ShortID       string
	ToolID        string
	ModelID       string
	Effort        string
	Slug          string
	Title         string
	CWD           string
	State         protocol.State
	StartedAt     time.Time
	LastEventAt   time.Time
	LastLine      string
	Description   string
	DescriptionAt time.Time
	ExitCode      *int

	// OutputBytes is the raw byte count of PTY output for this session.
	// Tokens is an approximate token count derived as OutputBytes / 4.
	// This is a rough heuristic and should not be treated as exact.
	OutputBytes int64
	Tokens      int64

	// Subagents is how many subagents the agent is running now. It is not
	// restored from meta.json: subagents do not outlive the daemon.
	Subagents int

	// PromptUndelivered is set when the first prompt was given up on (the
	// agent never looked ready). Not restored from meta.json.
	PromptUndelivered bool

	// CostUSD is the session's cost so far, nil when unknown (usage off or
	// no cost reported). Persisted in meta.json.
	CostUSD *float64

	// Prompts is how many prompts the user sent the agent (Claude Code's
	// UserPromptSubmit hook), 0 when unknown. Not restored from meta.json.
	Prompts int

	// WaitReason is why a needs_input session waits (protocol.WaitReview or
	// protocol.WaitInput), "" when unknown. Not restored from meta.json.
	WaitReason string
	// WaitingOn and WaitingSince say what a working session is blocked on
	// (protocol.WaitShell and friends) and since when. Both are zero unless
	// State is working; Store.Transition, SetExit and SetWaiting keep it so.
	// They are written to meta.json but not restored by LoadAll (a restart
	// maps a working session to crashed).
	WaitingOn    string
	WaitingSince time.Time

	// Cloud is whether the session runs in a cloud environment. Persisted in
	// meta.json.
	Cloud bool

	// Fleet optionally groups this session under a named label.
	Fleet string

	// Name is the user-chosen display label ("" = show Slug).
	Name string

	// RetireAt is when a marked-done session gets cleared (zero = not marked).
	RetireAt time.Time

	// RetiredAt is when the user marked it done (zero = not marked, or a
	// legacy mark persisted before this field existed).
	RetiredAt time.Time

	// ExpireAfter is the session's expiry (zero = none) and ExpireFrom when
	// its timer was last restarted (see protocol.SessionSummary.ExpireDeadline).
	// Both persisted in meta.json.
	ExpireAfter time.Duration
	ExpireFrom  time.Time

	// WorkingSince is when the current working stretch began (zero unless
	// State is working). Maintained by Store.Transition.
	WorkingSince time.Time

	// EndedAt is the first time State became terminal (zero while live). It
	// is never moved later, and cleared when the session goes live again.
	EndedAt time.Time

	// ResumeID is the agent's own conversation id (valid per
	// protocol.ValidResumeID, lowercase), or "" when unknown.
	ResumeID string

	// TrustFolder is whether the folder was trusted for this session when
	// it was created (NewSession.TrustFolder). Resume applies it again.
	TrustFolder bool

	// Skills are the library skills staged for this session
	// (NewSession.Skills). Resume loads them again.
	Skills []string

	// LoopID and LoopIter name the loop that owns the session and its turn
	// in progress ("" and 0 for an ordinary session).
	LoopID   string
	LoopIter int

	// WorkspaceID is the workspace the daemon found around the session's
	// CWD at spawn ("" for none). Never taken from a client.
	WorkspaceID string

	// AuditWritten is whether the current run's audit record was written. It
	// is persisted in meta.json (so a restart does not write it twice) but
	// is not part of the wire summary, and it clears when the session goes
	// live again, so a resumed session writes a new record at its next end.
	AuditWritten bool

	// RequestedBy is who started this run (NewSession, or the Resume that
	// respawned it), nil when unknown. Persisted in meta.json, never sent to
	// clients; use SetRequestedBy and Requester once the session is shared.
	RequestedBy *Requester

	// Internal — not serialized to summary.
	mu sync.Mutex
	// auditMu makes the audit write for one session run one at a time.
	auditMu sync.Mutex
	// auditFirst and auditPrompt are the initial prompt's first line and,
	// when the audit_full_prompt setting was on at spawn, the whole prompt.
	// Memory only: never persisted, never sent to clients.
	auditFirst, auditPrompt string
	// reaping is set once the retire sweep has claimed the session for
	// deletion; Unretire is refused from then on.
	reaping bool
	// deleting is set when teardown starts, before the supervisor is stopped.
	// Transition refuses terminal states from then on, so the supervisor's
	// exit can never broadcast failed/done for a session being deleted.
	deleting bool
	// removed is set when the session leaves the store; WriteMeta skips
	// removed sessions so a late write can't resurrect a deleted session.
	removed bool
	// metaMu serializes meta.json writes and the directory removal so writers
	// can't interleave temp files or recreate the dir after delete.
	metaMu sync.Mutex
	// screen is the readable text of the agent's current virtual terminal
	// screen (chrome filtered). Feeds the summarizer; never persisted.
	screen string
}

// expireViewLocked is the part of the summary the expiry rules read
// (protocol.SessionSummary.ExpireArmed and ExpireDeadline). Caller holds s.mu.
func (s *Session) expireViewLocked() protocol.SessionSummary {
	return protocol.SessionSummary{
		State: s.State, WaitReason: s.WaitReason, RetireAt: s.RetireAt, LoopID: s.LoopID,
		LastEventAt: s.LastEventAt, ExpireAfterS: int64(s.ExpireAfter / time.Second), ExpireFrom: s.ExpireFrom,
	}
}

// Summary copies the session into a wire-friendly SessionSummary.
func (s *Session) Summary() protocol.SessionSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	return protocol.SessionSummary{
		ID:                s.ID,
		ShortID:           s.ShortID,
		ToolID:            s.ToolID,
		ModelID:           s.ModelID,
		Effort:            s.Effort,
		Slug:              s.Slug,
		Title:             s.Title,
		CWD:               s.CWD,
		State:             s.State,
		StartedAt:         s.StartedAt,
		LastEventAt:       s.LastEventAt,
		LastLine:          s.LastLine,
		Description:       s.Description,
		DescriptionAt:     s.DescriptionAt,
		ExitCode:          s.ExitCode,
		Tokens:            s.Tokens,
		OutputBytes:       s.OutputBytes,
		Subagents:         s.Subagents,
		PromptUndelivered: s.PromptUndelivered,
		CostUSD:           copyFloat(s.CostUSD),
		Prompts:           s.Prompts,
		WaitReason:        s.WaitReason,
		WaitingOn:         s.WaitingOn,
		WaitingSince:      s.WaitingSince,
		Cloud:             s.Cloud,
		Fleet:             s.Fleet,
		Name:              s.Name,
		RetireAt:          s.RetireAt,
		RetiredAt:         s.RetiredAt,
		ExpireAfterS:      int64(s.ExpireAfter / time.Second),
		ExpireFrom:        s.ExpireFrom,
		WorkingSince:      s.WorkingSince,
		EndedAt:           s.EndedAt,
		ResumeID:          s.ResumeID,
		TrustFolder:       s.TrustFolder,
		Skills:            slices.Clone(s.Skills),
		LoopID:            s.LoopID,
		LoopIter:          s.LoopIter,
		WorkspaceID:       s.WorkspaceID,
	}
}

// IsTerminal reports whether st is done, failed or crashed.
func IsTerminal(st protocol.State) bool { return isTerminal(st) }

// isTerminal reports whether st is a state a session does not leave on its own.
func isTerminal(st protocol.State) bool {
	switch st {
	case protocol.StateDone, protocol.StateFailed, protocol.StateCrashed:
		return true
	case protocol.StateQueued, protocol.StateWorking, protocol.StateNeedsInput:
		return false
	}
	return false
}

// noteStateLocked updates EndedAt for a move to newState at now and returns
// the patch entries to broadcast: ended_at (the value) when newState is
// terminal, ended_at: nil when it clears a recorded end, else nil. The first
// terminal time is kept. Caller holds s.mu.
func (s *Session) noteStateLocked(newState protocol.State, now time.Time) map[string]any {
	if isTerminal(newState) {
		if s.EndedAt.IsZero() {
			s.EndedAt = now
		}
		return map[string]any{"ended_at": s.EndedAt}
	}
	if !s.EndedAt.IsZero() {
		s.EndedAt = time.Time{}
		s.AuditWritten = false // a new run; its end gets its own record
		return map[string]any{"ended_at": nil}
	}
	return nil
}

// SetExit records how the child exited (state + optional exit code) under
// the session lock. The supervisor calls it before persisting final meta.
// The exit is real activity, so it bumps LastEventAt (the session's end).
func (s *Session) SetExit(final protocol.State, code *int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.State = final
	if code != nil {
		c := *code
		s.ExitCode = &c
	}
	if final != protocol.StateWorking {
		s.WorkingSince = time.Time{}
		s.WaitingOn, s.WaitingSince = "", time.Time{}
	}
	now := time.Now().UTC()
	s.noteStateLocked(final, now)
	s.LastEventAt = now
}

func (s *Session) isRemoved() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.removed
}

// SetAuditText keeps the initial prompt for the audit trail: its first line
// and (possibly "") the whole prompt. It lives in memory only.
func (s *Session) SetAuditText(first, full string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auditFirst, s.auditPrompt = first, full
}

// AuditText returns what SetAuditText stored.
func (s *Session) AuditText() (first, full string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.auditFirst, s.auditPrompt
}

// AuditOnce runs write unless this run's audit record is already written.
// Callers for one session run one after another, so a second caller sees
// the first one's result. The run counts as written only when write
// returns nil. wrote reports whether write ran and succeeded.
func (s *Session) AuditOnce(write func() error) (wrote bool, err error) {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	if s.AuditIsWritten() {
		return false, nil
	}
	if err := write(); err != nil {
		return false, err
	}
	s.mu.Lock()
	s.AuditWritten = true
	s.mu.Unlock()
	return true, nil
}

// AuditIsWritten reports whether the current run's record was written.
func (s *Session) AuditIsWritten() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.AuditWritten
}

// copyFloat returns a pointer to a copy of *p (nil stays nil), so a summary
// never aliases the session's value.
func copyFloat(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
