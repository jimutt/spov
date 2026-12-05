package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/jimutt/spov/internal/git"
	"github.com/jimutt/spov/internal/jobs"
	"github.com/jimutt/spov/internal/server"
	"github.com/jimutt/spov/internal/server/client"
	"github.com/jimutt/spov/internal/store"
)

// `spov jobs` creates autonomous jobs, reports on them and acts on them.
// Every subcommand is a client of the server API and gains no privileged
// path: a job is created by POST /api/v1/jobs whoever asks for it.
//
// @decision(DL-045) @decision(DL-002) @decision(DL-023)

// newJobsCreateCmd starts a job and exits. A job outlives the terminal
// that started it, so blocking a shell on something that may run for
// hours is the wrong default; the command prints how to follow it, and
// --wait is the opt-in to block.
//
// @decision(DL-045) @decision(DL-023)
func newJobsCreateCmd(env *Env) *cobra.Command {
	var opts createOptions
	cmd := &cobra.Command{
		Use:   "create [goal]",
		Short: "Start an autonomous job in a new sandbox",
		// @decision(DL-249)
		Example: `  spov jobs create "fix the flaky sync test" --repo alice/spov
  spov jobs create --kind report "audit the proxy's routes" --repo alice/spov --wait`,
		Long: "Start an autonomous job: spov launches a sandbox, gives OpenCode the goal, and supervises it.\n\n" +
			"The job outlives this terminal. `spov jobs` reports on it and `spov jobs cancel` ends it.\n\n" +
			"--wait then blocks until it finishes, as `spov jobs wait` does, with the same exit status.\n\n" +
			"Autonomous jobs need a hosted server; a local server refuses them.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			goal, err := readGoal(args, opts.GoalFile)
			if err != nil {
				return err
			}
			opts.Goal = goal
			// @decision(DL-103)
			if opts.Timeout != 0 && !opts.Wait {
				return errors.New("--timeout bounds --wait; add --wait, or leave it out")
			}
			if err := checkTimeout(opts.Timeout); err != nil {
				return err
			}
			return createJob(cmd.Context(), env, opts)
		},
	}
	addJobFlags(env, cmd, &opts, false)
	// @decision(DL-101)
	cmd.Flags().StringVar(&opts.Hold, "hold", "",
		"for --kind sync: how long the sandbox is kept after the job finishes, for spov jobs apply, e.g. 1h;"+
			" sandbox.job_sync_hold, then 30m, when unset")
	// @decision(DL-103)
	cmd.Flags().BoolVar(&opts.Wait, "wait", false,
		"after creating the job, wait until it finishes and exit by how it ended, as spov jobs wait does")
	timeoutFlag(cmd, &opts.Timeout)
	jsonFlag(cmd, &opts.JSON)
	return cmd
}

// jobFlagAnnotation marks the flags addJobFlags registers, so `spov jobs
// schedule edit` can tell a job flag it was given from its own.
//
// @decision(DL-196)
const jobFlagAnnotation = "spov-job-flag"

