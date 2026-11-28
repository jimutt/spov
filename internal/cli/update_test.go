package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/opencode"
	"github.com/jimutt/spov/internal/selfupdate"
	"github.com/jimutt/spov/internal/version"
)

// updateFixture is an installed spov, a release server with newer
// releases, and a verifier that accepts what the test says.
type updateFixture struct {
	t        *testing.T
	env      *Env
	exe      string
	cfgHome  string
	argsFile string
	out, err *bytes.Buffer

	mu       sync.Mutex
	releases map[string]map[string][]byte
	asked    []string
	srv      *httptest.Server
	verified []string
}

// newUpdateFixture installs spov at installed and publishes latest.
func newUpdateFixture(t *testing.T, installed, latest string) *updateFixture {
	t.Helper()
	dir := t.TempDir()
	f := &updateFixture{
		t: t, exe: filepath.Join(dir, "bin", "spov"), cfgHome: t.TempDir(),
		argsFile: filepath.Join(dir, "finish-args"), releases: map[string]map[string][]byte{},
		out: &bytes.Buffer{}, err: &bytes.Buffer{},
	}
	if err := os.MkdirAll(filepath.Dir(f.exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.exe, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve(latest)))
	t.Cleanup(f.srv.Close)
	f.env = &Env{
		Out: f.out, Err: f.err,
		Environ:      config.MapEnv{Vars: map[string]string{"XDG_CONFIG_HOME": f.cfgHome, "XDG_DATA_HOME": t.TempDir()}},
		StateDir:     t.TempDir(),
		BuildVersion: installed,
		Executable:   func() (string, error) { return f.exe, nil },
		ReleasesURL:  f.srv.URL + "/jimutt/spov/releases",
		ReleaseVerifier: verifierFunc(func(_, bundle []byte, v string) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.verified = append(f.verified, v)
			if string(bundle) != "bundle of "+v {
				return errors.New("not the bundle of " + v)
			}
			return nil
		}),
		ProcessAlive: func(int) bool { return false },
	}
	return f
}

type verifierFunc func(checksums, bundle []byte, version string) error

func (v verifierFunc) Verify(_ context.Context, checksums, bundle []byte, version string) error {
	return v(checksums, bundle, version)
}

func (f *updateFixture) serve(latest string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked = append(f.asked, r.Method+" "+r.URL.Path)
		const base = "/jimutt/spov/releases"
		if r.URL.Path == base+"/latest" {
			w.Header().Set("Location", base+"/tag/v"+latest)
			w.WriteHeader(http.StatusFound)
			return
		}
		rest, ok := strings.CutPrefix(r.URL.Path, base+"/download/v")
		v, name, _ := strings.Cut(rest, "/")
		body, found := f.releases[v][name]
		if !ok || !found {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}
}

// publish puts a release up whose spov is a script: `version` prints
// v, and `update` records its arguments and prints finish's output, or
// exits with finishExit.
func (f *updateFixture) publish(v string, finishExit int) {
	f.t.Helper()
	script := fmt.Sprintf(`#!/bin/sh
case "$1" in
version) echo "spov %s (abcdef1) built 2026-11-28" ;;
update) echo "$@" > %q
  case " $* " in
  *" --json "*) echo '{"ok":true,"client":{"state":"present","detail":"OpenCode 2.4.2 is installed"}}' ;;
  *) echo "OpenCode 2.4.2 is installed" ;;
  esac
  exit %d ;;
esac
`, v, f.argsFile, finishExit)
	archive := updateArchive(f.t, "spov", script)
	sum := sha256.Sum256(archive)
	name := selfupdate.ArchiveName(v, runtime.GOOS, runtime.GOARCH)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releases[v] = map[string][]byte{
		selfupdate.ChecksumsFile: fmt.Appendf(nil, "%s  %s\n", hex.EncodeToString(sum[:]), name),
		selfupdate.BundleFile:    []byte("bundle of " + v),
		name:                     archive,
	}
}

func updateArchive(t *testing.T, name, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (f *updateFixture) run(args ...string) error {
	f.t.Helper()
	f.out.Reset()
	f.err.Reset()
	root := NewRoot(*f.env)
	root.SetArgs(append([]string{"update"}, args...))
	return root.ExecuteContext(f.t.Context())
}

func (f *updateFixture) installed() string {
	raw, _ := os.ReadFile(f.exe)
	return string(raw)
}

func (f *updateFixture) downloaded() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, a := range f.asked {
		if strings.Contains(a, "/download/") {
			return true
		}
	}
	return false
}

