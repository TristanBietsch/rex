package tui

import (
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/tristanbietsch/rex/internal/catalog/registry"
	"github.com/tristanbietsch/rex/internal/features/audio"
	"github.com/tristanbietsch/rex/internal/features/skills"
	"github.com/tristanbietsch/rex/internal/features/spawnctx"
	"github.com/tristanbietsch/rex/internal/wire/client"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// The new-agent page (R16, R21): n and :new open one full-screen page that
// walks eight steps, one per screen: agent, model, effort, skills, task,
// context, trust, review. A step with nothing to decide is skipped both
// ways (naSkipped). A progress bar names the steps; the current one is a
// `› key  question` line with its body under it. enter
// moves on; on the review it launches (ctrl+s launches from any step but
// the task). esc goes back one step (naBack); on the step the page opened
// on, or the first step, it closes the page, keeping the draft in memory for
// the next n (D4); nothing of it is written to disk.

// naStep is a step of the flow, in order.
type naStep int

const (
	naStepAgent naStep = iota
	naStepModel
	naStepEffort
	naStepSkills
	naStepTask
	naStepContext
	naStepTrust
	naStepReview
	naStepCount
)

// naStepNames are the steps' names, in order.
var naStepNames = [naStepCount]string{"agent", "model", "effort", "skills", "task", "context", "trust", "review"}

// naScreen is what the body shows: the step itself, one context item's
// preview (newagent_preview.go), or the import picker (newagent_import.go).
type naScreen int

const (
	naSteps naScreen = iota
	naPreview
	naImportScreen
)

// NewAgentState lives on Model while Focus == FocusNewAgent, and as
// Model.newAgentDraft after esc.
type NewAgentState struct {
	// Step is the current step, Opened the one the page opened on (esc
	// closes the page from there), ReturnToReview is set after a jump from
	// the review: enter and esc go back to it, and ReviewRow is its cursor.
	Step           naStep
	Opened         naStep
	ReturnToReview bool
	ReviewRow      int
	// Done marks the completed steps: left with enter, or before the step
	// the page opened on. L goes on only from one (naHLStep). Another agent
	// clears model, effort and skills; another model clears effort.
	Done [naStepCount]bool
	// jumpTool is the agent when the review jumped to a step; reviewWalk is
	// set once enter on the agent step picked another one, so the model,
	// effort and skills steps come before the review again.
	jumpTool   string
	reviewWalk bool
	Screen     naScreen
	// gPending holds the first g of gg.
	gPending bool
	// The lists' windows (nav.go): the agents, models, skills, context
	// items and review rows.
	itemsView, agentsView, modelsView, skillsView, trustView, sumView listView
	// Tools are the agents offered (pickerTools) and Missing the ones left
	// out because they are not installed. ToolIdx indexes Tools, ModelIdx
	// the tool's models and EffortIdx the model's effort options.
	Tools                        []registry.Tool
	Missing                      []onboardRow
	ToolIdx, ModelIdx, EffortIdx int
	// Skills is the skill library read when the page opened, SkillsOn the
	// spawn_skills feature then, SkillSel the toggled names and SkillCur
	// the skills cursor.
	Skills   []skills.Skill
	SkillsOn bool
	SkillSel map[string]bool
	SkillCur int
	// Task is the task text, written in the editor on the task step.
	Task string
	// Editor is the task step's running editor (nil when none runs);
	// EditErr is its last failure, shown in the box until enter starts it
	// again (newagent_task.go).
	Editor  *naEditor
	EditErr string
	// Notice is the open-time notice (a remembered agent that is gone).
	Notice string
	// Trust is the folder-trust choice (P2, wizard_trust.go), TrustCur the
	// trust step's cursor in naTrustChoices.
	// TrustFor is the folder the choice was made for: one made for another
	// folder (the draft outlived a workspace or session switch) is dropped.
	Trust    wizTrustMode
	TrustFor string
	TrustCur int
	// Filter is the model filter and Filtering whether keys type into it.
	// Remembered is the agent the page opened with: going back to its tool
	// starts on its model.
	Filter     string
	Filtering  bool
	Remembered quickChoice
	// Items is the context (newagent_context.go), in prompt order; ItemIdx
	// is the list cursor (len(Items) is the next row) and PasteSeq the last
	// paste number given, so a removed paste's number is never reused.
	Items    []spawnctx.Item
	ItemIdx  int
	PasteSeq int
	// Err is the page's error, "✗ " and words (a second line is a hint). It
	// stays until the next key.
	Err string
	// Launching is true from the launch until the daemon answers
	// (newagent_launch.go); launchGen is that launch. ItemsRoot is the
	// folder the file and folder items were added in: a launch from any
	// other folder is refused.
	Launching bool
	launchGen int64
	ItemsRoot string
	// Renaming is true while a new name for item ItemIdx is typed into
	// RenameBuf. PrevScroll is the preview's first line.
	Renaming   bool
	RenameBuf  []rune
	PrevScroll int
	// PrevLines and PrevMore are a file or folder preview, read when the
	// preview opens; PrevErr is why it could not be read.
	PrevLines []string
	PrevMore  int
	PrevErr   string
	// The workspace index (newagent_import.go): Root is the folder walked
	// (spawnCWD when the page opened), Index the walk's result once it is
	// in, Indexing true until then, IndexErr a failed walk. indexCount is
	// the walk's live count, indexGen tells this page's walk from an older
	// one, indexCancel stops it when the page closes.
	Root        string
	Index       spawnctx.Index
	Indexing    bool
	IndexErr    error
	indexCount  *atomic.Int64
	indexGen    int64
	indexCancel context.CancelFunc
	// Import is the open picker's state, Pending the denylisted paths
	// waiting for y (D9).
	Import  *naImport
	Pending []naPending
	// rowsKey and rowsCache keep the picker's rows until the query, the
	// folder or the index changes; sizes the rows' file sizes.
	rowsKey   string
	rowsCache []string
	sizes     map[string]string
}

// selection is the state's agent choice as a WizardState, so the page
// shares the wizard's selection helpers (selectedTool, currentEffort, …).
func (st *NewAgentState) selection() *WizardState {
	return &WizardState{
		Tools: st.Tools, ToolIdx: st.ToolIdx, ModelIdx: st.ModelIdx, EffortIdx: st.EffortIdx,
		Skills: st.Skills, SkillsOn: st.SkillsOn, SkillSel: st.SkillSel,
	}
}

// choice is the selected tool, model and effort.
func (st *NewAgentState) choice() quickChoice {
	w := st.selection()
	return quickChoice{Tool: w.selectedTool().ID, Model: w.selectedModel().ID, Effort: w.currentEffort()}
}

// choose points the selection at c: an id that is not offered falls back to
// the first tool, the tool's first model and the model's default effort.
func (st *NewAgentState) choose(c quickChoice) {
	st.ToolIdx = max(slices.IndexFunc(st.Tools, func(t registry.Tool) bool { return t.ID == c.Tool }), 0)
	w := st.selection()
	st.ModelIdx = max(slices.IndexFunc(w.selectedTool().Models, func(md registry.Model) bool { return md.ID == c.Model }), 0)
	w.ModelIdx = st.ModelIdx
	presetEffortDefault(w)
	st.EffortIdx = w.EffortIdx
	if i := slices.Index(w.effortOptions(), c.Effort); i >= 0 && c.Effort != "" {
		st.EffortIdx = i
	}
}

// offers reports whether tool id is offered.
func (st *NewAgentState) offers(id string) bool {
	return slices.ContainsFunc(st.Tools, func(t registry.Tool) bool { return t.ID == id })
}

// taskTitle is the task's first non-blank line, trimmed: the card title and
// the slug's source.
func taskTitle(task string) string {
	for line := range strings.SplitSeq(task, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}

// request builds the NewSession the page stands for: the prompt is the
// task with its context (spawnctx.Assemble), the task's first line the
// title and the slug's source, made unique against existing. Every file
// and folder is checked again against cwd, and the prompt against the
// chosen agent's limit (16 KB for a prompt_paste agent, else 96 KB). A
// context the prompt cannot carry is an error in the page's words, and
// nothing launches.
func (st *NewAgentState) request(cwd string, existing []string) (protocol.NewSession, error) {
	w := st.selection()
	task := strings.TrimSpace(st.Task)
	if err := st.naCheckLaunch(cwd); err != nil {
		return protocol.NewSession{}, naInContext(err)
	}
	caps := spawnctx.DefaultCaps
	caps.Prompt = 0 // checked below, in KB
	prompt, err := spawnctx.Assemble(task, st.Items, caps)
	if err != nil {
		return protocol.NewSession{}, naAssembleErr(err)
	}
	tool, model := w.selectedTool(), w.selectedModel()
	if limit := naPromptCap(st); len(prompt) > limit {
		name := ""
		if limit != spawnctx.DefaultCaps.Prompt {
			name = protocol.FlattenDisplayText(tool.Name)
		}
		return protocol.NewSession{}, naPromptErr(len(prompt), limit, name)
	}
	// A plain paste (no bracketed-paste markers) reaches a line REPL such
	// as ollama's as typed input: every newline is Enter, so a multi-line
	// prompt would go as several messages.
	if pp := tool.PromptPaste; pp != nil && pp.Plain && strings.Contains(prompt, "\n") {
		return protocol.NewSession{}, naErr{msg: protocol.FlattenDisplayText(tool.Name) +
			" takes the prompt as typed lines, so each line break would send a message. " +
			"Write a one-line task without context, or choose another agent."}
	}
	title := taskTitle(task)
	return protocol.NewSession{
		ToolID:         tool.ID,
		ModelID:        model.ID,
		Effort:         w.currentEffort(),
		Slug:           deriveAgentSlug(tool.ID, model.ID, title, existing),
		Title:          title,
		CWD:            cwd,
		InitialPrompt:  prompt,
		Skills:         w.chosenSkills(),
		ContextSummary: spawnctx.Summary(st.Items),
	}, nil
}

// openNew is n and :new: the new-agent page while new_agent_page is on,
// else the popup wizard.
func openNew(m Model) (Model, tea.Cmd) {
	if m.featureOn("new_agent_page") {
		return openNewAgent(m)
	}
	m, cmd := openWizard(m)
	return naSeedWizard(m), cmd
}

// openNewAgent opens the page on the agents pickerTools offers, restoring
// the draft left with esc. The agent is the draft's, else the last launch
// (D3), else the quick-spawn defaults; one no longer offered falls back
// with a notice. It opens on the draft's step, else on the agent step when
// there is a notice, else on the task.
func openNewAgent(m Model) (Model, tea.Cmd) {
	m, cmd := openNewAgentPage(m)
	return m, tea.Batch(cmd, rescanTools(m.Client))
}

// rescanTools asks the daemon to probe PATH again, so an agent installed
// since it last looked shows up through ToolsChanged, on this page or at
// the next n. It waits for the reply and drops it: a daemon that predates
// RescanTools answers with an Error carrying the intent's ID, which must
// not reach the board as a daemon error.
func rescanTools(c *client.Client) tea.Cmd {
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), rescanTimeout)
		defer cancel()
		if _, err := c.Do(ctx, protocol.IntentRescanTools, struct{}{}); err != nil {
			slog.Debug("tui: rescan tools", "err", err)
		}
		return nil
	}
}