// addJobFlags registers the flags that describe a job, into opts: the
// one set `spov jobs create`, `spov jobs schedule create` and `spov jobs
// schedule edit` take. forSchedule words --kind and --check without the
// sync kind, which a schedule cannot run.
//
// @decision(DL-196) @decision(DL-045)
func addJobFlags(env *Env, cmd *cobra.Command, opts *createOptions, forSchedule bool) {
	kindHelp := "what the job delivers: pr, report, or sync (run inside a checkout: the work comes back with spov jobs apply)"
	checkHelp := "command that verifies the work, run at the workspace root, e.g. ./repo/scripts/check.sh" +
		" (for --kind sync, in the repository: ./scripts/check.sh); its exit status is one of the job's gates"
	if forSchedule {
		kindHelp = "what each run delivers: pr or report"
		checkHelp = "command that verifies the work, run at the workspace root, e.g. ./repo/scripts/check.sh;" +
			" its exit status is one of the job's gates"
	}
	cmd.Flags().StringVar(&opts.Kind, "kind", string(store.JobKindPR), kindHelp)
	cmd.Flags().StringArrayVar(&opts.Repos, "repo", nil,
		"repository to work in as owner/name, or platform:owner/name (repeatable); overrides the configured list")
	cmd.Flags().StringVar(&opts.Landing, "landing", "", "workspace directory to start in (defaults to the workspace root)")
	cmd.Flags().StringVar(&opts.GoalFile, "goal-file", "", "read the goal from a file")
	// Gate 1 of the job's verdict. It is workspace-relative, so the help's
	// example names the repository directory.
	//
	// @decision(DL-050) @decision(DL-037)
	// A sync job lands in its repository, so its check is relative to it.
	//
	// @decision(DL-100)
	cmd.Flags().StringVar(&opts.Check, "check", "", checkHelp)
	// @decision(DL-137)
	cmd.Flags().StringVar(&opts.PRPolicy, "pr-policy", "",
		"for --kind pr: whose instructions say how the branch is made and the pull request opened,"+
			" spov (the default) or goal (the goal's own)")
	// @decision(DL-138)
	cmd.Flags().BoolVar(&opts.NoPrep, "no-prep", false,
		"skip the preparation pass: no model reads the goal before the job starts, and no check is proposed")
	// @decision(DL-014)
	cmd.Flags().StringVar(&opts.Model, "model", "",
		"model to run on as provider/model, e.g. anthropic/claude-sonnet-5; your account default when unset")
	// @decision(DL-190)
	addReasoningFlag(env, cmd, &opts.Reasoning)
	// @decision(DL-049)
	cmd.Flags().StringVar(&opts.MaxDuration, "max-duration", "",
		"how long the job may run unattended, e.g. 45m; sandbox.job_max_duration, then your account's default,"+
			" then 1h, when unset, and never more than your limit")
	// @decision(DL-043)
	cmd.Flags().StringVar(&opts.GitAccess, "git-access", "",
		"how far the sandbox's git credentials reach: repos (the job's) or all (every repository they can);"+
			" sandbox.job_git_access, then your account's job default, then repos, when unset")
	addRoutedFlags(cmd, &opts.Routed, "sandbox.job_credentials")
	addTemplateFlags(env, cmd, &opts.Template, "sandbox.job_template")
	addEnvFlag(cmd, &opts.Env)
	for _, name := range jobFlagNames {
		_ = cmd.Flags().SetAnnotation(name, jobFlagAnnotation, []string{"true"})
	}
	// @decision(DL-256)
	kinds := []store.JobKind{store.JobKindPR, store.JobKindReport, store.JobKindSync}
	if forSchedule {
		kinds = kinds[:2]
	}
	registerJobFlagCompletions(env, cmd, kinds...)
}

// jobFlagNames are the flags addJobFlags registers.
//
// @decision(DL-196)
var jobFlagNames = []string{
	"kind", "repo", "landing", "goal-file", "check", "pr-policy", "no-prep", "model", "reasoning",
	"max-duration", "git-access", "credentials", "no-credentials", "template", "no-template", "env",
}

type createOptions struct {
	// @decision(DL-075)
	Routed routedFlags
	// @decision(DL-122)
	Template templateFlags
	// Env are --env KEY=VALUE.
	//
	// @decision(DL-096)
	Env  []string
	Goal string
	// GoalFile is --goal-file, read into Goal before a create.
	//
	// @decision(DL-196)
	GoalFile string
	Kind     string
	Model    string
	// Reasoning is --reasoning. @decision(DL-190)
	Reasoning string
	Repos     []string
	Landing   string
	// Check is the repo's own check command; gate 1 of the verdict.
	//
	// @decision(DL-050)
	Check string
	// MaxDuration is the job's wall clock, as a duration.
	//
	// @decision(DL-049)
	MaxDuration string
	// GitAccess is --git-access; empty falls back to sandbox.job_git_access.
	//
	// @decision(DL-043)
	GitAccess string
	// JSON prints the created job's view instead of the queued line.
	//
	// @decision(DL-023)
	JSON bool
	// Wait and Timeout are --wait and --timeout: wait for the job after
	// creating it.
	//
	// @decision(DL-103)
	Wait    bool
	Timeout time.Duration
	// Hold is --hold, a sync job's hold.
	//
	// @decision(DL-101)
	Hold string
	// PRPolicy is --pr-policy.
	//
	// @decision(DL-137)
	PRPolicy string
	// NoPrep is --no-prep.
	//
	// @decision(DL-138)
	NoPrep bool
}

// readGoal takes the goal from the argument or from a file. A goal is
// often a paragraph, and shells make that awkward as an argument, so
// --goal-file exists.
//
// @decision(DL-045)
func readGoal(args []string, file string) (string, error) {
	switch {
	case file != "" && len(args) > 0:
		return "", errors.New("give the goal as an argument or with --goal-file, not both")
	case file != "":
		b, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("reading the goal: %w", err)
		}
		return strings.TrimSpace(string(b)), nil
	case len(args) == 1:
		return strings.TrimSpace(args[0]), nil
	}
	return "", errors.New("a job needs a goal: `spov jobs create \"fix the failing test\"` or --goal-file")
}

