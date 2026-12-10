package notify

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/catalog/settings"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// fakePoster records notes.
type fakePoster struct{ notes chan Note }

func (f *fakePoster) Post(n Note) (string, error) { f.notes <- n; return "fake", nil }

// sessions is a fake session table for lookup.
type sessions struct {
	mu sync.Mutex
	m  map[string]protocol.SessionSummary
}

func (s *sessions) set(sum protocol.SessionSummary) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[sum.ID] = sum
}

func (s *sessions) get(id string) (protocol.SessionSummary, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sum, ok := s.m[id]
	return sum, ok
}

func allOn() Config {
	return Config{Enabled: true, Events: map[Kind]bool{KindInput: true, KindReview: true, KindDone: true, KindFailed: true, KindCrashed: true}}
}

func newTest(t *testing.T, c Config) (*Notifier, *sessions, *fakePoster) {
	t.Helper()
	ss := &sessions{m: map[string]protocol.SessionSummary{}}
	fp := &fakePoster{notes: make(chan Note, 16)}
	n := New(fp, ss.get)
	n.settle = 5 * time.Millisecond
	n.Configure(c)
	t.Cleanup(n.Close)
	return n, ss, fp
}

func next(t *testing.T, fp *fakePoster) Note {
	t.Helper()
	select {
	case n := <-fp.notes:
		return n
	case <-time.After(2 * time.Second):
		t.Fatal("no note posted")
		return Note{}
	}
}

func none(t *testing.T, fp *fakePoster, wait time.Duration) {
	t.Helper()
	select {
	case n := <-fp.notes:
		t.Fatalf("unexpected note %+v", n)
	case <-time.After(wait):
	}
}

func sum(id string, st protocol.State, reason string) protocol.SessionSummary {
	return protocol.SessionSummary{ID: id, ShortID: id[:4], Slug: "slug-" + id, State: st, WaitReason: reason}
}

func TestKindOf(t *testing.T) {
	cases := map[Kind]protocol.SessionSummary{
		KindInput:   sum("aaaa1", protocol.StateNeedsInput, protocol.WaitInput),
		KindReview:  sum("aaaa2", protocol.StateNeedsInput, protocol.WaitReview),
		KindDone:    sum("aaaa3", protocol.StateDone, ""),
		KindFailed:  sum("aaaa4", protocol.StateFailed, ""),
		KindCrashed: sum("aaaa5", protocol.StateCrashed, ""),
		"":          sum("aaaa6", protocol.StateWorking, ""),
	}
	for want, s := range cases {
		require.Equal(t, want, KindOf(s), s.ID)
	}
	require.Equal(t, KindInput, KindOf(sum("aaaa7", protocol.StateNeedsInput, "")), "no hooks: input")
}

func TestNotifier_StateThenReasonMakesOneReviewNote(t *testing.T) {
	n, ss, fp := newTest(t, allOn())
	s := sum("abcd1", protocol.StateWorking, "")
	n.Seed(s)
	s.State = protocol.StateNeedsInput
	ss.set(s)
	n.Changed(s.ID)
	s.WaitReason = protocol.WaitReview
	ss.set(s)
	n.Changed(s.ID)

	note := next(t, fp)
	require.Equal(t, "rex · slug-abcd1", note.Title)
	require.Equal(t, "Finished its turn\nrex attach abcd", note.Body)
	require.False(t, note.Urgent)
	none(t, fp, 50*time.Millisecond)
}

func TestNotifier_OncePerKindAndReArmsAfterWorking(t *testing.T) {
	n, ss, fp := newTest(t, allOn())
	s := sum("abcd1", protocol.StateNeedsInput, protocol.WaitInput)
	s.LastLine = "Allow \x1b[1mgit push\x1b[0m?"
	ss.set(s)
	n.Changed(s.ID)
	note := next(t, fp)
	require.True(t, note.Urgent)
	require.True(t, strings.HasPrefix(note.Body, "Needs your input: Allow"), note.Body)

	n.Changed(s.ID) // same kind again: silent
	none(t, fp, 50*time.Millisecond)

	s.State, s.WaitReason = protocol.StateWorking, ""
	ss.set(s)
	n.Changed(s.ID)
	none(t, fp, 30*time.Millisecond)
	s.State, s.WaitReason = protocol.StateNeedsInput, protocol.WaitInput
	ss.set(s)
	n.Changed(s.ID)
	next(t, fp)
}

