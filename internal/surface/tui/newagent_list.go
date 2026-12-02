package tui

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/tristanbietsch/rex/internal/features/spawnctx"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// The list steps (agent, model, effort, skills, context, trust) in the
// Track layout: the question at the list column's left edge, the blank
// rows under it, then one row per choice. The list column is naListWidth
// wide and centered; the cursor row's selection bar runs from two columns
// left of it to two columns past its right edge.

// naAsk is each step's question; the trust step's names its folder
// (naQuestion).
var naAsk = [naStepCount]string{
	"Which agent?", "Which model?", "How hard should it think?", "Load any skills?",
	"What should it do?", "Send files or pastes with it?", "", "Ready to launch",
}

// naQuestion is the current step's question.
func naQuestion(m Model, st *NewAgentState) string {
	if st.Step == naStepTrust {
		o, _ := naTrustChoices(m, st)
		return "Trust " + naDirName(o.SessionDir) + "?"
	}
	return naAsk[st.Step]
}

// naDirName is a folder as the page names it: ~ for the home folder,
// slashes, flattened (a folder name never sends an escape to the
// terminal).
func naDirName(dir string) string {
	return filepath.ToSlash(naShowDir(protocol.FlattenDisplayText(tildePath(dir))))
}

// naFitDir fits a folder as naDirName shows it into w columns by cutting
// its middle: the end keeps at least the folder's own name (or as much of
// it as fits) and half the room, so a subfolder never reads as its repo.
func naFitDir(dir string, w int) string {
	dw := ansi.StringWidth(dir)
	if dw <= w {
		return dir
	}
	if w <= 0 {
		return ""
	}
	keep := w - 1 // one column for the …
	name := ansi.StringWidth(dir[strings.LastIndex(dir, "/")+1:]) + 1
	tail := min(max(keep/2, name), keep)
	end := ansi.TruncateLeft(dir, dw-tail, "")
	if ansi.StringWidth(end) > tail { // a wide rune straddles the cut: drop it whole
		end = ansi.TruncateLeft(dir, dw-tail+1, "")
	}
	return ansi.Truncate(dir, keep-tail, "") + "…" + end
}

// naGapQ is the blank rows under a question on an h-row page.
func naGapQ(h int) int {
	if naTall(h) {
		return 2
	}
	return 1
}

// naRowItem is one list row's parts.
type naRowItem struct {
	Mark      string // "●" (on), "○" (off), or "" for no mark column
	Icon      string // a glyph drawn in IconColor, or ""
	IconColor string
	Label     string
	Styled    string // a label already styled (a rename field), used as is
	Dir       string // a folder after Label, cut in its middle to fit (naFitDir)
	Add       bool   // the context list's add row: accent
	Right     string // dim, flush with the list column's right edge
}

// naRow is one list row lw (the list column plus four) wide, starting two
// columns left of the list column. On the cursor a selection bar runs
// across it all with an accent ▸ one column left of the list; the text
// starts one column in.
func naRow(cur bool, it naRowItem, lw int) string {
	sel := func(s lipgloss.Style) lipgloss.Style {
		if cur {
			return selectedStyle(s)
		}
		return s
	}
	gap := func(n int) string { return sel(lipgloss.NewStyle()).Render(strings.Repeat(" ", max(n, 0))) }
	var b strings.Builder
	b.WriteString(gap(1))
	if cur {
		b.WriteString(sel(styleAccent.Bold(true)).Render("▸"))
	} else {
		b.WriteString(" ")
	}
	b.WriteString(gap(1))
	used := 3
	if it.Mark != "" {
		mark := styleMuted
		if it.Mark == "●" {
			mark = styleAccent.Bold(true)
		}
		b.WriteString(sel(mark).Render(it.Mark) + gap(2))
		used += 1 + 2
	}
	if it.Icon != "" {
		icon := protocol.FlattenDisplayText(it.Icon)
		iw := ansi.StringWidth(icon)
		b.WriteString(sel(brandStyle(it.IconColor).Bold(true)).Render(icon) + gap(max(3-iw, 1)))
		used += iw + max(3-iw, 1)
	}
	right := protocol.FlattenDisplayText(it.Right)
	end := lw - 2 // the list column's right edge
	room := end - used
	if right != "" {
		room -= ansi.StringWidth(right) + 2
	}
	label := it.Styled
	if label == "" {
		style := stylePrimary
		switch {
		case it.Add:
			style = styleAccent
		case cur:
			style = stylePrimary.Bold(true)
		}
		text := protocol.FlattenDisplayText(it.Label)
		if it.Dir != "" {
			text += naFitDir(it.Dir, room-ansi.StringWidth(text))
		}
		label = sel(style).Render(ansi.Truncate(text, max(room, 1), "…"))
	}
	b.WriteString(label)
	used += ansi.StringWidth(label)
	if right != "" && end-used-ansi.StringWidth(right) >= 2 {
		b.WriteString(gap(end-used-ansi.StringWidth(right)) + sel(styleDim).Render(right))
		used = end
	}
	b.WriteString(gap(lw - used))
	return b.String()
}

