package boot

import (
	"github.com/tristanbietsch/rex/internal/catalog/settings"
	"github.com/tristanbietsch/rex/internal/daemon/state"
	"github.com/tristanbietsch/rex/internal/features/notify"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// NotifySettingIDs are the settings Notify.Configure reads.
var NotifySettingIDs = notify.SettingIDs

// Notify posts desktop notifications for the store's sessions. It is inert
// (no command runs) while notify_desktop is off.
type Notify struct {
	n     *notify.Notifier
	unsub func()
}

// NewNotify starts a notifier over store that posts through post. The
// sessions already in the store set its starting point: only later changes
// notify. Call Configure with the settings.
func NewNotify(store *state.Store, post notify.Poster) *Notify {
	n := notify.New(post, func(id string) (protocol.SessionSummary, bool) {
		sess, ok := store.Get(id)
		if !ok {
			return protocol.SessionSummary{}, false
		}
		return sess.Summary(), true
	})
	// The callback only records and schedules (the store forbids I/O in it).
	unsub := store.Subscribe(func(e state.Event) {
		switch e.Kind {
		case state.EventAdded:
			if e.Summary != nil {
				n.Seed(*e.Summary)
			}
		case state.EventUpdated:
			if e.NewState != nil && (*e.NewState == protocol.StateWorking || *e.NewState == protocol.StateQueued) {
				n.Rearm(e.SessionID)
			}
			if _, reason := e.Patch["wait_reason"]; e.NewState != nil || reason {
				n.Changed(e.SessionID)
			}
		case state.EventReopened:
			// A resumed session starts a new run: reading it (queued)
			// re-arms done, failed and crashed.
			n.Changed(e.SessionID)
		case state.EventRemoved:
			n.Forget(e.SessionID)
		}
	})
	for _, s := range store.Snapshot() {
		n.Seed(s)
	}
	return &Notify{n: n, unsub: unsub}
}

// Configure applies the notify_* settings.
func (d *Notify) Configure(s *settings.Store) { d.n.Configure(notify.ConfigFrom(s)) }

// Applier is the SettingsHub subscriber that follows the notify settings.
func (d *Notify) Applier() func(*settings.Store) { return d.Configure }

// Close stops listening; notes already queued are still posted.
func (d *Notify) Close() {
	d.unsub()
	d.n.Close()
}
