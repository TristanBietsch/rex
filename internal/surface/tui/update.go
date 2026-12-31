package tui

import (
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/tristanbietsch/rex/internal/features/audio"
	"github.com/tristanbietsch/rex/internal/wire/client"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// sessionSpawner is the narrow surface spawnSessionCmd needs from the daemon
// client. Defined as an interface so tests can inject a recorder without
// constructing a real *client.Client. *client.Client satisfies it.
type sessionSpawner interface {
	NewSession(protocol.NewSession) error
}

// attachDoneMsg signals that a child `rex attach` process exited and we should
// resume the TUI. We surface any error in the status line.
type attachDoneMsg struct {
	err error
}

// descTickMsg drives description-animation rendering at ~30 FPS while any row
// is mid-animation. It's queued by the SessionUpdated handler when an
// animation is registered, and re-queues itself until the DescAnim map empties.
type descTickMsg struct{}

const descTickInterval = 33 * time.Millisecond

func scheduleDescTick() tea.Cmd {
	return tea.Tick(descTickInterval, func(time.Time) tea.Msg { return descTickMsg{} })
}

// Update is the central Bubble Tea handler. After every message it re-arms
// the spinner tick chain if something started animating (a session began
// working, an input bar opened, a done row started flashing) — arming at one
// choke point means no branch can forget it and freeze the animation. The
// same choke point enforces the focus invariant (normalizeFocus), so no
// branch can leave the TUI focused on a component that doesn't exist. It
// also keeps the screensaver's idle timer armed (armIdle).
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	dropAttachBackground(m, msg)
	var next tea.Model
	var cmd tea.Cmd
	if sm, c, ok := updateSwap(m, msg); ok {
		next, cmd = sm, c
	} else {
		next, cmd = m.dispatch(msg)
	}
	nm, ok := next.(Model)
	if !ok {
		return next, cmd
	}
	nm = normalizeFocus(nm)
	nm = syncLayout(nm)
	nm = keepSelectionVisible(nm)
	var arm tea.Cmd
	if nm, arm = armSpinner(nm); arm != nil {
		cmd = tea.Batch(cmd, arm)
	}
	if nm, arm = armBanner(nm); arm != nil {
		cmd = tea.Batch(cmd, arm)
	}
	if nm, arm = armIdle(nm); arm != nil {
		cmd = tea.Batch(cmd, arm)
	}
	if nm, arm = armConfig(nm); arm != nil {
		cmd = tea.Batch(cmd, arm)
	}
	if nm, arm = armBinWatch(nm); arm != nil {
		cmd = tea.Batch(cmd, arm)
	}
	if nm, arm = armNAEditor(nm); arm != nil {
		cmd = tea.Batch(cmd, arm)
	}
	return nm, cmd
}

