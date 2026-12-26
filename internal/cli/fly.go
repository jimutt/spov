package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/credentials"
	"github.com/jimutt/spov/internal/git"
	"github.com/jimutt/spov/internal/opencode"
	"github.com/jimutt/spov/internal/prep"
	"github.com/jimutt/spov/internal/sandbox"
	"github.com/jimutt/spov/internal/server"
	"github.com/jimutt/spov/internal/server/client"
	"github.com/jimutt/spov/internal/store"
)

// newFlyCmd launches a session: ask the server for one, follow its
// launch, connect through the loopback proxy, hand the terminal to the
// TUI, and tear the session down when the TUI exits.
//
// @decision(DL-023) @decision(DL-025) @decision(DL-024)
func newFlyCmd(env *Env) *cobra.Command {
	var (
		keep                 bool
		name                 string
		allowVersionMismatch bool
		noAttach             bool
		asJSON               bool
		web                  bool
		desktop              bool
		repos                []string
		gitName              string
		gitEmail             string
		model                string
		reasoning            string
		gitAccess            string
		sync                 bool
		noSync               bool
		routed               routedFlags
		template             templateFlags
		envVars              []string
		plugins              []string
		conversation         string
	)
	cmd := &cobra.Command{
		Use:   "fly",
		Short: "Launch an OpenCode session in a new sandbox",
		// @decision(DL-249)
		Example: `  # in a git checkout: launch it, its work synced back on exit
  spov fly
  # launch a repository and leave it running when the TUI exits
  spov fly --repo alice/spov --keep
  # use OpenCode's web UI instead of the TUI
  spov fly --web`,
		Long: "Launches an OpenCode session in a new sandbox and opens the TUI on it.\n\n" +
			"Run inside a git checkout with no --repo, it launches that repository from the current branch" +
			" and syncs the work back to it when the session closes. The checkout must be clean and on a branch;" +
			" pass --no-sync to launch without it. A .spov.yaml that lists repos, or --repo, launches those" +
			" repositories instead, unsynced; outside a checkout the repos in your config are used, or a picker" +
			" when there are none.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runFly(cmd.Context(), env, flyOptions{
				Keep:                 keep,
				Name:                 name,
				Model:                model,
				Reasoning:            reasoning,
				AllowVersionMismatch: allowVersionMismatch,
				NoAttach:             noAttach || asJSON,
				JSON:                 asJSON,
				Web:                  web,
				Desktop:              desktop,
				Repos:                repos,
				Identity:             git.Identity{Name: gitName, Email: gitEmail},
				GitAccess:            gitAccess,
				Routed:               routed,
				Template:             template,
				Env:                  envVars,
				Plugins:              plugins,
				Conversation:         conversation,
				Sync:                 sync,
				// An explicit --sync=false turns sync off rather than
				// leaving it to sandbox.sync.
				//
				// @decision(DL-095)
				NoSync: noSync || (cmd.Flags().Changed("sync") && !sync),
			})
		},
	}
	cmd.Flags().BoolVar(&keep, "keep", false, "leave the sandbox running when the TUI exits")
	cmd.Flags().StringVar(&name, "name", "", "session name (defaults to a generated one)")
	cmd.Flags().BoolVar(&allowVersionMismatch, "allow-version-mismatch", false,
		"attach even if the local and sandbox OpenCode versions differ")
	cmd.Flags().BoolVar(&noAttach, "no-attach", false, "launch the sandbox and print how to attach, without starting the TUI")
	cmd.Flags().BoolVar(&web, "web", false, "open the OpenCode web UI in a browser instead of the terminal TUI")
	cmd.MarkFlagsMutuallyExclusive("web", "no-attach")
	// @decision(DL-281)
	cmd.Flags().BoolVar(&asJSON, "json", false, "launch without attaching and print the session's JSON view, and nothing else on stdout")
	cmd.MarkFlagsMutuallyExclusive("web", "json")
	addDesktopFlag(cmd, &desktop, "web", "no-attach", "json")
	cmd.Flags().StringArrayVar(&repos, "repo", nil,
		"repository to bootstrap as owner/name, or platform:owner/name (repeatable); overrides the configured list")
	cmd.Flags().StringVar(&gitName, "git-name", "", "name for commits made in the sandbox (defaults to your git config)")
	cmd.Flags().StringVar(&gitEmail, "git-email", "", "email for commits made in the sandbox (defaults to your git config)")
	// @decision(DL-014)
	cmd.Flags().StringVar(&model, "model", "",
		"model to start on as provider/model, e.g. anthropic/claude-sonnet-5; changeable in the TUI")
	// @decision(DL-190)
	addReasoningFlag(env, cmd, &reasoning)
	// @decision(DL-043)
	cmd.Flags().StringVar(&gitAccess, "git-access", "",
		"how far the sandbox's git credentials reach: repos (this session's) or all (every repository they can);"+
			" sandbox.git_access, then your account default, when unset")
	addRoutedFlags(cmd, &routed, "sandbox.credentials")
	// @decision(DL-256)
	registerJobFlagCompletions(env, cmd)
	addTemplateFlags(env, cmd, &template, "sandbox.template")
	addEnvFlag(cmd, &envVars)
	// @decision(DL-171)
	cmd.Flags().StringArrayVar(&plugins, "plugin", nil,
		"OpenCode plugin to add to the sandbox, as an npm package spec such as envsitter-guard or @scope/name@1.2.0 (repeatable); replaces sandbox.plugins")
	// @decision(DL-292)
	cmd.Flags().StringVar(&conversation, "conversation", "",
		"file holding a conversation to start with, as opencode session export writes it, or - for stdin (with --no-attach or --json);"+
			" all of it, files the agent read included, goes to the sandbox and is stored with the session")
	// @decision(DL-027)
	// @decision(DL-095)
	cmd.Flags().BoolVar(&sync, "sync", false,
		"seed the sandbox from the current clean local git branch and sync repository changes back when the session closes,"+
			" also with --repo or sandbox.sync: false (the default inside a checkout, without --repo or a .spov.yaml that lists repos)")
	cmd.Flags().BoolVar(&noSync, "no-sync", false,
		"do not seed from or sync back to the local git checkout, overriding sandbox.sync in config")
	cmd.MarkFlagsMutuallyExclusive("sync", "no-sync")
	cmd.Flags().BoolVar(&env.NoLaunchView, "plain", false,
		"report progress as plain lines instead of the full-screen launch view")
	return cmd
}

