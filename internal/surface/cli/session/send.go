package session

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/tristanbietsch/rex/internal/surface/cli/core"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// RunSend forwards raw bytes to a session's PTY, with no Enter: the text
// after the selector (put -- before it), or stdin when there is none. Each
// write waits for the daemon, so a session that is not running is an error.
func RunSend(args []string) error {
	fs := flag.NewFlagSet("send", flag.ContinueOnError)
	socket := core.AddSocketFlag(fs)
	out := core.AddOutputFlags(fs, core.AllFormats)
	rest, err := out.Parse(fs, args)
	if err != nil {
		return err
	}
	if len(rest) < 1 {
		return core.NewExitError(core.ExitInvalidArgs, "send: selector required")
	}
	sel := rest[0]

	c, err := socket.Dial()
	if err != nil {
		return err
	}
	defer c.Close()
	sess, err := core.ResolveSelector(c, sel)
	if err != nil {
		return err
	}

	send := func(b []byte) error {
		return deliverInput(c, "send", sess, protocol.IntentSendInput, protocol.SendInput{SessionID: sess.ID, Bytes: b})
	}
	total := 0
	if len(rest) > 1 {
		text := strings.Join(rest[1:], " ")
		if err := send([]byte(text)); err != nil {
			return err
		}
		total = len(text)
	} else {
		buf := make([]byte, 4096)
		for {
			n, rerr := os.Stdin.Read(buf)
			if n > 0 {
				if err := send(buf[:n]); err != nil {
					return err
				}
				total += n
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				return core.NewExitError(core.ExitGeneric, rerr.Error())
			}
		}
	}
	return emitAction("send", sendData{refOf(sess), total}, fmt.Sprintf("sent %d bytes to %s", total, sess.Slug), "",
		sessionFields(sess, core.Field{Key: "bytes", Val: total}))
}

// sendData is the `-o json` payload of rex send.
type sendData struct {
	actionData
	Bytes int `json:"bytes"`
}
