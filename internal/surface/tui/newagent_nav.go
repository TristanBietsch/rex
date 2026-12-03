package tui

import (
	"slices"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/tristanbietsch/rex/internal/features/spawnctx"
)

// Step navigation on the new-agent page (R21). One step shows at a time,
// and a step with nothing to decide is passed over both ways (naSkipped):
//
//   - enter picks the cursor's row and goes to the next step that applies;
//     on the task it never launches (the review is the launch point);
//   - esc closes the innermost thing (the import picker, a rename, the
//     preview, the model filter) first, then goes back (naBack): to the
//     review after a jump from it, closing the page on the step it opened
//     on, else one step back (also before the opened step), and on the
//     first step it closes the page;
//   - j/k, gg/G, ctrl+d/ctrl+u move the step's list with the shared
//     navigator (nav.go); on the effort step they and h/l, ←/→ move along
//     the levels;
//   - H goes back a step without ever closing the page, L goes on only
//     from a completed step (naHLStep).
//
// ctrl+s launches from any step but the task; ctrl+o opens the import
// picker on the context step.

// naSkipped reports whether step s does not apply: the model step for an
// agent with no models, the effort step for a model with no effort options,
// the skills step when skills cannot be loaded (the feature is off, the
// library is empty or the agent has no skill_args), and the trust step when
// there is nothing to choose: an auto_trust_dirs entry already covers the
// folder, or the folder can never be trusted (naTrustChoices).
func naSkipped(m Model, st *NewAgentState, s naStep) bool {
	switch s {
	case naStepModel:
		return len(st.selection().selectedTool().Models) == 0
	case naStepEffort:
		return len(st.selection().effortOptions()) == 0
	case naStepSkills:
		return !st.selection().skillsApply()
	case naStepTrust:
		o, _ := naTrustChoices(m, st)
		return o.Covered != "" || o.Refused != ""
	case naStepAgent, naStepTask, naStepContext, naStepReview, naStepCount:
	}
	return false
}

// naStepFrom is the step dir (±1) away from from that applies, ok false
// when there is none.
func naStepFrom(m Model, st *NewAgentState, from naStep, dir int) (naStep, bool) {
	for s := from + naStep(dir); s >= 0 && s < naStepCount; s += naStep(dir) {
		if !naSkipped(m, st, s) {
			return s, true
		}
	}
	return from, false
}

// naEnterStep points the step's own cursor at its starting row: the trust
// step on the current choice, the review on its launch row (unless it is
// being returned to), the lists inside their rows. The effort step's cursor
// is the current effort itself.
func naEnterStep(m Model, st *NewAgentState) {
	switch st.Step {
	case naStepTrust:
		naSyncTrustCur(m, st)
	case naStepReview:
		if !st.ReturnToReview {
			st.ReviewRow = len(naSumTargets(m, st))
		}
		st.ReturnToReview, st.reviewWalk = false, false
	case naStepContext:
		st.ItemIdx = min(max(st.ItemIdx, 0), len(st.Items))
	case naStepSkills:
		st.SkillCur = min(max(st.SkillCur, 0), max(len(st.Skills)-1, 0))
	case naStepAgent, naStepModel, naStepEffort, naStepTask, naStepCount:
	}
}

// naGo moves to step s, dropping what belonged to the step left (the @
// list, the filter being typed).
func naGo(m Model, s naStep) {
	st := m.NewAgent
	if s != naStepAgent && st.Step == naStepAgent {
		st.Notice = "" // leaving the agent step, by any route, ends the open-time notice
	}
	st.Step, st.Filtering, st.gPending = s, false, false
	naEnterStep(m, st)
	playNav(m)
}

// naToReview goes to the review, keeping its cursor on the row jumped
// from (keepRow) or putting it on the launch row.
func naToReview(m Model, keepRow bool) {
	st := m.NewAgent
	st.ReturnToReview = keepRow
	naGo(m, naStepReview)
}

// naAdvance is enter on a step: it moves on to the next step that applies.
// After a jump from the review it goes back there at once, except when the
// jump was to the agent step and another agent is picked: then the model,
// effort and skills steps (the ones that apply) come first.
func naAdvance(m Model) (Model, tea.Cmd) {
	st := m.NewAgent
	if st.Step == naStepAgent {
		if naToolsLoading(m) {
			return m, nil // the list is not in yet
		}
		st.Notice = "" // confirming the agent clears the open-time notice
	}
	st.Done[st.Step] = true
	next, ok := naStepFrom(m, st, st.Step, 1)
	if st.ReturnToReview {
		if st.Step == naStepAgent && st.choice().Tool != st.jumpTool {
			st.reviewWalk = true
		}
		if !st.reviewWalk || !ok || next > naStepSkills {
			naToReview(m, true)
			return m, nil
		}
	}
	if ok {
		naGo(m, next)
	}
	return m, nil
}

