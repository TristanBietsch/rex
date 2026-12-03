package tui

import (
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestFitHints(t *testing.T) {
	hints := [][2]string{{"j/k", "move"}, {"esc", "back"}, {"enter", "continue"}}
	more := [2]string{"?", "more"}
	// "j/k move · esc back · enter continue" is 36 wide; "j/k move · ? more" 17.
	for _, tc := range []struct {
		width int
		want  [][2]string
	}{
		{36, hints},
		{100, hints},
		{35, [][2]string{hints[0], hints[1], more}},
		{28, [][2]string{hints[0], hints[1], more}},
		{27, [][2]string{hints[0], more}},
		{17, [][2]string{hints[0], more}},
		{16, [][2]string{more}},
		{1, [][2]string{more}},
	} {
		if got := fitHints(hints, tc.width); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("width %d: got %v, want %v", tc.width, got, tc.want)
		}
	}
	if got := fitHints(nil, 10); len(got) != 0 {
		t.Errorf("no hints: got %v", got)
	}
}

// At 50x20 the footer drops whole hints and ends in "? more": no hint
// is cut mid-word.
func TestNewAgentFooter_NarrowDropsWholeHints(t *testing.T) {
	sz := goldenSize{50, 20}
	skills := func(t *testing.T) Model {
		m, _ := goldenNewAgentStep(t, sz, naStepSkills, "claude", "codex")
		return m
	}
	ctx := func(t *testing.T) Model { return goldenNewAgentFilled(t, sz, naStepContext) }
	task := func(t *testing.T) Model {
		m := goldenNewAgentFilled(t, sz, naStepTask)
		cols, rows, ok := naTaskBoxInner(sz.w, sz.h)
		if !ok {
			t.Fatal("no room for the box")
		}
		m.NewAgent.Editor = naBoxEditor(t, cols, rows, "fix it", naEditReport{Mode: "i"})
		return m
	}
	for name, mk := range map[string]func(*testing.T) Model{"skills": skills, "context": ctx, "task": task} {
		t.Run(name, func(t *testing.T) {
			m := mk(t)
			lines := strings.Split(ansi.Strip(renderNewAgent(m, sz.w, sz.h)), "\n")
			foot := strings.TrimSpace(lines[len(lines)-1])
			if strings.Contains(foot, "…") {
				t.Fatalf("footer cut mid-word: %q", foot)
			}
			if !strings.HasSuffix(foot, "? more") {
				t.Fatalf("footer %q: want it to end in \"? more\"", foot)
			}
			whole := map[string]bool{"? more": true}
			for _, h := range naHints(m, m.NewAgent, pageNarrow(sz.w)) {
				whole[h[0]+" "+h[1]] = true
			}
			for _, part := range strings.Split(foot, " · ") {
				if !whole[part] {
					t.Errorf("footer %q: %q is not a whole hint", foot, part)
				}
			}
		})
	}
}
