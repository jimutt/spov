package server

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jimutt/spov/internal/auth"
	"github.com/jimutt/spov/internal/credproxy"
	"github.com/jimutt/spov/internal/git"
	"github.com/jimutt/spov/internal/opencode"
	"github.com/jimutt/spov/internal/prep"
	"github.com/jimutt/spov/internal/redact"
	"github.com/jimutt/spov/internal/routedcred"
	"github.com/jimutt/spov/internal/safego"
	"github.com/jimutt/spov/internal/sandbox"
	"github.com/jimutt/spov/internal/session"
	"github.com/jimutt/spov/internal/store"
	"github.com/jimutt/spov/internal/telemetry"
	"github.com/jimutt/spov/internal/toolchain"
)

// Service owns sessions: it records them, runs their launches, keeps the
// live handles of the ones this process started, and ends them.
//
// @decision(DL-005)
type Service struct {
	deps Deps

	// pushes are the writes of a refreshed OpenCode sign-in into live
	// sidecars that a launch started; Close waits for them.
	//
	// @decision(DL-015)
	pushes sync.WaitGroup

	mu       sync.Mutex
	live     map[string]*session.Session   // by session id: launched by this process
	logs     map[string]*launchLog         // by session id: launches in progress or recently ended
	launches map[string]context.CancelFunc // by session id: launches in flight
	deleted  map[string]bool               // by session id: deleted while launching
	// imageUses is when this process last wrote each image's use.
	//
	// @decision(DL-016)
	imageUses map[string]time.Time
	// repos keeps each user's repository listings for RepoListTTL.
	//
	// @decision(DL-134)
	repos *repoCache
	// renewals is each session's re-mint state: when one was last tried,
	// and the re-minted tokens that may still be in its sandbox. Lazily
	// made; lost on restart, when the tokens expire on their own.
	//
	// @decision(DL-021)
	renewals map[string]*renewal
	// proxyCAs are the sessions' proxy CAs this process holds.
	//
	// @decision(DL-034)
	proxyCAs map[string]session.ProxyCA
	// passwords caches server passwords recovered from sandboxes this
	// process did not launch. In memory only, never stored, and bounded
	// so a long-lived replica cannot accumulate one per session it has
	// ever served.
	//
	// @decision(DL-030) @decision(DL-003)
	passwords *passwordCache
	// conns caches live connections for the server's OWN sandbox
	// requests, so a steering message or a job's pass does not issue a
	// day-long unrevocable credential of its own. In memory only and
	// bounded, for the same reasons passwords is. The /connect
	// endpoint does not consult it.
	//
	// @decision(DL-030)
	conns *connCache
	// messages is the per-session steering ceiling. In memory and per
	// replica; the durable mint limit is what bounds credentials.
	//
	// @decision(DL-019)
	messages *messageLimiter
	// firstSends serialises a session's first messages, which create
	// its conversation.
	//
	// @decision(DL-019)
	firstSends keyedLocks
	// importing holds a place for each launch importing a conversation.
	//
	// @decision(DL-291)
	importing chan struct{}
	// OnStop runs before a running session's sandbox is terminated by
	// Delete, with the deleting principal, so the last of the
	// conversation can be read while there is still something to read.
	// Best-effort: its outcome does not affect the delete. Nil skips it.
	//
	// @decision(DL-017)
	OnStop func(ctx context.Context, p auth.Principal, sess store.Session)
	// OnStart runs when a launch commits `running`, and again on every
	// steering message (DL-019), so the recorder can attach at once
	// rather than at its next poll. It is a nudge rather than a start
	// hook: Recorder.Wake returns early on a session it already holds,
	// nil skips it, and a nudge that goes nowhere leaves the poll to
	// find the session.
	//
	// @decision(DL-017)
	OnStart func(sess store.Session)
}

// logRetention is how long a finished launch log is kept for late
// event streams before it is dropped.
const logRetention = 10 * time.Minute

// ErrNameInUse means a live session already has the requested name. It
// deliberately does not say whose: in a shared org the name of another
// user's session is not the caller's to learn.
//
// @decision(DL-006)
var ErrNameInUse = errors.New("server: that session name is not available")

// ErrSessionNotRunning means the session has no sandbox to act on.
var ErrSessionNotRunning = errors.New("server: the session is not running")

func newService(deps Deps) *Service {
	deps = deps.withDefaults()
	return &Service{deps: deps, live: map[string]*session.Session{}, logs: map[string]*launchLog{},
		launches: map[string]context.CancelFunc{}, deleted: map[string]bool{},
		imageUses: map[string]time.Time{},
		repos:     newRepoCache(deps.Now),
		passwords: newPasswordCache(DefaultPasswordCacheSize),
		conns:     newConnCache(DefaultConnectionCacheSize),
		messages:  newMessageLimiter(MessagesPerMinute),
		importing: make(chan struct{}, carryingAtOnce),
	}
}

