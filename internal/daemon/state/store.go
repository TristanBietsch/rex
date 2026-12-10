package state

import (
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// EventKind classifies a store event.
type EventKind int

const (
	EventAdded EventKind = iota
	EventUpdated
	EventRemoved
	// EventReopened follows a successful Reopen: the session starts a new
	// run. It carries no patch; clients learn of it from the caller's own
	// broadcast, so wire subscribers ignore this kind.
	EventReopened
)

// Event is what subscribers receive on every change.
type Event struct {
	Kind      EventKind
	SessionID string
	NewState  *protocol.State          // set on Updated when state changed
	Patch     map[string]any           // set on Updated for arbitrary field changes
	Summary   *protocol.SessionSummary // set on Added
	Reason    string                   // set on Removed (protocol.Removed*)
}

// ErrReaping is returned by ClearRetire once the retire sweep has claimed the
// session: the undo lost the race and the session is being cleared.
var ErrReaping = errors.New(protocol.MsgClearing)

// Store is the central session table.
type Store struct {
	mu          sync.RWMutex
	sessions    map[string]*Session
	byShortID   map[string]string // short_id -> id
	subscribers Subs[func(Event)]
	subsMu      sync.RWMutex
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{
		sessions:  make(map[string]*Session),
		byShortID: make(map[string]string),
	}
}

// SlugTakenError reports a slug already held by another session in the store.
// Slugs are selectors, so every session in the store (any state) holds its
// slug until it is removed.
type SlugTakenError struct {
	Slug    string
	ID      string // holder's full id
	ShortID string // holder's short id
}

func (e *SlugTakenError) Error() string {
	return fmt.Sprintf("slug %q already in use by %s", e.Slug, e.ShortID)
}

// slugHolderLocked returns the first session other than exceptID whose slug
// is slug. Caller holds s.mu (read or write); lock order is s.mu -> sess.mu.
func (s *Store) slugHolderLocked(slug, exceptID string) *Session {
	for id, other := range s.sessions {
		if id == exceptID {
			continue
		}
		other.mu.Lock()
		held := other.Slug == slug
		other.mu.Unlock()
		if held {
			return other
		}
	}
	return nil
}

// Add inserts a session. Errors if the ID is taken. It does not check slug
// uniqueness: the daemon uses it to restore sessions from disk, where older
// versions may have left duplicate slugs. New sessions go through AddUnique.
func (s *Store) Add(sess *Session) error {
	s.mu.Lock()
	if _, exists := s.sessions[sess.ID]; exists {
		s.mu.Unlock()
		return fmt.Errorf("session %s already exists", sess.ID)
	}
	s.sessions[sess.ID] = sess
	s.byShortID[sess.ShortID] = sess.ID
	sum := sess.Summary()
	s.mu.Unlock()

	s.broadcast(Event{Kind: EventAdded, SessionID: sess.ID, Summary: &sum})
	return nil
}

// NameTakenError reports a display name already held by another session in
// the store, compared with protocol.SameSessionName. Every session in the
// store (any state, marked done or not) holds its name until it is removed.
type NameTakenError struct {
	Name    string // the holder's stored name
	ID      string // holder's full id
	ShortID string // holder's short id
}

func (e *NameTakenError) Error() string {
	return fmt.Sprintf("name %q already in use by %s", e.Name, e.ShortID)
}

// nameTakenLocked returns a *NameTakenError for the first session other than
// exceptID whose name has key (a protocol.SessionNameKey), or nil. An empty
// key never conflicts. Caller holds s.mu; lock order is s.mu -> sess.mu.
func (s *Store) nameTakenLocked(key, exceptID string) error {
	if key == "" {
		return nil
	}
	for id, other := range s.sessions {
		if id == exceptID {
			continue
		}
		other.mu.Lock()
		name := other.Name
		other.mu.Unlock()
		if name != "" && protocol.SessionNameKey(name) == key {
			return &NameTakenError{Name: name, ID: other.ID, ShortID: other.ShortID}
		}
	}
	return nil
}

// checkNewLocked is the uniqueness check of AddUnique: the slug first, then
// the name. Caller holds s.mu.
func (s *Store) checkNewLocked(id, slug, name string) error {
	if holder := s.slugHolderLocked(slug, id); holder != nil {
		return &SlugTakenError{Slug: slug, ID: holder.ID, ShortID: holder.ShortID}
	}
	return s.nameTakenLocked(protocol.SessionNameKey(name), id)
}

// CheckNew returns the *SlugTakenError or *NameTakenError AddUnique would
// return for a new session with slug and name right now, or nil. It is a
// cheap early answer for a spawn; only AddUnique's own check is authoritative.
func (s *Store) CheckNew(slug, name string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.checkNewLocked("", slug, name)
}

// AddUnique inserts a session like Add but rejects a slug (*SlugTakenError)
// or a display name (*NameTakenError) any session in the store already uses;
// the slug is checked first. The check and the insert happen under one lock,
// so concurrent spawns cannot both claim a slug or a name.
func (s *Store) AddUnique(sess *Session) error {
	s.mu.Lock()
	if _, exists := s.sessions[sess.ID]; exists {
		s.mu.Unlock()
		return fmt.Errorf("session %s already exists", sess.ID)
	}
	if err := s.checkNewLocked(sess.ID, sess.Slug, sess.Name); err != nil {
		s.mu.Unlock()
		return err
	}
	s.sessions[sess.ID] = sess
	s.byShortID[sess.ShortID] = sess.ID
	sum := sess.Summary()
	s.mu.Unlock()

	s.broadcast(Event{Kind: EventAdded, SessionID: sess.ID, Summary: &sum})
	return nil
}

// DuplicateSlugs maps each slug held by more than one session to the short
// ids holding it. Only sessions restored from disk can produce duplicates.
func (s *Store) DuplicateSlugs() map[string][]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	holders := make(map[string][]string)
	for _, sess := range s.sessions {
		sess.mu.Lock()
		holders[sess.Slug] = append(holders[sess.Slug], sess.ShortID)
		sess.mu.Unlock()
	}
	for slug, shorts := range holders {
		if len(shorts) < 2 {
			delete(holders, slug)
		}
	}
	return holders
}