// createJob creates the job, kept out of cobra so it can be driven end
// to end against an in-process server.
//
// @decision(DL-045)
func createJob(ctx context.Context, env *Env, opts createOptions) error {
	req, c, err := jobRequest(ctx, env, opts)
	if err != nil {
		return err
	}
	job, err := c.CreateJob(ctx, req)
	if err != nil {
		return jobError(err)
	}
	// With --wait and --json the output is one document per line, this
	// view first so the IDs are known before the job runs.
	//
	// @decision(DL-023) @decision(DL-103)
	if opts.JSON && opts.Wait {
		err = writeJSONLine(env.Out, job)
	} else if opts.JSON {
		err = writeJSON(env.Out, job)
	} else {
		_, err = fmt.Fprintf(env.Out, "Queued job %s.\n", job.ID)
	}
	if err != nil {
		return err
	}
	printJobHints(env, job)
	if opts.Wait {
		return waitAndReport(ctx, env, c, job.ID, opts.Timeout, opts.JSON, true)
	}
	return nil
}

// printJobHints names on stderr how to follow a job that was just
// started, by `spov jobs create` or a schedule's run.
//
// @decision(DL-025) @decision(DL-196)
func printJobHints(env *Env, job server.JobView) {
	// @decision(DL-251)
	session := jobSession(job.ID)
	rows := [][2]string{
		{"spov jobs show " + job.ID, "where it has got to"},
		{"spov jobs wait " + job.ID, "until it ends"},
		{"spov attach " + session, "join it once it has started"},
		{"spov jobs cancel " + job.ID, "end it"},
	}
	width := 0
	for _, r := range rows {
		width = max(width, len(r[0]))
	}
	_, _ = fmt.Fprintln(env.Err)
	for _, r := range rows {
		_, _ = fmt.Fprintf(env.Err, "  %-*s   %s\n", width, r[0], r[1])
	}
	_, _ = fmt.Fprintln(env.Err)
}

// jobSession is a job's session as `spov ls` names it, which every
// session command takes.
//
// @decision(DL-251)
func jobSession(jobID string) string { return "job-" + strings.ToLower(jobID) }

// checkPRPolicy refuses a --pr-policy the server would refuse, before
// it is asked, as the server checks again.
//
// @decision(DL-137)
func checkPRPolicy(policy string, kind store.JobKind) error {
	switch store.PRPolicy(policy) {
	case "", store.PRPolicySpov, store.PRPolicyGoal:
		if policy != "" && kind != store.JobKindPR {
			return errors.New("--pr-policy is for --kind pr")
		}
	default:
		return fmt.Errorf("--pr-policy takes goal or spov, not %q", policy)
	}
	return nil
}

