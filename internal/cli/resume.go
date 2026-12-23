package cli

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/jimutt/spov/internal/git"
	"github.com/jimutt/spov/internal/server"
	"github.com/jimutt/spov/internal/server/client"
	"github.com/jimutt/spov/internal/session"
	"github.com/jimutt/spov/internal/store"
)

// newResumeCmd is `spov resume`: reopen a stopped session in a new
// sandbox and attach to it, as `spov fly` attaches to a new one.
//
// @decision(DL-090) @decision(DL-023) @decision(DL-104)
func newResumeCmd(env *Env) *cobra.Command {
	var opts resumeOptions
	cmd := &cobra.Command{
		Use:   "resume <name|id>",
		Short: "Reopen a stopped session in a new sandbox and attach to it",
		// @decision(DL-249)
		Example: `  # reopen it and attach
  spov resume spov-20261204-101500
  # reopen it and print how to attach
  spov resume spov-20261204-101500 --no-attach`,
		Long: "Reopen a stopped session in a new sandbox: from its exit snapshot when one is kept, with the\n" +
			"workspace as it was, otherwise from its transcript, with the repositories cloned fresh.",
		Args:              needArgs(1, 1),
		ValidArgsFunction: completeResumable(env),
		RunE: func(cmd *cobra.Command, args []string) error {
			if opts.Timeout < 0 {
				return fmt.Errorf("--timeout must not be negative")
			}
			opts.Ref = args[0]
			return runResume(cmd.Context(), env, opts)
		},
	}
	// @decision(DL-254)
	cmd.Flags().DurationVar(&opts.Timeout, "timeout", 0, "the resumed sandbox's lifetime, not a wait (default: the one the session was launched with)")
	cmd.Flags().BoolVar(&opts.Web, "web", false, "open the OpenCode web UI in a browser instead of the terminal TUI")
	cmd.Flags().BoolVar(&opts.AllowVersionMismatch, "allow-version-mismatch", false,
		"use a local OpenCode client from another major release than the deployment pins")
	cmd.Flags().BoolVar(&opts.Keep, "keep", false, "leave the sandbox running when the TUI exits")
	cmd.Flags().BoolVar(&opts.NoAttach, "no-attach", false, "resume and print how to attach, without starting the TUI")
	cmd.Flags().BoolVar(&opts.Yes, "yes", false, "resume from the transcript without asking, where uncommitted work is gone")
	cmd.Flags().BoolVar(&opts.JSON, "json", false, "print the resumed session as JSON and do not attach")
	// @decision(DL-248)
	cmd.Flags().BoolVar(&env.NoLaunchView, "plain", false,
		"report progress as plain lines instead of the full-screen launch view")
	cmd.MarkFlagsMutuallyExclusive("json", "keep")
	cmd.MarkFlagsMutuallyExclusive("web", "no-attach")
	cmd.MarkFlagsMutuallyExclusive("web", "json")
	addDesktopFlag(cmd, &opts.Desktop, "web", "no-attach", "json")
	cmd.Flags().BoolVar(&opts.Sync, "sync", false,
		"sync the session's repository changes back to the current checkout when the TUI exits; refused for a session that was not synced or outside its checkout")
	cmd.Flags().BoolVar(&opts.NoSync, "no-sync", false,
		"stop the session when the TUI exits without syncing its repository changes back")
	cmd.MarkFlagsMutuallyExclusive("sync", "no-sync")
	return cmd
}

type resumeOptions struct {
	Ref      string
	Timeout  time.Duration
	Keep     bool
	NoAttach bool
	Yes      bool
	JSON     bool
	// Web, Desktop and AllowVersionMismatch are fly's.
	//
	// @decision(DL-254) @decision(DL-268)
	Web                  bool
	Desktop              bool
	AllowVersionMismatch bool
	// Sync and NoSync are --sync and --no-sync: a synced session syncs back
	// on exit by default, inside its checkout.
	//
	// @decision(DL-104)
	Sync   bool
	NoSync bool
}

// stepSnapshotWait is a resume's own first step, while the server waits
// for the snapshot it boots from.
//
// @decision(DL-248)
const stepSnapshotWait session.Step = "waiting for snapshot"