// Create records a session and starts its launch in the background. It
// returns as soon as the session exists; the launch reports through the
// session's event log.
//
// @decision(DL-005)
func (s *Service) Create(ctx context.Context, p auth.Principal, req store.SessionRequest) (store.Session, error) {
	// Before the defaults, which would make every field look set.
	//
	// @decision(DL-120)
	tmpl, err := s.templateFor(ctx, p, req.Template)
	if err != nil {
		return store.Session{}, err
	}
	if tmpl != nil {
		req = applyTemplate(req, *tmpl)
	}
	req = withAccountAuthor(p, req)
	req = s.withDefaults(req)
	req = defaultLanding(req, s.deps.ProxyImage != nil)
	if err := s.validateRequest(req); err != nil {
		return store.Session{}, inTemplate(tmpl, err)
	}
	// One read of the profile answers both of the next two questions.
	//
	// @decision(DL-014)
	profile := s.profileFor(ctx, p.OrgID, p.UserID)
	// Resolved onto the request before the row is written, so the stored
	// request names the model that actually ran.
	//
	// @decision(DL-014)
	model, src := resolveModel(req.Model, profile)
	// @decision(DL-187)
	model, namedMode, err := resolveMode(model, req.Reasoning, src)
	if err != nil {
		return store.Session{}, err
	}
	req.Model, req.Reasoning = model, ""
	// Before the quota and before anything is provisioned: a model the
	// caller cannot run costs a 422 here and a whole sandbox anywhere
	// later.
	//
	// @decision(DL-013)
	modelNote, err := s.checkModel(ctx, p, req.Model, src)
	if err != nil {
		return store.Session{}, err
	}
	if namedMode {
		if err := s.checkMode(ctx, p.OrgID, req.Model); err != nil {
			return store.Session{}, err
		}
	}
	// @decision(DL-043)
	req.GitAccess, req.GitAccessPreferred = resolveGitAccess(req.GitAccess, req.GitAccessPreferred, profile.DefaultGitAccess)
	if err := s.refuseGitAccess(ctx, p.OrgID, p.UserID, req); err != nil {
		return store.Session{}, err
	}
	// @decision(DL-075)
	if err := s.refuseRoutedNames(ctx, p.OrgID, p.UserID, req.Routed); err != nil {
		return store.Session{}, inTemplate(tmpl, err)
	}
	// @decision(DL-077)
	if err := s.refuseRoutesWithoutProxy(ctx, p.OrgID, p.UserID, req.Routed); err != nil {
		return store.Session{}, inTemplate(tmpl, err)
	}
	// The caller's own limits, checked before anything billable. The
	// size limits refuse here; the concurrency limit is counted inside
	// the insert's transaction below, or two creates on different
	// replicas could both pass.
	//
	// @decision(DL-009)
	quota := s.quotaOf(profile)
	if err := quota.checkRequest(req); err != nil {
		// @decision(DL-011)
		s.deps.Metrics.QuotaRefused(ctx, telemetry.QuotaSize)
		return store.Session{}, err
	}
	// @decision(DL-134)
	if err := s.refuseBuildOverLimit(ctx, p.UserID, req); err != nil {
		return store.Session{}, err
	}
	// Held by the launch alone, never by the store.
	//
	// @decision(DL-291)
	carried := req.Conversations
	req.Conversations = nil
	timeout := s.deps.LaunchTimeout
	if len(carried) > 0 {
		timeout += ImportBudget
	}
	now := s.deps.Now()
	sess := store.Session{
		ID:      store.NewID(now),
		OrgID:   p.OrgID,
		OwnerID: p.UserID,
		Name:    req.Name,
		State:   store.StateStarting,
		Request: req,
	}
	if err := s.createWithinQuota(ctx, sess, quota.MaxConcurrentSessions, p.Service); err != nil {
		return store.Session{}, err
	}
	var seedBundle []byte
	if req.Sync != nil {
		seedBundle = req.Sync.Bundle
	}
	sess, _ = s.deps.Store.Sessions().Get(ctx, p.OrgID, sess.ID)
	if len(seedBundle) > 0 && sess.Request.Sync != nil {
		sess.Request.Sync.Bundle = seedBundle
	}

	log := newLaunchLog(s.deps.Now)
	// @decision(DL-013)
	if modelNote != "" {
		log.Note(modelNote)
		s.markModelNote(ctx, sess, modelNote)
	}
	// The launch outlives the request that asked for it.
	launchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	s.mu.Lock()
	s.pruneLogs(now)
	s.logs[sess.ID] = log
	s.launches[sess.ID] = cancel
	s.mu.Unlock()

	// A panic in a launch is logged and survived: the launch ends as a
	// failed one does.
	//
	// @decision(DL-135)
	go safego.Do("launch of session "+sess.ID, s.deps.Warn, func() {
		defer func() {
			cancel()
			s.mu.Lock()
			delete(s.launches, sess.ID)
			s.mu.Unlock()
		}()
		defer s.launchPanicked(launchCtx, sess, log, telemetry.KindInteractive, runPlan{}, s.deps.Now())
		s.launch(launchCtx, sess, log, telemetry.KindInteractive, runPlan{Carried: carried})
	})
	return sess, nil
}

// attributionUser is the tag value identifying who a sandbox belongs
// to. It is the session's owner, which every create sets from the
// authenticated principal. A session with no owner falls back to the
// local principal rather than an OS username, which the reconciler
// would reject on read (ownerFromTag).
//
// @decision(DL-009)
func attributionUser(ownerID string) string {
	if ownerID != "" {
		return ownerID
	}
	return auth.LocalID
}

// createWithinQuota counts the owner's live sessions and inserts the new
// one in a single transaction, so the count a create decides on is the
// count it commits against. A quota of zero or less is no limit;
// nothing configures one, but a stored override could. A service
// account's create checks first that the account is not deleted.
//
// @decision(DL-009) @decision(DL-140)
func (s *Service) createWithinQuota(ctx context.Context, sess store.Session, max int, service bool) error {
	err := s.deps.Store.Tx(ctx, func(tx store.Store) error {
		if service {
			if err := liveServiceOwner(ctx, tx, sess.OrgID, sess.OwnerID); err != nil {
				return err
			}
		}
		if max > 0 {
			n, err := tx.Sessions().CountLive(ctx, sess.OrgID, sess.OwnerID)
			if err != nil {
				return err
			}
			if n >= max {
				return fmt.Errorf("%w: you have %d of %d sessions running;"+
					" stop one with `spov stop` or ask an admin to raise your limit", ErrQuotaExceeded, n, max)
			}
		}
		return tx.Sessions().Create(ctx, sess)
	})
	if errors.Is(err, store.ErrConflict) {
		return ErrNameInUse
	}
	// @decision(DL-011)
	if errors.Is(err, ErrQuotaExceeded) {
		s.deps.Metrics.QuotaRefused(ctx, telemetry.QuotaSessions)
	}
	return err
}

// pruneLogs drops finished launch logs older than logRetention. Called
// with s.mu held.
func (s *Service) pruneLogs(now time.Time) {
	for id, log := range s.logs {
		if done, at := log.finished(); done && now.Sub(at) > logRetention {
			delete(s.logs, id)
		}
	}
}

// egressFor resolves a preset name to a policy, adds the hosts of the
// forges the session's selections use, and the server's extra domains.
//
// @decision(DL-031)
//
// @decision(DL-068)
func (s *Service) egressFor(req store.SessionRequest, selections []git.Selection) (sandbox.EgressPolicy, error) {
	policy, err := sandbox.EgressPreset(req.Egress)
	if err != nil {
		return sandbox.EgressPolicy{}, err
	}
	policy = policy.WithForgeHosts(forgeHosts(selections)...)
	if pluginsNeedRegistry(req) {
		policy = policy.WithDomains(sandbox.PluginRegistryDomain)
	}
	policy = policy.WithDomains(s.deps.Defaults.EgressExtraDomains...)
	policy = policy.WithDomains(req.EgressExtraDomains...)
	if err := policy.Validate(); err != nil {
		return sandbox.EgressPolicy{}, err
	}
	return policy, nil
}

// pluginsNeedRegistry reports whether a session's plugins need the npm
// registry added to its egress: only under the agent preset, since
// install already has it and open has everything.
//
// @decision(DL-172)
func pluginsNeedRegistry(req store.SessionRequest) bool {
	return len(req.Plugins) > 0 && req.Egress == sandbox.PresetAgent
}