type flyOptions struct {
	// @decision(DL-075)
	Routed routedFlags
	// @decision(DL-122)
	Template templateFlags
	// Env are --env KEY=VALUE.
	//
	// @decision(DL-096)
	Env []string
	// Plugins are --plugin values, which replace sandbox.plugins.
	//
	// @decision(DL-171)
	Plugins []string
	// Conversation is --conversation, the file of an OpenCode export.
	//
	// @decision(DL-292)
	Conversation         string
	Keep                 bool
	Name                 string
	AllowVersionMismatch bool
	NoAttach             bool
	// JSON prints the ready session's view; it implies NoAttach.
	//
	// @decision(DL-281)
	JSON bool
	// Web opens the browser instead of the TUI.
	//
	// @decision(DL-025)
	Web bool
	// Desktop opens the OpenCode desktop app instead of the TUI.
	//
	// @decision(DL-268)
	Desktop bool
	// Repos are --repo values, which take precedence over config.
	Repos []string
	// Identity overrides the git identity for this launch. Empty fields
	// fall back to config and then to the local git config.
	//
	// @decision(DL-044)
	Identity git.Identity
	// Model is OpenCode's own provider/model identifier. Empty lets the
	// server resolve it — the caller's stored default, then whatever
	// OpenCode resolves — and the person can change it in the TUI,
	// which is why an interactive session gets a default rather than a
	// pinned model.
	//
	// @decision(DL-014)
	Model string
	// Reasoning is --reasoning, the mode of the model the launch
	// resolves to.
	//
	// @decision(DL-190)
	Reasoning string
	// GitAccess is --git-access; empty falls back to sandbox.git_access.
	//
	// @decision(DL-043)
	GitAccess string
	// Sync and NoSync override sandbox.sync for this launch.
	//
	// @decision(DL-027) @decision(DL-095)
	Sync   bool
	NoSync bool
}

