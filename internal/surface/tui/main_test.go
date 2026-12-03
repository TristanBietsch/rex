package tui

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"golang.org/x/term"

	"github.com/tristanbietsch/rex/internal/testutil/testenv"
)

// TestMain runs the package's tests against a throwaway HOME (never the
// developer's real rex config, state or daemon) and fails the package when a
// goroutine started by a test outlives it.
//
// With REX_FAKE_EDITOR set, the test binary is the task step's editor
// instead (naEditorOverride points at it): it runs fakeEditor on the file
// path, its last argument, and exits before any test or leak check runs.
func TestMain(m *testing.M) {
	if mode := os.Getenv("REX_FAKE_EDITOR"); mode != "" {
		os.Exit(fakeEditor(mode, os.Args[len(os.Args)-1]))
	}
	// No test runs the developer's vim: a task step without the fake editor
	// (naFakeEditor) finds none.
	naLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	// The fake editor is this binary: Bubble Tea's init asks an xterm for
	// its background and stalls 5 s, eating the first keys. TERM=dumb
	// skips the query.
	naEditorTERM = "dumb"
	testenv.RunLeakChecked(m)
}

// fakeEditor stands in for vim on the task step. CI never runs a real
// editor. It returns the exit code. Modes:
//
//	write    draws, reports insert mode at 5,61, writes "edited task\n", exits 0
//	quit     draws and exits 0 (:q)
//	cq       draws and exits 1 (:cq)
//	instant  exits 0 at once, drawing nothing (a GUI wrapper that forks)
//	hang     draws and waits until it is killed
//	detach   draws, closes its terminal and waits until it is killed
//	binary   writes 64 NUL bytes and exits 0
//	binary-cq writes 64 NUL bytes and exits 1 (:w then :cq)
//	big      writes naEditorMax+1 bytes and exits 0
//	env      writes its COLORFGBG ("unset" when it has none) and exits 0
//	term     writes its TERM ("unset" when it has none) and exits 0
//	wait     writes "edited task\n", draws, and waits until it is killed
//	keys     puts its terminal in raw mode, draws, and reads its input up
//	         to ctrl+d; then writes "<cols>x<rows> <input quoted>" (its
//	         terminal's size at that moment) and exits 0
//	keys-bp  keys, after turning on bracketed paste (DECSET 2004) as vim does
func fakeEditor(mode, path string) int {
	draw := func() { fmt.Print("fake editor") }
	write := func(b []byte) int {
		if err := os.WriteFile(path, b, 0o600); err != nil { //nolint:gosec // G703: test helper; the path is the parent test's own temp file
			fmt.Fprintln(os.Stderr, "fake editor:", err)
			return 2
		}
		return 0
	}
	switch mode {
	case "write":
		draw()
		fmt.Print("\x1b]7502;mode=i:pos=5,61\x07")
		return write([]byte("edited task\n"))
	case "quit":
		draw()
		return 0
	case "cq":
		draw()
		return 1
	case "instant":
		return 0
	case "hang":
		draw()
		for {
			time.Sleep(time.Hour)
		}
	case "binary":
		return write(make([]byte, 64))
	case "detach":
		draw()
		_, _, _ = os.Stdin.Close(), os.Stdout.Close(), os.Stderr.Close()
		for {
			time.Sleep(time.Hour)
		}
	case "binary-cq":
		if code := write(make([]byte, 64)); code != 0 {
			return code
		}
		return 1
	case "big":
		return write(bytes.Repeat([]byte("a"), naEditorMax+1))
	case "env":
		v, ok := os.LookupEnv("COLORFGBG")
		if !ok {
			v = "unset"
		}
		return write([]byte(v))
	case "term":
		v, ok := os.LookupEnv("TERM")
		if !ok {
			v = "unset"
		}
		return write([]byte(v))
	case "wait":
		if code := write([]byte("edited task\n")); code != 0 {
			return code
		}
		draw()
		for {
			time.Sleep(time.Hour)
		}
	case "keys":
		return fakeKeys(draw, write)
	case "keys-bp":
		return fakeKeys(func() { fmt.Print("\x1b[?2004hfake editor") }, write)
	}
	fmt.Fprintln(os.Stderr, "fake editor: unknown mode", mode)
	return 2
}

// fakeKeys is fakeEditor's keys mode. Raw mode comes before the draw, so a
// test that waits for the draw knows enter, esc and ctrl+c reach it as
// bytes, not as the line discipline's newline and signal.
func fakeKeys(draw func(), write func([]byte) int) int {
	fd := int(os.Stdin.Fd()) //nolint:gosec // G115: a file descriptor fits in an int
	old, err := term.MakeRaw(fd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake editor:", err)
		return 2
	}
	defer func() { _ = term.Restore(fd, old) }()
	draw()
	var got []byte
	buf := make([]byte, 256)
	for {
		n, err := os.Stdin.Read(buf)
		for _, b := range buf[:n] {
			if b == 0x04 { // ctrl+d ends the input
				// stdout: on Windows only a console output handle has a size.
				cols, rows, _ := term.GetSize(int(os.Stdout.Fd())) //nolint:gosec // G115: a file descriptor fits in an int
				return write(fmt.Appendf(nil, "%dx%d %q", cols, rows, got))
			}
			got = append(got, b)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "fake editor:", err)
			return 2
		}
	}
}