// rescanTimeout bounds the wait for a RescanTools reply.
const rescanTimeout = 3 * time.Second

// openNewAgentPage is openNewAgent without the rescan.
func openNewAgentPage(m Model) (Model, tea.Cmd) {
	reg, err := loadToolsStrict()
	if err != nil {
		m.Err = "new agent: " + err.Error()
		return m, nil
	}
	visible, missing := pickerTools(m, reg)
	if len(visible) == 0 {
		m.Err = "new agent: no tools enabled"
		if len(missing) > 0 {
			m.Err = "new agent: no agent is installed (run rex onboard, or see Settings → Onboarding)"
		}
		return m, nil
	}
	st := &NewAgentState{Step: naStepAgent, Tools: visible, Missing: missing}
	if m.featureOn("spawn_skills") {
		st.SkillsOn = true
		st.Skills = loadWizardSkills()
	}
	want := m.lastSpawn
	st.ItemsRoot = spawnCWD(m)
	draftStep := false
	if d := m.newAgentDraft; d != nil {
		st.Step, st.Task, st.Trust, st.SkillSel = d.Step, d.Task, d.Trust, d.SkillSel
		st.TrustFor, st.Done = d.TrustFor, d.Done
		draftStep = true
		st.Items, st.ItemIdx, st.PasteSeq = d.Items, d.ItemIdx, d.PasteSeq
		st.Launching, st.launchGen = d.Launching, d.launchGen
		if naHasPaths(d.Items) {
			st.ItemsRoot = d.ItemsRoot
		}
		c := d.choice()
		want = &c
	}
	switch {
	case want != nil && st.offers(want.Tool):
		st.choose(*want)
	default:
		c, notice := quickChoice{}, ""
		if m.Store != nil {
			c, notice = quickChoiceOf(m)
		}
		st.choose(c)
		if want != nil && want.Tool != "" {
			notice = unavailableNotice(want.Tool, st.choice().Tool)
		}
		st.Notice = notice
		st.undo(naStepModel, naStepEffort, naStepSkills) // a draft's agent is gone
	}
	st.Remembered = st.choice()
	if st.Notice != "" && !draftStep {
		st.Step = naStepAgent
	}
	if naSkipped(m, st, st.Step) {
		st.Step, _ = naStepFrom(m, st, st.Step, 1)
	}
	st.Opened = st.Step
	if !draftStep {
		for s := range st.Opened {
			st.Done[s] = true
		}
	}
	m.NewAgent = st
	m.newAgentDraft = nil
	m.Focus = FocusNewAgent
	naClampTrust(m, st)
	naEnterStep(m, st)
	if m.Audio != nil {
		m.Audio.Play(audio.EventOpen)
	}
	return m, startIndex(st, spawnCWD(m))
}

