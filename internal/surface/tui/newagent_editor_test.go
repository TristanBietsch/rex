package tui

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/catalog/settings"
	"github.com/tristanbietsch/rex/internal/catalog/theme"
)

// naPath fakes exec.LookPath with the programs in have.
func naPath(have ...string) func(string) (string, error) {
	return func(name string) (string, error) {
		for _, h := range have {
			if h == name {
				return "/usr/bin/" + name, nil
			}
		}
		return "", exec.ErrNotFound
	}
}

// The box always runs vim with rex's flags, whatever $EDITOR says.
func TestNAEditorFor(t *testing.T) {
	t.Setenv("EDITOR", "nano")
	spec, err := naEditorFor(naPath("vim", "nano"))
	require.NoError(t, err)
	require.Equal(t, []string{"vim", "+", "+startinsert!",
		"-c", "setlocal linebreak", "-c", `set fillchars+=eob:\ `, "-c", naVimScript, "-c", "echo ''"}, spec.Argv)

	_, err = naEditorFor(naPath("vi", "nano"))
	require.EqualError(t, err, "vim is not on PATH; install vim to write the task")
}

// The script is one Ex line that only acts on a vim with ModeChanged and
// echoraw (Neovim has the event but not the function), and reports through
// echoraw.
func TestNAVimScript(t *testing.T) {
	require.NotContains(t, naVimScript, "\n")
	require.True(t, strings.HasPrefix(naVimScript, "if exists('##ModeChanged') && exists('*echoraw') |"), naVimScript)
	require.True(t, strings.HasSuffix(naVimScript, "| endif"), naVimScript)
	for _, want := range []string{
		"set noshowmode noruler laststatus=0",
		"ModeChanged,CursorMoved,CursorMovedI",
		"call echoraw(printf(",
		`\e]7502;mode=%s:pos=%d,%d\x07`, "mode()", `line(".")`, `col(".")`,
	} {
		require.Contains(t, naVimScript, want)
	}
	require.NotContains(t, naVimScript, "nvim")
}