// dispatch routes one message to its handler.
func (m Model) dispatch(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.TermW, m.TermH = msg.Width, msg.Height
		// A resize means someone is at the terminal (or a tmux client just
		// attached): restart the idle countdown and show the real screen.
		// The first size at startup isn't input; lastInput starts at hand-off.
		if m.Focus != FocusBoot {
			m.lastInput = m.now()
			if m.saverOn {
				m = wakeSaver(m, "resize")
			}
		}
		return relayout(m), nil
	case naEditorOutputMsg, naEditorExitMsg:
		return naEditorMsg(m, msg)
	case AttachOutputMsg:
		// Only the open popup's own listener is re-armed: re-arming from an
		// earlier popup's message would put a second listener on this one
		// and split its chunks.
		if !fromOpenPopup(m, msg.SessionID, msg.from) {
			return m, nil
		}
		if len(msg.Bytes) > 0 {
			_, _ = m.Attach.Term.Write(msg.Bytes)
			afterAttachOutput(m.Attach)
		}
		return m, listenAttach(m.Attach)
	case AttachClosedMsg:
		if fromOpenPopup(m, msg.SessionID, msg.from) && msg.Err != nil && isConnClosed(msg.Err) {
			// The daemon dropped the connection (a hot restart): the
			// session runs on, so the popup re-attaches.
			id := msg.SessionID
			m = closeAttach(m)
			m.reattachFor = id
			m.Notice = "reattaching…"
			return m, scheduleReattach(id, 0)
		}
		if fromOpenPopup(m, msg.SessionID, msg.from) {
			m.Attach.Ended = true
			if msg.Err != nil {
				m.Attach.EndedMsg = msg.Err.Error()
			} else {
				m.Attach.EndedMsg = "session ended"
			}
		}
		return m, nil
	case DaemonEventMsg:
		// Rows move between sections and appear/disappear above the
		// selection; keep the selected row on screen.
		m = ensureVisible(m.applyEvent(msg.Env))
		cmds := []tea.Cmd{listenDaemon(m.Client)}
		// No 30 FPS ticks for rows the screensaver hides (wakeSaver drops
		// the animations).
		if len(m.DescAnim) > 0 && !m.descTickPending && !m.saverOn {
			m.descTickPending = true
			cmds = append(cmds, scheduleDescTick())
		}
		return m, tea.Batch(cmds...)
	case attachHoldTimeoutMsg:
		return flushAttachHold(m, msg)
	case attachWheelFlushMsg:
		return flushAttachWheel(m, msg)
	case descTickMsg:
		now := time.Now()
		for id, a := range m.DescAnim {
			if !a.Active(now) {
				slog.Debug("desc_anim: completed",
					"session", id,
					"elapsed_ms", now.Sub(a.StartedAt).Milliseconds(),
				)
				delete(m.DescAnim, id)
			}
		}
		m.descTickPending = false
		if len(m.DescAnim) > 0 {
			m.descTickPending = true
			return m, scheduleDescTick()
		}
		return m, nil
	case DaemonErrMsg:
		if m.reconnect != nil {
			return m, nil // a stray from the dead chain; the loop is running
		}
		if isConnClosed(msg.Err) {
			// Re-arming listenDaemon here spun at 100% CPU: Read on a dead
			// connection returns EOF at once (P0-06). Redial instead.
			return startReconnect(m, msg.Err)
		}
		// A transient error (one undecodable line) on a live stream: surface
		// it in the status line, don't take down the TUI, keep listening.
		m.Err = msg.Err.Error()
		return m, listenDaemon(m.Client)
	case reconnectTickMsg:
		return handleReconnectTick(m, msg)
	case reconnectResultMsg:
		return handleReconnectResult(m, msg)
	case exportDoneMsg:
		return applyExportDone(m, msg), nil
	case undoReplyMsg:
		return applyUndoReply(m, msg), nil
	case usageReportMsg:
		return applyUsageReport(m, msg), nil
	case pruneDoneMsg:
		return applyPruneDone(m, msg), nil
	case loopActionMsg:
		return handleLoopAction(m, msg), nil
	case daemonReloadedMsg:
		return applyDaemonReload(m, msg), nil
	case CmdErrMsg:
		slog.Warn("tui: daemon request failed", "op", msg.Op, "err", msg.Err)
		m.Err = msg.Op + ": " + msg.Err.Error()
		return m, nil
	case SpinnerTickMsg:
		if msg.Gen != m.spinnerGen {
			return m, nil // stale chain
		}
		m.SpinnerTick++
		m = pruneDoneBlinks(m, time.Now())
		if m.wantsSpinnerTick() {
			m.spinnerRunning = true
			return m, tickSpinner(m.spinnerGen)
		}
		m.spinnerRunning = false
		slog.Debug("tui: spinner idle", "gen", m.spinnerGen, "tick", m.SpinnerTick)
		return m, nil
	case bannerTickMsg:
		return handleBannerTick(m, msg)
	case configTickMsg:
		return handleConfigTick(m)
	case configReloadedMsg:
		return handleConfigReloaded(m, msg)
	case luaEditDoneMsg:
		return handleLuaEditDone(m, msg)
	case editorDoneMsg:
		return handleEditorDone(m, msg)
	case indexDoneMsg:
		return handleIndexDone(m, msg)
	case newAgentLaunchedMsg:
		return handleNewAgentLaunched(m, msg)
	case attachDoneMsg:
		if msg.err != nil {
			m.Err = "attach: " + msg.err.Error()
		}
		// tea.ExecProcess released the terminal (which turned mouse
		// reporting off) and does not turn it back on.
		m.mouseOn = false
		return syncMouse(m, "exec-return")
	case settingsResultMsg:
		m.Store = msg.Store
		m.StorePath = msg.Path
		m.Hidden = hiddenSectionsFrom(msg.Store)
		m.luaLayer = msg.Lua
		if msg.Lua.Err != nil {
			m.Err = luaNotice(msg.Lua)
		}
		if !msg.Found {
			return m.appendBootStep(bootStepMsg{
				Name: "settings.load", Status: stepSkip, Desc: "no config file (defaults)", Dur: msg.Dur,
			})
		}
		if msg.Err != nil {
			return m.appendBootStep(bootStepMsg{
				Name: "settings.load", Status: stepWarn, Desc: fmt.Sprintf("%v (defaults)", msg.Err), Err: msg.Err, Dur: msg.Dur,
			})
		}
		return m.appendBootStep(bootStepMsg{
			Name: "settings.load", Status: stepOK, Desc: msg.Path, Dur: msg.Dur,
		})

	case themesLoadedMsg:
		m.Themes = msg.Themes
		m.configStamp = msg.Stamp
		return m.appendBootStep(themesLoadedStep(msg))

	case themeApplyMsg:
		if msg.Scheme == "" {
			return m.appendBootStep(bootStepMsg{
				Name: "theme.apply", Status: stepSkip, Desc: "default", Dur: msg.Dur,
			})
		}
		name := resolveThemeName(m, msg.Scheme)
		syncAccent(m)
		if !applyThemeFrom(m.Themes, name) {
			return m.appendBootStep(bootStepMsg{
				Name: "theme.apply", Status: stepWarn, Desc: themeNotFound(m.Themes, msg.Scheme), Dur: msg.Dur,
			})
		}
		desc := msg.Scheme
		if name != msg.Scheme {
			desc += " (" + name + ")"
		}
		status := stepOK
		if note, isErr := accentNotice(name); note != "" {
			desc += "; " + note
			if isErr {
				status = stepWarn
			}
		}
		return m.appendBootStep(bootStepMsg{
			Name: "theme.apply", Status: status, Desc: desc, Dur: msg.Dur,
		})

	case stateRestoreResultMsg:
		if !msg.OK {
			return m.appendBootStep(bootStepMsg{
				Name: "state.restore", Status: stepSkip, Desc: "first run", Dur: msg.Dur,
			})
		}
		if m.featureOn("search") {
			m.Search = appendSearch("", msg.State.Search) // user-editable file: drop control runes, cap
		}
		if seenOn(m) && len(msg.State.Seen) > 0 {
			m.SeenAt = make(map[string]time.Time, len(msg.State.Seen))
			for id, t := range msg.State.Seen {
				m.SeenAt[id] = t
			}
		}
		m.SelectedID = msg.State.Selection
		if msg.State.Filter != "" && m.featureOn("board_filter") {
			m.Filter = msg.State.Filter
		}
		if msg.State.HiddenSections != nil && m.featureOn("board_filter") {
			m.Hidden = hiddenSectionsFromIDs(*msg.State.HiddenSections)
		}
		m = ensureVisible(m)
		return m.appendBootStep(bootStepMsg{
			Name: "state.restore", Status: stepOK,
			Desc: fmt.Sprintf("selected=%s · filter=%s", short8(msg.State.Selection), msg.State.Filter),
			Dur:  msg.Dur,
		})

	case dialResultMsg:
		if msg.Err != nil {
			return m.appendBootStep(bootStepMsg{
				Name: "client.dial", Status: stepFail, Err: msg.Err, Desc: msg.Err.Error(), Dur: msg.Dur,
			})
		}
		m.Client = msg.C
		return m.appendBootStep(bootStepMsg{
			Name: "client.dial", Status: stepOK,
			Desc: fmt.Sprintf("connected · %s", msg.Dur.Truncate(time.Millisecond)),
			Dur:  msg.Dur,
		})

	case snapshotResultMsg:
		if msg.Err != nil {
			return m.appendBootStep(bootStepMsg{
				Name: "handshake", Status: stepFail, Err: msg.Err, Desc: msg.Err.Error(), Dur: msg.Dur,
			})
		}
		m = adoptSessionsSeen(m, msg.Snap.Sessions)
		m.Overview = msg.Snap.Overview
		m.Usage = msg.Snap.Usage
		m.StartupWarnings = msg.Snap.StartupWarnings
		m = adoptSnapshotTools(m, msg.Snap.Tools)
		m = adoptWorkspaceTagging(m, msg.Snap)
		m = adoptLoops(m, msg.Snap)
		m = adoptSnapshotFilter(m, msg.Snap.Filter)
		return m.appendBootStep(bootStepMsg{
			Name: "handshake", Status: stepOK,
			Desc: "接続 · rex-tui",
			Dur:  msg.Dur,
		})

	case bootStepMsg:
		return m.appendBootStep(msg)
	case bootMinElapsedMsg:
		m.BootMinDone = true
		if m.BootDone && !m.BootFailed {
			return m.handOffToBoard()
		}
		return m, nil
	case idleTickMsg:
		return handleIdleTick(m, msg), nil
	case tea.KeyMsg:
		m.lastInput = m.now()
		if m.saverOn {
			return wakeSaver(m, "key"), nil // the waking key does nothing else
		}
		return updateKey(m, msg)
	case tea.MouseMsg:
		m.lastInput = m.now()
		if m.saverOn {
			return wakeSaver(m, "mouse"), nil
		}
		msg, ok := translateMouse(m, msg)
		if !ok {
			return m, nil
		}
		return updateMouse(m, msg)
	}
	return m, nil
}

