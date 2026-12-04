package cli

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/git"
	"github.com/jimutt/spov/internal/server"
	"github.com/jimutt/spov/internal/server/client"
)

// syncTimeout bounds checking the checkout before a sandbox's repository
// state when a session closes.
//
// @decision(DL-027)
const syncTimeout = 2 * time.Minute

// flySync is how a `spov fly` launch syncs: a flag first, then
// sandbox.sync, unset being syncAuto.
type flySync int

const (
	syncAuto flySync = iota
	syncAlways
	syncNever
)

// flySyncMode resolves --sync, --no-sync and sandbox.sync.
//
// @decision(DL-095)
func flySyncMode(cfg config.Config, opts flyOptions) flySync {
	switch {
	case opts.Sync:
		return syncAlways
	case opts.NoSync:
		return syncNever
	case cfg.Sandbox.Sync == nil:
		return syncAuto
	case *cfg.Sandbox.Sync:
		return syncAlways
	default:
		return syncNever
	}
}

// autoSyncs reports whether an automatic launch syncs: it names no
// repository, its project file lists none, and it runs inside a git
// checkout. Otherwise the repositories come from config or the picker.
//
// @decision(DL-095)
func autoSyncs(ctx context.Context, env *Env, src config.Sources, opts flyOptions) bool {
	if len(opts.Repos) > 0 || src.ProjectRepos {
		return false
	}
	return git.InCheckout(ctx, env.Workdir)
}

// autoSyncRefused is a checkout an automatic launch cannot sync, with
// the way to launch without it. Several platforms matching is answered
// with --sync, since --repo alone launches unsynced.
//
// @decision(DL-095) @decision(DL-066)
func autoSyncRefused(err error) error {
	if errors.Is(err, errSeveralPlatforms) {
		return fmt.Errorf("inside a git checkout, fly syncs it by default: %w (with --sync, or it launches unsynced); or pass --no-sync to launch without it", err)
	}
	if strings.Contains(err.Error(), "--no-sync") {
		return fmt.Errorf("inside a git checkout, fly syncs it by default: %w", err)
	}
	return fmt.Errorf("inside a git checkout, fly syncs it by default: %w; or pass --no-sync to launch without it", err)
}

// bundleOnlyNote says that an automatic launch's checkout has no
// platform it can clone from, so the sandbox has only the local bundle.
//
// @decision(DL-095)
func bundleOnlyNote(checkout git.LocalCheckout) string {
	why := checkout.Owner + "/" + checkout.Name + " matches no configured platform with a credential"
	if checkout.Remote == "" {
		why = "this checkout has no remote"
	}
	return "note: " + why + ", so the sandbox starts from this checkout's commits with no origin and cannot push;" +
		" its work comes back here when the session closes"
}

// repoMismatchError is a --repo that names another repository than the
// checkout a synced launch starts from. Its text is fly's; a sync job
// words its own.
type repoMismatchError struct{ checkout, flag string }

func (e repoMismatchError) Error() string {
	return fmt.Sprintf("--sync uses the current git checkout (%s), which does not match --repo %s; drop --repo or pass --no-sync",
		e.checkout, e.flag)
}

