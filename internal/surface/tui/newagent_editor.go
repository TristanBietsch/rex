package tui

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/hinshun/vt10x"

	"github.com/tristanbietsch/rex/internal/catalog/settings"
	"github.com/tristanbietsch/rex/internal/catalog/theme"
	"github.com/tristanbietsch/rex/internal/features/spawnctx"
	"github.com/tristanbietsch/rex/internal/runtime/console"
)

// The task step's editor run: vim on a local PTY in the rex TUI process
// (never the daemon), its screen kept in a vt10x terminal that the page
// draws in a box. task.md lives in a fresh 0700 temp folder that is removed
// when the run ends, on every path. rex cannot see which command quit vim,
// so the exit code, the file's stamp, the time it ran and whether it drew
// anything decide the outcome (naOutcome).

// naEditorSpec is the editor command for the task box, without the file.
type naEditorSpec struct {
	Argv []string
}

// naEditorOverride, when set, replaces the whole command before the file
// path. Tests point it at the test binary (the fake editor in main_test.go).
var naEditorOverride []string

// naVimScript is one Ex line for vim 9 (an older vim has no ModeChanged
// event, and Neovim installed as vim has no echoraw: both skip it and keep
// their own status line). It turns off vim's
// showmode, ruler and status line and, on every mode change and cursor
// move, writes "ESC ] 7502 ; mode=<mode()> : pos=<line>,<col> BEL" to the
// terminal with echoraw. execute keeps endif out of the autocmd, which
// would take the rest of the line as its command.
const naVimScript = `if exists('##ModeChanged') && exists('*echoraw') | set noshowmode noruler laststatus=0 | execute 'autocmd ModeChanged,CursorMoved,CursorMovedI * call echoraw(printf("\e]7502;mode=%s:pos=%d,%d\x07", mode(), line("."), col(".")))' | endif`

// naVimArgs follow vim: open on the last line in insert mode at its end,
// wrap at word boundaries, no "~" rows past the text, the mode report, and
// last an empty echo that clears vim's startup file message (it shows the
// temp path). shortmess+=F cannot do that: vim 9.1 ignores F for the files
// it loads at startup, and the vimrc's nocompatible resets shortmess.
var naVimArgs = []string{"+", "+startinsert!",
	"-c", "setlocal linebreak", "-c", `set fillchars+=eob:\ `, "-c", naVimScript, "-c", "echo ''"}

// errNANoVim is the editor error when vim is not on PATH, on every OS.
var errNANoVim = errors.New("vim is not on PATH; install vim to write the task")

// naEditorFor is the task box's command: vim from PATH with naVimArgs,
// whatever $EDITOR says, or errNANoVim when lookPath does not find it.
func naEditorFor(lookPath func(string) (string, error)) (naEditorSpec, error) {
	if _, err := lookPath("vim"); err != nil {
		return naEditorSpec{}, errNANoVim
	}
	return naEditorSpec{Argv: append([]string{"vim"}, naVimArgs...)}, nil
}

// naBackground is the host terminal's background as rex knows it.
type naBackground int

const (
	// naBGUnknown: rex never asked (the theme is not auto).
	naBGUnknown naBackground = iota
	naBGDark
	naBGLight
)

// naHostBG is what the auto theme found at boot (naBackgroundFor), for
// vim's COLORFGBG: nothing in the box answers vim's own background query.
// rex sends no query of its own for it. Tests set it.
var naHostBG naBackground

// naBackgroundFor is the background bootTermLight found (termLight) when
// the theme is auto, from COLORFGBG or the auto theme's own query, as
// termLightFor decides; else naBGUnknown, since rex never asked.
func naBackgroundFor(store *settings.Store, termLight bool) naBackground {
	switch {
	case store == nil || store.String("theme") != theme.AutoName:
		return naBGUnknown
	case termLight:
		return naBGLight
	}
	return naBGDark
}

// naEditorTERM is vim's TERM. vim draws to rex's vt10x screen, an xterm,
// not to the terminal rex runs in, so rex's own TERM (tmux-256color, a
// terminal's own name) would give it the wrong keys and no bracketed
// paste. Tests replace it: their fake editor is a Bubble Tea binary, which
// asks an xterm for its background at init and waits 5 s for no answer.
var naEditorTERM = "xterm-256color"

