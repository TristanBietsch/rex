// Package notify posts desktop notifications for session events: a session
// needs input, finished its turn, is done, failed or crashed. The daemon runs
// it, so it works with no board open. It must not import the audio package:
// rex-daemon does not link the audio driver.
//
// A Notifier waits a short settle time after a session changes, reads the
// session, and notifies once per change of Kind. Notifications are grouped
// per fleet (or per session outside a fleet) and rate limited per group:
// events inside the gap are folded into one notification at its end.
package notify

import (
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tristanbietsch/rex/internal/catalog/settings"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// Kind is a notifying session event; "" is none.
type Kind string

// Kinds, the ids of the notify_events setting.
const (
	KindInput   Kind = "input"
	KindReview  Kind = "review"
	KindDone    Kind = "done"
	KindFailed  Kind = "failed"
	KindCrashed Kind = "crashed"
)

// KindOf is the event a session's current state stands for. A waiting
// session without a wait_reason (a tool without hooks) counts as input.
func KindOf(s protocol.SessionSummary) Kind {
	switch s.State {
	case protocol.StateNeedsInput:
		if s.WaitReason == protocol.WaitReview {
			return KindReview
		}
		return KindInput
	case protocol.StateDone:
		return KindDone
	case protocol.StateFailed:
		return KindFailed
	case protocol.StateCrashed:
		return KindCrashed
	case protocol.StateQueued, protocol.StateWorking:
	}
	return ""
}

// Urgent reports whether k asks for the user now (higher urgency on Linux).
func (k Kind) Urgent() bool { return k == KindInput || k == KindFailed || k == KindCrashed }

// Note is one desktop notification.
type Note struct {
	// Group names the fleet or session it is about; a newer note of the same
	// group replaces the older one where the backend supports it.
	Group    string
	Title    string
	Subtitle string
	Body     string
	Urgent   bool
	// Activate is the bundle id of the app a click brings to the front
	// (terminal-notifier only); "" for no click action.
	Activate string
}

// Poster shows a Note. It returns the name of the backend that posted it.
type Poster interface {
	Post(Note) (backend string, err error)
}

// Config is what the notify_* settings say.
type Config struct {
	Enabled bool
	Events  map[Kind]bool
	// Quiet hours, minutes after local midnight; off when !QuietOn.
	QuietOn            bool
	QuietFrom, QuietTo int
	Gap                time.Duration
	// Click is the resolved notify_click_app (see ClickApp).
	Click string
}

// SettingIDs are the settings ConfigFrom reads.
var SettingIDs = []string{"notify_desktop", "notify_events", "notify_quiet_hours", "notify_gap", "notify_click_app"}

// ConfigFrom reads the notify_* settings. A quiet-hours value that does not
// parse (hand-edited config) means no quiet hours.
func ConfigFrom(st *settings.Store) Config {
	on, _ := st.Get("notify_desktop").(bool)
	c := Config{Enabled: on, Events: map[Kind]bool{}}
	for _, id := range strings.Split(st.String("notify_events"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			c.Events[Kind(id)] = true
		}
	}
	from, to, ok, err := settings.ParseQuietHours(st.String("notify_quiet_hours"))
	if err != nil {
		slog.Warn("notify: notify_quiet_hours ignored", "err", err)
	}
	c.QuietOn, c.QuietFrom, c.QuietTo = ok, from, to
	if gap, ok := st.Get("notify_gap").(int); ok && gap > 0 {
		c.Gap = time.Duration(gap) * time.Second
	}
	c.Click = ClickApp(st.String("notify_click_app"))
	return c
}

// quiet reports whether t is inside the quiet hours.
func (c Config) quiet(t time.Time) bool {
	if !c.QuietOn {
		return false
	}
	m := t.Hour()*60 + t.Minute()
	if c.QuietFrom < c.QuietTo {
		return m >= c.QuietFrom && m < c.QuietTo
	}
	return m >= c.QuietFrom || m < c.QuietTo
}

// Settle is how long a Notifier waits after a change before it reads the
// session: the state patch and the wait_reason patch of one supervisor tick
// then make one notification, and a flap back to working makes none.
const Settle = 750 * time.Millisecond

// queueSize bounds the notes waiting for the poster.
const queueSize = 32

// maxNamed is how many sessions a folded notification names.
const maxNamed = 5

// Notifier turns session changes into notes. Safe for concurrent use.
type Notifier struct {
	post   Poster
	lookup func(id string) (protocol.SessionSummary, bool)
	settle time.Duration
	now    func() time.Time

	mu      sync.Mutex
	cfg     Config
	last    map[string]Kind        // session id -> kind last seen
	timers  map[string]*time.Timer // session id -> pending settle
	groups  map[string]*group
	closed  bool
	queue   chan Note
	stopped chan struct{}
}

// group is one fleet's (or one session's) rate-limit window.
type group struct {
	sent  time.Time // when its last note was queued
	held  []entry   // events waiting for the window to end, one per session
	timer *time.Timer
}

// entry is one session's event inside a group.
type entry struct {
	id   string
	kind Kind
	sum  protocol.SessionSummary
}

// New returns a Notifier that posts through post and reads sessions with
// lookup. It starts with notifications off: call Configure.
func New(post Poster, lookup func(id string) (protocol.SessionSummary, bool)) *Notifier {
	n := &Notifier{
		post: post, lookup: lookup, settle: Settle, now: time.Now,
		last: map[string]Kind{}, timers: map[string]*time.Timer{}, groups: map[string]*group{},
		queue: make(chan Note, queueSize), stopped: make(chan struct{}),
	}
	go n.run()
	return n
}

// run posts queued notes one at a time until Close.
func (n *Notifier) run() {
	defer close(n.stopped)
	for note := range n.queue {
		backend, err := n.post.Post(note)
		if err != nil {
			slog.Warn("notify: post failed", "group", note.Group, "err", err)
			continue
		}
		slog.Debug("notify: posted", "group", note.Group, "backend", backend)
	}
}

// Configure applies new settings. Turning notifications off drops what a
// group holds.
func (n *Notifier) Configure(c Config) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.cfg = c
	if !c.Enabled {
		for _, g := range n.groups {
			g.held = nil
		}
	}
}

