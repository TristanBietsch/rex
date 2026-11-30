package session

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/surface/cli/core"
	"github.com/tristanbietsch/rex/internal/wire/client"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// The daemon's answer to reply or send reaches the user: a session that is
// not running is an error, not a silent exit 0.
func TestInputError(t *testing.T) {
	sess := protocol.SessionSummary{ShortID: "ab12", Slug: "p1"}
	cases := []struct {
		name string
		err  error
		code int
		msg  string
	}{
		{"not running", &client.Error{Intent: protocol.IntentReply, Code: protocol.ErrCodeUnknownSession, Message: "session not running"},
			core.ExitGeneric, "reply: p1 is not running"},
		{"no confirmation", fmt.Errorf("Reply: waiting for rex-daemon: %w", context.DeadlineExceeded),
			core.ExitWaitTimedOut, "reply: rex-daemon did not confirm"},
		{"other daemon error", &client.Error{Intent: protocol.IntentReply, Code: protocol.ErrCodeBadIntent, Message: "bad payload"},
			core.ExitGeneric, "reply: bad payload"},
		{"connection", errors.New("connection reset"), core.ExitGeneric, "reply: connection reset"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := inputError("reply", sess, tc.err)
			var ec core.ExitCoder
			require.ErrorAs(t, err, &ec)
			require.Equal(t, tc.code, ec.ExitCode())
			require.Contains(t, err.Error(), tc.msg)
		})
	}
}
