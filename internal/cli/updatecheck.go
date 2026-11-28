package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/jimutt/spov/internal/selfupdate"
)

// The update check's timeouts: fly's runs beside the launch and is
// never waited for; version's is waited for, since the user asked.
//
// @decision(DL-198)
const (
	flyCheckTimeout     = 3 * time.Second
	versionCheckTimeout = 2 * time.Second
)

// updateChecks reports whether this run may ask for, or speak of, a
// newer release: a person is reading stderr, it is not CI, the build is
// a release and the user has not turned the check off.
//
// @decision(DL-198)
func (e *Env) updateChecks() bool {
	if !e.stderrIsTerminal() || e.Environ.Getenv("CI") != "" || !selfupdate.IsRelease(e.buildVersion()) {
		return false
	}
	res, err := e.config()
	return err == nil && res.Config.Updates.Check
}

// updateNotice is the line naming a newer release the cache knows of,
// or "" when there is none.
//
// @decision(DL-198)
func (e *Env) updateNotice(c selfupdate.Checked) string {
	current := e.buildVersion()
	latest, ok := c.Newer(current)
	if !ok {
		return ""
	}
	how := "spov update"
	if exe, err := e.executable(); err == nil && selfupdate.FromHomebrew(exe) {
		how = "brew upgrade --cask spov"
	}
	return fmt.Sprintf("spov %s is available (you have %s): %s", latest, current, how)
}

// startUpdateCheck is fly's half: it holds the notice of a release an
// earlier run learned of, for the end of the launch view, and asks
// again in the background when that answer is a day old. Nothing waits
// for the request.
//
// @decision(DL-198)
func (e *Env) startUpdateCheck(ctx context.Context) {
	if !e.updateChecks() {
		return
	}
	dir, err := e.stateDir()
	if err != nil {
		return
	}
	c := selfupdate.ReadChecked(dir)
	e.pendingNotice = e.updateNotice(c)
	if c.Fresh(e.now()) {
		return
	}
	releases, now := e.releases(), e.now()
	done := make(chan struct{})
	e.updateCheckDone = done
	go func() {
		defer close(done)
		selfupdate.Refresh(context.WithoutCancel(ctx), releases, dir, now, flyCheckTimeout)
	}()
}

// sayUpdateNotice prints fly's held notice once, on stderr.
func (e *Env) sayUpdateNotice() {
	if e.pendingNotice == "" {
		return
	}
	_, _ = fmt.Fprintln(e.Err, e.pendingNotice)
	e.pendingNotice = ""
}

// versionUpdateNotice is `spov version`'s half: a stale answer is asked
// again within versionCheckTimeout, then the notice is printed.
//
// @decision(DL-198)
func (e *Env) versionUpdateNotice(ctx context.Context) {
	if !e.updateChecks() {
		return
	}
	dir, err := e.stateDir()
	if err != nil {
		return
	}
	c := selfupdate.ReadChecked(dir)
	if !c.Fresh(e.now()) {
		c = selfupdate.Refresh(ctx, e.releases(), dir, e.now(), versionCheckTimeout)
	}
	if line := e.updateNotice(c); line != "" {
		_, _ = fmt.Fprintln(e.Err, line)
	}
}

// serverVersionNote says which build a hosted server runs when it is not
// this CLI's, so the user knows to ask for its upgrade. It needs no
// outside request, so the update check's setting does not turn it off.
//
// @decision(DL-198)
func (e *Env) serverVersionNote(ctx context.Context) {
	if !e.stderrIsTerminal() || e.Environ.Getenv("CI") != "" {
		return
	}
	if hosted, err := e.hostedServer(); err != nil || !hosted {
		return
	}
	c, ok := e.existingClient(ctx)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, versionCheckTimeout)
	defer cancel()
	me, err := c.Me(ctx)
	if err != nil || !selfupdate.ValidVersion(me.ServerVersion) || me.ServerVersion == e.buildVersion() {
		return
	}
	_, _ = fmt.Fprintf(e.Err, "the server runs %s (this spov is %s)\n", me.ServerVersion, e.buildVersion())
}