// The production argv, run headless: vim installs the mode report and
// turns off showmode; Neovim (installed as vim on some systems) gets
// neither, so it raises no E117 and keeps its own status line. Each editor
// is skipped when it is not on PATH.
func TestNAEditorVimHeadless(t *testing.T) {
	for _, tc := range []struct {
		bin   []string
		check string
	}{
		{[]string{"vim", "-Nu", "NONE", "-i", "NONE", "-es"},
			`execute exists("#ModeChanged#*") && !&showmode ? "qa!" : "cq!"`},
		{[]string{"nvim", "--headless", "-u", "NONE", "-i", "NONE"},
			`execute exists("#ModeChanged#*") || !&showmode ? "cq!" : "qa!"`},
	} {
		t.Run(tc.bin[0], func(t *testing.T) {
			if _, err := exec.LookPath(tc.bin[0]); err != nil {
				t.Skip(tc.bin[0] + " is not on PATH")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			args := append(slices.Clone(tc.bin[1:]), naVimArgs...)
			task := t.TempDir() + "/task.md"
			require.NoError(t, os.WriteFile(task, []byte("fix the bug\n"), 0o600))
			args = append(args, "-c", "doautocmd ModeChanged", "-c", tc.check, task)
			out, err := exec.CommandContext(ctx, tc.bin[0], args...).CombinedOutput()
			require.NoError(t, err, string(out))
			require.NotContains(t, string(out), "E117")
		})
	}
}

func TestNAOSCScan(t *testing.T) {
	t.Run("one report", func(t *testing.T) {
		var s naOSCScan
		r, ok := s.Feed([]byte("text\x1b]7502;mode=i:pos=5,61\x07more"))
		require.True(t, ok)
		require.Equal(t, naEditReport{Mode: "i", Line: 5, Col: 61}, r)
	})
	t.Run("split over two reads", func(t *testing.T) {
		var s naOSCScan
		_, ok := s.Feed([]byte("text\x1b]7502;mode=n:po"))
		require.False(t, ok)
		r, ok := s.Feed([]byte("s=2,3\x07"))
		require.True(t, ok)
		require.Equal(t, naEditReport{Mode: "n", Line: 2, Col: 3}, r)
	})
	t.Run("split inside the introducer and the ST", func(t *testing.T) {
		var s naOSCScan
		_, ok := s.Feed([]byte("text\x1b]75"))
		require.False(t, ok)
		_, ok = s.Feed([]byte("02;mode=v:pos=1,1\x1b"))
		require.False(t, ok)
		r, ok := s.Feed([]byte("\\"))
		require.True(t, ok)
		require.Equal(t, naEditReport{Mode: "v", Line: 1, Col: 1}, r)
	})
	t.Run("two reports, the last wins", func(t *testing.T) {
		var s naOSCScan
		r, ok := s.Feed([]byte("\x1b]7502;mode=i:pos=1,1\x07x\x1b]7502;mode=n:pos=9,4\x07"))
		require.True(t, ok)
		require.Equal(t, naEditReport{Mode: "n", Line: 9, Col: 4}, r)
	})
	t.Run("unterminated is dropped, not kept", func(t *testing.T) {
		var s naOSCScan
		long := "\x1b]7502;mode=i:pos=" + strings.Repeat("1", 300-len("\x1b]7502;mode=i:pos="))
		_, ok := s.Feed([]byte(long))
		require.False(t, ok)
		require.LessOrEqual(t, len(s.carry), 256)
		_, ok = s.Feed([]byte(long))
		require.False(t, ok)
		require.LessOrEqual(t, len(s.carry), 256)
		r, ok := s.Feed([]byte("\x1b]7502;mode=i:pos=2,2\x07"))
		require.True(t, ok, "a report after the junk is read")
		require.Equal(t, naEditReport{Mode: "i", Line: 2, Col: 2}, r)
	})
}

func TestNAOutcome(t *testing.T) {
	t0 := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	before := naStamp{Size: 8, Mod: t0, Ino: 7}
	changed := naStamp{Size: 12, Mod: t0.Add(time.Second), Ino: 7}
	cases := []struct {
		name  string
		x     naEditExit
		after naStamp
		want  naEditOutcome
	}{
		{":wq", naEditExit{Code: 0, Elapsed: 2 * time.Second, Drew: true}, changed, naEditNext},
		{":q", naEditExit{Code: 0, Elapsed: 2 * time.Second, Drew: true}, before, naEditBack},
		{":cq after a write", naEditExit{Code: 1}, changed, naEditBack},
		{":cq", naEditExit{Code: 1}, before, naEditBack},
		{"signaled", naEditExit{Code: -1, Signaled: true, Elapsed: 2 * time.Second, Drew: true}, changed, naEditFailed},
		{"failed to start", naEditExit{StartErr: exec.ErrNotFound}, before, naEditFailed},
		{"quit at once", naEditExit{Code: 0, Elapsed: 200 * time.Millisecond}, before, naEditFailed},
		{"quick write", naEditExit{Code: 0, Elapsed: 200 * time.Millisecond}, changed, naEditNext},
		{"quick :q after drawing", naEditExit{Code: 0, Elapsed: 200 * time.Millisecond, Drew: true}, before, naEditBack},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, naOutcome(c.x, before, c.after))
		})
	}
}

// naRunEditor drives the editor's listener as Bubble Tea would, re-arming it
// after every repaint, until the exit message. onDraw runs after the first
// repaint.
func naRunEditor(t *testing.T, e *naEditor, cmd tea.Cmd, onDraw func()) naEditExit {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		got := make(chan tea.Msg, 1)
		go func() { got <- cmd() }()
		select {
		case msg := <-got:
			switch msg := msg.(type) {
			case naEditorOutputMsg:
				require.Equal(t, e.Gen, msg.Gen)
				if onDraw != nil {
					onDraw()
					onDraw = nil
				}
				cmd = e.Listen()
			case naEditorExitMsg:
				require.Equal(t, e.Gen, msg.Gen)
				return msg.Exit
			default:
				t.Fatalf("unexpected message %#v", msg)
			}
		case <-deadline:
			e.Kill()
			t.Fatal("the editor did not exit")
		}
	}
}

// naFakeEditor makes the test binary the task editor, in mode (see
// fakeEditor in main_test.go), until the test ends. A race-enabled child
// would sleep a second before exiting (GORACE atexit_sleep_ms defaults to
// 1000) and so never quit "at once"; the child gets no sleep.
func naFakeEditor(t *testing.T, mode string) {
	t.Helper()
	exe, err := os.Executable()
	require.NoError(t, err)
	old := naEditorOverride
	naEditorOverride = []string{exe}
	t.Cleanup(func() { naEditorOverride = old })
	t.Setenv("REX_FAKE_EDITOR", mode)
	t.Setenv("GORACE", strings.TrimSpace(os.Getenv("GORACE")+" atexit_sleep_ms=0"))
}

