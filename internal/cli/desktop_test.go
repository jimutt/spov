package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/git"
	"github.com/jimutt/spov/internal/opencode"
	"github.com/jimutt/spov/internal/server/client"
	"github.com/jimutt/spov/internal/session"
)

// desktopFixture wires a --desktop run whose app is recorded, not real.
type desktopFixture struct {
	*apiFixture
	runs   []opencode.Desktop
	exit   opencode.DesktopExit
	runErr error
	// opens counts asks for a conversation; oldServer has no such route.
	opens     int
	oldServer bool
	located   opencode.Located
	runHook   func()
}

func newDesktopFixture(t *testing.T) *desktopFixture {
	f := &desktopFixture{
		apiFixture: newAPIFixture(t),
		exit:       opencode.DesktopExit{Ran: time.Hour},
		located:    opencode.Located{Path: "/app/opencode-desktop", Version: "2.6.7", Drift: opencode.PatchDrift},
	}
	vars := f.env.Environ.(config.MapEnv).Vars
	vars["DISPLAY"] = ":0"
	vars["XDG_DATA_HOME"] = t.TempDir()
	f.env.LocateDesktop = func(context.Context, string) (opencode.Located, error) { return f.located, nil }
	f.env.RunDesktop = func(_ context.Context, d opencode.Desktop) (opencode.DesktopExit, error) {
		f.runs = append(f.runs, d)
		if f.runHook != nil {
			f.runHook()
		}
		return f.exit, f.runErr
	}
	// The sandbox is a fake with nothing behind its address, so the
	// conversation's route answers here.
	inner, host := f.http.Config.Handler, f.http.Listener.Addr().String()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/conversation") {
			r.Host = host
			inner.ServeHTTP(w, r)
			return
		}
		if f.oldServer {
			http.NotFound(w, r)
			return
		}
		f.opens++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"ses_opened"}`))
	}))
	t.Cleanup(front.Close)
	f.env.Client = client.New(front.URL, f.token)
	return f
}

// Closing the app ends the session, as quitting the TUI does.
//
// @decision(DL-268) @decision(DL-269)
func TestFlyDesktopOpensTheAppAndTerminates(t *testing.T) {
	f := newDesktopFixture(t)
	_, stderr, err := runWith(t, f.env, "fly", "--desktop")
	if err != nil {
		t.Fatalf("fly --desktop: %v\n%s", err, stderr)
	}
	if len(f.runs) != 1 || f.tuiRuns != 0 {
		t.Fatalf("the app ran %d times and the TUI %d", len(f.runs), f.tuiRuns)
	}
	run := f.runs[0]
	if !strings.HasPrefix(run.ServerURL, "http://127.0.0.1:") || run.Session != "ses_opened" || run.BinaryPath != "/app/opencode-desktop" {
		t.Errorf("the app was opened with %+v", run)
	}
	if f.opens != 1 {
		t.Errorf("the conversation was asked for %d times", f.opens)
	}
	if f.provider.Running() != 0 || !strings.Contains(stderr, "Stopped.") {
		t.Errorf("the sandbox must be stopped:\n%s", stderr)
	}
	if pw := f.launchedPassword(); strings.Contains(stderr, pw) {
		t.Error("the password was printed")
	}
}

func TestFlyDesktopWithKeepSaysTheWayBack(t *testing.T) {
	f := newDesktopFixture(t)
	_, stderr, err := runWith(t, f.env, "fly", "--desktop", "--keep", "--name", "w")
	if err != nil {
		t.Fatal(err)
	}
	if f.provider.Running() != 1 || !strings.Contains(stderr, "spov attach w --desktop") {
		t.Errorf("the sandbox must stay with a hint:\n%s", stderr)
	}
}

// An app that ended at once failed or handed over to another copy, and
// ending the session would discard its sandbox.
//
// @decision(DL-268)
func TestAnAppThatClosesAtOnceLeavesTheSessionRunning(t *testing.T) {
	for name, tt := range map[string]struct {
		exit    opencode.DesktopExit
		err     error
		running int
		says    string
	}{
		"at once":              {exit: opencode.DesktopExit{Ran: 2 * time.Second, Code: 1, LastLine: "no \x1b[31mGPU"}, running: 1, says: "closed after 2s"},
		"not started":          {err: errors.New("exec format error"), running: 1, says: "exec format error"},
		"interrupted at once":  {exit: opencode.DesktopExit{Ran: time.Second, Interrupted: true}, running: 0, says: "Stopped."},
		"later, with an error": {exit: opencode.DesktopExit{Ran: time.Hour, Code: 101}, running: 0, says: "exit code 101"},
		"later":                {exit: opencode.DesktopExit{Ran: desktopStartGrace}, running: 0, says: "Stopped."},
	} {
		t.Run(name, func(t *testing.T) {
			f := newDesktopFixture(t)
			f.exit, f.runErr = tt.exit, tt.err
			_, stderr, err := runWith(t, f.env, "fly", "--desktop")
			said := stderr
			if err != nil {
				said += err.Error()
			}
			if (err != nil) != (tt.running == 1) || f.provider.Running() != tt.running {
				t.Errorf("err = %v with %d sandboxes running, want %d", err, f.provider.Running(), tt.running)
			}
			if !strings.Contains(said, tt.says) || strings.Contains(said, "\x1b[31m") {
				t.Errorf("said %q, want %q", said, tt.says)
			}
			if tt.running == 1 && !strings.Contains(stderr, "spov stop ") {
				t.Errorf("no way to stop it:\n%s", stderr)
			}
		})
	}
}

// @decision(DL-269)
func TestDesktopAgainstAnOlderServerSaysSo(t *testing.T) {
	f := newDesktopFixture(t)
	f.oldServer = true
	_, _, err := runWith(t, f.env, "fly", "--desktop")
	if err == nil || !strings.Contains(err.Error(), "too old for --desktop") {
		t.Errorf("err = %v", err)
	}
	if len(f.runs) != 0 || f.provider.Running() != 1 {
		t.Errorf("the app ran %d times with %d sandboxes left", len(f.runs), f.provider.Running())
	}
}

func TestAttachDesktopLeavesTheSandbox(t *testing.T) {
	f := newDesktopFixture(t)
	f.seedSession("s", time.Minute)
	_, stderr, err := runWith(t, f.env, "attach", "s", "--desktop")
	if err != nil {
		t.Fatalf("attach --desktop: %v\n%s", err, stderr)
	}
	if len(f.runs) != 1 || f.runs[0].Session != "ses_opened" || f.provider.Running() != 1 {
		t.Errorf("runs = %+v with %d sandboxes", f.runs, f.provider.Running())
	}
}

// @decision(DL-268) @decision(DL-270)
func TestDesktopIsRefusedBeforeAnythingIsLaunched(t *testing.T) {
	missing := func(context.Context, string) (opencode.Located, error) {
		return opencode.Located{}, opencode.ErrDesktopNotFound
	}
	for name, tt := range map[string]struct {
		args   []string
		change func(*desktopFixture)
		says   string
	}{
		"with --web":       {args: []string{"fly", "--desktop", "--web"}, says: "none of the others can be"},
		"with --no-attach": {args: []string{"fly", "--desktop", "--no-attach"}, says: "none of the others can be"},
		"attach --no-tui":  {args: []string{"attach", "s", "--desktop", "--no-tui"}, says: "none of the others can be"},
		"resume --json":    {args: []string{"resume", "s", "--desktop", "--json"}, says: "none of the others can be"},
		"no app":           {args: []string{"fly", "--desktop"}, change: func(f *desktopFixture) { f.env.LocateDesktop = missing }, says: "desktop.path"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newDesktopFixture(t)
			if tt.change != nil {
				tt.change(f)
			}
			_, _, err := runWith(t, f.env, tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.says) {
				t.Errorf("err = %v, want %q", err, tt.says)
			}
			if len(f.provider.Created) != 0 || len(f.runs) != 0 {
				t.Error("something was launched")
			}
		})
	}
	for _, tt := range []struct {
		goos string
		vars map[string]string
		want bool
	}{
		{"linux", nil, false},
		{"linux", map[string]string{"DISPLAY": ":0"}, true},
		{"linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, true},
		{"darwin", nil, true},
	} {
		if got := hasDisplay(tt.goos, func(k string) string { return tt.vars[k] }); got != tt.want {
			t.Errorf("hasDisplay(%s, %v) = %v", tt.goos, tt.vars, got)
		}
	}
}

// The profile is taken before the launch, so one that cannot be is found
// before a sandbox bills.
//
// @decision(DL-271) @decision(DL-240)
func TestAnUnusableProfileIsFoundBeforeTheLaunch(t *testing.T) {
	f := newDesktopFixture(t)
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f.env.Environ.(config.MapEnv).Vars["XDG_DATA_HOME"] = file
	if _, _, err := runWith(t, f.env, "fly", "--desktop"); err == nil || !strings.Contains(err.Error(), "profile") {
		t.Errorf("err = %v", err)
	}
	if len(f.provider.Created) != 0 {
		t.Error("a sandbox was created")
	}
}

// A Ctrl-C while the versions are compared ends the session, whatever
// the cut-off comparison said.
//
// @decision(DL-268) @decision(DL-239)
func TestACtrlCBeforeTheAppOpensEndsTheSession(t *testing.T) {
	for _, flag := range []string{"--desktop", "--web"} {
		f := newDesktopFixture(t)
		opened := 0
		f.env.OpenBrowser = func(context.Context, string) { opened++ }
		ctx, cancel := context.WithCancel(context.Background())
		f.env.NewHealthChecker = func(string, string) session.HealthChecker {
			return healthThen(func() (opencode.Health, error) {
				cancel()
				return opencode.Health{Healthy: true, Version: "9.9.9"}, nil
			})
		}
		f.env.Out, f.env.Err, f.env.StateDir = io.Discard, io.Discard, t.TempDir()
		f.env.LocalIdentity = func(context.Context, string) (git.Identity, error) { return git.Identity{}, nil }
		root := NewRoot(f.env)
		root.SetArgs([]string{"fly", flag})
		_ = root.ExecuteContext(ctx)
		if f.provider.Running() != 0 || len(f.provider.Created) != 1 {
			t.Errorf("%s: %d sandboxes running of %d", flag, f.provider.Running(), len(f.provider.Created))
		}
		if len(f.runs) != 0 || opened != 0 {
			t.Errorf("%s: something was opened after the Ctrl-C", flag)
		}
	}
}

type healthThen func() (opencode.Health, error)

func (h healthThen) WaitHealthy(context.Context, time.Duration) (opencode.Health, error) { return h() }

// Another release of the app only warns.
//
// @decision(DL-270)
func TestTheDesktopAppsVersionOnlyWarns(t *testing.T) {
	for name, tt := range map[string]struct {
		app  opencode.Located
		says string
	}{
		"another patch":  {app: opencode.Located{Version: "2.6.7", Drift: opencode.PatchDrift}},
		"another minor":  {app: opencode.Located{Version: "2.7.0", Drift: opencode.MinorDrift}, says: "is 2.7.0"},
		"another major":  {app: opencode.Located{Version: "3.0.0", Drift: opencode.Incompatible}, says: "is 3.0.0"},
		"an unknown one": {app: opencode.Located{Drift: opencode.Incompatible}, says: "of an unknown version"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newDesktopFixture(t)
			f.located = tt.app
			_, stderr, err := runWith(t, f.env, "fly", "--desktop")
			if err != nil || len(f.runs) != 1 {
				t.Fatalf("refused over a version: %v", err)
			}
			if got := strings.Contains(stderr, "the OpenCode desktop app is "); got != (tt.says != "") || !strings.Contains(stderr, tt.says) {
				t.Errorf("want %q:\n%s", tt.says, stderr)
			}
		})
	}
}

// Sessions at the same time get a profile each, and the first is used
// again once it is free.
//
// @decision(DL-271)
func TestSessionsAtTheSameTimeGetAProfileEach(t *testing.T) {
	f := newDesktopFixture(t)
	root := filepath.Join(f.env.dataDir(), "desktop")
	first, err := f.env.takeDesktopProfile()
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.env.takeDesktopProfile()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = second.lock.Close() }()
	if first.dir != filepath.Join(root, "1") || second.dir != filepath.Join(root, "2") {
		t.Errorf("profiles %s and %s", first.dir, second.dir)
	}
	if info, err := os.Stat(first.dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the profile's mode is %v, %v", info.Mode(), err)
	}
	_ = first.lock.Close()
	again, err := f.env.takeDesktopProfile()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.lock.Close() }()
	if again.dir != first.dir {
		t.Errorf("used %s, want %s again", again.dir, first.dir)
	}
	bare := &Env{Environ: config.MapEnv{}}
	if _, err := bare.takeDesktopProfile(); err == nil {
		t.Error("a profile with no data directory")
	}
}

// Files saved in the app land where the user looks for them, and nothing
// saved earlier is lost.
//
// @decision(DL-279)
func TestDownloadsGoToTheUsersOwnFolder(t *testing.T) {
	home := t.TempDir()
	mk := func(parts ...string) string {
		dir := filepath.Join(append([]string{home}, parts...)...)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	env := &Env{Environ: config.MapEnv{Home: home}}
	if got := env.downloadsDir(); got != "" {
		t.Errorf("with no folder: %q", got)
	}
	plain := mk("Downloads")
	if got := env.downloadsDir(); got != plain {
		t.Errorf("found %q, want %q", got, plain)
	}
	named := mk("H\u00e4mtningar")
	mk(".config")
	for file, want := range map[string]string{
		"# a comment\nXDG_DESKTOP_DIR=\"$HOME/x\"\nXDG_DOWNLOAD_DIR=\"$HOME/H\u00e4mtningar\"\n":       named,
		"XDG_DOWNLOAD_DIR=\"" + named + "\"\n":                                                         named,
		"XDG_DOWNLOAD_DIR=\"$HOME/Downloads\"\nXDG_DOWNLOAD_DIR=\"$HOME/H\\\u00e4mtningar\" # moved\n": named,
		"XDG_DOWNLOAD_DIR=\"$HOMEH\u00e4mtningar\"\n":                                                  plain,
		"XDG_DOWNLOAD_DIR=\"$HOME/\"\n":                                                                plain,
		"XDG_DOWNLOAD_DIR=\"$HOME/not-there\"\n":                                                       plain,
		"XDG_DOWNLOAD_DIR=\"relative\"\n":                                                              plain,
	} {
		if err := os.WriteFile(filepath.Join(home, ".config", "user-dirs.dirs"), []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := env.downloadsDir(); got != want {
			t.Errorf("%q: found %q, want %q", file, got, want)
		}
	}

	own := filepath.Join(mk("profile"), "downloads")
	target := func() string { to, _ := os.Readlink(own); return to }
	if linkDownloads(own, "") {
		t.Error("linked to nothing")
	}
	for range 2 {
		if !linkDownloads(own, plain) || target() != plain {
			t.Errorf("the link goes to %q", target())
		}
	}
	if !linkDownloads(own, named) || target() != named {
		t.Errorf("a moved folder: the link goes to %q", target())
	}
	if linkDownloads(own, "") {
		t.Error("linked to a folder that is gone")
	}
	if _, err := os.Lstat(own); !os.IsNotExist(err) {
		t.Errorf("a link to a folder that is gone was kept: %v", err)
	}
	if err := os.WriteFile(own, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if linkDownloads(own, plain) {
		t.Error("a file was replaced")
	}
	if err := os.Remove(own); err != nil {
		t.Fatal(err)
	}
	mk("profile", "downloads")
	if !linkDownloads(own, plain) || target() != plain {
		t.Error("an empty folder was not replaced")
	}
	if err := os.Remove(own); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(mk("profile", "downloads"), "kept.txt")
	if err := os.WriteFile(kept, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if linkDownloads(own, plain) {
		t.Error("a folder with files was replaced")
	}
	if _, err := os.Stat(kept); err != nil {
		t.Error(err)
	}
}

// The app finds the link in place when it starts.
//
// @decision(DL-279)
func TestTheAppStartsWithItsDownloadsLinked(t *testing.T) {
	f := newDesktopFixture(t)
	home := t.TempDir()
	want := filepath.Join(home, "Downloads")
	if err := os.Mkdir(want, 0o700); err != nil {
		t.Fatal(err)
	}
	f.env.Environ = config.MapEnv{Vars: f.env.Environ.(config.MapEnv).Vars, Home: home}
	linked := ""
	f.runHook = func() { linked, _ = os.Readlink(filepath.Join(f.runs[0].ProfileDir, "downloads")) }
	_, stderr, err := runWith(t, f.env, "fly", "--desktop")
	if err != nil || linked != want {
		t.Errorf("downloads linked to %q, %v; want %q", linked, err, want)
	}
	if strings.Contains(stderr, "are saved in") {
		t.Errorf("a linked folder was named:\n%s", stderr)
	}
}

// @decision(DL-279)
func TestAnUnlinkedDownloadFolderIsNamed(t *testing.T) {
	f := newDesktopFixture(t)
	_, stderr, err := runWith(t, f.env, "fly", "--desktop")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(f.env.dataDir(), "desktop", "1", "downloads"); !strings.Contains(stderr, want) {
		t.Errorf("%s is not named:\n%s", want, stderr)
	}
}

// @decision(DL-280)
func TestOnlyACheckedPlatformHasNoWarning(t *testing.T) {
	const risk = "reach this computer's network"
	for goos, want := range map[string]bool{"linux": false, "darwin": true} {
		f := newDesktopFixture(t)
		f.env.DesktopOS = goos
		_, stderr, err := runWith(t, f.env, "fly", "--desktop")
		if err != nil || len(f.runs) != 1 {
			t.Fatalf("%s: %v", goos, err)
		}
		at := strings.Index(stderr, risk)
		if (at >= 0) != want {
			t.Errorf("%s: warned %v, want %v:\n%s", goos, at >= 0, want, stderr)
		}
		if want && at > strings.Index(stderr, "starting sandbox") {
			t.Errorf("%s: the warning came after the launch began:\n%s", goos, stderr)
		}
	}
}

// @decision(DL-280)
func TestTheDesktopFlagIsShown(t *testing.T) {
	for _, name := range []string{"fly", "attach", "resume"} {
		cmd, _, err := NewRoot(Env{Environ: config.MapEnv{}}).Find([]string{name})
		if err != nil {
			t.Fatal(err)
		}
		flag := cmd.Flags().Lookup("desktop")
		if flag == nil || flag.Hidden || !strings.Contains(flag.Usage, "Linux") {
			t.Errorf("%s: --desktop must be shown, with where it works", name)
		}
	}
}
