package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jimutt/spov/internal/opencode/contract"
	"github.com/jimutt/spov/internal/store"
)

// A compaction goes to OpenCode's compaction route of the person's
// conversation with the caller's id and the delivery, never to the
// prompt route, and the act is recorded with who asked.
//
// @decision(DL-260)
func TestACompactionIsRelayedOnItsOwnRoute(t *testing.T) {
	f := newSteerFixture(t, "ses_1", "ses_later")
	got, err := f.svc.Compact(context.Background(), f.p, f.sess.ID, CompactRequest{ID: "msg_compact1"})
	if err != nil {
		t.Fatal(err)
	}
	calls := f.calls()
	if len(calls) != 1 || !strings.HasSuffix(calls[0].path, "/api/session/ses_1/compact") {
		t.Fatalf("the sandbox saw %+v", calls)
	}
	if calls[0].body["id"] != "msg_compact1" || calls[0].body["delivery"] != DeliverySteer || len(calls[0].body) != 2 {
		t.Errorf("sent %v", calls[0].body)
	}
	if got != (Compaction{ID: "msg_compact1", Conversation: "ses_1", Delivery: DeliverySteer}) {
		t.Errorf("compaction = %+v", got)
	}
	marks := markersOn(t, f.svc, f.sess, MarkerCompacted)
	if len(marks) != 1 || !strings.Contains(marks[0].Text, "msg_compact1") || !strings.Contains(marks[0].Text, f.p.UserID) {
		t.Errorf("markers = %+v", marks)
	}

	queued, err := f.svc.Compact(context.Background(), f.p, f.sess.ID, CompactRequest{Delivery: DeliveryQueue, Conversation: "ses_later"})
	if err != nil {
		t.Fatal(err)
	}
	calls = f.calls()
	if last := calls[len(calls)-1]; !strings.HasSuffix(last.path, "/api/session/ses_later/compact") || last.body["delivery"] != DeliveryQueue || last.body["id"] != nil {
		t.Errorf("a queued compaction sent %+v", last)
	}
	if queued.ID != "msg_minted_by_the_sandbox" {
		t.Errorf("an unminted compaction's id is %q, want the sandbox's", queued.ID)
	}
}

// A compaction needs a conversation to compact, so with none it is a
// conflict and opens nothing; it is refused where a message is, and its
// fields are checked before the sandbox is reached.
//
// @decision(DL-260)
func TestACompactionIsRefusedBeforeTheSandbox(t *testing.T) {
	empty := newSteerFixture(t)
	if _, err := empty.svc.Compact(context.Background(), empty.p, empty.sess.ID, CompactRequest{}); !errors.Is(err, ErrNoConversation) {
		t.Errorf("with no conversation: %v", err)
	}
	if calls := empty.calls(); len(calls) != 0 {
		t.Errorf("the sandbox saw %+v", calls)
	}

	blocked := newSteerFixtureAt(t, store.JobBlocked, "ses_1")
	if _, err := blocked.svc.Compact(context.Background(), blocked.p, blocked.sess.ID, CompactRequest{}); !errors.Is(err, ErrJobNotSteerable) {
		t.Errorf("on a blocked job: %v", err)
	}

	f := newSteerFixture(t, "ses_1")
	for _, req := range []CompactRequest{
		{Delivery: "later"},
		{ID: "not-a-message-id"},
		{ID: "msg_" + strings.Repeat("x", MaxMessageIDBytes)},
		{Conversation: "ses_of_another_session"},
	} {
		if _, err := f.svc.Compact(context.Background(), f.p, f.sess.ID, req); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("%+v: %v", req, err)
		}
	}
	if calls := f.calls(); len(calls) != 0 {
		t.Errorf("the sandbox saw %+v", calls)
	}
}

// Asking for a compaction is a person's act, so it keeps a session from
// counting as idle.
//
// @decision(DL-260) @decision(DL-215)
func TestACompactionCountsAsActivity(t *testing.T) {
	if slices.Contains(recorderMarkers, MarkerCompacted) {
		t.Error("the compaction marker is one of recorderMarkers")
	}
}

// What S-CP1 measured OpenCode 2.4.4 storing and sending for a manual
// compaction, with the summary shortened.
const (
	aCompactionSummary = "## Objective\n- Say hello.\n"
	storedCompleted    = `{"type":"compaction","id":"msg_c1","time":{"created":1},"status":"completed","reason":"manual","summary":"## Objective\n- Say hello.\n","cost":0}`
	storedFailed       = `{"type":"compaction","id":"msg_c2","time":{"created":1},"status":"failed","reason":"auto","error":{"type":"compaction.failed","message":"Compaction summary did not match the required template"},"cost":0}`
	storedRunning      = `{"type":"compaction","id":"msg_c3","time":{"created":1},"status":"running","reason":"manual","summary":""}`
)

