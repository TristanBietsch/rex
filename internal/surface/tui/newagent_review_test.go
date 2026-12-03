package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// A trust choice made for one folder never reaches the launch from another:
// the draft drops it on reopen, and the request clamps what the folder
// offers (refused, outside the home folder, covered).
func TestNewAgent_StaleTrustChoiceIsDropped(t *testing.T) {
	m := naOpen(t, naModel(t))
	m = naChooseTrust(t, m, trustAlways)
	m, _ = naKey(m, key("esc"))

	other := filepath.Join(os.Getenv("HOME"), "dev", "other")
	require.NoError(t, os.MkdirAll(filepath.Join(other, ".git"), 0o700)) //nolint:gosec // G703: a test folder under its own temp HOME.
	t.Chdir(other)
	m = naOpen(t, m)
	require.Equal(t, trustAsk, m.NewAgent.Trust, "the choice was for another folder")

	// A request built from a stale choice in a refused folder (the home
	// folder) is not refused, and nothing is saved.
	st := m.NewAgent
	st.Trust, st.TrustFor = trustSession, ""
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	t.Chdir(home)
	req, err := st.request(spawnCWD(m), nil)
	require.NoError(t, err)
	m, req, ok := newAgentTrustRequest(m, spawnCWD(m), req)
	require.True(t, ok)
	require.False(t, req.TrustFolder)
	require.Equal(t, trustAsk, m.NewAgent.Trust)

	// "always" outside the home folder has no entry to save: back to ask.
	t.Chdir(t.TempDir())
	st.Trust = trustAlways
	req, err = st.request(spawnCWD(m), nil)
	require.NoError(t, err)
	m, req, ok = newAgentTrustRequest(m, spawnCWD(m), req)
	require.True(t, ok)
	require.False(t, req.TrustFolder)
	require.Empty(t, m.Store.String("auto_trust_dirs"))
	_ = m
}

// On a short screen the trust rows window on the cursor: the cursor's row
// stays visible, under the question.
func TestNewAgent_TrustStepWindowsOnTheCursor(t *testing.T) {
	m := naOpen(t, naModel(t))
	m.Width, m.Height = 40, 12
	m = naAt(m, naStepTrust)
	m.NewAgent.TrustCur = 2
	out := naView(m)
	lines := strings.Split(out, "\n")
	require.Len(t, lines, 12)
	require.Contains(t, out, "▸ ○  Always trust this folder")
	require.Contains(t, out, "Trust ~/dev/proj?")
	m, _ = naKey(m, key(" "))
	require.Equal(t, trustAlways, m.NewAgent.Trust)
}

// The notice, the progress line and a long error never push the Launch
// button or a list's question off a short screen.
func TestNewAgent_UnderLinesAreBoundedByTheBody(t *testing.T) {
	long := "✗ launch failed: " + strings.Repeat("the daemon is unhappy, ", 12) + "Your draft is kept."
	for _, step := range []naStep{naStepTask, naStepContext, naStepReview} {
		for _, sz := range []goldenSize{{40, 12}, {40, 9}, {30, 8}} {
			m := naModel(t)
			m.lastSpawn = &quickChoice{Tool: "grok"}
			m = naOpen(t, m)
			m.Width, m.Height = sz.w, sz.h
			m = naAt(m, step)
			m.NewAgent.Err = long
			m.NewAgent.Launching = step == naStepTask
			lines := strings.Split(m.View(), "\n")
			require.Len(t, lines, sz.h)
			out := ansi.Strip(m.View())
			if _, taskQ, _ := naTaskTop(sz.h); step == naStepContext || step == naStepTask && taskQ {
				q := ansi.Truncate(naQuestion(m, m.NewAgent), naListWidth(sz.w), "…")
				require.Contains(t, out, q, "step %d %dx%d", step, sz.w, sz.h)
			}
			if step == naStepReview && sz.h >= 9 {
				require.Contains(t, out, "▶  Launch", "%dx%d: the button shows", sz.w, sz.h)
				if sz.h >= 12 {
					require.Contains(t, out, "✗ launch", "%dx%d: and the first error line", sz.w, sz.h)
				}
			}
		}
	}
}

