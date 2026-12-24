package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/opencode"
	"github.com/jimutt/spov/internal/sandbox"
	"github.com/jimutt/spov/internal/selfupdate"
	"github.com/jimutt/spov/internal/version"
)

// firstUpdateRelease is the first release with `spov update`, and so
// the first that takes `update --finish`.
//
// @decision(DL-199)
const firstUpdateRelease = "0.11.0"

// firstUpdatesKeyRelease is the first release whose configuration knows
// `updates` (DL-198), which ships with `spov update`; an older binary
// refuses a user file that sets it.
//
// @decision(DL-199) @decision(DL-198)
const firstUpdatesKeyRelease = "0.11.0"

// binaryCheckTimeout bounds the run of a fetched binary's `version`.
const binaryCheckTimeout = 30 * time.Second

// What an update did with the local server, in its JSON view.
const (
	localServerStopped    = "stopped"
	localServerKept       = "kept"
	localServerNotRunning = "not_running"
)

// UpdateView is what `spov update --json` prints: the versions, whether
// the binary was replaced, the new binary's own finishing view as it
// printed it, and what became of the local server.
//
// @decision(DL-199) @decision(DL-023)
type UpdateView struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Replaced bool   `json:"replaced"`
	Note     string `json:"note,omitempty"`
	// Finish is `update --finish --json`'s view, from the binary that
	// is now installed; absent when it was not run.
	Finish      json.RawMessage `json:"finish,omitempty"`
	LocalServer string          `json:"local_server,omitempty"`
}

// FinishView is what `spov update --finish --json` prints. Its fields
// may grow; an older binary embeds it whole.
//
// @decision(DL-200)
type FinishView struct {
	OK     bool        `json:"ok"`
	Client FinishStep  `json:"client"`
	Image  *FinishStep `json:"image,omitempty"`
	// Plugin is absent when the desktop plugin is not installed.
	//
	// @decision(DL-285)
	Plugin *FinishStep `json:"desktop_plugin,omitempty"`
}

// FinishStep is one of the finishing steps: what it found or did.
type FinishStep struct {
	// State is present, installed or failed for the client, and
	// published, missing or unknown for the image.
	State  string `json:"state"`
	Detail string `json:"detail"`
}

type updateOptions struct {
	version, from       string
	yes, asJSON, finish bool
	finishClient        bool
}

// newUpdateCmd is `spov update`.
//
// @decision(DL-199) @decision(DL-023)
func newUpdateCmd(env *Env) *cobra.Command {
	var o updateOptions
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Replace this binary with the latest release, verified",
		Long: "Downloads the latest release (or --version), verifies its signature and checksum, and replaces this binary. " +
			"It then installs the OpenCode client the new release pins, and says whether the sandbox image needs building. " +
			"A spov installed with Homebrew is updated with `brew upgrade --cask spov` instead.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// @decision(DL-258)
			if o.finishClient {
				return runFinishClient(cmd.Context(), env)
			}
			if o.finish {
				if o.version != "" {
					return errors.New("--finish takes no --version")
				}
				return runUpdateFinish(cmd.Context(), env, o)
			}
			return runUpdate(cmd.Context(), env, o)
		},
	}
	cmd.Flags().StringVar(&o.version, "version", "", "install this release instead of the latest (a lower one is a downgrade)")
	cmd.Flags().BoolVar(&o.yes, "yes", false, "answer yes to a downgrade and to a local server with live sessions")
	jsonFlag(cmd, &o.asJSON)
	// The handoff from the binary being replaced; its arguments never
	// change meaning.
	//
	// @decision(DL-200)
	cmd.Flags().BoolVar(&o.finish, "finish", false, "finish an update in the binary just installed")
	// Unread so far: a later release may finish differently by where it
	// came from, and an older binary always passes it.
	cmd.Flags().StringVar(&o.from, "from", "", "the version an update replaced")
	// @decision(DL-258)
	cmd.Flags().BoolVar(&o.finishClient, "finish-client", false, "install the pinned OpenCode client only")
	_ = cmd.Flags().MarkHidden("finish-client")
	_ = cmd.Flags().MarkHidden("finish")
	_ = cmd.Flags().MarkHidden("from")
	return cmd
}

func (e *Env) buildVersion() string {
	if e.BuildVersion != "" {
		return e.BuildVersion
	}
	return version.Get().Version
}

