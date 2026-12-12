//go:build integration

package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jimutt/spov/internal/git"
	"github.com/jimutt/spov/internal/opencode"
)

// probeSummary fills in the template OpenCode 2.4.4's compaction prompt
// asks for.
const probeSummary = "## Objective\n- Say hello.\n\n## Requirements\n- (none)\n\n## Decisions\n- (none)\n\n" +
	"## Work State\n### Completed\n- Said hello.\n\n### Active\n- (none)\n\n### Blocked\n- (none)\n\n" +
	"## Next Move\n1. (none)\n\n## Relevant Files\n- (none)\n\n## Important Context\n- PROBE-SUMMARY\n"

// compactModel is an OpenAI-compatible fake that answers a compaction
// request with probeSummary while summarise is set, and every other
// request "ok".
type compactModel struct {
	*httptest.Server
	summarise atomic.Bool
	// slow holds a compaction's answer back, so a message can be sent
	// while it runs.
	slow atomic.Bool
	mu   sync.Mutex
	// asked is every request's body, in order.
	asked []string
}

// carrying is the last request whose body holds want, or "".
func (m *compactModel) carrying(want string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.asked) - 1; i >= 0; i-- {
		if strings.Contains(m.asked[i], want) {
			return m.asked[i]
		}
	}
	return ""
}

func newCompactModel(t *testing.T) *compactModel {
	t.Helper()
	m := &compactModel{}
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"data":[{"id":"m","object":"model"}]}`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		m.mu.Lock()
		m.asked = append(m.asked, string(raw))
		m.mu.Unlock()
		reply := "ok"
		if m.summarise.Load() && strings.Contains(string(raw), "<template>") {
			reply = probeSummary
			if m.slow.Load() {
				time.Sleep(2 * time.Second)
			}
		}
		content, _ := json.Marshal(reply)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","created":0,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":`+string(content)+`},"finish_reason":"stop"}]}`+"\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(m.Close)
	return m
}

