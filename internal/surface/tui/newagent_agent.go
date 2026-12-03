package tui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/tristanbietsch/rex/internal/catalog/registry"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// The new-agent page's agent, model, effort and skills steps (R21). The
// agent step lists the installed agents (the cursor's agent is the chosen
// one) and the ones that are not installed, dimmed under a header the
// cursor never reaches (they are installed from Settings → Onboarding). The
// model step is the chosen agent's models with a / filter; the effort step
// moves along the model's effort options. The skills step is a checklist.

// naFilterMax caps the model filter, in runes.
const naFilterMax = 64

// filteredIdx is the indexes of the selected tool's models that match the
// filter: a case-insensitive substring of the id or the name.
func (st *NewAgentState) filteredIdx() []int {
	models := st.selection().selectedTool().Models
	q := strings.ToLower(strings.TrimSpace(st.Filter))
	out := make([]int, 0, len(models))
	for i, md := range models {
		if q == "" || strings.Contains(strings.ToLower(md.ID), q) || strings.Contains(strings.ToLower(md.Name), q) {
			out = append(out, i)
		}
	}
	return out
}

// filteredModels is the selected tool's models that match the filter.
func (st *NewAgentState) filteredModels() []registry.Model {
	models := st.selection().selectedTool().Models
	idx := st.filteredIdx()
	out := make([]registry.Model, len(idx))
	for i, j := range idx {
		out[i] = models[j]
	}
	return out
}

// modelIdx is ModelIdx clamped to the selected tool's models.
func (st *NewAgentState) modelIdx() int {
	return min(max(st.ModelIdx, 0), max(len(st.selection().selectedTool().Models)-1, 0))
}

// setModel selects model i of the selected tool, keeping the effort when the
// model offers it (else its default).
func (st *NewAgentState) setModel(i int) {
	c := st.choice()
	c.Model = st.selection().selectedTool().Models[i].ID
	st.choose(c)
	st.ModelIdx = i // choose finds the first of duplicate ids
	st.undo(naStepEffort)
}

// undo marks steps as not completed: a change on an earlier step reset them.
func (st *NewAgentState) undo(steps ...naStep) {
	for _, s := range steps {
		st.Done[s] = false
	}
}

// setTool selects tool i: its remembered model when it is the tool the page
// opened with, else its first. The filter is per tool, so it clears.
func (st *NewAgentState) setTool(i int) {
	c := quickChoice{Tool: st.Tools[i].ID}
	if st.Remembered.Tool == c.Tool {
		c.Model, c.Effort = st.Remembered.Model, st.Remembered.Effort
	}
	st.choose(c)
	st.Filter, st.Filtering = "", false
	st.SkillCur = 0
	st.undo(naStepModel, naStepEffort, naStepSkills)
}

// refilter keeps the model cursor on the same id while it still matches,
// else moves it to the first match (none: it stays).
func (st *NewAgentState) refilter() {
	idx := st.filteredIdx()
	if len(idx) == 0 || slices.Contains(idx, st.modelIdx()) {
		return
	}
	st.setModel(idx[0])
}

// moveModel moves the model cursor within the filtered models.
func (st *NewAgentState) moveModel(delta int) bool {
	idx := st.filteredIdx()
	pos := slices.Index(idx, st.modelIdx())
	next := pos + delta
	if pos < 0 {
		next = 0
	}
	if next < 0 || next >= len(idx) || (pos >= 0 && next == pos) {
		return false
	}
	st.setModel(idx[next])
	return true
}

// moveEffort moves the effort choice along the model's options.
func (st *NewAgentState) moveEffort(delta int) bool {
	n := len(st.selection().effortOptions())
	next := st.EffortIdx + delta
	if n == 0 || next < 0 || next >= n {
		return false
	}
	st.EffortIdx = next
	return true
}

// toggleSkill turns the skill under the cursor on or off.
func (st *NewAgentState) toggleSkill() {
	w := st.selection()
	w.SkillCursor = st.SkillCur
	w.toggleSkill()
	st.SkillSel = w.SkillSel
}