func (e *Env) executable() (string, error) {
	if e.Executable != nil {
		return e.Executable()
	}
	return selfupdate.Installed()
}

func (e *Env) releases() selfupdate.Releases {
	return selfupdate.Releases{Base: e.ReleasesURL}
}

// releaseVerifier is Sigstore's, with its trust root cached under the
// cache directory.
func (e *Env) releaseVerifier() (selfupdate.Verifier, error) {
	if e.ReleaseVerifier != nil {
		return e.ReleaseVerifier, nil
	}
	dir := e.Environ.Getenv("XDG_CACHE_HOME")
	if dir == "" {
		if home := e.homeDir(); home != "" {
			dir = filepath.Join(home, ".cache")
		}
	}
	if !filepath.IsAbs(dir) {
		return nil, errors.New("no cache directory for Sigstore's trust root: set HOME or XDG_CACHE_HOME")
	}
	return selfupdate.Sigstore{CacheDir: filepath.Join(dir, "spov", "sigstore"), UserAgent: "spov/" + version.Get().Version}, nil
}

func (e *Env) say(asJSON bool, format string, args ...any) {
	w := e.Out
	if asJSON {
		w = e.Err
	}
	_, _ = fmt.Fprintf(w, format+"\n", args...)
}

// updateRefusal names why this spov cannot update itself, and what does.
//
// @decision(DL-199)
func updateRefusal(exe, current string) error {
	switch {
	case selfupdate.FromHomebrew(exe):
		return errors.New("this spov was installed with Homebrew; update it with `brew upgrade --cask spov`")
	case current == "dev":
		return errors.New("this spov was built from source; update it with `go install github.com/jimutt/spov/cmd/spov@latest`, " +
			"or install a release with install.sh (https://github.com/jimutt/spov#get-started)")
	case !selfupdate.IsRelease(current):
		return fmt.Errorf("this spov (%s) is not a release build; install a release with install.sh (https://github.com/jimutt/spov#get-started)", current)
	}
	return nil
}

// runUpdate fetches, verifies and swaps in a release, then hands over to
// the new binary.
//
// @decision(DL-199)
func runUpdate(ctx context.Context, env *Env, o updateOptions) error {
	current := env.buildVersion()
	exe, err := env.executable()
	if err != nil {
		return fmt.Errorf("finding this spov's binary: %w", err)
	}
	if err := updateRefusal(exe, current); err != nil {
		return err
	}
	target := strings.TrimPrefix(o.version, "v")
	if o.version != "" && !selfupdate.ValidVersion(target) {
		return fmt.Errorf("--version %q is not of the form N.N.N or N.N.N-prerelease", o.version)
	}
	verifier, err := env.releaseVerifier()
	if err != nil {
		return err
	}
	work, err := selfupdate.WorkDir(exe, env.now())
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(work) }()

	view := UpdateView{From: current}
	if target == "" {
		latest, err := env.releases().Latest(ctx)
		if err != nil {
			return err
		}
		target = latest
		if selfupdate.Compare(latest, current) < 0 {
			view.To, view.Note = current, fmt.Sprintf("spov %s is newer than the latest release, %s", current, latest)
			return env.printUpdate(o.asJSON, view, nil)
		}
	}
	view.To = target
	if target == current {
		env.say(o.asJSON, "spov %s is the version installed; finishing its setup", current)
		finish, err := env.finishInProcess(ctx, current, o.asJSON)
		view.Finish = finish
		if perr := env.printUpdate(o.asJSON, view, err); perr != nil {
			return perr
		}
		return err
	}
	if selfupdate.Compare(target, current) < 0 {
		if err := env.confirmDowngrade(current, target, o); err != nil {
			return err
		}
	}

	env.say(o.asJSON, "downloading spov %s", target)
	bin, err := selfupdate.Fetch{Releases: env.releases(), Verifier: verifier, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH}.Binary(ctx, target, work)
	if err != nil {
		return err
	}
	if err := checkFetchedBinary(ctx, bin, target); err != nil {
		return err
	}
	local, err := env.settleForUpdate(ctx, o)
	if err != nil {
		return err
	}
	if err := selfupdate.Swap(bin, exe); err != nil {
		return err
	}
	view.Replaced, view.LocalServer = true, local
	env.say(o.asJSON, "updated %s from %s to %s", exe, current, target)

	var finishErr error
	if selfupdate.Compare(target, firstUpdateRelease) < 0 {
		view.Note = fmt.Sprintf("spov %s has no `spov update`; run `spov init` to check the OpenCode client and the sandbox image it needs", target)
	} else {
		view.Finish, finishErr = env.runFinish(ctx, exe, current, o.asJSON)
	}
	if err := env.printUpdate(o.asJSON, view, finishErr); err != nil {
		return err
	}
	return finishErr
}