// naColorFGBG is the COLORFGBG entry to add to vim's environment, "" for
// none: a COLORFGBG rex inherited reaches vim as it is; else white on
// black for a dark bg, black on white for a light one; else nothing, and
// vim keeps its own default.
func naColorFGBG(getenv func(string) string, bg naBackground) string {
	if getenv("COLORFGBG") != "" {
		return ""
	}
	switch bg {
	case naBGDark:
		return "COLORFGBG=15;0"
	case naBGLight:
		return "COLORFGBG=0;15"
	case naBGUnknown:
	}
	return ""
}

// naStamp tells whether the editor wrote task.md: size, modification time
// and inode (vim may write a new file and rename it over the old one). Ino
// is 0 on Windows.
type naStamp struct {
	Size int64
	Mod  time.Time
	Ino  uint64
}

// naStampOf is path's stamp now.
func naStampOf(path string) (naStamp, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return naStamp{}, err
	}
	return naStamp{Size: fi.Size(), Mod: fi.ModTime(), Ino: naIno(fi)}, nil
}

// naWritten reports whether the file changed between the two stamps.
func naWritten(before, after naStamp) bool {
	return after.Size != before.Size || !after.Mod.Equal(before.Mod) || after.Ino != before.Ino
}

// naEditOutcome is where the flow goes when the editor exits.
type naEditOutcome int

const (
	// naEditNext: the editor wrote the file and exited 0; the task becomes
	// its text and the flow goes on.
	naEditNext naEditOutcome = iota
	// naEditBack: the editor quit without writing, or exited non-zero
	// (:cq); the task stays and the flow goes back.
	naEditBack
	// naEditFailed: killed by a signal, failed to start, quit at once, or
	// the text was refused; the step stays and shows the error.
	naEditFailed
)

// naQuickExit is how soon an editor that neither drew nor wrote counts as
// one that quit at once (a vim that is really a GUI wrapper, for one).
const naQuickExit = time.Second

// naEditExit is how an editor run ended. Code is the exit status (-1 when
// Wait failed without one); Signaled means a signal killed it; StartErr
// means it never started; Drew means it wrote to the terminal.
type naEditExit struct {
	Code     int
	Signaled bool
	StartErr error
	Elapsed  time.Duration
	Drew     bool
}

// naOutcome applies the spec's exit table to x and task.md's stamps before
// and after the run.
func naOutcome(x naEditExit, before, after naStamp) naEditOutcome {
	switch {
	case x.StartErr != nil, x.Signaled:
		return naEditFailed
	case x.Code != 0:
		return naEditBack
	case naWritten(before, after):
		return naEditNext
	// shortcut: on Windows ConPTY writes its own setup bytes, so Drew is always true and an editor that quits at once reads as Back, upgrade by not counting ConPTY's opening output as a draw.
	case x.Elapsed < naQuickExit && !x.Drew:
		return naEditFailed
	}
	return naEditBack
}

// The editor's own failures, shown after "✗ editor: ".
var (
	errNAQuitAtOnce = errors.New("it quit at once")
	errNAKilled     = errors.New("it was killed by a signal")
)

// naEditorOutputMsg asks for a repaint: the editor's screen changed.
type naEditorOutputMsg struct{ Gen int64 }

// naEditorExitMsg ends editor run Gen; pass Exit to Finish.
type naEditorExitMsg struct {
	Gen  int64
	Exit naEditExit
}

// naEditor is one run of the task editor. A pump goroutine reads the
// console into Term and the mode scanner; Listen turns its signals into
// Bubble Tea messages.
type naEditor struct {
	// Gen tells this run's messages from an earlier run's.
	Gen int64
	// Term is the editor's screen. The pump writes it from its goroutine:
	// hold Term.Lock() while reading it.
	Term vt10x.Terminal

	con    console.Console // nil when the command did not start
	proc   *os.Process     // the editor itself, once started
	dir    string          // the 0700 temp folder; Finish removes it
	path   string          // dir/task.md
	before naStamp         // task.md as rex wrote it
	start  time.Time

	mu     sync.Mutex
	report naEditReport // the last mode report
	drew   bool         // the editor has written to the terminal

	// reap is held by the pump across Wait, so Kill never sends KillTree's
	// group kill after the reap (the pid could be reused). exited: Wait
	// returned. reap guards it.
	reap   sync.Mutex
	exited bool

	out      chan struct{}   // a repaint is due (at most one pending)
	exit     chan naEditExit // the run's end, sent once
	done     chan struct{}   // closed by Finish: listeners stop
	pumped   chan struct{}   // closed when the pump goroutine returns
	finished sync.Once
}