// resolveSyncLaunch inspects the local git checkout, matches its remote
// against the configured platforms when possible (falling back to a
// full local bundle when the repo has no remote, is on an unconfigured
// host, or the server lacks a credential for that platform), and builds
// the RepoRef and SessionSyncRequest for a synced `spov fly` launch.
//
// @decision(DL-027)
func (e *Env) resolveSyncLaunch(ctx context.Context, c *client.Client, cfg config.Config, repoFlags []string) (server.RepoRef, *server.SessionSyncRequest, git.LocalCheckout, error) {
	if len(repoFlags) > 1 {
		return server.RepoRef{}, nil, git.LocalCheckout{}, fmt.Errorf("--sync supports a single repository only; drop the extra --repo flags or pass --no-sync")
	}
	checkout, err := git.InspectLocalCheckout(ctx, e.Workdir, platformKindsByHost(cfg), true)
	// A checkout with no remote sends its whole history from here.
	//
	// @decision(DL-177)
	if tooLarge := (*git.SeedTooLargeError)(nil); errors.As(err, &tooLarge) {
		return server.RepoRef{}, nil, git.LocalCheckout{}, seedTooLarge(tooLarge, git.LocalCheckout{}, "")
	}
	if err != nil {
		return server.RepoRef{}, nil, git.LocalCheckout{}, err
	}
	var wantPlatform string
	if len(repoFlags) == 1 {
		parsed, err := parseRepoFlag(repoFlags[0])
		if err != nil {
			return server.RepoRef{}, nil, git.LocalCheckout{}, err
		}
		if !strings.EqualFold(parsed.Owner, checkout.Owner) || !strings.EqualFold(parsed.Name, checkout.Name) {
			return server.RepoRef{}, nil, git.LocalCheckout{}, repoMismatchError{checkout: checkout.Owner + "/" + checkout.Name, flag: repoFlags[0]}
		}
		wantPlatform = parsed.Platform
	}

	var platformName string
	if checkout.Remote != "" {
		// Only a checkout no platform matches falls back to the bundle;
		// an ambiguous match is an error, or the sandbox gets no origin.
		//
		// @decision(DL-066)
		if platform, err := matchPlatformForCheckout(cfg, checkout, wantPlatform); err == nil {
			platformName = platform.Name
		} else if wantPlatform != "" || !errors.Is(err, errNoPlatformMatch) {
			return server.RepoRef{}, nil, git.LocalCheckout{}, err
		}
	} else if wantPlatform != "" {
		return server.RepoRef{}, nil, git.LocalCheckout{}, fmt.Errorf("local checkout in %s has no git remote; drop --repo %s to seed from the local repository", checkout.Root, repoFlags[0])
	}

	// When no platform matched, or the platform may lack a credential on
	// the server, pack a full bundle of HEAD so the sandbox can initialize
	// the repository without cloning from the forge.
	needFullBundle := platformName == ""
	matched := platformName
	if !needFullBundle && !e.hasPlatformCredential(ctx, c, cfg, platformName) {
		platformName = ""
		needFullBundle = true
	}
	if needFullBundle {
		fullBundle, err := git.BundleHEAD(ctx, checkout.Root)
		if tooLarge := (*git.SeedTooLargeError)(nil); errors.As(err, &tooLarge) {
			return server.RepoRef{}, nil, git.LocalCheckout{}, seedTooLarge(tooLarge, checkout, matched)
		}
		if err != nil {
			return server.RepoRef{}, nil, git.LocalCheckout{}, err
		}
		checkout.Bundle = fullBundle
	}

	ref := server.RepoRef{
		Platform: platformName,
		Owner:    checkout.Owner,
		Name:     checkout.Name,
	}
	req := &server.SessionSyncRequest{
		Branch:     checkout.Branch,
		BaseCommit: checkout.HeadCommit,
	}
	if len(checkout.Bundle) > 0 {
		req.Bundle = base64.StdEncoding.EncodeToString(checkout.Bundle)
	}
	return ref, req, checkout, nil
}

// seedTooLarge says what would let a whole history that is too large to
// send reach the sandbox another way.
//
// @decision(DL-177)
func seedTooLarge(err *git.SeedTooLargeError, checkout git.LocalCheckout, platform string) error {
	switch {
	case checkout.Remote == "":
		return fmt.Errorf("%w; add a remote on a configured forge and push, and the sandbox clones it instead", err)
	case platform == "":
		return fmt.Errorf("%w; add a platform for %s to your user file, and the sandbox clones it instead", err, checkout.Host)
	default:
		return fmt.Errorf("%w; add a credential for %s (spov credentials add %s), and the sandbox clones it instead", err, platform, platform)
	}
}

