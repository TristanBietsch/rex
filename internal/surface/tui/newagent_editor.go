package tui

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/hinshun/vt10x"

	"github.com/tristanbietsch/rex/internal/features/spawnctx"
	"github.com/tristanbietsch/rex/internal/runtime/console"
)

// The task step's editor run: the user's editor on a local PTY in the rex
// TUI process (never the daemon), its screen kept in a vt10x terminal that
// the page draws in a box. task.md lives in a fresh 0700 temp folder that
// is removed when the run ends, on every path. rex cannot see which command
// quit the editor, so the exit code, the file's stamp, the time it ran and
// whether it drew anything decide the outcome (naOutcome).

// naEditorSpec is the editor command for the task box, without the file.
// Vim marks vim or nvim, which get rex's flags and report their mode.
type naEditorSpec struct {
	Argv []string
	Vim  bool
}

// naEditorOverride, when set, replaces the whole command before the file
// path. Tests point it at the test binary (the fake editor in main_test.go).
var naEditorOverride []string

// naGUIEditors open a window instead of running in the terminal (matched on
// the command's base name); the box runs vim, else vi, in their place.
var naGUIEditors = []string{"code", "cursor", "windsurf", "subl", "zed", "mate", "gedit", "open"}

// naVimScript is one Ex line for vim 9 and Neovim 0.10+ (both have the
// ModeChanged event; older editors skip it and keep their own status line).
// It turns off vim's showmode, ruler and status line and, on every mode
// change and cursor move, writes "ESC ] 7502 ; mode=<mode()> :
// pos=<line>,<col> BEL" to the terminal: echoraw in vim, the stderr channel
// in Neovim, whose UI forwards it. execute keeps endif out of the autocmd,
// which would take the rest of the line as its command.
const naVimScript = `if exists('##ModeChanged') | set noshowmode noruler laststatus=0 | execute 'autocmd ModeChanged,CursorMoved,CursorMovedI * call ' . (has('nvim') ? 'chansend(v:stderr, ' : 'echoraw(') . 'printf("\e]7502;mode=%s:pos=%d,%d\x07", mode(), line("."), col("."))' . ')' | endif`

// naVimArgs follow a vim or nvim command: open on the last line in insert
// mode at its end, wrap at word boundaries, no "~" rows past the text, and
// the mode report.
var naVimArgs = []string{"+", "+startinsert!", "-c", "setlocal linebreak", "-c", `set fillchars+=eob:\ `, "-c", naVimScript}

// errNANoVim is the editor error on Windows when $EDITOR names no terminal
// editor and vim is not on PATH (notepad has no terminal UI).
var errNANoVim = errors.New("vim is not on PATH; set EDITOR to a terminal editor")

// naEditorFor is the task box's command for $EDITOR (editor), split on
// white space and run directly, never through a shell. An empty $EDITOR, or
// a GUI editor, gives vim when lookPath finds it, else vi (an error on
// Windows). vim and nvim get naVimArgs.
func naEditorFor(editor string, lookPath func(string) (string, error), goos string) (naEditorSpec, error) {
	argv := strings.Fields(editor)
	if len(argv) == 0 || slices.Contains(naGUIEditors, naBase(argv[0], goos)) {
		if _, err := lookPath("vim"); err == nil {
			argv = []string{"vim"}
		} else if goos == "windows" {
			return naEditorSpec{}, errNANoVim
		} else {
			argv = []string{"vi"}
		}
	}
	spec := naEditorSpec{Argv: argv}
	if b := naBase(argv[0], goos); b == "vim" || b == "nvim" {
		spec.Vim = true
		spec.Argv = append(slices.Clip(argv), naVimArgs...)
	}
	return spec, nil
}

// naBase is a command's base name; on Windows, lower case without its
// extension (Code.exe is code).
func naBase(arg, goos string) string {
	b := filepath.Base(arg)
	if goos == "windows" {
		b = strings.ToLower(strings.TrimSuffix(b, filepath.Ext(b)))
	}
	return b
}

// naEditReport is the editor's last OSC 7502 report: Mode is vim's raw
// mode() value (draw it only through a fixed mapping), Line and Col the
// cursor.
type naEditReport struct {
	Mode      string
	Line, Col int
}

const (
	// naOSCIntro starts a mode report.
	naOSCIntro = "\x1b]7502;"
	// naOSCMax bounds a report (introducer, payload and terminator) and so
	// the bytes carried between reads. Longer sequences are dropped.
	naOSCMax = 256
)

// naOSCScan reads mode reports from the editor's output, which arrives in
// chunks that can split a sequence. Modelled on the daemon's OSC 7501
// reader (internal/daemon/adapter/osc_status.go).
type naOSCScan struct {
	carry []byte // an unfinished sequence from earlier reads, <= naOSCMax
}

// Feed scans the next chunk and returns the last complete report in it,
// counting a sequence started in an earlier chunk.
func (s *naOSCScan) Feed(b []byte) (naEditReport, bool) {
	data := b
	if len(s.carry) > 0 {
		data = append(append(make([]byte, 0, len(s.carry)+len(b)), s.carry...), b...)
	}
	s.carry = s.carry[:0]
	var last naEditReport
	found := false
	for {
		i := bytes.Index(data, []byte(naOSCIntro))
		if i < 0 {
			s.carry = append(s.carry, naIntroTail(data)...)
			return last, found
		}
		rest := data[i+len(naOSCIntro):]
		payload, n, status := naScanPayload(rest)
		switch status {
		case naOSCComplete:
			if r, ok := naParseReport(string(payload)); ok {
				last, found = r, true
			}
			data = rest[n:]
		case naOSCNeedMore:
			s.carry = append(s.carry, data[i:]...)
			return last, found
		case naOSCDrop: // resume after the introducer
			data = rest
		}
	}
}