// pluginNote is the launch's line about its plugins: which, that they
// install at the first message, and the registry joining agent egress.
//
// @decision(DL-171) @decision(DL-172)
func pluginNote(req store.SessionRequest) string {
	if len(req.Plugins) == 0 {
		return ""
	}
	note := "OpenCode plugins " + strings.Join(req.Plugins, ", ") + " install from npm when the session's first conversation starts"
	if pluginsNeedRegistry(req) {
		note += "; " + sandbox.PluginRegistryDomain + " is added to the agent egress preset for them"
	}
	return note
}

// forgeHosts are the hosts of the platforms a session's selections use.
//
// @decision(DL-031)
func forgeHosts(selections []git.Selection) []string {
	var out []string
	for _, sel := range selections {
		if sel.Platform != nil && (len(sel.Repos) > 0 || sel.All) {
			out = append(out, sel.Platform.Host())
		}
	}
	return out
}

// withAccountAuthor drops the author a service account's request names,
// so its stored one applies.
//
// @decision(DL-140)
func withAccountAuthor(p auth.Principal, req store.SessionRequest) store.SessionRequest {
	if p.Service {
		req.GitName, req.GitEmail = "", ""
	}
	return req
}

func (s *Service) withDefaults(req store.SessionRequest) store.SessionRequest {
	d := s.deps.Defaults
	// Normalised here rather than per path: both creates come through
	// this, and a model that differs between them by padding alone
	// would be validated differently by DL-013's list check.
	//
	// @decision(DL-014)
	req.Model = strings.TrimSpace(req.Model)
	// An unknown value is left for validateRequest to refuse.
	//
	// @decision(DL-043)
	if a, err := store.ParseGitAccess(string(req.GitAccess)); err == nil {
		req.GitAccess = a
	}
	if req.Name == "" {
		req.Name = "spov-" + s.deps.Now().UTC().Format("20060102-150405")
	}
	// The deployment's own add-ons apply to a request that names none,
	// as its egress preset does.
	//
	// @decision(DL-033)
	if req.Image == "" && len(req.Addons) == 0 && len(req.Apt) == 0 {
		req.Addons, req.Apt = d.Addons, d.Apt
	}
	if sel, err := toolchain.Parse(req.Addons); err == nil {
		req.Addons = toolchain.Strings(sel)
	}
	// The deployment's own variables are the base, and the request's
	// are set over them by name.
	//
	// @decision(DL-096)
	if len(d.Env) > 0 {
		env := maps.Clone(d.Env)
		maps.Copy(env, req.Env)
		req.Env = env
	}
	if sandbox.ValidatePackages(req.Apt) == nil {
		req.Apt = sandbox.ExtraPackages(req.Apt)
	}
	if req.Image == "" {
		req.Image = d.Image
		if spec, ok := s.variantOf(req); ok {
			req.Image = spec.Name()
		}
	}
	if req.Egress == "" {
		req.Egress = d.Egress
	}
	sb := &req.Sandbox
	if sb.CPU == 0 {
		sb.CPU = d.Sandbox.CPU
	}
	if sb.MemoryMiB == 0 {
		sb.MemoryMiB = d.Sandbox.MemoryMiB
	}
	if sb.Timeout == 0 {
		sb.Timeout = d.Sandbox.Timeout
	}
	if sb.IdleTimeout == 0 {
		sb.IdleTimeout = d.Sandbox.IdleTimeout
	}
	return req
}

// defaultLanding starts an interactive session with one repository
// inside it, so OpenCode reads that repository's opencode.json and
// .opencode/ as it would in a local checkout. A session with several
// repositories, or one whose request names a landing, is left alone;
// `.` names the workspace root. Without the credential proxy the
// repository's own configuration would run beside the tokens in the
// sandbox, so the session stays in the workspace. Only Create calls it:
// a job's session works from the workspace.
//
// @decision(DL-170) @decision(DL-037) @decision(DL-034)
func defaultLanding(req store.SessionRequest, proxied bool) store.SessionRequest {
	if req.Landing == opencode.WorkspaceLanding {
		req.Landing = ""
		return req
	}
	if proxied && req.Landing == "" && len(req.Repos) == 1 {
		req.Landing = git.SingleRepoDir(req.Repos[0].Owner, req.Repos[0].Name)
	}
	return req
}

// maxPreferences bounds a request's credential preferences.
const maxPreferences = 32

// ErrInvalidRequest wraps a request the server refuses before doing any
// work; the API maps it to 422.
var ErrInvalidRequest = errors.New("server: invalid request")

// MaxEgressExtraDomains bounds the domains a request adds to its egress
// preset, beside the server's own.
//
// @decision(DL-068)
const MaxEgressExtraDomains = 16