// focusStateMissing reports whether the focused component has no state to
// drive it. Each of these handlers no-ops on nil state, so such a focus
// would swallow every key, esc included.
func (m Model) focusStateMissing() bool {
	switch m.Focus {
	case FocusWizard:
		return m.Wizard == nil
	case FocusNewAgent:
		return m.NewAgent == nil
	case FocusSettings:
		return m.Settings == nil
	case FocusAttach:
		return m.Attach == nil
	case FocusFail:
		return m.Fail == nil
	case FocusRename:
		return m.Rename == nil
	case FocusUsage:
		return m.UsagePage == nil
	case FocusUndo:
		return m.Undo == nil
	default:
		return false // stateless foci (help, stats, prompts, confirms)
	}
}

// normalizeFocus enforces the focus invariant: a component-backed focus
// always has its component. A violation is a bug (it soft-locked the TUI
// via `:new`, P0-07), so it is logged and the board takes focus back rather
// than leaving the user stuck.
func normalizeFocus(m Model) Model {
	m = closeNewAgentIfOff(m)
	if !m.focusStateMissing() {
		return m
	}
	slog.Warn("tui: focus without component state; returning to board", "focus", m.Focus)
	m.Focus = FocusBoard
	return m
}

func updateKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	// A key aimed at a focus with no component goes to the board instead of
	// being dropped.
	m = normalizeFocus(m)
	// Boot splash grabs keys to allow quit during long/failed startup.
	if m.Focus == FocusBoot {
		switch k.String() {
		case "ctrl+c", "q", "esc":
			m.Quitting = true
			return m, tea.Quit
		}
		return m, nil
	}
	// Attach popup grabs every key (forwards them to the agent's PTY).
	if m.Focus == FocusAttach {
		return updateAttachKey(m, k)
	}
	// Command bar opened from inside the attach popup with "::".
	if m.Focus == FocusCommand && m.Attach != nil {
		return updateAttachCommandKey(m, k)
	}
	if m.Focus == FocusRename {
		return updateRenameKey(m, k)
	}
	if m.Focus == FocusSearch {
		return updateSearchKey(m, k)
	}
	// Focused prompt: characters are input.
	if m.Focus == FocusPrompt {
		return updatePromptKey(m, k)
	}

	// Board focus: navigation, mode switches, single-key actions, and 'dd'/'cc' chords.
	if m.Focus == FocusBoard {
		var cmd tea.Cmd
		var consumed bool
		// Board modes first: the spawn-key hold, i / esc, NORMAL's lock.
		if m, k, cmd, consumed = boardModeKey(m, k); consumed {
			return m, cmd
		}
		if m, cmd, consumed = handleBoardChord(m, k.String()); consumed {
			return m, cmd
		}

		switch k.String() {
		case "ctrl+c":
			m.Quitting = true
			return m, tea.Quit
		case "j", "down":
			return moveSelection(m, 1), nil
		case "k", "up":
			return moveSelection(m, -1), nil
		case "g":
			rows := orderedSessions(m)
			if len(rows) > 0 {
				m.SelectedID = rows[0].ID
			}
			m.ScrollOffset = 0
			return ensureVisible(m), nil
		case "G":
			rows := orderedSessions(m)
			if len(rows) > 0 {
				m.SelectedID = rows[len(rows)-1].ID
			}
			return ensureVisible(m), nil
		case "C":
			// Hard complete: kill the agent now and mark it done.
			if m.SelectedID == "" || indexOfSelected(m) < 0 {
				slog.Debug("tui: 'C' pressed with no selection — no-op")
				return m, nil
			}
			slog.Info("tui: 'C' pressed — sending Complete", "session", m.SelectedID)
			if m.Audio != nil {
				m.Audio.Play(audio.EventClose)
			}
			return m, completeSessionCmd(m.Client, m.SelectedID)
		case "r":
			return openRename(m)
		case "1", "2", "3", "4":
			return jumpToNumber(m, int(k.String()[0]-'0')), nil
		case "tab":
			return nextNeedsYou(m), nil
		case "v":
			m.Detailed = !m.Detailed
			return ensureVisible(m), nil
		case "t":
			if !m.featureOn("board_filter") {
				return m, nil
			}
			if m.Audio != nil {
				m.Audio.Play(audio.EventFilter)
			}
			return cycleFilter(m), nil
		case "n":
			return openNew(m)
		case "?":
			return openHelp(m), nil
		case "S":
			return openSettings(m)
		case "p":
			return loopKey(m, "pause")
		case "x":
			return loopKey(m, "stop")
		case "L":
			if refuseOff(&m, loopsFlag) {
				return m, nil
			}
			return openLoops(m), nil
		case "enter":
			// Only attach when the selection points to a session that's
			// actually on the board. A SelectedID restored from disk can
			// reference a failed/crashed session that's no longer visible.
			if indexOfSelected(m) < 0 {
				return m, nil
			}
			return chooseAttach(m, m.SelectedID)
		case "/":
			if !m.featureOn("search") {
				return m, nil
			}
			return openSearch(m)
		case "esc":
			if m.Search == "" {
				return m, nil
			}
			m.Search = ""
			return refilter(m), nil
		case ":":
			m.Focus = FocusCommand
			m.CmdText = ""
			m.Err = ""
			if m.Audio != nil {
				m.Audio.Play(audio.EventCommand)
			}
			return m, nil
		}
	}

	if m.Focus == FocusCommand {
		return updateCommandKey(m, k)
	}
	if m.Focus == FocusConfirmQuit {
		return updateConfirmQuitKey(m, k)
	}
	if m.Focus == FocusConfirmDelete {
		return updateConfirmDeleteKey(m, k)
	}
	if m.Focus == FocusWizard {
		return updateWizardKey(m, k)
	}
	if m.Focus == FocusNewAgent {
		return updateNewAgentKey(m, k)
	}
	if m.Focus == FocusHelp {
		return updateHelpKey(m, k)
	}
	if m.Focus == FocusSettings {
		return updateSettingsKey(m, k)
	}
	if m.Focus == FocusFail {
		return updateFailKey(m, k)
	}
	if m.Focus == FocusOverview {
		return updateOverviewKey(m, k)
	}
	if m.Focus == FocusLoops {
		return updateLoopsKey(m, k)
	}
	if m.Focus == FocusConfirmLoopStop {
		return updateConfirmLoopStopKey(m, k)
	}
	if m.Focus == FocusUsage {
		return updateUsageKey(m, k)
	}
	if m.Focus == FocusUndo {
		return updateUndoKey(m, k)
	}
	if m.Focus == FocusStats {
		// esc only: any other key is swallowed, so a typed ":stats" can't
		// close the overlay on ':' and run the rest as board keys.
		if k.String() == "esc" {
			m.Focus = FocusBoard
			slog.Debug("tui: stats overlay closed via key")
		}
		return m, nil
	}

	return m, nil
}