// naLive is the editor run started last, kept outside the model: after a
// panic Bubble Tea returns no model, and runProgram still stops it
// (naStopLive). Only one run is live at a time.
var naLive struct {
	sync.Mutex
	e *naEditor
}

// startNAEditor writes task to task.md in a fresh 0700 temp folder and runs
// the editor on it in a cols×rows PTY. The command is Listen's: re-arm it
// after every naEditorOutputMsg until naEditorExitMsg. A command that cannot
// start ends the run at once through naEditorExitMsg (StartErr); the error
// is for a temp file rex could not write.
func startNAEditor(spec naEditorSpec, task string, cols, rows int, gen int64) (*naEditor, tea.Cmd, error) {
	argv := spec.Argv
	if naEditorOverride != nil {
		argv = naEditorOverride
	}
	if len(argv) == 0 {
		return nil, nil, errors.New("no editor command")
	}
	cols, rows = max(cols, 1), max(rows, 1)
	dir, err := os.MkdirTemp("", "rex-task-")
	if err != nil {
		return nil, nil, err
	}
	path := filepath.Join(dir, "task.md")
	if err := writePrivate(path, task); err != nil {
		_ = os.RemoveAll(dir)
		return nil, nil, err
	}
	before, err := naStampOf(path)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, nil, err
	}
	argv = append(slices.Clip(argv), path)
	e := &naEditor{
		Gen: gen, Term: vt10x.New(vt10x.WithSize(cols, rows), vt10x.WithRuneWidth(runeCols)),
		dir: dir, path: path, before: before,
		out: make(chan struct{}, 1), exit: make(chan naEditExit, 1),
		done: make(chan struct{}), pumped: make(chan struct{}),
	}
	naLive.Lock()
	naLive.e = e
	naLive.Unlock()
	cmd := exec.Command(argv[0], argv[1:]...) //nolint:gosec,noctx // G204: vim from PATH, or the tests' fake editor; noctx: it runs until it exits or Kill.

	cmd.Env = append(os.Environ(), "TERM="+naEditorTERM)
	if kv := naColorFGBG(os.Getenv, naHostBG); kv != "" {
		cmd.Env = append(cmd.Env, kv)
	}
	e.start = time.Now()
	con, err := console.Start(cmd, uint16(cols), uint16(rows)) //nolint:gosec // G115: the box is bounded by the terminal size, far below 65536.
	if err != nil {
		e.exit <- naEditExit{StartErr: err}
		close(e.pumped)
		return e, e.Listen(), nil //nolint:nilerr // reported as StartErr through naEditorExitMsg
	}
	e.con, e.proc = con, cmd.Process
	go e.pump()
	return e, e.Listen(), nil
}

// pump reads the editor's output until the PTY hangs up (EOF, or EIO on
// Linux; any read error ends it), then reaps the editor, closes the console
// and sends the exit. It owns the console's Close.
func (e *naEditor) pump() {
	defer close(e.pumped)
	var scan naOSCScan
	buf := make([]byte, 32<<10)
	for {
		n, err := e.con.Read(buf)
		if n > 0 {
			_, _ = e.Term.Write(buf[:n])
			r, ok := scan.Feed(buf[:n])
			e.mu.Lock()
			e.drew = true
			if ok {
				e.report = r
			}
			e.mu.Unlock()
			select {
			case e.out <- struct{}{}:
			default: // a repaint is already due
			}
		}
		if err != nil {
			break
		}
	}
	e.reap.Lock()
	werr := e.con.Wait()
	e.exited = true
	e.reap.Unlock()
	elapsed := time.Since(e.start)
	e.mu.Lock()
	drew := e.drew
	e.mu.Unlock()
	_ = e.con.Close()
	x := naExitOf(werr)
	x.Elapsed, x.Drew = elapsed, drew
	e.exit <- x
}

// naExitOf reads Wait's error: an exit status, or a signal (ExitCode is -1
// after one).
// shortcut: on Windows an outside kill exits with a plain code (taskkill /F gives 1; WaitStatus.Signaled is always false) and reads as Back, upgrade if Windows ever reports how a process ended.
func naExitOf(err error) naEditExit {
	var ee *exec.ExitError
	switch {
	case err == nil:
		return naEditExit{}
	case errors.As(err, &ee):
		return naEditExit{Code: ee.ExitCode(), Signaled: ee.ExitCode() < 0}
	}
	return naEditExit{Code: -1}
}