func TestNAEditorRun(t *testing.T) {
	cases := []struct {
		mode    string
		text    string
		out     naEditOutcome
		errText string
		report  naEditReport
	}{
		{mode: "write", text: "edited task", out: naEditNext, report: naEditReport{Mode: "i", Line: 5, Col: 61}},
		{mode: "quit", out: naEditBack},
		{mode: "cq", out: naEditBack},
		{mode: "instant", out: naEditFailed, errText: "it quit at once"},
		{mode: "hang", out: naEditFailed, errText: "it was killed by a signal"},
		{mode: "binary", out: naEditFailed, errText: "the edited task looks like binary data, not text: it was not kept"},
		{mode: "big", out: naEditFailed, errText: "the edited text is over 1.0 MB"},
		{mode: "binary-cq", out: naEditBack}, // :cq goes back, whatever it wrote
	}
	for _, c := range cases {
		t.Run(c.mode, func(t *testing.T) {
			if runtime.GOOS == "windows" && (c.mode == "hang" || c.mode == "instant") {
				t.Skip("Windows: a kill exits with a plain code (see naExitOf) and ConPTY draws on its own (see naOutcome), so neither reads as failed")
			}
			naFakeEditor(t, c.mode)
			e, cmd, err := startNAEditor(naEditorSpec{Argv: []string{"vim"}}, "old task", 80, 24, 7)
			require.NoError(t, err)
			require.Equal(t, int64(7), e.Gen)
			info, err := os.Stat(e.dir)
			require.NoError(t, err)
			if runtime.GOOS != "windows" { // Windows has no Unix mode bits: a folder reads as 0777
				require.Equal(t, os.FileMode(0o700), info.Mode().Perm())
			}

			var onDraw func()
			if c.mode == "hang" {
				onDraw = e.Kill
			}
			x := naRunEditor(t, e, cmd, onDraw)
			<-e.pumped // the pump has ended: nothing outlives the test

			text, out, err := e.Finish(x)
			require.Equal(t, c.out, out, "exit %+v", x)
			require.Equal(t, c.text, text)
			if c.errText == "" {
				require.NoError(t, err)
			} else {
				require.EqualError(t, err, c.errText)
			}
			require.Equal(t, c.report, e.Report())
			_, err = os.Stat(e.dir)
			require.True(t, os.IsNotExist(err), "temp folder left behind: %v", err)
		})
	}
}

// A command that cannot start reports through the exit message, and the
// folder still goes away.
func TestNAEditorStartFails(t *testing.T) {
	e, cmd, err := startNAEditor(naEditorSpec{Argv: []string{"rex-no-such-editor"}}, "old task", 80, 24, 3)
	require.NoError(t, err)
	x := naRunEditor(t, e, cmd, nil)
	require.Error(t, x.StartErr)
	text, out, err := e.Finish(x)
	require.Empty(t, text)
	require.Equal(t, naEditFailed, out)
	require.ErrorIs(t, err, x.StartErr)
	_, err = os.Stat(e.dir)
	require.True(t, os.IsNotExist(err))
}

// Finish before the editor exits (the page closed) kills it, keeps nothing
// it did not write and removes the folder; the pump then ends.
func TestNAEditorFinishWhileRunning(t *testing.T) {
	naFakeEditor(t, "hang")
	e, cmd, err := startNAEditor(naEditorSpec{Argv: []string{"vim"}}, "old task", 80, 24, 1)
	require.NoError(t, err)
	got := make(chan tea.Msg, 1)
	go func() { got <- cmd() }()
	require.IsType(t, naEditorOutputMsg{}, <-got)
	require.NoError(t, e.Write([]byte("ignored")))
	e.Resize(60, 10)
	cols, rows := e.Term.Size()
	require.Equal(t, []int{60, 10}, []int{cols, rows})

	text, out, _ := e.Finish(naEditExit{})
	require.Empty(t, text)
	require.Equal(t, naEditFailed, out)
	<-e.pumped
	_, err = os.Stat(e.dir)
	require.True(t, os.IsNotExist(err))
	require.Nil(t, e.Listen()(), "a finished editor's listener returns at once")
}

// An editor that closed its terminal but runs on leaves the pump in Wait,
// holding reap: Kill still ends it, through os.Process.
func TestNAEditorKillDuringWait(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ConPTY keeps the terminal open until the editor exits, so the pump never reaches Wait early")
	}
	naFakeEditor(t, "detach")
	e, cmd, err := startNAEditor(naEditorSpec{Argv: []string{"vim"}}, "old task", 80, 24, 1)
	require.NoError(t, err)
	x := naRunEditor(t, e, cmd, func() {
		require.Eventually(t, func() bool {
			if e.reap.TryLock() {
				e.reap.Unlock()
				return false
			}
			return true
		}, 5*time.Second, time.Millisecond, "the pump never reached Wait")
		e.Kill()
	})
	<-e.pumped
	require.True(t, x.Signaled, "exit %+v", x)
	_, out, err := e.Finish(x)
	require.Equal(t, naEditFailed, out)
	require.ErrorIs(t, err, errNAKilled)
}

