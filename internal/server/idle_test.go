package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jimutt/spov/internal/auth"
	"github.com/jimutt/spov/internal/sandbox"
	"github.com/jimutt/spov/internal/store"
)

// idleClock is one clock for the Service and the memory store, moved by
// hand.
type idleClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *idleClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *idleClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// idleFixture is a running interactive session whose idle timeout is
// the fixture's default, ten minutes.
type idleFixture struct {
	*apiFixture
	clock *idleClock
	id    string
	seq   int64
}

func newIdleFixture(t *testing.T, adjust func(*Deps)) *idleFixture {
	t.Helper()
	clock := &idleClock{t: time.Now().UTC().Truncate(time.Second)}
	f := newAPIFixtureWith(t, func(d *Deps) {
		d.Now = clock.now
		d.Store.(*store.Memory).Now = clock.now
		if adjust != nil {
			adjust(d)
		}
	})
	id := f.create(repoReq("alpha"))
	f.events(id)
	return &idleFixture{apiFixture: f, clock: clock, id: id}
}

func (f *idleFixture) row() store.Session {
	f.t.Helper()
	sess, err := f.store.Sessions().Get(context.Background(), auth.LocalID, f.id)
	if err != nil {
		f.t.Fatal(err)
	}
	return sess
}