// Listen waits for the next repaint or the exit. Repaints in a burst
// arrive as one message (attachCoalesceWindow, as the attach popup batches).
// After Finish it returns nil.
func (e *naEditor) Listen() tea.Cmd {
	return func() tea.Msg {
		select {
		case <-e.done:
			return nil
		default:
		}
		select {
		case <-e.done:
			return nil
		case x := <-e.exit:
			return naEditorExitMsg{Gen: e.Gen, Exit: x}
		case <-e.out:
			t := time.NewTimer(attachCoalesceWindow)
			defer t.Stop()
			select {
			case <-t.C:
			case <-e.done:
				return nil
			}
			select {
			case <-e.out: // drawn by this repaint too
			default:
			}
			return naEditorOutputMsg{Gen: e.Gen}
		}
	}
}

// Report is the editor's last mode report; Mode is "" before the first.
func (e *naEditor) Report() naEditReport {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.report
}

// BracketedPaste tells whether the editor turned bracketed paste on
// (DECSET 2004), so a paste goes to it wrapped as a real terminal sends it.
func (e *naEditor) BracketedPaste() bool {
	e.Term.Lock()
	defer e.Term.Unlock()
	return e.Term.Mode()&vt10x.ModeBracketedPaste != 0
}

// Write sends keys or a paste to the editor.
func (e *naEditor) Write(b []byte) error {
	if e.con == nil || len(b) == 0 {
		return nil
	}
	_, err := e.con.Write(b)
	return err
}

// Resize gives the editor a cols×rows screen. A size under 1×1 is ignored.
func (e *naEditor) Resize(cols, rows int) {
	if cols < 1 || rows < 1 {
		return
	}
	e.Term.Resize(cols, rows)
	if e.con != nil {
		_ = e.con.Resize(uint16(cols), uint16(rows)) //nolint:gosec // G115: the box is bounded by the terminal size, far below 65536.
	}
}

// Kill kills the editor and everything it started. Its exit still arrives
// as naEditorExitMsg. Safe to call more than once, and after the exit.
func (e *naEditor) Kill() {
	if e.con == nil {
		return
	}
	if !e.reap.TryLock() {
		// The pump is in Wait: the editor closed its terminal and may run
		// on. os.Process will not signal it once Wait has reaped it.
		_ = e.proc.Kill()
		return
	}
	defer e.reap.Unlock()
	if !e.exited {
		_ = e.con.KillTree()
	}
}

// Finish ends the run: it kills an editor still running (the page closed),
// stops the listener, applies naOutcome to x and always removes the temp
// folder. text is task.md's text whenever the editor wrote it, sanitized
// with trailing newlines dropped, unless the outcome is naEditBack: the
// task stays, so the file is not read. Only naEditNext means the task
// becomes it; naStopEditor keeps it after a kill. A text that is refused
// (binary, or over naEditorMax) gives naEditFailed and why. err is set
// exactly when out is naEditFailed.
func (e *naEditor) Finish(x naEditExit) (text string, out naEditOutcome, err error) {
	e.Kill()
	e.finished.Do(func() {
		if e.done != nil {
			close(e.done)
		}
	})
	defer func() { _ = os.RemoveAll(e.dir) }()
	naLive.Lock()
	if naLive.e == e { // a finished run needs no stop at exit
		naLive.e = nil
	}
	naLive.Unlock()
	after, _ := naStampOf(e.path) // a missing file reads as written, and its read fails
	out = naOutcome(x, e.before, after)
	if out != naEditBack && naWritten(e.before, after) {
		b, err := readCapped(e.path, naEditorMax)
		if err != nil {
			return "", naEditFailed, err
		}
		if spawnctx.IsBinary(string(b)) {
			return "", naEditFailed, naErr{msg: "the edited task looks like binary data, not text: it was not kept"}
		}
		text = strings.TrimRight(spawnctx.Sanitize(string(b)), "\n")
	}
	switch {
	case out != naEditFailed:
		return text, out, nil
	case x.StartErr != nil:
		return text, out, x.StartErr
	case x.Signaled:
		return text, out, errNAKilled
	}
	return text, out, errNAQuitAtOnce
}