// hasPlatformCredential reports whether a credential is available for
// platformName, so a synced launch knows whether to send an incremental
// bundle or a full HEAD bundle.
func (e *Env) hasPlatformCredential(ctx context.Context, c *client.Client, cfg config.Config, platformName string) bool {
	p, err := findPlatform(cfg, platformName)
	if err != nil {
		return false
	}
	hosted, _ := e.hostedServer()
	if !hosted {
		if _, err := e.platformToken(ctx, p); err == nil {
			return true
		}
		return false
	}
	if c == nil {
		return true
	}
	var shared []string
	if p.Prefer == config.PreferShared {
		shared = []string{p.Name}
	}
	_, _, platforms, err := c.ListReposFor(ctx, shared)
	if err != nil {
		return true
	}
	for _, pt := range platforms {
		if pt.Platform == platformName {
			return pt.Tier != server.TierNone
		}
	}
	return true
}

func singleViewRepo(view server.SessionView) (server.RepoRef, bool) {
	if len(view.Repos) == 1 {
		return view.Repos[0], true
	}
	if len(view.Repos) == 0 && len(view.Clones) == 1 {
		owner, name, err := git.SplitPath(view.Clones[0])
		if err == nil {
			return server.RepoRef{Owner: owner, Name: name}, true
		}
	}
	return server.RepoRef{}, false
}

// verifySyncCheckout confirms that the current working directory is a
// git checkout of the session's single repository before syncing back.
//
// @decision(DL-027)
func (e *Env) verifySyncCheckout(ctx context.Context, cfg config.Config, view server.SessionView) (git.LocalCheckout, error) {
	if view.Job != nil {
		return git.LocalCheckout{}, fmt.Errorf("--sync is for interactive sessions, not autonomous jobs")
	}
	return e.verifyCheckoutOf(ctx, cfg, view)
}

// verifyCheckoutOf is verifySyncCheckout for any session, a sync job's
// included.
//
// @decision(DL-027) @decision(DL-102)
func (e *Env) verifyCheckoutOf(ctx context.Context, cfg config.Config, view server.SessionView) (git.LocalCheckout, error) {
	want, ok := singleViewRepo(view)
	if !ok {
		n := len(view.Repos)
		if n == 0 {
			n = len(view.Clones)
		}
		return git.LocalCheckout{}, fmt.Errorf("session %s has %d repositories; --sync supports single-repository sessions only",
			displayName(view), n)
	}
	root, err := gitRootIn(ctx, e.Workdir)
	if err != nil {
		return git.LocalCheckout{}, fmt.Errorf("not in a git repository; cd into your local checkout of %s/%s to sync",
			want.Owner, want.Name)
	}
	branch, _ := gitCurrentBranch(ctx, root)
	remote := gitBranchRemote(ctx, root, branch)
	remoteURL, err := gitRemoteURL(ctx, root, remote)
	var host, basePath, owner, name string
	if err == nil && strings.TrimSpace(remoteURL) != "" {
		host, basePath, owner, name, err = git.ParseRemoteURL(remoteURL, platformKindsByHost(cfg))
		if err != nil {
			return git.LocalCheckout{}, fmt.Errorf("remote %q: %w", remote, err)
		}
	} else {
		remote = ""
		owner = "local"
		name = filepath.Base(root)
	}
	if !strings.EqualFold(owner, want.Owner) || !strings.EqualFold(name, want.Name) {
		return git.LocalCheckout{}, fmt.Errorf("local checkout in %s is %s/%s, but session %s is for %s/%s",
			root, owner, name, displayName(view), want.Owner, want.Name)
	}
	if want.Platform != "" && remote != "" {
		if p, err := findPlatform(cfg, want.Platform); err == nil {
			pHost, pBase := platformHostAndBase(p)
			if !strings.EqualFold(host, pHost) || !strings.EqualFold(basePath, pBase) {
				return git.LocalCheckout{}, fmt.Errorf("local checkout remote is on %s%s, but session %s uses platform %s (%s%s)",
					host, basePath, displayName(view), p.Name, pHost, pBase)
			}
		}
	}
	return git.LocalCheckout{
		Root:      root,
		Remote:    remote,
		RemoteURL: remoteURL,
		Host:      host,
		BasePath:  basePath,
		Owner:     owner,
		Name:      name,
		Branch:    branch,
	}, nil
}

