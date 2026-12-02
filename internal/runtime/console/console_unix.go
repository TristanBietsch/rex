//go:build !windows

package console

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	"github.com/creack/pty"
)

// unixConsole is a PTY master; the child holds the slave as its controlling tty.
type unixConsole struct {
	*os.File
	cmd *exec.Cmd
}

// Start starts cmd on a new PTY (creack/pty runs it with Setsid).
func Start(cmd *exec.Cmd, cols, rows uint16) (Console, error) {
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		return nil, err
	}
	return unixConsole{File: f, cmd: cmd}, nil
}

// Adopt wraps an already-open PTY master f whose child cmd is this process's
// own child (a hot restart hands both over). Wait reaps cmd.Process.
func Adopt(f *os.File, cmd *exec.Cmd) Console { return unixConsole{File: f, cmd: cmd} }

func (c unixConsole) Resize(cols, rows uint16) error {
	return pty.Setsize(c.File, &pty.Winsize{Cols: cols, Rows: rows})
}

func (c unixConsole) Wait() error { return c.cmd.Wait() }

// IsHangup reports whether a PTY master read error means the slave side was
// closed. Linux returns EIO instead of EOF once the child (and everything
// that inherited the slave) has exited; that is a normal end of session, not
// a reader failure.
func IsHangup(err error) bool { return errors.Is(err, syscall.EIO) }

// KillTree SIGKILLs the child's process group (Setsid, so pgid == pid).
func (c unixConsole) KillTree() error {
	if err := syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}