// runFly is the whole launch flow, kept separate from cobra so it can be
// tested end to end against an in-process server.
//
// @decision(DL-023) @decision(DL-025) @decision(DL-024)
func runFly(ctx context.Context, env *Env, opts flyOptions) error {
	// @decision(DL-190)
	if err := checkReasoning(opts.Model, opts.Reasoning); err != nil {
		return err
	}
	res, err := env.config()
	if err != nil {
		return err
	}
	cfg := res.Config
	// @decision(DL-122)
	template, templateKey, templateConfigured := templateFor(cfg, opts.Template, false)
	if template != "" {
		underTemplate(env, &cfg, template, false)
	}
	// @decision(DL-096)
	vars, err := launchEnv(cfg.Sandbox.Env, opts.Env, cfg.Sandbox.Addons)
	if err != nil {
		return err
	}
	// Checked before the server is asked, as the server checks again.
	//
	// @decision(DL-171)
	if err := opencode.CheckPlugins(pluginsFor(cfg, opts)); err != nil {
		return err
	}

	// @decision(DL-292)
	carried, err := env.readConversation(opts)
	if err != nil {
		return err
	}

	// @decision(DL-027) @decision(DL-095)
	mode := flySyncMode(cfg, opts)
	syncMode := mode == syncAlways || (mode == syncAuto && autoSyncs(ctx, env, res.Sources, opts))
	var (
		refs     []server.RepoRef
		syncReq  *server.SessionSyncRequest
		syncNote string
	)
	if syncMode {
		// Validate the local git checkout before spawning or contacting
		// the server so a dirty or non-git directory fails immediately.
		if _, err := git.InspectLocalCheckout(ctx, env.Workdir, platformKindsByHost(cfg), false); err != nil {
			if mode == syncAuto {
				return autoSyncRefused(err)
			}
			return err
		}
	}

	// Past the checks that refuse a fly at once, so the request has the
	// launch's time to finish in.
	//
	// @decision(DL-198)
	env.startUpdateCheck(ctx)
	c, err := env.client(ctx)
	if err != nil {
		return err
	}
	if templateConfigured {
		if err := checkConfiguredTemplate(ctx, c, template, templateKey); err != nil {
			return err
		}
	}
	if syncMode {
		ref, sreq, checkout, err := env.resolveSyncLaunch(ctx, c, cfg, opts.Repos)
		if err != nil {
			if mode == syncAuto {
				return autoSyncRefused(err)
			}
			return err
		}
		refs = []server.RepoRef{ref}
		syncReq = sreq
		if mode == syncAuto && ref.Platform == "" {
			syncNote = bundleOnlyNote(checkout)
		}
	} else {
		refs, err = env.resolveRepoRefs(ctx, c, cfg, opts.Repos)
		if err != nil {
			return err
		}
	}

	name := opts.Name
	if name == "" {
		name = generateName(env.now())
	}

	// Before the view opens and before anything starts.
	//
	// @decision(DL-240)
	if !opts.NoAttach && !opts.Web && !opts.Desktop {
		if err := checkLocalClient(ctx, env, cfg, opts); err != nil {
			return err
		}
	}

	// @decision(DL-268) @decision(DL-270)
	app, err := env.findDesktop(ctx, cfg, opts.Desktop)
	if err != nil {
		return err
	}
	defer app.release()

	// The drawn view replaces the plain progress lines only on a
	// terminal. Its teardown is deferred rather than called at the end
	// of the happy path: the alternate screen is a global side effect,
	// so a failure or a Ctrl-C must restore the terminal too.
	//
	// @decision(DL-024)
	if view := env.launchView(); view != nil && !opts.JSON {
		view.Open()
		defer view.Close()
		defer func() { env.activeView = nil }()
		env.activeView = view
	}

	// @decision(DL-245)
	if syncNote != "" {
		env.launchWarning(syncNote)
	}
	identity := env.gitIdentity(ctx, cfg, opts.Identity)
	if warning := identityWarning(identity); warning != "" {
		env.launchWarning(warning)
	}

	req := sessionRequest(cfg, opts, name, refs, identity)
	req.Sync = syncReq
	req.Env = vars
	// @decision(DL-122)
	req.Template = template
	if syncMode && len(refs) == 1 {
		repoDir := git.SingleRepoDir(refs[0].Owner, refs[0].Name)
		if req.Landing == "" || req.Landing != repoDir {
			req.Landing = repoDir
		}
	}
	req.Conversation = carried
	view, err := env.launchSession(ctx, c, req)
	if err != nil {
		return conversationRefused(err, carried)
	}
	// The TUI and the app open on the conversation that came along.
	//
	// @decision(DL-292)
	conversation := ""
	if carried != "" && !opts.NoAttach {
		conversation = openingConversation(ctx, env, c, view.ID)
	}

	sess, err := env.connectSession(ctx, c, view)
	// @decision(DL-239)
	if err != nil && ctx.Err() != nil {
		closeView(env)
		return abandonLaunch(ctx, env, c, view)
	}
	if err != nil {
		// The sandbox is up and billing; the failure is local. The
		// server already proved the sandbox healthy, so it is left
		// running for `spov attach` to retry rather than terminated on
		// this machine's say-so.
		closeView(env)
		printLaunchedSummary(env, view, "")
		printAttachHintMode(env, name, syncMode)
		return err
	}

	if opts.JSON {
		detach(env, sess)
		return writeJSON(env.Out, sess.View)
	}
	if opts.NoAttach {
		closeView(env)
		printSessionSummary(env, sess)
		printAttachHintMode(env, name, syncMode)
		detach(env, sess)
		return nil
	}

	// The web UI is served by the sandbox, so it needs no local binary
	// and skips that half of the gate. The server's own version is still
	// checked: a sandbox running a different build is worth refusing
	// whichever client is about to talk to it.
	//
	// @decision(DL-025) @decision(DL-035)
	if opts.Web || opts.Desktop {
		expected, source := expectedOpenCodeVersion(ctx, env, cfg)
		if err := checkServerVersion(env, expected, source, sess, opts.AllowVersionMismatch); err != nil && ctx.Err() == nil {
			closeView(env)
			printSessionSummary(env, sess)
			printAttachHintMode(env, name, syncMode)
			detach(env, sess)
			return err
		}
		env.warnDesktop(app, expected, source)
		closeView(env)
		printSessionSummary(env, sess)
		if err := env.openGUI(ctx, c, sess, app, conversation); err != nil {
			printAttachHintMode(env, name, syncMode)
			detach(env, sess)
			return err
		}
		// @decision(DL-242)
		return env.finishSession(ctx, c, cfg, sess, finishOptions{keep: opts.Keep, sync: syncMode, web: opts.Web, desktop: opts.Desktop})
	}

	// Prepared while the view is still up: finding the client and
	// checking the version gates is dead time the user would otherwise
	// spend looking at a bare terminal between the view and OpenCode.
	//
	// @decision(DL-024)
	binary, err := prepareTUI(ctx, env, cfg, sess, opts)
	// @decision(DL-239)
	if err != nil && ctx.Err() != nil {
		closeView(env)
		detach(env, sess)
		return abandonLaunch(ctx, env, c, sess.View)
	}
	if err != nil {
		closeView(env)
		printSessionSummary(env, sess)
		printAttachHintMode(env, name, syncMode)
		detach(env, sess)
		return err
	}

	// The view is closed immediately before the handover, so the
	// alternate screen gives way to OpenCode's own rather than to the
	// user's shell (DL-025 step 3 still holds: spov's view is gone
	// before opencode is spawned).
	closeView(env)
	// A Ctrl-C that came after the checks but before OpenCode started.
	//
	// @decision(DL-239)
	// @decision(DL-245)
	env.pauseForWarnings(ctx)
	if ctx.Err() != nil {
		detach(env, sess)
		return abandonLaunch(ctx, env, c, sess.View)
	}
	if err := handOver(ctx, env, sess, binary, conversation); err != nil {
		if ctx.Err() != nil {
			detach(env, sess)
			return abandonLaunch(ctx, env, c, sess.View)
		}
		printSessionSummary(env, sess)
		printAttachHintMode(env, name, syncMode)
		detach(env, sess)
		return err
	}

	// After the TUI exits: what ran, what came back, what is kept.
	//
	// @decision(DL-242) @decision(DL-027)
	return env.finishSession(ctx, c, cfg, sess, finishOptions{keep: opts.Keep, sync: syncMode})
}