// syncSessionBack takes the repository state from the running session
// and applies it to the local checkout. It runs detached from ctx, so
// an interrupt that closed the TUI does not abort it: the checkout check
// is bounded by syncTimeout, the transfer by its own deadline and a
// Ctrl-C, and the landing by nothing once it writes.
//
// @decision(DL-027) @decision(DL-178)
func (e *Env) syncSessionBack(ctx context.Context, c *client.Client, cfg config.Config, view server.SessionView) error {
	detached := context.WithoutCancel(ctx)
	verifyCtx, cancel := context.WithTimeout(detached, syncTimeout)
	checkout, err := e.verifySyncCheckout(verifyCtx, cfg, view)
	cancel()
	if err != nil {
		return err
	}
	repoRef, _ := singleViewRepo(view)
	_, _ = fmt.Fprintf(e.Err, "Syncing %s/%s from the sandbox...\n", repoRef.Owner, repoRef.Name)

	// The ID first, then after a lost server a fresh client, then the
	// name, which survives a restart that gave the session a new ID.
	try := func(ctx context.Context, ask func(*client.Client, string) error) error {
		err := ask(c, view.ID)
		if lostServer(ctx, err) && view.Name != "" {
			if fresh, rerr := e.reconnect(ctx, c); rerr == nil {
				err = ask(fresh, view.Name)
			} else {
				// @decision(DL-238)
				err = afterReconnect(err, rerr)
			}
		}
		if client.IsNotFound(err) && !client.IsUnservedRoute(err) && view.Name != "" {
			err = ask(c, view.Name)
		}
		return err
	}
	spool, err := e.fetchSync(detached, checkout.Root, syncSource{
		archive: func(ctx context.Context) (body io.ReadCloser, err error) {
			err = try(ctx, func(c *client.Client, ref string) (err error) {
				body, err = c.ExportSessionSyncArchive(ctx, ref)
				return err
			})
			return body, err
		},
		export: func(ctx context.Context) (view server.SyncExportView, err error) {
			err = try(ctx, func(c *client.Client, ref string) (err error) {
				view, err = c.ExportSessionSync(ctx, ref)
				return err
			})
			return view, err
		},
	})
	if err != nil {
		return fmt.Errorf("exporting sandbox state: %w", err)
	}
	res, err := e.landSpool(detached, checkout, view, spool)
	if err != nil {
		return err
	}
	printSyncResult(e, res)
	return nil
}

// landSpool applies a spooled sync-back to the local checkout, in place
// when it is still where the session started, else on a branch named
// for the session, and removes the spool. Ctrl-C is held while it runs.
//
// @decision(DL-027) @decision(DL-178)
func (e *Env) landSpool(ctx context.Context, checkout git.LocalCheckout, view server.SessionView, spool git.SpooledSync) (git.SyncResult, error) {
	defer spool.Remove()
	release := e.holdInterrupts()
	defer release()
	startBranch := ""
	if view.Sync != nil {
		if spool.BaseCommit == "" {
			spool.BaseCommit = view.Sync.BaseCommit
		}
		startBranch = view.Sync.Branch
	}
	if startBranch == "" {
		startBranch = spool.Branch
	}
	if spool.BaseCommit == "" && startBranch != "" && checkout.Branch == startBranch {
		if localHead, herr := gitCommandIn(ctx, checkout.Root, "rev-parse", "--verify", "HEAD"); herr == nil && git.ValidCommitSHA(localHead) {
			spool.BaseCommit = strings.ToLower(localHead)
		}
	}
	// The session's name, never its display form, names the fallback
	// branch.
	//
	// @decision(DL-237)
	return git.ApplySync(ctx, checkout.Root, viewName(view), startBranch, spool)
}

