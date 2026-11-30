package session

import (
	"context"
	"errors"
	"time"

	"github.com/tristanbietsch/rex/internal/surface/cli/core"
	"github.com/tristanbietsch/rex/internal/wire/client"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// inputAckTimeout bounds how long reply and send wait for the daemon to
// confirm the input. It is longer than the daemon's own 15 s wait for a
// reply's text and Enter to reach the PTY.
const inputAckTimeout = 20 * time.Second

// deliverInput sends a Reply or SendInput intent and waits for the
// daemon's answer, so a session that is not running is an error instead of
// a silent exit 0. A daemon too old to acknowledge intents gets the old
// fire-and-forget write. verb names the command in errors.
func deliverInput(c *client.Client, verb string, sess protocol.SessionSummary, intent string, payload any) error {
	ctx, cancel := context.WithTimeout(context.Background(), inputAckTimeout)
	defer cancel()
	_, err := c.Do(ctx, intent, payload)
	if errors.Is(err, client.ErrNoAcks) {
		err = c.Send(ctx, intent, payload)
	}
	if err != nil {
		return inputError(verb, sess, err)
	}
	return nil
}

// inputError maps a failed delivery to an exit code and a message that
// names the session.
func inputError(verb string, sess protocol.SessionSummary, err error) error {
	var de *client.Error
	switch {
	case errors.As(err, &de) && de.Code == protocol.ErrCodeUnknownSession:
		return core.Errorf(core.ExitGeneric, "rex resume "+sess.ShortID,
			"%s: %s is not running (%s)", verb, sess.Slug, de.Message)
	case errors.As(err, &de):
		return core.Errorf(core.ExitGeneric, "", "%s: %s", verb, de.Message)
	case errors.Is(err, context.DeadlineExceeded):
		return core.Errorf(core.ExitWaitTimedOut, "rex ls",
			"%s: rex-daemon did not confirm within %s; check rex ls", verb, inputAckTimeout)
	default:
		return core.Errorf(core.ExitGeneric, "", "%s: %v", verb, err)
	}
}