// pluginsFor is the launch's plugin list: the --plugin flags when any
// are given, else sandbox.plugins.
//
// @decision(DL-171)
func pluginsFor(cfg config.Config, opts flyOptions) []string {
	if len(opts.Plugins) > 0 {
		return opts.Plugins
	}
	return cfg.Sandbox.Plugins
}

// sessionRequest is the API request for a launch: what the flags and
// config ask for, and nothing the server defaults better. Only an
// explicitly configured image is sent, so a hosted server's own image
// default is not overridden by the client's.
//
// @decision(DL-002) @decision(DL-029) @decision(DL-031)
func sessionRequest(cfg config.Config, opts flyOptions, name string, refs []server.RepoRef, identity git.Identity) server.SessionRequest {
	sb := cfg.Sandbox
	return server.SessionRequest{
		Name:    name,
		Repos:   refs,
		Landing: landingFor(cfg, opts),
		Image:   sb.Image,
		// @decision(DL-033)
		Addons: sb.Addons,
		Apt:    sb.Apt,
		// @decision(DL-171)
		Plugins: pluginsFor(cfg, opts),
		Egress:  sb.Egress,
		// @decision(DL-068)
		EgressExtraDomains: sb.EgressExtraDomains,
		Sandbox: server.SandboxConfigView{
			CPU: sb.CPU, CPULimit: sb.CPULimit, MemoryMiB: sb.MemoryMiB, MemoryLimitMiB: sb.MemoryLimitMiB,
			TimeoutSecs: int(sb.Timeout / time.Second), IdleSecs: int(sb.IdleTimeout / time.Second),
			Regions: sb.Regions, Cloud: sb.Cloud, Workdir: sb.Workdir, InboundCIDRs: sb.InboundCIDRs,
		},
		Git:   server.GitIdentityView{Name: identity.Name, Email: identity.Email},
		Model: opts.Model,
		// @decision(DL-190)
		Reasoning: strings.TrimSpace(opts.Reasoning),
		// @decision(DL-043)
		GitAccess: store.GitAccess(firstNonEmpty(opts.GitAccess, sb.GitAccess)), GitAccessPreferred: opts.GitAccess == "" && sb.GitAccess != "",
		// @decision(DL-042)
		CredentialPreference: credentialPreference(cfg),
		// @decision(DL-075)
		Credentials: opts.Routed.Names, NoCredentials: opts.Routed.None,
		CredentialsPreferred: sb.Credentials, Needs: sb.Needs,
	}
}