// DuplicateNames maps each display-name key (protocol.SessionNameKey) held
// by more than one session to the short ids holding it. Only sessions
// restored from disk (older daemons) can produce duplicates; the store keeps
// them as they are.
func (s *Store) DuplicateNames() map[string][]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	holders := make(map[string][]string)
	for _, sess := range s.sessions {
		sess.mu.Lock()
		key := protocol.SessionNameKey(sess.Name)
		sess.mu.Unlock()
		if key != "" {
			holders[key] = append(holders[key], sess.ShortID)
		}
	}
	for key, shorts := range holders {
		if len(shorts) < 2 {
			delete(holders, key)
		}
	}
	return holders
}

// Get returns a session by full id.
func (s *Store) Get(id string) (*Session, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sess, ok := s.sessions[id]
	return sess, ok
}

// CurrentState returns the session's current state under the appropriate locks.
// Returns ("", false) if the session doesn't exist.
func (s *Store) CurrentState(id string) (protocol.State, bool) {
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return "", false
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return sess.State, true
}

// GetByShortID returns a session by its 4-char short id (or extended).
func (s *Store) GetByShortID(short string) (*Session, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.byShortID[short]
	if !ok {
		return nil, false
	}
	return s.sessions[id], true
}

// TakenShortIDs returns a copy of short ids currently in use (for disambiguation on spawn).
func (s *Store) TakenShortIDs() map[string]struct{} {
	s.mu.RLock()
	defer s.mu.RUnlock()
	taken := make(map[string]struct{}, len(s.byShortID))
	for short := range s.byShortID {
		taken[short] = struct{}{}
	}
	return taken
}

// All returns a snapshot of every session (pointer values; do not mutate without locking).
func (s *Store) All() []*Session {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		out = append(out, sess)
	}
	return out
}

// Snapshot returns wire-shaped summaries for every session.
func (s *Store) Snapshot() []protocol.SessionSummary {
	all := s.All()
	out := make([]protocol.SessionSummary, len(all))
	for i, sess := range all {
		out[i] = sess.Summary()
	}
	return out
}

// Remove deletes a session (reason "user") and emits.
func (s *Store) Remove(id string) error {
	return s.RemoveWithReason(id, protocol.RemovedByUser)
}

// RemoveWithReason deletes a session, marks it removed so later WriteMeta
// calls skip it, and emits a Removed event carrying reason.
func (s *Store) RemoveWithReason(id, reason string) error {
	s.mu.Lock()
	sess, ok := s.sessions[id]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("session %s not found", id)
	}
	delete(s.sessions, id)
	delete(s.byShortID, sess.ShortID)
	sess.mu.Lock()
	sess.removed = true
	sess.mu.Unlock()
	s.mu.Unlock()

	s.broadcast(Event{Kind: EventRemoved, SessionID: id, Reason: reason})
	return nil
}