// nativeAttachTools is the per-tool override that bypasses the in-process
// popup and hands the user the full terminal via tea.ExecProcess. Empty by
// default — every agent goes through the popup (which is what works reliably
// for ollama and, with the recent fixes, the others). Re-add a tool here only
// if its TUI provably can't be projected through vt10x.
var nativeAttachTools = map[string]bool{}

// chooseAttach picks the popup or native exec attach based on the session's
// tool. See nativeAttachTools for the rationale.
func chooseAttach(m Model, sessionID string) (Model, tea.Cmd) {
	toolID := ""
	for _, s := range m.Sessions {
		if s.ID == sessionID {
			toolID = s.ToolID
			break
		}
	}
	if nativeAttachTools[toolID] {
		slog.Info("tui: attach native", "session", sessionID, "tool", toolID)
		return attachSession(m, sessionID)
	}
	slog.Info("tui: attach popup", "session", sessionID, "tool", toolID)
	return openAttach(m, sessionID)
}

// attachSession suspends the TUI and runs `rex attach <id>` as a child process so
// the agent's terminal output renders natively in the user's terminal. When the
// child exits (Ctrl+]) we resume the TUI via attachDoneMsg.
func attachSession(m Model, sessionID string) (Model, tea.Cmd) {
	self, err := os.Executable()
	if err != nil {
		m.Err = fmt.Sprintf("attach: locate self: %v", err)
		return m, nil
	}
	if m.Audio != nil {
		m.Audio.Play("open")
	}
	args := []string{"attach"}
	if m.Socket != "" {
		args = append(args, "--socket", m.Socket)
	}
	args = append(args, sessionID)
	child := exec.Command(self, args...)
	return m, tea.ExecProcess(child, func(err error) tea.Msg {
		return attachDoneMsg{err: err}
	})
}

func updatePromptKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	if k.Type == tea.KeyEsc || k.String() == "esc" {
		m.Focus = FocusBoard
		m.PromptText = ""
		return m, nil
	}
	// Repeats of the held spawn key still in flight when the prompt opened
	// are not typed into it.
	if now := m.now(); now.Before(m.hold.drainUntil) {
		if keys, _ := boardKeysOf(m); spawnCount(k, keys.spawn) > 0 {
			m.hold.drainUntil = now.Add(holdDrainGap)
			return m, nil
		}
	}
	switch k.Type {
	case tea.KeyEnter:
		text := strings.TrimSpace(m.PromptText)
		m.PromptText = ""
		m.Focus = FocusBoard
		return quickSpawn(m, text)
	case tea.KeyBackspace:
		m.PromptText = dropLastRune(m.PromptText)
		return m, nil
	case tea.KeyRunes:
		m.PromptText += typedPromptText(k.Runes)
		return m, nil
	case tea.KeySpace:
		m.PromptText += " "
		return m, nil
	}
	return m, nil
}

// quickSpawn starts a session with text as its first prompt, using the
// default_spawn_* settings: the λ prompt's enter and :spawn <text>. Empty
// text does nothing.
func quickSpawn(m Model, text string) (Model, tea.Cmd) {
	if text == "" {
		return m, nil
	}
	if m.Store == nil {
		slog.Warn("tui: quick-spawn aborted, settings store not initialized")
		return m, nil
	}
	choice, notice := quickChoiceOf(m)
	if notice != "" {
		m.Notice = notice
	}
	m.PendingSelectSlug = quickSpawnSlug(choice, m.Sessions, text)
	cols, rows := spawnSizeOf(m)
	var spawner sessionSpawner = m.Client
	if m.spawner != nil {
		spawner = m.spawner
	}
	return m, spawnSessionIn(spawnCWD(m), spawner, choice, m.Sessions, text, cols, rows)
}