func (f *updateFixture) finishArgs() string {
	raw, _ := os.ReadFile(f.argsFile)
	return strings.TrimSpace(string(raw))
}

func TestAnUpdateReplacesTheBinaryAndHandsOverToIt(t *testing.T) {
	f := newUpdateFixture(t, "0.11.0", "0.11.2")
	f.publish("0.11.2", 0)
	if err := f.run(); err != nil {
		t.Fatalf("%v\n%s", err, f.err)
	}
	if !strings.Contains(f.installed(), `echo "spov 0.11.2`) {
		t.Fatalf("installed %q", f.installed())
	}
	if info, _ := os.Stat(f.exe); info.Mode().Perm() != 0o755 {
		t.Errorf("mode %v", info.Mode())
	}
	if got := f.finishArgs(); got != "update --finish --from 0.11.0" {
		t.Errorf("the new binary was run as %q", got)
	}
	out := f.out.String()
	if !strings.Contains(out, "updated "+f.exe+" from 0.11.0 to 0.11.2") || !strings.Contains(out, "OpenCode 2.4.2 is installed") ||
		!strings.Contains(out, "no local spov server of this build was running") {
		t.Errorf("output:\n%s", out)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(f.exe), ".spov-update-*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestAnUpdatesJSONIsOneViewWithTheNewBinarysFinishInIt(t *testing.T) {
	f := newUpdateFixture(t, "0.11.0", "0.11.2")
	f.publish("0.11.2", 0)
	if err := f.run("--json"); err != nil {
		t.Fatalf("%v\n%s", err, f.err)
	}
	var view UpdateView
	dec := json.NewDecoder(f.out)
	if err := dec.Decode(&view); err != nil || dec.More() {
		t.Fatalf("stdout is not one JSON view (%v):\n%s", err, f.out)
	}
	if view.From != "0.11.0" || view.To != "0.11.2" || !view.Replaced || view.LocalServer != localServerNotRunning {
		t.Errorf("view %+v", view)
	}
	var finish FinishView
	if err := json.Unmarshal(view.Finish, &finish); err != nil || !finish.OK || finish.Client.State != "present" {
		t.Errorf("finish %s: %v", view.Finish, err)
	}
	if got := f.finishArgs(); got != "update --finish --from 0.11.0 --json" {
		t.Errorf("the new binary was run as %q", got)
	}
}

func TestAFinishThatFailsIsTheUpdatesExitAndKeepsTheBinary(t *testing.T) {
	f := newUpdateFixture(t, "0.11.0", "0.11.2")
	f.publish("0.11.2", 1)
	err := f.run()
	if exitCode(err) != 1 {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(f.installed(), "spov 0.11.2") {
		t.Error("the binary was put back")
	}
	if !strings.Contains(f.err.String(), "run `spov update` again") {
		t.Errorf("stderr:\n%s", f.err)
	}
}

func TestAnUpdateRefusesWhatItCannotReplace(t *testing.T) {
	for name, tc := range map[string]struct {
		build, exe, want string
	}{
		"homebrew": {"0.11.0", "/opt/homebrew/Caskroom/spov/0.11.0/spov", "brew upgrade --cask spov"},
		"source":   {"dev", "", "go install github.com/jimutt/spov/cmd/spov@latest"},
		"snapshot": {"0.11.1-SNAPSHOT-abcdef1", "", "install.sh"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newUpdateFixture(t, tc.build, "0.11.2")
			if tc.exe != "" {
				f.env.Executable = func() (string, error) { return tc.exe, nil }
			}
			err := f.run()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v", err)
			}
			if len(f.asked) != 0 {
				t.Errorf("asked %v before refusing", f.asked)
			}
		})
	}
}

func TestAnUnwritableInstallIsRefusedBeforeAnyRequest(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	f := newUpdateFixture(t, "0.11.0", "0.11.2")
	dir := filepath.Dir(f.exe)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	err := f.run()
	if !errors.Is(err, selfupdate.ErrUnwritable) || !strings.Contains(err.Error(), dir) || len(f.asked) != 0 {
		t.Fatalf("got %v after %v", err, f.asked)
	}
}

