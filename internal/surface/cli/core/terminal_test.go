package core

import (
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func gatePrinter(t *testing.T, getenv func(string) string) {
	t.Helper()
	env := Env{Getenv: getenv, InTTY: true, OutTTY: true, ErrTTY: true, Width: 80, Scheme: "default", GOOS: "linux"}
	p, err := NewPrinter(FormatFlags{NoColor: true}, env, io.Discard, io.Discard)
	require.NoError(t, err)
	SetOut(p)
	t.Cleanup(func() { SetOut(nil) })
}

// A pty wrapper (script -q /dev/null rex trust DIR) gives rex terminals, so
// the gate also refuses when an agent's environment markers are set.
func TestRequireTerminal_RefusesAgentCaller(t *testing.T) {
	gatePrinter(t, envOf())
	require.NoError(t, RequireTerminal("trust", "rex trust DIR"), "a person at a terminal")

	for _, name := range agentCallerEnv {
		gatePrinter(t, envOf(name, "1"))
		err := RequireTerminal("trust", "rex trust DIR")
		var ee ExitError
		require.True(t, errors.As(err, &ee), "%s: %v", name, err)
		require.Equal(t, ExitOperationRefused, ee.Code, name)
		require.Equal(t, "needs_terminal", ee.ID, name)
		require.ErrorContains(t, err, name, "the message names the variable")
	}

	// An empty value is not a marker.
	gatePrinter(t, envOf("CLAUDECODE", ""))
	require.NoError(t, RequireTerminal("trust", "rex trust DIR"))
}