// ErrDeleting is Transition's refusal of a terminal state for a session whose
// teardown has begun.
var ErrDeleting = errors.New("session is being deleted")

// BeginDelete marks a session as being deleted. It must run before the
// supervisor is stopped: from then on Transition (under the session lock)
// refuses terminal states, so no failed/done patch can be broadcast.
func (s *Store) BeginDelete(id string) {
	if sess, ok := s.Get(id); ok {
		sess.mu.Lock()
		sess.deleting = true
		sess.mu.Unlock()
	}
}

// Transition changes a session's state and emits.
func (s *Store) Transition(id string, newState protocol.State) error {
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("session %s not found", id)
	}
	now := time.Now().UTC()
	patch := map[string]any{"state": newState, "last_event_at": now}
	sess.mu.Lock()
	if sess.deleting && isTerminal(newState) {
		sess.mu.Unlock()
		return ErrDeleting
	}
	switch {
	case newState == protocol.StateWorking && sess.WorkingSince.IsZero():
		sess.WorkingSince = now
		patch["working_since"] = now
	case newState != protocol.StateWorking && !sess.WorkingSince.IsZero():
		sess.WorkingSince = time.Time{}
		patch["working_since"] = nil
	}
	// SetExit (the supervisor's exit paths) clears WorkingSince before it
	// calls Transition, so the case above sees nothing to clear. A terminal
	// change still tells clients the stretch is over.
	if isTerminal(newState) {
		if _, ok := patch["working_since"]; !ok {
			patch["working_since"] = nil
		}
	}
	// SetExit clears the wait before it calls Transition (see WorkingSince),
	// so a terminal change always tells clients the wait is over.
	if newState != protocol.StateWorking && (sess.WaitingOn != "" || isTerminal(newState)) {
		sess.WaitingOn, sess.WaitingSince = "", time.Time{}
		patch["waiting_on"], patch["waiting_since"] = nil, nil
	}
	maps.Copy(patch, sess.noteStateLocked(newState, now))
	sess.State = newState
	sess.LastEventAt = now
	sess.mu.Unlock()

	ns := newState
	s.broadcast(Event{
		Kind:      EventUpdated,
		SessionID: id,
		NewState:  &ns,
		Patch:     patch,
	})
	return nil
}

// SetName sets the user display name ("" clears it). It does not touch
// LastEventAt: a label edit is not session activity. Returns whether the
// value changed. It does not broadcast: the caller persists meta first and
// then calls BroadcastPatch, so a client reacting to the event reads the new
// value from disk.
//
// A name another session holds (protocol.SameSessionName) is rejected with
// *NameTakenError; the check and the write happen under s.mu, so two
// SetName or AddUnique calls cannot both claim it. A name equal to the
// session's own current one (a case or whitespace change) is always
// accepted, even when a session restored from an older daemon shares it.
func (s *Store) SetName(id, name string) (changed bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return false, fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	cur := sess.Name
	sess.mu.Unlock()
	if key := protocol.SessionNameKey(name); key != protocol.SessionNameKey(cur) {
		if err := s.nameTakenLocked(key, id); err != nil {
			return false, err
		}
	}
	sess.mu.Lock()
	changed = sess.Name != name
	sess.Name = name
	sess.mu.Unlock()
	return changed, nil
}

