package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jimutt/spov/internal/git"
	"github.com/jimutt/spov/internal/server"
	"github.com/jimutt/spov/internal/server/client"
	"github.com/jimutt/spov/internal/store"
)

// newStopCmd ends sessions and terminates their sandboxes. A job's
// session is stopped like any other, which cancels the job.
//
// @decision(DL-023) @decision(DL-029) @decision(DL-002)
func newStopCmd(env *Env) *cobra.Command {
	var (
		all    bool
		sync   bool
		yes    bool
		asJSON bool
	)
	cmd := &cobra.Command{
		Use:   "stop [name|id]",
		Short: "Stop a spov session and terminate its sandbox",
		// @decision(DL-249)
		Example: `  # end one session
  spov stop spov-20261204-101500
  # bring its work to this checkout first
  spov stop spov-20261204-101500 --sync
  # end every running session
  spov stop --all`,
		Long: "Stop a spov session: its sandbox is terminated and stops billing. `spov resume` reopens it\n" +
			"later in a new sandbox, and on a hosted server its transcript stays readable on the web.\n\n" +
			"Stopping a job's session cancels the job, as `spov jobs cancel` does.",
		Args: cobra.MaximumNArgs(1),
		// @decision(DL-023)
		ValidArgsFunction: completeSessions(env),
		RunE: func(cmd *cobra.Command, args []string) error {
			if all && len(args) > 0 {
				return fmt.Errorf("give either a session or --all, not both")
			}
			if !all && len(args) == 0 {
				return fmt.Errorf("name a session to stop, or pass --all")
			}
			if all && sync {
				return fmt.Errorf("--sync cannot be used with --all")
			}

			if all && asJSON {
				return fmt.Errorf("--json cannot be used with --all")
			}

			c, err := env.client(cmd.Context())
			if err != nil {
				return err
			}
			if all {
				return stopAll(cmd.Context(), env, c, yes)
			}
			return stopOne(cmd.Context(), env, c, args[0], sync, asJSON)
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "stop every running spov session, cancelling the jobs among them")
	// @decision(DL-253)
	cmd.Flags().BoolVar(&yes, "yes", false, "with --all, cancel the jobs among them without asking")
	// @decision(DL-027)
	cmd.Flags().BoolVar(&sync, "sync", false,
		"sync the sandbox repository's commits and working-tree changes back to the local checkout before stopping")
	// @decision(DL-281)
	jsonFlag(cmd, &asJSON)
	return cmd
}

func stopOne(ctx context.Context, env *Env, c *client.Client, ref string, sync, asJSON bool) error {
	var back *SyncBackView
	// Read first only to say whether a job was cancelled (and to resolve
	// the session when --sync is given); without --sync, a failed read
	// leaves that out and the delete decides.
	view, getErr := c.GetSession(ctx, ref)
	// @decision(DL-027)
	if sync {
		if getErr != nil {
			return sessionError(ref, getErr)
		}
		if view.Job != nil {
			return fmt.Errorf("--sync is for interactive sessions, not autonomous jobs")
		}
		if _, ok := singleViewRepo(view); !ok {
			n := len(view.Repos)
			if n == 0 {
				n = len(view.Clones)
			}
			return fmt.Errorf("session %s has %d repositories; --sync supports single-repository sessions only",
				displayName(view), n)
		}
		if view.State != store.StateRunning {
			return fmt.Errorf("session %s is %s and has no running sandbox to sync from", displayName(view), view.State)
		}
		res, err := env.config()
		if err != nil {
			return err
		}
		// @decision(DL-243)
		landed, err := env.syncSessionBack(ctx, c, res.Config, view)
		block := env.closingBlock()
		if err != nil {
			repo, _ := singleViewRepo(view)
			block.syncFailed(repo.Owner+"/"+repo.Name, viewName(view), err)
			return &ExitError{Code: 1}
		}
		if asJSON {
			back = syncBackView(landed)
		} else {
			block.synced(landed, viewName(view))
		}
	}
	if err := c.DeleteSession(ctx, ref); err != nil {
		err = sessionError(ref, err)
		if back != nil && !back.NoChanges {
			where := back.Branch
			if !back.InPlace {
				where = back.FallbackBranch
			}
			return fmt.Errorf("the work was brought back, to %s, but the sandbox was not stopped: %w", where, err)
		}
		return err
	}
	if asJSON {
		// The sandbox is stopped whatever this read says.
		after, err := c.GetSession(ctx, ref)
		if err != nil && getErr != nil {
			return fmt.Errorf("stopped %s, but it could not be read: %w", ref, err)
		}
		if err == nil {
			view = after
		} else {
			view.State = store.StateStopped
		}
		return writeJSON(env.Out, StopView{SessionView: view, SyncBack: back})
	}
	_, err := fmt.Fprintln(env.Out, stoppedLine(ref, view.Job))
	return err
}

// StopView is what `spov stop --json` prints: the stopped session, and
// where a --sync landed its work.
//
// @decision(DL-281) @decision(DL-023)
type StopView struct {
	server.SessionView
	SyncBack *SyncBackView `json:"sync_back,omitempty"`
}

// SyncBackView is where a sync-back landed.
type SyncBackView struct {
	NoChanges bool `json:"no_changes,omitempty"`
	InPlace   bool `json:"in_place,omitempty"`
	// Branch is the checkout's branch, and FallbackBranch the new one
	// the work is on when it did not land in place, with the reason.
	Branch         string `json:"branch,omitempty"`
	FallbackBranch string `json:"fallback_branch,omitempty"`
	Reason         string `json:"reason,omitempty"`
	// Vetoed says it was kept out of the checkout for safety, so the
	// branch is to be read before it is checked out.
	Vetoed       bool `json:"vetoed,omitempty"`
	Commits      int  `json:"commits"`
	FilesChanged int  `json:"files_changed"`
}

func syncBackView(r git.SyncResult) *SyncBackView {
	return &SyncBackView{
		NoChanges: r.NoChanges, InPlace: r.InPlace, Branch: r.Branch, FallbackBranch: r.FallbackBranch,
		Reason: r.Reason, Vetoed: r.Vetoed, Commits: r.Commits, FilesChanged: r.FilesChanged,
	}
}

// stoppedLine reports a stop, naming the job it cancelled when the
// session belonged to an unfinished one.
//
// @decision(DL-023)
func stoppedLine(name string, job *server.SessionJobView) string {
	if job == nil || job.State.Terminal() {
		return fmt.Sprintf("Stopped %s.", name)
	}
	return fmt.Sprintf("Stopped %s and cancelled its job %s.", name, job.ID)
}

// stopAll terminates every live session, continuing past failures: one
// sandbox that refuses to stop must not leave the rest billing.
//
// @decision(DL-029)
func stopAll(ctx context.Context, env *Env, c *client.Client, yes bool) error {
	// Every live session, through the cursor. @decision(DL-012)
	var sessions []server.SessionView
	for before := ""; ; {
		page, err := c.ListSessions(ctx, client.Page{States: liveStates(), Limit: server.MaxPageSize, Before: before})
		if err != nil {
			return err
		}
		sessions = append(sessions, page.Sessions...)
		if before = page.Next; before == "" {
			break
		}
	}
	sessions = liveOnly(sessions)
	// A held sync job's sandbox holds work nothing else has, so --all
	// leaves it and names the two ways to end it.
	//
	// @decision(DL-102)
	var held []server.SessionView
	sessions = slices.DeleteFunc(sessions, func(s server.SessionView) bool {
		if s.Job != nil && s.Job.Held {
			held = append(held, s)
			return true
		}
		return false
	})
	for _, s := range held {
		_, _ = fmt.Fprintf(env.Err, "spov: left %s: job %s's sandbox is held; `spov jobs apply %s` takes its work,"+
			" `spov jobs release %s` discards it\n", displayName(s), s.Job.ID, s.Job.ID, s.Job.ID)
	}
	if len(sessions) == 0 {
		if len(held) > 0 {
			return nil
		}
		_, err := fmt.Fprintln(env.Out, "No running spov sessions.")
		return err
	}
	// Stopping a job's session cancels the job, so --all asks first when
	// it would.
	//
	// @decision(DL-253)
	var jobs []string
	for _, s := range sessions {
		if s.Job != nil && !s.Job.State.Terminal() {
			jobs = append(jobs, s.Job.ID)
		}
	}
	if len(jobs) > 0 {
		q := fmt.Sprintf("Stop %s, cancelling %s (%s)?", plural(len(sessions), "session"), plural(len(jobs), "job"), strings.Join(jobs, ", "))
		if err := env.confirmRemoval(yes, q, "stop them"); err != nil {
			return err
		}
	}

	var failed int
	for _, s := range sessions {
		if ctx.Err() != nil {
			return fmt.Errorf("interrupted; some sessions may still be running, run `spov ls`")
		}
		if err := c.DeleteSession(ctx, s.ID); err != nil {
			failed++
			_, _ = fmt.Fprintf(env.Err, "spov: %s: %s\n", displayName(s), Printable(err.Error()))
			continue
		}
		_, _ = fmt.Fprintln(env.Out, stoppedLine(displayName(s), s.Job))
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d sessions could not be terminated; they are still billing", failed, len(sessions))
	}
	return nil
}
