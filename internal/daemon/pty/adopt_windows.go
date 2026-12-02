//go:build windows

package pty

import (
	"errors"
	"os/exec"

	"github.com/tristanbietsch/rex/internal/runtime/console"
)

// adoptConsole is not supported on Windows (no hot restart).
func adoptConsole(*Adopted, []string) (*exec.Cmd, console.Console, error) {
	return nil, nil, errors.New("adopt: not supported on Windows")
}
