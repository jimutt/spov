package cli

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/git"
	"github.com/jimutt/spov/internal/opencode"
	"github.com/jimutt/spov/internal/server"
	"github.com/jimutt/spov/internal/server/client"
	"github.com/jimutt/spov/internal/session"
)

// closingEnv is an Env writing a plain closing block into errBuf.
func closingEnv(now time.Time) (*Env, *bytes.Buffer) {
	var errBuf bytes.Buffer
	return &Env{Out: &bytes.Buffer{}, Err: &errBuf, Environ: config.MapEnv{Vars: map[string]string{}},
		Now: func() time.Time { return now }}, &errBuf
}

// @decision(DL-242)
func TestTheClosingBlocksWords(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "0s", 42 * time.Second: "42s", 42 * time.Minute: "42m", 65 * time.Minute: "1h 05m",
		51 * time.Hour: "2d 3h", -time.Minute: "0s",
	} {
		if got := humanDuration(d); got != want {
			t.Errorf("humanDuration(%s) = %q, want %q", d, got, want)
		}
	}
	for h, want := range map[int]string{1: "1 hour", 24: "24 hours", 47: "47 hours", 168: "7 days"} {
		if got := keptFor(h); got != want {
			t.Errorf("keptFor(%d) = %q, want %q", h, got, want)
		}
	}
	for want, v := range map[string]server.SessionView{
		"no repository": {},
		"acme/app":      {Clones: []string{"acme/app"}},
		"a/b, c/d":      {Repos: []server.RepoRef{{Owner: "a", Name: "b"}, {Owner: "c", Name: "d"}}},
		"a/1, a/2 +2":   {Clones: []string{"a/1", "a/2", "a/3", "a/4"}},
	} {
		if got := reposText(v); got != want {
			t.Errorf("reposText = %q, want %q", got, want)
		}
	}
}

