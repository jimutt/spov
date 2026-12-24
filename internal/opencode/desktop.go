package opencode

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// DesktopBinaryName is what the desktop app's executable is called on
// PATH where it does not share the CLI's name.
const DesktopBinaryName = "opencode-desktop"

// desktopIdentity leads the desktop app's --version output,
// "opencode-rune 2.6.7 (stable)"; the CLI's is led by BinaryName.
//
// @decision(DL-270)
const desktopIdentity = "opencode-rune"

// desktopVersionTimeout bounds asking a candidate what it is.
//
// @decision(DL-270)
const desktopVersionTimeout = 5 * time.Second

// ErrDesktopNotFound reports that no desktop app is installed.
var ErrDesktopNotFound = errors.New("opencode: no OpenCode desktop app found")

// parseDesktopVersion reads the desktop app's --version output. ok is
// false for any other program's; the version may be empty.
//
// @decision(DL-270)
func parseDesktopVersion(out string) (version string, ok bool) {
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != desktopIdentity {
			continue
		}
		if len(fields) > 1 {
			version = strings.TrimPrefix(fields[1], "v")
		}
		return version, true
	}
	return "", false
}

// DesktopLocator finds the installed OpenCode desktop app.
//
// @decision(DL-270)
type DesktopLocator struct {
	// Configured is the user's desktop.path; empty searches.
	Configured string
	HomeDir    string
	// GOOS is the platform whose usual places are searched; empty means
	// the running one.
	GOOS string
	// LookPath finds a binary on PATH; defaults to exec.LookPath.
	LookPath func(string) (string, error)
	// VersionOutput is what a binary prints for --version; defaults to
	// running it.
	VersionOutput func(ctx context.Context, path string) (string, error)
}

// Locate finds the app and grades its version against want. A configured
// path that is not the app is an error, never skipped.
//
// @decision(DL-270)
func (l DesktopLocator) Locate(ctx context.Context, want string) (Located, error) {
	if l.Configured != "" {
		path := l.Configured
		if rest, ok := strings.CutPrefix(path, "~/"); ok && l.HomeDir != "" {
			path = filepath.Join(l.HomeDir, rest)
		}
		found, err := l.identify(ctx, path, want)
		if err != nil {
			return Located{}, fmt.Errorf("opencode: desktop.path: %w", err)
		}
		return found, nil
	}
	for _, path := range l.candidates() {
		if found, err := l.identify(ctx, path, want); err == nil {
			return found, nil
		}
	}
	return Located{}, ErrDesktopNotFound
}

// candidates are the places to look, in order.
//
// @decision(DL-270) @decision(DL-286)
func (l DesktopLocator) candidates() []string {
	var out []string
	lookPath := l.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if p, err := lookPath(DesktopBinaryName); err == nil {
		out = append(out, p)
	}
	goos := l.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	const bundled = "Applications/OpenCode.app/Contents/MacOS/OpenCode"
	switch goos {
	case "darwin":
		out = append(out, "/"+bundled)
		if l.HomeDir != "" {
			out = append(out, filepath.Join(l.HomeDir, bundled))
		}
	case "linux":
		out = append(out, "/usr/bin/"+BinaryName)
	}
	return out
}

// identify asks a program what it is.
func (l DesktopLocator) identify(ctx context.Context, path, want string) (Located, error) {
	output := l.VersionOutput
	if output == nil {
		output = versionOutput
	}
	ctx, cancel := context.WithTimeout(ctx, desktopVersionTimeout)
	defer cancel()
	out, err := output(ctx, path)
	if err != nil {
		return Located{}, err
	}
	version, ok := parseDesktopVersion(out)
	if !ok {
		return Located{}, fmt.Errorf("%s is not the OpenCode desktop app", path)
	}
	return Located{Path: path, Version: version, Drift: CompareVersions(version, want)}, nil
}

// versionOutput runs a binary with --version.
func versionOutput(ctx context.Context, path string) (string, error) {
	cmd := exec.CommandContext(ctx, path, "--version")
	// A child that kept the output open would outlive the timeout.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("run %s --version: %w", path, err)
	}
	return string(out), nil
}

// Desktop describes a desktop app process opened on one session.
//
// @decision(DL-268)
type Desktop struct {
	// BinaryPath is the app to run.
	BinaryPath string
	// ServerURL is the loopback proxy fronting the sandbox,
	// http://127.0.0.1:<port>. The app is given it as remoteAddress
	// writes it.
	ServerURL string
	// Session is the conversation to open. Never empty: without one the
	// app opens a project on this computer.
	//
	// @decision(DL-269)
	Session string
	// ProfileDir is the root of every folder the app writes.
	//
	// @decision(DL-271)
	ProfileDir string
	// LogPath takes the app's output, replaced at each launch.
	LogPath string
	// Environ is the base environment; defaults to the process's own.
	Environ []string
	// CloseGrace is how long the app has to close when asked; zero means
	// DesktopCloseGrace.
	CloseGrace time.Duration
	// Closing, when set, is called as an interrupt starts to close the
	// app.
	Closing func()
}

