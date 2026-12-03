package tui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

// naHintText is the footer's hints as the page writes them.
func naHintText(m Model) string {
	var parts []string
	for _, h := range naHints(m, m.NewAgent, false) {
		parts = append(parts, h[0]+" "+h[1])
	}
	return strings.Join(parts, " · ")
}

// naTaskHintText is the task footer for editor mode r, as the page writes
// it.
func naTaskHintText(r naEditReport, opened bool) string {
	var parts []string
	for _, h := range naTaskModeHints(r, opened) {
		parts = append(parts, h[0]+" "+h[1])
	}
	return strings.Join(parts, " · ")
}

func TestNAQuestions(t *testing.T) {
	m := naOpen(t, naModel(t))
	want := map[naStep]string{
		naStepAgent: "Which agent?", naStepModel: "Which model?", naStepEffort: "How hard should it think?",
		naStepSkills: "Load any skills?", naStepTask: "What should it do?", naStepContext: "Send files or pastes with it?",
		naStepTrust: "Trust ~/dev/proj?", naStepReview: "Ready to launch",
	}
	for s, q := range want {
		m = naAt(m, s)
		require.Equal(t, q, naQuestion(m, m.NewAgent), naStepNames[s])
	}
	m = naAt(m, naStepModel)
	require.Contains(t, naView(m), "Which model?", "the question is on the page")
	require.NotContains(t, naView(m), "› model", "the old current line is gone")
}

func TestNAHints(t *testing.T) {
	m := naOpen(t, naModel(t))
	st := m.NewAgent

	m = naAt(m, naStepAgent)
	st.Opened = naStepAgent
	require.Equal(t, "j/k move · enter choose · esc close", naHintText(m), "opened on the agent step")
	st.Opened = naStepTask

	m = naAt(m, naStepModel)
	rows := naListRows(m, st)
	require.Greater(t, rows, len(st.filteredIdx()), "the models fit at 120x40")
	require.Equal(t, "j/k move · enter choose · esc back", naHintText(m))
	m.Height = 9
	require.Less(t, naListRows(m, st), len(st.filteredIdx()), "they overflow at 9 rows")
	require.Equal(t, "j/k move · / filter · enter choose · esc back", naHintText(m))
	m.Height = 40

	m = naAt(m, naStepEffort)
	require.Equal(t, "←→ choose · enter continue · esc back", naHintText(m))
	m = naAt(m, naStepSkills)
	require.Equal(t, "j/k move · space toggle · enter continue · esc back", naHintText(m))

	m = naAt(m, naStepContext)
	require.Equal(t, "ctrl+o add · enter continue · esc back", naHintText(m), "nothing to remove yet")
	m = naCtxPaste(m, "some text")
	require.Equal(t, "j/k move · x remove · ctrl+o add · enter continue · esc back", naHintText(m))

	m = naAt(m, naStepTrust)
	require.Equal(t, "j/k move · enter choose · esc back", naHintText(m))
	m = naAt(m, naStepReview)
	require.Equal(t, "j/k move · enter change or launch · esc back", naHintText(m))

	m = naReviewJump(t, m, naStepModel)
	require.Equal(t, "j/k move · enter choose · esc back to review", naHintText(m), "after a jump")
}

func TestNATaskHints(t *testing.T) {
	insert := "esc stop typing · :wq save and continue · :q! back without saving"
	normal := "i type · :wq save and continue · :q! back without saving"
	for _, tc := range []struct{ mode, want string }{
		{"", insert}, {"i", insert}, {"R", insert}, {"n", normal}, {"v", normal}, {"c", "enter run · esc cancel"},
	} {
		require.Equal(t, tc.want, naTaskHintText(naEditReport{Mode: tc.mode}, false), "mode %q", tc.mode)
	}
	require.Equal(t, "esc stop typing · :wq save and continue · :q! close", naTaskHintText(naEditReport{Mode: "i"}, true),
		"opened on the task step")

	m := naEditing(t, "hang")
	require.Equal(t, "esc stop typing · :wq save and continue · :q! close", naHintText(m), "no report yet: insert")
	_ = naStopEditor(m.NewAgent)
	m.NewAgent.EditErr = "✗ editor: it quit at once"
	require.Equal(t, "enter start vim again · esc close", naHintText(m))
	m.NewAgent.EditErr = ""
	require.Equal(t, "enter continue · esc close", naHintText(m), "no room for the box")
}