// naListFrame is the parts of a list step around its rows in a w wide, bh
// tall area: the question and what sits under it, then the blank rows
// (head); the lines pinned under the rows (foot: the agents not installed,
// the trust step's note); and the rows left for the list itself.
func naListFrame(m Model, st *NewAgentState, w, bh int) (head, foot []string, rows int) {
	cw := naListWidth(w)
	q := ansi.Truncate(naQuestion(m, st), max(cw, 1), "…")
	if st.Step == naStepTrust {
		o, _ := naTrustChoices(m, st)
		q = "Trust " + naFitDir(naDirName(o.SessionDir), cw-len("Trust ?")) + "?"
	}
	head = []string{stylePrimary.Bold(true).Render(q)}
	head = append(head, naUnderLines(m, st, cw, max(bh-3, 0))...)
	foot = naListFoot(m, st, cw)
	_, ph := helpSize(m) // the page's height: bh is what the progress bar leaves
	gap := min(naGapQ(ph), max(bh-len(head)-len(foot)-1, 0))
	head = append(head, make([]string, gap)...)
	if st.Step == naStepModel && (st.Filtering || st.Filter != "") {
		head = append(head, naFilterHead(m, st, cw), "")
	}
	return head, foot, max(bh-len(head)-len(foot), 1)
}

// naListFoot is what a list step pins under its rows: a blank row, then
// the agents that are not installed (agent step), or, with the cursor on
// an "always" row that names a parent folder, what it adds (trust step).
func naListFoot(m Model, st *NewAgentState, cw int) []string {
	switch st.Step {
	case naStepAgent:
		if len(st.Missing) == 0 || naToolsLoading(m) {
			return nil
		}
		names := make([]string, len(st.Missing))
		for i, r := range st.Missing {
			names[i] = protocol.FlattenDisplayText(r.Tool.Name)
		}
		return []string{"", "   " + styleDim.Render(ansi.Truncate("not installed: "+strings.Join(names, ", "), max(cw-1, 1), "…"))}
	case naStepTrust:
		o, modes := naTrustChoices(m, st)
		if o.AlwaysDir == "" || o.AlwaysDir == o.SessionDir {
			return nil
		}
		line := ""
		if st.TrustCur < len(modes) && modes[st.TrustCur] == trustAlways {
			line = "   " + styleDim.Render(ansi.Truncate("adds "+naFitDir(naDirName(o.AlwaysDir), cw-1-len("adds  to trusted folders"))+" to trusted folders", max(cw-1, 1), "…"))
		}
		return []string{line, ""}
	default:
		return nil
	}
}

// naListRows is the rows the current list step's list has on the page as
// drawn at the model's size.
func naListRows(m Model, st *NewAgentState) int {
	w, h := helpSize(m)
	bh := pageBodyHeight(h)
	bh -= naHeadRows(bh)
	_, _, rows := naListFrame(m, st, w, bh)
	return rows
}

// naListPage is a list step in a w wide, bh tall area (under the progress
// bar): the head, the rows (or the effort slider) and the foot, every line
// placed on the list column.
func naListPage(m Model, st *NewAgentState, w, bh int) []string {
	cw := naListWidth(w)
	cx := max((w-cw)/2, 2)
	head, foot, rows := naListFrame(m, st, w, bh)
	var body []string
	if st.Step == naStepEffort {
		body = indentLines(naSlider(st, cw), cx)
	} else {
		body = indentLines(naListBody(m, st, cw, rows), cx-2)
	}
	lines := append(indentLines(head, cx), body...)
	if len(foot) > 0 {
		for len(lines) < bh-len(foot) {
			lines = append(lines, "")
		}
		lines = append(lines, indentLines(foot, cx-2)...)
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, w, "…")
	}
	return lines
}

