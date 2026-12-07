package session

import (
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/surface/cli/core"
)

func errPrinter(t *testing.T) *bytes.Buffer {
	t.Helper()
	var errBuf bytes.Buffer
	env := core.Env{Getenv: func(string) string { return "" }, Width: 80, Scheme: "default", GOOS: "linux"}
	p, err := core.NewPrinter(core.FormatFlags{Output: "txt"}, env, io.Discard, &errBuf)
	require.NoError(t, err)
	core.SetOut(p)
	t.Cleanup(func() { core.SetOut(nil) })
	return &errBuf
}

// A deprecated no-op flag still parses, but says so on stderr, so a script
// that passes it learns it does nothing.
func TestDeprecatedFlags_WarnOnStderr(t *testing.T) {
	cases := map[string]struct {
		run  func([]string) error
		args []string
		flag string
	}{
		"ls -short":         {RunLs, []string{"-short"}, "-short"},
		"ls -show-archived": {RunLs, []string{"-show-archived"}, "-show-archived"},
		"new -no-attach":    {RunNew, []string{"-no-attach", "x"}, "-no-attach"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			errBuf := errPrinter(t)
			_ = tc.run(append([]string{"-socket", "/nonexistent/rex.sock"}, tc.args...)) // the dial fails; only stderr matters
			require.Equal(t, "rex: "+tc.flag+" is deprecated and has no effect\n", errBuf.String())
		})
	}
}

func TestNoDeprecatedFlag_NoWarning(t *testing.T) {
	errBuf := errPrinter(t)
	_ = RunLs([]string{"-socket", "/nonexistent/rex.sock", "-wide"})
	require.Empty(t, errBuf.String())
}