// runResume says which way the session will come back, asks before a
// transcript resume on a terminal, resumes, and follows the new run as
// `spov fly` follows a launch: exiting the TUI stops the session again
// unless --keep, and Ctrl-C while it boots stops the new run.
//
// @decision(DL-090) @decision(DL-104)
func runResume(ctx context.Context, env *Env, opts resumeOptions) error {
	res, err := env.config()
	if err != nil {
		return err
	}
	c, err := env.client(ctx)
	if err != nil {
		return err
	}
	view, err := c.GetSession(ctx, opts.Ref)
	if err != nil {
		return sessionError(opts.Ref, err)
	}
	// The checkout is verified once, before anything starts: it decides
	// the base commit sent, whether the exit syncs back, and --sync.
	//
	// @decision(DL-104)
	synced := view.Sync != nil && !opts.NoSync
	var checkout git.LocalCheckout
	var cerr error
	if view.Sync != nil {
		checkout, cerr = env.verifySyncCheckout(ctx, res.Config, view)
	}
	if opts.Sync && view.Resume != nil {
		switch {
		case view.Sync == nil:
			return fmt.Errorf("session %s was not started from a checkout, so --sync has nothing to bring back", viewName(view))
		case cerr != nil:
			return fmt.Errorf("--sync needs the session's checkout: %w", cerr)
		}
	}
	// Before the question, so nobody agrees to a resume that cannot
	// start its TUI.
	//
	// @decision(DL-240)
	if !opts.NoAttach && !opts.JSON && !opts.Web && !opts.Desktop {
		if err := checkLocalClient(ctx, env, res.Config, flyOptions{AllowVersionMismatch: opts.AllowVersionMismatch}); err != nil {
			return err
		}
	}
	// @decision(DL-268) @decision(DL-270)
	app, err := env.findDesktop(ctx, res.Config, opts.Desktop)
	if err != nil {
		return err
	}
	defer app.release()
	if err := env.agreeToResume(view, opts.Yes); err != nil {
		return err
	}
	if synced && cerr != nil && !opts.Keep && !opts.NoAttach && !opts.JSON {
		leaving := "leaving the TUI"
		if opts.Web {
			leaving = "closing the web UI"
		}
		if opts.Desktop {
			leaving = "closing the desktop app"
		}
		_, _ = fmt.Fprintf(env.Err, "note: %v\n  %s will keep the session running; `spov stop %s --sync` from the checkout brings its work back\n",
			cerr, leaving, viewName(view))
	}
	req := server.ResumeRequest{TimeoutSecs: int(opts.Timeout / time.Second)}
	// @decision(DL-098)
	req.SyncBundle = env.resumeSeed(ctx, view, checkout, cerr)
	name := viewName(view)
	// The launch view, as fly draws it, from the wait for a pending
	// snapshot to the server's own steps.
	//
	// @decision(DL-248)
	pending := view.Resume != nil && view.Resume.Pending
	if !opts.JSON {
		env.startUpdateCheck(ctx)
		if lv := env.launchView(); lv != nil {
			if pending {
				lv.prependStep(stepSnapshotWait)
			}
			lv.Open()
			defer lv.Close()
			defer func() { env.activeView = nil }()
			env.activeView = lv
		}
		if pending && env.activeView != nil {
			env.activeView.Start(stepSnapshotWait)
		} else if pending {
			_, _ = fmt.Fprintf(env.Err, "%s...\n", stepSnapshotWait)
		}
	}
	view, err = c.Resume(ctx, view.ID, req)
	if pending && env.activeView != nil {
		env.activeView.Done(stepSnapshotWait)
	}
	if err != nil {
		closeView(env)
		return resumeError(name, err)
	}
	if opts.JSON {
		return writeJSON(env.Out, view)
	}
	// A resume may have renamed it, when its name was taken meanwhile.
	name = viewName(view)
	// The new run is what is billing; Ctrl-C while it boots ends it
	// unless --keep, and says which.
	//
	// @decision(DL-239)
	view, err = env.followLaunch(ctx, c, view.ID, name, !opts.Keep)
	if err != nil {
		closeView(env)
		return err
	}
	sess, err := env.connectSession(ctx, c, view)
	// @decision(DL-239)
	if err != nil && ctx.Err() != nil && !opts.Keep {
		closeView(env)
		return abandonLaunch(ctx, env, c, view)
	}
	if err != nil {
		closeView(env)
		printAttachHintMode(env, viewName(view), synced)
		return err
	}
	if opts.NoAttach {
		closeView(env)
		printSessionSummary(env, sess)
		printAttachHintMode(env, sess.Name(), synced)
		detach(env, sess)
		return nil
	}
	cfg := res.Config
	// @decision(DL-254) @decision(DL-025)
	if opts.Web || opts.Desktop {
		expected, source := expectedOpenCodeVersion(ctx, env, cfg)
		if err := checkServerVersion(env, expected, source, sess, opts.AllowVersionMismatch); err != nil && ctx.Err() == nil {
			closeView(env)
			printSessionSummary(env, sess)
			printAttachHintMode(env, sess.Name(), synced)
			detach(env, sess)
			return err
		}
		env.warnDesktop(app, expected, source)
		closeView(env)
		printSessionSummary(env, sess)
		conversation := ""
		if opts.Desktop {
			conversation = openingConversation(ctx, env, c, view.ID)
		}
		if err := env.openGUI(ctx, c, sess, app, conversation); err != nil {
			printAttachHintMode(env, sess.Name(), synced)
			detach(env, sess)
			return err
		}
		finish := finishOptions{keep: opts.Keep, sync: synced, web: opts.Web, desktop: opts.Desktop}
		if synced {
			finish.noCheckout = cerr
		}
		return env.finishSession(ctx, c, cfg, sess, finish)
	}
	binary, err := prepareTUI(ctx, env, cfg, sess, flyOptions{AllowVersionMismatch: opts.AllowVersionMismatch})
	closeView(env)
	// @decision(DL-239)
	if err != nil && ctx.Err() != nil && !opts.Keep {
		detach(env, sess)
		return abandonLaunch(ctx, env, c, sess.View)
	}
	if err != nil {
		printSessionSummary(env, sess)
		printAttachHintMode(env, sess.Name(), synced)
		detach(env, sess)
		return err
	}
	// @decision(DL-245)
	env.pauseForWarnings(ctx)
	// @decision(DL-239)
	if ctx.Err() != nil && !opts.Keep {
		detach(env, sess)
		return abandonLaunch(ctx, env, c, sess.View)
	}
	if err := handOver(ctx, env, sess, binary, ""); err != nil {
		if ctx.Err() != nil && !opts.Keep {
			detach(env, sess)
			return abandonLaunch(ctx, env, c, sess.View)
		}
		printSessionSummary(env, sess)
		printAttachHintMode(env, sess.Name(), synced)
		detach(env, sess)
		return err
	}
	// @decision(DL-242) @decision(DL-104)
	finish := finishOptions{keep: opts.Keep, sync: synced}
	if synced {
		finish.noCheckout = cerr
	}
	return env.finishSession(ctx, c, cfg, sess, finish)
}