func TestNATrustRows(t *testing.T) {
	t.Run("the folder is the repo: always trusts this folder", func(t *testing.T) {
		m := naAt(naOpen(t, naModel(t)), naStepTrust)
		o, modes := naTrustChoices(m, m.NewAgent)
		require.Equal(t, o.SessionDir, o.AlwaysDir)
		require.Equal(t, []wizTrustMode{trustAsk, trustSession, trustAlways}, modes)
		out := naView(m)
		require.Contains(t, out, "Trust ~/dev/proj?")
		for _, row := range []string{"Ask me", "Trust for this session", "Always trust this folder"} {
			require.Contains(t, out, row)
		}
		require.NotContains(t, out, "auto_trust_dirs", "no setting IDs")
	})
	t.Run("a subfolder: always names the repo, with a line on the cursor", func(t *testing.T) {
		m, home, _, _ := spawnTrustWizard(t)
		m = naAt(m, naStepTrust)
		o, modes := naTrustChoices(m, m.NewAgent)
		require.NotEqual(t, o.SessionDir, o.AlwaysDir)
		require.Equal(t, filepath.Join(home, "dev", "proj"), o.AlwaysDir)
		out := naView(m)
		require.Contains(t, out, "Trust ~/dev/proj/pkg?")
		require.Contains(t, out, "Always trust ~/dev/proj")
		require.NotContains(t, out, "adds ~/dev/proj to trusted folders", "only with the cursor on it")
		m.NewAgent.TrustCur = slices.Index(modes, trustAlways)
		lines := strings.Split(strings.TrimRight(naView(m), "\n"), "\n")
		bottom := strings.TrimSpace(lines[len(lines)-4]) // one row over the last body row (mockup)
		require.Equal(t, "adds ~/dev/proj to trusted folders", bottom)
	})
	t.Run("marks: the choice ●, the others ○", func(t *testing.T) {
		m := naAt(naOpen(t, naModel(t)), naStepTrust)
		m = naChooseTrust(t, m, trustSession)
		out := naView(m)
		require.Contains(t, out, "●  Trust for this session")
		require.Contains(t, out, "○  Ask me")
		require.NotContains(t, out, "(•)")
	})
}

func TestNAAgentNotInstalledLine(t *testing.T) {
	m := naAt(naOpen(t, naModel(t)), naStepAgent)
	st := m.NewAgent
	require.NotEmpty(t, st.Missing)
	names := make([]string, len(st.Missing))
	for i, r := range st.Missing {
		names[i] = r.Tool.Name
	}
	out := naView(m)
	line := ""
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "not installed:") {
			line = strings.TrimSpace(l)
		}
	}
	require.NotEmpty(t, line, "one line under the list")
	full := "not installed: " + strings.Join(names, ", ")
	require.True(t, line == full || strings.HasPrefix(full, strings.TrimSuffix(line, "…")), "%q", line)
	for range len(st.Tools) + 3 {
		m, _ = naKey(m, key("j"))
	}
	require.Equal(t, len(st.Tools)-1, st.ToolIdx, "the line is not a row")
}

func TestNAListRows(t *testing.T) {
	m := naAt(naOpen(t, naModel(t)), naStepAgent)
	out := naView(m)
	require.Contains(t, out, "▸ ●  ")
	require.Contains(t, out, "○  ")
	require.NotContains(t, out, "( )")
	m = naAt(m, naStepModel)
	require.NotContains(t, naView(m), "detected", "no notes")
	require.NotRegexp(t, `effort +(low|medium|high|xhigh|max)`, naView(m), "effort has its own step")
}

func TestNASlider(t *testing.T) {
	m := naAt(naOpen(t, naModel(t)), naStepEffort)
	st := m.NewAgent
	opts := st.selection().effortOptions()
	require.GreaterOrEqual(t, len(opts), 2)
	lines := naSlider(st, 64)
	require.Len(t, lines, 3)
	dots := ansi.Strip(lines[0])
	require.Equal(t, len(opts), strings.Count(dots, "○")+strings.Count(dots, "●"))
	require.Equal(t, 1, strings.Count(dots, "●"))
	before, _, found := strings.Cut(dots, "●")
	require.True(t, found)
	require.Equal(t, st.EffortIdx, strings.Count(before, "○"), "● on the current level")
	require.Contains(t, dots, "━")
	require.Empty(t, strings.TrimSpace(ansi.Strip(lines[1])))
	names := ansi.Strip(lines[2])
	for _, o := range opts {
		require.Contains(t, names, o)
	}
	m, _ = naKey(m, key("h"))
	require.Contains(t, naView(m), "How hard should it think?")
	for _, l := range naSlider(st, 64) {
		require.Equal(t, 64, ansi.StringWidth(l))
	}
}

func TestNAContextAddRow(t *testing.T) {
	m := naAt(naOpen(t, naModel(t)), naStepContext)
	require.Contains(t, naView(m), "+ add files and folders")
	m, _ = naKey(m, key("enter"))
	require.Equal(t, naStepNames[naStepTrust], naStepNames[m.NewAgent.Step], "an empty list: enter goes on")

	m = naAt(m, naStepContext)
	m = naCtxPaste(m, "notes")
	st := m.NewAgent
	st.ItemIdx = len(st.Items)
	m, _ = naKey(m, key("enter"))
	require.Equal(t, naImportScreen, st.Screen, "enter on the add row opens the picker")

	m = naAt(naOpen(t, naModel(t)), naStepContext)
	m = naCtxPaste(m, "notes")
	m.NewAgent.ItemIdx = 0
	m, _ = naKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	require.NotEqual(t, naStepContext, m.NewAgent.Step, "enter on an item goes on")
	out := naView(naAt(m, naStepContext))
	require.Regexp(t, `paste  +paste 1 +5 B`, out)
}
