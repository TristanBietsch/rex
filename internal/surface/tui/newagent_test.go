package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/catalog/settings"
	"github.com/tristanbietsch/rex/internal/features/spawnctx"
)

// naModel is a board with settings loaded, HOME isolated, the folder rex
// runs in a checkout inside it, and claude and codex installed.
func naModel(t *testing.T) Model {
	t.Helper()
	home := t.TempDir()
	if r, err := filepath.EvalSymlinks(home); err == nil {
		home = r
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	proj := filepath.Join(home, "dev", "proj")
	require.NoError(t, os.MkdirAll(filepath.Join(proj, ".git"), 0o700))
	t.Chdir(proj)
	m := boardModel()
	m.Width, m.Height = 120, 40
	m.Store = settings.NewStore()
	m.StorePath = filepath.Join(home, "config.yaml")
	m.reloader = func(context.Context, string) error { return nil } // never a real daemon
	m.DaemonTools, m.toolsKnown = daemonTools(t, "claude", "codex"), true
	return m
}

// naKey sends k through updateKey and returns the command too.
func naKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) { return updateKey(m, k) }

// naOpen presses n. A fresh page (no draft, no notice) opens on the agent
// step; most tests are about the task and later steps, so naOpen then
// stands it on the task as if the steps before it were answered, and the
// task is the step it opened on. naOpenFresh leaves it on the agent step.
func naOpen(t *testing.T, m Model) Model {
	t.Helper()
	fresh := m.newAgentDraft == nil
	m = naOpenFresh(t, m)
	if fresh {
		naStandOnTask(m)
	}
	return m
}

// naStandOnTask moves a page that opened on the agent step (no notice) to
// the task, as if the steps before it were answered there and the page had
// opened on it.
func naStandOnTask(m Model) {
	st := m.NewAgent
	if st == nil || st.Notice != "" || st.Step != naStepAgent {
		return
	}
	naGo(m, naStepTask)
	st.Opened = naStepTask
	for s := range naStepTask {
		st.Done[s] = true
	}
}

// naNoop is a message Update ignores; sending it runs the per-message arms
// (the task step's editor starts).
type naNoop struct{}

// naUpdateOpen is n through Update, stood on the task (naStandOnTask), and
// one more message so the editor arms as it would on a page opened there.
func naUpdateOpen(m Model) Model {
	fresh := m.newAgentDraft == nil
	m = naUpdate(m, key("n"))
	if fresh {
		naStandOnTask(m)
	}
	return naUpdate(m, naNoop{})
}

func naOpenFresh(t *testing.T, m Model) Model {
	t.Helper()
	m, _ = naKey(m, key("n"))
	require.Equal(t, FocusNewAgent, m.Focus)
	require.NotNil(t, m.NewAgent)
	return m
}

// naAt moves the open page to step s, as a jump would.
func naAt(m Model, s naStep) Model {
	naGo(m, s)
	return m
}

// naClose is esc: on the step the page opened on (the task) it closes the
// page, the draft kept.
func naClose(m Model) (Model, tea.Cmd) {
	return naKey(m, key("esc"))
}

func naType(m Model, s string) Model {
	for _, r := range s {
		m, _ = naKey(m, key(string(r)))
	}
	return m
}

// naOpenable makes a command-test board able to open the page: HOME
// isolated, claude and codex installed.
func naOpenable(t *testing.T, m Model) Model {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	m.DaemonTools, m.toolsKnown = daemonTools(t, "claude", "codex"), true
	return m
}

func setFlag(t *testing.T, m Model, id string, v any) Model {
	t.Helper()
	require.NoError(t, m.Store.Set(id, v))
	return m
}

// naStepKeys walks enter from step from and returns the steps landed on, up
// to and including stop.
func naWalk(t *testing.T, m Model, stop naStep) (Model, []naStep) {
	t.Helper()
	var seen []naStep
	for range int(naStepCount) {
		if m.NewAgent.Step == stop {
			return m, seen
		}
		m, _ = naKey(m, key("enter"))
		seen = append(seen, m.NewAgent.Step)
	}
	t.Fatalf("enter never reached step %d: %v", stop, seen)
	return m, nil
}