// naOSCStatus is how far naScanPayload got.
type naOSCStatus int

const (
	naOSCComplete naOSCStatus = iota
	naOSCNeedMore
	naOSCDrop
)

// naScanPayload reads one report body from s, the bytes after the
// introducer, ended by BEL or ST. It returns the payload and the bytes used
// with the terminator; naOSCNeedMore when s ends inside a sequence that
// still fits naOSCMax; naOSCDrop when it is too long or another escape cuts
// in.
func naScanPayload(s []byte) (payload []byte, consumed int, status naOSCStatus) {
	limit := naOSCMax - len(naOSCIntro)
	for i, b := range s {
		if i >= limit {
			return nil, 0, naOSCDrop
		}
		switch b {
		case 0x07:
			return s[:i], i + 1, naOSCComplete
		case 0x1b:
			if i+1 == len(s) {
				return nil, 0, naOSCNeedMore // maybe the first byte of ST
			}
			if s[i+1] == '\\' {
				return s[:i], i + 2, naOSCComplete
			}
			return nil, 0, naOSCDrop
		}
	}
	if len(s) >= limit {
		return nil, 0, naOSCDrop
	}
	return nil, 0, naOSCNeedMore
}

// naIntroTail is the longest suffix of data that begins the introducer: the
// only bytes worth carrying when no sequence started.
func naIntroTail(data []byte) []byte {
	for n := min(len(naOSCIntro)-1, len(data)); n > 0; n-- {
		if string(data[len(data)-n:]) == naOSCIntro[:n] {
			return data[len(data)-n:]
		}
	}
	return nil
}

// naParseReport reads "mode=<m>:pos=<line>,<col>". A payload without a
// mode is no report.
func naParseReport(p string) (naEditReport, bool) {
	var r naEditReport
	for _, f := range strings.Split(p, ":") {
		k, v, _ := strings.Cut(f, "=")
		switch k {
		case "mode":
			r.Mode = v
		case "pos":
			l, c, _ := strings.Cut(v, ",")
			r.Line, _ = strconv.Atoi(l)
			r.Col, _ = strconv.Atoi(c)
		}
	}
	return r, r.Mode != ""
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

// naIno is the inode number in fi's Stat_t, 0 where Sys has none (Windows).
// Reflection reads it without a build-tagged file per platform.
func naIno(fi os.FileInfo) uint64 {
	v := reflect.ValueOf(fi.Sys())
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return 0
	}
	if f := v.Elem().FieldByName("Ino"); f.IsValid() && f.CanUint() {
		return f.Uint()
	}
	return 0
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
// one that quit at once (a GUI editor that forked and returned).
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
	case x.Elapsed < naQuickExit && !x.Drew:
		return naEditFailed
	}
	return naEditBack
}

// The editor's own failures, shown after "✗ editor: ".
var (
	errNAQuitAtOnce = errors.New("it quit at once; set EDITOR to a terminal editor")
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
	dir    string          // the 0700 temp folder; Finish removes it
	path   string          // dir/task.md
	before naStamp         // task.md as rex wrote it
	start  time.Time

	mu     sync.Mutex
	report naEditReport // the last mode report
	drew   bool         // the editor has written to the terminal
	exited bool         // Wait returned: Kill must not signal a reaped group

	out      chan struct{}   // a repaint is due (at most one pending)
	exit     chan naEditExit // the run's end, sent once
	done     chan struct{}   // closed by Finish: listeners stop
	pumped   chan struct{}   // closed when the pump goroutine returns
	finished sync.Once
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
		Gen: gen, Term: vt10x.New(vt10x.WithSize(cols, rows)),
		dir: dir, path: path, before: before,
		out: make(chan struct{}, 1), exit: make(chan naEditExit, 1),
		done: make(chan struct{}), pumped: make(chan struct{}),
	}
	cmd := exec.Command(argv[0], argv[1:]...) //nolint:gosec,noctx // G204: $EDITOR is the user's own program; noctx: it runs until it exits or Kill.
	e.start = time.Now()
	con, err := console.Start(cmd, uint16(cols), uint16(rows)) //nolint:gosec // G115: the box is bounded by the terminal size, far below 65536.
	if err != nil {
		e.exit <- naEditExit{StartErr: err}
		close(e.pumped)
		return e, e.Listen(), nil //nolint:nilerr // reported as StartErr through naEditorExitMsg
	}
	e.con = con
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
	werr := e.con.Wait()
	elapsed := time.Since(e.start)
	e.mu.Lock()
	e.exited = true
	drew := e.drew
	e.mu.Unlock()
	_ = e.con.Close()
	x := naExitOf(werr)
	x.Elapsed, x.Drew = elapsed, drew
	e.exit <- x
}

// naExitOf reads Wait's error: an exit status, or a signal (ExitCode is -1
// after one).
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
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.exited {
		_ = e.con.KillTree()
	}
}

// Finish ends the run: it kills an editor still running (the page closed),
// stops the listener, applies naOutcome to x and always removes the temp
// folder. text is task.md's text whenever the editor wrote it, sanitized
// with trailing newlines dropped, whatever the outcome: only naEditNext
// means the task becomes it. A text that is refused (binary, or over
// naEditorMax) gives naEditFailed and why. err is set exactly when out is
// naEditFailed.
func (e *naEditor) Finish(x naEditExit) (text string, out naEditOutcome, err error) {
	e.Kill()
	e.finished.Do(func() {
		if e.done != nil {
			close(e.done)
		}
	})
	defer func() { _ = os.RemoveAll(e.dir) }()
	after, _ := naStampOf(e.path) // a missing file reads as written, and its read fails
	out = naOutcome(x, e.before, after)
	if naWritten(e.before, after) {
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