// DesktopCloseGrace is how long the app has to close before it is
// killed.
//
// @decision(DL-268)
const DesktopCloseGrace = 5 * time.Second

// DesktopExit is how a desktop app process ended.
//
// @decision(DL-268)
type DesktopExit struct {
	Code int
	// Ran is how long the process lived.
	Ran time.Duration
	// Interrupted says the context ended first and the app was closed.
	Interrupted bool
	// LastLine is the last line the app wrote.
	LastLine string
}

// Command builds the app's invocation, in a session of its own so the
// terminal's Ctrl-C and hangup reach spov alone.
//
// @decision(DL-268) @decision(DL-271)
func (d Desktop) Command() (*exec.Cmd, error) {
	switch {
	case d.BinaryPath == "":
		return nil, errors.New("opencode: no desktop app to run")
	case d.ServerURL == "":
		return nil, errors.New("opencode: no server URL to connect to")
	case d.Session == "":
		return nil, errors.New("opencode: no conversation for the desktop app to open")
	case d.ProfileDir == "":
		return nil, errors.New("opencode: no profile for the desktop app")
	}
	server, err := remoteAddress(d.ServerURL)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(d.BinaryPath, "--server", server, "--session", d.Session)
	base := d.Environ
	if base == nil {
		base = os.Environ()
	}
	direct := []string{remoteHost}
	for _, kv := range scrubEnv(base) {
		name, value, _ := strings.Cut(kv, "=")
		switch {
		case strings.HasPrefix(name, "RUNE_"), name == "OPENCODE_SERVER_URL":
			continue
		case strings.EqualFold(name, "NO_PROXY"):
			if value != "" {
				direct = append(direct, value)
			}
			continue
		}
		cmd.Env = append(cmd.Env, kv)
	}
	// Without this the app sends the session through the user's web proxy.
	noProxy := strings.Join(direct, ",")
	cmd.Env = append(cmd.Env, "NO_PROXY="+noProxy, "no_proxy="+noProxy, "RUNE_DIRS_ROOT="+d.ProfileDir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd, nil
}

// remoteHost is 127.0.0.1 as the desktop app is given it. The brackets
// are also how its NO_PROXY names it.
//
// @decision(DL-277)
const remoteHost = "[::ffff:127.0.0.1]"

// remoteAddress writes the proxy's address so that the app takes the
// server for another computer's: 127.0.0.1 mapped into IPv6. Any other
// address is refused, since the app would let the sandbox's agent use
// this computer's network through one it takes for local.
//
// @decision(DL-277)
func remoteAddress(proxy string) (string, error) {
	u, err := url.Parse(proxy)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" {
		return "", errors.New("opencode: the desktop app can only be given spov's own proxy on 127.0.0.1")
	}
	return "http://" + remoteHost + ":" + u.Port(), nil
}

// Run opens the app and waits until it closes. When ctx ends first the
// app is asked to close, then killed with whatever it started.
//
// @decision(DL-268)
func (d Desktop) Run(ctx context.Context) (DesktopExit, error) {
	cmd, err := d.Command()
	if err != nil {
		return DesktopExit{}, err
	}
	// A file and not a pipe, so waiting never depends on what the app's
	// own children keep open.
	log, err := os.OpenFile(d.LogPath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return DesktopExit{}, fmt.Errorf("opencode: the desktop app's log: %w", err)
	}
	defer func() { _ = log.Close() }()
	cmd.Stdout, cmd.Stderr = log, log

	started := time.Now()
	if err := cmd.Start(); err != nil {
		return DesktopExit{}, fmt.Errorf("opencode: start the desktop app: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	var exit DesktopExit
	var waitErr error
	select {
	case waitErr = <-done:
	case <-ctx.Done():
		exit.Interrupted = true
		if d.Closing != nil {
			d.Closing()
		}
		waitErr = d.close(cmd, done)
	}
	exit.Ran = time.Since(started)
	exit.LastLine = lastLine(log)
	var status *exec.ExitError
	switch {
	case errors.As(waitErr, &status):
		exit.Code = status.ExitCode()
	case waitErr != nil:
		return exit, fmt.Errorf("opencode: run the desktop app: %w", waitErr)
	}
	return exit, nil
}

// close ends the app: SIGTERM to it, then SIGKILL to what is left of its
// process group.
//
// @decision(DL-268)
func (d Desktop) close(cmd *exec.Cmd, done <-chan error) error {
	grace := d.CloseGrace
	if grace == 0 {
		grace = DesktopCloseGrace
	}
	kill := func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-done:
		kill()
		return err
	case <-time.After(grace):
	}
	kill()
	return <-done
}

// lastLine is the last line with words in it at the end of a log.
func lastLine(f *os.File) string {
	const tail = 4096
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	buf := make([]byte, min(info.Size(), tail))
	if _, err := f.ReadAt(buf, info.Size()-int64(len(buf))); err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(strings.ToValidUTF8(string(buf), "")), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