// naListBody is the current step's rows in at most rows rows, cw the list
// column's width: a blank row between choices when they all fit that way,
// else windowed on the cursor.
func naListBody(m Model, st *NewAgentState, cw, rows int) []string {
	var view *listView
	key := naStepNames[st.Step]
	var items []naRowItem
	cur := 0
	var pre []string
	switch st.Step {
	case naStepAgent:
		if naToolsLoading(m) {
			return []string{"   " + styleArrow.Render(naSpinner(m)) + styleDim.Render(" checking which agents are installed…")}
		}
		view, items, cur = &st.agentsView, naAgentItems(st), st.ToolIdx
	case naStepModel:
		view = &st.modelsView
		items, cur = naModelItems(st)
		if len(items) == 0 {
			msg := "no model for this agent"
			if st.Filter != "" {
				msg = "no model matches " + strconvQuote(st.Filter)
			}
			return []string{"   " + styleMuted.Render(msg)}
		}
		key = st.selection().selectedTool().ID + "/" + st.Filter
	case naStepSkills:
		view, items, cur = &st.skillsView, naSkillItems(st), st.SkillCur
	case naStepContext:
		view, items, cur = &st.itemsView, naContextItems(m, st), min(max(st.ItemIdx, 0), len(st.Items))
		if st.Indexing && len(st.Items) == 0 {
			pre = []string{"   " + naLoadingRow(m, st, cw-1), ""}
		}
	case naStepTrust:
		view, items, cur = &st.trustView, naTrustItems(m, st), st.TrustCur
	case naStepEffort, naStepTask, naStepReview, naStepCount:
		return nil
	}
	rows = max(rows-len(pre), 1)
	lines := make([]string, len(items))
	for i, it := range items {
		lines[i] = naRow(i == cur, it, cw+4)
	}
	if 2*len(lines)-1 <= rows {
		view.Key, view.Top, view.H = key, 0, len(lines)
		spaced := make([]string, 0, 2*len(lines))
		for i, l := range lines {
			if i > 0 {
				spaced = append(spaced, "")
			}
			spaced = append(spaced, l)
		}
		return append(pre, spaced...)
	}
	return append(pre, view.window(key, lines, cur, rows, "   ")...)
}

// naAgentItems is the installed agents, the chosen one marked.
func naAgentItems(st *NewAgentState) []naRowItem {
	out := make([]naRowItem, len(st.Tools))
	for i, t := range st.Tools {
		out[i] = naRowItem{Mark: naMark(i == st.ToolIdx), Icon: t.Icon, IconColor: t.Color, Label: t.Name}
	}
	return out
}

// naModelItems is the filtered models by name (the ID when the catalog has
// none), the chosen one marked, and the cursor's row.
func naModelItems(st *NewAgentState) ([]naRowItem, int) {
	models := st.selection().selectedTool().Models
	idx := st.filteredIdx()
	chosen := st.modelIdx()
	out := make([]naRowItem, len(idx))
	cur := 0
	for n, i := range idx {
		name := models[i].Name
		if strings.TrimSpace(name) == "" {
			name = models[i].ID
		}
		if i == chosen {
			cur = n
		}
		out[n] = naRowItem{Mark: naMark(i == chosen), Label: name}
	}
	return out, cur
}

// naSkillItems is the skills by name, the ones that are on marked.
func naSkillItems(st *NewAgentState) []naRowItem {
	out := make([]naRowItem, len(st.Skills))
	for i, s := range st.Skills {
		out[i] = naRowItem{Mark: naMark(st.SkillSel[s.Name]), Label: s.Name}
	}
	return out
}

// naContextItems is the context items (the kind in seven columns, the
// name, the size), then the add row.
func naContextItems(m Model, st *NewAgentState) []naRowItem {
	out := make([]naRowItem, 0, len(st.Items)+1)
	for i, it := range st.Items {
		name := protocol.FlattenDisplayText(it.Name)
		if it.Kind == spawnctx.Dir && !strings.HasSuffix(name, "/") {
			name += "/"
		}
		row := naRowItem{Label: padRight(it.Kind.String(), 7) + name, Right: naItemSize(it)}
		if st.Renaming && i == st.ItemIdx {
			row.Styled = padRight(it.Kind.String(), 7) + naRenameField(m, st)
		}
		out = append(out, row)
	}
	return append(out, naRowItem{Label: "+ add files and folders", Add: true})
}

// naItemSize is a context item's size for its row: bytes, or a folder's
// file count.
func naItemSize(it spawnctx.Item) string {
	if it.Kind == spawnctx.Dir {
		return strconv.Itoa(it.Files) + " files"
	}
	if it.Kind == spawnctx.URL {
		return ""
	}
	return naBytes(it.Bytes)
}

// naTrustItems is the trust rows: ask, this session, and always when the
// folder offers it (naming the folder when it is a parent), the choice
// marked.
func naTrustItems(m Model, st *NewAgentState) []naRowItem {
	o, modes := naTrustChoices(m, st)
	out := make([]naRowItem, len(modes))
	for i, mode := range modes {
		label, dir := "Ask me", ""
		switch mode {
		case trustSession:
			label = "Trust for this session"
		case trustAlways:
			label = "Always trust this folder"
			if o.AlwaysDir != o.SessionDir {
				label, dir = "Always trust ", naDirName(o.AlwaysDir)
			}
		case trustAsk:
		}
		out[i] = naRowItem{Mark: naMark(st.Trust == mode), Label: label, Dir: dir}
	}
	return out
}

// naMark is a row's mark: ● on, ○ off.
func naMark(on bool) string {
	if on {
		return "●"
	}
	return "○"
}