// A reason learned late (input, then review in the same wait) does not
// notify twice; review then input (a question after the turn) does.
func TestNotifier_LateReviewIsTheSameWait(t *testing.T) {
	n, ss, fp := newTest(t, allOn())
	s := sum("abcd1", protocol.StateNeedsInput, "")
	ss.set(s)
	n.Changed(s.ID)
	next(t, fp)
	s.WaitReason = protocol.WaitReview
	ss.set(s)
	n.Changed(s.ID)
	none(t, fp, 50*time.Millisecond)
	s.WaitReason = protocol.WaitInput
	ss.set(s)
	n.Changed(s.ID)
	require.True(t, strings.HasPrefix(next(t, fp).Body, "Needs your input"))
}

// A turn shorter than the settle time is never seen working; Rearm keeps
// its end from being taken for the same wait.
func TestNotifier_RearmCoversShortTurns(t *testing.T) {
	n, ss, fp := newTest(t, allOn())
	s := sum("abcd1", protocol.StateNeedsInput, protocol.WaitInput)
	ss.set(s)
	n.Changed(s.ID)
	next(t, fp)
	n.Rearm(s.ID) // working, then review before the settle time
	s.WaitReason = protocol.WaitReview
	ss.set(s)
	n.Changed(s.ID)
	require.Equal(t, "Finished its turn\nrex attach abcd", next(t, fp).Body)
}

func TestNotifier_SeedDoesNotNotify(t *testing.T) {
	n, ss, fp := newTest(t, allOn())
	s := sum("abcd1", protocol.StateFailed, "")
	ss.set(s)
	n.Seed(s)
	n.Changed(s.ID)
	none(t, fp, 50*time.Millisecond)
}

func TestNotifier_FilterOffAndQuiet(t *testing.T) {
	c := allOn()
	c.Events[KindDone] = false
	n, ss, fp := newTest(t, c)
	s := sum("abcd1", protocol.StateDone, "")
	ss.set(s)
	n.Changed(s.ID)
	none(t, fp, 50*time.Millisecond)

	off := allOn()
	off.Enabled = false
	n.Configure(off)
	f := sum("abcd2", protocol.StateFailed, "")
	ss.set(f)
	n.Changed(f.ID)
	none(t, fp, 50*time.Millisecond)

	quiet := allOn()
	quiet.QuietOn, quiet.QuietFrom, quiet.QuietTo = true, 0, 0 // set below
	now := time.Now()
	m := now.Hour()*60 + now.Minute()
	quiet.QuietFrom, quiet.QuietTo = m, (m+2)%1440
	n.Configure(quiet)
	c2 := sum("abcd3", protocol.StateCrashed, "")
	ss.set(c2)
	n.Changed(c2.ID)
	none(t, fp, 50*time.Millisecond)
}

func TestConfig_QuietCrossesMidnight(t *testing.T) {
	c := Config{QuietOn: true, QuietFrom: 22 * 60, QuietTo: 7 * 60}
	at := func(h, m int) time.Time { return time.Date(2026, 1, 1, h, m, 0, 0, time.Local) }
	require.True(t, c.quiet(at(23, 0)))
	require.True(t, c.quiet(at(3, 0)))
	require.False(t, c.quiet(at(7, 0)))
	require.False(t, c.quiet(at(12, 0)))
	day := Config{QuietOn: true, QuietFrom: 9 * 60, QuietTo: 17 * 60}
	require.True(t, day.quiet(at(9, 0)))
	require.False(t, day.quiet(at(17, 0)))
}

func TestNotifier_FleetGapFoldsEvents(t *testing.T) {
	c := allOn()
	c.Gap = 150 * time.Millisecond
	n, ss, fp := newTest(t, c)
	mk := func(id string, st protocol.State) protocol.SessionSummary {
		s := sum(id, st, "")
		s.Fleet = "mgr-docs"
		return s
	}
	first := mk("aaaa1", protocol.StateDone)
	ss.set(first)
	n.Changed(first.ID)
	note := next(t, fp)
	require.Equal(t, "rex · slug-aaaa1", note.Title)
	require.Equal(t, "mgr-docs", note.Subtitle)
	require.Equal(t, "fleet:mgr-docs", note.Group)

	for _, s := range []protocol.SessionSummary{mk("bbbb1", protocol.StateFailed), mk("cccc1", protocol.StateDone)} {
		ss.set(s)
		n.Changed(s.ID)
	}
	none(t, fp, 60*time.Millisecond) // inside the gap
	folded := next(t, fp)
	require.Equal(t, "rex · mgr-docs", folded.Title)
	// The two settle on their own timers, so either may be named first.
	require.True(t, strings.HasPrefix(folded.Body, "2 updates: "), folded.Body)
	require.Contains(t, folded.Body, "slug-bbbb1 failed")
	require.Contains(t, folded.Body, "slug-cccc1 done")
	require.True(t, folded.Urgent)
}