// confirmDowngrade says loudly what a downgrade gives up, and asks, or
// needs --yes.
//
// @decision(DL-199)
func (e *Env) confirmDowngrade(current, target string, o updateOptions) error {
	var b strings.Builder
	fmt.Fprintf(&b, "warning: %s is older than the installed spov, %s; this is a downgrade.\n", target, current)
	if selfupdate.Compare(target, firstUpdateRelease) < 0 {
		fmt.Fprintf(&b, "warning: spov %s has no `spov update`; coming back to a newer release means running install.sh again.\n", target)
		if selfupdate.Compare(target, firstUpdatesKeyRelease) < 0 && e.userFileSets("updates") {
			fmt.Fprintf(&b, "warning: your user file sets updates, which spov %s does not know: it refuses the file until you remove that key.\n", target)
		}
	}
	_, _ = fmt.Fprint(e.Err, b.String())
	if o.yes {
		return nil
	}
	ok, err := e.confirm(fmt.Sprintf("Install spov %s? [y/N] ", target))
	if err != nil {
		return fmt.Errorf("a downgrade needs --yes when there is no terminal to ask on; nothing was changed")
	}
	if !ok {
		return errors.New("nothing was changed")
	}
	return nil
}

// userFileSets reports whether the user's config file names a top-level
// key. It reads the file as text, since a key this build does not know
// would fail a load.
func (e *Env) userFileSets(key string) bool {
	path, err := config.UserConfigPath(e.Environ)
	if err != nil {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), key+":") {
			return true
		}
	}
	return false
}

// checkFetchedBinary runs the verified binary's `version`, which must
// name the version asked for.
//
// @decision(DL-199)
func checkFetchedBinary(ctx context.Context, bin, want string) error {
	ctx, cancel := context.WithTimeout(ctx, binaryCheckTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "version")
	cmd.Env = append(os.Environ(), "SPOV_UPDATES_CHECK=false")
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("the downloaded spov %s does not run here, so nothing was installed: %w", want, err)
	}
	first, _, _ := strings.Cut(string(out), "\n")
	if fields := strings.Fields(first); len(fields) < 2 || fields[0] != "spov" || fields[1] != want {
		return fmt.Errorf("the downloaded binary says it is %q, not spov %s, so nothing was installed", printableLine(first), want)
	}
	return nil
}

// runFinish runs the installed binary's `update --finish`. With --json
// its view is read back (bounded) to be embedded; otherwise it prints
// its own lines.
//
// @decision(DL-199) @decision(DL-200)
func (e *Env) runFinish(ctx context.Context, exe, from string, asJSON bool) (json.RawMessage, error) {
	args := []string{"update", "--finish", "--from", from}
	if e.ServerURL != "" {
		args = append(args, "--server", e.ServerURL)
	}
	if asJSON {
		args = append(args, "--json")
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = append(os.Environ(), "SPOV_UPDATES_CHECK=false")
	cmd.Stderr = e.Err
	var out bytes.Buffer
	if asJSON {
		cmd.Stdout = &limitedWriter{w: &out, n: 1 << 20}
	} else {
		cmd.Stdout = e.Out
	}
	err := cmd.Run()
	var raw json.RawMessage
	if asJSON && json.Valid(out.Bytes()) {
		raw = json.RawMessage(bytes.TrimSpace(out.Bytes()))
	}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit) && exit.ExitCode() > 0:
		return raw, &ExitError{Code: exit.ExitCode()}
	case errors.As(err, &exit):
		return raw, &ExitError{Code: 1, Err: fmt.Errorf("the new binary stopped before it finished the update (%w); run `spov update` again to finish", err)}
	}
	if err != nil {
		return raw, fmt.Errorf("running the new binary to finish the update: %w; run `spov update` again to finish", err)
	}
	return raw, nil
}