// A tool list change that removes a step leaves the summary cursor on a step
// row, never on the launch row.
func TestNewAgent_RefreshKeepsSummaryCursorOffLaunch(t *testing.T) {
	m := naModel(t)
	writeHomeSkill(t, filepathHome(t), "go-testing", "tests")
	m.DaemonTools = daemonTools(t, "claude", "cursor")
	m = naOpen(t, m)
	m = naAt(m, naStepReview)
	targets := naSumTargets(m, m.NewAgent)
	m.NewAgent.ReviewRow = 3 // the skills row
	require.Equal(t, naStepSkills, targets[3])
	data, err := json.Marshal(protocol.ToolsChanged{Tools: daemonTools(t, "cursor")})
	require.NoError(t, err)
	m = m.applyEvent(protocol.Envelope{Type: protocol.EventToolsChanged, Data: data})
	st := m.NewAgent
	require.Less(t, st.ReviewRow, len(naSumTargets(m, st)), "the cursor is on a step row")
	m, cmd := naKey(m, key("enter"))
	require.Nil(t, cmd, "enter does not launch")
	require.False(t, m.NewAgent.Launching)
}

// Leaving the agent step by any route ends the open-time notice: enter, or
// a jump (as from the review).
func TestNewAgent_NoticeEndsWhenLeavingTheAgentStep(t *testing.T) {
	leave := map[string]func(Model) Model{
		"enter": func(m Model) Model { m, _ = naKey(m, key("enter")); return m },
		"jump":  func(m Model) Model { return naAt(m, naStepContext) },
	}
	for name, by := range leave {
		m := naModel(t)
		m.lastSpawn = &quickChoice{Tool: "grok"}
		m = naOpen(t, m)
		require.Equal(t, naStepAgent, m.NewAgent.Step)
		require.NotEmpty(t, m.NewAgent.Notice)
		m = by(m)
		require.NotEqual(t, naStepAgent, m.NewAgent.Step, name)
		require.Empty(t, m.NewAgent.Notice, name)
	}
}

func TestNewAgent_NarrowHintsKeepEscAndHelp(t *testing.T) {
	m := naOpen(t, naModel(t))
	for _, step := range []naStep{naStepAgent, naStepModel, naStepEffort, naStepSkills, naStepContext, naStepTrust, naStepReview} {
		m = naAt(m, step)
		var keys []string
		for _, h := range naHints(m, m.NewAgent, true) {
			keys = append(keys, h[0])
		}
		require.Contains(t, keys, "esc", "step %d", step)
		require.NotContains(t, keys, "?", "step %d: ? is in help, not the footer", step)
		require.LessOrEqual(t, len(keys), 4)
	}
}

// :new! drops the kept draft and opens a fresh page; :new restores it.
func TestCommand_NewBangClearsTheDraft(t *testing.T) {
	m := naOpen(t, naModel(t))
	m.NewAgent.Task = "keep me"
	m, _ = naKey(m, key("esc"))
	require.NotNil(t, m.newAgentDraft)

	kept, _ := executeCommand(m, "new")
	require.Equal(t, "keep me", kept.NewAgent.Task)

	fresh, _ := executeCommand(m, "new!")
	require.Equal(t, FocusNewAgent, fresh.Focus)
	require.True(t, fresh.NewAgent.Task == "")
	require.Nil(t, fresh.newAgentDraft)
}

// naReviewRowText is the review row for step name, stripped and trimmed, or
// "": the first such line under the question (the progress bar names the
// steps too).
func naReviewRowText(m Model, name string) string {
	_, below, _ := strings.Cut(naView(m), "Ready to launch")
	for _, l := range strings.Split(below, "\n") {
		l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "▸"))
		if strings.HasPrefix(l, name+" ") {
			return l
		}
	}
	return ""
}

