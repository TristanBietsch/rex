package state

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// Cloud is saved in meta.json and comes back with the session, so a daemon
// restart keeps the cloud marker on the board.
func TestMeta_CloudRoundTrip(t *testing.T) {
	for _, cloud := range []bool{true, false} {
		dir := t.TempDir()
		s := &Session{ID: "c1", ShortID: "c1c1", ToolID: "echo", Slug: "probe", State: protocol.StateDone, Cloud: cloud}
		require.NoError(t, WriteMeta(dir, s))
		got, err := LoadMeta(dir, "c1")
		require.NoError(t, err)
		require.Equal(t, cloud, got.Cloud)
		require.Equal(t, cloud, got.Summary().Cloud)
	}
}
