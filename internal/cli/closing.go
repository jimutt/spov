package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/charmbracelet/colorprofile"

	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/git"
	"github.com/jimutt/spov/internal/server"
	"github.com/jimutt/spov/internal/server/client"
)

// warningPause is how long the handover waits after showing the launch's
// warnings, so they are seen before OpenCode covers them.
//
// @decision(DL-245)
const warningPause = 2 * time.Second

// sessionReadTimeout bounds the one read of the session a closing block
// makes before it stops it.
const sessionReadTimeout = 10 * time.Second

// exitStyle is the style of a session's closing block on stderr: styled
// on a colour terminal without --plain, plain elsewhere, with the same
// text either way.
//
// @decision(DL-242) @decision(DL-152)
func (e *Env) exitStyle() initStyle {
	on := e.stderrIsTerminal() && !e.NoLaunchView && e.Environ.Getenv("NO_COLOR") == "" && e.Environ.Getenv("TERM") != "dumb"
	return newInitStyle(on, colorprofile.Env(e.Environ.Environ()), darkBackground(e.Environ.Getenv), initWidth)
}

// humanDuration is a duration as the closing block says it: 42s, 42m,
// 1h 05m, 2d 3h.
//
// @decision(DL-242)
func humanDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh %02dm", int(d/time.Hour), int(d%time.Hour/time.Minute))
	}
	return fmt.Sprintf("%dd %dh", int(d/(24*time.Hour)), int(d%(24*time.Hour)/time.Hour))
}

// keptFor is how long a snapshot is kept, in hours below two days and
// whole days from there.
//
// @decision(DL-242)
func keptFor(hours int) string {
	switch {
	case hours == 1:
		return "1 hour"
	case hours < 48:
		return fmt.Sprintf("%d hours", hours)
	}
	return fmt.Sprintf("%d days", hours/24)
}

// closing writes a session's closing block: what ran, what came back,
// and what is kept.
//
// @decision(DL-242)
type closing struct {
	env *Env
	st  initStyle
}

func (e *Env) closingBlock() *closing { return &closing{env: e, st: e.exitStyle()} }

func (c *closing) line(segs ...seg) { c.env.sayLine(c.st.render(segs...)) }

// outcome is one outcome line, led by its mark.
func (c *closing) outcome(mark string, markRole role, text string) {
	c.line(seg{mark, markRole}, seg{" " + text, roleText})
}

// detail is a line under an outcome.
func (c *closing) detail(text string) {
	c.line(seg{"    " + text, roleDim})
}

// commands are lines under an outcome that name a command, aligned.
func (c *closing) commands(rows [][2]string) {
	width := 0
	for _, r := range rows {
		width = max(width, len([]rune(r[0])))
	}
	for _, r := range rows {
		pad := strings.Repeat(" ", width-len([]rune(r[0]))+3)
		c.line(seg{"    ", roleText}, seg{r[0], roleCode}, seg{pad + r[1], roleDim})
	}
}

// summary is the block's first line.
//
// @decision(DL-242)
func (c *closing) summary(v server.SessionView, running bool) {
	started := v.CreatedAt
	if v.RunStartedAt != nil {
		started = *v.RunStartedAt
	}
	dur := humanDuration(c.env.now().Sub(started))
	cost := fmt.Sprintf("sandbox about $%.2f", v.EstimatedCost)
	if running {
		dur += " so far"
		cost = "sandbox about " + hourlyCost(v.Sandbox) + " while it runs"
	}
	c.env.sayLine("")
	c.line(seg{viewName(v), roleTitle}, seg{" · " + reposText(v) + " · " + dur + " · " + cost, roleDim})
	c.env.sayLine("")
}

