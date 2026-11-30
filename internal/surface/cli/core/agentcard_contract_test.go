package core

import (
	"strconv"
	"strings"
	"testing"
)

// The card's exit line names the same kinds an error line carries
// (kind=…), so an agent can match one against the other.
func TestAgentCard_ExitKindsMatchErrors(t *testing.T) {
	var exit string
	for _, l := range strings.Split(agentCard, "\n") {
		if strings.HasPrefix(l, "exit:") {
			exit = strings.TrimPrefix(l, "exit:")
		}
	}
	f := strings.Fields(exit)
	if len(f) != 16 {
		t.Fatalf("exit line %q: want 8 code/kind pairs", exit)
	}
	for i := 0; i < len(f); i += 2 {
		code, err := strconv.Atoi(f[i])
		if err != nil {
			t.Fatalf("exit line %q: %v", exit, err)
		}
		if want := Kind(code); f[i+1] != want {
			t.Errorf("card says exit %d is %q; errors say kind=%s", code, f[i+1], want)
		}
	}
}

// The card shows only forms the commands accept, and says what -until any
// waits for.
func TestAgentCard_Forms(t *testing.T) {
	for _, want := range []string{"rex send <sel> -- <bytes>", "any = done, failed or crashed"} {
		if !strings.Contains(agentCard, want) {
			t.Errorf("agent card lacks %q", want)
		}
	}
}