// jobRequest builds the job request opts describe, from the flags and
// the configuration, as `spov jobs create` sends it and a schedule
// stores it, with the client it asked along the way.
//
// @decision(DL-045) @decision(DL-196)
func jobRequest(ctx context.Context, env *Env, opts createOptions) (server.JobRequest, *client.Client, error) {
	if opts.Goal == "" {
		return server.JobRequest{}, nil, errors.New("a job needs a goal")
	}
	// @decision(DL-190)
	if err := checkReasoning(opts.Model, opts.Reasoning); err != nil {
		return server.JobRequest{}, nil, err
	}
	if err := checkPRPolicy(opts.PRPolicy, store.JobKind(opts.Kind)); err != nil {
		return server.JobRequest{}, nil, err
	}
	res, err := env.config()
	if err != nil {
		return server.JobRequest{}, nil, err
	}
	cfg := res.Config
	// A job never takes sandbox.template.
	//
	// @decision(DL-122)
	template, templateKey, templateConfigured := templateFor(cfg, opts.Template, true)
	if template != "" {
		underTemplate(env, &cfg, template, true)
	}
	// @decision(DL-096)
	vars, err := launchEnv(cfg.Sandbox.Env, opts.Env, cfg.Sandbox.Addons)
	if err != nil {
		return server.JobRequest{}, nil, err
	}
	c, err := env.client(ctx)
	if err != nil {
		return server.JobRequest{}, nil, err
	}
	if templateConfigured {
		if err := checkConfiguredTemplate(ctx, c, template, templateKey); err != nil {
			return server.JobRequest{}, nil, err
		}
	}
	// A sync job is seeded from the checkout it is created in, as a
	// synced `spov fly`, and checked before the server is asked.
	//
	// @decision(DL-100)
	var refs []server.RepoRef
	var seed *server.SessionSyncRequest
	if store.JobKind(opts.Kind) == store.JobKindSync {
		if len(opts.Repos) > 1 {
			return server.JobRequest{}, nil, errors.New("a sync job works in one repository, the checkout's; drop the extra --repo flags")
		}
		ref, req, checkout, err := env.resolveSyncLaunch(ctx, c, cfg, opts.Repos)
		var mismatch repoMismatchError
		if errors.As(err, &mismatch) {
			return server.JobRequest{}, nil, fmt.Errorf("a sync job starts from the checkout it is created in (%s), which does not match --repo %s; drop --repo",
				mismatch.checkout, mismatch.flag)
		}
		if err != nil {
			return server.JobRequest{}, nil, fmt.Errorf("a sync job starts from the checkout it is created in: %w", err)
		}
		if ref.Platform == "" {
			env.launchWarning(bundleOnlyNote(checkout))
		}
		refs, seed = []server.RepoRef{ref}, req
	} else {
		if opts.Hold != "" {
			return server.JobRequest{}, nil, errors.New("--hold is for --kind sync")
		}
		if refs, err = env.resolveRepoRefs(ctx, c, cfg, opts.Repos); err != nil {
			return server.JobRequest{}, nil, err
		}
	}
	// The same sandbox shape, image, egress and git identity a `spov fly`
	// would send, so a `pr` job's commits are attributed to the caller.
	//
	// @decision(DL-044) @decision(DL-002)
	identity := env.gitIdentity(ctx, cfg, git.Identity{})
	if warning := identityWarning(identity); warning != "" {
		env.launchWarning(warning)
	}
	sb := cfg.Sandbox
	return server.JobRequest{
		Goal:    opts.Goal,
		Kind:    store.JobKind(opts.Kind),
		Repos:   refs,
		Landing: opts.Landing,
		Check:   opts.Check,
		Model:   opts.Model,
		// @decision(DL-190)
		Reasoning: strings.TrimSpace(opts.Reasoning),
		// @decision(DL-049)
		MaxDuration:          firstNonEmpty(opts.MaxDuration, configuredDuration(sb.JobMaxDuration)),
		MaxDurationPreferred: opts.MaxDuration == "" && sb.JobMaxDuration > 0,
		Image:                sb.Image,
		// @decision(DL-033)
		Addons: sb.Addons,
		Apt:    sb.Apt,
		// @decision(DL-096)
		Env: vars,
		// @decision(DL-122)
		Template: template,
		Egress:   sb.Egress,
		// @decision(DL-068)
		EgressExtraDomains: sb.EgressExtraDomains,
		// No timeout and no idle timeout: the server derives both from
		// the job's wall clock and ignores the request's.
		//
		// @decision(DL-049)
		Sandbox: server.SandboxConfigView{
			CPU: sb.CPU, CPULimit: sb.CPULimit, MemoryMiB: sb.MemoryMiB, MemoryLimitMiB: sb.MemoryLimitMiB,
			Regions: sb.Regions, Cloud: sb.Cloud, Workdir: sb.Workdir, InboundCIDRs: sb.InboundCIDRs,
		},
		Git: server.GitIdentityView{Name: identity.Name, Email: identity.Email},
		// @decision(DL-043)
		GitAccess:          store.GitAccess(firstNonEmpty(opts.GitAccess, sb.JobGitAccess)),
		GitAccessPreferred: opts.GitAccess == "" && sb.JobGitAccess != "",
		// @decision(DL-042)
		CredentialPreference: credentialPreference(cfg),
		// A job never takes sandbox.credentials.
		//
		// @decision(DL-075)
		Credentials: opts.Routed.Names, NoCredentials: opts.Routed.None,
		CredentialsPreferred: sb.JobCredentials, Needs: sb.Needs,
		// @decision(DL-100) @decision(DL-101)
		Sync:          seed,
		Hold:          syncHold(opts, sb.JobSyncHold),
		HoldPreferred: seed != nil && opts.Hold == "" && sb.JobSyncHold > 0,
		// @decision(DL-137)
		PRPolicy: store.PRPolicy(opts.PRPolicy),
		// @decision(DL-138)
		SkipPrep: opts.NoPrep,
	}, c, nil
}

// syncHold is the hold a sync job asks for: --hold, else the config's.
//
// @decision(DL-101)
func syncHold(opts createOptions, configured time.Duration) string {
	if store.JobKind(opts.Kind) != store.JobKindSync {
		return ""
	}
	return firstNonEmpty(opts.Hold, configuredDuration(configured))
}

// jobError turns the server's refusals into something a terminal can
// act on. A 501 is the one worth rewriting: "not implemented" reads as
// a missing feature rather than as the wrong kind of server.
//
// @decision(DL-045) @decision(DL-046)
func jobError(err error) error {
	if client.StatusOf(err) == http.StatusNotImplemented {
		return fmt.Errorf("%w\n\n"+
			"Autonomous jobs need a hosted spov server with a supervisor;"+
			" a local server has neither. `spov login --server <url>` signs in to one and uses it from now on", err)
	}
	return err
}