// credentialPreference is the config's per-platform credential
// preference as a request sends it: only the platforms that prefer the
// organisation's, since personal-first is the server's default.
//
// @decision(DL-042)
func credentialPreference(cfg config.Config) map[string]string {
	var out map[string]string
	for _, p := range cfg.Platforms {
		if p.Prefer == config.PreferShared {
			if out == nil {
				out = map[string]string{}
			}
			out[p.Name] = string(server.TierOrg)
		}
	}
	return out
}

// firstNonEmpty is the first of its arguments that is not empty.
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// attachTUI gates on the version and then hands over the terminal.
//
// @decision(DL-025)
func attachTUI(ctx context.Context, env *Env, cfg config.Config, sess *liveSession, conversation string, opts flyOptions) error {
	binary, err := prepareTUI(ctx, env, cfg, sess, opts)
	if err != nil {
		return err
	}
	return handOver(ctx, env, sess, binary, conversation)
}

// prepareTUI does everything the handover needs that can fail: finding
// the local client and checking both version gates. It is separated so
// it can run while the launch view is still up, since a process spawn
// and a comparison are dead time the user would otherwise watch on a
// bare terminal.
//
// Its warnings go to the caller rather than being printed here: writing
// to the terminal under the alternate screen would paint them onto a
// frame that is about to be discarded.
//
// @decision(DL-024) @decision(DL-025)
func prepareTUI(ctx context.Context, env *Env, cfg config.Config, sess *liveSession, opts flyOptions) (string, error) {
	// Resolved once and used for both gates.
	//
	// @decision(DL-035)
	expected, source := expectedOpenCodeVersion(ctx, env, cfg)
	client, err := env.locateBinary(ctx, expected)
	if err != nil {
		if gerr := clientGate(err, opts); gerr != nil {
			return "", gerr
		}
		env.launchWarning(fmt.Sprintf("%v (continuing because --allow-version-mismatch was given)", err))
	} else if note := driftNote(client, expected, source); note != "" && client.Drift == opencode.MinorDrift {
		// @decision(DL-245)
		env.launchWarning(note)
	} else if note != "" {
		env.deferWarning(note)
	}

	if err := checkServerVersion(env, expected, source, sess, opts.AllowVersionMismatch); err != nil {
		return "", err
	}
	return client.Path, nil
}

