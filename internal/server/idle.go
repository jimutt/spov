package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jimutt/spov/internal/auth"
	"github.com/jimutt/spov/internal/redact"
	"github.com/jimutt/spov/internal/store"
	"github.com/jimutt/spov/internal/telemetry"
)

// MarkerIdleStopped is written into a session's log when spov stops it
// for going without activity for its idle timeout.
//
// @decision(DL-214) @decision(DL-217)
const MarkerIdleStopped = store.SpovNamespace + "session.idle.stopped"

// recorderMarkers are the markers spov writes on its own, which are
// never a session's activity. Every other stored event is: an OpenCode
// frame, and spov's markers of a person's act.
//
// @decision(DL-215) @decision(DL-021)
var recorderMarkers = []string{
	MarkerGap, MarkerStopped, MarkerConversationLimit, MarkerRenewalFailed,
	// @decision(DL-075)
	MarkerRoutedLeftOut,
	// @decision(DL-205)
	MarkerFrameSkipped,
	// @decision(DL-214)
	MarkerIdleStopped,
}

// lastActivity is when anything last happened in a session: its current
// run started, or it last acted (lastAct). Nothing a reader does moves
// it. It returns the run's start too, or the session's creation for a
// session with no run (one the reconciler adopted).
//
// @decision(DL-215)
func (s *Service) lastActivity(ctx context.Context, sess store.Session) (last, runStart time.Time, err error) {
	if last, err = s.lastAct(ctx, sess); err != nil {
		return time.Time{}, time.Time{}, err
	}
	runStart = sess.CreatedAt
	run, err := s.deps.Store.Runs().Current(ctx, sess.OrgID, sess.ID)
	switch {
	case err == nil:
		runStart = later(runStart, run.StartedAt)
	case !errors.Is(err, store.ErrNotFound):
		return time.Time{}, time.Time{}, err
	}
	return later(last, runStart), runStart, nil
}

// lastAct is the newest of a session's acts: a stored event other than
// a recorder marker, a connect minted for anyone but the recorder (an
// attach), or an attached CLI's heartbeat. Zero when there is none.
// Re-mints ask this alone, since a run's token is minted after the run
// starts.
//
// @decision(DL-215) @decision(DL-021)
func (s *Service) lastAct(ctx context.Context, sess store.Session) (time.Time, error) {
	var last time.Time
	ev, err := s.deps.Store.Conversations().LastEventExcept(ctx, sess.OrgID, sess.ID, recorderMarkers)
	switch {
	case err == nil:
		last = later(last, ev.CreatedAt)
	case !errors.Is(err, store.ErrNotFound):
		return time.Time{}, err
	}
	mints, err := s.deps.Store.Mints().ListBySession(ctx, sess.OrgID, sess.ID)
	if err != nil {
		return time.Time{}, err
	}
	for _, m := range mints {
		if m.UserID != auth.RecorderID {
			last = later(last, m.CreatedAt)
		}
	}
	// @decision(DL-216)
	if sess.LastHeartbeatAt != nil {
		last = later(last, *sess.LastHeartbeatAt)
	}
	return last, nil
}

// later is the later of two times.
func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// idleTimeoutOf is how long a session may go without activity before
// spov stops it: its own idle timeout, else the deployment's. Zero
// means never.
//
// @decision(DL-214)
func (s *Service) idleTimeoutOf(sess store.Session) time.Duration {
	if d := sess.Request.Sandbox.IdleTimeout; d > 0 {
		return d
	}
	return s.deps.Defaults.Sandbox.IdleTimeout
}

// StopIdleSessions stops every running interactive session that has
// gone without activity for its idle timeout, as its owner's stop would,
// after writing why into its log. The reconciler runs it on every pass,
// with since the time it began reconciling: what happened before then,
// while no recorder of this replica ran, may not be stored yet, so no
// session is idle for longer than that. A zero since sets no floor.
// A job's session is never stopped here: a job's idle timeout is its
// timeout.
//
// @decision(DL-214) @decision(DL-049)
func (s *Service) StopIdleSessions(ctx context.Context, since time.Time) {
	sessions, err := s.deps.Store.Sessions().ListLive(ctx)
	if err != nil {
		s.deps.Warn(fmt.Sprintf("idle stop: list sessions: %s", redact.Error(err)))
		return
	}
	for _, sess := range sessions {
		if ctx.Err() != nil {
			return
		}
		if err := s.stopIfIdle(ctx, sess, since); err != nil {
			s.deps.Warn(fmt.Sprintf("idle stop of %s: %s", sess.ID, redact.Error(err)))
		}
	}
}

