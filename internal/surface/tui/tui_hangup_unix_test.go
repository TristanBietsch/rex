//go:build !windows

package tui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
)

// With REX_HUP_CHILD set, the test binary is hangupChild instead. init runs
// before TestMain, so no test and no leak check runs in it.
func init() {
	if os.Getenv("REX_HUP_CHILD") != "" {
		os.Exit(hangupChild())
	}
}

// hangupModel is a TUI that does nothing until it is killed.
type hangupModel struct{}

func (hangupModel) Init() tea.Cmd                         { return nil }
func (m hangupModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (hangupModel) View() string                          { return "" }

// hangupChild runs as rex does when its terminal window closes: the fake
// editor (mode hang) runs on the task, a Bubble Tea program runs with the
// SIGHUP handler Run installs, and the child prints the editor's folder once
// both are up. It exits 0 when the signal ended the program.
func hangupChild() int {
	exe, err := os.Executable()
	if err != nil {
		return 2
	}
	naEditorOverride = []string{exe}
	naEditorTERM = "dumb"
	_ = os.Unsetenv("REX_HUP_CHILD")
	_ = os.Setenv("REX_FAKE_EDITOR", "hang")
	e, cmd, err := startNAEditor(naEditorSpec{}, "secret task", 80, 24, 1)
	if err != nil {
		return 3
	}
	if _, ok := cmd().(naEditorOutputMsg); !ok {
		return 4
	}
	p := tea.NewProgram(hangupModel{}, tea.WithInput(nil), tea.WithOutput(io.Discard))
	defer onHangup(p.Kill)()
	fmt.Println(e.dir)
	if err := runProgram(p.Run, nil, make(chan struct{})); !errors.Is(err, tea.ErrProgramKilled) {
		return 5
	}
	return 0
}

// A SIGHUP (the terminal window closed) ends rex through the same cleanup
// as a quit: the task editor's folder is removed.
func TestHangupRemovesEditorFolder(t *testing.T) {
	exe, err := os.Executable()
	require.NoError(t, err)
	c := exec.Command(exe, "-test.run=^$") //nolint:gosec,noctx // G204: the test binary itself; it ends on the signal below.
	c.Env = append(os.Environ(), "REX_HUP_CHILD=1", "GORACE=atexit_sleep_ms=0")
	out, err := c.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, c.Start())
	exited := make(chan error, 1)
	go func() {
		line, _ := bufio.NewReader(out).ReadString('\n')
		dir := strings.TrimSpace(line)
		if dir != "" {
			_ = c.Process.Signal(syscall.SIGHUP)
		}
		err := c.Wait()
		if dir == "" {
			err = fmt.Errorf("no folder printed: %w", err)
		} else if _, serr := os.Stat(dir); !os.IsNotExist(serr) {
			err = errors.Join(err, fmt.Errorf("folder %s left behind: %w", dir, serr))
		}
		exited <- err
	}()
	select {
	case err := <-exited:
		require.NoError(t, err)
	case <-time.After(20 * time.Second):
		_ = c.Process.Kill()
		<-exited
		t.Fatal("rex did not exit on SIGHUP")
	}
}