// resumeWords is what a resume brings back, by mode, worded as the web
// app words it.
//
// @decision(DL-090)
func resumeWords(r *server.ResumeView) string {
	if r.Mode == server.ResumeSnapshot {
		words := "from its snapshot: the workspace comes back as it was when it stopped, uncommitted changes included"
		if r.Pending {
			words += " (the snapshot is still being taken, so the resume waits for it)"
		}
		return words
	}
	return "from its transcript: the repositories are cloned fresh and the conversation is restored; uncommitted changes and installed packages are gone"
}

// agreeToResume says how view would resume, and for a transcript resume
// asks on a terminal unless yes; off a terminal it needs yes.
//
// @decision(DL-090)
func (e *Env) agreeToResume(view server.SessionView, yes bool) error {
	name := viewName(view)
	if view.Resume == nil {
		return notResumable(view)
	}
	_, _ = fmt.Fprintf(e.Err, "resuming %s %s\n", name, resumeWords(view.Resume))
	if view.Resume.Mode != server.ResumeTranscript || yes {
		return nil
	}
	ok, err := e.confirm("resume it from the transcript? [y/N] ")
	if err != nil {
		return fmt.Errorf("%w; pass --yes to resume from the transcript", err)
	}
	if !ok {
		return fmt.Errorf("not resumed")
	}
	return nil
}