// validateRequest refuses a request before anything is created,
// synchronously, so a bad value answers 422 rather than surfacing later
// as a failed launch.
//
// @decision(DL-005) @decision(DL-029)
func (s *Service) validateRequest(req store.SessionRequest) error {
	var problems []string
	if len(req.Repos) == 0 {
		problems = append(problems, "at least one repository is required")
	}
	for _, r := range req.Repos {
		if r.Owner == "" || r.Name == "" || (r.Platform == "" && req.Sync == nil) {
			problems = append(problems, "every repository needs platform, owner and name")
			break
		}
		if r.Platform == "" && req.Sync != nil {
			if err := git.CheckRepoPath(git.KindGitLab, r.Owner, r.Name); err != nil {
				problems = append(problems, err.Error())
				break
			}
		}
	}
	if len(req.Repos) == 1 && req.Repos[0].Platform == "" && req.Sync != nil && len(req.Sync.Bundle) == 0 {
		problems = append(problems, "a local-only sync launch without a platform requires a git bundle")
	}
	// @decision(DL-042)
	if len(req.CredentialPreference) > maxPreferences {
		problems = append(problems, "too many credential preferences")
	}
	for platform, tier := range req.CredentialPreference {
		if platform == "" || len(platform) > 100 || (Tier(tier) != TierUser && Tier(tier) != TierOrg) {
			problems = append(problems, "a credential preference names a platform and user or org")
			break
		}
	}
	if strings.ContainsAny(req.Name, " /\\") {
		problems = append(problems, "name must not contain spaces or slashes")
	}
	if _, err := s.egressFor(req, nil); err != nil {
		problems = append(problems, err.Error())
	}
	// @decision(DL-043)
	if _, err := store.ParseGitAccess(string(req.GitAccess)); err != nil {
		problems = append(problems, err.Error())
	}
	// @decision(DL-171)
	if err := opencode.CheckPlugins(req.Plugins); err != nil {
		problems = append(problems, err.Error())
	}
	// @decision(DL-097)
	if err := opencode.CheckUserEnv(req.Env, spovEnvNames(req)); err != nil {
		if base := len(s.deps.Defaults.Env); base > 0 && errors.Is(err, opencode.ErrUserEnvTooLarge) {
			err = fmt.Errorf("%w, the deployment's own %d from its sandbox.env included", err, base)
		}
		problems = append(problems, err.Error())
	}
	// @decision(DL-068)
	if len(req.EgressExtraDomains) > MaxEgressExtraDomains {
		problems = append(problems, fmt.Sprintf("%d extra egress domains; the limit is %d", len(req.EgressExtraDomains), MaxEgressExtraDomains))
	}
	// @decision(DL-027)
	if req.Sync != nil {
		if len(req.Repos) != 1 {
			problems = append(problems, "sync requires a single repository")
		}
		if err := git.ValidBranchName(req.Sync.Branch); err != nil {
			problems = append(problems, err.Error())
		}
		if !git.ValidCommitSHA(req.Sync.BaseCommit) {
			problems = append(problems, "sync base_commit must be a 40-character hex commit SHA")
		}
		if len(req.Sync.Bundle) > git.MaxSyncBundleBytes {
			problems = append(problems, fmt.Sprintf("sync bundle is %d bytes; the limit is %d", len(req.Sync.Bundle), git.MaxSyncBundleBytes))
		}
	}
	// The model travels into the sandbox's config through a shell
	// heredoc, so it is bounded here as the goal and the check are.
	//
	// @decision(DL-014)
	if len(req.Model) > MaxModelBytes {
		problems = append(problems, fmt.Sprintf(
			"the model is %d bytes; the limit is %d", len(req.Model), MaxModelBytes))
	}
	// The sandbox rules live in one place; a request is checked against
	// the same Validate the provider boundary uses, on a spec that is
	// otherwise complete.
	sb := req.Sandbox
	probe := sandbox.Spec{
		Image: req.Image, Command: []string{"true"},
		CPU: sb.CPU, MemoryMiB: sb.MemoryMiB, CPULimit: sb.CPULimit, MemoryLimitMiB: sb.MemoryLimitMiB,
		Timeout: sb.Timeout, IdleTimeout: sb.IdleTimeout,
		Regions: sb.Regions, Cloud: sb.Cloud, Workdir: sb.Workdir,
		InboundCIDRs: sb.InboundCIDRs, Egress: sandbox.EgressOpen(),
	}
	if err := probe.Validate(); err != nil {
		problems = append(problems, err.Error())
	}
	problems = append(problems, s.variantProblems(req)...)
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", ErrInvalidRequest, strings.Join(problems, "; "))
	}
	return nil
}

// failLaunch records a launch that ended without a session: the row
// failed with p's detail as its error (or stopped, when a delete asked
// for it), the run ended, and the launch stream ended with p.
//
// @decision(DL-005) @decision(DL-135)
func (s *Service) failLaunch(storeCtx context.Context, sess store.Session, log *launchLog, kind telemetry.SessionKind, plan runPlan, started time.Time, p ProblemView) {
	t := s.deps.Now()
	sess.StoppedAt = &t
	s.mu.Lock()
	deleted := s.deleted[sess.ID]
	delete(s.deleted, sess.ID)
	s.mu.Unlock()
	// The delete may have been recorded by another replica, where
	// this process's map says nothing.
	//
	// @decision(DL-003)
	if !deleted {
		if got, err := s.deps.Store.Sessions().CancelRequested(storeCtx, sess.OrgID, sess.ID); err == nil {
			deleted = got
		}
	}
	if deleted {
		// The launch was cancelled by a delete; that is the outcome
		// the user asked for, not a failure.
		sess.State = store.StateStopped
		sess.Error = ""
		p.Detail = "deleted while starting"
	} else {
		sess.State = store.StateFailed
		sess.Error = p.Detail
		// @decision(DL-011)
		log.mu.Lock()
		step := launchStep(log.running)
		log.mu.Unlock()
		s.deps.Metrics.SessionLaunched(storeCtx, kind, false, step, s.deps.Now().Sub(started))
	}
	if uerr := s.deps.Store.Sessions().Update(storeCtx, sess); uerr != nil {
		s.deps.Warn(fmt.Sprintf("launch %s: record failure: %v", sess.ID, uerr))
	}
	s.endFailedRun(storeCtx, sess, plan, t)
	s.forgetSession(sess.ID)
	log.fail(p)
}

// launchPanicked, deferred in a launch's goroutine, ends a launch that
// panicked as failLaunch ends a failed one, so its stream ends and its
// row does not stay starting, then panics again for safego.Do to log.
// A launch that had already committed its session keeps it.
//
// @decision(DL-135)
func (s *Service) launchPanicked(ctx context.Context, sess store.Session, log *launchLog, kind telemetry.SessionKind, plan runPlan, started time.Time) {
	v := recover()
	if v == nil {
		return
	}
	storeCtx := context.WithoutCancel(ctx)
	ref := logInternal(fmt.Errorf("launch of session %s panicked: %v", sess.ID, v))
	p := ProblemView{Title: "Launch failed", Status: 500,
		Detail: "internal error (reference " + ref + "); the detail is in the server log"}
	switch current, err := s.deps.Store.Sessions().Get(storeCtx, sess.OrgID, sess.ID); {
	case err == nil && current.State == store.StateStarting:
		s.failLaunch(storeCtx, current, log, kind, plan, started, p)
	case err == nil && current.State == store.StateRunning:
		log.ready(viewOf(current, s.deps.Now()))
	default:
		log.fail(p)
	}
	panic(v)
}