// finishInProcess runs the finishing steps in this binary, for an update
// to the version already installed.
func (e *Env) finishInProcess(ctx context.Context, from string, asJSON bool) (json.RawMessage, error) {
	if !asJSON {
		return nil, runUpdateFinish(ctx, e, updateOptions{from: from})
	}
	var buf bytes.Buffer
	out := e.Out
	e.Out = &buf
	err := runUpdateFinish(ctx, e, updateOptions{from: from, asJSON: true})
	e.Out = out
	return json.RawMessage(bytes.TrimSpace(buf.Bytes())), err
}

type limitedWriter struct {
	w io.Writer
	n int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if len(p) > l.n {
		return 0, errors.New("the new binary printed more than an update's view")
	}
	l.n -= len(p)
	return l.w.Write(p)
}

// printUpdate prints the update's last lines, or its JSON view.
func (e *Env) printUpdate(asJSON bool, view UpdateView, finishErr error) error {
	if asJSON {
		return writeJSON(e.Out, view)
	}
	if view.Note != "" {
		e.say(false, "%s", view.Note)
	}
	switch view.LocalServer {
	case localServerStopped:
		e.say(false, "stopped the idle local spov server; the next command starts one of the new build")
	case localServerKept:
		e.say(false, "the local spov server keeps running for its sessions; the next command restarts it on the new build")
	case localServerNotRunning:
		e.say(false, "no local spov server of this build was running")
	}
	if finishErr != nil {
		_, _ = fmt.Fprintln(e.Err, "spov: the update is not finished; run `spov update` again to finish it")
	}
	return nil
}

// settleForUpdate deals with this build's local server before the swap:
// an idle one is stopped, and one with live sessions is kept only once
// the user agrees.
//
// @decision(DL-201) @decision(DL-002)
func (e *Env) settleForUpdate(ctx context.Context, o updateOptions) (string, error) {
	if hosted, err := e.hostedServer(); err == nil && hosted {
		return "", nil
	}
	srv, ok := e.ownLocalServer(ctx, 10)
	if !ok {
		return localServerNotRunning, nil
	}
	if srv.idle() {
		e.stopProcess(srv.state.PID)
		return localServerStopped, nil
	}
	what := "The local spov server is running, and its sessions could not be read."
	if srv.listed {
		names := make([]string, len(srv.sessions))
		for i, n := range srv.sessions {
			names[i] = printableLine(n)
		}
		what = "The local spov server is running live sessions: " + strings.Join(names, ", ")
		if more := srv.total - len(srv.sessions); more > 0 {
			what += fmt.Sprintf(" and %d more", more)
		}
		what += "."
	}
	_, _ = fmt.Fprintf(e.Err, "%s\n"+
		"After the update the next spov command restarts it on the new build; the sessions carry on in their sandboxes.\n", what)
	if o.yes {
		return localServerKept, nil
	}
	ok, err := e.confirm("Update now? [y/N] ")
	if err != nil {
		return "", errors.New("the local server has live sessions and there is no terminal to ask on; run again with --yes to update anyway. Nothing was changed")
	}
	if !ok {
		return "", errors.New("nothing was changed")
	}
	return localServerKept, nil
}

// finishPin is the OpenCode version the client must match: a hosted
// server's own pin when it answers, else the configuration's.
//
// @decision(DL-200) @decision(DL-035)
func (e *Env) finishPin(ctx context.Context, cfg config.Config, hosted bool) string {
	pin := cfg.OpenCode.Version
	if hosted {
		if c, ok := e.existingClient(ctx); ok {
			if p, err := c.OpenCodePin(ctx); err == nil && selfupdate.ValidVersion(p.OpenCode) {
				pin = p.OpenCode
			}
		}
	}
	return pin
}

// runFinishClient installs the pinned OpenCode client and nothing else,
// for init's fix line and for a person who needs the client without a
// new release.
//
// @decision(DL-258)
func runFinishClient(ctx context.Context, env *Env) error {
	env.ServerConfig, env.cachedConfig = true, nil
	res, err := env.config()
	if err != nil {
		return err
	}
	hosted, err := env.hostedServer()
	if err != nil {
		return err
	}
	step := env.finishClient(ctx, env.finishPin(ctx, res.Config, hosted))
	if step.State == "failed" {
		return errors.New(step.Detail)
	}
	_, err = fmt.Fprintln(env.Err, upperFirst(step.Detail)+".")
	return err
}

