package cli

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jimutt/spov/internal/auth"
	"github.com/jimutt/spov/internal/opencode"
	"github.com/jimutt/spov/internal/server"
	"github.com/jimutt/spov/internal/server/client"
	"github.com/jimutt/spov/internal/store"
)

// heartbeatServer counts the heartbeats a fixture's server answers, by
// status, and can answer them as a server from before the route would.
type heartbeatServer struct {
	ok, stopped, unserved atomic.Int32
	old                   bool
}

func (s *heartbeatServer) wrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/heartbeat") {
			h.ServeHTTP(w, r)
			return
		}
		if s.old {
			s.unserved.Add(1)
			http.NotFound(w, r)
			return
		}
		rec := &statusRecorder{ResponseWriter: w}
		h.ServeHTTP(rec, r)
		switch rec.status {
		case http.StatusNoContent:
			s.ok.Add(1)
		case http.StatusConflict:
			s.stopped.Add(1)
		}
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func newHeartbeatFixture(t *testing.T, beats *heartbeatServer) *apiFixture {
	t.Helper()
	f := newAPIFixture(t)
	f.http.Close()
	f.srv.Close()
	f.wrapHandler = beats.wrap
	f.startServer()
	f.env.Client = client.New(f.http.URL, f.token)
	f.env.ServerHeartbeat = 10 * time.Millisecond
	f.seedSession("spov-running", time.Minute)
	return f
}

// waitFor polls cond until it holds or a few seconds pass.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// While the TUI is attached the CLI tells spov a person is reading, and
// when spov stops the session under it, the CLI says so once the TUI has
// exited, with how to resume it, and claims nothing still runs.
//
// @decision(DL-216) @decision(DL-217)
func TestAnAttachedTUISendsHeartbeatsAndSaysWhenTheSessionStopped(t *testing.T) {
	beats := &heartbeatServer{}
	f := newHeartbeatFixture(t, beats)
	f.env.RunTUI = func(context.Context, opencode.TUI) (int, error) {
		waitFor(t, "a heartbeat", func() bool { return beats.ok.Load() > 0 })
		if f.session("spov-running").LastHeartbeatAt == nil {
			t.Error("the server recorded no heartbeat")
		}
		// The idle stop, as the server records it.
		sess := f.session("spov-running")
		if _, err := f.deps.Store.Conversations().PutEvents(context.Background(), []store.Event{{
			ID: store.NewID(time.Now()), OrgID: sess.OrgID, SessionID: sess.ID, Source: store.SourceSpov,
			Name: server.MarkerIdleStopped, Text: "Stopped after 30 minutes without activity.",
			Raw: []byte(`{"idle_secs":1800}`), At: time.Now(),
		}}); err != nil {
			t.Fatal(err)
		}
		if err := f.srv.Service().Delete(context.Background(), auth.Principal{OrgID: sess.OrgID, UserID: sess.OwnerID}, sess.ID); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "a refused heartbeat", func() bool { return beats.stopped.Load() > 0 })
		return 0, nil
	}
	_, stderr, err := runWith(t, f.env, "attach", "spov-running")
	if err != nil {
		t.Fatalf("attach: %v\n%s", err, stderr)
	}
	want := "spov: spov-running stopped after 30 minutes without activity; resume it with `spov resume spov-running`"
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr lacks %q:\n%s", want, stderr)
	}
	if strings.Contains(stderr, "The sandbox is running") {
		t.Errorf("a stopped session is said to run:\n%s", stderr)
	}
	if n := beats.stopped.Load(); n != 1 {
		t.Errorf("%d heartbeats were sent after the refusal", n-1)
	}
}

// A server from before the route answers a plain 404, once: the CLI
// stops asking and says nothing.
//
// @decision(DL-216)
func TestAnOlderServerGetsOneHeartbeatAndNoWord(t *testing.T) {
	beats := &heartbeatServer{old: true}
	f := newHeartbeatFixture(t, beats)
	f.env.RunTUI = func(context.Context, opencode.TUI) (int, error) {
		waitFor(t, "a heartbeat", func() bool { return beats.unserved.Load() > 0 })
		time.Sleep(50 * time.Millisecond)
		return 0, nil
	}
	_, stderr, err := runWith(t, f.env, "attach", "spov-running")
	if err != nil {
		t.Fatalf("attach: %v\n%s", err, stderr)
	}
	if n := beats.unserved.Load(); n != 1 {
		t.Errorf("an older server was sent %d heartbeats, want 1", n)
	}
	if strings.Contains(stderr, "heartbeat") || !strings.Contains(stderr, "The sandbox is running") {
		t.Errorf("stderr:\n%s", stderr)
	}
}

func TestServerHeartbeatFor(t *testing.T) {
	for idle, want := range map[time.Duration]time.Duration{
		0: 0, 30 * time.Minute: 7*time.Minute + 30*time.Second, time.Minute: 30 * time.Second,
	} {
		if got := serverHeartbeatFor(idle); got != want {
			t.Errorf("serverHeartbeatFor(%s) = %s, want %s", idle, got, want)
		}
	}
}
