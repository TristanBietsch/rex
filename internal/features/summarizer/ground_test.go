package summarizer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tristanbietsch/rex/internal/daemon/state"
	"github.com/tristanbietsch/rex/internal/wire/protocol"
)

// prReviewScreen is a typical Claude Code frame from a PR review session.
// It names none of the files, tasks or numbers of the invented lines below.
const prReviewScreen = `⏺ Bash(gh pr view 412 --json title,files)
  ⎿  {"title":"Add retry to the sync job","files":[{"path":"app/sync/retry.ts"}]}
⏺ Read(app/sync/retry.ts)
  ⎿  Read 88 lines
⏺ The retry loop never resets the backoff after a success. Fixing that now.
⏺ Update(app/sync/retry.ts)
  ⎿  Updated app/sync/retry.ts with 3 additions and 1 removal`

// inventedLines are real board descriptions from sessions doing PR work. None
// of their files, tasks or numbers existed; several copy the old few-shot
// examples of the prompt.
var inventedLines = []string{
	"Editing api/webhooks.go to verify Stripe signatures, 11 of 14 handlers done",
	"Invoice rounding fixed and the tax helper refactored; 46 of 48 tests pass; now editing the refund handler",
	"Editing go vet ./... to fix the build: 1 of 1 failures left in build.spec.txt",
	"Editing job lists: listsJobs, 1 of 1 jobs done",
}

func TestGrounded_RejectsInventedLines(t *testing.T) {
	in := Input{Task: "review PR 412", Text: prReviewScreen}
	for _, line := range inventedLines {
		require.False(t, grounded(line, in), line)
	}
}

func TestGrounded_AcceptsLinesFromTheScreen(t *testing.T) {
	in := Input{Task: "review PR 412", Text: prReviewScreen}
	for _, line := range []string{
		"Editing app/sync/retry.ts to reset the backoff after a success",
		"Reviewing PR 412 — retry loop never resets the backoff",
		"Done: backoff reset added to retry.ts",
		"Waiting: approve the edit",
		"Running gh pr view 412",
		"Waiting: Approve the edit — Fixing the retry loop",   // capitalized clause starts
		"Editing app/sync/retry.ts to reset the backoff aft…", // cut by Clean
		"Reading app/sync/retry.ts — Update…",
	} {
		require.True(t, grounded(line, in), line)
	}
}

func TestEnoughText(t *testing.T) {
	require.False(t, enoughText(""))
	require.False(t, enoughText("  >  \n"))
	require.False(t, enoughText("? shortcuts"))
	require.True(t, enoughText("running go test"))
}

// No prompt carries concrete example content the model can copy.
func TestPrompts_NoCopyableExamples(t *testing.T) {
	banned := []string{"stripe", "invoice", "webhook", "tax helper", "refund", "rounding",
		"billing", "dark mode", "pnpm", "changelog", "release branch", "handlers", ".go", ".ts", "of 14", "48"}
	for _, kind := range []Kind{KindActivity, KindProgress} {
		for _, d := range promptDetails {
			p, err := BuildPrompt(kind, Input{Task: "t", State: protocol.StateWorking, Text: "screen"}, d)
			require.NoError(t, err)
			all := strings.ToLower(p.System + p.User)
			for _, b := range banned {
				require.NotContains(t, all, b, "%s/%s", kind, d)
			}
		}
	}
}

func TestSummarize_DropsInventedLine(t *testing.T) {
	for _, line := range inventedLines {
		f := newFakeOllama(t, func(_ int, w http.ResponseWriter) bool {
			_, _ = io.WriteString(w, `{"response":"`+line+`"}`)
			return true
		})
		w := New(Config{BaseURL: f.srv.URL, Model: "m"}, state.NewStore(), uniqueTranscript(nil, nil))
		for _, kind := range []Kind{KindActivity, KindProgress} {
			got, err := w.Summarize(context.Background(), kind,
				Input{Tool: "claude", Task: "review PR 412", State: protocol.StateWorking, Text: prReviewScreen})
			require.NoError(t, err)
			require.Empty(t, got, line)
		}
	}
}

func TestSummarize_ShortScreenSkipsModel(t *testing.T) {
	f := newFakeOllama(t, nil)
	w := New(Config{BaseURL: f.srv.URL, Model: "m"}, state.NewStore(), uniqueTranscript(nil, nil))
	got, err := w.Summarize(context.Background(), KindActivity, Input{Task: "t", Text: "> "})
	require.NoError(t, err)
	require.Empty(t, got)
	require.Equal(t, 0, f.count())
}

// The worker never stores an invented line (it stores the last screen line
// instead), and a near-empty screen costs no model call.
func TestWorker_InventedLineNotStored(t *testing.T) {
	f := newFakeOllama(t, func(_ int, w http.ResponseWriter) bool {
		_, _ = io.WriteString(w, `{"response":"`+inventedLines[0]+`"}`)
		return true
	})
	st, _ := newTestStoreWithSession("sess-aaaa")
	cfg := Defaults()
	cfg.BaseURL, cfg.MinInterval = f.srv.URL, 0
	w := New(cfg, st, transcriptStub(prReviewScreen))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = w.Start(ctx) }()
	w.Channel() <- "sess-aaaa"
	require.Eventually(t, func() bool { return f.count() >= 1 }, 2*time.Second, 10*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	sess, _ := st.Get("sess-aaaa")
	require.NotContains(t, sess.Summary().Description, "Stripe")
	require.Equal(t, "Updated app/sync/retry.ts with 3 additions and 1 removal", sess.Summary().Description)
}

// describe runs one worker request for screen against a model that answers
// reply, and returns the description that was stored.
func describe(t *testing.T, screen, reply string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"response": reply})
	}))
	defer srv.Close()
	st, sess := newTestStoreWithSession("sess-grnd")
	cfg := Defaults()
	cfg.BaseURL = srv.URL
	w := New(cfg, st, transcriptStub(screen))
	w.handle(context.Background(), sess.ID, pendingReq{since: time.Now()})
	return sess.Summary().Description
}

func recordedScreen(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/grounding/worker.txt")
	require.NoError(t, err)
	return string(raw)
}

// A rejected reply stores the newest screen line, not nothing.
func TestWorker_UngroundedReplyFallsBackToLastLine(t *testing.T) {
	screen := recordedScreen(t)
	for name, reply := range map[string]string{
		"copied example": "Waiting: approve the release branch, the changelog and version bump commits and all 48 tests pass",
		"unseen file":    "Reading internal/engine/retry.go",
		"unseen name":    "Running Stripe checks",
		"unseen count":   "Running go test — 3 failures",
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, "Bash(go test ./internal/engine/...)", describe(t, screen, reply))
		})
	}
}

func TestWorker_GroundedReplyIsKept(t *testing.T) {
	screen := recordedScreen(t)
	for _, reply := range []string{
		"Running go test ./internal/engine/...",
		"Searching internal/engine for retry — found 4 files",
		"Reading docs/engine.md, then testing the engine",
	} {
		require.Equal(t, reply, describe(t, screen, reply))
	}
}

func TestWorker_ShortScreenSkipsModel(t *testing.T) {
	f := newFakeOllama(t, nil)
	st, _ := newTestStoreWithSession("sess-aaaa")
	cfg := Defaults()
	cfg.BaseURL, cfg.MinInterval = f.srv.URL, 0
	w := New(cfg, st, transcriptStub("? shortcuts"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = w.Start(ctx) }()
	w.Channel() <- "sess-aaaa"
	time.Sleep(100 * time.Millisecond)
	require.Equal(t, 0, f.count())
}
