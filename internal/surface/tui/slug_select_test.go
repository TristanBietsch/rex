package tui

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

func TestResolveLocal(t *testing.T) {
	m := boardModel(
		protocol.SessionSummary{ID: "id-a", ShortID: "aaaa", Slug: "dup"},
		protocol.SessionSummary{ID: "id-b", ShortID: "bbbb", Slug: "dup"},
		protocol.SessionSummary{ID: "id-c", ShortID: "cccc", Slug: "solo"},
	)

	id, msg := resolveLocal(m, "dup")
	require.Empty(t, id, "duplicate slug must not resolve to the first match")
	require.Equal(t, `selector "dup" matches 2 sessions (aaaa, bbbb); use a short id`, msg)

	for sel, want := range map[string]string{"bbbb": "id-b", "id-a": "id-a", "solo": "id-c"} {
		id, msg = resolveLocal(m, sel)
		require.Equal(t, want, id, sel)
		require.Empty(t, msg)
	}

	id, msg = resolveLocal(m, "nope")
	require.Empty(t, id)
	require.Equal(t, "no match for nope", msg)
}

func TestCommand_AmbiguousSlugSetsErr(t *testing.T) {
	fr := &fakeRetirer{}
	m := boardModel(
		protocol.SessionSummary{ID: "id-a", ShortID: "aaaa", Slug: "dup", State: protocol.StateDone},
		protocol.SessionSummary{ID: "id-b", ShortID: "bbbb", Slug: "dup", State: protocol.StateDone},
	)
	m.retirer = fr

	m2, cmd := executeCommand(m, "done dup")
	require.Nil(t, cmd)
	require.Contains(t, m2.Err, "matches 2 sessions")
	require.Empty(t, fr.retired)

	m3, _ := executeCommand(m, "rm dup")
	require.Contains(t, m3.Err, "use a short id")

	m4, _ := executeCommand(m, "rename dup x")
	require.Contains(t, m4.Err, "matches 2 sessions")
}

func TestCommand_RenameRejectsBadSlugLocally(t *testing.T) {
	m := boardModel(protocol.SessionSummary{ID: "id-a", ShortID: "aaaa", Slug: "a"})
	m2, cmd := executeCommand(m, "rename aaaa bad\x1bslug")
	require.Nil(t, cmd)
	require.Contains(t, m2.Err, "rename: slug must not contain control characters")
}

// A spawn the daemon rejects (slug taken by a concurrent spawn) lands on the
// status line and drops the pending selection.
func TestApplyEvent_SpawnSlugTakenSurfaces(t *testing.T) {
	m := boardModel(protocol.SessionSummary{ID: "id-a", ShortID: "aaaa", Slug: "cc.opus.fix"})
	m.PendingSelectSlug = "cc.opus.fix-2"
	data, err := json.Marshal(protocol.ErrorEvent{Code: protocol.ErrCodeBadIntent, Message: `slug "cc.opus.fix-2" already in use by bbbb`})
	require.NoError(t, err)

	m = m.applyEvent(protocol.Envelope{Kind: protocol.KindEvent, Type: protocol.EventError, Data: data})
	require.Equal(t, `daemon: slug "cc.opus.fix-2" already in use by bbbb`, m.Err)
	require.Empty(t, m.PendingSelectSlug)
}

// The TUI resolves selectors like the CLI: a short id (4+ hex) also matches
// an id prefix and ignores case, and a slug that is another session's id
// prefix is a collision, not a win. `rex --help` promises these forms.
func TestResolveLocal_SameAsCLI(t *testing.T) {
	m := boardModel(
		protocol.SessionSummary{ID: "abcd1234-0000-4000-8000-000000000001", ShortID: "abcd", Slug: "one"},
		protocol.SessionSummary{ID: "feed5678-0000-4000-8000-000000000002", ShortID: "fe12", Slug: "two"},
		protocol.SessionSummary{ID: "99990000-0000-4000-8000-000000000003", ShortID: "9999", Slug: "feed"},
	)

	id, msg := resolveLocal(m, "abcd1234")
	require.Equal(t, "abcd1234-0000-4000-8000-000000000001", id, "id prefix")
	require.Empty(t, msg)

	id, msg = resolveLocal(m, "ABCD")
	require.Equal(t, "abcd1234-0000-4000-8000-000000000001", id, "short id ignores case")
	require.Empty(t, msg)

	id, msg = resolveLocal(m, "feed")
	require.Empty(t, id, "slug that is another session's id prefix is ambiguous")
	require.Contains(t, msg, "use the full id")
}
