package tui

import (
	"os"
	"slices"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/features/spawnctx"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// Key-sequence tests of the new-agent page's lists under the shared
// navigator (nav.go): j/k, gg/G, ctrl+d and the wheel on each step.

func TestNewAgentNav_ModelListMotions(t *testing.T) {
	m := naModel(t)
	m.DaemonTools = cursorModels(t)
	m = naPickTool(t, naAgentOpen(t, m), "cursor")
	m = navPress(m, "enter", "ctrl+d")
	require.Greater(t, m.NewAgent.modelIdx(), 2, "ctrl+d moves half a window of models")
	m = navPress(m, "G")
	require.Equal(t, 199, m.NewAgent.modelIdx())
	require.Contains(t, naView(m), "model-199")
	m = navPress(m, "j")
	require.Equal(t, 199, m.NewAgent.modelIdx(), "j clamps at the last model")
	require.Equal(t, naStepModel, m.NewAgent.Step)
	m = navPress(m, "g", "g")
	require.Zero(t, m.NewAgent.modelIdx(), "gg: the first model")
	m = navPress(m, "/", "s", "o", "n", "enter", "j")
	require.Equal(t, "sonnet-4.6-thinking", m.NewAgent.choice().Model, "j after enter moves through the matches")
}

func TestNewAgentNav_EffortKeysOnTheEffortStep(t *testing.T) {
	m := naModelOpen(t, naModel(t))
	effort := m.NewAgent.choice().Effort
	m = navPress(m, "h", "left", "-")
	require.Equal(t, effort, m.NewAgent.choice().Effort, "the model step never changes the effort")
	m = navPress(m, "enter")
	require.Equal(t, naStepEffort, m.NewAgent.Step)
	m = pressN(m, "left", 6)
	require.Zero(t, m.NewAgent.EffortIdx, "← steps the effort down to the first")
	require.Equal(t, naStepEffort, m.NewAgent.Step, "and stays on the step")
	m = navPress(m, "right")
	require.Equal(t, 1, m.NewAgent.EffortIdx, "→ steps it up")
	m = navPress(m, "l", "l")
	require.Equal(t, 3, m.NewAgent.EffortIdx, "l steps it up")
	m = navPress(m, "h")
	require.Equal(t, 2, m.NewAgent.EffortIdx, "h steps it down")
	m = navPress(m, "j")
	require.Equal(t, 3, m.NewAgent.EffortIdx, "j is the next level")
	m = navPress(m, "k", "k")
	require.Equal(t, 1, m.NewAgent.EffortIdx, "k the one before")
	m = navPress(m, "G")
	require.Equal(t, len(m.NewAgent.selection().effortOptions())-1, m.NewAgent.EffortIdx, "G the last")
	m = navPress(m, "g", "g")
	require.Zero(t, m.NewAgent.EffortIdx, "gg the first")
	require.Equal(t, naStepEffort, m.NewAgent.Step)
}

func TestNewAgentNav_ImportReturnsToTheStep(t *testing.T) {
	m := naOpen(t, naModel(t))
	m = navPress(m, "ctrl+o")
	require.Equal(t, naSteps, m.NewAgent.Screen, "on the task step ctrl+o belongs to the editor")

	// From the context step ctrl+o opens the picker, and esc comes back there.
	m = naAt(m, naStepContext)
	m = navPress(m, "ctrl+o")
	require.Equal(t, naImportScreen, m.NewAgent.Screen)
	m = navPress(m, "esc")
	require.Equal(t, naSteps, m.NewAgent.Screen)
	require.Equal(t, naStepContext, m.NewAgent.Step, "esc comes back to the step it came from")
	m = naAt(m, naStepTrust)
	m = navPress(m, "ctrl+o")
	require.Equal(t, naSteps, m.NewAgent.Screen, "ctrl+o is for the context step")
}

func TestNewAgentNav_GThenOtherKeyIsNotGg(t *testing.T) {
	m := naModel(t)
	m.DaemonTools = daemonTools(t, "claude", "codex", "ollama")
	m = naAgentOpen(t, m)
	m = navPress(m, "j", "j", "g", "h", "g")
	require.Equal(t, "ollama", m.NewAgent.choice().Tool, "g h g is no gg")
}

// naSkillLibModel is naModel with a skill library in its HOME, so the claude
// agent's skills step applies.
func naSkillLibModel(t *testing.T) Model {
	t.Helper()
	m := naModel(t)
	writeHomeSkill(t, filepathHome(t), "go-testing", "tests")
	return m
}

// naPlainModelTools is the daemon tool list with claude and codex installed
// and claude reporting "plain" first: a model with no catalog entry, so no
// effort options.
func naPlainModelTools(t *testing.T) []protocol.ToolInfo {
	t.Helper()
	infos := daemonTools(t, "claude", "codex")
	for i := range infos {
		if infos[i].ID == "claude" {
			infos[i].Models = append([]protocol.ModelInfo{{ID: "plain", Name: "plain", Detected: true}}, infos[i].Models...)
		}
	}
	return infos
}

func TestNAStepOrder(t *testing.T) {
	m := naAt(naOpen(t, naSkillLibModel(t)), naStepAgent)
	seen := []naStep{m.NewAgent.Step}
	for range naStepCount - 1 {
		m, _ = naKey(m, key("enter"))
		seen = append(seen, m.NewAgent.Step)
	}
	require.Equal(t, []naStep{naStepAgent, naStepModel, naStepEffort, naStepSkills, naStepTask, naStepContext, naStepTrust, naStepReview}, seen)
	names := make([]string, len(seen))
	for i, s := range seen {
		names[i] = naStepNames[s]
	}
	require.Equal(t, []string{"agent", "model", "effort", "skills", "task", "context", "trust", "review"}, names)
}

func TestNASkips(t *testing.T) {
	t.Run("a model with no effort options skips effort both ways", func(t *testing.T) {
		m := naSkillLibModel(t)
		m.DaemonTools = naPlainModelTools(t)
		m = naAt(naOpen(t, m), naStepModel)
		require.False(t, naSkipped(m, m.NewAgent, naStepEffort), "the default model has effort options")
		m = navPress(m, "g", "g")
		require.Equal(t, "plain", m.NewAgent.choice().Model)
		require.True(t, naSkipped(m, m.NewAgent, naStepEffort))
		m, _ = naKey(m, key("enter"))
		require.Equal(t, naStepSkills, m.NewAgent.Step, "enter passes over effort")
		m, _ = naKey(m, key("esc"))
		require.Equal(t, naStepModel, m.NewAgent.Step, "esc passes over it too")
	})
	t.Run("a folder auto_trust_dirs covers skips trust", func(t *testing.T) {
		m := naAt(naOpen(t, naModel(t)), naStepTrust)
		m, _ = naKey(m, key("j"))
		m, _ = naKey(m, key(" "))
		require.Equal(t, trustSession, m.NewAgent.Trust)
		require.NoError(t, m.Store.Set("auto_trust_dirs", spawnCWD(m)))
		m = naAt(m, naStepContext)
		m, _ = naKey(m, key("enter"))
		require.Equal(t, naStepReview, m.NewAgent.Step, "enter passes over trust")
		require.True(t, naSkipped(m, m.NewAgent, naStepTrust))
		require.Equal(t, trustAsk, m.NewAgent.Trust, "nothing to choose for a covered folder")
		require.Equal(t, "trust      trusted", naReviewRowText(m, "trust"), "review names the covering rule, not the reset choice")
		m, _ = naKey(m, key("esc"))
		require.Equal(t, naStepContext, m.NewAgent.Step, "esc passes over it too")
	})
	t.Run("a refused folder skips trust", func(t *testing.T) {
		m := naOpen(t, naModel(t))
		home, err := os.UserHomeDir()
		require.NoError(t, err)
		t.Chdir(home) // the home folder can never be trusted
		m.NewAgent.Trust, m.NewAgent.TrustFor = trustSession, spawnCWD(m)
		m = naAt(m, naStepContext)
		m, _ = naKey(m, key("enter"))
		require.Equal(t, naStepReview, m.NewAgent.Step, "enter passes over trust")
		require.True(t, naSkipped(m, m.NewAgent, naStepTrust))
		require.Equal(t, trustAsk, m.NewAgent.Trust, "a refused folder is always ask")
		require.Equal(t, "trust      ask", naReviewRowText(m, "trust"), "review drops the session choice made before the refusal")
		m, _ = naKey(m, key("esc"))
		require.Equal(t, naStepContext, m.NewAgent.Step, "esc passes over it too")
	})
}

func TestNABack(t *testing.T) {
	m := naOpen(t, naModel(t)) // opened on the task
	require.Equal(t, naStepTask, m.NewAgent.Opened)
	m = naAt(m, naStepTrust)
	m, _ = naKey(m, key("esc"))
	require.Equal(t, naStepContext, m.NewAgent.Step, "a middle step goes one back")

	// After a jump from review, esc returns to review, on the row jumped from.
	m = naAt(m, naStepReview)
	m, _ = naKey(m, key("k"))
	row := m.NewAgent.ReviewRow
	m, _ = naKey(m, key("enter"))
	require.Equal(t, naStepTrust, m.NewAgent.Step)
	require.True(t, m.NewAgent.ReturnToReview)
	m, _ = naKey(m, key("esc"))
	require.Equal(t, naStepReview, m.NewAgent.Step, "back to review")
	require.Equal(t, row, m.NewAgent.ReviewRow)
	require.False(t, m.NewAgent.ReturnToReview)

	// On the step the page opened on, esc closes it and keeps the draft.
	m = naAt(m, naStepTask)
	m, cmd := naKey(m, key("esc"))
	require.Nil(t, cmd)
	require.Equal(t, FocusBoard, m.Focus)
	require.NotNil(t, m.newAgentDraft)

	// On the agent step, not the one opened on, there is nothing before it.
	a := naAt(naOpen(t, naModel(t)), naStepAgent)
	require.NotEqual(t, naStepAgent, a.NewAgent.Opened)
	a, cmd = naBack(a)
	require.Nil(t, cmd)
	require.Equal(t, FocusBoard, a.Focus)
	require.Nil(t, a.NewAgent)
	require.NotNil(t, a.newAgentDraft, "the draft is kept")
}

func TestNATrustEnterPicks(t *testing.T) {
	m := naAt(naOpen(t, naModel(t)), naStepTrust)
	require.Equal(t, trustAsk, m.NewAgent.Trust)
	_, rows := naTrustChoices(m, m.NewAgent)
	m.NewAgent.TrustCur = slices.Index(rows, trustSession)
	require.Positive(t, m.NewAgent.TrustCur)
	m, cmd := naKey(m, key("enter"))
	require.Nil(t, cmd, "enter on trust never launches")
	require.Equal(t, trustSession, m.NewAgent.Trust, "enter picks the cursor row")
	require.Equal(t, spawnCWD(m), m.NewAgent.TrustFor)
	require.Equal(t, naStepReview, m.NewAgent.Step, "and goes on")
}

func TestNAContextEnterGoesOn(t *testing.T) {
	item := []spawnctx.Item{{Kind: spawnctx.Paste, Name: "paste 1", Text: "one\ntwo\n", Bytes: 8}}
	m := naOpen(t, naModel(t))
	m.NewAgent.Items = item
	m = naAt(m, naStepContext)
	require.Zero(t, m.NewAgent.ItemIdx, "the cursor is on the item")
	m, _ = naKey(m, key("enter"))
	require.Equal(t, naSteps, m.NewAgent.Screen, "no preview")
	require.Equal(t, naStepTrust, m.NewAgent.Step, "enter on an item goes on")

	m = naAt(m, naStepContext)
	m, _ = naKey(m, key("p"))
	require.Equal(t, naPreview, m.NewAgent.Screen, "p opens the preview")
	require.Equal(t, naStepContext, m.NewAgent.Step)

	// Trust skipped: enter goes on to review.
	c := naOpen(t, naModel(t))
	require.NoError(t, c.Store.Set("auto_trust_dirs", spawnCWD(c)))
	c.NewAgent.Items = item
	c = naAt(c, naStepContext)
	c, _ = naKey(c, key("enter"))
	require.Equal(t, naSteps, c.NewAgent.Screen)
	require.Equal(t, naStepReview, c.NewAgent.Step)
}

func TestNARemovedKeys(t *testing.T) {
	removed := []tea.KeyMsg{
		key("1"), key("2"), key("3"), key("4"), key("5"), key("6"), key("7"), key("8"),
		{Type: tea.KeyTab}, {Type: tea.KeyShiftTab}, {Type: tea.KeyCtrlG}, {Type: tea.KeyCtrlT}, {Type: tea.KeyCtrlA},
	}
	for _, step := range []naStep{naStepAgent, naStepModel, naStepEffort, naStepSkills, naStepContext, naStepTrust, naStepReview} {
		m := naAt(naOpen(t, naSkillLibModel(t)), step)
		for _, k := range removed {
			m, _ = naKey(m, k)
			require.Equal(t, FocusNewAgent, m.Focus, "%s: %s", naStepNames[step], k)
			require.Equal(t, step, m.NewAgent.Step, "%s: %s moves nothing", naStepNames[step], k)
			require.Equal(t, trustAsk, m.NewAgent.Trust, "%s: %s picks no trust", naStepNames[step], k)
		}
	}
}

// naReviewJump goes to the review and opens step s's row, as enter there does.
func naReviewJump(t *testing.T, m Model, s naStep) Model {
	t.Helper()
	m = naAt(m, naStepReview)
	i := slices.Index(naSumTargets(m, m.NewAgent), s)
	require.GreaterOrEqual(t, i, 0, "the review has a %s row", naStepNames[s])
	m.NewAgent.ReviewRow = i
	m, _ = naKey(m, key("enter"))
	require.Equal(t, s, m.NewAgent.Step)
	require.True(t, m.NewAgent.ReturnToReview)
	return m
}

// naEnterWalk presses enter once per step in want and checks where each lands.
func naEnterWalk(t *testing.T, m Model, want ...naStep) Model {
	t.Helper()
	for _, s := range want {
		m, _ = naKey(m, key("enter"))
		require.Equal(t, naStepNames[s], naStepNames[m.NewAgent.Step])
	}
	return m
}

// After a jump from review, enter returns to review at once, unless the jump
// was to the agent and the agent changed: then it walks the model, effort and
// skills steps that apply first.
func TestNAReviewJumpReturns(t *testing.T) {
	t.Run("effort goes straight back even when skills applies", func(t *testing.T) {
		m := naOpen(t, naSkillLibModel(t))
		require.False(t, naSkipped(m, m.NewAgent, naStepSkills))
		m = naReviewJump(t, m, naStepEffort)
		m, _ = naKey(m, key("h"))
		naEnterWalk(t, m, naStepReview)
	})
	t.Run("model goes straight back", func(t *testing.T) {
		m := naReviewJump(t, naOpen(t, naSkillLibModel(t)), naStepModel)
		m, _ = naKey(m, key("j"))
		naEnterWalk(t, m, naStepReview)
	})
	t.Run("the same agent goes straight back", func(t *testing.T) {
		m := naReviewJump(t, naOpen(t, naSkillLibModel(t)), naStepAgent)
		naEnterWalk(t, m, naStepReview)

		m = naReviewJump(t, m, naStepAgent)
		m = navPress(m, "j", "k") // away and back: the same agent picked
		require.Equal(t, "claude", m.NewAgent.choice().Tool)
		naEnterWalk(t, m, naStepReview)
	})
	t.Run("a different agent walks model, effort and skills", func(t *testing.T) {
		m := naSkillLibModel(t)
		m.lastSpawn = &quickChoice{Tool: "codex"}
		m = naReviewJump(t, naOpen(t, m), naStepAgent)
		m = navPress(m, "k")
		require.Equal(t, "claude", m.NewAgent.choice().Tool)
		m = naEnterWalk(t, m, naStepModel, naStepEffort, naStepSkills, naStepReview)
		require.Equal(t, 0, m.NewAgent.ReviewRow, "back on the agent row")
	})
	t.Run("a different agent walks only the steps that apply", func(t *testing.T) {
		// claude to codex: codex has no skill_args.
		m := naReviewJump(t, naOpen(t, naSkillLibModel(t)), naStepAgent)
		m = navPress(m, "j")
		require.Equal(t, "codex", m.NewAgent.choice().Tool)
		naEnterWalk(t, m, naStepModel, naStepEffort, naStepReview)

		// codex to claude, whose first model has no effort options.
		c := naSkillLibModel(t)
		c.DaemonTools = naPlainModelTools(t)
		c.lastSpawn = &quickChoice{Tool: "codex"}
		c = naReviewJump(t, naOpen(t, c), naStepAgent)
		c = navPress(c, "k")
		require.Equal(t, "plain", c.NewAgent.choice().Model)
		naEnterWalk(t, c, naStepModel, naStepSkills, naStepReview)
	})
	t.Run("esc during the walk returns to review", func(t *testing.T) {
		m := naReviewJump(t, naOpen(t, naSkillLibModel(t)), naStepAgent)
		m = navPress(m, "j")
		m = naEnterWalk(t, m, naStepModel)
		m, _ = naKey(m, key("esc"))
		require.Equal(t, naStepReview, m.NewAgent.Step)
		require.Equal(t, 0, m.NewAgent.ReviewRow)
	})
}

func TestNACtrlSLaunches(t *testing.T) {
	for _, step := range []naStep{naStepAgent, naStepModel, naStepEffort, naStepSkills, naStepContext, naStepTrust, naStepReview} {
		m := naOpen(t, naSkillLibModel(t))
		require.False(t, naSkipped(m, m.NewAgent, step), naStepNames[step])
		m = naAt(m, step)
		m, cmd := naKey(m, tea.KeyMsg{Type: tea.KeyCtrlS})
		require.NotNil(t, cmd, naStepNames[step])
		require.True(t, m.NewAgent.Launching, naStepNames[step])
	}
}

// naHL presses k (H or L) once per step in want and checks where each
// lands: neither key ever closes the page.
func naHL(t *testing.T, m Model, k string, want ...naStep) Model {
	t.Helper()
	for _, s := range want {
		m, _ = naKey(m, key(k))
		require.NotNil(t, m.NewAgent, "%s never closes the page", k)
		require.Equal(t, naStepNames[s], naStepNames[m.NewAgent.Step], k)
	}
	return m
}

// H goes back a step and never closes the page; L goes on only from a
// completed step: one left with enter, or one before the step the page
// opened on. Both pass over the steps that do not apply.
func TestNAStepHL(t *testing.T) {
	t.Run("back to the first step, forward to the first not completed", func(t *testing.T) {
		m := naOpen(t, naSkillLibModel(t)) // opened on the task
		m = naHL(t, m, "H", naStepSkills, naStepEffort, naStepModel, naStepAgent, naStepAgent)
		m = naHL(t, m, "L", naStepModel, naStepEffort, naStepSkills, naStepTask, naStepTask)
		m = naEnterWalk(t, m, naStepContext)
		m = naHL(t, m, "H", naStepTask)
		naHL(t, m, "L", naStepContext, naStepContext)
	})
	t.Run("skipped steps are passed over", func(t *testing.T) {
		m := naOpen(t, naModel(t)) // no skill library: skills does not apply
		require.True(t, naSkipped(m, m.NewAgent, naStepSkills))
		m = naHL(t, m, "H", naStepEffort)
		naHL(t, m, "L", naStepTask)
	})
	t.Run("another agent un-completes model, effort and skills", func(t *testing.T) {
		m := naOpen(t, naSkillLibModel(t))
		m = naHL(t, m, "H", naStepSkills, naStepEffort, naStepModel, naStepAgent)
		m = navPress(m, "j")
		require.Equal(t, "codex", m.NewAgent.choice().Tool)
		for _, s := range []naStep{naStepModel, naStepEffort, naStepSkills} {
			require.False(t, m.NewAgent.Done[s], naStepNames[s])
		}
		naHL(t, m, "L", naStepModel, naStepModel)
	})
	t.Run("another model un-completes effort", func(t *testing.T) {
		m := naOpen(t, naSkillLibModel(t))
		m = naHL(t, m, "H", naStepSkills, naStepEffort, naStepModel)
		m = navPress(m, "j")
		require.True(t, m.NewAgent.Done[naStepModel])
		require.False(t, m.NewAgent.Done[naStepEffort])
		naHL(t, m, "L", naStepEffort, naStepEffort)
	})
	t.Run("they leave a jump from the review", func(t *testing.T) {
		m := naReviewJump(t, naOpen(t, naSkillLibModel(t)), naStepEffort)
		m = naHL(t, m, "H", naStepModel)
		require.False(t, m.NewAgent.ReturnToReview)
		m, _ = naKey(m, key("esc"))
		require.Equal(t, naStepAgent, m.NewAgent.Step, "esc is one step back again")
	})
	t.Run("the draft keeps what was completed", func(t *testing.T) {
		m := naEnterWalk(t, naOpen(t, naSkillLibModel(t)), naStepContext)
		m, _ = naKey(m, key("q"))
		require.Nil(t, m.NewAgent)
		m = naOpen(t, m)
		require.Equal(t, naStepContext, m.NewAgent.Step)
		m = naHL(t, m, "H", naStepTask)
		naHL(t, m, "L", naStepContext)
	})
	t.Run("not while the model filter takes keys", func(t *testing.T) {
		m := naOpen(t, naSkillLibModel(t))
		m = naHL(t, m, "H", naStepSkills, naStepEffort, naStepModel)
		m = navPress(m, "/", "H")
		require.Equal(t, naStepModel, m.NewAgent.Step)
		require.Equal(t, "H", m.NewAgent.Filter)
	})
}