// offerResume asks, on a terminal, whether to resume the stopped session
// attach was asked to join, and resumes it on yes; attach then waits and
// joins as usual. Off a terminal it names `spov resume`.
//
// @decision(DL-090) @decision(DL-025)
func (e *Env) offerResume(ctx context.Context, c *client.Client, view server.SessionView) (server.SessionView, error) {
	name := viewName(view)
	_, _ = fmt.Fprintf(e.Err, "session %s has stopped; it can be resumed %s\n", name, resumeWords(view.Resume))
	ok, err := e.confirm("resume it? [y/N] ")
	if err != nil {
		return view, fmt.Errorf("session %s is %s; `spov resume %s` reopens it", name, view.State, name)
	}
	if !ok {
		return view, fmt.Errorf("not resumed; `spov resume %s` reopens it later", name)
	}
	req := server.ResumeRequest{}
	// @decision(DL-098) @decision(DL-104)
	if res, err := e.config(); err == nil && view.Sync != nil {
		checkout, cerr := e.verifySyncCheckout(ctx, res.Config, view)
		req.SyncBundle = e.resumeSeed(ctx, view, checkout, cerr)
	}
	resumed, err := c.Resume(ctx, view.ID, req)
	if err != nil {
		return view, resumeError(name, err)
	}
	return resumed, nil
}

// resumeSeed is a synced session's base commit, bundled from the checkout
// here, for a resume from its transcript; empty otherwise. When it cannot
// be sent it says why, since the resumed workspace may then lack the
// session's unpushed commits. The checkout and its verification error are
// the caller's one `verifySyncCheckout`, so the seed and the exit's sync
// cannot disagree.
//
// @decision(DL-098) @decision(DL-104)
func (e *Env) resumeSeed(ctx context.Context, view server.SessionView, checkout git.LocalCheckout, err error) string {
	if view.Sync == nil || view.Resume == nil || view.Resume.Mode != server.ResumeTranscript {
		return ""
	}
	if err == nil {
		// A session with no platform has no clone to build on, so its
		// bundle holds the whole history, as its launch's did.
		remote := checkout.Remote
		if len(view.Repos) == 1 && view.Repos[0].Platform == "" {
			remote = ""
		}
		var bundle []byte
		if bundle, err = git.BundleCommit(ctx, checkout.Root, remote, view.Sync.BaseCommit); err == nil {
			return base64.StdEncoding.EncodeToString(bundle)
		}
		// @decision(DL-177)
		if tooLarge := (*git.SeedTooLargeError)(nil); errors.As(err, &tooLarge) {
			err = seedTooLarge(tooLarge, git.LocalCheckout{}, "")
		}
	}
	_, _ = fmt.Fprintf(e.Err, "note: the session's starting commit is not sent (%v); unless it was pushed, the resumed workspace"+
		" starts on the default branch without it\n", err)
	return ""
}

// notResumable explains a session that offers no resume.
func notResumable(view server.SessionView) error {
	name := viewName(view)
	switch {
	case view.State == store.StateRunning || view.State == store.StateStarting:
		return fmt.Errorf("session %s is %s; `spov attach %s` joins it", name, view.State, name)
	case view.Job != nil:
		return fmt.Errorf("session %s is job %s's, and a job is not resumed; `spov jobs show %s` shows how it ended", name, view.Job.ID, view.Job.ID)
	}
	return fmt.Errorf("session %s cannot be resumed: it never ran, it is not yours, or this server keeps no sessions; `spov fly` starts a new one", name)
}

// resumeError keeps the server's reason for a refused resume.
func resumeError(name string, err error) error {
	return fmt.Errorf("resume %s: %w", name, err)
}

// confirm asks a yes-or-no question on the terminal, defaulting to no.
//
// @decision(DL-090)
func (e *Env) confirm(prompt string) (bool, error) {
	if e.Confirm != nil {
		return e.Confirm(prompt)
	}
	if e.Stdin == nil || !term.IsTerminal(int(e.Stdin.Fd())) {
		return false, fmt.Errorf("no terminal to ask on")
	}
	_, _ = fmt.Fprint(e.Err, prompt)
	line, err := bufio.NewReader(e.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return false, nil
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, nil
	}
	return false, nil
}

// completeResumable offers the caller's newest resumable sessions from a
// server that is already up.
//
// @decision(DL-090) @decision(DL-023)
func completeResumable(env *Env) cobra.CompletionFunc {
	return completeWithin(env, func(ctx context.Context, prefix string) []cobra.Completion {
		c, ok := env.existingClient(ctx)
		if !ok {
			return nil
		}
		page, err := c.ListSessions(ctx, client.Page{States: []string{string(store.StateStopped), string(store.StateFailed)}, Limit: server.MaxPageSize})
		if err != nil {
			return nil
		}
		var out []cobra.Completion
		for _, s := range page.Sessions {
			if s.Resume == nil || !strings.HasPrefix(s.Name, prefix) {
				continue
			}
			out = append(out, cobra.CompletionWithDesc(s.Name, s.Resume.Mode))
		}
		return out
	})
}