// stopIfIdle stops one session if it is a running interactive session
// past its idle timeout.
//
// @decision(DL-214)
func (s *Service) stopIfIdle(ctx context.Context, sess store.Session, since time.Time) error {
	if sess.State != store.StateRunning || sess.SandboxID == "" {
		return nil
	}
	idle := s.idleTimeoutOf(sess)
	if idle <= 0 {
		return nil
	}
	now := s.deps.Now()
	if now.Sub(since) < idle {
		return nil
	}
	// The cheap reads first: the session row's own times can only make
	// it recent, and most running sessions are.
	if sess.LastHeartbeatAt != nil && now.Sub(*sess.LastHeartbeatAt) < idle {
		return nil
	}
	_, err := s.deps.Store.Jobs().BySession(ctx, sess.OrgID, sess.ID)
	switch {
	case err == nil:
		return nil
	case !errors.Is(err, store.ErrNotFound):
		return err
	}
	if idle, err := s.idleFor(ctx, sess, now, idle); err != nil || !idle {
		return err
	}
	// Read again just before acting, so a heartbeat or an act that
	// landed during the pass is seen.
	if sess, err = s.deps.Store.Sessions().Get(ctx, sess.OrgID, sess.ID); err != nil {
		return err
	}
	if sess.State != store.StateRunning {
		return nil
	}
	if idle, err := s.idleFor(ctx, sess, now, idle); err != nil || !idle {
		return err
	}
	if err := s.markIdleStopped(ctx, sess, now, idle); err != nil {
		s.deps.Warn(fmt.Sprintf("session %s: recording the idle stop: %s", sess.ID, redact.Error(err)))
	}
	// The owner's stop, never an admin's, as the job paths stop theirs.
	return s.deleteFor(ctx, auth.Principal{OrgID: sess.OrgID, UserID: sess.OwnerID}, sess.ID, telemetry.TerminationIdle)
}

// idleFor reports whether a session has gone without activity for idle
// and is still recorded. One whose recording was given up for the
// current run (the storage limit, spent redials) stores none of the
// agent's work and holds no stream, so it is left to Modal's own idle
// timeout, which ends it again.
//
// @decision(DL-214) @decision(DL-215) @decision(DL-131)
func (s *Service) idleFor(ctx context.Context, sess store.Session, now time.Time, idle time.Duration) (bool, error) {
	last, runStart, err := s.lastActivity(ctx, sess)
	if err != nil || now.Sub(last) < idle {
		return false, err
	}
	stopped, err := s.deps.Store.Conversations().FindEvent(ctx, sess.OrgID, sess.ID, MarkerStopped, []byte{})
	switch {
	case errors.Is(err, store.ErrNotFound):
		return true, nil
	case err != nil:
		return false, err
	case stopped.CreatedAt.Before(runStart):
		return true, nil
	}
	// A recorder that attached again since then stored frames after it.
	ev, err := s.deps.Store.Conversations().LastEventExcept(ctx, sess.OrgID, sess.ID, recorderMarkers)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return false, nil
	case err != nil:
		return false, err
	}
	return ev.CreatedAt.After(stopped.CreatedAt), nil
}

// markIdleStopped writes the idle stop's note, once per run: a stop that
// failed is tried again on the next pass without a second note.
//
// @decision(DL-214) @decision(DL-217)
func (s *Service) markIdleStopped(ctx context.Context, sess store.Session, now time.Time, idle time.Duration) error {
	if _, ok := s.idleMarker(ctx, sess); ok {
		return nil
	}
	_, err := s.deps.Store.Conversations().PutEvents(ctx, []store.Event{{
		ID: store.NewID(now), OrgID: sess.OrgID, SessionID: sess.ID, Source: store.SourceSpov,
		Name: MarkerIdleStopped, Text: idleStoppedSentence(idle) + ".", At: now,
		Raw: []byte(`{"idle_secs":` + strconv.Itoa(int(idle/time.Second)) + `}`),
	}})
	return err
}