// naHLStep is H (dir -1) and L (dir 1): the step dir away that applies. H
// never closes the page; L goes only from a completed step (st.Done), so
// it never passes a step not yet answered. Either ends a jump from the
// review, and esc is one step back again.
func naHLStep(m Model, dir int) (Model, tea.Cmd) {
	st := m.NewAgent
	if dir > 0 && !st.Done[st.Step] {
		return m, nil
	}
	if s, ok := naStepFrom(m, st, st.Step, dir); ok {
		st.ReturnToReview, st.reviewWalk = false, false
		naGo(m, s)
	}
	return m, nil
}

// naEsc is esc outside the editor's own layers: a kept model filter goes
// first, then naBack.
func naEsc(m Model) (Model, tea.Cmd) {
	st := m.NewAgent
	if st.Step == naStepModel && st.Filter != "" {
		st.Filter = ""
		playNav(m)
		return m, nil
	}
	return naBack(m)
}

// naBack is the page's one way back, for esc and the editor's "goes
// back": after a jump from the review it returns there; on the step the
// page opened on it closes the page, the draft kept; else it is the
// previous step that applies (also before the opened step), and with none
// before it the page closes.
func naBack(m Model) (Model, tea.Cmd) {
	st := m.NewAgent
	switch {
	case st.ReturnToReview:
		naToReview(m, true)
	case st.Step == st.Opened:
		return closeNewAgent(m, true), nil
	default:
		prev, ok := naStepFrom(m, st, st.Step, -1)
		if !ok {
			return closeNewAgent(m, true), nil
		}
		naGo(m, prev)
	}
	return m, nil
}

// naTaskKey is a key on the task step while no editor runs (a running one
// takes every key: naEditorKey). After an editor error enter clears it, and
// armNAEditor starts the editor again; with no error (the box does not fit)
// enter goes on. esc goes back.
func naTaskKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	switch {
	case isRune(k, 'H'):
		return naHLStep(m, -1)
	case isRune(k, 'L'):
		return naHLStep(m, 1)
	}
	switch k.Type {
	case tea.KeyEsc:
		return naEsc(m)
	case tea.KeyEnter:
		if k.Alt {
			break
		}
		if st := m.NewAgent; st.EditErr != "" {
			st.EditErr = ""
			return m, nil
		}
		return naAdvance(m)
	}
	return m, nil
}

// naStepKey is a key on any step but the task: the keys every step shares,
// then the step's own.
func naStepKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	st := m.NewAgent
	key := k.String()
	switch key {
	case "esc":
		return naEsc(m)
	case "q":
		return closeNewAgent(m, true), nil
	case "?":
		return openNewAgentHelp(m), nil
	case "H":
		return naHLStep(m, -1)
	case "L":
		return naHLStep(m, 1)
	case "ctrl+o":
		if st.Step == naStepContext {
			return openImport(m), nil
		}
		return m, nil
	}
	switch st.Step {
	case naStepModel:
		return naModelKey(m, k)
	case naStepContext:
		return naContextKey(m, k)
	case naStepReview:
		return naSummaryKey(m, k)
	case naStepEffort:
		delta := 0
		switch key {
		case "l", "right":
			delta = 1
		case "h", "left":
			delta = -1
		}
		if delta != 0 {
			if st.moveEffort(delta) {
				playNav(m)
			}
			return m, nil
		}
	case naStepSkills:
		if key == " " {
			st.toggleSkill()
			playNav(m)
			return m, nil
		}
	case naStepTrust:
		switch key {
		case " ":
			if naPickTrust(m) {
				playNav(m)
			}
			return m, nil
		case "enter":
			naPickTrust(m) // naAdvance plays the sound
			return naAdvance(m)
		}
	case naStepAgent, naStepTask, naStepCount:
	}
	if key == "enter" {
		return naAdvance(m)
	}
	if mv := vimMotion(key, &st.gPending); mv != navNone && mv != navPending {
		naMoveList(m, mv)
	}
	return m, nil
}

// naModelKey is a key on the model step: / filters, j/k move through the
// models; enter moves on, but not while the filter hides every model (the
// cursor's model is then out of sight).
func naModelKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	st := m.NewAgent
	key := k.String()
	switch key {
	case "enter":
		if len(st.filteredIdx()) == 0 {
			return m, nil // the list already says no model matches
		}
		return naAdvance(m)
	case "/":
		st.Filtering = true
		playNav(m)
	default:
		if mv := vimMotion(key, &st.gPending); mv != navNone && mv != navPending {
			naMoveList(m, mv)
		}
	}
	return m, nil
}

// naSummaryKey is a key on the review: enter on the launch row launches,
// on a step row (or e) it jumps to that step, and enter there comes back.
func naSummaryKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	st := m.NewAgent
	key := k.String()
	targets := naSumTargets(m, st)
	switch key {
	case "enter", "e":
		if st.ReviewRow >= len(targets) {
			if key == "enter" {
				return launchNewAgent(m)
			}
			return m, nil
		}
		st.ReturnToReview, st.reviewWalk, st.jumpTool = true, false, st.choice().Tool
		naGo(m, targets[st.ReviewRow])
		return m, nil
	}
	if mv := vimMotion(key, &st.gPending); mv != navNone && mv != navPending {
		naMoveList(m, mv)
	}
	return m, nil
}

