package protocol

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Cloud marks a session that runs in a cloud environment. It is omitted when
// false so older clients and meta.json files are unchanged.
func TestSessionSummary_CloudRoundTrip(t *testing.T) {
	b, err := json.Marshal(SessionSummary{ID: "a", Cloud: true})
	require.NoError(t, err)
	require.Contains(t, string(b), `"cloud":true`)

	var got SessionSummary
	require.NoError(t, json.Unmarshal(b, &got))
	require.True(t, got.Cloud)
}

func TestSessionSummary_CloudOmittedWhenFalse(t *testing.T) {
	b, err := json.Marshal(SessionSummary{ID: "a"})
	require.NoError(t, err)
	require.False(t, strings.Contains(string(b), "cloud"), string(b))
}