// spawnSessionCmd is invoked from the quick-spawn prompt (hold k). It reads the
// configured default tool/model/effort from the settings store and uses the
// wizard's existing slug helpers so a quick-spawned session is indistinguishable
// from one created via the full wizard. Daemon-side validation surfaces errors
// for unknown tool/model IDs via the existing DaemonErrMsg path. cols and
// rows are the PTY size to start at (spawnSizeOf; 0 = daemon default).
func spawnSessionCmd(c sessionSpawner, choice quickChoice, sessions []protocol.SessionSummary, prompt string, cols, rows uint16) tea.Cmd {
	cwd, _ := os.Getwd()
	return spawnSessionIn(cwd, c, choice, sessions, prompt, cols, rows)
}

// spawnSessionIn is spawnSessionCmd with the folder the session starts in
// (a workspace board starts it at the workspace root).
//
// The slug is chosen here, on the caller's goroutine (Update): the Cmd runs
// on its own, and sessions is the Model's slice, which later events change.
func spawnSessionIn(cwd string, c sessionSpawner, choice quickChoice, sessions []protocol.SessionSummary, prompt string, cols, rows uint16) tea.Cmd {
	slug := quickSpawnSlug(choice, sessions, prompt)
	return func() tea.Msg {
		toolID, modelID, effort := choice.Tool, choice.Model, choice.Effort

		slog.Info("tui: quick-spawn",
			"tool", toolID, "model", modelID, "effort", effort,
			"slug", slug, "cwd", cwd, "prompt_len", len(prompt))
		if err := c.NewSession(protocol.NewSession{
			ToolID:        toolID,
			ModelID:       modelID,
			Effort:        effort,
			Slug:          slug,
			Title:         prompt,
			CWD:           cwd,
			InitialPrompt: prompt,
			Cols:          cols,
			Rows:          rows,
		}); err != nil {
			slog.Warn("tui: quick-spawn NewSession failed", "err", err, "slug", slug)
			return CmdErrMsg{Op: "spawn", Err: err}
		}
		return nil
	}
}