// naSumTargets are the steps the review's rows jump to, in order: the
// steps that apply, before the review itself. The launch row follows them.
func naSumTargets(m Model, st *NewAgentState) []naStep {
	var out []naStep
	for s := range naStepReview {
		if !naSkipped(m, st, s) {
			out = append(out, s)
		}
	}
	return out
}

// naMoveList moves the current step's list cursor by mv (the shared
// navigator): the agents, the models, the effort levels (j is the next
// one), the skills, the context items and the next row, the trust choices
// or the review rows.
func naMoveList(m Model, mv navMove) {
	st := m.NewAgent
	moved := false
	switch st.Step {
	case naStepAgent:
		moved = naAgentMove(st, mv)
	case naStepModel:
		idx := st.filteredIdx()
		pos := max(slices.Index(idx, st.modelIdx()), 0)
		if to := navTarget(mv, pos, len(idx), st.modelsView.H); len(idx) > 0 && (to != pos || idx[to] != st.modelIdx()) {
			st.setModel(idx[to])
			moved = true
		}
	case naStepEffort:
		n := len(st.selection().effortOptions())
		if to := navTarget(mv, st.EffortIdx, n, n); n > 0 && to != st.EffortIdx {
			st.EffortIdx, moved = to, true
		}
	case naStepSkills:
		if to := navTarget(mv, st.SkillCur, len(st.Skills), st.skillsView.H); to != st.SkillCur {
			st.SkillCur, moved = to, true
		}
	case naStepContext:
		if n := len(st.Items); n > 0 {
			if to := navTarget(mv, st.ItemIdx, n+1, st.itemsView.H); to != st.ItemIdx {
				st.ItemIdx, moved = to, true
			}
		}
	case naStepTrust:
		_, rows := naTrustChoices(m, st)
		if to := navTarget(mv, st.TrustCur, len(rows), len(rows)); to != st.TrustCur && len(rows) > 0 {
			st.TrustCur, moved = to, true
		}
	case naStepReview:
		if to := navTarget(mv, st.ReviewRow, len(naSumTargets(m, st))+1, st.sumView.H); to != st.ReviewRow {
			st.ReviewRow, moved = to, true
		}
	case naStepTask, naStepCount:
	}
	if moved {
		playNav(m)
	}
}

// naAgentMove moves the agent cursor by mv through the installed agents:
// the cursor's agent is the chosen one.
func naAgentMove(st *NewAgentState, mv navMove) bool {
	to := navTarget(mv, st.ToolIdx, len(st.Tools), st.agentsView.H)
	if to == st.ToolIdx || len(st.Tools) == 0 {
		return false
	}
	st.setTool(to)
	return true
}

// naContextKey is a key on the context step: enter goes to the next step
// from any row; on an item p previews it, x, d and delete remove it, r
// renames it, e edits a paste.
func naContextKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	st := m.NewAgent
	n := len(st.Items)
	st.ItemIdx = min(max(st.ItemIdx, 0), n)
	onItem := st.ItemIdx < n
	switch {
	case k.Type == tea.KeyEnter && !onItem && n > 0:
		return openImport(m), nil // the "+ add files and folders" row
	case k.Type == tea.KeyEnter:
		return naAdvance(m) // an item, or an empty list
	case onItem && isRune(k, 'p'):
		st.Screen, st.PrevScroll = naPreview, 0
		naLoadPreview(st)
		playNav(m)
	case onItem && (k.Type == tea.KeyDelete || isRune(k, 'x') || isRune(k, 'd')):
		removeItem(st, st.ItemIdx)
	case onItem && isRune(k, 'r'):
		naStartRename(st)
	case onItem && isRune(k, 'e'):
		if it := st.Items[st.ItemIdx]; it.Kind == spawnctx.Paste {
			return m, editInEditor(st.ItemIdx, it.Text)
		}
		st.Err = "! only a paste can be edited here; a file is edited in its own editor"
	default:
		if mv := vimMotion(k.String(), &st.gPending); mv != navNone && mv != navPending {
			naMoveList(m, mv)
		}
	}
	return m, nil
}

// updateNewAgentMouse is the wheel on the new-agent page: one row, as j/k,
// on the step's list (agent, models, effort, skills, context, trust,
// review); the task ignores it, the preview scrolls and the picker keeps
// its own keys.
func updateNewAgentMouse(m Model, msg tea.MouseMsg) Model {
	st := m.NewAgent
	mv := wheelMotion(msg)
	if st == nil || mv == navNone || st.Launching || st.Renaming || st.Filtering || len(st.Pending) > 0 {
		return m
	}
	m.Err, st.Err = "", ""
	st.gPending = false
	switch st.Screen {
	case naSteps:
		naMoveList(m, mv)
	case naPreview:
		naPreviewScroll(m, mv)
	case naImportScreen:
	}
	return m
}