// naNoColorFGBG removes COLORFGBG from the environment until the test ends.
func naNoColorFGBG(t *testing.T) {
	t.Helper()
	t.Setenv("COLORFGBG", "")
	require.NoError(t, os.Unsetenv("COLORFGBG"))
}

// vim's COLORFGBG: one rex inherited reaches vim unchanged; else the auto
// theme's boot answer; else none. Starting the editor never asks the
// terminal anything.
func TestNAEditorColorFGBG(t *testing.T) {
	oldBG, oldQuery := naHostBG, hasDarkBackground
	t.Cleanup(func() { naHostBG, hasDarkBackground = oldBG, oldQuery })
	hasDarkBackground = func() bool { t.Error("the editor asked the terminal"); return true }

	for _, c := range []struct {
		name      string
		inherited string // rex's own COLORFGBG; "" for none
		bg        naBackground
		want      string // vim's COLORFGBG; "unset" when it has none
	}{
		{"inherited is kept as it is", "7;3", naBGDark, "7;3"},
		{"auto theme found dark", "", naBGDark, "15;0"},
		{"auto theme found light", "", naBGLight, "0;15"},
		{"nothing known", "", naBGUnknown, "unset"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.inherited != "" {
				t.Setenv("COLORFGBG", c.inherited)
			} else {
				naNoColorFGBG(t)
			}
			naHostBG = c.bg
			naFakeEditor(t, "env")

			e, cmd, err := startNAEditor(naEditorSpec{Argv: []string{"vim"}}, "old task", 80, 24, 1)
			require.NoError(t, err)
			x := naRunEditor(t, e, cmd, nil)
			<-e.pumped
			text, out, err := e.Finish(x)
			require.NoError(t, err)
			require.Equal(t, naEditNext, out)
			require.Equal(t, c.want, text)
		})
	}
}

// vim draws to rex's vt10x screen, an xterm-like terminal, not to the one
// rex runs in: it gets naEditorTERM (xterm-256color; dumb under TestMain)
// whatever rex's own TERM is, so it turns on bracketed paste and sends the
// keys vt10x expects.
func TestNAEditorTerm(t *testing.T) {
	require.Equal(t, "dumb", naEditorTERM, "TestMain's value, unlike every host below")
	for _, host := range []string{"tmux-256color", "xterm-ghostty", ""} {
		t.Run("host "+host, func(t *testing.T) {
			if host == "" {
				t.Setenv("TERM", "")
				require.NoError(t, os.Unsetenv("TERM"))
			} else {
				t.Setenv("TERM", host)
			}
			naFakeEditor(t, "term")
			e, cmd, err := startNAEditor(naEditorSpec{Argv: []string{"vim"}}, "old task", 80, 24, 1)
			require.NoError(t, err)
			x := naRunEditor(t, e, cmd, nil)
			<-e.pumped
			text, out, err := e.Finish(x)
			require.NoError(t, err)
			require.Equal(t, naEditNext, out)
			require.Equal(t, naEditorTERM, text)
		})
	}
}

// RunWith's boot sequence (bootTermLight, then naBackgroundFor) sends no
// query beyond the auto theme's own: none when the theme is not auto or
// COLORFGBG answers, one when the auto theme has to ask.
func TestNABootBackground(t *testing.T) {
	oldQuery := hasDarkBackground
	t.Cleanup(func() { hasDarkBackground = oldQuery })
	queries := 0
	query := func(dark bool) { hasDarkBackground = func() bool { queries++; return dark } }
	store := func(name string) *settings.Store {
		s := settings.NewStore()
		require.NoError(t, s.Set("theme", name))
		return s
	}
	boot := func(s *settings.Store) naBackground { return naBackgroundFor(s, bootTermLight(s)) }

	naNoColorFGBG(t)
	query(true)
	require.Equal(t, naBGUnknown, boot(store("paper")))
	require.Equal(t, naBGUnknown, boot(settings.NewStore()))
	require.Equal(t, naBGUnknown, boot(nil))
	require.Zero(t, queries, "a theme other than auto never asks")

	require.Equal(t, naBGDark, boot(store(theme.AutoName)))
	query(false)
	require.Equal(t, naBGLight, boot(store(theme.AutoName)))
	require.Equal(t, 2, queries, "only the auto theme's own query")

	t.Setenv("COLORFGBG", "0;15")
	require.Equal(t, naBGLight, boot(store(theme.AutoName)))
	require.Equal(t, 2, queries, "COLORFGBG answers without a query")
}
