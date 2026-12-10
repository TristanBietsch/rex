package session

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

func lsExpiring() []protocol.SessionSummary {
	return []protocol.SessionSummary{
		{ID: "aaaa0000", ShortID: "aaaa", State: protocol.StateNeedsInput, WaitReason: protocol.WaitReview, ToolID: "claude",
			ModelID: "opus", Slug: "armed", LastEventAt: lsNow.Add(-4 * time.Minute), ExpireAfterS: 600},
		{ID: "bbbb0000", ShortID: "bbbb", State: protocol.StateWorking, ToolID: "claude",
			ModelID: "opus", Slug: "paused", LastEventAt: lsNow.Add(-4 * time.Minute), ExpireAfterS: 600},
		{ID: "cccc0000", ShortID: "cccc", State: protocol.StateDone, ToolID: "claude",
			ModelID: "opus", Slug: "none", LastEventAt: lsNow.Add(-4 * time.Minute)},
	}
}

func TestLsExpiresColumn(t *testing.T) {
	text := emitLs(t, "text", 120, false, lsExpiring())
	require.Contains(t, text, "EXPIRES")
	row := func(slug string) string {
		for _, l := range strings.Split(text, "\n") {
			if strings.Contains(l, slug) {
				return l
			}
		}
		t.Fatalf("no row %s in\n%s", slug, text)
		return ""
	}
	require.Regexp(t, `armed\s+4m\s+6m`, row("armed"))
	require.Regexp(t, `paused\s+4m\s+-`, row("paused"))

	agent := emitLs(t, "agent", 120, false, lsExpiring())
	require.Contains(t, agent, "slug=armed idle_s=240 expires_in_s=360 ")
	require.Contains(t, agent, "slug=paused idle_s=240 expires_in_s=-1 ")
	require.Contains(t, agent, "slug=none idle_s=240 expires_in_s=-1 ")

	// No session with an expiry: no EXPIRES column.
	require.NotContains(t, emitLs(t, "text", 120, false, lsSessions()), "EXPIRES")
}

func TestLsJSONCarriesExpiresIn(t *testing.T) {
	b, err := json.Marshal(lsData(lsExpiring(), lsNow))
	require.NoError(t, err)
	var rows []map[string]any
	require.NoError(t, json.Unmarshal(b, &rows))
	require.InDelta(t, 360, rows[0]["expires_in_s"], 0)
	require.InDelta(t, 600, rows[0]["expire_after_s"], 0)
	require.Equal(t, "armed", rows[0]["slug"], "the session's own fields stay at the top level")
	require.NotContains(t, rows[1], "expires_in_s", "paused")
	require.NotContains(t, rows[2], "expires_in_s", "none")
}
