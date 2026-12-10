package boot

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/catalog/settings"
	"github.com/tristanbietsch/rex/internal/daemon/state"
	"github.com/tristanbietsch/rex/internal/features/notify"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

type recPoster struct{ notes chan notify.Note }

func (r recPoster) Post(n notify.Note) (string, error) { r.notes <- n; return "rec", nil }

// TestNotify_StoreEventsPostOnceSettingsOn: a session that needs input
// posts one note, and only while notify_desktop is on.
func TestNotify_StoreEventsPostOnceSettingsOn(t *testing.T) {
	store := state.NewStore()
	rec := recPoster{notes: make(chan notify.Note, 4)}
	d := NewNotify(store, rec)
	t.Cleanup(d.Close)

	st := settings.NewStore()
	d.Configure(st) // default: off
	require.NoError(t, store.Add(auditSession("aaaa1111", "/w")))
	require.NoError(t, store.Transition("aaaa1111", protocol.StateNeedsInput))
	select {
	case n := <-rec.notes:
		t.Fatalf("posted while off: %+v", n)
	case <-time.After(notify.Settle + 200*time.Millisecond):
	}

	require.NoError(t, st.Set("notify_desktop", true))
	d.Configure(st)
	require.NoError(t, store.Transition("aaaa1111", protocol.StateWorking))
	require.NoError(t, store.Transition("aaaa1111", protocol.StateNeedsInput))
	require.NoError(t, store.SetWaitReason("aaaa1111", protocol.WaitReview))
	select {
	case n := <-rec.notes:
		require.Equal(t, "rex · s-aaaa", n.Title)
		require.Equal(t, "Finished its turn\nrex attach aaaa", n.Body)
	case <-time.After(3 * time.Second):
		t.Fatal("no note")
	}
}