// Seed records a session's current kind without notifying: a session
// loaded at daemon start, or just added, announces only later changes.
func (n *Notifier) Seed(s protocol.SessionSummary) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.last[s.ID] = KindOf(s)
}

// Rearm says a session went back to work (working or queued): its next
// wait or end notifies, even when the settle time never saw it working (a
// turn shorter than Settle).
func (n *Notifier) Rearm(id string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.last[id] = ""
}

// Changed says a session's state or wait reason changed. The session is
// read after the settle time; a second change inside it restarts the wait.
func (n *Notifier) Changed(id string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return
	}
	if t, ok := n.timers[id]; ok {
		t.Reset(n.settle)
		return
	}
	n.timers[id] = time.AfterFunc(n.settle, func() { n.observe(id) })
}

// Forget drops a removed session.
func (n *Notifier) Forget(id string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if t, ok := n.timers[id]; ok {
		t.Stop()
		delete(n.timers, id)
	}
	delete(n.last, id)
	if g, ok := n.groups[sessionGroup(id)]; ok && g.timer == nil {
		delete(n.groups, sessionGroup(id))
	}
}

// Close stops the notifier; queued notes are still posted.
func (n *Notifier) Close() {
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()
		return
	}
	n.closed = true
	for _, t := range n.timers {
		t.Stop()
	}
	for _, g := range n.groups {
		if g.timer != nil {
			g.timer.Stop()
		}
	}
	close(n.queue)
	n.mu.Unlock()
	<-n.stopped
}

// observe reads a settled session and notifies when its kind changed.
func (n *Notifier) observe(id string) {
	s, ok := n.lookup(id)
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.timers, id)
	if !ok || n.closed {
		return
	}
	k := KindOf(s)
	prev := n.last[id]
	n.last[id] = k
	// input then review in one wait is the same wait, its reason learned
	// late (a slow hook, a hot restart): the user was already told.
	if k == "" || k == prev || (prev == KindInput && k == KindReview) {
		return
	}
	now := n.now()
	if !n.cfg.Enabled || !n.cfg.Events[k] || n.cfg.quiet(now) {
		slog.Debug("notify: skipped", "session", id, "kind", k, "enabled", n.cfg.Enabled)
		return
	}
	key := sessionGroup(id)
	if s.Fleet != "" {
		key = "fleet:" + s.Fleet
	}
	g := n.groups[key]
	if g == nil {
		g = &group{}
		n.groups[key] = g
	}
	g.hold(entry{id: id, kind: k, sum: s})
	if g.timer != nil {
		return // the window's end posts it
	}
	if wait := g.sent.Add(n.cfg.Gap).Sub(now); wait > 0 {
		g.timer = time.AfterFunc(wait, func() { n.flush(key) })
		return
	}
	n.flushLocked(key, now)
}