// TestIntegrationSCP1Compact is spike S-CP1: spov's compaction request
// (compactBody at compactURL) against the pinned OpenCode binary, with a
// fake model, once failing (a summary that misses OpenCode's template)
// and once completing. It records the frames a manual compaction sends
// and the message it stores, which DL-262's projections read, and that
// the request's id is the stored message's. Local, no Modal, no key;
// re-run on an OpenCode bump.
//
// @decision(DL-260) @decision(DL-262)
func TestIntegrationSCP1Compact(t *testing.T) {
	if os.Getenv("SPOV_PROBE") == "" && os.Getenv("SPOV_PROBE_OPENCODE") == "" {
		t.Skip("set SPOV_PROBE=1 to run against a local OpenCode binary")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	bin := probeBinary(ctx, t)

	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := git.Command(ctx, repo, nil, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	model := newCompactModel(t)
	conn := startProbeServerWith(ctx, t, bin, model.URL, repo, "")
	if _, err := opencode.NewClient(conn.URL, conn.Password).WaitHealthy(ctx, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	frames := captureFrames(ctx, t, conn)
	run := &spikeRun{t: t, ctx: ctx, conn: conn, start: time.Now()}
	id, err := createConversation(ctx, conn, repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := setConversationModel(ctx, conn, id, "probe/m"); err != nil {
		t.Fatal(err)
	}
	run.id = id

	if code, out := run.do(http.MethodPost, "/prompt", map[string]any{
		"id": spikeMsgID(), "text": "say hello", "resume": true, "delivery": "steer",
	}); code >= 300 {
		t.Fatalf("prompt: %d %s", code, out)
	}
	if !probeWait(ctx, func() bool { return frames.count(id, "session.execution.succeeded") >= 1 }) {
		t.Fatalf("the first turn never ended:\n%s", frames.summary())
	}

	compact := func(ending string, turns int) (string, []capturedFrame) {
		t.Helper()
		mark := len(frames.snapshot())
		minted := spikeMsgID()
		body, err := json.Marshal(compactBody(minted, DeliverySteer))
		if err != nil {
			t.Fatal(err)
		}
		answer, err := sandboxPostJSON(ctx, conn, compactURL(conn, id), body)
		if err != nil {
			t.Fatalf("compact: %v", err)
		}
		t.Logf("RESULT compact answer: %s", clip(string(answer), 300))
		if got := promptedID(answer, ""); got != minted {
			t.Errorf("the answer's id is %q, want the minted %q", got, minted)
		}
		if !probeWait(ctx, func() bool {
			return frames.count(id, ending) >= 1 && frames.count(id, "session.execution.succeeded") >= turns
		}) {
			t.Fatalf("the compaction never reached %s:\n%s", ending, frames.summary())
		}
		var names []string
		var mine []capturedFrame
		for _, f := range frames.snapshot()[mark:] {
			if f.Session == id {
				names = append(names, f.Name)
				mine = append(mine, f)
				if strings.HasPrefix(f.Name, "session.compaction.") && f.Name != "session.compaction.delta" || f.Name == "session.inbox.enqueued" {
					t.Logf("RESULT frame %s", clip(string(f.Raw), 500))
				}
			}
		}
		t.Logf("RESULT frames after the request: %s", strings.Join(names, " -> "))
		for _, want := range []string{"session.inbox.enqueued", "session.compaction.started", ending} {
			if !contains(names, want) {
				t.Errorf("no %s after the request", want)
			}
		}
		return minted, mine
	}
	stored := func(msgID string) map[string]any {
		t.Helper()
		code, raw := run.do(http.MethodGet, "/message", nil)
		if code != http.StatusOK {
			t.Fatalf("messages: %d %s", code, raw)
		}
		var page struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			t.Fatal(err)
		}
		for _, m := range page.Data {
			if m["id"] == msgID {
				out, _ := json.Marshal(m)
				t.Logf("RESULT stored message: %s", clip(string(out), 600))
				return m
			}
		}
		t.Fatalf("no message %s was stored", msgID)
		return nil
	}

	failedID, _ := compact("session.compaction.failed", 2)
	if m := stored(failedID); m["type"] != "compaction" || m["status"] != "failed" || m["reason"] != "manual" {
		t.Errorf("the failed compaction is stored as %v", m)
	}

	model.summarise.Store(true)
	doneID, mine := compact("session.compaction.ended", 3)
	m := stored(doneID)
	if m["type"] != "compaction" || m["status"] != "completed" || m["reason"] != "manual" {
		t.Errorf("the completed compaction is stored as %v", m)
	}
	summary, _ := m["summary"].(string)
	if !strings.Contains(summary, "PROBE-SUMMARY") {
		t.Errorf("the stored summary is %q", clip(summary, 200))
	}
	// The browser keeps the id for a retry after an answer it could not
	// read: the same id again must not compact a second time.
	again, err := json.Marshal(compactBody(doneID, DeliverySteer))
	if err != nil {
		t.Fatal(err)
	}
	before := frames.count(id, "session.compaction.started")
	answer, retryErr := sandboxPostJSON(ctx, conn, compactURL(conn, id), again)
	t.Logf("RESULT the same id again: %v %s", retryErr, clip(string(answer), 300))
	time.Sleep(2 * time.Second)
	if n := frames.count(id, "session.compaction.started"); n != before {
		t.Errorf("the same id again started %d more compactions", n-before)
	}
	for _, f := range mine {
		if f.Name != "session.compaction.ended" {
			continue
		}
		var frame struct {
			Data struct {
				Text string `json:"text"`
			} `json:"data"`
		}
		if json.Unmarshal(f.Raw, &frame) != nil || strings.TrimSpace(frame.Data.Text) != strings.TrimSpace(summary) {
			t.Errorf("the ended frame's text is not the stored summary: %q", clip(frame.Data.Text, 200))
		}
	}

	// A person's message sent while a compaction runs, as the composer
	// sends one (steer): OpenCode holds it until the compaction ends,
	// then delivers it in the same execution and answers it from the
	// compacted context.
	// A turn first, so the compaction has something new to summarise.
	turnsSoFar := frames.count(id, "session.execution.succeeded")
	if code, out := run.do(http.MethodPost, "/prompt", map[string]any{
		"id": spikeMsgID(), "text": "say more", "resume": true, "delivery": "steer",
	}); code >= 300 {
		t.Fatalf("prompt: %d %s", code, out)
	}
	if !probeWait(ctx, func() bool { return frames.count(id, "session.execution.succeeded") > turnsSoFar }) {
		t.Fatalf("the turn before the slow compaction never ended:\n%s", frames.summary())
	}
	model.slow.Store(true)
	startedBefore := frames.count(id, "session.compaction.started")
	endedBefore := frames.count(id, "session.compaction.ended")
	turnsBefore := frames.count(id, "session.execution.succeeded")
	held := spikeMsgID()
	slowBody, err := json.Marshal(compactBody(spikeMsgID(), DeliverySteer))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sandboxPostJSON(ctx, conn, compactURL(conn, id), slowBody); err != nil {
		t.Fatalf("compact: %v", err)
	}
	if !probeWait(ctx, func() bool { return frames.count(id, "session.compaction.started") > startedBefore }) {
		t.Fatalf("the slow compaction never started:\n%s", frames.summary())
	}
	code, out := run.do(http.MethodPost, "/prompt", map[string]any{
		"id": held, "text": "PROBE-HELD-MESSAGE", "resume": true, "delivery": DeliverySteer,
	})
	t.Logf("RESULT a message during the compaction: %d %s", code, clip(string(out), 200))
	if code >= 300 {
		t.Fatalf("the message was refused")
	}
	if !probeWait(ctx, func() bool {
		return frames.count(id, "session.compaction.ended") > endedBefore && frames.count(id, "session.execution.succeeded") > turnsBefore
	}) {
		for _, f := range frames.snapshot() {
			if f.Session == id && f.Name == "session.compaction.failed" {
				t.Logf("failed: %s", clip(string(f.Raw), 400))
			}
		}
		t.Fatalf("the compaction or the message's turn never ended:\n%s", frames.summary())
	}
	var order []string
	for _, f := range frames.snapshot() {
		if f.Session != id {
			continue
		}
		var frame struct {
			Data struct {
				InboxID string `json:"inboxID"`
			} `json:"data"`
		}
		_ = json.Unmarshal(f.Raw, &frame)
		switch {
		case frame.Data.InboxID == held:
			order = append(order, f.Name+"(message)")
		case f.Name == "session.compaction.started" || f.Name == "session.compaction.ended" || f.Name == "session.execution.succeeded":
			order = append(order, f.Name)
		}
	}
	t.Logf("RESULT order: %s", strings.Join(order[len(order)-min(len(order), 8):], " -> "))
	delivered, ended := -1, -1
	for i, n := range order {
		if n == "session.inbox.delivered(message)" && delivered < 0 {
			delivered = i
		}
		if n == "session.compaction.ended" {
			ended = i
		}
	}
	if delivered < 0 || delivered < ended {
		t.Errorf("the held message was delivered at %d, the compaction ended at %d", delivered, ended)
	}
	asked := model.carrying("PROBE-HELD-MESSAGE")
	if !strings.Contains(asked, "PROBE-SUMMARY") {
		t.Error("the held message did not reach the model with the compacted context")
	}
	t.Logf("RESULT the held message's request still quotes the turn before the compaction: %v", strings.Contains(asked, "say more"))
	if code, raw := run.do(http.MethodGet, "/message", nil); code == http.StatusOK {
		t.Logf("RESULT the held message is stored: %v", strings.Contains(string(raw), held))
	}
}

// snapshot is a copy of the frames captured so far.
func (c *capturedFrames) snapshot() []capturedFrame {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]capturedFrame(nil), c.all...)
}