// quickSpawnSlug derives the slug a quick-spawn of prompt will get, so the
// board can select the session when its SessionAdded arrives.
func quickSpawnSlug(choice quickChoice, sessions []protocol.SessionSummary, prompt string) string {
	toolID, modelID := choice.Tool, choice.Model
	existing := make([]string, 0, len(sessions))
	for _, s := range sessions {
		if s.Slug != "" {
			existing = append(existing, s.Slug)
		}
	}
	return deriveAgentSlug(toolID, modelID, prompt, existing)
}

func deleteSessionCmd(c *client.Client, sessionID string) tea.Cmd {
	return func() tea.Msg {
		if err := c.Delete(sessionID); err != nil {
			return CmdErrMsg{Op: "delete", Err: err}
		}
		return nil
	}
}

func completeSessionCmd(c *client.Client, sessionID string) tea.Cmd {
	return func() tea.Msg {
		slog.Info("tui: complete intent sent", "session", sessionID)
		if err := c.Complete(sessionID); err != nil {
			slog.Error("tui: complete intent failed", "session", sessionID, "err", err)
			return CmdErrMsg{Op: "complete", Err: err}
		}
		return nil
	}
}

func updateCommandKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	if k.Type == tea.KeyEsc || k.String() == "esc" {
		m.Focus = FocusBoard
		m.CmdText = ""
		return m, nil
	}
	switch k.Type {
	case tea.KeyEnter:
		cmd := m.CmdText
		m.CmdText = ""
		m.Focus = FocusBoard
		return executeCommand(m, cmd)
	case tea.KeyBackspace:
		if len(m.CmdText) > 0 {
			m.CmdText = dropLastRune(m.CmdText)
		}
		return m, nil
	case tea.KeyRunes:
		m.CmdText += typedText(k.Runes)
		return m, nil
	case tea.KeySpace:
		m.CmdText += " "
		return m, nil
	}
	return m, nil
}

func updateConfirmDeleteKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	switch k.String() {
	case "y", "Y":
		if len(m.PendingPrune) > 0 {
			return confirmPrune(m)
		}
		id := m.PendingDeleteID
		m.PendingDeleteID = ""
		m.Focus = FocusBoard
		if id == "" {
			return m, nil
		}
		if m.Audio != nil {
			m.Audio.Play(audio.EventDelete)
		}
		return m, deleteSessionCmd(m.Client, id)
	case "n", "N", "esc", "enter":
		m.PendingDeleteID = ""
		m.PendingPrune, m.PendingPruneKept = nil, 0
		m.Focus = FocusBoard
		if m.Audio != nil {
			m.Audio.Play(audio.EventClose)
		}
		return m, nil
	}
	return m, nil
}

func updateConfirmQuitKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	switch k.String() {
	case "y", "Y", "enter":
		m.Quitting = true
		return m, tea.Quit
	case "n", "N", "esc":
		m.Focus = FocusBoard
		return m, nil
	}
	return m, nil
}

// appendBootStep runs the shared "append row, chime, advance, maybe handoff"
// logic for both bootStepMsg and the special msgs (dial/snapshot) that produce
// a row plus carry side data into Model.
func (m Model) appendBootStep(msg bootStepMsg) (tea.Model, tea.Cmd) {
	m.BootLog = append(m.BootLog, bootLine{
		Name: msg.Name, Status: msg.Status, Desc: msg.Desc, Err: msg.Err,
	})
	if msg.Status == stepFail {
		m.BootFailed = true
		m.BootError = msg.Err
		if m.Audio != nil && !m.QuietBoot {
			m.Audio.Play(audio.EventBootFail)
		}
		return m, nil
	}
	if ev := chimeFor(msg.Status); ev != "" && m.Audio != nil && !m.QuietBoot && !m.BootHidden {
		m.Audio.Play(ev)
	}
	m.BootStep++
	if m.BootStep >= len(bootSequence) {
		m.BootDone = true
		if m.BootMinDone {
			return m.handOffToBoard()
		}
		return m, nil
	}
	if m.BootHidden {
		return m, nextStep(m)
	}
	return m, delayThen(nextStep(m))
}

// update is the test-friendly entry point that runs the bootMinElapsedMsg
// portion of Update's switch in isolation. Tests use this; production uses
// the real Update.
func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(bootMinElapsedMsg); ok {
		m.BootMinDone = true
		if m.BootDone && !m.BootFailed {
			return m.handOffToBoard()
		}
		return m, nil
	}
	return m, nil
}