func (f *idleFixture) put(name string, source store.EventSource) {
	f.t.Helper()
	ctx := context.Background()
	ev := store.Event{
		ID: store.NewID(f.clock.now()), OrgID: auth.LocalID, SessionID: f.id, Source: source, Name: name, At: f.clock.now(),
	}
	if source == store.SourceOpenCode {
		conv, err := f.store.Conversations().UpsertConversation(ctx, store.Conversation{
			ID: store.NewID(f.clock.now()), OrgID: auth.LocalID, SessionID: f.id, OpenCodeID: "ses_1",
		})
		if err != nil {
			f.t.Fatal(err)
		}
		f.seq++
		ev.ConversationID, ev.Seq = conv.ID, f.seq
	}
	if _, err := f.store.Conversations().PutEvents(ctx, []store.Event{ev}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *idleFixture) stopIdle() { f.srv.svc.StopIdleSessions(context.Background(), time.Time{}) }

func (f *idleFixture) wantState(state store.SessionState, when string) {
	f.t.Helper()
	if got := f.row().State; got != state {
		f.t.Fatalf("%s: the session is %s, want %s", when, got, state)
	}
}

func (f *idleFixture) heartbeat() (int, []byte) {
	f.t.Helper()
	res, body := f.do(http.MethodPost, "/api/v1/sessions/"+f.id+"/heartbeat", nil)
	return res.StatusCode, body
}

// A session nobody acts in is stopped at its idle timeout, as its owner's
// stop would, with a note in its log saying why.
//
// @decision(DL-214) @decision(DL-217)
func TestAnInteractiveSessionIdleForItsTimeoutIsStopped(t *testing.T) {
	f := newIdleFixture(t, nil)
	sandboxID := f.row().SandboxID

	f.clock.advance(9 * time.Minute)
	f.stopIdle()
	f.wantState(store.StateRunning, "nine minutes in")

	f.clock.advance(2 * time.Minute)
	f.stopIdle()
	f.wantState(store.StateStopped, "eleven minutes in")
	if h, err := f.provider.Get(context.Background(), sandboxID); err == nil {
		if info, _ := h.Info(context.Background()); info.State == sandbox.StateRunning {
			t.Error("the sandbox still runs")
		}
	}
	ev, err := f.store.Conversations().FindEvent(context.Background(), auth.LocalID, f.id, MarkerIdleStopped, nil)
	if err != nil {
		t.Fatalf("no idle marker: %v", err)
	}
	if ev.Source != store.SourceSpov || ev.Text != "Stopped after 10 minutes without activity." {
		t.Errorf("marker = %s %q", ev.Source, ev.Text)
	}
}

// What counts is DL-215's rule: the agent's frames, a person's attach
// and an attached CLI's heartbeat; never the recorder's own markers or
// connects.
//
// @decision(DL-215) @decision(DL-216)
func TestActivityAndAHeartbeatKeepASessionRunning(t *testing.T) {
	f := newIdleFixture(t, nil)
	ctx := context.Background()

	f.clock.advance(6 * time.Minute)
	f.put("session.next.prompted", store.SourceOpenCode)
	f.clock.advance(6 * time.Minute)
	f.stopIdle()
	f.wantState(store.StateRunning, "six minutes after the agent's frame")

	if code, body := f.heartbeat(); code != http.StatusNoContent {
		t.Fatalf("heartbeat: %d %s", code, body)
	}
	if beat := f.row().LastHeartbeatAt; beat == nil || !beat.Equal(f.clock.now()) {
		t.Fatalf("heartbeat recorded as %v", beat)
	}
	f.clock.advance(8 * time.Minute)
	f.stopIdle()
	f.wantState(store.StateRunning, "eight minutes after a heartbeat")

	// A person's attach mints a connect, which counts.
	if err := f.store.Mints().Create(ctx, store.Mint{
		ID: store.NewID(f.clock.now()), OrgID: auth.LocalID, SessionID: f.id, UserID: auth.LocalID,
		Port: 4096, ExpiresAt: f.clock.now().Add(time.Hour), CreatedAt: f.clock.now(),
	}); err != nil {
		t.Fatal(err)
	}
	f.clock.advance(9 * time.Minute)
	f.stopIdle()
	f.wantState(store.StateRunning, "nine minutes after an attach")

	// The recorder's markers and its own connects are not activity.
	f.put(MarkerGap, store.SourceSpov)
	f.put(MarkerFrameSkipped, store.SourceSpov)
	f.put(MarkerRenewalFailed, store.SourceSpov)
	if err := f.store.Mints().Create(ctx, store.Mint{
		ID: store.NewID(f.clock.now()), OrgID: auth.LocalID, SessionID: f.id, UserID: auth.RecorderID,
		Port: 4096, ExpiresAt: f.clock.now().Add(time.Hour), CreatedAt: f.clock.now(),
	}); err != nil {
		t.Fatal(err)
	}
	f.clock.advance(2 * time.Minute)
	f.stopIdle()
	f.wantState(store.StateStopped, "eleven minutes after the attach, with only the recorder since")
}

// A job's session runs to its own clock (DL-049), whatever it does.
//
// @decision(DL-214) @decision(DL-049)
func TestAJobsSessionIsNeverStoppedForIdling(t *testing.T) {
	f := newIdleFixture(t, nil)
	job := store.Job{
		ID: store.NewID(f.clock.now()), OrgID: auth.LocalID, OwnerID: auth.LocalID,
		SessionID: f.id, Kind: store.JobKindReport, State: store.JobRunning, Goal: "write a report",
	}
	if err := f.store.Jobs().Create(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	f.clock.advance(time.Hour)
	f.stopIdle()
	f.wantState(store.StateRunning, "an hour into a job")
}

// An idle timeout of zero, the session's and the deployment's, turns the
// idle stop off. A create refuses one, so only a row from elsewhere has
// it.
//
// @decision(DL-214)
func TestASessionWithNoIdleTimeoutIsNeverStoppedForIdling(t *testing.T) {
	f := newIdleFixture(t, nil)
	f.srv.svc.deps.Defaults.Sandbox.IdleTimeout = 0
	row := f.row()
	row.Request.Sandbox.IdleTimeout = 0
	if err := f.store.Sessions().Update(context.Background(), row); err != nil {
		t.Fatal(err)
	}
	f.clock.advance(time.Hour)
	f.stopIdle()
	f.wantState(store.StateRunning, "an hour in with no idle timeout")
}

// What happened before this replica began reconciling may not be
// stored yet, so a session is idle only once it has watched it for its
// whole idle timeout: after a restart, or on taking the lock.
//
// @decision(DL-214)
func TestAReplicaWatchesASessionForItsWholeIdleTimeoutBeforeStoppingIt(t *testing.T) {
	f := newIdleFixture(t, nil)
	f.clock.advance(time.Hour)
	r := &Reconciler{Store: f.store, Provider: f.provider, Now: f.clock.now, StopIdle: f.srv.svc.StopIdleSessions}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.Run(ctx) // one pass, begun now
	f.wantState(store.StateRunning, "on the pass that took the lock")
	f.clock.advance(10 * time.Minute)
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.wantState(store.StateStopped, "once the reconciler watched it for ten minutes")
}

// A session whose recording was given up stores none of the agent's
// work, so spov cannot tell it is idle and leaves it to Modal's own idle
// timeout; one the recorder took up again since is judged as any other.
//
// @decision(DL-214) @decision(DL-131)
func TestASessionWhoseRecordingWasGivenUpIsLeftToModal(t *testing.T) {
	f := newIdleFixture(t, nil)
	f.clock.advance(time.Minute)
	f.put(MarkerStopped, store.SourceSpov)
	f.clock.advance(time.Hour)
	f.stopIdle()
	f.wantState(store.StateRunning, "an hour after the recording stopped")

	f.put("session.next.prompted", store.SourceOpenCode)
	f.clock.advance(11 * time.Minute)
	f.stopIdle()
	f.wantState(store.StateStopped, "eleven minutes after the recording went on")
}

// A stop that fails is tried again on the next pass, under one note.
//
// @decision(DL-214) @decision(DL-217)
func TestAnIdleStopThatFailsIsTriedAgainUnderOneNote(t *testing.T) {
	f := newIdleFixture(t, nil)
	f.provider.TerminateErr = errors.New("modal is down")
	f.clock.advance(11 * time.Minute)
	f.stopIdle()
	f.clock.advance(time.Minute)
	f.stopIdle()
	f.wantState(store.StateRunning, "while the sandbox cannot be terminated")
	f.provider.TerminateErr = nil
	f.clock.advance(time.Minute)
	f.stopIdle()
	f.wantState(store.StateStopped, "once it can")
	evs, err := f.store.Conversations().ListEvents(context.Background(), auth.LocalID, f.id, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	notes := 0
	for _, ev := range evs {
		if ev.Name == MarkerIdleStopped {
			notes++
		}
	}
	if notes != 1 {
		t.Errorf("%d idle notes, want 1", notes)
	}
}

// The CLI paces its heartbeat by the idle timeout the server applies,
// the deployment's for a session whose request names none.
//
// @decision(DL-216)
func TestTheConnectAnswerCarriesTheIdleTimeoutTheServerApplies(t *testing.T) {
	f := newIdleFixture(t, nil)
	f.srv.svc.deps.Defaults.Sandbox.IdleTimeout = 7 * time.Minute
	row := f.row()
	row.Request.Sandbox.IdleTimeout = 0
	if err := f.store.Sessions().Update(context.Background(), row); err != nil {
		t.Fatal(err)
	}
	res, body := f.do(http.MethodPost, "/api/v1/sessions/"+f.id+"/connect", nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("connect: %d %s", res.StatusCode, body)
	}
	var conn struct {
		IdleTimeoutSecs int `json:"idle_timeout_secs"`
	}
	_ = json.Unmarshal(body, &conn)
	if conn.IdleTimeoutSecs != 420 {
		t.Errorf("idle_timeout_secs = %d, want 420", conn.IdleTimeoutSecs)
	}
}

// A heartbeat on a session that stopped is a 409 saying what became of
// it, in the words the CLI prints after its name.
//
// @decision(DL-216) @decision(DL-217)
func TestAHeartbeatSaysWhyTheSessionStopped(t *testing.T) {
	f := newIdleFixture(t, nil)
	f.clock.advance(11 * time.Minute)
	f.stopIdle()
	code, body := f.heartbeat()
	if code != http.StatusConflict {
		t.Fatalf("heartbeat on an idle-stopped session: %d %s", code, body)
	}
	var problem struct{ Type, Detail string }
	_ = json.Unmarshal(body, &problem)
	if problem.Type != ProblemTypeSessionStopped || problem.Detail != "stopped after 10 minutes without activity" {
		t.Errorf("problem = %+v", problem)
	}

	g := newIdleFixture(t, nil)
	if res, body := g.do(http.MethodDelete, "/api/v1/sessions/"+g.id, nil); res.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d %s", res.StatusCode, body)
	}
	code, body = g.heartbeat()
	_ = json.Unmarshal(body, &problem)
	if code != http.StatusConflict || problem.Detail != "stopped" {
		t.Errorf("heartbeat on a stopped session: %d %+v", code, problem)
	}
	if strings.Contains(string(body), "without activity") {
		t.Error("a session its owner stopped is said to have idled")
	}
}

func TestIdleWords(t *testing.T) {
	for d, want := range map[time.Duration]string{
		30 * time.Minute: "30 minutes", time.Minute: "1 minute", time.Hour: "1 hour",
		2 * time.Hour: "2 hours", 90 * time.Minute: "90 minutes", 20 * time.Second: "1 minute",
	} {
		if got := idleWords(d); got != want {
			t.Errorf("idleWords(%s) = %q, want %q", d, got, want)
		}
	}
}

// The reconciler's pass ends with the idle stop.
//
// @decision(DL-214)
func TestTheReconcilerStopsIdleSessionsOnEveryPass(t *testing.T) {
	calls := 0
	r := &Reconciler{Store: store.NewMemory(), Provider: sandbox.NewFake(), StopIdle: func(context.Context, time.Time) { calls++ }}
	for range 2 {
		if err := r.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Errorf("the idle stop ran %d times in two passes", calls)
	}
}

// The page draws the idle stop as a quiet note, by its name.
//
// @decision(DL-217)
func TestTheIdleStopMarkerIsANoteOnThePage(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "lib", "timeline.ts"))
	if err != nil {
		t.Fatal(err)
	}
	set := string(src)
	start := strings.Index(set, "const NoteMarkers = ")
	end := strings.Index(set[max(start, 0):], "]);")
	if start < 0 || end < 0 || !strings.Contains(set[start:start+end], `"`+MarkerIdleStopped+`"`) {
		t.Errorf("web/src/lib/timeline.ts's NoteMarkers lacks %q; the page would draw the idle stop as a seam", MarkerIdleStopped)
	}
}
