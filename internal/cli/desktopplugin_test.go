package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jimutt/spov/internal/auth"
	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/desktopplugin"
	"github.com/jimutt/spov/internal/opencode"
	"github.com/jimutt/spov/internal/server"
	"github.com/jimutt/spov/internal/store"
)

// lines hands on each line written to it.
type lines chan string

func (l lines) Write(p []byte) (int, error) {
	for _, line := range strings.Split(strings.TrimSpace(string(p)), "\n") {
		l <- line
	}
	return len(p), nil
}

func (l lines) next(t *testing.T, v any) {
	t.Helper()
	select {
	case line := <-l:
		if err := json.Unmarshal([]byte(line), v); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("nothing was printed")
	}
}

// serve runs `attach --serve` with a stdin the test holds.
func serve(t *testing.T, env Env, ref string) (out lines, stdin io.Closer, ended <-chan error) {
	t.Helper()
	r, w := io.Pipe()
	t.Cleanup(func() { _ = w.Close() })
	out = make(lines, 8)
	env.Out, env.Err, env.ServeInput = out, io.Discard, r
	if env.StateDir == "" {
		env.StateDir = t.TempDir()
	}
	root := NewRoot(env)
	root.SetArgs([]string{"attach", ref, "--serve"})
	done := make(chan error, 1)
	go func() { done <- root.Execute() }()
	return out, w, done
}

func waitEnd(t *testing.T, ended <-chan error) error {
	t.Helper()
	select {
	case err := <-ended:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("attach --serve did not end")
		return nil
	}
}