func TestNewAgent_PasteNeverLaunches(t *testing.T) {
	m := naOpen(t, naModel(t))
	m, cmd := naKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("fix\nit\n"), Paste: true})
	require.Nil(t, cmd, "a paste never launches")
	require.Equal(t, FocusNewAgent, m.Focus)
	require.Equal(t, naStepTask, m.NewAgent.Step, "a paste never advances")
	require.Empty(t, m.PendingSelectSlug)
}

func TestNewAgent_NOpensPageAndCommandNewToo(t *testing.T) {
	m := naModel(t)
	on, _ := naKey(m, key("n"))
	require.Equal(t, FocusNewAgent, on.Focus)
	require.NotNil(t, on.NewAgent)
	require.Equal(t, naStepAgent, on.NewAgent.Step, "the page opens on the first step")
	cmdOn, _ := executeCommand(m, "new")
	require.Equal(t, FocusNewAgent, cmdOn.Focus)
}

func TestNewAgent_EnterWalksStepsSkippingSkills(t *testing.T) {
	m := naOpen(t, naModel(t))
	m = naAt(m, naStepAgent)
	_, seen := naWalk(t, m, naStepReview)
	require.Equal(t, []naStep{naStepModel, naStepEffort, naStepTask, naStepContext, naStepTrust, naStepReview}, seen,
		"no skill library: the skills step is skipped")

	// With a library the claude agent offers its skills.
	n := naModel(t)
	writeHomeSkill(t, filepathHome(t), "go-testing", "tests")
	n = naOpen(t, n)
	n = naAt(n, naStepAgent)
	_, seen = naWalk(t, n, naStepReview)
	require.Equal(t, []naStep{naStepModel, naStepEffort, naStepSkills, naStepTask, naStepContext, naStepTrust, naStepReview}, seen)
}