// reposText is a session's repositories for its summary line: the first
// two by name, then how many more.
func reposText(v server.SessionView) string {
	names := v.Clones
	if len(names) == 0 {
		for _, r := range v.Repos {
			names = append(names, r.Owner+"/"+r.Name)
		}
	}
	switch {
	case len(names) == 0:
		return "no repository"
	case len(names) <= 2:
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s, %s +%d", names[0], names[1], len(names)-2)
}

// launchWarnings repeats the launch's warnings.
//
// @decision(DL-245)
func (c *closing) launchWarnings(warnings []string) {
	for _, w := range warnings {
		c.outcome("!", roleWarnMark, "During launch: "+w)
	}
}

// stopped is the closing line of a stopped session, from what the
// session said ending it would keep.
//
// @decision(DL-242) @decision(DL-203)
func (c *closing) stopped(name string, ending *server.EndingView) {
	switch {
	case ending != nil && ending.Resume == "snapshot" && ending.KeptHours > 0:
		c.line(seg{"✓", roleOKMark}, seg{" Stopped. Workspace kept up to " + keptFor(ending.KeptHours) + ": ", roleText},
			seg{"spov resume " + name, roleCode})
	case ending != nil && ending.Resume == "snapshot":
		c.line(seg{"✓", roleOKMark}, seg{" Stopped. Workspace kept: ", roleText}, seg{"spov resume " + name, roleCode})
	case ending != nil && ending.Resume == "transcript":
		c.line(seg{"✓", roleOKMark}, seg{" Stopped. The conversation is kept; ", roleText},
			seg{"spov resume " + name, roleCode}, seg{" starts it on a fresh clone", roleText})
	default:
		c.outcome("✓", roleOKMark, "Stopped.")
	}
}

// stillRunning closes a session left running. After an attach the way
// back is the command just run, so only the stop is named, and the
// browser for a person who did not use it.
//
// @decision(DL-242) @decision(DL-025)
func (c *closing) stillRunning(name string, synced bool, o finishOptions) {
	c.outcome("●", roleWarnMark, "Still running")
	if o.attach {
		stop := [2]string{"spov stop " + name, "stop it"}
		if synced {
			stop = [2]string{"spov stop " + name + " --sync", "bring its changes here and stop"}
		}
		c.commands([][2]string{stop})
		if !o.web {
			c.detail("re-run with --web to open it in a browser")
		}
		return
	}
	back := "spov attach " + name
	if o.web {
		back += " --web"
	}
	// @decision(DL-268)
	if o.desktop {
		back += " --desktop"
	}
	if synced {
		c.commands([][2]string{
			{back + " --sync", "back into it; leaving brings its changes here"},
			{"spov stop " + name + " --sync", "bring its changes here and stop"},
			{"spov stop " + name, "discard its changes and stop"},
		})
		return
	}
	c.commands([][2]string{
		{back, "back into it"},
		{"spov stop " + name, "stop it"},
	})
}

// stopFailed says the stop failed and the sandbox still bills.
//
// @decision(DL-242) @decision(DL-029)
func (c *closing) stopFailed(name string, err error) {
	c.outcome("✗", roleBadMark, "Could not stop the sandbox, so it is still billing: "+printableLine(err.Error()))
	c.commands([][2]string{{"spov stop " + name, "try again"}})
}

// synced says where a sync-back landed.
//
// @decision(DL-243) @decision(DL-136)
func (c *closing) synced(res git.SyncResult, name string) {
	switch {
	case res.NoChanges:
		c.outcome("↓", roleOKMark, "Nothing to sync: the sandbox changed nothing")
		return
	case res.InPlace:
		c.outcome("↓", roleOKMark, "Synced to "+printableLine(res.Branch)+": "+syncCountsSummary(res.Commits, res.FilesChanged))
		c.changes(res)
		return
	}
	branch := printableLine(res.FallbackBranch)
	start := printableLine(res.Branch)
	head := "Synced to a new branch, " + branch
	if start != "" {
		head += ", not " + start
	}
	c.outcome("↓", roleWarnMark, head)
	if res.Reason != "" {
		c.detail(printableLine(res.Reason))
	}
	counts := []string{}
	if res.Commits > 0 {
		counts = append(counts, plural(res.Commits, "commit"))
	}
	if res.DirtyCommitted {
		counts = append(counts, plural(res.FilesChanged, "uncommitted file")+" committed as \"spov: uncommitted changes from "+printableLine(name)+"\"")
	}
	if len(counts) > 0 {
		c.detail(strings.Join(counts, ", plus "))
	}
	c.changes(res)
	base := start
	if base == "" {
		base = "HEAD"
	}
	rows := [][2]string{{"git log -p " + base + ".." + branch, "review it"}}
	if !res.Vetoed {
		rows = append(rows, [2]string{"git merge " + branch, "take it"})
	}
	c.commands(rows)
}

// changes is the commit range and the changed paths: on one line when
// they fit, else one per line, at most maxSyncPaths.
//
// @decision(DL-243) @decision(DL-136)
func (c *closing) changes(res git.SyncResult) {
	var parts []string
	if res.Commits > 0 && res.RangeFrom != "" && res.RangeTo != "" {
		parts = append(parts, printableLine(sevenSHA(res.RangeFrom))+".."+printableLine(sevenSHA(res.RangeTo)))
	}
	var paths []string
	for i, ch := range res.Changes {
		if i == maxSyncPaths {
			paths = append(paths, fmt.Sprintf("and %d more", len(res.Changes)-maxSyncPaths))
			break
		}
		paths = append(paths, fmt.Sprintf("%c %s", ch.Status, printableLine(ch.Path)))
	}
	if one := strings.Join(append(append([]string{}, parts...), paths...), "   "); len([]rune(one))+4 <= initWidth {
		if one != "" {
			c.detail(one)
		}
		return
	}
	for _, p := range append(parts, paths...) {
		c.detail(p)
	}
}

// sevenSHA is a commit as the closing block names it.
func sevenSHA(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

// syncFailed says a sync-back failed, cause first, and what is left.
//
// @decision(DL-243)
func (c *closing) syncFailed(repo, name string, err error) {
	c.outcome("✗", roleBadMark, "Could not sync "+repo+" back: "+syncCause(err))
	c.line(seg{"  The sandbox is still running, so nothing is lost:", roleText})
	rows := [][2]string{{"spov attach " + name + " --sync", "go back in; leaving again brings the changes here"}}
	if syncBound(err) {
		rows[0][1] = "make the changes smaller, then leave again"
	} else {
		rows = append(rows, [2]string{"spov stop " + name + " --sync", "try the sync-back again and stop"})
	}
	rows = append(rows, [2]string{"spov stop " + name, "discard the changes and stop"})
	c.commands(rows)
}

// syncBound says a sync-back failed at one of its bounds, which syncing
// again meets too.
//
// @decision(DL-243)
func syncBound(err error) bool {
	return client.StatusOf(err) == http.StatusRequestEntityTooLarge
}

// syncCause is a sync-back's failure in its own words, without the
// prefixes each layer adds.
//
// @decision(DL-243)
func syncCause(err error) string {
	var ce *client.Error
	text := err.Error()
	if errors.As(err, &ce) && ce.Detail != "" {
		text = ce.Detail
	}
	for _, p := range []string{"exporting sandbox state: ", "session: export sandbox repository state: ",
		"session: stream sandbox repository state: ", "spov-export: ", "git: "} {
		text = strings.ReplaceAll(text, p, "")
	}
	text = strings.Join(strings.Fields(text), " ")
	return printableLine(strings.TrimSuffix(text, "."))
}

// stoppedUnder says the session stopped while its TUI was open, and how
// to get its work back.
//
// @decision(DL-246) @decision(DL-217)
func (c *closing) stoppedUnder(name, what string, o finishOptions, resume *server.ResumeView) {
	text := printableLine(name) + " " + printableLine(what)
	elsewhere := strings.Contains(what, "starting again")
	if o.sync {
		c.outcome("!", roleWarnMark, text+"; its changes were not synced here")
		switch {
		case elsewhere:
			c.commands([][2]string{{"spov attach " + name + " --sync", "join it; leaving brings its changes here"}})
		case resume == nil:
		case o.noCheckout != nil:
			c.detail("from the session's checkout:")
			c.commands([][2]string{{"spov resume " + name, "leaving it there brings them back"}})
		default:
			c.commands([][2]string{{"spov resume " + name, "from this checkout; leaving it again brings them back"}})
		}
		return
	}
	c.outcome("!", roleWarnMark, text)
	switch {
	case elsewhere:
		c.commands([][2]string{{"spov attach " + name, "join it"}})
	case resume == nil:
	case resume.Mode == "snapshot":
		c.line(seg{"    Workspace kept: ", roleDim}, seg{"spov resume " + name, roleCode})
	default:
		c.line(seg{"    The conversation is kept; ", roleDim}, seg{"spov resume " + name, roleCode}, seg{" starts it on a fresh clone", roleDim})
	}
}

// finishOptions say how a session's end goes.
type finishOptions struct {
	// keep leaves it running (--keep); attach never stops it; web says
	// the browser was the client, desktop the desktop app.
	keep, attach, web, desktop bool
	// sync brings its work back to the checkout first.
	sync bool
	// noCheckout is why a synced resume cannot apply its work here, so
	// the session is left running for a sync from the checkout.
	noCheckout error
}

// finishSession ends what a TUI (or the browser) left: says whether the
// session stopped under it, syncs it back, stops it or leaves it
// running, and writes the closing block. A failure it reported is an
// ExitError with no text.
//
// @decision(DL-242) @decision(DL-246)
func (e *Env) finishSession(ctx context.Context, c *client.Client, cfg config.Config, sess *liveSession, o finishOptions) error {
	detached := context.WithoutCancel(ctx)
	what := sess.beat.finish(ctx)
	view := e.readSessionOnce(detached, c, sess.View)
	name := sess.Name()
	block := e.closingBlock()
	head := func(running bool) {
		block.summary(view, running)
		block.launchWarnings(e.launchWarnings)
	}

	if what != "" {
		detach(e, sess)
		head(false)
		block.stoppedUnder(name, what, o, view.Resume)
		if o.sync {
			return &ExitError{Code: 1}
		}
		return nil
	}
	if o.keep || (o.sync && o.noCheckout != nil) {
		head(true)
		if o.noCheckout != nil && !o.keep {
			block.outcome("!", roleWarnMark, "Not synced: "+printableLine(o.noCheckout.Error()))
		}
		block.stillRunning(name, o.sync, o)
		detach(e, sess)
		return nil
	}
	// The sync-back runs before the block, so its first line knows
	// whether the sandbox is left running.
	var landed git.SyncResult
	if o.sync {
		repo, _ := singleViewRepo(sess.View)
		res, err := e.syncSessionBack(ctx, c, cfg, sess.View)
		if err != nil {
			head(true)
			block.syncFailed(repo.Owner+"/"+repo.Name, name, err)
			detach(e, sess)
			return &ExitError{Code: 1}
		}
		landed = res
	}
	head(o.attach)
	if o.sync {
		block.synced(landed, name)
	}
	if o.attach {
		block.stillRunning(name, o.sync, o)
		detach(e, sess)
		return nil
	}
	detach(e, sess)
	if err := e.stopSession(detached, c, sess.View); err != nil {
		block.stopFailed(name, err)
		return &ExitError{Code: 1}
	}
	block.stopped(name, view.Ending)
	return nil
}

// readSessionOnce is the session as the server has it now, or as it was
// when it was joined when that read fails.
func (e *Env) readSessionOnce(ctx context.Context, c *client.Client, v server.SessionView) server.SessionView {
	ctx, cancel := context.WithTimeout(ctx, sessionReadTimeout)
	defer cancel()
	fresh, err := c.GetSession(ctx, v.ID)
	if err != nil && v.Name != "" {
		fresh, err = c.GetSession(ctx, v.Name)
	}
	if err != nil {
		return v
	}
	return fresh
}

// stopSession terminates the session's sandbox, bounded, with a progress
// line while it waits.
//
// @decision(DL-244) @decision(DL-029)
func (e *Env) stopSession(ctx context.Context, c *client.Client, v server.SessionView) error {
	p := e.progress()
	defer p.Close()
	p.Stage("Stopping the sandbox", "Stopping the sandbox...")
	stopCtx, cancel := context.WithTimeout(ctx, terminateTimeout)
	defer cancel()
	return e.deleteSession(stopCtx, c, v)
}

// launchWarning records one of the launch's warnings: counted in the
// launch view and shown when it closes, or printed at once without one,
// and repeated by the closing block.
//
// @decision(DL-245)
func (e *Env) launchWarning(msg string) {
	for _, prefix := range []string{"spov: warning: ", "spov: ", "note: "} {
		msg = strings.TrimPrefix(msg, prefix)
	}
	e.launchWarnings = append(e.launchWarnings, msg)
	line := e.exitStyle().render(seg{"!", roleWarnMark}, seg{" " + msg, roleText})
	if e.activeView != nil {
		e.activeView.Warn()
		e.warnings = append(e.warnings, line)
		return
	}
	_, _ = fmt.Fprintln(e.Err, line)
}

// pauseForWarnings gives the launch's warnings a moment on a terminal
// before OpenCode takes it over.
//
// @decision(DL-245)
func (e *Env) pauseForWarnings(ctx context.Context) {
	if len(e.launchWarnings) == 0 || !e.stderrIsTerminal() || e.WarningPause < 0 {
		return
	}
	d := e.WarningPause
	if d == 0 {
		d = warningPause
	}
	_, _ = fmt.Fprintln(e.Err, "Opening OpenCode…")
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