// flush posts what a group held when its window ends.
func (n *Notifier) flush(key string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if g := n.groups[key]; g != nil {
		g.timer = nil
	}
	if n.closed || !n.cfg.Enabled || n.cfg.quiet(n.now()) {
		if g := n.groups[key]; g != nil {
			g.held = nil
		}
		return
	}
	n.flushLocked(key, n.now())
}

// flushLocked queues one note for everything group key holds. Caller holds
// n.mu.
func (n *Notifier) flushLocked(key string, now time.Time) {
	g := n.groups[key]
	if g == nil || len(g.held) == 0 {
		return
	}
	note := compose(key, g.held)
	note.Activate = n.cfg.Click
	g.held, g.sent = nil, now
	select {
	case n.queue <- note:
	default:
		slog.Warn("notify: queue full; note dropped", "group", key)
	}
}

// hold adds e, replacing an older event of the same session.
func (g *group) hold(e entry) {
	for i := range g.held {
		if g.held[i].id == e.id {
			g.held = append(g.held[:i], g.held[i+1:]...)
			break
		}
	}
	g.held = append(g.held, e)
}

func sessionGroup(id string) string { return "session:" + id }

// label is how a note names a session: its name, else slug, else short id.
func label(s protocol.SessionSummary) string {
	for _, v := range []string{s.Name, s.Slug, s.ShortID} {
		if v = protocol.FlattenDisplayText(v); v != "" {
			return v
		}
	}
	return "session"
}

// reason is the one-line text of an event.
func reason(e entry) string {
	switch e.kind {
	case KindInput:
		r := "Needs your input"
		if line := clip(protocol.FlattenDisplayText(e.sum.LastLine), 80); line != "" {
			r += ": " + line
		}
		return r
	case KindReview:
		return "Finished its turn"
	case KindDone:
		return "Done"
	case KindFailed:
		if e.sum.ExitCode != nil {
			return fmt.Sprintf("Failed (exit %d)", *e.sum.ExitCode)
		}
		return "Failed"
	case KindCrashed:
		return "Crashed"
	}
	return string(e.kind)
}

// short is an event in a folded list: "api needs input".
func short(e entry) string {
	verb := map[Kind]string{KindInput: "needs input", KindReview: "finished its turn",
		KindDone: "done", KindFailed: "failed", KindCrashed: "crashed"}[e.kind]
	return label(e.sum) + " " + verb
}

// compose builds the note for a group's held events.
func compose(key string, held []entry) Note {
	last := held[len(held)-1]
	fleet := protocol.FlattenDisplayText(last.sum.Fleet)
	note := Note{Group: key, Subtitle: fleet}
	for _, e := range held {
		note.Urgent = note.Urgent || e.kind.Urgent()
	}
	if len(held) == 1 {
		note.Title = "rex · " + label(last.sum)
		note.Body = reason(last)
		if last.sum.ShortID != "" {
			note.Body += "\nrex attach " + last.sum.ShortID
		}
		return note
	}
	note.Title = "rex · " + fleet
	note.Subtitle = ""
	parts := make([]string, 0, maxNamed+1)
	for i, e := range held {
		if i == maxNamed {
			parts = append(parts, fmt.Sprintf("+%d more", len(held)-maxNamed))
			break
		}
		parts = append(parts, short(e))
	}
	note.Body = fmt.Sprintf("%d updates: %s", len(held), strings.Join(parts, " · "))
	return note
}

// Sample is the note `rex notify test` posts for k: the text a real event
// of that kind gets, for a session called notify-test.
func Sample(k Kind) Note {
	code := 1
	s := protocol.SessionSummary{Slug: "notify-test", LastLine: "this is a test", ExitCode: &code}
	return compose("test", []entry{{id: "test", kind: k, sum: s}})
}

// clip shortens s to at most n runes, ending in "…" when cut.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}