// runUpdateFinish is the new binary's half of an update: the OpenCode
// client its pin needs and the sandbox image's state. It reads the
// configuration as the local server does, never a project file.
//
// @decision(DL-200)
func runUpdateFinish(ctx context.Context, env *Env, o updateOptions) error {
	env.ServerConfig, env.cachedConfig = true, nil
	res, err := env.config()
	if err != nil {
		return err
	}
	hosted, err := env.hostedServer()
	if err != nil {
		return err
	}
	pin := env.finishPin(ctx, res.Config, hosted)
	view := FinishView{Client: env.finishClient(ctx, pin)}
	view.Plugin = env.finishPlugin()
	view.OK = view.Client.State != "failed" && (view.Plugin == nil || view.Plugin.State != "failed")
	if !hosted {
		step := env.finishImage(ctx, res.Config)
		view.Image = &step
	}
	if o.asJSON {
		if err := writeJSON(env.Out, view); err != nil {
			return err
		}
	} else {
		env.say(false, "%s", printableLine(view.Client.Detail))
		if view.Image != nil {
			env.say(false, "%s", printableLine(view.Image.Detail))
		}
		if view.Plugin != nil {
			env.say(false, "%s", printableLine(view.Plugin.Detail))
		}
	}
	if !view.OK {
		return &ExitError{Code: 1}
	}
	return nil
}

// finishClient installs the OpenCode client at pin where the locator
// looks first, unless the locator already finds that version.
//
// @decision(DL-200) @decision(DL-035)
func (e *Env) finishClient(ctx context.Context, pin string) FinishStep {
	if !selfupdate.ValidVersion(pin) {
		return FinishStep{State: "failed", Detail: fmt.Sprintf("the OpenCode pin %q is not a version, so no client was installed", pin)}
	}
	if found, err := e.locateBinary(ctx, pin); err == nil && found.Drift == opencode.Exact {
		return FinishStep{State: "present", Detail: fmt.Sprintf("OpenCode %s is installed at %s", pin, found.Path)}
	}
	target, ok := selfupdate.OpenCodeTarget(runtime.GOOS, runtime.GOARCH)
	if !ok {
		return FinishStep{State: "failed", Detail: fmt.Sprintf("OpenCode has no build for %s/%s that spov installs", runtime.GOOS, runtime.GOARCH)}
	}
	if !filepath.IsAbs(e.dataDir()) {
		return FinishStep{State: "failed", Detail: "no data directory to install OpenCode in: set HOME or XDG_DATA_HOME"}
	}
	scope, binary, integrity := sandbox.OpenCodeRelease(pin, target)
	dest := opencode.Locator{DataDir: e.dataDir()}.ManagedPath(pin)
	published, err := selfupdate.OpenCodeInstaller{Registry: e.NPMRegistry}.Install(ctx,
		selfupdate.OpenCodePackage{Version: pin, Target: target, Scope: scope, Binary: binary, Integrity: integrity}, dest)
	if err != nil {
		return FinishStep{State: "failed", Detail: fmt.Sprintf("OpenCode %s was not installed: %v", pin, err)}
	}
	detail := fmt.Sprintf("installed OpenCode %s at %s", pin, dest)
	if published {
		detail += fmt.Sprintf(" (spov records no integrity for %s, so npm's own was checked)", pin)
	}
	return FinishStep{State: "installed", Detail: detail}
}

// finishImage says whether the sandbox image the local server boots is
// published. Neither answer fails the update: init builds it.
//
// @decision(DL-200) @decision(DL-123)
func (e *Env) finishImage(ctx context.Context, cfg config.Config) FinishStep {
	name := imageName(cfg)
	provider, err := e.provider(ctx)
	if err != nil {
		return FinishStep{State: "unknown", Detail: fmt.Sprintf("could not ask Modal about the sandbox image %s (%v); `spov init` sets Modal up and builds it", name, err)}
	}
	builder, ok := provider.(sandbox.ImageBuilder)
	if !ok {
		return FinishStep{State: "unknown", Detail: "this sandbox provider cannot say whether the image is built; `spov init` checks it"}
	}
	published, err := builder.HasImage(ctx, name)
	switch {
	case err != nil:
		return FinishStep{State: "unknown", Detail: fmt.Sprintf("could not ask Modal about the sandbox image %s (%v); `spov init` checks it", name, err)}
	case !published:
		return FinishStep{State: "missing", Detail: fmt.Sprintf("the sandbox image %s is not built yet; run `spov init` to build it", name)}
	}
	return FinishStep{State: "published", Detail: fmt.Sprintf("the sandbox image %s is published", name)}
}