// SetRetire marks a session done at markedAt, to be cleared at at. If it is
// already marked the original deadline is kept and changed is false. Like
// SetName it does not broadcast; the caller persists then broadcasts
// {"retire_at": at, "retired_at": markedAt}.
func (s *Store) SetRetire(id string, at, markedAt time.Time) (changed bool, err error) {
	sess, ok := s.Get(id)
	if !ok {
		return false, fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	if !sess.RetireAt.IsZero() {
		sess.mu.Unlock()
		return false, nil
	}
	sess.RetireAt = at
	sess.RetiredAt = markedAt
	sess.mu.Unlock()
	return true, nil
}

// ClearRetire cancels a pending retire. Returns ErrReaping when the sweep has
// already claimed the session, and changed=false when it wasn't marked. The
// caller persists then broadcasts {"retire_at": nil, "retired_at": nil}.
func (s *Store) ClearRetire(id string) (changed bool, err error) {
	sess, ok := s.Get(id)
	if !ok {
		return false, fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	if sess.reaping {
		sess.mu.Unlock()
		return false, ErrReaping
	}
	if sess.RetireAt.IsZero() {
		sess.mu.Unlock()
		return false, nil
	}
	sess.RetireAt = time.Time{}
	sess.RetiredAt = time.Time{}
	sess.mu.Unlock()
	return true, nil
}

// ErrNotExited is returned by Reopen for a session that is not done, failed
// or crashed.
var ErrNotExited = errors.New("session has not exited")

// Reopen turns an exited (done, failed or crashed) session back into a queued
// one so a respawn can reuse its row: State=queued, LastEventAt=now, and
// EndedAt, ExitCode, RetireAt and RetiredAt cleared. StartedAt, tokens,
// description and slug stay. It refuses a live session (ErrNotExited), a
// session the retire sweep has claimed (ErrReaping, atomic with the claim)
// and one that is gone. Like SetRetire it does not broadcast: the caller
// persists meta, then broadcasts
// {state, last_event_at, ended_at: nil, exit_code: nil, retire_at: nil, retired_at: nil}.
// It does send subscribers an EventReopened (no patch) once the row is live,
// which is how in-process features (the summarizer) learn a new run began.
func (s *Store) Reopen(id string) error {
	if err := s.reopen(id); err != nil {
		return err
	}
	s.broadcast(Event{Kind: EventReopened, SessionID: id})
	return nil
}

func (s *Store) reopen(id string) error {
	sess, ok := s.Get(id)
	if !ok {
		return fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	switch {
	case sess.removed:
		return fmt.Errorf("session %s not found", id)
	case sess.reaping:
		return ErrReaping
	case !isTerminal(sess.State):
		return ErrNotExited
	}
	sess.State = protocol.StateQueued
	sess.LastEventAt = time.Now().UTC()
	sess.EndedAt = time.Time{}
	sess.ExitCode = nil
	sess.RetireAt = time.Time{}
	sess.RetiredAt = time.Time{}
	// A new run: its end gets its own audit record, and it records no
	// prompt (the daemon no longer has the first run's).
	sess.AuditWritten = false
	sess.auditFirst, sess.auditPrompt = "", ""
	return nil
}

// ReleaseReaping gives back the retire sweep's claim on a session whose
// deletion was abandoned, so a later sweep claims it again.
func (s *Store) ReleaseReaping(id string) {
	if sess, ok := s.Get(id); ok {
		sess.mu.Lock()
		sess.reaping = false
		sess.deleting = false
		sess.mu.Unlock()
	}
}

// RetireCandidate is a marked session whose deadline has passed.
type RetireCandidate struct {
	ID       string
	State    protocol.State
	RetireAt time.Time
}

// ClaimExpired claims every marked session whose deadline is at or before
// now and which is not busy (working or queued — those wait until they
// settle). Claiming is atomic with ClearRetire under the session lock, so an
// undo either wins before the claim or fails with ErrReaping after it. Each
// session is claimed at most once. Busy-but-expired sessions are returned in
// waiting so the caller can log them.
func (s *Store) ClaimExpired(now time.Time) (claimed []RetireCandidate, waiting []RetireCandidate) {
	for _, sess := range s.All() {
		sess.mu.Lock()
		if sess.reaping || sess.RetireAt.IsZero() || sess.RetireAt.After(now) {
			sess.mu.Unlock()
			continue
		}
		c := RetireCandidate{ID: sess.ID, State: sess.State, RetireAt: sess.RetireAt}
		if sess.State == protocol.StateWorking || sess.State == protocol.StateQueued {
			sess.mu.Unlock()
			waiting = append(waiting, c)
			continue
		}
		sess.reaping = true
		sess.mu.Unlock()
		claimed = append(claimed, c)
	}
	return claimed, waiting
}

// BroadcastPatch emits a SessionUpdated event with an arbitrary patch. The
// caller is responsible for having applied the change to the session first.
func (s *Store) BroadcastPatch(id string, patch map[string]any) {
	s.broadcast(Event{Kind: EventUpdated, SessionID: id, Patch: patch})
}

// UpdateTokens increments the session's OutputBytes by deltaBytes and recomputes
// Tokens = OutputBytes / 4 (approximate heuristic).
// Returns the new token count, the new raw output byte count, and any error.
// Callers should emit a SessionUpdated patch when tokens cross a threshold.
func (s *Store) UpdateTokens(id string, deltaBytes int64) (tokens, outputBytes int64, err error) {
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return 0, 0, fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	sess.OutputBytes += deltaBytes
	sess.Tokens = sess.OutputBytes / 4
	tokens = sess.Tokens
	outputBytes = sess.OutputBytes
	sess.mu.Unlock()
	return tokens, outputBytes, nil
}

// BroadcastTokenPatch emits a SessionUpdated event for the token/output_bytes fields.
func (s *Store) BroadcastTokenPatch(id string, tokens, outputBytes int64) {
	s.BroadcastPatch(id, map[string]any{"tokens": tokens, "output_bytes": outputBytes})
}

// SetResumeID records the agent's conversation id (lowercased) and reports
// whether it changed. It does not broadcast: the caller persists meta.json
// first and then sends the resume_id patch (BroadcastPatch), so a client that
// reads meta.json after the patch sees the id. It is not activity:
// last_event_at is left alone. An id that fails protocol.ValidResumeID is an
// error: ids end up on an argv.
func (s *Store) SetResumeID(id, resumeID string) (bool, error) {
	norm, ok := protocol.NormalizeResumeID(resumeID)
	if !ok {
		return false, fmt.Errorf("invalid resume id %q", resumeID)
	}
	s.mu.RLock()
	sess, found := s.sessions[id]
	s.mu.RUnlock()
	if !found {
		return false, fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.ResumeID == norm {
		return false, nil
	}
	sess.ResumeID = norm
	return true, nil
}

// SetSubagents records how many subagents a session's agent is running and
// broadcasts a change. It is not activity: last_event_at is left alone.
func (s *Store) SetSubagents(id string, n int) error {
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	if sess.Subagents == n {
		sess.mu.Unlock()
		return nil
	}
	sess.Subagents = n
	sess.mu.Unlock()
	s.broadcast(Event{Kind: EventUpdated, SessionID: id, Patch: map[string]any{"subagents": n}})
	return nil
}

// SetPromptUndelivered marks a session whose first prompt was given up on
// and broadcasts it once.
func (s *Store) SetPromptUndelivered(id string) error {
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	if sess.PromptUndelivered {
		sess.mu.Unlock()
		return nil
	}
	sess.PromptUndelivered = true
	sess.mu.Unlock()
	s.broadcast(Event{Kind: EventUpdated, SessionID: id, Patch: map[string]any{"prompt_undelivered": true}})
	return nil
}

// SetCost records what a session has cost so far and broadcasts a change. It
// is not activity: last_event_at is left alone.
func (s *Store) SetCost(id string, usd float64) error {
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	if sess.CostUSD != nil && *sess.CostUSD == usd {
		sess.mu.Unlock()
		return nil
	}
	sess.CostUSD = &usd
	sess.mu.Unlock()
	s.broadcast(Event{Kind: EventUpdated, SessionID: id, Patch: map[string]any{"cost_usd": usd}})
	return nil
}

// SetPrompts records how many prompts the user sent a session's agent and
// broadcasts a change. It is not activity: last_event_at is left alone.
func (s *Store) SetPrompts(id string, n int) error {
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	if sess.Prompts == n {
		sess.mu.Unlock()
		return nil
	}
	sess.Prompts = n
	sess.mu.Unlock()
	s.broadcast(Event{Kind: EventUpdated, SessionID: id, Patch: map[string]any{"prompts": n}})
	return nil
}

// SetWaitReason records why a needs_input session waits (protocol.WaitReview,
// protocol.WaitInput, or "" for unknown or none) and broadcasts a change. It
// is not activity: last_event_at is left alone. It does restart an expiry
// timer (expire_from), so a question that turns into a review waits a full
// expiry again.
func (s *Store) SetWaitReason(id, reason string) error {
	switch reason {
	case "", protocol.WaitReview, protocol.WaitInput:
	default:
		return fmt.Errorf("invalid wait reason %q", reason)
	}
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	if sess.WaitReason == reason {
		sess.mu.Unlock()
		return nil
	}
	sess.WaitReason = reason
	patch := map[string]any{"wait_reason": reason}
	if sess.ExpireAfter > 0 {
		sess.ExpireFrom = time.Now().UTC()
		patch["expire_from"] = sess.ExpireFrom
	}
	sess.mu.Unlock()
	s.broadcast(Event{Kind: EventUpdated, SessionID: id, Patch: patch})
	return nil
}

// SetExpire sets the session's expiry (0 clears it) and restarts its timer
// at now. changed is false only when clearing an expiry that was not set.
// Like SetRetire it does not broadcast: the caller persists, then
// broadcasts {"expire_after_s": n, "expire_from": now or nil}.
func (s *Store) SetExpire(id string, after time.Duration, now time.Time) (changed bool, err error) {
	sess, ok := s.Get(id)
	if !ok {
		return false, fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if after <= 0 {
		changed = sess.ExpireAfter > 0
		sess.ExpireAfter, sess.ExpireFrom = 0, time.Time{}
		return changed, nil
	}
	sess.ExpireAfter, sess.ExpireFrom = after, now
	return true, nil
}

// ExpireMark marks the session done (retire_at = retireAt, retired_at =
// now) when its expiry is armed and due at now, and clears the expiry (it
// fires once). The check and the mark happen under the session lock, so a
// session that changed since the caller looked is not marked. Like SetRetire
// it does not broadcast: the caller persists, then broadcasts
// {"retire_at", "retired_at", "expire_after_s": 0, "expire_from": nil}.
func (s *Store) ExpireMark(id string, now, retireAt time.Time) (marked bool, err error) {
	sess, ok := s.Get(id)
	if !ok {
		return false, fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.reaping || sess.deleting || sess.removed {
		return false, nil
	}
	v := sess.expireViewLocked()
	if !v.ExpireArmed() || v.ExpireDeadline().After(now) {
		return false, nil
	}
	sess.RetireAt, sess.RetiredAt = retireAt, now
	sess.ExpireAfter, sess.ExpireFrom = 0, time.Time{}
	return true, nil
}

// SetLoop records the loop that owns a session and its turn in progress, and
// broadcasts a change. It is not activity: last_event_at is left alone.
func (s *Store) SetLoop(id, loopID string, iter int) error {
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	if sess.LoopID == loopID && sess.LoopIter == iter {
		sess.mu.Unlock()
		return nil
	}
	sess.LoopID, sess.LoopIter = loopID, iter
	sess.mu.Unlock()
	s.broadcast(Event{Kind: EventUpdated, SessionID: id, Patch: map[string]any{"loop_id": loopID, "loop_iter": iter}})
	return nil
}

// SetWaiting records what a working session is blocked on and since when,
// and broadcasts a change. An empty kind clears it. A session that is not
// working cannot wait, so kind is then treated as empty. It is not
// activity: last_event_at is left alone. An unknown kind, or a kind with no
// start time, is an error (nothing changes).
func (s *Store) SetWaiting(id, kind string, since time.Time) error {
	if kind != "" && !protocol.ValidWaitKind(kind) {
		return fmt.Errorf("invalid wait kind %q", kind)
	}
	if kind != "" && since.IsZero() {
		return fmt.Errorf("wait %q needs a start time", kind)
	}
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	if sess.State != protocol.StateWorking {
		kind = ""
	}
	if kind == "" {
		since = time.Time{}
	}
	if sess.WaitingOn == kind && sess.WaitingSince.Equal(since) {
		sess.mu.Unlock()
		return nil
	}
	sess.WaitingOn, sess.WaitingSince = kind, since
	sess.mu.Unlock()
	patch := map[string]any{"waiting_on": nil, "waiting_since": nil}
	if kind != "" {
		patch["waiting_on"], patch["waiting_since"] = kind, since
	}
	s.broadcast(Event{Kind: EventUpdated, SessionID: id, Patch: patch})
	return nil
}

// LastEventAt is the session's last real activity: a state transition, a new
// screen line from the child, or its exit. Stats and digest use it as a
// finished session's end time and the board as "time ago", so metadata
// writers (SetFleet, UpdateRename, UpdateDescription, SetName, SetRetire,
// ClearRetire) must leave it alone and keep last_event_at out of their patch.

// SetFleet updates the fleet label on a session and broadcasts. It does not
// touch LastEventAt (a label edit is not session activity).
func (s *Store) SetFleet(id, fleet string) error {
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	sess.Fleet = fleet
	sess.mu.Unlock()

	s.broadcast(Event{
		Kind:      EventUpdated,
		SessionID: id,
		Patch:     map[string]any{"fleet": fleet},
	})
	return nil
}

// UpdateRename changes slug and/or title and broadcasts a sparse SessionUpdated
// patch. It does not touch LastEventAt, so renaming or archiving a finished
// session leaves its duration and recency alone. A slug held by a different
// session is rejected with *SlugTakenError; the check and the write happen
// under s.mu so two renames cannot both claim it. Renaming a session to its
// own slug succeeds (and still broadcasts).
func (s *Store) UpdateRename(id, slug, title string) error {
	s.mu.Lock()
	sess, ok := s.sessions[id]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("session %s not found", id)
	}
	if slug != "" {
		if holder := s.slugHolderLocked(slug, id); holder != nil {
			s.mu.Unlock()
			return &SlugTakenError{Slug: slug, ID: holder.ID, ShortID: holder.ShortID}
		}
	}
	patch := map[string]any{}
	sess.mu.Lock()
	if slug != "" {
		sess.Slug = slug
		patch["slug"] = slug
	}
	if title != "" {
		sess.Title = title
		patch["title"] = title
	}
	sess.mu.Unlock()
	s.mu.Unlock()
	if len(patch) == 0 {
		return nil
	}
	s.broadcast(Event{Kind: EventUpdated, SessionID: id, Patch: patch})
	return nil
}

// UpdateLastLine records a screen-derived summary line. A changed line is new
// output from the child, so it counts as activity and bumps LastEventAt.
func (s *Store) UpdateLastLine(id, line string) error {
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("session %s not found", id)
	}
	sess.mu.Lock()
	if sess.LastLine == line {
		sess.mu.Unlock()
		return nil
	}
	now := time.Now().UTC()
	sess.LastLine = line
	sess.LastEventAt = now
	sess.mu.Unlock()

	s.broadcast(Event{
		Kind:      EventUpdated,
		SessionID: id,
		Patch:     map[string]any{"last_line": line, "last_event_at": now},
	})
	return nil
}

// SetScreen records the readable text of the session's current terminal
// screen. Not broadcast: only the summarizer reads it, via Screen.
func (s *Store) SetScreen(id, text string) {
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return
	}
	sess.mu.Lock()
	sess.screen = text
	sess.mu.Unlock()
}

// Screen returns the text last recorded by SetScreen ("" when unknown).
func (s *Store) Screen(id string) string {
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return ""
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return sess.screen
}

// UpdateDescription records the AI-generated activity summary for a session.
// It sets DescriptionAt but not LastEventAt: the summary is derived from
// screen text whose arrival already bumped LastEventAt (UpdateLastLine), and
// it lands after model latency — possibly after the session finished — so
// counting it as activity would stretch a done session's duration.
//
// desc is model output derived from transcript text, so it is untrusted: it
// is reduced to one line of display-safe text (protocol.SanitizeDisplayText,
// capped at MaxDescriptionRunes) before it is stored or broadcast.
func (s *Store) UpdateDescription(id, desc string) error {
	desc = protocol.SanitizeDisplayText(desc, protocol.MaxDescriptionRunes)
	s.mu.RLock()
	sess, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("session %s not found", id)
	}
	now := time.Now().UTC()
	sess.mu.Lock()
	sess.Description = desc
	sess.DescriptionAt = now
	sess.mu.Unlock()

	s.broadcast(Event{
		Kind:      EventUpdated,
		SessionID: id,
		Patch:     map[string]any{"description": desc, "description_at": now},
	})
	return nil
}

// Subscribe registers a callback for store events. Returns a cancel func.
//
// Callback contract: fn runs synchronously on whichever goroutine changed the
// store (a PTY reader, a client handler, the retire reaper), with the
// subscriber lock read-held and possibly concurrently with other callbacks.
// It must therefore not block and must not do I/O: hand the event off (the
// daemon's client connections enqueue it and return). It must not call
// Subscribe or a cancel func, which take the lock exclusively and would
// deadlock. Once the cancel func returns, fn is not running and is never
// called again.
func (s *Store) Subscribe(fn func(Event)) func() {
	s.subsMu.Lock()
	defer s.subsMu.Unlock()
	id := s.subscribers.Add(fn)
	return func() {
		s.subsMu.Lock()
		defer s.subsMu.Unlock()
		s.subscribers.Remove(id)
	}
}

func (s *Store) broadcast(e Event) {
	s.subsMu.RLock()
	defer s.subsMu.RUnlock()
	for fn := range s.subscribers.All() {
		fn(e)
	}
}
