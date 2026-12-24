package cli

import (
	"context"
	"io"

	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/server/client"
)

// ServedSession is the first line `spov attach --serve` prints: where the
// session is reached on this computer while the command runs.
//
// @decision(DL-282)
type ServedSession struct {
	URL          string `json:"url"`
	Conversation string `json:"conversation"`
	Directory    string `json:"directory"`
}

// untilStdinCloses is ctx, ended also when stdin closes: the program that
// asked for the session is gone, killed or not.
//
// @decision(DL-282)
func (e *Env) untilStdinCloses(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	in := e.ServeInput
	if in == nil && e.Stdin != nil {
		in = e.Stdin
	}
	if in == nil {
		return ctx, cancel
	}
	go func() {
		_, _ = io.Copy(io.Discard, in)
		cancel()
	}()
	return ctx, cancel
}

// serveSession prints a joined session's address and holds it until ctx
// ends or the session stops, which it says in a second line. It never
// stops the session.
//
// @decision(DL-282) @decision(DL-269)
func (e *Env) serveSession(ctx context.Context, c *client.Client, cfg config.Config, sess *liveSession, conversation string, anyVersion bool) error {
	defer detach(e, sess)
	expected, source := expectedOpenCodeVersion(ctx, e, cfg)
	if err := checkServerVersion(e, expected, source, sess, anyVersion); err != nil {
		return err
	}
	if conversation == "" {
		var err error
		if conversation, err = c.OpenConversation(ctx, sess.View.ID); err != nil {
			return err
		}
	}
	if err := writeJSONLine(e.Out, ServedSession{URL: sess.URL, Conversation: conversation, Directory: sess.View.Landing}); err != nil {
		return err
	}
	sess.beat.stoppedUnder(ctx)
	if what := sess.beat.finish(ctx); what != "" {
		return writeJSONLine(e.Out, struct {
			Stopped string `json:"stopped"`
		}{what})
	}
	return nil
}