// clientGate is what a failure to locate the local client means: nil
// for a mismatch --allow-version-mismatch bridges, else the error to
// stop on.
//
// @decision(DL-035)
func clientGate(err error, opts flyOptions) error {
	var mismatch opencode.ClientVersionMismatchError
	switch {
	case !asVersionMismatch(err, &mismatch) || mismatch.Unbridgeable:
		return err
	case !opts.AllowVersionMismatch:
		return fmt.Errorf("%w\nre-run with --allow-version-mismatch to use it anyway", err)
	}
	return nil
}

// checkLocalClient refuses, before any sandbox exists, a launch whose
// TUI could not start: no local client, or one the version gate stops
// on. prepareTUI runs the same gate again after the launch, which also
// says what it found.
//
// @decision(DL-035) @decision(DL-240)
func checkLocalClient(ctx context.Context, env *Env, cfg config.Config, opts flyOptions) error {
	expected, _ := expectedOpenCodeVersion(ctx, env, cfg)
	if _, err := env.locateBinary(ctx, expected); err != nil {
		return clientGate(err, opts)
	}
	return nil
}

// driftNote says how a usable local client differs from the pin: a
// friendly note for another patch, a warning for another minor release.
// source names where the pin came from, as expectedOpenCodeVersion words
// it.
//
// @decision(DL-035)
func driftNote(client opencode.Located, expected, source string) string {
	switch client.Drift {
	case opencode.PatchDrift:
		return fmt.Sprintf("Using your local %s %s; %s %s.", opencode.BinaryName, client.Version, source, expected)
	case opencode.MinorDrift:
		return fmt.Sprintf("spov: warning: your local %s is %s, and %s %s;"+
			" a client from another minor release may not match the server.", opencode.BinaryName, client.Version, source, expected)
	}
	return ""
}

// expectedOpenCodeVersion resolves which build this session's sandbox
// should be running, and names where that number came from. A pin that
// cannot be read is not an error: an unreachable endpoint, an older
// server that has none, and a scheme this build cannot read all mean
// the old behaviour.
//
// @decision(DL-035)
func expectedOpenCodeVersion(ctx context.Context, env *Env, cfg config.Config) (version, source string) {
	// The client the caller already resolved, never a fresh one: it
	// can spawn a local server, and starting a daemon as a side effect
	// of a version handshake would be a surprising way to pay for it.
	if env.Client != nil {
		// An empty version means the deployment pins nothing, which is
		// an answer and not a pin.
		if pin, err := env.Client.OpenCodePin(ctx); err == nil && pin.OpenCode != "" {
			return pin.OpenCode, "this deployment pins"
		}
	}
	if cfg.OpenCode.Version == config.DefaultOpenCodeVersion {
		return cfg.OpenCode.Version, "spov's built-in default is"
	}
	return cfg.OpenCode.Version, "your configuration says"
}

