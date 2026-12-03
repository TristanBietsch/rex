//go:build !windows

package console

import (
	"errors"
	"io"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/testutil/testenv"
)

// TestMain runs the package's tests against a throwaway HOME and fails the
// package when a goroutine started by a test outlives it.
func TestMain(m *testing.M) {
	testenv.RunLeakChecked(m)
}

// The child sees the size Start was given, and the master read ends in a
// hangup (Linux EIO) or EOF once it exits; Wait then reaps it cleanly.
func TestStart_SizeAndHangup(t *testing.T) {
	c, err := Start(exec.Command("stty", "size"), 30, 10)
	require.NoError(t, err)
	defer c.Close()

	var out strings.Builder
	buf := make([]byte, 256)
	for {
		n, rerr := c.Read(buf)
		out.Write(buf[:n])
		if rerr != nil {
			require.True(t, errors.Is(rerr, io.EOF) || IsHangup(rerr), "read ended with %v", rerr)
			break
		}
	}
	require.Equal(t, "10 30", strings.TrimSpace(out.String()))
	require.NoError(t, c.Wait())
}
