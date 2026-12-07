package tui

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/wire/client"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// claudeFullscreenPrelude is what Claude Code (v2.1, fullscreen renderer)
// writes on start, cut from a recorded transcript.log: alt screen, kitty
// keyboard, then mouse tracking 1000/1002/1003 with SGR encoding.
const claudeFullscreenPrelude = "\x1b[?2004h\x1b[?2031h\x1b[?1004h\x1b[?1049h\x1b[2J\x1b[H\x1b[<u\x1b[>5u\x1b[>4;2m" +
	"\x1b[?1000h\x1b[?1002h\x1b[?1003h\x1b[?1006h\x1b[?25l"

// inputRecorder gives a client whose SendInput bytes land on the returned
// channel, one entry per intent.
func inputRecorder(t *testing.T) (*client.Client, <-chan string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "rxm") // short: unix socket paths cap near 104 bytes
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ln, err := net.Listen("unix", filepath.Join(dir, "s"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	got := make(chan string, 16)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := protocol.NewReader(conn)
		for {
			env, err := r.Read()
			if err != nil {
				return
			}
			var in protocol.SendInput
			if env.Type == protocol.IntentSendInput && json.Unmarshal(env.Data, &in) == nil {
				got <- string(in.Bytes)
			}
		}
	}()
	c, err := client.Dial(filepath.Join(dir, "s"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	return c, got
}

func recv(t *testing.T, got <-chan string) string {
	t.Helper()
	select {
	case s := <-got:
		return s
	case <-time.After(2 * time.Second):
		t.Fatal("no input reached the agent")
		return ""
	}
}

func requireNoInput(t *testing.T, got <-chan string) {
	t.Helper()
	select {
	case s := <-got:
		t.Fatalf("unexpected input %q", s)
	case <-time.After(50 * time.Millisecond):
	}
}

// Claude Code fullscreen selects text itself and copies it on mouse release.
// A drag that leaves the agent's cells (onto the popup's padding, border or
// footer) must still deliver its motion and release, clamped to the edge
// cell, as a real terminal does at its window edge; dropping the release
// left Claude mid-selection with nothing copied.
func TestAttachMouse_DragLeavingAgentKeepsMotionAndRelease(t *testing.T) {
	m := attachWithTerm(t, 120, 40, claudeFullscreenPrelude)
	c, got := inputRecorder(t)
	m.Attach.Client = c
	a := m.Attach
	ox, oy := attachInnerOrigin(m)
	mouse := func(x, y int, act tea.MouseAction) {
		m, _ = updateMouse(m, tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: act})
	}

	mouse(ox+2, oy+1, tea.MouseActionPress)
	require.Equal(t, "\x1b[<0;3;2M", recv(t, got))
	mouse(ox+a.Cols+3, oy+1, tea.MouseActionMotion) // right padding
	require.Equal(t, "\x1b[<32;"+strconv.Itoa(a.Cols)+";2M", recv(t, got))
	mouse(ox+a.Cols+3, oy+a.Rows+2, tea.MouseActionRelease) // below the footer
	require.Equal(t, "\x1b[<0;"+strconv.Itoa(a.Cols)+";"+strconv.Itoa(a.Rows)+"m", recv(t, got))

	// The drag is over: motion and release out there reach nobody, and a
	// drag that starts on the chrome never reaches the agent at all.
	mouse(ox-1, oy-1, tea.MouseActionPress)
	mouse(ox-1, oy+3, tea.MouseActionMotion)
	mouse(ox-1, oy+4, tea.MouseActionRelease)
	requireNoInput(t, got)

	// The wheel after the drag still scrolls the agent.
	m, _ = updateMouse(m, tea.MouseMsg{X: ox + 2, Y: oy + 1, Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})
	m, _ = flushAttachWheel(m, attachWheelFlushMsg{SessionID: "a", Seq: m.Attach.wheelSeq})
	require.Equal(t, "\x1b[<64;3;2M", recv(t, got))
}