// A stored compaction message says how it ended, with a completed one's
// summary as its text and a failed one's error, and a running one draws
// nothing; other messages keep their text.
//
// @decision(DL-262)
func TestAStoredCompactionSaysHowItEnded(t *testing.T) {
	for _, c := range []struct {
		raw, text string
		want      *CompactionInfo
	}{
		{storedCompleted, strings.TrimSpace(aCompactionSummary), &CompactionInfo{Status: CompactionCompleted, Reason: "manual"}},
		{storedFailed, "", &CompactionInfo{Status: CompactionFailed, Reason: "auto", Error: "Compaction summary did not match the required template"}},
		{storedRunning, "", nil},
		{`{"type":"compaction","status":"completed","reason":"sometimes","summary":"s"}`, "s", &CompactionInfo{Status: CompactionCompleted}},
		{`not json`, "", nil},
	} {
		v := messageViewOf(store.Message{OpenCodeID: "msg_c", Role: compactionRole, Raw: []byte(c.raw)})
		if v.Text != c.text || (v.Compaction == nil) != (c.want == nil) || (c.want != nil && *v.Compaction != *c.want) {
			t.Errorf("%s: text %q, compaction %+v", c.raw, v.Text, v.Compaction)
		}
	}
	plain := messageViewOf(store.Message{OpenCodeID: "msg_a", Role: "assistant", Text: "hello", Raw: []byte(`{"type":"assistant","summary":"x"}`)})
	if plain.Text != "hello" || plain.Compaction != nil {
		t.Errorf("an assistant message became %+v", plain)
	}
}

// The frames that end a compaction carry how it ended on the log, and a
// completed one's summary as its text; nothing else does.
//
// @decision(DL-262)
func TestTheLogSaysHowACompactionEnded(t *testing.T) {
	ended := store.Event{Source: store.SourceOpenCode, Name: eventCompactionEnded, Text: "ignored", Raw: contract.Event(t, eventCompactionEnded, 3,
		`{"sessionID":"ses_1","reason":"manual","model":{"id":"m","providerID":"p","variant":"default"},"text":"## Objective\n- Say hello.\n"}`)}
	info, text, ok := storedCompaction(ended)
	if !ok || *info != (CompactionInfo{Status: CompactionCompleted, Reason: "manual"}) || text != strings.TrimSpace(aCompactionSummary) {
		t.Errorf("ended: %+v %q %v", info, text, ok)
	}
	failed := store.Event{Source: store.SourceOpenCode, Name: eventCompactionFailed, Raw: contract.Event(t, eventCompactionFailed, 4,
		`{"sessionID":"ses_1","reason":"manual","inputID":"msg_c2","error":{"type":"compaction.failed","message":"`+strings.Repeat("e", MaxCompactionError+50)+`"},"cost":0}`)}
	info, text, ok = storedCompaction(failed)
	if !ok || info.Status != CompactionFailed || len(info.Error) != MaxCompactionError || text != "" {
		t.Errorf("failed: %+v %q %v", info, text, ok)
	}
	started := store.Event{Source: store.SourceOpenCode, Name: "session.compaction.started", Raw: contract.Event(t, "session.compaction.started", 2,
		`{"sessionID":"ses_1","reason":"manual","inputID":"msg_c2"}`)}
	spov := store.Event{Source: store.SourceSpov, Name: eventCompactionEnded, Raw: ended.Raw}
	for _, ev := range []store.Event{started, spov} {
		if _, _, ok := storedCompaction(ev); ok {
			t.Errorf("%s from %s read as a compaction's end", ev.Name, ev.Source)
		}
	}
}

// The browser hides the compaction marker and draws the two frames that
// end a compaction by these names; a rename on either side would show
// the marker as a seam or the end as a raw event.
//
// @decision(DL-260) @decision(DL-262)
func TestTheCompactionNamesMatchTheBrowser(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "lib", "timeline.ts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"` + MarkerCompacted + `"`,
		`CompactionEnded = "` + eventCompactionEnded + `"`,
		`CompactionFailed = "` + eventCompactionFailed + `"`,
	} {
		if !strings.Contains(string(src), want) {
			t.Errorf("web/src/lib/timeline.ts does not declare %s", want)
		}
	}
}
