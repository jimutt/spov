package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type tarEntry struct {
	name string
	body string
	kind byte
}

func tarGz(t *testing.T, entries ...tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		kind := e.kind
		if kind == 0 {
			kind = tar.TypeReg
		}
		hdr := &tar.Header{Name: e.name, Mode: 0o755, Size: int64(len(e.body)), Typeflag: kind}
		if kind != tar.TypeReg {
			hdr.Size, hdr.Linkname = 0, "/etc/passwd"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body[:hdr.Size])); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// fakeRelease serves one release's files under /releases, and records
// what was asked for.
type fakeRelease struct {
	srv   *httptest.Server
	mu    sync.Mutex
	files map[string][]byte
	asked []string
}

func newFakeRelease(t *testing.T, version string, archive []byte) *fakeRelease {
	t.Helper()
	sum := sha256.Sum256(archive)
	name := ArchiveName(version, "linux", "amd64")
	f := &fakeRelease{files: map[string][]byte{
		ChecksumsFile: fmt.Appendf(nil, "%s  %s\n", hex.EncodeToString(sum[:]), name),
		BundleFile:    []byte(`{"signed":"` + version + `"}`),
		name:          archive,
	}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked = append(f.asked, r.URL.Path)
		prefix := "/releases/download/v" + version + "/"
		body, ok := f.files[strings.TrimPrefix(r.URL.Path, prefix)]
		if !strings.HasPrefix(r.URL.Path, prefix) || !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRelease) releases() Releases { return Releases{Base: f.srv.URL + "/releases"} }

func (f *fakeRelease) requested(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.asked {
		if strings.HasSuffix(p, "/"+name) {
			return true
		}
	}
	return false
}

// verifierFunc is a Verifier a test decides.
type verifierFunc func(checksums, bundle []byte, version string) error

func (v verifierFunc) Verify(_ context.Context, checksums, bundle []byte, version string) error {
	return v(checksums, bundle, version)
}

func acceptAll(t *testing.T) Verifier {
	return verifierFunc(func(_, bundle []byte, version string) error {
		if !bytes.Contains(bundle, []byte(version)) {
			t.Errorf("the bundle for %s was not the one asked for: %s", version, bundle)
		}
		return nil
	})
}

func TestAReleaseIsFetchedVerifiedAndUnpacked(t *testing.T) {
	archive := tarGz(t, tarEntry{name: "README.md", body: "read me"}, tarEntry{name: "spov", body: "#!/bin/sh\necho new\n"})
	rel := newFakeRelease(t, "1.2.3", archive)
	dir := t.TempDir()
	got, err := Fetch{Releases: rel.releases(), Verifier: acceptAll(t), GOOS: "linux", GOARCH: "amd64"}.Binary(t.Context(), "1.2.3", dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(got)
	if err != nil || string(raw) != "#!/bin/sh\necho new\n" {
		t.Fatalf("unpacked %q, %v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "README.md")); !errors.Is(err, os.ErrNotExist) {
		t.Error("an entry other than spov was unpacked")
	}
}

func TestNothingIsDownloadedOrUnpackedPastAFailedSignature(t *testing.T) {
	rel := newFakeRelease(t, "1.2.3", tarGz(t, tarEntry{name: "spov", body: "x"}))
	refuse := verifierFunc(func([]byte, []byte, string) error { return errors.New("no") })
	dir := t.TempDir()
	_, err := Fetch{Releases: rel.releases(), Verifier: refuse, GOOS: "linux", GOARCH: "amd64"}.Binary(t.Context(), "1.2.3", dir)
	if err == nil || !strings.Contains(err.Error(), "signature does not verify") {
		t.Fatalf("got %v", err)
	}
	if rel.requested(ArchiveName("1.2.3", "linux", "amd64")) {
		t.Error("the archive was downloaded before the signature was checked")
	}
	if _, err := os.Stat(filepath.Join(dir, "spov")); !errors.Is(err, os.ErrNotExist) {
		t.Error("spov was unpacked")
	}
}

func TestAnArchiveThatDoesNotMatchItsChecksumIsNeverUnpacked(t *testing.T) {
	rel := newFakeRelease(t, "1.2.3", tarGz(t, tarEntry{name: "spov", body: "x"}))
	rel.files[ArchiveName("1.2.3", "linux", "amd64")] = tarGz(t, tarEntry{name: "spov", body: "evil"})
	dir := t.TempDir()
	_, err := Fetch{Releases: rel.releases(), Verifier: acceptAll(t), GOOS: "linux", GOARCH: "amd64"}.Binary(t.Context(), "1.2.3", dir)
	if err == nil || !strings.Contains(err.Error(), "does not match its checksum") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "spov")); !errors.Is(err, os.ErrNotExist) {
		t.Error("spov was unpacked")
	}
}

func TestAnArchiveMustHoldASpovThatIsARegularFile(t *testing.T) {
	for name, archive := range map[string][]byte{
		"no spov":   tarGz(t, tarEntry{name: "other", body: "x"}),
		"a symlink": tarGz(t, tarEntry{name: "spov", kind: tar.TypeSymlink}),
		"not gzip":  []byte("plain"),
	} {
		t.Run(name, func(t *testing.T) {
			rel := newFakeRelease(t, "1.2.3", archive)
			_, err := Fetch{Releases: rel.releases(), Verifier: acceptAll(t), GOOS: "linux", GOARCH: "amd64"}.Binary(t.Context(), "1.2.3", t.TempDir())
			if err == nil || !strings.Contains(err.Error(), "unpacking") {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestAPlatformTheReleaseLacksIsNamed(t *testing.T) {
	rel := newFakeRelease(t, "1.2.3", tarGz(t, tarEntry{name: "spov", body: "x"}))
	_, err := Fetch{Releases: rel.releases(), Verifier: acceptAll(t), GOOS: "plan9", GOARCH: "386"}.Binary(t.Context(), "1.2.3", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "spov_1.2.3_plan9_386.tar.gz") {
		t.Fatalf("got %v", err)
	}
}

func TestAChecksumsFileOverItsBoundIsRefused(t *testing.T) {
	rel := newFakeRelease(t, "1.2.3", tarGz(t, tarEntry{name: "spov", body: "x"}))
	rel.files[ChecksumsFile] = bytes.Repeat([]byte("a"), MaxChecksumsBytes+1)
	_, err := Fetch{Releases: rel.releases(), Verifier: acceptAll(t), GOOS: "linux", GOARCH: "amd64"}.Binary(t.Context(), "1.2.3", t.TempDir())
	if !errors.Is(err, errTooLarge) {
		t.Fatalf("got %v", err)
	}
}

func TestAVersionOutsideTheRuleIsNeverFetched(t *testing.T) {
	rel := newFakeRelease(t, "1.2.3", nil)
	_, err := Fetch{Releases: rel.releases(), Verifier: acceptAll(t), GOOS: "linux", GOARCH: "amd64"}.Binary(t.Context(), "1.2.3/../x", t.TempDir())
	if err == nil || len(rel.asked) != 0 {
		t.Fatalf("got %v after %v", err, rel.asked)
	}
}

func TestTheWorkDirectoryIsBesideTheBinaryAndStaleOnesGo(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "spov")
	stale, fresh := filepath.Join(dir, workPrefix+"old"), filepath.Join(dir, workPrefix+"new")
	for _, d := range []string{stale, fresh} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	if err := os.Chtimes(stale, now.Add(-25*time.Hour), now.Add(-25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	work, err := WorkDir(target, now)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(work) != dir {
		t.Errorf("work directory %s is not beside %s", work, target)
	}
	if info, err := os.Stat(work); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("work directory mode: %v %v", info, err)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Error("a day-old work directory was kept")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error("a recent work directory was removed")
	}
}

func TestAnUnwritableDirectoryIsNamed(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	_, err := WorkDir(filepath.Join(dir, "spov"), time.Now())
	if !errors.Is(err, ErrUnwritable) || !strings.Contains(err.Error(), dir) {
		t.Fatalf("got %v", err)
	}
}

func TestTheSwapReplacesALinksTargetAndKeepsTheLink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real-spov")
	link := filepath.Join(dir, "spov")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(link)
	if err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(dir, "new")
	if err := os.WriteFile(fresh, []byte("new"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Swap(fresh, resolved); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(link); string(raw) != "new" {
		t.Errorf("the link reads %q", raw)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced")
	}
	if info, _ := os.Stat(target); info.Mode().Perm() != 0o755 {
		t.Errorf("mode %v", info.Mode())
	}
}

func TestACaskroomPathIsHomebrews(t *testing.T) {
	for path, want := range map[string]bool{
		"/opt/homebrew/Caskroom/spov/0.10.2/spov":              true,
		"/home/linuxbrew/.linuxbrew/Caskroom/spov/0.10.2/spov": true,
		"/home/me/.local/bin/spov":                             false,
		"/home/me/Caskroomish/spov":                            false,
	} {
		if got := FromHomebrew(path); got != want {
			t.Errorf("FromHomebrew(%s) = %v", path, got)
		}
	}
}