// newJobsCmd is the job group. Called bare it lists, as `jobs list`
// does. Following a job is this listing, the web page and `jobs wait`
// (which `create --wait` also runs).
//
// @decision(DL-045) @decision(DL-023) @decision(DL-103)
func newJobsCmd(env *Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "jobs",
		Short: "Create, list and act on autonomous jobs",
		Args:  cobra.NoArgs,
	}
	listJobs(env, cmd)
	list := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List autonomous jobs",
		Args:    cobra.NoArgs,
	}
	listJobs(env, list)
	cmd.AddCommand(newJobsCreateCmd(env), list, newJobsShowCmd(env), newJobsReportCmd(env),
		newJobsCancelCmd(env), newJobsResumeCmd(env), newJobsInterruptCmd(env), newJobsWaitCmd(env),
		// @decision(DL-102)
		newJobsApplyCmd(env), newJobsReleaseCmd(env),
		// @decision(DL-196)
		newJobsScheduleCmd(env))
	return cmd
}

// listJobs makes cmd list the caller's jobs, newest first, a page at a
// time, with every unfinished job on the first page however old.
//
// @decision(DL-045) @decision(DL-023) @decision(DL-012)
func listJobs(env *Env, cmd *cobra.Command) {
	var asJSON bool
	var pf pageFlags
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := pf.check(); err != nil {
			return err
		}
		c, err := env.client(cmd.Context())
		if err != nil {
			return err
		}
		var unfinished []string
		for _, st := range store.JobCounts {
			unfinished = append(unfinished, string(st))
		}
		l, err := pageThrough(cmd.Context(), func(ctx context.Context, p client.Page) ([]server.JobView, string, int, error) {
			page, err := c.ListJobs(ctx, p)
			return page.Jobs, page.Next, page.Total, err
		}, pf, unfinished)
		if err != nil {
			return jobError(err)
		}
		if asJSON {
			return writeJSON(env.Out, jobsBody{Jobs: orEmpty(l.rows), Next: l.next, Total: l.total})
		}
		if err := writeJobTable(env, l.rows, env.now()); err != nil {
			return err
		}
		return writeFooter(env, l.footer("spov jobs", "unfinished", pf))
	}
	pf.add(cmd)
	jsonFlag(cmd, &asJSON)
}

// newJobsCancelCmd ends a job for good; `spov jobs resume` is the other
// way out of blocked or steered.
//
// @decision(DL-045) @decision(DL-054)
func newJobsCancelCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "cancel <job>",
		Short: "Cancel a job and terminate its sandbox",
		Args:  needArgs(1, 1),
		// @decision(DL-023)
		ValidArgsFunction: completeJobs(env, true),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.client(cmd.Context())
			if err != nil {
				return err
			}
			if err := c.CancelJob(cmd.Context(), jobArg(args[0])); err != nil {
				// @decision(DL-102)
				return heldCancelHint(cmd.Context(), c, jobArg(args[0]), jobError(err))
			}
			_, err = fmt.Fprintf(env.Out, "Cancelled job %s.\n", jobArg(args[0]))
			return err
		},
	}
}

// newJobsResumeCmd hands a steered or blocked job back to its loop. A
// message typed into the session never resumes a job; this command is
// the act that does.
//
// @decision(DL-054) @decision(DL-045) @decision(DL-049)
func newJobsResumeCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "resume <job>",
		Short: "Hand a taken-over job back to its loop",
		Long: "Resume a job that is steered or blocked.\n\n" +
			"A job is steered once someone takes it over: by a message, by attaching and typing, or by " +
			"`spov jobs interrupt`. Resuming starts its agent working towards its goal again, and the job " +
			"finishes on its own as it would have if nobody had taken it over. " +
			"A resumed job keeps the time it has left on its wall clock; resuming never adds time.",
		Args: needArgs(1, 1),
		// @decision(DL-023)
		ValidArgsFunction: completeJobs(env, true),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.client(cmd.Context())
			if err != nil {
				return err
			}
			if err := c.ResumeJob(cmd.Context(), jobArg(args[0])); err != nil {
				return jobError(err)
			}
			_, err = fmt.Fprintf(env.Out, "Resumed job %s.\n", jobArg(args[0]))
			return err
		},
	}
}

// newJobsShowCmd prints one job in full, including the goal and the
// result, which the table has no room for.
//
// @decision(DL-045) @decision(DL-023)
func newJobsShowCmd(env *Env) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "show <job>",
		Short: "Show one job in full",
		Args:  needArgs(1, 1),
		// @decision(DL-023)
		ValidArgsFunction: completeJobs(env, false),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.client(cmd.Context())
			if err != nil {
				return err
			}
			job, err := c.GetJob(cmd.Context(), jobArg(args[0]))
			if err != nil {
				return jobError(err)
			}
			if asJSON {
				return writeJSON(env.Out, job)
			}
			return writeJobDetail(env, job)
		},
	}
	jsonFlag(cmd, &asJSON)
	return cmd
}