// launch provisions a session's sandbox and records the outcome on the
// row. The variadic mutators adjust the launch options just before the
// launcher is called; a job's session uses one to attach its
// JobOptions, and an ordinary session passes none.
//
// @decision(DL-005) @decision(DL-045)
func (s *Service) launch(ctx context.Context, sess store.Session, log *launchLog, kind telemetry.SessionKind, plan runPlan, with ...func(*session.Options)) {
	// The store is written from a context that no request owns.
	storeCtx := context.WithoutCancel(ctx)
	// @decision(DL-011)
	started := s.deps.Now()
	fail := func(err error) {
		s.deps.Warn(fmt.Sprintf("launch %s: %v", sess.ID, err))
		// The row's error reaches the session's views and the launch
		// stream, so a store failure is stored as the fixed message.
		//
		// @decision(DL-135)
		s.failLaunch(storeCtx, sess, log, kind, plan, started, ProblemView{Title: "Launch failed", Status: 502, Detail: clientText(err)})
	}

	// The session's owner, not the server, decides which credentials
	// reach the sandbox. The session carries the owner already, so the
	// launch needs no principal of its own.
	//
	// @decision(DL-042)
	forge, tiers, err := s.forgeFor(ctx, sess.OrgID, sess.OwnerID, policyFromRequest(sess.Request))
	if err != nil {
		fail(err)
		return
	}
	for _, t := range tiers {
		if t.Tier == TierNone {
			log.Warning(fmt.Sprintf("no credential for %s: %s", t.Platform, t.Reason))
		}
	}
	var (
		selections []git.Selection
		denied     []string
	)
	localBundleOnly := len(sess.Request.Repos) == 1 && sess.Request.Repos[0].Platform == "" && sess.Request.Sync != nil
	if !localBundleOnly {
		// A launch that named all itself fails where a platform may not have
		// it; one that took all from a preference falls back and says so.
		//
		// @decision(DL-043)
		selections, denied, err = s.grantSelections(ctx, forge, tiers, sess.Request)
		if err != nil {
			// When a synced launch has a full bundle, missing platform credentials
			// fall back to bundle-only initialization inside the sandbox.
			//
			// @decision(DL-027)
			if sess.Request.Sync != nil && len(sess.Request.Sync.Bundle) > 0 && len(sess.Request.Repos) == 1 {
				log.Warning(fmt.Sprintf("seeding %s/%s from your local git bundle without a forge credential (%v)",
					sess.Request.Repos[0].Owner, sess.Request.Repos[0].Name, redact.Error(err)))
				selections, denied = nil, nil
			} else {
				fail(err)
				return
			}
		}
		if len(denied) > 0 {
			if !sess.Request.GitAccessPreferred {
				fail(errors.New(gitAccessRefusal(denied)))
				return
			}
			log.Warning(gitAccessFallback(denied))
		}
	}
	sb := sess.Request.Sandbox
	egress, err := s.egressFor(sess.Request, selections)
	if err != nil {
		fail(err)
		return
	}
	// @decision(DL-171) @decision(DL-172)
	if note := pluginNote(sess.Request); note != "" {
		log.Note(note)
	}
	// The warning travels with the launch rather than being printed by
	// the client: only the server knows which keys it holds.
	//
	// @decision(DL-036) @decision(DL-002)
	// The user's own keys override the deployment's, per variable.
	//
	// @decision(DL-042)
	providerKeys, err := s.storedProviderKeys(ctx, sess.OrgID, sess.OwnerID)
	if err != nil {
		fail(err)
		return
	}
	// The OpenCode sign-in is refreshed now if it would lapse during
	// the session.
	//
	// @decision(DL-015)
	consoleToken, consoleGen, consoleNote, err := s.freshConsoleToken(ctx, sess.OrgID, sess.OwnerID, sb.Timeout)
	if err != nil {
		fail(err)
		return
	}
	if consoleNote != "" {
		log.Warning(consoleNote)
	}
	providerKeys = withConsoleKey(providerKeys, consoleToken)
	// Read at launch, so a credential stored since needs no restart.
	//
	// @decision(DL-075) @decision(DL-073)
	routed, routedNotes, err := s.routesFor(ctx, sess)
	if err != nil {
		fail(err)
		return
	}
	for _, n := range routedNotes {
		log.Warning(n)
	}
	// @decision(DL-120)
	if name := sess.Request.Template; name != "" {
		log.Note("sandbox settings are from your template " + name + ", under what this launch set itself")
	}
	proxied := make([]credproxy.Route, len(routed))
	presets := make([]routedcred.Route, len(routed))
	for i, c := range routed {
		proxied[i], presets[i] = c.Proxied(), c.Route
	}
	if len(providerKeys) == 0 {
		log.Warning("no model provider key is configured (ANTHROPIC_API_KEY and friends), so the agent cannot reach a model")
	}
	// The author is the launching user's profile, then the server's
	// configured identity as the last resort.
	//
	// @decision(DL-044)
	identity := git.ResolveIdentity(
		git.Identity{Name: sess.Request.GitName, Email: sess.Request.GitEmail},
		func() git.Identity { return s.userIdentity(ctx, sess.OrgID, sess.OwnerID) },
		func() git.Identity { return s.deps.Identity })
	// The variant is derived again from this server's recipe: a job may
	// have waited through a deploy that changed the pin or the toolchain,
	// and the name stored at create would then name an image nobody
	// builds. Add-ons this server no longer offers fail the launch.
	//
	// @decision(DL-033) @decision(DL-016)
	addons, err := toolchain.Parse(sess.Request.Addons)
	if err != nil {
		fail(fmt.Errorf("the session's add-ons cannot be built by this server: %w", err))
		return
	}
	pick := variantPick{image: sess.Request.Image, addons: addons}
	if spec, ok := s.variantOf(sess.Request); ok {
		pick = s.pickVariant(ctx, attributionUser(sess.OwnerID), spec, log.Note)
		// Its name still resolves, so the launch would only meet Modal's
		// NotFound.
		//
		// @decision(DL-016)
		if pick.rebuild && !s.deps.Defaults.BuildOnDemand {
			fail(fmt.Errorf("the image for these add-ons was pruned as unused, and this server does not build images on demand; "+
				"an operator rebuilds it with `%s`", session.BuildCommand(*pick.build)))
			return
		}
	} else if base := s.baseImage(); pick.image == base {
		// The base is never built on demand (DL-032), so a pruned one
		// is the operator's to rebuild.
		//
		// @decision(DL-016)
		if s.ImageDeleted(ctx, base) {
			fail(fmt.Errorf("the image %s was pruned as unused; an operator rebuilds it with `spov serve image build`", base))
			return
		}
		s.useImage(ctx, store.Image{Name: base, Kind: store.ImageBase})
	}
	opts := session.Options{
		Name: sess.Name,
		// Attribution is the session's owner, not the server's own
		// user.
		//
		// @decision(DL-009)
		User:       attributionUser(sess.OwnerID),
		Org:        attributionUser(sess.OrgID),
		Image:      pick.image,
		Selections: selections,
		// @decision(DL-033) @decision(DL-016)
		Variant:        pick.build,
		BuildVariant:   s.deps.Defaults.BuildOnDemand,
		RebuildVariant: pick.rebuild,
		Addons:         pick.addons,
		// A resumed run gets the stored variables again.
		//
		// @decision(DL-096)
		Env:           sess.Request.Env,
		Landing:       sess.Request.Landing,
		Model:         sess.Request.Model,
		ModelUnlisted: s.modelUnlisted(sess.Request.Model),
		// @decision(DL-171)
		Plugins:        sess.Request.Plugins,
		CPU:            sb.CPU,
		MemoryMiB:      sb.MemoryMiB,
		CPULimit:       sb.CPULimit,
		MemoryLimitMiB: sb.MemoryLimitMiB,
		Timeout:        sb.Timeout,
		IdleTimeout:    sb.IdleTimeout,
		Regions:        sb.Regions,
		Cloud:          sb.Cloud,
		Workdir:        sb.Workdir,
		Port:           s.deps.Defaults.Port,
		TokenTTL:       sb.Timeout,
		Egress:         egress,
		InboundCIDRs:   sb.InboundCIDRs,
		ProviderKeys:   providerKeys,
		// @decision(DL-034)
		ProviderAPIs: prep.ProviderAPIs(),
		// @decision(DL-072) @decision(DL-075)
		Routes: proxied,
		// @decision(DL-076)
		Presets:  presets,
		Identity: identity,
	}
	// @decision(DL-027)
	if sess.Request.Sync != nil {
		var slug, dir string
		if len(sess.Request.Repos) == 1 {
			r := sess.Request.Repos[0]
			slug = r.Owner + "/" + r.Name
			dir = git.SingleRepoDir(r.Owner, r.Name)
		}
		opts.Sync = &session.SyncSeed{
			Branch:     sess.Request.Sync.Branch,
			BaseCommit: sess.Request.Sync.BaseCommit,
			Bundle:     sess.Request.Sync.Bundle,
			Slug:       slug,
			Dir:        dir,
		}
	}
	// @decision(DL-084) @decision(DL-085)
	opts.Run = plan.number()
	// @decision(DL-291)
	opts.Carried = sess.Request.Carried
	opts.ExitSnapshot = kind != telemetry.KindJob && s.deps.Snapshots != nil
	for _, fn := range with {
		fn(&opts)
	}
	live, err := s.deps.Launch(ctx, opts, log)
	if err != nil {
		fail(s.imageGone(storeCtx, pick, err))
		return
	}
	if live == nil {
		fail(errors.New("the launcher returned no session"))
		return
	}
	// A transcript resume imports the session's conversations through
	// the launcher's own connection, before the session is running.
	//
	// @decision(DL-089)
	if plan.origin() == store.RunFromTranscript {
		s.importConversations(ctx, sess, live, log)
	}
	// @decision(DL-291)
	if len(plan.Carried) > 0 {
		s.carryConversations(ctx, sess, live, plan.Carried, log)
	}
	// The launcher's proxy proved the path; the client that attaches
	// runs its own.
	live.CloseProxy()

	// A delete that arrived while the launch ran could not terminate a
	// sandbox that did not exist yet; it is terminated here instead.
	// Cancel and commit are mutually exclusive across replicas.
	//
	// @decision(DL-003)
	sess.State = store.StateRunning
	sess.SandboxID = live.Info.ID
	sess.Clones = live.Clones
	sess.Landing = live.Landing
	// @decision(DL-042)
	sess.Credentials = withTiers(storedCredentials(live.Credentials, true), tiers)
	// @decision(DL-075)
	sess.RoutedCredentials = nil
	for _, c := range routed {
		sess.RoutedCredentials = append(sess.RoutedCredentials, c.record())
	}
	if len(routed) > 0 {
		log.Note("the proxy holds routed credentials " + routedNames(routed))
	}
	// @decision(DL-033)
	sess.Booted = store.BootedImage{Image: pick.image, Addons: toolchain.Installed(pick.addons)}
	noteStoredTokens(log, live.Credentials)
	if len(live.ProxiedKeys) > 0 {
		log.Note(ProxiedKeysNote(live.ProxiedKeys))
	}
	// When the renewable token lapses is what the renewal pass keys on.
	// Which grant the sidecar holds is what it compares a refreshed
	// grant with; a sandbox without the sidecar cannot be given a new
	// token, so it records none.
	//
	// @decision(DL-021) @decision(DL-015) @decision(DL-034)
	keys := launchKeys{minted: s.deps.Now(), expires: live.RenewableExpiry, ca: s.keepProxyCA(sess, live.ProxyCA)}
	if consoleGen > 0 && slices.Contains(live.ProxiedKeys, prep.OpenCodeKeyEnv) {
		keys.grant = consoleGen
	}
	run := s.runOf(sess, plan, live.Info.ID, pick.image, live.ExitSnapshot)
	cancelled, err := s.commitLaunch(storeCtx, sess, run, keys)
	if err != nil {
		s.deps.Warn(fmt.Sprintf("launch %s: record success: %v", sess.ID, err))
	}
	// A CA the store does not hold is kept in this process.
	//
	// @decision(DL-034)
	if !cancelled && (keys.ca == nil || err != nil) {
		s.holdProxyCA(sess, live.ProxyCA)
	}
	if cancelled {
		s.mu.Lock()
		delete(s.deleted, sess.ID)
		s.mu.Unlock()
		if err := live.Close(storeCtx); err != nil {
			s.deps.Warn(fmt.Sprintf("launch %s: terminate after delete: %v", sess.ID, err))
		}
		fail(errors.New("deleted while starting"))
		return
	}
	s.mu.Lock()
	s.live[sess.ID] = live
	// The launch is committed from here: a delete must take the
	// terminate path, not the cancel-the-launch path.
	delete(s.launches, sess.ID)
	s.mu.Unlock()

	// The recorder is told NOW rather than at its next poll. It runs
	// every ReconcileInterval (30 s), which is longer than a short
	// interactive session lives — so without this a person's whole
	// session can finish before anything is listening, and the volatile
	// stream replays nothing.
	//
	// After the cancelled check on purpose: a launch cancelled while
	// starting terminates its sandbox and never reaches here, so no
	// nudge is sent for a session that is already going away. And after
	// the commit, because Sync skips a session that is not `running`
	// with a sandbox id — a nudge sent earlier would find nothing to
	// attach to.
	//
	// @decision(DL-017)
	if s.OnStart != nil {
		s.OnStart(sess)
	}

	// @decision(DL-011)
	s.deps.Metrics.SessionLaunched(storeCtx, kind, true, "", s.deps.Now().Sub(started))
	log.ready(viewOf(sess, s.deps.Now()))
	// @decision(DL-087)
	if plan.number() > 1 {
		s.deliverFirstMessage(storeCtx, sess)
	}
}