// closeNewAgent leaves the page for the board; keepDraft keeps the page's
// state for the next n.
func closeNewAgent(m Model, keepDraft bool) Model {
	if m.NewAgent != nil {
		_ = naStopEditor(m.NewAgent) // the text it last wrote stays in the draft
		stopIndex(m.NewAgent)
	}
	if keepDraft {
		m.newAgentDraft = m.NewAgent
	} else {
		m.newAgentDraft = nil
	}
	m.NewAgent = nil
	m.Focus = FocusBoard
	if m.Audio != nil {
		m.Audio.Play(audio.EventClose)
	}
	return m
}

// newAgentTrustRequest applies the page's trust choice to req (P2's
// trustRequest rules). The choice is first clamped to what the folder
// offers now, so one made for another folder never reaches the request.
func newAgentTrustRequest(m Model, cwd string, req protocol.NewSession) (Model, protocol.NewSession, bool) {
	naClampTrust(m, m.NewAgent)
	return trustRequest(m, m.NewAgent.Trust, cwd, req)
}

// openNewAgentHelp is ? on the page: help on the new-agent group alone;
// esc or ? there comes back to the page as it was.
func openNewAgentHelp(m Model) Model {
	m = openHelp(m)
	m.Help.Only = groupNewAgent
	return m
}