// A redirect to an older release never moves spov down.
func TestALatestBelowTheInstalledIsNeverInstalled(t *testing.T) {
	f := newUpdateFixture(t, "0.11.0", "0.10.2")
	f.publish("0.10.2", 0)
	if err := f.run(); err != nil {
		t.Fatal(err)
	}
	if f.installed() != "old binary" || f.downloaded() {
		t.Error("an older latest was installed")
	}
	if !strings.Contains(f.out.String(), "spov 0.11.0 is newer than the latest release, 0.10.2") {
		t.Errorf("output:\n%s", f.out)
	}
}

func TestAnUpdateToTheInstalledVersionOnlyFinishes(t *testing.T) {
	f := newUpdateFixture(t, "0.11.2", "0.11.2")
	f.env.LocateBinary = func(context.Context, string) (opencode.Located, error) {
		return opencode.Located{Path: "/opt/opencode", Version: config.DefaultOpenCodeVersion, Drift: opencode.Exact}, nil
	}
	f.env.Provider = newBuildingProvider()
	if err := f.run(); err != nil {
		t.Fatalf("%v\n%s", err, f.err)
	}
	if f.installed() != "old binary" || f.downloaded() {
		t.Error("the binary was replaced")
	}
	if out := f.out.String(); !strings.Contains(out, "OpenCode "+config.DefaultOpenCodeVersion+" is installed at /opt/opencode") ||
		!strings.Contains(out, "is not built yet; run `spov init` to build it") {
		t.Errorf("output:\n%s", out)
	}
}

func TestADowngradeIsSaidLoudlyAndNeedsAYes(t *testing.T) {
	f := newUpdateFixture(t, "0.11.2", "0.11.2")
	f.publish("0.10.2", 0)
	writeUserConfig(t, f.cfgHome, "updates:\n  check: false\n")

	err := f.run("--version", "0.10.2")
	if err == nil || !strings.Contains(err.Error(), "--yes") || f.installed() != "old binary" || f.downloaded() {
		t.Fatalf("a downgrade with no terminal and no --yes: %v", err)
	}
	warning := f.err.String()
	for _, want := range []string{"this is a downgrade", "has no `spov update`", "install.sh again", "refuses the file until you remove that key"} {
		if !strings.Contains(warning, want) {
			t.Errorf("the warning lacks %q:\n%s", want, warning)
		}
	}

	f.env.Confirm = func(string) (bool, error) { return false, nil }
	if err := f.run("--version", "0.10.2"); err == nil || f.installed() != "old binary" {
		t.Fatalf("a downgrade answered no: %v", err)
	}

	f.env.Confirm = func(string) (bool, error) { return true, nil }
	if err := f.run("--version", "v0.10.2"); err != nil {
		t.Fatalf("%v\n%s", err, f.err)
	}
	if !strings.Contains(f.installed(), "spov 0.10.2") {
		t.Fatal("the downgrade was not installed")
	}
	if f.finishArgs() != "" {
		t.Error("a release without `spov update` was handed over to")
	}
	if !strings.Contains(f.out.String(), "run `spov init`") {
		t.Errorf("output:\n%s", f.out)
	}
}

func TestAVersionOutsideTheRuleIsRefused(t *testing.T) {
	f := newUpdateFixture(t, "0.11.0", "0.11.2")
	if err := f.run("--version", "0.11.2/../../x"); err == nil || len(f.asked) != 0 {
		t.Fatalf("got %v after %v", err, f.asked)
	}
}

func TestASignatureThatFailsInstallsNothing(t *testing.T) {
	f := newUpdateFixture(t, "0.11.0", "0.11.2")
	f.publish("0.11.2", 0)
	f.releases["0.11.2"][selfupdate.BundleFile] = []byte("bundle of 0.11.1")
	if err := f.run(); err == nil || !strings.Contains(err.Error(), "signature does not verify") {
		t.Fatalf("got %v", err)
	}
	if f.installed() != "old binary" {
		t.Error("an unverified binary was installed")
	}
}

func TestABinaryThatIsNotTheVersionAskedForIsNotInstalled(t *testing.T) {
	f := newUpdateFixture(t, "0.11.0", "0.11.2")
	f.publish("0.11.1", 0)
	f.releases["0.11.2"] = f.releases["0.11.1"]
	// The archive's name must match the version asked for.
	name := selfupdate.ArchiveName("0.11.2", runtime.GOOS, runtime.GOARCH)
	old := selfupdate.ArchiveName("0.11.1", runtime.GOOS, runtime.GOARCH)
	rel := map[string][]byte{selfupdate.BundleFile: []byte("bundle of 0.11.2"), name: f.releases["0.11.1"][old]}
	rel[selfupdate.ChecksumsFile] = []byte(strings.Replace(string(f.releases["0.11.1"][selfupdate.ChecksumsFile]), old, name, 1))
	f.releases["0.11.2"] = rel
	if err := f.run(); err == nil || !strings.Contains(err.Error(), "not spov 0.11.2") {
		t.Fatalf("got %v", err)
	}
	if f.installed() != "old binary" {
		t.Error("the wrong binary was installed")
	}
}