// The summary names the session, the run's duration and the sandbox's
// cost, labelled as the sandbox's alone; the closing line says what
// ending kept.
//
// @decision(DL-242)
func TestTheClosingBlockSaysWhatRanAndWhatIsKept(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	run := now.Add(-42 * time.Minute)
	env, out := closingEnv(now)
	block := env.closingBlock()
	v := server.SessionView{Name: "work", Clones: []string{"alice/spov"}, CreatedAt: now.Add(-48 * time.Hour),
		RunStartedAt: &run, EstimatedCost: 0.08, SandboxID: "sb-1"}
	block.summary(v, false)
	block.stopped("work", &server.EndingView{Resume: "snapshot", KeptHours: 168})
	got := out.String()
	for _, want := range []string{"work · alice/spov · 42m · sandbox about $0.08", "✓ Stopped. Workspace kept up to 7 days: spov resume work"} {
		if !strings.Contains(got, want) {
			t.Errorf("block lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "sb-1") {
		t.Errorf("the block names the sandbox:\n%s", got)
	}

	out.Reset()
	block.summary(v, true)
	block.stopped("work", &server.EndingView{Resume: "transcript"})
	block.stopped("work", nil)
	got = out.String()
	for _, want := range []string{"42m so far · sandbox about $", "/hour while it runs",
		"✓ Stopped. The conversation is kept; spov resume work starts it on a fresh clone", "✓ Stopped.\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("block lacks %q:\n%s", want, got)
		}
	}
}

// A fallback landing says why and how to review or take it; one refused
// for safety offers only the review. A failure leads with its cause and
// offers a retry only when one can succeed.
//
// @decision(DL-243)
func TestTheSyncLinesFitTheCase(t *testing.T) {
	env, out := closingEnv(time.Now())
	block := env.closingBlock()
	fallback := git.SyncResult{Branch: "main", FallbackBranch: "spov/work", Reason: "main moved to 0624a88 while the session ran",
		Commits: 1, FilesChanged: 1, DirtyCommitted: true}
	block.synced(fallback, "work")
	got := out.String()
	for _, want := range []string{"↓ Synced to a new branch, spov/work, not main", "    main moved to 0624a88",
		`1 commit, plus 1 uncommitted file committed as "spov: uncommitted changes from work"`,
		"git log -p main..spov/work", "git merge spov/work"} {
		if !strings.Contains(got, want) {
			t.Errorf("fallback lacks %q:\n%s", want, got)
		}
	}

	out.Reset()
	fallback.Vetoed = true
	block.synced(fallback, "work")
	if got := out.String(); !strings.Contains(got, "git log -p") || strings.Contains(got, "git merge") {
		t.Errorf("a refused landing offers a merge:\n%s", got)
	}

	out.Reset()
	block.synced(git.SyncResult{NoChanges: true}, "work")
	if got := out.String(); !strings.Contains(got, "↓ Nothing to sync") {
		t.Errorf("no changes = %q", got)
	}

	out.Reset()
	bound := &client.Error{Status: http.StatusRequestEntityTooLarge, Detail: "This sync-back is too large: data.bin is 1.4 GiB."}
	block.syncFailed("alice/spov", "work", bound)
	got = out.String()
	if !strings.HasPrefix(got, "✗ Could not sync alice/spov back: This sync-back is too large: data.bin is 1.4 GiB\n") ||
		strings.Contains(got, "spov stop work --sync") || !strings.Contains(got, "make the changes smaller") || !strings.Contains(got, "spov stop work ") {
		t.Errorf("a bound failure:\n%s", got)
	}

	out.Reset()
	block.syncFailed("alice/spov", "work", errors.New("exporting sandbox state: session: stream sandbox repository state: sandbox exec failed"))
	got = out.String()
	if !strings.HasPrefix(got, "✗ Could not sync alice/spov back: sandbox exec failed\n") || !strings.Contains(got, "spov stop work --sync") {
		t.Errorf("a failure:\n%s", got)
	}
}

// A synced session stopped under the TUI says its changes did not come
// back and exits 1; another says how to resume it.
//
// @decision(DL-246)
func TestAStopUnderTheTUISaysWhatDidNotHappen(t *testing.T) {
	env, out := closingEnv(time.Now())
	snapshot := &server.ResumeView{Mode: "snapshot"}
	env.closingBlock().stoppedUnder("work", "stopped after 30 minutes without activity", finishOptions{sync: true}, snapshot)
	if got := out.String(); !strings.Contains(got, "! work stopped after 30 minutes without activity; its changes were not synced here") ||
		!strings.Contains(got, "spov resume work") || !strings.Contains(got, "from this checkout") {
		t.Errorf("synced:\n%s", got)
	}
	out.Reset()
	env.closingBlock().stoppedUnder("work", "stopped", finishOptions{sync: true, noCheckout: errors.New("not here")}, snapshot)
	if got := out.String(); !strings.Contains(got, "from the session's checkout") || strings.Contains(got, "from this checkout") {
		t.Errorf("synced, elsewhere:\n%s", got)
	}
	out.Reset()
	env.closingBlock().stoppedUnder("work", "is starting again elsewhere", finishOptions{sync: true}, nil)
	if got := out.String(); !strings.Contains(got, "spov attach work --sync") || strings.Contains(got, "spov resume") {
		t.Errorf("resumed elsewhere:\n%s", got)
	}
	out.Reset()
	env.closingBlock().stoppedUnder("work", "stopped", finishOptions{sync: true}, nil)
	if got := out.String(); strings.Contains(got, "spov resume") {
		t.Errorf("a resume that is not offered was named:\n%s", got)
	}
	out.Reset()
	env.closingBlock().stoppedUnder("work", "stopped", finishOptions{}, snapshot)
	if got := out.String(); strings.Contains(got, "not synced") || !strings.Contains(got, "Workspace kept: spov resume work") {
		t.Errorf("unsynced:\n%s", got)
	}
}

// On a terminal the block is coloured and the progress line is redrawn
// in place, and a line said meanwhile clears it first; off one neither.
//
// @decision(DL-242) @decision(DL-244)
func TestTheBlockAndTheProgressLineAreStyledOnlyOnATerminal(t *testing.T) {
	env, out := closingEnv(time.Now())
	env.StderrIsTerminal = func() bool { return true }
	env.Environ = config.MapEnv{Vars: map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor"}}
	env.closingBlock().outcome("✓", roleOKMark, "Stopped.")
	if !strings.Contains(out.String(), "\x1b[") {
		t.Errorf("a terminal's block is plain: %q", out.String())
	}
	out.Reset()
	p := env.progress()
	p.Stage("Stopping the sandbox", "Stopping the sandbox...")
	env.sayLine("a warning")
	p.Close()
	got := out.String()
	if strings.Contains(got, "Stopping the sandbox...") || !strings.Contains(got, "\r\x1b[K") || !strings.Contains(got, "Stopping the sandbox") ||
		!strings.Contains(got, "a warning\n") {
		t.Errorf("live progress = %q", got)
	}

	env, out = closingEnv(time.Now())
	p = env.progress()
	p.Stage("Stopping the sandbox", "Stopping the sandbox...")
	p.Detail("not shown")
	p.Close()
	if got := out.String(); got != "Stopping the sandbox...\n" {
		t.Errorf("plain progress = %q", got)
	}
}

// Warnings get a moment on a terminal before OpenCode opens; nothing
// waits off one, or without warnings.
//
// @decision(DL-245)
func TestTheHandoverPausesOnlyForWarningsOnATerminal(t *testing.T) {
	env, out := closingEnv(time.Now())
	env.WarningPause = time.Millisecond
	env.pauseForWarnings(context.Background())
	env.launchWarning("spov: warning: no git user.email configured")
	env.pauseForWarnings(context.Background())
	if strings.Contains(out.String(), "Opening OpenCode") {
		t.Errorf("paused off a terminal: %q", out.String())
	}
	if !strings.Contains(out.String(), "! no git user.email configured") {
		t.Errorf("the warning lost its mark or kept its prefix: %q", out.String())
	}
	env.StderrIsTerminal = func() bool { return true }
	env.pauseForWarnings(context.Background())
	if !strings.Contains(out.String(), "Opening OpenCode…") {
		t.Errorf("no pause on a terminal: %q", out.String())
	}
}

// launchGate holds a launch at its readiness wait until released.
type launchGate struct {
	release chan struct{}
	health  opencode.Health
}

func (g *launchGate) WaitHealthy(ctx context.Context, _ time.Duration) (opencode.Health, error) {
	select {
	case <-g.release:
		return g.health, nil
	case <-ctx.Done():
		return opencode.Health{}, ctx.Err()
	}
}

// An attach to an interactive session still starting follows its launch
// as fly does, then joins it, and leaves it running.
//
// @decision(DL-248)
func TestAttachFollowsAStartingSessionsLaunch(t *testing.T) {
	f := newAPIFixture(t)
	gate := &launchGate{release: make(chan struct{}), health: f.health}
	f.serverEnv.NewHealthChecker = func(string, string) session.HealthChecker { return gate }
	f.http.Close()
	f.startServer()
	f.env.Client = client.New(f.http.URL, f.token)
	if _, err := f.env.Client.CreateSession(context.Background(), server.SessionRequest{
		Name: "booting", Repos: []server.RepoRef{{Platform: "codefloe", Owner: "alice", Name: "spov"}},
	}); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		close(gate.release)
	}()
	_, stderr, err := runWith(t, f.env, "attach", "booting")
	if err != nil {
		t.Fatalf("attach: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "waiting for server...") || !strings.Contains(stderr, "● Still running") || f.tuiRuns != 1 {
		t.Errorf("attach did not follow the launch and join (tui %d):\n%s", f.tuiRuns, stderr)
	}
}

// The status block holds a resume's four steps, the warning count and a
// note within DL-024's bounds.
//
// @decision(DL-245) @decision(DL-248)
func TestTheStatusBlockHoldsFourStepsAWarningAndANote(t *testing.T) {
	v := newLaunchView(&bytes.Buffer{}, true, nil)
	v.prependStep(stepSnapshotWait)
	v.Warn()
	v.Warn()
	v.Note("a routine note")
	_, status := v.snapshot()
	if len(status) > statusHeight {
		t.Fatalf("%d status rows, over %d:\n%s", len(status), statusHeight, strings.Join(status, "\n"))
	}
	joined := stripStyle(strings.Join(status, "\n"))
	for _, want := range []string{string(stepSnapshotWait), "preparing tokens", "waiting for server", "! 2 warnings", "a routine note"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the block lacks %q:\n%s", want, joined)
		}
	}
	for _, row := range status {
		if w := len([]rune(stripStyle(row))); w > statusWidth {
			t.Errorf("row %q is %d wide, over %d", stripStyle(row), w, statusWidth)
		}
	}
}

// A synced session stopped under the TUI ends with status 1, since its
// work did not come back; another ends with 0.
//
// @decision(DL-246)
func TestAStopUnderTheTUIExitsOneOnlyWhenWorkDidNotComeBack(t *testing.T) {
	stub := stubAPI(t, func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	for _, sync := range []bool{true, false} {
		env, _ := closingEnv(time.Now())
		done := make(chan struct{})
		close(done)
		beat := &heartbeat{env: env, cancel: func() {}, quit: make(chan struct{}), done: done, stopped: "stopped after 30 minutes without activity"}
		sess := &liveSession{View: server.SessionView{ID: "id", Name: "work"}, beat: beat}
		err := env.finishSession(context.Background(), stub, config.Config{}, sess, finishOptions{sync: sync})
		var exit *ExitError
		if got := errors.As(err, &exit) && exit.Code == 1; got != sync {
			t.Errorf("sync %v: err = %v", sync, err)
		}
	}
}

// A Ctrl-C while resume --keep follows its run, or while attach follows
// a starting session, ends only the following: the run goes on.
//
// @decision(DL-248) @decision(DL-239)
func TestFollowingALaunchCanBeLeftWithoutStoppingIt(t *testing.T) {
	f := newAPIFixture(t)
	gate := &launchGate{release: make(chan struct{}), health: f.health}
	t.Cleanup(func() { close(gate.release) })
	f.serverEnv.NewHealthChecker = func(string, string) session.HealthChecker { return gate }
	f.http.Close()
	f.startServer()
	f.env.Client = client.New(f.http.URL, f.token)
	if _, err := f.env.Client.CreateSession(context.Background(), server.SessionRequest{
		Name: "booting", Repos: []server.RepoRef{{Platform: "codefloe", Owner: "alice", Name: "spov"}},
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	errBuf := &cancelOnStep{cancel: cancel}
	f.env.Out, f.env.Err = &strings.Builder{}, errBuf
	root := NewRoot(f.env)
	root.SetArgs([]string{"attach", "booting"})
	err := root.ExecuteContext(ctx)
	if err == nil || !strings.Contains(err.Error(), "stopped following; the run goes on: spov attach booting") {
		t.Fatalf("err = %v", err)
	}
	if st := f.session("booting").State; st != "starting" && st != "running" {
		t.Errorf("the session is %s after the following ended; want it going on", st)
	}
}

// --timeout bounds the launch attach follows, as it bounds the wait
// after it, and the run goes on.
//
// @decision(DL-248) @decision(DL-025)
func TestAttachTimeoutBoundsAFollowedLaunch(t *testing.T) {
	f := newAPIFixture(t)
	gate := &launchGate{release: make(chan struct{}), health: f.health}
	t.Cleanup(func() { close(gate.release) })
	f.serverEnv.NewHealthChecker = func(string, string) session.HealthChecker { return gate }
	f.http.Close()
	f.startServer()
	f.env.Client = client.New(f.http.URL, f.token)
	if _, err := f.env.Client.CreateSession(context.Background(), server.SessionRequest{
		Name: "booting", Repos: []server.RepoRef{{Platform: "codefloe", Owner: "alice", Name: "spov"}},
	}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, _, err := runWith(t, f.env, "attach", "booting", "--timeout", "200ms")
	if err == nil || !strings.Contains(err.Error(), "gave up after 200ms") {
		t.Fatalf("err = %v", err)
	}
	if took := time.Since(start); took > 1500*time.Millisecond {
		t.Errorf("attach waited %s past a 200ms timeout", took)
	}
	if f.tuiRuns != 0 {
		t.Error("the TUI ran")
	}
}
