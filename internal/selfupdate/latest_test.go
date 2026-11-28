package selfupdate

import (
	"context"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTheVersionRule(t *testing.T) {
	for v, want := range map[string]bool{
		"0.10.2": true, "1.0.0-rc.1": true, "10.20.30": true,
		"": false, "v1.2.3": false, "1.2": false, "1.2.3/../x": false, "1.2.3?x": false, "dev": false,
	} {
		if got := ValidVersion(v); got != want {
			t.Errorf("ValidVersion(%q) = %v", v, got)
		}
	}
	for v, want := range map[string]bool{"0.10.2": true, "0.11.0-rc.1": true, "0.10.3-SNAPSHOT-abc1234": false, "dev": false} {
		if got := IsRelease(v); got != want {
			t.Errorf("IsRelease(%q) = %v", v, got)
		}
	}
}

func TestVersionsAreOrderedAsSemanticVersions(t *testing.T) {
	ordered := []string{"0.9.9", "0.10.0-alpha", "0.10.0-alpha.1", "0.10.0-alpha.beta", "0.10.0-beta.2", "0.10.0-beta.11", "0.10.0-rc.1", "0.10.0", "0.10.2", "1.0.0", "10.0.0"}
	for i := range ordered {
		for j := range ordered {
			want := compareInt(i, j)
			if got := Compare(ordered[i], ordered[j]); got != want {
				t.Errorf("Compare(%s, %s) = %d, want %d", ordered[i], ordered[j], got, want)
			}
		}
	}
}

func redirecting(t *testing.T, status int, location string) Releases {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead || r.URL.Path != "/jimutt/spov/releases/latest" {
			t.Errorf("asked %s %s", r.Method, r.URL.Path)
		}
		if location != "" {
			w.Header().Set("Location", strings.ReplaceAll(location, "BASE", "http://"+r.Host))
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return Releases{Base: srv.URL + "/jimutt/spov/releases"}
}

func TestTheLatestIsReadFromTheRedirect(t *testing.T) {
	got, err := redirecting(t, http.StatusFound, "BASE/jimutt/spov/releases/tag/v0.11.0").Latest(t.Context())
	if err != nil || got != "0.11.0" {
		t.Fatalf("got %q, %v", got, err)
	}
	got, err = redirecting(t, http.StatusFound, "/jimutt/spov/releases/tag/v0.11.1").Latest(t.Context())
	if err != nil || got != "0.11.1" {
		t.Fatalf("a relative redirect: got %q, %v", got, err)
	}
}

func TestALatestRedirectElsewhereIsRefused(t *testing.T) {
	for name, loc := range map[string]string{
		"another host":     "https://evil.example/jimutt/spov/releases/tag/v0.11.0",
		"another repo":     "BASE/someone/spov/releases/tag/v0.11.0",
		"not a version":    "BASE/jimutt/spov/releases/tag/v0.11.0%2F..%2Fx",
		"a query":          "BASE/jimutt/spov/releases/tag/v0.11.0?x=1",
		"no v":             "BASE/jimutt/spov/releases/tag/0.11.0",
		"the releases too": "BASE/jimutt/spov/releases",
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := redirecting(t, http.StatusFound, loc).Latest(t.Context()); !errors.Is(err, ErrNoLatest) {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
	if _, err := redirecting(t, http.StatusOK, "").Latest(t.Context()); !errors.Is(err, ErrNoLatest) {
		t.Fatalf("a page that does not redirect: %v", err)
	}
}

func npmFake(t *testing.T, pkg []byte, tarballHost string) *httptest.Server {
	t.Helper()
	sum := sha512.Sum512(pkg)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/@opencode%2Fcli-linux-x64-baseline/2.4.2":
			host := tarballHost
			if host == "" {
				host = srv.URL
			}
			_, _ = w.Write([]byte(`{"dist":{"tarball":"` + host + `/t.tgz","integrity":"sha512-` + base64.StdEncoding.EncodeToString(sum[:]) + `"}}`))
		case "/t.tgz":
			_, _ = w.Write(pkg)
		default:
			t.Errorf("asked %s", r.URL.EscapedPath())
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func integrityOf(b []byte) string {
	sum := sha512.Sum512(b)
	return "sha512-" + base64.StdEncoding.EncodeToString(sum[:])
}

func TestTheOpenCodeClientIsCheckedAgainstTheRecordedIntegrity(t *testing.T) {
	pkg := tarGz(t, tarEntry{name: "package/package.json", body: "{}"}, tarEntry{name: "package/bin/opencode", body: "binary"})
	srv := npmFake(t, pkg, "")
	dest := filepath.Join(t.TempDir(), "bin", "2.4.2", "opencode")
	base := OpenCodePackage{Version: "2.4.2", Target: "linux-x64-baseline", Scope: "@opencode", Binary: "opencode"}

	recorded := base
	recorded.Integrity = integrityOf(pkg)
	published, err := OpenCodeInstaller{Registry: srv.URL}.Install(t.Context(), recorded, dest)
	if err != nil || published {
		t.Fatalf("got %v, %v", published, err)
	}
	if raw, _ := os.ReadFile(dest); string(raw) != "binary" {
		t.Fatalf("installed %q", raw)
	}
	if info, _ := os.Stat(dest); info.Mode().Perm() != 0o755 {
		t.Errorf("mode %v", info.Mode())
	}
	if entries, _ := os.ReadDir(filepath.Dir(dest)); len(entries) != 1 {
		t.Errorf("left %v beside the client", entries)
	}

	wrong := base
	wrong.Integrity = integrityOf([]byte("another build"))
	dest2 := filepath.Join(t.TempDir(), "opencode")
	if _, err := (OpenCodeInstaller{Registry: srv.URL}).Install(t.Context(), wrong, dest2); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("a package npm changed was installed: %v", err)
	}
	if _, err := os.Stat(dest2); !errors.Is(err, os.ErrNotExist) {
		t.Error("the mismatched client was written")
	}

	published, err = OpenCodeInstaller{Registry: srv.URL}.Install(t.Context(), base, filepath.Join(t.TempDir(), "opencode"))
	if err != nil || !published {
		t.Fatalf("with nothing recorded, npm's own integrity: got %v, %v", published, err)
	}
}

func TestATarballOutsideTheRegistryIsRefused(t *testing.T) {
	pkg := tarGz(t, tarEntry{name: "package/bin/opencode", body: "binary"})
	srv := npmFake(t, pkg, "http://evil.example")
	_, err := OpenCodeInstaller{Registry: srv.URL}.Install(t.Context(),
		OpenCodePackage{Version: "2.4.2", Target: "linux-x64-baseline", Scope: "@opencode", Binary: "opencode"}, filepath.Join(t.TempDir(), "opencode"))
	if err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("got %v", err)
	}
}

func TestEveryPlatformHasAnOpenCodeTarget(t *testing.T) {
	for _, p := range [][2]string{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"}} {
		if _, ok := OpenCodeTarget(p[0], p[1]); !ok {
			t.Errorf("no target for %s/%s", p[0], p[1])
		}
	}
	if _, ok := OpenCodeTarget("windows", "amd64"); ok {
		t.Error("a target for windows")
	}
}

func TestTheCheckIsCachedAndAFailureCountsAsAnAnswer(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	if c := ReadChecked(dir); c.Fresh(now) {
		t.Fatal("a cache never written is fresh")
	}
	got := Refresh(t.Context(), redirecting(t, http.StatusFound, "/jimutt/spov/releases/tag/v0.11.1"), dir, now, time.Second)
	if got.Latest != "0.11.1" {
		t.Fatalf("refreshed %+v", got)
	}
	c := ReadChecked(dir)
	if c.Latest != "0.11.1" || !c.Fresh(now.Add(23*time.Hour)) || c.Fresh(now.Add(24*time.Hour)) {
		t.Errorf("read back %+v", c)
	}
	if v, ok := c.Newer("0.11.0"); !ok || v != "0.11.1" {
		t.Errorf("Newer(0.11.0) = %q, %v", v, ok)
	}
	for _, current := range []string{"0.11.1", "0.12.0"} {
		if _, ok := c.Newer(current); ok {
			t.Errorf("Newer(%s) said yes", current)
		}
	}
	if !c.Fresh(now) || c.Fresh(now.Add(-time.Minute)) {
		t.Error("a time in the future is not expired")
	}

	failed := Refresh(t.Context(), Releases{Base: "http://127.0.0.1:1/releases"}, dir, now, time.Second)
	if failed.Latest != "0.11.1" || !ReadChecked(dir).Fresh(now) {
		t.Errorf("a failed check was not kept: %+v", ReadChecked(dir))
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("left %v", entries)
	}
	if err := os.WriteFile(filepath.Join(dir, CheckFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c := ReadChecked(dir); !c.At.IsZero() {
		t.Errorf("a broken cache read as %+v", c)
	}
}

func TestAFailedCheckKeepsTheKnownReleaseAndAGivenUpOneIsNotKept(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	Refresh(t.Context(), redirecting(t, http.StatusFound, "/jimutt/spov/releases/tag/v0.11.2"), dir, now, time.Second)

	offline := Releases{Base: "http://127.0.0.1:1/releases"}
	later := now.Add(25 * time.Hour)
	if got := Refresh(t.Context(), offline, dir, later, time.Second); got.Latest != "0.11.2" || !got.At.Equal(later) {
		t.Errorf("a failed check: %+v", got)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	evenLater := later.Add(25 * time.Hour)
	Refresh(ctx, offline, dir, evenLater, time.Second)
	if got := ReadChecked(dir); !got.At.Equal(later) {
		t.Errorf("a check the caller gave up on was written: %+v", got)
	}
}