// launchKeys are what the renewal and sidecar passes key on, recorded
// by the launch: the renewable token's mint time and expiry (none when
// expires is zero), the OpenCode grant generation the sidecar holds
// (none when 0) and the sealed proxy CA (none when nil).
//
// @decision(DL-021) @decision(DL-015) @decision(DL-034)
type launchKeys struct {
	minted, expires time.Time
	grant           int
	ca              *store.SealedValue
}

// write records keys on the session.
func (k launchKeys) write(ctx context.Context, sessions store.SessionStore, sess store.Session) error {
	if !k.expires.IsZero() {
		if err := sessions.SetGitToken(ctx, sess.OrgID, sess.ID, k.minted, k.expires); err != nil {
			return fmt.Errorf("record the git token's expiry: %w", err)
		}
	}
	if k.grant > 0 {
		if err := sessions.SetOpenCodeGrant(ctx, sess.OrgID, sess.ID, k.grant); err != nil {
			return fmt.Errorf("record the OpenCode sign-in it holds: %w", err)
		}
	}
	if k.ca != nil {
		if err := sessions.SetProxyCA(ctx, sess.OrgID, sess.ID, *k.ca); err != nil {
			return fmt.Errorf("keep the proxy CA: %w", err)
		}
	}
	return nil
}