func TestNAReviewRows(t *testing.T) {
	m := naOpen(t, naModel(t))
	m.NewAgent.Task = "fix the flaky test\ntwo\nthree\nfour"
	for range 3 {
		m = naCtxPaste(m, strings.Repeat("a", 2150))
	}
	m = naAt(m, naStepReview)
	m.Width, m.Height = 120, 40
	st := m.NewAgent
	sel := st.selection()
	require.Contains(t, naView(m), "Ready to launch")
	require.Regexp(t, `^agent +\S+ +`+sel.selectedTool().Name+`$`, naReviewRowText(m, "agent"), "icon and name")
	require.Equal(t, "model      "+sel.selectedModel().Name, naReviewRowText(m, "model"))
	require.Equal(t, "effort     "+sel.currentEffort(), naReviewRowText(m, "effort"))
	require.Equal(t, "skills     none", naReviewRowText(m, "skills"))
	require.Equal(t, "task       fix the flaky test +3 lines", naReviewRowText(m, "task"))
	require.Equal(t, "context    3 items · 6.3 KB", naReviewRowText(m, "context"))
	require.Equal(t, "trust      ask", naReviewRowText(m, "trust"))
	st.Trust = trustSession
	require.Equal(t, "trust      this session", naReviewRowText(m, "trust"))
	require.NotContains(t, naView(m), "slug")
	require.NotContains(t, naView(m), "$ rex new")
	require.NotContains(t, naView(m), "prompt ")

	require.Equal(t, len(naSumTargets(m, st)), st.ReviewRow, "the cursor opens on Launch")
	out := naView(m)
	require.Contains(t, out, "▶  Launch")
	require.Contains(t, out, "╭"+strings.Repeat("─", 20)+"╮", "a box on a tall terminal")
	m.Height = 24
	require.NotContains(t, naView(m), "╭"+strings.Repeat("─", 20)+"╮", "one row below 30")
	require.Contains(t, naView(m), "▶  Launch")
	st.Launching = true
	require.Contains(t, naView(m), "starting…")
	require.NotContains(t, naView(m), "▶  Launch")
	st.Launching = false

	// A model with no effort levels (as in ToolsChangedDropsTheEffortRow).
	p := pickerModel(t, "claude", "qwen")
	p, _ = executeCommand(p, "new")
	p = naAt(p, naStepModel)
	infos := daemonTools(t, "claude", "qwen")
	for i := range infos {
		if infos[i].ID == "claude" {
			infos[i].Models = []protocol.ModelInfo{{ID: "plain", Name: "plain", Detected: true}}
		}
	}
	data, err := json.Marshal(protocol.ToolsChanged{Tools: infos})
	require.NoError(t, err)
	p = p.applyEvent(protocol.Envelope{Type: protocol.EventToolsChanged, Data: data})
	p = sendKey(p, key("j"))
	p = sendKey(p, key("k"))
	require.Empty(t, p.NewAgent.selection().currentEffort())
	p = naAt(p, naStepReview)
	p.Width, p.Height = 120, 40
	require.Equal(t, "model      "+p.NewAgent.selection().selectedModel().Name, naReviewRowText(p, "model"))
	require.Equal(t, "effort     n/a", naReviewRowText(p, "effort"))

	for _, l := range naLaunchButton(true, true, "▶  Launch") {
		require.Equal(t, 22, ansi.StringWidth(l))
	}
	require.Len(t, naLaunchButton(false, true, "▶  Launch"), 3)
	require.Len(t, naLaunchButton(false, false, "▶  Launch"), 1)
}

func TestNALaunchErrorWraps(t *testing.T) {
	words := make([]string, 0, 25)
	for i := range 24 {
		words = append(words, fmt.Sprintf("cause%02d", i))
	}
	cause := strings.Join(words, " ") + " causeEND"
	require.Len(t, cause, 200, "a 200-character daemon error")
	for _, sz := range []goldenSize{{80, 24}, {120, 40}} {
		m := naAt(naOpen(t, naModel(t)), naStepReview)
		m.Width, m.Height = sz.w, sz.h
		m.NewAgent.Err = "✗ launch failed: " + cause + ". Your draft is kept."
		out := naView(m)
		lines := strings.Split(out, "\n")
		require.Len(t, lines, sz.h)
		joined := strings.Join(strings.Fields(out), " ")
		require.Contains(t, joined, "✗ launch failed: "+cause+". Your draft is kept.", "%dx%d: in full", sz.w, sz.h)
		require.NotContains(t, out, "…", "%dx%d", sz.w, sz.h)
		launch, first := -1, -1
		for i, l := range lines {
			if strings.Contains(l, "▶  Launch") {
				launch = i
			}
			if first < 0 && strings.Contains(l, "cause") {
				first = i
			}
		}
		require.Greater(t, first, launch, "%dx%d: under the button", sz.w, sz.h)
	}

	// Too short for all of it: the view still fits, and the end of the cause stays.
	for _, sz := range []goldenSize{{40, 12}, {30, 8}} {
		m := naAt(naOpen(t, naModel(t)), naStepReview)
		m.Width, m.Height = sz.w, sz.h
		m.NewAgent.Err = "✗ launch failed: " + cause + ". Your draft is kept."
		view := m.View()
		lines := strings.Split(view, "\n")
		require.Len(t, lines, sz.h, "%dx%d", sz.w, sz.h)
		for _, l := range lines {
			require.LessOrEqual(t, ansi.StringWidth(l), sz.w, "%dx%d: %q", sz.w, sz.h, ansi.Strip(l))
		}
		require.Contains(t, ansi.Strip(view), "✗ launch failed", "%dx%d: the start stays", sz.w, sz.h)
		require.Contains(t, ansi.Strip(view), "kept.", "%dx%d: the end stays", sz.w, sz.h)
	}
}