// printSyncResult reports how the sandbox's repository state landed
// locally.
//
// @decision(DL-027)
func printSyncResult(env *Env, res git.SyncResult) {
	if res.NoChanges {
		_, _ = fmt.Fprintln(env.Err, "No repository changes to sync.")
		return
	}
	if res.InPlace {
		_, _ = fmt.Fprintf(env.Err, "Synced to %s (%s).\n", printableLine(res.Branch), syncCountsSummary(res.Commits, res.FilesChanged, false))
	} else {
		_, _ = fmt.Fprintf(env.Err, "Synced to branch %s (%s; %s).\n",
			printableLine(res.FallbackBranch), syncCountsSummary(res.Commits, res.FilesChanged, res.DirtyCommitted), printableLine(res.Reason))
		_, _ = fmt.Fprintf(env.Err, "  checkout: git checkout %s\n", printableLine(res.FallbackBranch))
		_, _ = fmt.Fprintf(env.Err, "  merge:    git merge %s\n", printableLine(res.FallbackBranch))
	}
	for _, line := range syncChangeLines(res) {
		_, _ = fmt.Fprintln(env.Err, line)
	}
}

// maxSyncPaths caps the paths a sync-back lists.
//
// @decision(DL-136)
const maxSyncPaths = 30

// syncChangeLines says what a sync-back changed in the checkout: the
// commits it added (count and short range), then each changed (M),
// added (A) and deleted (D) path, at most maxSyncPaths of them, then
// how many more there were. The paths are the sandbox's own words, so
// each is printed with its control characters made visible.
//
// @decision(DL-136)
func syncChangeLines(res git.SyncResult) []string {
	var lines []string
	if res.Commits > 0 && res.RangeFrom != "" && res.RangeTo != "" {
		word := "commits"
		if res.Commits == 1 {
			word = "commit"
		}
		lines = append(lines, fmt.Sprintf("  %d %s added: %s..%s", res.Commits, word, printableLine(res.RangeFrom), printableLine(res.RangeTo)))
	}
	for i, c := range res.Changes {
		if i == maxSyncPaths {
			lines = append(lines, fmt.Sprintf("  and %d more", len(res.Changes)-maxSyncPaths))
			break
		}
		lines = append(lines, fmt.Sprintf("  %c %s", c.Status, printableLine(c.Path)))
	}
	return lines
}

func syncCountsSummary(commits, files int, dirtyCommitted bool) string {
	var parts []string
	if commits > 0 {
		word := "commits"
		if commits == 1 {
			word = "commit"
		}
		parts = append(parts, fmt.Sprintf("%d %s", commits, word))
	}
	if files > 0 {
		word := "files"
		if files == 1 {
			word = "file"
		}
		if dirtyCommitted {
			parts = append(parts, fmt.Sprintf("%d uncommitted %s committed", files, word))
		} else {
			parts = append(parts, fmt.Sprintf("%d uncommitted %s", files, word))
		}
	}
	if len(parts) == 0 {
		return "updated"
	}
	return strings.Join(parts, ", ")
}

// printSyncFailureHint explains that the sandbox was left running after
// a failed sync-back so no work is lost, and prints how to retry or
// discard.
//
// @decision(DL-027)
func printSyncFailureHint(env *Env, name string) {
	_, _ = fmt.Fprintf(env.Err, "\nThe sandbox was NOT terminated and is still running so your work is not lost.\n")
	_, _ = fmt.Fprintf(env.Err, "  retry sync and stop: spov stop %s --sync\n", name)
	_, _ = fmt.Fprintf(env.Err, "  attach:              spov attach %s --sync\n", name)
	_, _ = fmt.Fprintf(env.Err, "  discard and stop:    spov stop %s\n", name)
}

func platformKindsByHost(cfg config.Config) map[string]string {
	out := make(map[string]string, len(cfg.Platforms)*2)
	for _, p := range cfg.Platforms {
		h, base := platformHostAndBase(p)
		if h == "" {
			continue
		}
		out[h] = string(p.Kind)
		if base != "" {
			out[h+base] = string(p.Kind)
		}
	}
	return out
}

func platformHostAndBase(p config.Platform) (host, basePath string) {
	raw := strings.TrimRight(p.BaseURL, "/")
	if raw == "" {
		switch p.Kind {
		case config.KindGitHub:
			return "github.com", ""
		case config.KindGitLab:
			return "gitlab.com", ""
		default:
			return "", ""
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", ""
	}
	h := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(u.Host), ":443"), ":80")
	bp := strings.TrimRight(u.Path, "/")
	return h, bp
}