// commitLaunch records a finished launch as running, with its keys,
// unless a delete asked for it to be cancelled first. The read and the
// writes are one transaction so no delete can land between them, and so
// no session is ever running without its keys, even when the process
// stops as the launch commits. It reports whether the launch was
// cancelled rather than committed.
//
// @decision(DL-003) @decision(DL-021)
func (s *Service) commitLaunch(ctx context.Context, sess store.Session, run store.Run, keys launchKeys) (bool, error) {
	var cancelled bool
	err := s.deps.Store.Tx(ctx, func(tx store.Store) error {
		var err error
		if cancelled, err = tx.Sessions().CancelRequested(ctx, sess.OrgID, sess.ID); err != nil {
			return err
		}
		if cancelled {
			return nil
		}
		if err := tx.Sessions().Update(ctx, sess); err != nil {
			return err
		}
		// @decision(DL-085)
		if err := recordRun(ctx, tx, run); err != nil {
			return err
		}
		return keys.write(ctx, tx.Sessions(), sess)
	})
	return cancelled, err
}

// Log returns a session's launch log, if this process ran the launch.
func (s *Service) Log(id string) (*launchLog, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.logs[id]
	return l, ok
}

// Get resolves a session the principal may see.
func (s *Service) Get(ctx context.Context, p auth.Principal, ref string) (store.Session, error) {
	sess, err := s.deps.Store.Sessions().Get(ctx, p.OrgID, ref)
	// A name no live session holds is the caller's newest stopped
	// session of that name, so a stopped one can be found to resume.
	//
	// @decision(DL-087)
	if errors.Is(err, store.ErrNotFound) && !store.ValidID(ref) {
		if found, ferr := s.deps.Store.Sessions().List(ctx, p.OrgID, store.SessionFilter{Name: ref, OwnerID: p.UserID, Limit: 1}); ferr == nil && len(found) == 1 {
			sess, err = found[0], nil
		}
	}
	// A job's session name resolves through its job, under the job's
	// access rule, so an admin reaches another user's job by it too.
	//
	// @decision(DL-218)
	if errors.Is(err, store.ErrNotFound) {
		if id, ok := jobOfSessionName(ref); ok {
			if job, jerr := s.GetJob(ctx, p, id); jerr == nil {
				sess, err = s.deps.Store.Sessions().Get(ctx, p.OrgID, job.SessionID)
			}
		}
	}
	if err != nil {
		return store.Session{}, err
	}
	if !p.CanAccess(sess.OwnerID) {
		// Not found rather than forbidden: the existence of another
		// user's session is not the caller's to learn.
		return store.Session{}, store.ErrNotFound
	}
	return sess, nil
}

// List returns the sessions the principal may see, newest first, the
// page f names.
//
// @decision(DL-012)
func (s *Service) List(ctx context.Context, p auth.Principal, f store.SessionFilter) ([]store.Session, error) {
	if !p.Admin {
		f.OwnerID = p.UserID
	}
	return s.deps.Store.Sessions().List(ctx, p.OrgID, f)
}

// CountSessions counts what List would return without its page.
//
// @decision(DL-012)
func (s *Service) CountSessions(ctx context.Context, p auth.Principal, f store.SessionFilter) (int, error) {
	if !p.Admin {
		f.OwnerID = p.UserID
	}
	return s.deps.Store.Sessions().Count(ctx, p.OrgID, f)
}

// StreamList is what the session-state stream sends: the newest limit
// sessions, then every live session older than them, newest first.
//
// @decision(DL-012)
func (s *Service) StreamList(ctx context.Context, p auth.Principal, limit int) ([]store.Session, error) {
	page, err := s.List(ctx, p, store.SessionFilter{Limit: limit})
	if err != nil {
		return nil, err
	}
	if len(page) < limit {
		// The whole history fits, so every live session is in it.
		return page, nil
	}
	live, err := s.List(ctx, p, store.SessionFilter{States: store.LiveStates, Before: page[len(page)-1].ID})
	if err != nil {
		return nil, err
	}
	return append(page, live...), nil
}

// Delete terminates the session's sandbox and revokes its tokens, and
// records it stopped only once that has succeeded, so a failed
// termination can be retried. A session that is already stopped is not
// an error. A session still launching is cancelled; its launch records
// the stop and terminates whatever it had created.
//
// @decision(DL-005)
func (s *Service) Delete(ctx context.Context, p auth.Principal, ref string) error {
	return s.deleteFor(ctx, p, ref, telemetry.TerminationStopped)
}