func TestCompose_NamesAtMostFive(t *testing.T) {
	var held []entry
	for _, id := range []string{"a0001", "a0002", "a0003", "a0004", "a0005", "a0006", "a0007"} {
		s := sum(id, protocol.StateDone, "")
		s.Fleet = "f"
		held = append(held, entry{id: id, kind: KindDone, sum: s})
	}
	note := compose("fleet:f", held)
	require.True(t, strings.HasPrefix(note.Body, "7 updates: "), note.Body)
	require.True(t, strings.HasSuffix(note.Body, " · +2 more"), note.Body)
}

func TestReason_FailedExitCode(t *testing.T) {
	code := 3
	s := sum("abcd1", protocol.StateFailed, "")
	s.ExitCode = &code
	require.Equal(t, "Failed (exit 3)", reason(entry{kind: KindFailed, sum: s}))
	s.Name = "Auth fix"
	require.Equal(t, "Auth fix", label(s))
}

func TestConfigFrom_Settings(t *testing.T) {
	st := settings.NewStore()
	require.NoError(t, st.Set("notify_desktop", true))
	require.NoError(t, st.Set("notify_events", "failed, input"))
	require.NoError(t, st.Set("notify_quiet_hours", "22:00-7:30"))
	require.NoError(t, st.Set("notify_gap", 30))
	c := ConfigFrom(st)
	require.True(t, c.Enabled)
	require.Equal(t, map[Kind]bool{KindInput: true, KindFailed: true}, c.Events)
	require.True(t, c.QuietOn)
	require.Equal(t, 22*60, c.QuietFrom)
	require.Equal(t, 7*60+30, c.QuietTo)
	require.Equal(t, 30*time.Second, c.Gap)

	def := ConfigFrom(settings.NewStore())
	require.False(t, def.Enabled)
	require.Len(t, def.Events, 5)
	require.False(t, def.QuietOn)
}

// TestDetect covers backend choice per system.
func TestDetect(t *testing.T) {
	none := func(string) (string, error) { return "", errors.New("not found") }
	brew := func(p string) (string, error) {
		if p == "/opt/homebrew/bin/terminal-notifier" {
			return p, nil
		}
		return "", errors.New("not found")
	}
	ns := func(p string) (string, error) {
		if p == "notify-send" {
			return "/usr/bin/notify-send", nil
		}
		return "", errors.New("not found")
	}
	require.Equal(t, []string{"osascript"}, detect("darwin", none, nil).Backends())
	require.Equal(t, []string{"terminal-notifier", "osascript"}, detect("darwin", brew, nil).Backends())
	require.Equal(t, []string{"notify-send"}, detect("linux", ns, nil).Backends())
	require.Empty(t, detect("linux", none, nil).Backends())
	require.Empty(t, detect("windows", ns, nil).Backends())

	_, err := detect("linux", none, nil).Post(Note{})
	require.ErrorIs(t, err, ErrNoBackend)
}

// TestPost_FallsBackToNextBackend: a failing terminal-notifier hands over
// to osascript.
func TestPost_FallsBackToNextBackend(t *testing.T) {
	var calls []string
	run := func(_ context.Context, path string, args ...string) error {
		calls = append(calls, path)
		if strings.HasSuffix(path, "terminal-notifier") {
			return errors.New("boom")
		}
		return nil
	}
	look := func(p string) (string, error) { return "/x/" + base(p), nil }
	p := detect("darwin", look, run)
	got, err := p.Post(Note{Title: "rex · a", Body: "b"})
	require.NoError(t, err)
	require.Equal(t, "osascript", got)
	require.Equal(t, []string{"/x/terminal-notifier", "/usr/bin/osascript"}, calls)
}

func base(p string) string { return p[strings.LastIndex(p, "/")+1:] }

// TestBackendArgs pins the command lines: text only ever as arguments.
func TestBackendArgs(t *testing.T) {
	n := Note{Group: "fleet:mgr", Title: `rex · say "hi"`, Subtitle: "mgr", Body: "a <b> & c", Urgent: true}
	require.Equal(t, []string{
		"-e", "on run argv",
		"-e", "display notification (item 2 of argv) with title (item 1 of argv) subtitle (item 3 of argv)",
		"-e", "end run",
		`rex · say "hi"`, "a <b> & c", "mgr",
	}, osascriptArgs(n))
	require.Equal(t, []string{"-title", `rex · say "hi"`, "-message", "a <b> & c", "-group", "rex-fleet:mgr", "-subtitle", "mgr"},
		terminalNotifierArgs(n))
	require.Equal(t, []string{"-a", "rex", "-u", "critical", "-h", "string:x-canonical-private-synchronous:rex-fleet:mgr",
		"--", `rex · say "hi"`, "mgr\na &lt;b&gt; &amp; c"}, notifySendArgs(n))
}