// errNoPlatformMatch is a checkout whose remote no configured platform
// matches, as opposed to one several platforms match.
//
// @decision(DL-066)
var errNoPlatformMatch = errors.New("no configured platform matches")

// errSeveralPlatforms is a checkout several configured platforms match.
//
// @decision(DL-066)
var errSeveralPlatforms = errors.New("several configured platforms match")

func matchPlatformForCheckout(cfg config.Config, checkout git.LocalCheckout, explicit string) (config.Platform, error) {
	if explicit != "" {
		p, err := findPlatform(cfg, explicit)
		if err != nil {
			return config.Platform{}, err
		}
		h, bp := platformHostAndBase(p)
		if !strings.EqualFold(h, checkout.Host) || !strings.EqualFold(bp, checkout.BasePath) {
			return config.Platform{}, fmt.Errorf("local checkout remote is on %s%s, which does not match platform %s (%s%s)",
				checkout.Host, checkout.BasePath, p.Name, h, bp)
		}
		if err := git.CheckRepoPath(string(p.Kind), checkout.Owner, checkout.Name); err != nil {
			return config.Platform{}, err
		}
		return p, nil
	}
	var matches []config.Platform
	for _, p := range cfg.Platforms {
		h, bp := platformHostAndBase(p)
		if strings.EqualFold(h, checkout.Host) && strings.EqualFold(bp, checkout.BasePath) {
			matches = append(matches, p)
		}
	}
	if len(matches) != 1 && len(cfg.Repos) > 0 {
		for _, r := range cfg.Repos {
			if strings.EqualFold(r.Owner, checkout.Owner) && strings.EqualFold(r.Name, checkout.Name) {
				if p, err := findPlatform(cfg, r.Platform); err == nil {
					h, bp := platformHostAndBase(p)
					if len(matches) == 0 || (strings.EqualFold(h, checkout.Host) && strings.EqualFold(bp, checkout.BasePath)) {
						matches = []config.Platform{p}
						break
					}
				}
			}
		}
	}
	if len(matches) > 1 {
		var byAccount []config.Platform
		for _, p := range matches {
			if strings.EqualFold(p.Account, checkout.Owner) {
				byAccount = append(byAccount, p)
			}
		}
		if len(byAccount) == 1 {
			matches = byAccount
		}
	}
	switch len(matches) {
	case 1:
		p := matches[0]
		if err := git.CheckRepoPath(string(p.Kind), checkout.Owner, checkout.Name); err != nil {
			return config.Platform{}, err
		}
		return p, nil
	case 0:
		return config.Platform{}, fmt.Errorf("%w %s%s (from remote %q); add a `platforms:` entry to %s",
			errNoPlatformMatch, checkout.Host, checkout.BasePath, checkout.Remote, config.UserFileName)
	default:
		names := make([]string, len(matches))
		for i, m := range matches {
			names[i] = m.Name
		}
		return config.Platform{}, fmt.Errorf("%w %s (%s); pass --repo <platform>:%s/%s to choose one",
			errSeveralPlatforms, checkout.Host, strings.Join(names, ", "), checkout.Owner, checkout.Name)
	}
}

func gitRootIn(ctx context.Context, dir string) (string, error) {
	out, err := gitCommandIn(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil || out == "" {
		return "", errors.New("not in a git repository")
	}
	return out, nil
}

func gitCurrentBranch(ctx context.Context, dir string) (string, error) {
	return gitCommandIn(ctx, dir, "symbolic-ref", "-q", "--short", "HEAD")
}

func gitBranchRemote(ctx context.Context, dir, branch string) string {
	if branch != "" {
		if r, err := gitCommandIn(ctx, dir, "config", "--get", "branch."+branch+".remote"); err == nil && r != "" && r != "." {
			return r
		}
	}
	return "origin"
}

func gitRemoteURL(ctx context.Context, dir, remote string) (string, error) {
	return gitCommandIn(ctx, dir, "remote", "get-url", remote)
}

func gitCommandIn(ctx context.Context, dir string, args ...string) (string, error) {
	checkout, err := git.InspectCommandOutput(ctx, dir, args...)
	return checkout, err
}
