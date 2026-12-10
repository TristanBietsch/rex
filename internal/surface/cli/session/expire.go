package session

import (
	"flag"
	"fmt"
	"time"

	"github.com/tristanbietsch/rex/internal/surface/cli/core"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// parseExpire reads an expiry argument: "off" is 0, anything else a Go
// duration within the daemon's bounds.
func parseExpire(cmd, v string) (time.Duration, error) {
	if v == "off" {
		return 0, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || !protocol.ValidExpireAfter(d) {
		return 0, core.NewExitError(core.ExitInvalidArgs, fmt.Sprintf("%s: expiry %q: want off or a duration from %s to %s (e.g. 30m, 2h)",
			cmd, v, shortDuration(protocol.MinExpireAfter), shortDuration(protocol.MaxExpireAfter)))
	}
	return d, nil
}

// RunExpire sets, changes or clears a session's expiry: once it has been
// settled and unchanged that long, the daemon marks it done (as rex done
// does). Setting it restarts the timer.
func RunExpire(args []string) error {
	fs := flag.NewFlagSet("expire", flag.ContinueOnError)
	socket := core.AddSocketFlag(fs)
	out := core.AddOutputFlags(fs, core.AllFormats)
	rest, err := out.Parse(fs, args)
	if err != nil {
		return err
	}
	if len(rest) != 2 {
		return core.NewExitError(core.ExitInvalidArgs, "expire: <selector> <duration|off>")
	}
	after, err := parseExpire("expire", rest[1])
	if err != nil {
		return err
	}
	c, err := socket.Dial()
	if err != nil {
		return err
	}
	defer c.Close()
	sess, err := core.ResolveSelector(c, rest[0])
	if err != nil {
		return err
	}
	reqID := "cli-expire-" + sess.ShortID
	if err := c.SetExpire(sess.ID, after, reqID); err != nil {
		return core.NewExitError(core.ExitGeneric, err.Error())
	}
	if err := awaitPatch(c, sess.ID, reqID, "expire_after_s"); err != nil {
		return err
	}
	if after == 0 {
		return emitAction("expire", expireData{actionData: refOf(sess), Outcome: "off"},
			"expiry off "+sess.ShortID+" "+sess.Slug, sess.Slug+": expiry off",
			sessionFields(sess, core.Field{Key: "outcome", Val: "off"}))
	}
	sess.ExpireAfterS, sess.ExpireFrom = int64(after/time.Second), time.Now()
	when := "paused while " + expirePausedReason(sess)
	data := expireData{actionData: refOf(sess), Outcome: "set", ExpireAfterS: sess.ExpireAfterS}
	inS := -1
	if left, ok := sess.ExpiresIn(sess.ExpireFrom); ok {
		inS = int(left.Seconds())
		data.ExpiresInS = &inS
		when = "in " + shortDuration(left)
	}
	return emitAction("expire", data,
		"expires "+sess.ShortID+" "+sess.Slug+" after "+shortDuration(after)+" idle · "+when,
		fmt.Sprintf("%s: expires after %s idle (%s; rex expire %s off to cancel)", sess.Slug, shortDuration(after), when, sess.ShortID),
		sessionFields(sess, core.Field{Key: "outcome", Val: "set"}, core.Field{Key: "expire_after_s", Val: int(after.Seconds())},
			core.Field{Key: "expires_in_s", Val: inS}),
		core.Hint{Cmd: "rex expire " + sess.ShortID + " off", Text: "cancel"})
}

// expirePausedReason says why an expiry timer is not running.
func expirePausedReason(s protocol.SessionSummary) string {
	switch {
	case !s.RetireAt.IsZero():
		return "marked done"
	case s.LoopID != "":
		return "a loop owns it"
	case s.State == protocol.StateNeedsInput:
		return "it asks a question"
	}
	return string(s.State)
}

// expireData is the `-o json` payload of rex expire.
type expireData struct {
	actionData
	// Outcome is "set" or "off".
	Outcome string `json:"outcome"`
	// ExpireAfterS is the expiry in seconds (omitted when off).
	ExpireAfterS int64 `json:"expire_after_s,omitempty"`
	// ExpiresInS is the seconds until the session is marked done; omitted
	// when off or while the timer is paused.
	ExpiresInS *int `json:"expires_in_s,omitempty"`
}
