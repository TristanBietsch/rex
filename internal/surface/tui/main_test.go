package tui

import (
	"bytes"
	"fmt"
	"os"
	"testing"
	"time"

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
//	binary   writes 64 NUL bytes and exits 0
//	big      writes naEditorMax+1 bytes and exits 0
//	env      writes its COLORFGBG ("unset" when it has none) and exits 0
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
	case "big":
		return write(bytes.Repeat([]byte("a"), naEditorMax+1))
	case "env":
		v, ok := os.LookupEnv("COLORFGBG")
		if !ok {
			v = "unset"
		}
		return write([]byte(v))
	}
	fmt.Fprintln(os.Stderr, "fake editor: unknown mode", mode)
	return 2
}