// newJobsInterruptCmd stops a job's current turn through its session's
// interrupt endpoint, the same call as the web's Interrupt. The server
// moves the job to steered; `spov jobs resume` hands it back.
//
// @decision(DL-023) @decision(DL-053)
func newJobsInterruptCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "interrupt <job>",
		Short: "Interrupt a job's current turn and take the job over",
		Long: "Interrupt the turn a job's agent is running. The job is then steered: it waits for you instead " +
			"of continuing on its own, and its sandbox keeps running.\n\n" +
			"`spov attach <session>` steers it from the terminal, and `spov jobs resume` hands it back to its loop.",
		Args: needArgs(1, 1),
		// @decision(DL-023)
		ValidArgsFunction: completeJobs(env, true),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.client(cmd.Context())
			if err != nil {
				return err
			}
			job, err := c.GetJob(cmd.Context(), jobArg(args[0]))
			if err != nil {
				return jobError(err)
			}
			got, err := c.Interrupt(cmd.Context(), job.SessionID, server.InterruptRequest{})
			if err != nil {
				return jobError(err)
			}
			// interrupted=false is a success too, with two readings, as on
			// the web's Interrupt; the job is taken over either way.
			//
			// @decision(DL-053)
			line := fmt.Sprintf("Interrupted job %s and took it over.", job.ID)
			if !got.Interrupted {
				line = fmt.Sprintf("Took job %s over; either no turn was running,"+
					" or a message that was waiting has just started one.", job.ID)
			}
			if _, err := fmt.Fprintln(env.Out, line); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(env.Err, "\n  spov attach %s\n  spov jobs resume %s\n\n", jobSession(job.ID), job.ID)
			return nil
		},
	}
}