// The plugin's connection ends with the app, whose exit closes its end of
// stdin, and never takes the sandbox with it.
//
// @decision(DL-282)
func TestServeHoldsTheSessionUntilStdinCloses(t *testing.T) {
	f := newDesktopFixture(t)
	f.seedSession("spov-running", time.Minute)
	out, stdin, ended := serve(t, f.env, "spov-running")
	var got ServedSession
	out.next(t, &got)
	if !strings.HasPrefix(got.URL, "http://") || got.Conversation != "ses_opened" {
		t.Errorf("printed %+v", got)
	}
	select {
	case err := <-ended:
		t.Fatalf("it ended while its stdin was open: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	_ = stdin.Close()
	if err := waitEnd(t, ended); err != nil {
		t.Errorf("ended with %v", err)
	}
	if len(out) != 0 {
		t.Errorf("a plain end printed %q", <-out)
	}
	if st := f.session("spov-running").State; st != store.StateRunning {
		t.Errorf("the session is %s", st)
	}
}

// @decision(DL-282)
func TestServeSaysWhenTheSessionStoppedUnderIt(t *testing.T) {
	beats := &heartbeatServer{}
	f := newHeartbeatFixture(t, beats)
	sess := f.session("spov-running")
	if _, err := f.deps.Store.Conversations().UpsertConversation(context.Background(), store.Conversation{
		ID: store.NewID(time.Now()), OrgID: sess.OrgID, SessionID: sess.ID, OpenCodeID: "ses_main",
	}); err != nil {
		t.Fatal(err)
	}
	out, _, ended := serve(t, f.env, "spov-running")
	var got ServedSession
	out.next(t, &got)
	if got.Conversation != "ses_main" {
		t.Errorf("printed %+v", got)
	}
	if err := f.srv.Service().Delete(context.Background(), auth.Principal{OrgID: sess.OrgID, UserID: sess.OwnerID}, sess.ID); err != nil {
		t.Fatal(err)
	}
	var said struct{ Stopped string }
	out.next(t, &said)
	if !strings.Contains(said.Stopped, "stopped") {
		t.Errorf("said %+v", said)
	}
	if err := waitEnd(t, ended); err != nil {
		t.Errorf("ended with %v", err)
	}
}

// A stopped session is refused, never resumed.
//
// @decision(DL-282)
func TestServeRefusesAStoppedSession(t *testing.T) {
	f := newDesktopFixture(t)
	f.seedSession("spov-running", time.Minute)
	if _, _, err := runWith(t, f.env, "stop", "spov-running"); err != nil {
		t.Fatal(err)
	}
	f.env.Confirm = func(q string) (bool, error) { t.Errorf("asked %q", q); return true, nil }
	_, _, ended := serve(t, f.env, "spov-running")
	if err := waitEnd(t, ended); err == nil || !strings.Contains(err.Error(), "stopped") {
		t.Errorf("got %v", err)
	}
}

// @decision(DL-281)
func TestFlyJSONPrintsOnlyTheReadySession(t *testing.T) {
	f := newAPIFixture(t)
	out, stderr, err := runWith(t, f.env, "fly", "--json", "--name", "bg")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	var view server.SessionView
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if view.Name != "bg" || view.State != store.StateRunning || f.tuiRuns != 0 || f.provider.Running() != 1 {
		t.Errorf("view %+v, %d TUIs, %d sandboxes", view, f.tuiRuns, f.provider.Running())
	}
}

// @decision(DL-281) @decision(DL-283)
func TestStopJSONSaysWhereTheWorkLanded(t *testing.T) {
	f := newAPIFixtureWithConfig(t, platformOnlyConfig)
	base := initCLIGitRepo(t, f.wd, "https://codefloe.com/alice/spov.git")
	if _, stderr, err := runWith(t, f.env, "fly", "--json", "--name", "work"); err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	export, _ := json.Marshal(map[string]any{
		"branch": "main", "base_commit": base, "head_commit": base,
		"worktree_tar": cliWorktreeTar(t, map[string]string{"new.txt": "hello\n"}),
	})
	for _, h := range f.provider.Handles() {
		_, _ = sessionExportProbe(h, "spov", base, string(export), f.provider)
	}
	out, stderr, err := runWith(t, f.env, "stop", "work", "--sync", "--json")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	var view StopView
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if view.State != store.StateStopped || view.SyncBack == nil || !view.SyncBack.InPlace || view.SyncBack.Branch != "main" || view.SyncBack.FilesChanged != 1 {
		t.Errorf("view %s, sync back %+v", view.State, view.SyncBack)
	}
	if _, _, err := runWith(t, f.env, "stop", "--all", "--json"); err == nil {
		t.Error("--all --json was taken")
	}
}

// pluginEnv is an environment with a data directory of its own.
func pluginEnv(t *testing.T) (Env, string) {
	data := t.TempDir()
	return Env{
		Environ:     config.MapEnv{Vars: map[string]string{"XDG_DATA_HOME": data}},
		DesktopOS:   "linux",
		CommandPath: func() (string, error) { return "/opt/bin/spov", nil },
	}, desktopplugin.Dir(data)
}

// @decision(DL-285)
func TestTheDesktopPluginIsInstalledAndRemovedByCommand(t *testing.T) {
	env, dir := pluginEnv(t)
	status := func() (v PluginStatusView) {
		t.Helper()
		out, _, err := runWith(t, env, "desktop-plugin", "status", "--json")
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := status(); v.Installed || v.Path != dir {
		t.Errorf("before: %+v", v)
	}
	if out, _, err := runWith(t, env, "desktop-plugin", "install"); err != nil || !strings.Contains(out, "asks you to allow it") {
		t.Fatalf("install: %v\n%s", err, out)
	}
	if v := status(); !v.Installed || !v.Current || v.Spov != "/opt/bin/spov" {
		t.Errorf("installed: %+v", v)
	}
	if out, _, err := runWith(t, env, "desktop-plugin", "remove"); err != nil || !strings.Contains(out, "Removed") {
		t.Fatalf("remove: %v\n%s", err, out)
	}
	if out, _, err := runWith(t, env, "desktop-plugin", "remove"); err != nil || !strings.Contains(out, "not installed") {
		t.Fatalf("a second remove: %v\n%s", err, out)
	}

	env.DesktopOS = "freebsd"
	if _, _, err := runWith(t, env, "desktop-plugin", "install"); err == nil || !strings.Contains(err.Error(), "only on Linux and macOS") {
		t.Errorf("on an unchecked system: %v", err)
	}
}

// On macOS the app's folder is the Library's, whatever XDG_DATA_HOME says.
//
// @decision(DL-286)
func TestTheDesktopPluginGoesToTheMacAppsFolder(t *testing.T) {
	env, linux := pluginEnv(t)
	env.DesktopOS = "darwin"
	if _, _, err := runWith(t, env, "desktop-plugin", "install"); err == nil || !strings.Contains(err.Error(), "HOME") {
		t.Errorf("without a home: %v", err)
	}
	home := t.TempDir()
	env.Environ = config.MapEnv{Vars: env.Environ.(config.MapEnv).Vars, Home: home}
	if _, _, err := runWith(t, env, "desktop-plugin", "install"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "Library", "Application Support", "rune-opencode.stable", "plugins", "spov")
	if st, err := desktopplugin.Read(dir); err != nil || !st.Current {
		t.Errorf("in the app's folder: %+v, %v", st, err)
	}
	if _, err := os.Stat(linux); err == nil {
		t.Error("it was also written under XDG_DATA_HOME")
	}
}

// An update refreshes an installed plugin, keeping the spov it runs, and
// installs none that was not there.
//
// @decision(DL-285) @decision(DL-200)
func TestTheFinishRefreshesAnInstalledDesktopPlugin(t *testing.T) {
	env, dir := pluginEnv(t)
	if step := env.finishPlugin(); step != nil {
		t.Errorf("nothing installed: %+v", step)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("an update installed the plugin")
	}
	spov := filepath.Join(t.TempDir(), "spov")
	if err := os.WriteFile(spov, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	for recorded, want := range map[string]string{spov: spov, "/gone/spov": "/opt/bin/spov"} {
		if err := desktopplugin.Install(dir, recorded); err != nil {
			t.Fatal(err)
		}
		if step := env.finishPlugin(); step == nil || step.State != "present" {
			t.Errorf("up to date: %+v", step)
		}
		if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("older"), 0o600); err != nil {
			t.Fatal(err)
		}
		if step := env.finishPlugin(); step == nil || step.State != "installed" {
			t.Errorf("older: %+v", step)
		}
		if st, err := desktopplugin.Read(dir); err != nil || !st.Current || st.Spov != want {
			t.Errorf("after the refresh: %+v, %v; want it to run %s", st, err, want)
		}
	}
}

// A ready init names the plugin once, only where the app is installed and
// the plugin is not, and asks nothing.
//
// @decision(DL-285)
func TestInitMentionsTheDesktopPluginQuietly(t *testing.T) {
	f := newInitFixture(t, "")
	f.ready()
	data := t.TempDir()
	f.env.Environ.(config.MapEnv).Vars["XDG_DATA_HOME"] = data
	f.env.DesktopOS = "linux"
	found := true
	f.env.LocateDesktop = func(context.Context, string) (opencode.Located, error) {
		if !found {
			return opencode.Located{}, opencode.ErrDesktopNotFound
		}
		return opencode.Located{Path: "/app"}, nil
	}
	said := func(args ...string) bool {
		t.Helper()
		out, _, err := f.run(args...)
		if err != nil {
			t.Fatalf("init: %v\n%s", err, out)
		}
		return strings.Contains(out, "desktop-plugin")
	}
	if !said() {
		t.Error("the plugin was not mentioned")
	}
	if said("--check") || said("--json") {
		t.Error("--check or --json mentions the plugin")
	}
	if len(f.asked) != 0 {
		t.Errorf("init asked %v", f.asked)
	}
	found = false
	if said() {
		t.Error("mentioned without the app")
	}
	found = true
	if err := desktopplugin.Install(desktopplugin.Dir(data), "/bin/spov"); err != nil {
		t.Fatal(err)
	}
	if said() {
		t.Error("mentioned once installed")
	}
}