func TestNewAgent_EnterInTheEditorGoesNextNeverLaunches(t *testing.T) {
	m := naOpen(t, naModel(t))
	m.NewAgent.Task = "fix\nit\nnow"
	m, _ = naKey(m, tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	require.Equal(t, naStepTask, m.NewAgent.Step, "alt+enter never advances")

	m, cmd := naKey(m, key("enter"))
	require.Nil(t, cmd, "enter in the task editor never launches")
	require.False(t, m.NewAgent.Launching)
	require.Equal(t, naStepContext, m.NewAgent.Step, "it goes to the next step")
	require.Empty(t, m.PendingSelectSlug)
}

func TestNewAgent_SummaryLaunchesAndRemembers(t *testing.T) {
	m := naOpen(t, naModel(t))
	m.NewAgent.Task += "fix"
	m, _ = naWalk(t, m, naStepReview)
	st := m.NewAgent
	require.Equal(t, len(naSumTargets(m, st)), st.ReviewRow, "the cursor starts on the launch row")
	req, err := st.request(spawnCWD(m), existingSlugs(m))
	require.NoError(t, err)
	want := quickChoice{Tool: req.ToolID, Model: req.ModelID, Effort: req.Effort}

	m, cmd := naKey(m, key("enter"))
	require.NotNil(t, cmd, "enter on the launch row launches")
	require.True(t, m.NewAgent.Launching)
	require.Equal(t, req.Slug, m.PendingSelectSlug)
	m = naUpdate(m, newAgentLaunchedMsg{Slug: req.Slug, gen: m.NewAgent.launchGen})
	require.Equal(t, FocusBoard, m.Focus)
	require.Nil(t, m.NewAgent)
	require.Nil(t, m.newAgentDraft, "a launch clears the draft")
	require.Equal(t, &want, m.lastSpawn, "the launch is remembered (D3)")
}

func TestNewAgent_CtrlSLaunchesFromAnyStep(t *testing.T) {
	for step := range naStepCount {
		m := naOpen(t, naModel(t))
		if step == naStepTask || naSkipped(m, m.NewAgent, step) {
			continue // the task step never launches on ctrl+s
		}
		m = naAt(m, step)
		m, cmd := naKey(m, tea.KeyMsg{Type: tea.KeyCtrlS})
		require.NotNil(t, cmd, "step %d", step)
		require.True(t, m.NewAgent.Launching, "step %d", step)
	}
}

// With no editor running (here vim is not on PATH) ctrl+s on the task step
// still does not launch: the help says it never does there.
func TestNewAgent_CtrlSOnTaskWithoutEditorDoesNotLaunch(t *testing.T) {
	m := naOpen(t, naModel(t))
	st := m.NewAgent
	require.Equal(t, naStepTask, st.Step)
	require.Nil(t, st.Editor)
	st.EditErr = "✗ editor: vim is not on PATH; install vim to write the task"
	m, cmd := naKey(m, tea.KeyMsg{Type: tea.KeyCtrlS})
	require.Nil(t, cmd, "no NewSession request")
	require.False(t, m.NewAgent.Launching)
	require.Equal(t, naStepTask, m.NewAgent.Step)
}

func TestNewAgent_EscLadder(t *testing.T) {
	m := naOpen(t, naModel(t)) // opened on the task
	m, _ = naWalk(t, m, naStepReview)
	for _, want := range []naStep{naStepTrust, naStepContext, naStepTask} {
		m, _ = naKey(m, key("esc"))
		require.Equal(t, want, m.NewAgent.Step)
		require.Equal(t, FocusNewAgent, m.Focus)
	}
	m, cmd := naKey(m, key("esc"))
	require.Nil(t, cmd)
	require.Equal(t, FocusBoard, m.Focus, "esc on the opened step closes the page")
	require.NotNil(t, m.newAgentDraft)

	// Opened on the agent step (a notice), esc walks no further back.
	n := naModel(t)
	n.lastSpawn = &quickChoice{Tool: "grok"}
	n = naOpen(t, n)
	require.Equal(t, naStepAgent, n.NewAgent.Step, "a notice opens on the agent step")
	n, _ = naKey(n, key("esc"))
	require.Equal(t, FocusBoard, n.Focus)
}

func TestNewAgent_SummaryJumpAndReturn(t *testing.T) {
	m := naOpen(t, naModel(t))
	m.NewAgent.Task += "fix"
	m, _ = naWalk(t, m, naStepReview)
	launch := len(naSumTargets(m, m.NewAgent))

	// k walks up to the task row (agent, model, effort, task, context, trust, launch).
	m = naType(m, "kkk")
	require.Equal(t, launch-3, m.NewAgent.ReviewRow)
	m, cmd := naKey(m, key("enter"))
	require.Nil(t, cmd)
	require.Equal(t, naStepTask, m.NewAgent.Step, "enter on a step row jumps to it")
	require.True(t, m.NewAgent.ReturnToReview)
	m.NewAgent.Task += " more"
	m, _ = naKey(m, key("enter"))
	require.Equal(t, naStepReview, m.NewAgent.Step, "enter goes straight back")
	require.False(t, m.NewAgent.ReturnToReview)
	require.Equal(t, launch-3, m.NewAgent.ReviewRow, "the cursor stays on the row jumped from")

	// e jumps too; esc returns to the review.
	m, _ = naKey(m, key("e"))
	require.Equal(t, naStepTask, m.NewAgent.Step)
	m, _ = naKey(m, key("esc"))
	require.Equal(t, naStepReview, m.NewAgent.Step)
	require.Equal(t, FocusNewAgent, m.Focus)
}

// space picks the cursor's trust row and stays; the cursor opens on the
// current choice.
func TestNewAgent_TrustSpacePicksAndStays(t *testing.T) {
	m := naOpen(t, naModel(t))
	m = naAt(m, naStepTrust)
	require.Equal(t, trustAsk, m.NewAgent.Trust)
	require.Equal(t, 0, m.NewAgent.TrustCur, "the cursor opens on the current choice")
	m, _ = naKey(m, key("j"))
	require.Equal(t, 1, m.NewAgent.TrustCur, "the cursor moved to this session")
	require.Equal(t, trustAsk, m.NewAgent.Trust, "moving never picks")
	m, _ = naKey(m, key(" "))
	require.Equal(t, trustSession, m.NewAgent.Trust, "space picks")
	require.Equal(t, naStepTrust, m.NewAgent.Step, "and stays")
	m = naAt(m, naStepReview)
	m = naAt(m, naStepTrust)
	require.Equal(t, 1, m.NewAgent.TrustCur)
	m, _ = naKey(m, key("j"))
	m, _ = naKey(m, key(" "))
	require.Equal(t, trustAlways, m.NewAgent.Trust)
}

// Outside the home folder nothing can be saved: the folder offers no
// "always" row, and j stops on this session.
func TestNewAgent_TrustAlwaysOutsideHome(t *testing.T) {
	m := naModel(t)
	t.Chdir(t.TempDir())
	m = naOpen(t, m)
	m = naAt(m, naStepTrust)
	out := naView(m)
	require.Contains(t, out, "Trust for this session")
	require.NotContains(t, out, "Always trust")
	m, _ = naKey(m, key("j"))
	m, _ = naKey(m, key("j"))
	m, _ = naKey(m, key("j"))
	require.Equal(t, 1, m.NewAgent.TrustCur, "j stops on this session")
	m, _ = naKey(m, key(" "))
	require.Equal(t, trustSession, m.NewAgent.Trust)
}

func TestNewAgent_ContextAddRow(t *testing.T) {
	m := naOpen(t, naModel(t))
	m = naCtxPaste(m, nLines(9))
	m, _ = naKey(m, key("j"))
	require.Equal(t, 1, m.NewAgent.ItemIdx, "the last row is the add row")
	require.Contains(t, naView(m), "▸ ")
	require.Contains(t, naView(m), "+ add files and folders")
	m, _ = naKey(m, key("k"))
	m, _ = naKey(m, key("p"))
	require.Equal(t, naPreview, m.NewAgent.Screen, "p on an item previews")
	m, _ = naKey(m, key("esc"))
	m, _ = naKey(m, key("enter"))
	require.Equal(t, naStepTrust, m.NewAgent.Step, "enter on an item goes next")

	// No items: enter goes next.
	e := naOpen(t, naModel(t))
	e = naAt(e, naStepContext)
	e, _ = naKey(e, key("enter"))
	require.Equal(t, naStepTrust, e.NewAgent.Step)
}

func TestNewAgent_EscKeepsDraft(t *testing.T) {
	m := naOpen(t, naModel(t))
	m.NewAgent.Task = "keep me\nplease"
	m, cmd := naKey(m, key("esc"))
	require.Nil(t, cmd)
	require.Equal(t, FocusBoard, m.Focus, "the page opened on the task: esc closes it")
	require.Nil(t, m.NewAgent)
	require.NotNil(t, m.newAgentDraft)

	m = naOpen(t, m)
	require.Equal(t, "keep me\nplease", m.NewAgent.Task)
	require.Contains(t, ansi.Strip(m.View()), "keep me")
}

func TestNewAgent_DraftRestoresItsStep(t *testing.T) {
	m := naOpen(t, naModel(t))
	m.NewAgent.Task = "x"
	m = naAt(m, naStepTrust)
	m, _ = naKey(m, key("q"))
	require.Equal(t, FocusBoard, m.Focus)
	m = naOpen(t, m)
	require.Equal(t, naStepTrust, m.NewAgent.Step)
	require.Equal(t, naStepTrust, m.NewAgent.Opened, "esc closes from the step it opened on")
}

func TestNewAgent_DefaultsFromLastSpawn(t *testing.T) {
	m := naModel(t)
	first := naOpen(t, m)
	require.Equal(t, "claude", first.NewAgent.selection().selectedTool().ID, "default_spawn_tool")

	m.lastSpawn = &quickChoice{Tool: "codex"}
	m = naOpen(t, m)
	require.Equal(t, "codex", m.NewAgent.selection().selectedTool().ID, "the last launch wins")
	require.Equal(t, naStepTask, m.NewAgent.Step)

	// A remembered agent that is no longer offered falls back with a notice.
	m, _ = naKey(m, key("esc"))
	require.Equal(t, "codex", m.newAgentDraft.choice().Tool, "the draft keeps its agent")
	m.newAgentDraft = nil
	m.lastSpawn = &quickChoice{Tool: "grok"}
	m = naOpen(t, m)
	require.Equal(t, "claude", m.NewAgent.selection().selectedTool().ID)
	require.Contains(t, m.NewAgent.Notice, "grok isn't available")
	require.Empty(t, m.Notice, "the board never sees it")
	require.Equal(t, naStepAgent, m.NewAgent.Step, "a notice opens on the agent step")
	require.Contains(t, naView(m), "! grok isn't available; using claude")
	m, _ = naKey(m, key("enter"))
	require.Empty(t, m.NewAgent.Notice, "confirming the agent clears it")
}

func TestNewAgent_NoAgentInstalled(t *testing.T) {
	m := naModel(t)
	m.DaemonTools = daemonTools(t)
	m, _ = naKey(m, key("n"))
	require.Equal(t, FocusBoard, m.Focus)
	require.Contains(t, m.Err, "no agent is installed")
}

// While the daemon's tool list is not in, enter on the agent step waits.
func TestNewAgent_ToolsLoadingEnterIsANoOp(t *testing.T) {
	m := naModel(t)
	m.DaemonTools, m.toolsKnown = nil, false
	m = naAgentOpen(t, m)
	require.Contains(t, naView(m), "checking which agents are installed…")
	m, _ = naKey(m, key("enter"))
	require.Equal(t, naStepAgent, m.NewAgent.Step)
	m = adoptDaemonTools(m, daemonTools(t, "claude", "codex"))
	m, _ = naKey(m, key("enter"))
	require.Equal(t, naStepModel, m.NewAgent.Step)
}

func TestNewAgent_WheelMovesTheStepList(t *testing.T) {
	m := naAgentOpen(t, naModel(t))
	wheel := func(m Model, b tea.MouseButton) Model {
		return updateNewAgentMouse(m, tea.MouseMsg{Button: b, Action: tea.MouseActionPress})
	}
	m = wheel(m, tea.MouseButtonWheelDown)
	require.Equal(t, "codex", m.NewAgent.choice().Tool, "wheel down is j")
	m = wheel(m, tea.MouseButtonWheelUp)
	require.Equal(t, "claude", m.NewAgent.choice().Tool)

	m = naAt(m, naStepTask)
	m.NewAgent.Task = "abc"
	m = wheel(m, tea.MouseButtonWheelDown)
	require.Equal(t, "abc", m.NewAgent.Task, "the task ignores the wheel")
	require.Equal(t, naStepTask, m.NewAgent.Step)

	m = naAt(m, naStepReview)
	row := m.NewAgent.ReviewRow
	m = wheel(m, tea.MouseButtonWheelUp)
	require.Equal(t, row-1, m.NewAgent.ReviewRow)
}

// The failure of a launch lands where the fix is: a context problem on the
// context step, the rest on the summary under the launch row.
func TestNewAgent_LaunchFailureRouting(t *testing.T) {
	m := naOpen(t, naModel(t))
	m.NewAgent.Items = []spawnctx.Item{{Kind: spawnctx.File, Name: "gone.go", Bytes: 3}}
	m, cmd := naCtrlS(m)
	require.Nil(t, cmd)
	require.Equal(t, naStepContext, m.NewAgent.Step, "a path error goes to the context step")
	require.Contains(t, m.NewAgent.Err, "gone.go does not exist (any more). Go to context, x removes it.")
	require.Contains(t, naView(m), "✗ gone.go")

	n := naOpen(t, naModel(t))
	n.NewAgent.Launching, n.NewAgent.launchGen = true, -1
	n, _ = handleNewAgentLaunched(n, newAgentLaunchedMsg{Err: errors.New("daemon is not running"), gen: -1})
	require.Equal(t, naStepReview, n.NewAgent.Step, "any other failure lands on the summary")
	out := naView(n)
	lines := strings.Split(out, "\n")
	launch, errLine := -1, -1
	for i, l := range lines {
		if strings.Contains(l, "▶  Launch") && strings.Contains(l, "▸") {
			launch = i
		}
		if strings.Contains(l, "✗ launch failed") {
			errLine = i
		}
	}
	require.Greater(t, launch, 0)
	require.Greater(t, errLine, launch, "the error sits under the button")
}

func TestNewAgent_ViewFitsEverySize(t *testing.T) {
	for _, sz := range []goldenSize{{120, 40}, {80, 24}, {60, 20}, {59, 20}, {50, 20}, {40, 12}, {30, 8}} {
		for step := range naStepCount {
			m := naOpen(t, naModel(t))
			m.Width, m.Height = sz.w, sz.h
			m.NewAgent.Task = strings.Repeat("a long task line ", 12) + "\n日本語"
			m = naAt(m, step)
			lines := strings.Split(m.View(), "\n")
			require.Len(t, lines, sz.h, "step %d %dx%d", step, sz.w, sz.h)
			for i, l := range lines {
				require.LessOrEqual(t, ansi.StringWidth(l), sz.w, "step %d %dx%d line %d: %q", step, sz.w, sz.h, i, ansi.Strip(l))
			}
			_, taskQ, _ := naTaskTop(sz.h)
			if sz.h >= 12 && (step != naStepTask || taskQ) {
				qw := naListWidth(sz.w)
				if step == naStepTask {
					qw = max(naTrackSpan(sz.w)-2, 1)
				}
				q := ansi.Truncate(naQuestion(m, m.NewAgent), qw, "…")
				require.Contains(t, ansi.Strip(m.View()), q, "step %d %dx%d: the question always shows", step, sz.w, sz.h)
			}
		}
	}
}

// The review spaces its rows when they fit that way, else windows them on
// the cursor; the button stays under them.
func TestNewAgent_ReviewWindowed(t *testing.T) {
	m := naOpen(t, naModel(t))
	m.NewAgent.Task += "fix"
	for range 7 {
		m = naCtxPaste(m, nLines(9))
	}
	m = naAt(m, naStepReview)

	// 120x40: every row, a blank between them.
	m.Width, m.Height = 120, 40
	out := naView(m)
	require.Contains(t, out, "context    7 items")
	require.Contains(t, out, "▸ ")
	require.Contains(t, out, "▶  Launch")
	require.NotContains(t, out, "paste 1", "no item rows under context")

	// 50x12: the rows window around the cursor.
	m.Width, m.Height = 50, 12
	lines := strings.Split(naView(m), "\n")
	require.Len(t, lines, 12)
	require.Contains(t, strings.Join(lines, "\n"), "▶  Launch")
	for range 7 {
		m, _ = naKey(m, key("k"))
	}
	require.Contains(t, naView(m), "▸ agent")
}

// The task is plain text: all of it reaches the prompt, and its first line
// is the title.
func TestNARequestUsesTaskString(t *testing.T) {
	m := naOpen(t, naModel(t))
	m.NewAgent.Task = "fix the login\nkeep the session\nadd a test"
	req, err := m.NewAgent.request(spawnCWD(m), nil)
	require.NoError(t, err)
	require.Equal(t, "fix the login", req.Title)
	require.Contains(t, req.InitialPrompt, "fix the login\nkeep the session\nadd a test")
}

// Blank lines before the task are not its first line: the title and the
// review row take the first line with text, and the line count skips them.
func TestNATaskLeadingBlankLines(t *testing.T) {
	m := naOpen(t, naModel(t))
	m.NewAgent.Task = "\n  \n\nfix the bug\nadd a test"
	req, err := m.NewAgent.request(spawnCWD(m), nil)
	require.NoError(t, err)
	require.Equal(t, "fix the bug", req.Title)
	require.Contains(t, req.InitialPrompt, "fix the bug\nadd a test")
	require.NotContains(t, req.InitialPrompt, "\n\nfix the bug", "the prompt drops the leading blank lines")
	m = naAt(m, naStepReview)
	m.Width, m.Height = 120, 40
	require.Equal(t, "task       fix the bug +1 line", naReviewRowText(m, "task"))
}
