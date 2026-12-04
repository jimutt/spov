package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jimutt/spov/internal/server"
	"github.com/jimutt/spov/internal/server/client"
)

// The heartbeat an attached CLI sends to spov, beside the one its proxy
// sends to the sandbox: spov decides when a session is idle, and a
// person reading in the TUI without typing is not.
//
// @decision(DL-216)
const (
	// minServerHeartbeat is the shortest gap between two of them.
	minServerHeartbeat = 30 * time.Second
	// serverHeartbeatTimeout bounds one.
	serverHeartbeatTimeout = 10 * time.Second
	// finalHeartbeatTimeout bounds the one sent as the TUI exits, which
	// the person waits on.
	finalHeartbeatTimeout = 2 * time.Second
)

// serverHeartbeatFor is the gap between heartbeats for a session with
// the given idle timeout: a quarter of it, at least minServerHeartbeat.
// Zero means none is sent.
//
// @decision(DL-216)
func serverHeartbeatFor(idle time.Duration) time.Duration {
	if idle <= 0 {
		return 0
	}
	return max(idle/4, minServerHeartbeat)
}

// heartbeat sends a liveSession's heartbeats to spov until it is
// stopped, or until the server says the session stopped, or turns out
// not to serve the route.
//
// @decision(DL-216)
type heartbeat struct {
	env    *Env
	view   server.SessionView
	cancel context.CancelFunc
	// quit ends the loop between beats; done closes once it has ended.
	quit     chan struct{}
	quitOnce sync.Once
	done     chan struct{}
	mu       sync.Mutex
	// stopped is what the server said became of the session, once a
	// heartbeat found it no longer running.
	stopped string
	// unserved is set once the server turned out not to serve the route.
	unserved bool
}

// startHeartbeat starts the heartbeats for view, paced by idle, the
// idle timeout the server applies (its connect answer's), or returns nil
// when that asks for none.
//
// @decision(DL-216)
func (e *Env) startHeartbeat(ctx context.Context, view server.SessionView, idle time.Duration) *heartbeat {
	interval := serverHeartbeatFor(idle)
	if e.ServerHeartbeat > 0 {
		interval = e.ServerHeartbeat
	}
	if interval <= 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	b := &heartbeat{env: e, view: view, cancel: cancel, quit: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(b.done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-b.quit:
				return
			case <-ticker.C:
			}
			if !b.beat(ctx, serverHeartbeatTimeout) {
				return
			}
		}
	}()
	return b
}

// beat sends one heartbeat and reports whether to go on. A failure that
// is not the server's answer, such as a lost connection, is passed over:
// the next beat tries again.
func (b *heartbeat) beat(ctx context.Context, timeout time.Duration) bool {
	e, view := b.env, b.view
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c, err := e.client(ctx)
	if err != nil {
		return true
	}
	err = c.Heartbeat(ctx, view.ID)
	// A local server that exited is started again, as the connector
	// does, and asked by name, since it knows the session under a new ID.
	//
	// @decision(DL-002) @decision(DL-216)
	byName := false
	if lostServer(ctx, err) {
		fresh, rerr := e.reconnect(ctx, c)
		if rerr != nil {
			return true
		}
		c, err, byName = fresh, fresh.Heartbeat(ctx, viewName(view)), true
	}
	// A replacement local server knows the session under a new ID.
	//
	// @decision(DL-002)
	if !byName && client.IsNotFound(err) && !client.IsUnservedRoute(err) && view.Name != "" {
		err = c.Heartbeat(ctx, view.Name)
	}
	switch {
	case err == nil:
		return true
	case client.IsUnservedRoute(err):
		// A server older than this CLI: it decides nothing by heartbeats.
		b.mu.Lock()
		b.unserved = true
		b.mu.Unlock()
		return false
	case client.IsSessionStopped(err):
		var problem *client.Error
		if errors.As(err, &problem) {
			b.mu.Lock()
			b.stopped = problem.Detail
			b.mu.Unlock()
		}
		return false
	}
	return true
}

// stop ends the heartbeats and waits for the last one.
func (b *heartbeat) stop() {
	if b == nil {
		return
	}
	// A beat in flight is let finish, briefly: its answer may be the
	// one that says the session stopped.
	b.quitOnce.Do(func() { close(b.quit) })
	select {
	case <-b.done:
	case <-time.After(finalHeartbeatTimeout):
		b.cancel()
		<-b.done
	}
	b.cancel()
}

// finish ends the heartbeats with one more, so a TUI that exited
// because its session stopped learns why even between two beats, and
// returns what the server said became of the session, or "".
func (b *heartbeat) finish(ctx context.Context) string {
	if b == nil {
		return ""
	}
	b.stop()
	b.mu.Lock()
	stopped, unserved := b.stopped, b.unserved
	b.mu.Unlock()
	if stopped == "" && !unserved {
		b.beat(context.WithoutCancel(ctx), finalHeartbeatTimeout)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stopped
}

// sayStoppedUnderTUI says, once the TUI has exited, that the session
// stopped while it was attached, in the server's words, and how to
// resume it when that can. It reports whether it did, in which case the
// caller has nothing left to do with the session: there is no sandbox to
// sync from or to stop.
//
// @decision(DL-217)
func sayStoppedUnderTUI(ctx context.Context, env *Env, sess *liveSession) bool {
	what := sess.beat.finish(ctx)
	if what == "" {
		return false
	}
	name := printableLine(sess.Name())
	line := "\nspov: " + name + " " + printableLine(what)
	if strings.HasPrefix(what, "stopped") || strings.HasPrefix(what, "failed") {
		line += "; resume it with `spov resume " + name + "`"
	}
	_, _ = fmt.Fprintln(env.Err, line)
	detach(env, sess)
	return true
}