// checkServerVersion gates on the version the sandbox actually reports,
// against what this deployment says it should be.
//
// It needs no local client, so it applies to a browser session as much
// as to the TUI.
//
// @decision(DL-035) @decision(DL-025)
func checkServerVersion(env *Env, expected, source string, sess *liveSession, allowMismatch bool) error {
	err := opencode.CheckVersion(expected, source, sess.Health.Version)
	if err == nil {
		return nil
	}
	if !allowMismatch {
		return fmt.Errorf("%w\nre-run with --allow-version-mismatch to continue anyway", err)
	}
	env.launchWarning(fmt.Sprintf("%v (continuing because --allow-version-mismatch was given)", err))
	return nil
}

// handOver gives the terminal to OpenCode. An empty conversation opens
// the client's home screen, which is what a fresh sandbox wants.
//
// @decision(DL-025)
func handOver(ctx context.Context, env *Env, sess *liveSession, binary, conversation string) error {
	_, err := env.runTUI(ctx, opencode.TUI{
		BinaryPath: binary,
		ServerURL:  sess.URL,
		Session:    conversation,
		Stdin:      env.Stdin,
	})
	return err
}

// locateBinary finds the local opencode client.
func (e *Env) locateBinary(ctx context.Context, version string) (opencode.Located, error) {
	if e.LocateBinary != nil {
		return e.LocateBinary(ctx, version)
	}
	return opencode.Locator{DataDir: e.dataDir(), HomeDir: e.homeDir()}.Locate(ctx, version)
}

// runTUI hands the terminal to the OpenCode client.
func (e *Env) runTUI(ctx context.Context, tui opencode.TUI) (int, error) {
	if e.RunTUI != nil {
		return e.RunTUI(ctx, tui)
	}
	return tui.Run(ctx)
}

func asVersionMismatch(err error, target *opencode.ClientVersionMismatchError) bool {
	return errors.As(err, target)
}

// generateName produces a readable, unique-enough session name.
func generateName(now time.Time) string {
	return "spov-" + now.UTC().Format("20060102-150405")
}

// imageName resolves the base image, falling back to the version-derived
// default. It is the server's default; the client sends only an
// explicitly configured image.
//
// @decision(DL-032)
func imageName(cfg config.Config) string {
	if cfg.Sandbox.Image != "" {
		return cfg.Sandbox.Image
	}
	return sandbox.ImageSpec{OpenCodeVersion: cfg.OpenCode.Version}.Name()
}

// landingFor resolves the directory the session starts in. A configured
// `landing:` names a repo from the configured list, so it cannot apply
// when --repo replaced that list: the session would fail on a directory
// nothing cloned.
//
// @decision(DL-023) @decision(DL-037)
func landingFor(cfg config.Config, opts flyOptions) string {
	// `.` names no repository, so it holds for a --repo list too.
	//
	// @decision(DL-170)
	if len(opts.Repos) > 0 && cfg.Landing != opencode.WorkspaceLanding {
		return ""
	}
	return cfg.Landing
}

// providerEnvVars are the model provider credentials spov forwards from
// its own environment into the sandbox. Without one the server starts
// and is reachable, but cannot talk to a model. It is DL-013's catalogue
// rather than a second list of the same eight.
//
// @decision(DL-036) @decision(DL-013)
var providerEnvVars = prep.ProviderKeyEnvs()

// providerKeys collects the provider credentials present in spov's
// environment. They are injected as environment variables only: a
// credential POSTed to OpenCode's API is stored in SQLite and permanently
// outranks the environment. `spov serve` is what calls this.
//
// @decision(DL-036)
func (e *Env) providerKeys() map[string]string {
	keys := map[string]string{}
	for _, name := range providerEnvVars {
		// The environment wins over the store, so an exported key is
		// always the one used and a stored key only fills a gap.
		//
		// @decision(DL-008)
		if v := e.Environ.Getenv(name); v != "" {
			keys[name] = v
			continue
		}
		if v, err := e.storedProviderKey(name); err == nil && v != "" {
			keys[name] = v
		}
	}
	return keys
}

