package hook

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/tristanbietsch/rex/internal/surface/cli/core"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// maxPayload caps the hook payload read from stdin; a longer one is cut,
// fails to parse, and so asks.
const maxPayload = 4 << 20

// RunHook runs `rex hook <event>`. The only event is pre-tool-use: it reads
// a Claude Code PreToolUse payload on stdin and prints a permission decision
// for Bash commands that run rex. It prints nothing to let the call through,
// and exits 0 whatever it decides, as Claude Code expects.
func RunHook(args []string) error {
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	socket := core.AddSocketFlag(fs)
	out := core.AddOutputFlags(fs, core.ContentFormats)
	own := fs.String("own", "", "fleet `prefix` of your own sessions: rex new must use it, writes to other sessions ask")
	strict := fs.Bool("strict", false, "ask for every command the guard cannot read (a script, stdin, a computed name), not only in lines that mention rex")
	event := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		event, args = args[0], args[1:]
	}
	rest, err := out.Parse(fs, args) // -h prints the help here
	if err != nil {
		return err
	}
	if event != "pre-tool-use" || len(rest) > 0 {
		return core.NewExitError(core.ExitInvalidArgs, "hook: usage: rex hook pre-tool-use [-own PREFIX] [-strict]")
	}
	payload, err := io.ReadAll(io.LimitReader(core.Out().In, maxPayload))
	if err != nil {
		payload = nil // Decide asks on an empty payload.
	}
	p := Policy{Own: *own, Strict: *strict, Sessions: func() ([]protocol.SessionSummary, error) {
		c, err := socket.Dial()
		if err != nil {
			return nil, err
		}
		defer c.Close()
		snap, err := c.Hello("rex-hook")
		if err != nil {
			return nil, err
		}
		return snap.Sessions, nil
	}}
	_, err = core.Out().Out.Write(Decide(payload, p))
	return err
}

// Decide answers one PreToolUse payload: nil to let the call through, or
// the hookSpecificOutput JSON (newline-terminated) for ask and deny. A
// payload that is not JSON asks. Tools other than Bash pass.
func Decide(payload []byte, p Policy) []byte {
	var in struct {
		ToolName  string `json:"tool_name"`
		ToolInput struct {
			Command string `json:"command"`
		} `json:"tool_input"`
	}
	var v Verdict
	if err := json.Unmarshal(payload, &in); err != nil {
		v.add(Ask, fmt.Sprintf("cannot read the hook payload (%v)", err))
	} else if in.ToolName == "Bash" {
		v = p.CheckBash(in.ToolInput.Command)
	}
	if v.Decision == Pass {
		return nil
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b) // Encode ends the line
	enc.SetEscapeHTML(false)
	_ = enc.Encode(map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName":            "PreToolUse",
		"permissionDecision":       v.Decision.String(),
		"permissionDecisionReason": "rex hook: " + strings.Join(v.Reasons, "; "),
	}})
	return b.Bytes()
}