// idleMarker is the idle stop's marker of the session's current run.
func (s *Service) idleMarker(ctx context.Context, sess store.Session) (store.Event, bool) {
	ev, err := s.deps.Store.Conversations().FindEvent(ctx, sess.OrgID, sess.ID, MarkerIdleStopped, []byte(`"idle_secs"`))
	if err != nil {
		return store.Event{}, false
	}
	if run, err := s.deps.Store.Runs().Current(ctx, sess.OrgID, sess.ID); err == nil && ev.CreatedAt.Before(run.StartedAt) {
		return store.Event{}, false
	}
	return ev, true
}

// idleStoppedSentence says how long a session went without activity,
// in the words the page's note and the CLI's line use.
//
// @decision(DL-217)
func idleStoppedSentence(idle time.Duration) string {
	return "Stopped after " + idleWords(idle) + " without activity"
}

// idleWords is an idle timeout in whole minutes, or hours when it is a
// whole number of them.
func idleWords(d time.Duration) string {
	plural := func(n int, unit string) string {
		if n == 1 {
			return "1 " + unit
		}
		return strconv.Itoa(n) + " " + unit + "s"
	}
	if d >= time.Hour && d%time.Hour == 0 {
		return plural(int(d/time.Hour), "hour")
	}
	return plural(max(int(d/time.Minute), 1), "minute")
}

// notRunningError is a heartbeat's refusal of a session that stopped:
// a 409 whose detail says what became of it, in the words the CLI
// prints after the session's name.
//
// @decision(DL-216) @decision(DL-217)
type notRunningError struct{ phrase string }

func (e notRunningError) Error() string        { return e.phrase }
func (e notRunningError) Is(target error) bool { return target == ErrSessionNotRunning }

// Heartbeat records that a person is reading a session in an attached
// CLI, which DL-215 counts as activity. It reaches no sandbox. A session
// that is not running is a 409 saying why.
//
// @decision(DL-216)
func (s *Service) Heartbeat(ctx context.Context, p auth.Principal, ref string) error {
	sess, err := s.Get(ctx, p, ref)
	if err != nil {
		return err
	}
	if sess.State != store.StateRunning {
		return s.notRunning(ctx, sess)
	}
	return s.deps.Store.Sessions().SetHeartbeat(ctx, sess.OrgID, sess.ID, s.deps.Now())
}

// notRunning says what became of a session a heartbeat found not
// running: the idle stop's words when its marker belongs to the current
// run, else its state.
//
// @decision(DL-217)
func (s *Service) notRunning(ctx context.Context, sess store.Session) error {
	switch sess.State {
	case store.StateStopped:
		if words := s.idleStopWords(ctx, sess); words != "" {
			return notRunningError{phrase: "stopped after " + words + " without activity"}
		}
		return notRunningError{phrase: "stopped"}
	case store.StateFailed:
		return notRunningError{phrase: "failed"}
	}
	// Starting: someone resumed it since.
	return notRunningError{phrase: "is starting again elsewhere"}
}

// idleStopWords is the idle timeout the current run was stopped at, in
// words, or "" when the idle stop did not end it: its marker belongs to
// the run and the stop came soon after it, not a later stop of the
// owner's after an idle stop that failed.
func (s *Service) idleStopWords(ctx context.Context, sess store.Session) string {
	ev, ok := s.idleMarker(ctx, sess)
	if !ok || (sess.StoppedAt != nil && sess.StoppedAt.Sub(ev.CreatedAt) > idleStopWithin) {
		return ""
	}
	var raw struct {
		IdleSecs int `json:"idle_secs"`
	}
	if json.Unmarshal(ev.Raw, &raw) != nil || raw.IdleSecs <= 0 {
		return ""
	}
	return idleWords(time.Duration(raw.IdleSecs) * time.Second)
}

// idleStopWithin is how soon after its marker an idle stop lands: the
// recorder's last read and the sandbox's termination.
const idleStopWithin = 5 * time.Minute