// writeJobTable renders the job list. Age is shown for the same reason
// the session table shows it: a job holds a sandbox for its whole life.
//
// @decision(DL-045) @decision(DL-029)
func writeJobTable(env *Env, jobs []server.JobView, now time.Time) error {
	if len(jobs) == 0 {
		_, err := fmt.Fprintln(env.Out, "No jobs.")
		return err
	}
	// The tabwriter buffers every row and writes on Flush, so a write
	// here cannot fail against the underlying stream; Flush is what
	// reports a broken pipe.
	// The title, else the goal's first line, last and clipped; a partial
	// success says so, as the web does.
	//
	// @decision(DL-250) @decision(DL-101)
	rows := [][]string{{"ID", "KIND", "STATE", "AGE"}}
	titles := []string{"TITLE"}
	for _, j := range jobs {
		state := string(j.State)
		if j.Partial {
			state += ", partly"
		}
		rows = append(rows, []string{j.ID, string(j.Kind), state + heldMark(j.Sync), formatAge(now.Sub(j.CreatedAt))})
		title := j.Title
		if title == "" {
			title = firstLine(j.Goal, titleMax)
		}
		titles = append(titles, title)
	}
	room := env.titleRoom(rows)
	w := tabwriter.NewWriter(env.Out, 0, 0, 2, ' ', 0)
	for i, r := range rows {
		title := titles[i]
		if i > 0 {
			title = titleCell(title, room)
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", r[0], r[1], r[2], r[3], title)
	}
	return w.Flush()
}

// writeJobDetail prints one job. The session id is shown because it is
// how a person reaches the transcript and `spov attach`. What an agent
// wrote goes through Printable.
//
// @decision(DL-045) @decision(DL-136)
func writeJobDetail(env *Env, j server.JobView) error {
	// Buffered until Flush; see writeJobTable.
	w := tabwriter.NewWriter(env.Out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintf(w, "ID\t%s\n", j.ID)
	_, _ = fmt.Fprintf(w, "Kind\t%s\n", j.Kind)
	state := string(j.State)
	// @decision(DL-050)
	if j.Partial {
		state += ", partly"
	}
	// @decision(DL-101)
	state += heldMark(j.Sync)
	_, _ = fmt.Fprintf(w, "State\t%s\n", state)
	if j.Sync != nil && j.Sync.Held {
		held := "held"
		if j.Sync.HeldUntil != nil {
			held = "until about " + formatWhen(*j.Sync.HeldUntil, env.now())
		}
		_, _ = fmt.Fprintf(w, "Held\t%s: spov jobs apply %s takes the work, spov jobs release %s discards it\n",
			held, j.ID, j.ID)
	}
	_, _ = fmt.Fprintf(w, "Session\t%s\n", jobSession(j.ID))
	_, _ = fmt.Fprintf(w, "Created\t%s\n", formatWhen(j.CreatedAt, env.now()))
	if j.StartedAt != nil {
		_, _ = fmt.Fprintf(w, "Started\t%s\n", formatWhen(*j.StartedAt, env.now()))
	}
	if j.StoppedAt != nil {
		_, _ = fmt.Fprintf(w, "Stopped\t%s\n", formatWhen(*j.StoppedAt, env.now()))
	}
	// @decision(DL-235)
	if j.FilesExpiredAt != nil {
		// @decision(DL-252)
		_, _ = fmt.Fprintf(w, "Files expired\t%s\n", formatWhen(*j.FilesExpiredAt, env.now()))
	}
	// When the clock runs out while it counts, and what is left while a
	// person steers.
	//
	// @decision(DL-049)
	if j.MaxDuration != "" {
		_, _ = fmt.Fprintf(w, "Wall clock\t%s\n", formatDurationText(j.MaxDuration))
		d, err := time.ParseDuration(j.MaxDuration)
		used, _ := time.ParseDuration(j.ClockUsed)
		switch {
		case err != nil || j.State.Terminal():
		case j.ClockStartedAt != nil && (j.State == store.JobRunning || j.State == store.JobBlocked):
			_, _ = fmt.Fprintf(w, "Ends by\t%s\n", formatWhen(j.ClockStartedAt.Add(d-used), env.now()))
		case j.State == store.JobSteered:
			_, _ = fmt.Fprintf(w, "Left\t%s, paused while steered\n", humanDuration(max(d-used, 0)))
		}
	}
	// @decision(DL-137)
	if j.PRPolicy == store.PRPolicyGoal {
		_, _ = fmt.Fprintf(w, "Pull requests\tas the goal says\n")
	}
	// @decision(DL-138)
	if j.SkipPrep {
		_, _ = fmt.Fprintf(w, "Preparation\tskipped\n")
	}
	if j.Attempt > 0 {
		_, _ = fmt.Fprintf(w, "Attempt\t%d\n", j.Attempt)
	}
	if j.Error != "" {
		_, _ = fmt.Fprintf(w, "Note\t%s\n", Printable(j.Error))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if err := writeDeliverables(env, j); err != nil {
		return err
	}
	// The verdict is its own block rather than a tabwriter row, since it
	// is one line per gate. It is separate from Error: a succeeded job
	// has a verdict too.
	//
	// @decision(DL-050)
	if strings.TrimSpace(j.Verdict) != "" {
		if _, err := fmt.Fprintf(env.Out, "\nVerdict:\n%s\n", Printable(strings.TrimRight(j.Verdict, "\n"))); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(env.Out, "\nGoal:\n%s\n", Printable(j.Goal))
	return err
}

// firstLine is the goal's opening line, truncated for a table cell. A
// goal is a paragraph; a table row is not.
func firstLine(s string, max int) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	// Runes, not bytes: a goal is user text and slicing bytes cuts a
	// multi-byte character in half, putting invalid UTF-8 in the table.
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

// configuredDuration is the config's job duration as the API takes it,
// or empty when it is unset.
//
// @decision(DL-049)
func configuredDuration(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	return d.String()
}

// writeDeliverables prints a job's inventory, one line per member, then
// what the agent left unfinished.
//
// @decision(DL-051)
func writeDeliverables(env *Env, j server.JobView) error {
	if len(j.Deliverables) > 0 {
		if _, err := fmt.Fprintln(env.Out, "\nDeliverables:"); err != nil {
			return err
		}
		w := tabwriter.NewWriter(env.Out, 0, 0, 2, ' ', 0)
		for _, d := range j.Deliverables {
			_, _ = fmt.Fprintf(w, "  %s\t%s\n", printableLine(string(d.Status)), printableLine(deliverableLine(d)))
		}
		if err := w.Flush(); err != nil {
			return err
		}
	}
	if j.Unfinished != "" {
		if _, err := fmt.Fprintf(env.Out, "\nLeft unfinished:\n%s\n", Printable(j.Unfinished)); err != nil {
			return err
		}
	}
	return nil
}

// deliverableLine describes one member after its status.
//
// @decision(DL-051)
func deliverableLine(d server.DeliverableView) string {
	var line string
	switch d.Kind {
	// @decision(DL-051)
	case store.DeliverablePR:
		noun := git.ChangeNoun(d.Forge)
		line = fmt.Sprintf("%s from %s in %s (%s)", noun, d.Branch, d.Repository, d.Platform)
		if d.Number > 0 {
			line = fmt.Sprintf("%s %s in %s (%s)  %s", noun, git.ChangeRef(d.Forge, d.Number), d.Repository, d.Platform, d.URL)
		}
	// @decision(DL-101)
	case store.DeliverableSync:
		line = fmt.Sprintf("repository %s on %s", d.Repository, d.Branch)
		if d.HeadCommit != "" {
			line += " at " + shortSHA(d.HeadCommit)
		}
	default:
		line = fmt.Sprintf("report %s  %q", d.Path, d.Title)
		if d.Size > 0 {
			line += "  " + formatBytes(d.Size)
		}
	}
	if d.Detail != "" {
		line += "  (" + d.Detail + ")"
	}
	return line
}

// formatBytes is a size for a person.
func formatBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// newJobsReportCmd prints one of a report job's reports, or saves it with
// the images it links.
//
// @decision(DL-051) @decision(DL-063) @decision(DL-023)
func newJobsReportCmd(env *Env) *cobra.Command {
	var saveDir string
	cmd := &cobra.Command{
		Use:   "report <job> [<path>]",
		Short: "Print a report a job delivered",
		Long: "Print one of a report job's reports as Markdown. With no path, the job's only report is " +
			"printed, or its reports are listed when it has several.\n\n" +
			"--save writes the report and the images it links into a directory instead.",
		Args: needArgs(1, 2),
		// @decision(DL-023)
		ValidArgsFunction: completeJobs(env, false),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := env.client(ctx)
			if err != nil {
				return err
			}
			job, err := c.GetJob(ctx, jobArg(args[0]))
			if err != nil {
				return jobError(err)
			}
			// @decision(DL-235)
			if job.FilesExpiredAt != nil {
				return reportsExpired(job.ID, job.FilesExpiredAt, env.now())
			}
			var reports []server.DeliverableView
			for _, d := range job.Deliverables {
				if d.Kind == store.DeliverableReport && d.Status == store.DeliverableVerified {
					reports = append(reports, d)
				}
			}
			var path string
			switch {
			case len(args) == 2:
				path = args[1]
			case len(reports) == 1:
				path = reports[0].Path
			case len(reports) == 0:
				return fmt.Errorf("job %s has no report", job.ID)
			default:
				w := tabwriter.NewWriter(env.Out, 0, 0, 2, ' ', 0)
				for _, r := range reports {
					_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", printableLine(r.Path), printableLine(r.Title), formatBytes(r.Size))
				}
				if err := w.Flush(); err != nil {
					return err
				}
				_, _ = fmt.Fprintf(env.Err, "\n  spov jobs report %s <path>\n\n", job.ID)
				return nil
			}
			body, _, err := c.GetJobFile(ctx, job.ID, path)
			// The files expired between the two reads.
			//
			// @decision(DL-235)
			if client.StatusOf(err) == http.StatusGone {
				return reportsExpired(job.ID, nil, env.now())
			}
			if err != nil {
				return jobError(err)
			}
			if saveDir == "" {
				// Raw to a pipe or a file, which is what a script wants;
				// on a terminal its control characters would act.
				//
				// @decision(DL-136)
				if env.stdoutIsTerminal() {
					body = []byte(Printable(string(body)))
				}
				_, err = env.Out.Write(body)
				return err
			}
			return saveReport(ctx, env, c, job.ID, saveDir, path, body)
		},
	}
	cmd.Flags().StringVar(&saveDir, "save", "", "write the report and its images into this directory")
	return cmd
}

// reportsExpired is the error of a report read from a job whose
// collected files expired, with the date when it is known.
//
// @decision(DL-235)
func reportsExpired(jobID string, at *time.Time, now time.Time) error {
	if at == nil {
		return fmt.Errorf("the reports of job %s expired under the server's report retention", jobID)
	}
	// @decision(DL-252)
	return fmt.Errorf("the reports of job %s expired on %s under the server's report retention", jobID, formatDate(*at, now))
}

// saveReport writes a report and every collected image it links under
// dir, at their paths in the out directory. A link to a file that was not
// collected is skipped.
//
// @decision(DL-051)
func saveReport(ctx context.Context, env *Env, c *client.Client, jobID, dir, path string, body []byte) error {
	write := func(rel string, b []byte) error {
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	}
	rel, ok := jobs.OutRelative(path)
	if !ok {
		return fmt.Errorf("%q is not a path under the out directory", path)
	}
	path = rel
	if err := write(path, body); err != nil {
		return err
	}
	saved := 1
	for _, img := range jobs.ImageLinks(body) {
		b, _, err := c.GetJobFile(ctx, jobID, img)
		if err != nil {
			continue
		}
		if err := write(img, b); err != nil {
			return err
		}
		saved++
	}
	_, err := fmt.Fprintf(env.Err, "saved %d files to %s\n", saved, dir)
	return err
}