// sessionsServer is this build's local server, answering /me and a
// listing of live sessions.
func sessionsServer(t *testing.T, token string, names ...string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, `{"status":401}`, http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/me":
			_, _ = w.Write([]byte(`{"user_id":"local","org_id":"local","admin":true}`))
		case "/api/v1/sessions":
			var sessions []map[string]any
			for _, n := range names {
				sessions = append(sessions, map[string]any{"id": "id-" + n, "name": n, "state": "running"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"sessions": sessions, "total": len(sessions)})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (f *updateFixture) localServer(names ...string) *[]int {
	f.t.Helper()
	srv := sessionsServer(f.t, "tok", names...)
	f.env.ProcessAlive = func(int) bool { return true }
	f.env.writeTestState(f.t, localState{PID: 4242, URL: srv.URL, Token: "tok", Version: version.Get().String()})
	var stopped []int
	f.env.StopProcess = func(pid int) { stopped = append(stopped, pid) }
	return &stopped
}

func TestAnIdleLocalServerIsStoppedBeforeTheSwap(t *testing.T) {
	f := newUpdateFixture(t, "0.11.0", "0.11.2")
	f.publish("0.11.2", 0)
	stopped := f.localServer()
	if err := f.run(); err != nil {
		t.Fatalf("%v\n%s", err, f.err)
	}
	if len(*stopped) != 1 || (*stopped)[0] != 4242 {
		t.Errorf("stopped %v", *stopped)
	}
	if !strings.Contains(f.out.String(), "stopped the idle local spov server") {
		t.Errorf("output:\n%s", f.out)
	}
}

func TestALocalServerWithLiveSessionsIsNamedAndNeedsAYes(t *testing.T) {
	f := newUpdateFixture(t, "0.11.0", "0.11.2")
	f.publish("0.11.2", 0)
	stopped := f.localServer("brave-otter")

	err := f.run()
	if err == nil || !strings.Contains(err.Error(), "--yes") || f.installed() != "old binary" {
		t.Fatalf("a busy server with no terminal and no --yes: %v", err)
	}
	if !strings.Contains(f.err.String(), "brave-otter") || !strings.Contains(f.err.String(), "the sessions carry on") {
		t.Errorf("stderr:\n%s", f.err)
	}

	if err := f.run("--yes"); err != nil {
		t.Fatalf("%v\n%s", err, f.err)
	}
	if len(*stopped) != 0 {
		t.Errorf("a server with live sessions was stopped: %v", *stopped)
	}
	if !strings.Contains(f.out.String(), "keeps running for its sessions") || !strings.Contains(f.installed(), "spov 0.11.2") {
		t.Errorf("output:\n%s", f.out)
	}
}

func npmRegistry(t *testing.T, version string, pkg []byte) *httptest.Server {
	t.Helper()
	sum := sha512.Sum512(pkg)
	target, _ := selfupdate.OpenCodeTarget(runtime.GOOS, runtime.GOARCH)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/@opencode%2Fcli-" + target + "/" + version:
			_, _ = fmt.Fprintf(w, `{"dist":{"tarball":%q,"integrity":"sha512-%s"}}`, srv.URL+"/pkg.tgz", base64.StdEncoding.EncodeToString(sum[:]))
		case "/pkg.tgz":
			_, _ = w.Write(pkg)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The finish installs the configured pin's client where the locator
// looks first, and says the image needs building.
func TestTheFinishInstallsTheClientAndSaysWhatTheImageNeeds(t *testing.T) {
	f := newUpdateFixture(t, "0.11.2", "0.11.2")
	writeUserConfig(t, f.cfgHome, "opencode:\n  version: 9.9.9\n")
	f.env.NPMRegistry = npmRegistry(t, "9.9.9", updateArchive(t, "package/bin/opencode", "the client")).URL
	f.env.LocateBinary = func(context.Context, string) (opencode.Located, error) {
		return opencode.Located{}, opencode.ErrBinaryNotFound
	}
	f.env.Provider = newBuildingProvider()
	if err := f.run("--finish", "--from", "0.11.0", "--json"); err != nil {
		t.Fatalf("%v\n%s", err, f.err)
	}
	var view FinishView
	if err := json.Unmarshal(f.out.Bytes(), &view); err != nil {
		t.Fatalf("%v:\n%s", err, f.out)
	}
	if !view.OK || view.Client.State != "installed" || !strings.Contains(view.Client.Detail, "npm's own was checked") {
		t.Errorf("client %+v", view.Client)
	}
	if view.Image == nil || view.Image.State != "missing" || !strings.Contains(view.Image.Detail, "spov init") {
		t.Errorf("image %+v", view.Image)
	}
	dest := opencode.Locator{DataDir: f.env.dataDir()}.ManagedPath("9.9.9")
	if raw, err := os.ReadFile(dest); err != nil || string(raw) != "the client" {
		t.Errorf("the client at %s: %q, %v", dest, raw, err)
	}
}

func TestAFinishWhoseClientFailsExitsNonZero(t *testing.T) {
	f := newUpdateFixture(t, "0.11.2", "0.11.2")
	writeUserConfig(t, f.cfgHome, "opencode:\n  version: 9.9.9\n")
	npm := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(npm.Close)
	f.env.NPMRegistry = npm.URL
	f.env.LocateBinary = func(context.Context, string) (opencode.Located, error) {
		return opencode.Located{}, opencode.ErrBinaryNotFound
	}
	f.env.Provider = newBuildingProvider()
	err := f.run("--finish", "--from", "0.11.0")
	if exitCode(err) != 1 || !strings.Contains(f.out.String(), "OpenCode 9.9.9 was not installed") {
		t.Fatalf("got %v:\n%s", err, f.out)
	}
}

// The finish reads the configuration as the local server does.
func TestTheFinishIgnoresAProjectFile(t *testing.T) {
	f := newUpdateFixture(t, "0.11.2", "0.11.2")
	f.env.Workdir = t.TempDir()
	if err := os.WriteFile(filepath.Join(f.env.Workdir, config.ProjectFileName), []byte("opencode:\n  version: 1.1.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var asked string
	f.env.LocateBinary = func(_ context.Context, v string) (opencode.Located, error) {
		asked = v
		return opencode.Located{Path: "/opt/opencode", Version: v, Drift: opencode.Exact}, nil
	}
	f.env.Provider = newBuildingProvider()
	if err := f.run("--finish", "--from", "0.11.0"); err != nil {
		t.Fatal(err)
	}
	if asked != config.DefaultOpenCodeVersion {
		t.Errorf("the finish looked for OpenCode %s", asked)
	}
}

// A server named by --server is the new binary's too, so it finishes
// against that server's pin, and the old binary leaves any local server
// alone.
func TestTheServerFlagReachesTheNewBinary(t *testing.T) {
	f := newUpdateFixture(t, "0.11.0", "0.11.2")
	f.publish("0.11.2", 0)
	stopped := f.localServer()
	root := NewRoot(*f.env)
	root.SetArgs([]string{"update", "--server", "https://spov.example.com"})
	if err := root.ExecuteContext(t.Context()); err != nil {
		t.Fatalf("%v\n%s", err, f.err)
	}
	if got := f.finishArgs(); got != "update --finish --from 0.11.0 --server https://spov.example.com" {
		t.Errorf("the new binary was run as %q", got)
	}
	if len(*stopped) != 0 {
		t.Errorf("a hosted update stopped the local server: %v", *stopped)
	}
}

func TestWithoutAHomeNothingIsWrittenToTheWorkingDirectory(t *testing.T) {
	f := newUpdateFixture(t, "0.11.2", "0.11.2")
	f.env.Environ = config.MapEnv{Vars: map[string]string{}}
	f.env.ReleaseVerifier = nil
	if err := f.run("--version", "0.11.3"); err == nil || !strings.Contains(err.Error(), "set HOME or XDG_CACHE_HOME") {
		t.Fatalf("got %v", err)
	}
	f.env.LocateBinary = func(context.Context, string) (opencode.Located, error) {
		return opencode.Located{}, opencode.ErrBinaryNotFound
	}
	f.env.Provider = newBuildingProvider()
	if err := f.run("--finish", "--from", "0.11.0"); exitCode(err) != 1 || !strings.Contains(f.out.String(), "set HOME or XDG_DATA_HOME") {
		t.Fatalf("got %v:\n%s", err, f.out)
	}
}