// storedProviderKey reads a provider key from the credential store.
//
// @decision(DL-008)
func (e *Env) storedProviderKey(name string) (string, error) {
	if e.Credentials == nil {
		return "", fmt.Errorf("no credential store")
	}
	key, err := credentials.ProviderKey(name)
	if err != nil {
		return "", err
	}
	return e.Credentials.Get(key)
}

// homeDir is the user's home directory, used to find an opencode
// installed by the official script.
//
// @decision(DL-035)
func (e *Env) homeDir() string {
	home, err := e.Environ.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

func (e *Env) username() string {
	if u := e.Environ.Getenv("USER"); u != "" {
		return u
	}
	return e.Environ.Getenv("USERNAME")
}

// dataDir is where spov keeps its own managed opencode copies.
//
// @decision(DL-035)
func (e *Env) dataDir() string {
	if dir := e.Environ.Getenv("XDG_DATA_HOME"); dir != "" {
		return dir + "/spov"
	}
	home, err := e.Environ.UserHomeDir()
	if err != nil {
		return ""
	}
	return home + "/.local/share/spov"
}

// closeView tears down the launch view and releases anything it held
// back, so warnings reach a terminal the user can actually read.
//
// @decision(DL-024)
func closeView(env *Env) {
	if view := env.activeView; view != nil {
		view.Close()
		env.activeView = nil
	}
	env.flushWarnings()
	// @decision(DL-198)
	env.sayUpdateNotice()
}

// gitIdentity resolves the author for commits made in the sandbox:
// flags, then config, then whatever git reports locally. Halves resolve
// independently, so configuring only an email keeps the detected name.
// It runs on the client, which is the only side that can read the
// user's git configuration; the result travels in the request.
//
// @decision(DL-044)
func (e *Env) gitIdentity(ctx context.Context, cfg config.Config, flags git.Identity) git.Identity {
	explicit := git.ResolveIdentity(flags, func() git.Identity {
		return git.Identity{Name: cfg.Git.Name, Email: cfg.Git.Email}
	})
	if explicit.Complete() {
		return explicit
	}

	local := e.LocalIdentity
	if local == nil {
		local = git.LocalIdentityIn
	}
	// Read from spov's working directory, which is what decides whether
	// an includeIf.gitdir rule applies.
	detected, err := local(ctx, e.Workdir)
	if err != nil {
		e.launchWarning(fmt.Sprintf("could not read your git identity: %v", err))
	}
	return git.ResolveIdentity(explicit, func() git.Identity { return detected })
}

// identityWarning explains what is missing and how to set it. git refuses
// to commit without both halves, and that refusal happens later, inside
// the sandbox, with no hint of where the value should have come from.
//
// @decision(DL-044)
func identityWarning(got git.Identity) string {
	var missing []string
	if got.Name == "" {
		missing = append(missing, "user.name")
	}
	if got.Email == "" {
		missing = append(missing, "user.email")
	}
	if len(missing) == 0 {
		return ""
	}
	return fmt.Sprintf(
		"spov: warning: no git %s configured, so commits in the sandbox will fail; "+
			"set it locally with `git config --global %s \"...\"`, "+
			"add git.name/git.email to your spov config, or pass --git-name/--git-email",
		strings.Join(missing, " or "), missing[0])
}

// stopHint names the command that stops a sandbox spov could not reach.
// It is spelled out rather than inlined so every branch says it the
// same way.
//
// @decision(DL-029)
func stopHint(ref string) string {
	return fmt.Sprintf("`spov stop %s` ends it if you do not want it billing", ref)
}

// sessionError adds the context that makes a failed API call actionable.
//
// @decision(DL-025) @decision(DL-029)
func sessionError(ref string, err error) error {
	switch {
	case client.IsNotFound(err):
		return fmt.Errorf("no session %q; run `spov ls` to see what is running", ref)
	case client.IsSessionStopped(err):
		return fmt.Errorf("session %q is no longer running: %w", ref, err)
	default:
		return err
	}
}