// naHasPaths reports whether items hold a file or a folder.
func naHasPaths(items []spawnctx.Item) bool {
	return slices.ContainsFunc(items, func(it spawnctx.Item) bool {
		return it.Kind == spawnctx.File || it.Kind == spawnctx.Dir
	})
}

// naStaleRoot reports a draft whose files and folders were added in
// another folder than the one this page indexes (a draft reopened after
// the workspace changed): they cannot launch here, and new paths cannot
// join them.
func naStaleRoot(st *NewAgentState) bool {
	return naHasPaths(st.Items) && st.ItemsRoot != "" && st.Root != "" &&
		filepath.Clean(st.ItemsRoot) != filepath.Clean(st.Root)
}

// naItemsRootOf is the folder the file and folder items are relative to:
// ItemsRoot, else the indexed folder.
func naItemsRootOf(st *NewAgentState) string {
	if st.ItemsRoot != "" {
		return st.ItemsRoot
	}
	return st.Root
}

// naResetItemsRoot points ItemsRoot back at the indexed folder once no file
// or folder item is left, so items added next belong to it.
func naResetItemsRoot(st *NewAgentState) {
	if !naHasPaths(st.Items) {
		st.ItemsRoot = st.Root
	}
}

// updateNewAgentKey routes a key on the page. A paste only ever inserts (or
// jumps to the task to insert); enter never launches except on the review's
// launch row; ctrl+s launches from any step but the task.
func updateNewAgentKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	st := m.NewAgent
	if st == nil {
		return m, nil
	}
	if !m.featureOn("new_agent_page") {
		// Turned off while open: back to the board, the draft kept.
		return closeNewAgent(m, true), nil
	}
	if st.Launching {
		return naLaunchingKey(m, k)
	}
	if st.Editor != nil && st.Step == naStepTask {
		return naEditorKey(m, k)
	}
	if k.String() != "g" {
		defer func() { st.gPending = false }() // only a g right after a g is gg
	}
	m.Err, st.Err = "", "" // an error stays until the next key
	naClampTrust(m, st)
	switch {
	case len(st.Pending) > 0:
		return naPendingKey(m, k)
	case st.Screen == naImportScreen:
		return naImportKey(m, k)
	case st.Renaming:
		return naRenameKey(m, k)
	case st.Screen == naPreview:
		return naPreviewKey(m, k)
	case st.Filtering:
		if k.String() == "ctrl+s" {
			return launchNewAgent(m)
		}
		return naFilterKey(m, k), nil
	case k.Paste:
		return naPasteKey(m, k)
	case k.Type == tea.KeyCtrlS && st.Step != naStepTask:
		// Never from the task step, editor running or not (keys.go help).
		return launchNewAgent(m)
	}
	if st.Step == naStepTask {
		return naTaskKey(m, k)
	}
	return naStepKey(m, k)
}