// deleteFor is Delete, recording the stop under the given reason.
//
// @decision(DL-005) @decision(DL-101)
func (s *Service) deleteFor(ctx context.Context, p auth.Principal, ref string, reason telemetry.Termination) error {
	sess, err := s.Get(ctx, p, ref)
	if err != nil {
		return err
	}
	if !sess.State.Live() {
		return nil
	}
	// A launch is only cancellable while it has not yet recorded a
	// sandbox. Once the store has one, cancelling would set a flag the
	// launch is already past reading, and the delete would report
	// success while the sandbox billed on.
	//
	// The signal is durable because the launch may be running on
	// another replica: an in-memory flag would be invisible there, and
	// the delete would mark the row stopped while that replica went on
	// to write it back as running with a live sandbox.
	//
	// @decision(DL-003)
	if sess.State == store.StateStarting && sess.SandboxID == "" {
		cancelled, err := s.deps.Store.Sessions().RequestCancel(ctx, sess.OrgID, sess.ID, s.deps.Now())
		if err != nil {
			return err
		}
		if cancelled {
			// Whoever is launching resolves the row: this replica
			// through the cancel below, another through the check it
			// makes before committing.
			s.mu.Lock()
			cancel, launching := s.launches[sess.ID]
			s.mu.Unlock()
			if launching {
				cancel()
			}
			return nil
		}
		// The launch committed between the read and the update, so the
		// terminate path below is the right one; re-read for the
		// sandbox it recorded.
		if sess, err = s.deps.Store.Sessions().Get(ctx, sess.OrgID, sess.ID); err != nil {
			return err
		}
		if !sess.State.Live() {
			return nil
		}
	}
	// @decision(DL-017)
	if s.OnStop != nil && sess.State == store.StateRunning && sess.SandboxID != "" {
		s.OnStop(ctx, p, sess)
	}

	s.mu.Lock()
	live := s.live[sess.ID]
	s.mu.Unlock()

	switch {
	case live != nil:
		if err := live.Close(ctx); err != nil {
			return err
		}
		s.mu.Lock()
		delete(s.live, sess.ID)
		s.mu.Unlock()
	case sess.SandboxID != "":
		// Any replica can end any session: the sandbox ID is in the
		// store, so the handle is obtainable without the launching
		// process. The token revoker is not, but skipping it here
		// loses nothing durable (DL-041).
		//
		// @decision(DL-003)
		h, err := s.deps.Provider.Get(ctx, sess.SandboxID)
		if err != nil && !errors.Is(err, sandbox.ErrNotFound) {
			return err
		}
		if err == nil {
			if err := h.Terminate(ctx); err != nil {
				return err
			}
		}
	}
	t := s.deps.Now()
	s.forgetSession(sess.ID)
	// @decision(DL-021)
	s.releaseRenewed(ctx, sess.ID)
	// Only the stop that moved the row counts; a concurrent one, or
	// the reconciler, may have got there first.
	//
	// @decision(DL-011)
	took, err := s.deps.Store.Sessions().MarkStopped(ctx, sess.OrgID, sess.ID, store.StateStopped, t, sess.Error)
	if err != nil {
		return err
	}
	if took {
		recordStop(ctx, s.deps.Metrics, s.deps.Store, sess, t, reason)
	}
	return nil
}

// Close ends every launch this process started without terminating the
// sandboxes: it releases handles and proxies on shutdown.
func (s *Service) Close() {
	s.pushes.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, live := range s.live {
		_ = live.Detach()
		delete(s.live, id)
	}
	s.passwords.clear()
	// A cached connection is a live unrevocable credential, so it goes
	// with the passwords rather than surviving into whatever reads this
	// process's memory next.
	//
	// @decision(DL-030)
	s.conns.clear()
}

// noteStoredTokens says, once per platform, where a stored token went
// and that spov cannot check what it reaches. A renewable token is
// narrowed by the forge and needs no note.
//
// @decision(DL-043) @decision(DL-034)
func noteStoredTokens(log *launchLog, creds []session.Credential) {
	for _, c := range creds {
		switch {
		case c.Renewable:
		case c.Proxied:
			log.Note(ProxiedTokenNote(c.Platform, c.Forge, c.All))
		default:
			log.Note(StoredTokenNote(c.Platform))
		}
	}
}

// ProxiedKeysNote is the launch log's line naming the model provider
// keys the credential proxy holds.
//
// @decision(DL-034)
func ProxiedKeysNote(names []string) string {
	return "model provider keys held by spov's proxy, which sets each only on its provider's API: " +
		strings.Join(names, ", ")
}

// StoredTokenNote is the launch log's line for a platform whose stored
// token goes into the sandbox unchanged.
//
// @decision(DL-043)
func StoredTokenNote(platform string) string {
	return fmt.Sprintf("the sandbox gets the stored %s token as it is: it reaches whatever it was created to reach, "+
		"and spov cannot check that (scope it to specific repositories when you create it)", platform)
}

// ProxiedTokenNote is the launch log's line for a stored token the
// credential proxy holds. all is git access all, where the proxy uses it
// on any repository.
//
// @decision(DL-034) @decision(DL-043) @decision(DL-107)
func ProxiedTokenNote(platform, forge string, all bool) string {
	if all {
		return fmt.Sprintf("the stored %s token is held by spov's proxy and used on every repository it reaches "+
			"(git access all)", platform)
	}
	graphql := ""
	switch forge {
	case "github":
		graphql = " (except GitHub's GraphQL API and search, which name no repository)"
	// @decision(DL-034)
	case "gitlab":
		graphql = " (except GitLab's GraphQL API, which names no project)"
	}
	return fmt.Sprintf("the stored %s token is held by spov's proxy and used only for this session's repositories%s, "+
		"but spov cannot check what the token itself reaches (scope it to specific repositories when you create it)",
		platform, graphql)
}

// withTiers records on each credential the tier its platform resolved to.
//
// @decision(DL-042)
func withTiers(creds []store.SessionCredential, tiers []PlatformTier) []store.SessionCredential {
	for i := range creds {
		for _, t := range tiers {
			if t.Platform == creds[i].Platform && (t.Tier == TierUser || t.Tier == TierOrg) {
				creds[i].Tier = string(t.Tier)
			}
		}
	}
	return creds
}

// storedCredentials is the launch's credentials as the session row keeps
// them: the kind, where it is held and how far it reaches, never the
// secret. known is false for an adopted sandbox, whose holder is not
// recorded.
//
// @decision(DL-043) @decision(DL-034)
func storedCredentials(creds []session.Credential, known bool) []store.SessionCredential {
	out := make([]store.SessionCredential, 0, len(creds))
	for _, c := range creds {
		kind := store.CredentialStored
		if c.Renewable {
			kind = store.CredentialRenewed
		}
		var holder store.CredentialHolder
		if known {
			holder = store.CredentialInSandbox
			if c.Proxied {
				holder = store.CredentialInProxy
			}
		}
		access := store.GitAccessRepos
		if c.All {
			access = store.GitAccessAll
		}
		out = append(out, store.SessionCredential{Platform: c.Platform, Kind: kind, Holder: holder, Forge: c.Forge, Access: access})
	}
	return out
}

// spovEnvNames are the variables spov sets in the request's sandbox: the
// add-ons it asks for (an unparsable list is refused elsewhere) and every
// provider key it may be given.
//
// @decision(DL-097)
func spovEnvNames(req store.SessionRequest) []string {
	addons, _ := toolchain.Parse(req.Addons)
	return opencode.SpovEnvNames(addons, prep.ProviderKeyEnvs())
}