// filterText is typed text as filter text: printable runes only (no
// control, escape or bidi characters), capped at naFilterMax runes.
func filterText(cur, add string) string {
	n := utf8.RuneCountInString(cur)
	var b strings.Builder
	b.WriteString(cur)
	for _, r := range add {
		if n >= naFilterMax {
			break
		}
		if !unicode.IsPrint(r) || unicode.Is(unicode.Bidi_Control, r) {
			continue
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// naFilterKey is a key while typing the model filter: text edits it, arrows
// move the model cursor, enter keeps it and stops typing, esc clears it.
func naFilterKey(m Model, k tea.KeyMsg) Model {
	st := m.NewAgent
	if k.Paste {
		// A paste types into the filter, flat on one line.
		st.Filter = filterText(st.Filter, strings.Join(strings.Fields(string(k.Runes)), " "))
		st.refilter()
		return m
	}
	switch k.Type {
	case tea.KeyEsc:
		st.Filter, st.Filtering = "", false
	case tea.KeyEnter:
		st.Filtering = false
	case tea.KeyBackspace:
		if r := []rune(st.Filter); len(r) > 0 {
			st.Filter = string(r[:len(r)-1])
			st.refilter()
		} else {
			st.Filtering = false
		}
	case tea.KeyCtrlU:
		st.Filter = ""
	case tea.KeyUp:
		st.moveModel(-1)
	case tea.KeyDown:
		st.moveModel(1)
	case tea.KeySpace:
		st.Filter = filterText(st.Filter, " ")
		st.refilter()
	case tea.KeyRunes:
		if !k.Alt {
			st.Filter = filterText(st.Filter, string(k.Runes))
			st.refilter()
		}
	}
	return m
}

// refreshNewAgent applies a new tool list (refreshPickers) to the open
// page: the tool, model and effort stay by id while still offered, else fall
// back as on open with a notice. A step that no longer applies gives way to
// the next one that does. With nothing left to offer the page closes, the
// draft kept.
func refreshNewAgent(m Model, offer []registry.Tool, missing []onboardRow) Model {
	if len(offer) == 0 {
		m = closeNewAgent(m, true)
		m.Notice = "the new-agent page closed: no agent is available (see Settings → Onboarding)"
		return m
	}
	st := *m.NewAgent
	c := st.choice()
	var sumStep naStep = -1 // the step the summary cursor is on, if any
	if targets := naSumTargets(m, &st); st.ReviewRow < len(targets) {
		sumStep = targets[st.ReviewRow]
	}
	st.Tools, st.Missing = offer, missing
	st.choose(c)
	if st.choice().Tool != c.Tool {
		st.Filter, st.Filtering = "", false
		if c.Tool != "" {
			st.Notice = unavailableNotice(c.Tool, st.choice().Tool)
		}
	}
	st.SkillCur = min(st.SkillCur, max(len(st.Skills)-1, 0))
	if naSkipped(m, &st, st.Step) {
		st.Step, _ = naStepFrom(m, &st, st.Step, 1)
		st.Filtering = false
	}
	targets := naSumTargets(m, &st)
	switch {
	case sumStep < 0:
		st.ReviewRow = len(targets) // it was on the launch row
	case slices.Contains(targets, sumStep):
		st.ReviewRow = slices.Index(targets, sumStep)
	default:
		st.ReviewRow = len(targets) - 1 // its step went away: the last step row, never launch
	}
	m.NewAgent = &st
	return m
}

// ── Rendering ──────────────────────────────────────────────────────────────

// naFilterHead is the model step's first row: the filter as typed
// ("> son█") with how many models match, or a dim "/ filter" with the count.
func naFilterHead(m Model, st *NewAgentState, fw int) string {
	n := len(st.selection().selectedTool().Models)
	count := fmt.Sprintf("%d models", n)
	if n == 1 {
		count = "1 model"
	}
	var head string
	if st.Filter != "" || st.Filtering {
		cur := ""
		if st.Filtering {
			cur = cursorBlock(m)
		}
		head = styleArrow.Render("> ") + styleSlug.Render(protocol.FlattenDisplayText(st.Filter)) + cur
		if st.Filter != "" {
			count = fmt.Sprintf("%d · %d shown", n, len(st.filteredIdx()))
		}
	} else {
		head = styleKey.Render("/") + styleDim.Render(" filter")
	}
	right := styleDim.Render(count)
	if gap := fw - ansi.StringWidth(head) - ansi.StringWidth(right); gap >= 2 {
		head += strings.Repeat(" ", gap) + right
	}
	return head
}

// strconvQuote quotes the filter for a message, flattened for display.
func strconvQuote(s string) string { return "“" + protocol.FlattenDisplayText(s) + "”" }