// naPasteErr is the error a bracketed paste gets on a step that takes none.
const naPasteErr = "✗ paste in the task or on the context step"

// naPasteNoEditor and naPasteSmall are the error a paste gets on the task
// step with no editor running: after an editor error enter starts it again;
// with no room for the box only a bigger terminal does (enter goes on).
const (
	naPasteNoEditor = "✗ the editor is not running; press enter to start it, then paste"
	naPasteSmall    = "✗ the editor is not running; make the terminal bigger, then paste"
)

// naPasteKey is a bracketed paste. On the context step it becomes the next
// paste item; on the task step it belongs to the editor, and without one
// it changes nothing and says how to start it; on any other step it changes
// nothing and says where a paste goes. It never changes the step.
func naPasteKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	st := m.NewAgent
	switch st.Step {
	case naStepContext:
		if err := addPaste(st, string(k.Runes)); err != nil {
			st.Err = naFail(err)
		}
	case naStepTask:
		// With the editor running the paste went to it (naEditorKey).
		// Without one it goes nowhere: say so in Err, under the page,
		// and leave EditErr (why the editor stopped) in the box.
		st.Err = naPasteSmall
		if st.EditErr != "" {
			st.Err = naPasteNoEditor
		}
	default:
		st.Err = naPasteErr
	}
	return m, nil
}
