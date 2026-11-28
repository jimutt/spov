package selfupdate

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultRegistry is npm's registry, where OpenCode's builds are
// published.
const DefaultRegistry = "https://registry.npmjs.org"

// The bounds on an OpenCode client download.
//
// @decision(DL-200)
const (
	maxPackageMetadata = 1 << 20
	// OpenCode 2.4.2's package is 124 MiB and its binary 263 MiB; the
	// bounds leave room for its growth.
	maxPackageBytes   = 1 << 30
	maxOpenCodeBinary = 1 << 30
)

// OpenCodeTarget is the npm target of OpenCode's build for a platform,
// as install.sh chooses it.
//
// @decision(DL-200)
func OpenCodeTarget(goos, goarch string) (string, bool) {
	switch goos + "/" + goarch {
	case "linux/amd64":
		return "linux-x64-baseline", true
	case "linux/arm64":
		return "linux-arm64", true
	case "darwin/amd64":
		return "darwin-x64", true
	case "darwin/arm64":
		return "darwin-arm64", true
	}
	return "", false
}

// OpenCodePackage is one build of OpenCode on npm.
type OpenCodePackage struct {
	Version string
	Target  string
	// Scope is the npm scope of its platform packages, Binary the
	// binary's name inside them.
	Scope  string
	Binary string
	// Integrity is the dist.integrity spov recorded for it. Empty means
	// none is recorded, and npm's own is used.
	Integrity string
}

// OpenCodeInstaller downloads OpenCode's builds from npm.
type OpenCodeInstaller struct {
	// Registry is npm's address; empty means DefaultRegistry.
	Registry string
	HTTP     *http.Client
}

// Install downloads pkg, checks it against its integrity, and writes
// only its binary to dest. It reports whether the integrity checked was
// npm's own rather than one spov records.
//
// @decision(DL-200)
func (o OpenCodeInstaller) Install(ctx context.Context, pkg OpenCodePackage, dest string) (bool, error) {
	if !ValidVersion(pkg.Version) {
		return false, fmt.Errorf("%q is not a version of the form N.N.N or N.N.N-prerelease", pkg.Version)
	}
	registry := strings.TrimRight(o.Registry, "/")
	if registry == "" {
		registry = DefaultRegistry
	}
	reg, err := url.Parse(registry)
	if err != nil {
		return false, err
	}
	client := o.HTTP
	if client == nil {
		client = NewHTTPClient()
	}
	name := pkg.Scope + "/cli-" + pkg.Target
	meta, err := packageMetadata(ctx, client, registry+"/"+url.PathEscape(name)+"/"+pkg.Version)
	if err != nil {
		return false, fmt.Errorf("reading %s@%s from npm: %w", name, pkg.Version, err)
	}
	tarball, err := url.Parse(meta.Dist.Tarball)
	if err != nil || tarball.Scheme != reg.Scheme || tarball.Host != reg.Host {
		return false, fmt.Errorf("npm names a download for %s@%s outside %s", name, pkg.Version, registry)
	}
	integrity, published := pkg.Integrity, pkg.Integrity == ""
	if published {
		integrity = meta.Dist.Integrity
	}
	want, ok := strings.CutPrefix(integrity, "sha512-")
	if !ok {
		return false, fmt.Errorf("no sha512 integrity for %s@%s", name, pkg.Version)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return false, err
	}
	removeStale(filepath.Dir(dest), ".opencode-", time.Now())
	work, err := os.MkdirTemp(filepath.Dir(dest), ".opencode-*")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.RemoveAll(work) }()
	tgz := filepath.Join(work, "package.tgz")
	actx, cancel := context.WithTimeout(ctx, ArchiveTimeout)
	defer cancel()
	if err := (Releases{HTTP: client}).download(actx, tarball.String(), tgz, maxPackageBytes); err != nil {
		return false, err
	}
	f, err := os.Open(tgz)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	h := sha512.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	if base64.StdEncoding.EncodeToString(h.Sum(nil)) != want {
		return false, fmt.Errorf("the download of %s@%s does not match its integrity, so it was not installed", name, pkg.Version)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	bin := filepath.Join(work, pkg.Binary)
	if err := unpackEntry(f, "package/bin/"+pkg.Binary, bin, maxOpenCodeBinary); err != nil {
		return false, fmt.Errorf("unpacking %s@%s: %w", name, pkg.Version, err)
	}
	if err := os.Chmod(bin, 0o755); err != nil {
		return false, err
	}
	return published, os.Rename(bin, dest)
}

type npmVersion struct {
	Dist struct {
		Tarball   string `json:"tarball"`
		Integrity string `json:"integrity"`
	} `json:"dist"`
}

func packageMetadata(ctx context.Context, client *http.Client, u string) (npmVersion, error) {
	var meta npmVersion
	ctx, cancel := context.WithTimeout(ctx, SmallFileTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return meta, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return meta, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return meta, errors.New(resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxPackageMetadata+1))
	if err != nil {
		return meta, err
	}
	if len(raw) > maxPackageMetadata {
		return meta, errors.New("its metadata is larger than spov accepts")
	}
	return meta, json.Unmarshal(raw, &meta)
}

// unpackEntry writes the tar.gz's entry at name ("./" aside), a regular
// file of at most max bytes, to dest.
func unpackEntry(r io.Reader, name, dest string, max int64) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("the package has no %s", name)
		}
		if err != nil {
			return err
		}
		if strings.TrimPrefix(hdr.Name, "./") != name {
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("%s is not a regular file", name)
		}
		if hdr.Size > max {
			return fmt.Errorf("%s %w (%d bytes)", name, errTooLarge, max)
		}
		return writeNew(dest, io.LimitReader(tr, hdr.Size), 0o700)
	}
}
