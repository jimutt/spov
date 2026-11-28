package selfupdate

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The bounds on what a release may make spov download or write.
//
// @decision(DL-199)
const (
	MaxChecksumsBytes = 64 << 10
	MaxBundleBytes    = 1 << 20
	MaxArchiveBytes   = 200 << 20
	MaxBinaryBytes    = 300 << 20
	// SmallFileTimeout bounds the whole of a checksums or bundle
	// download, ArchiveTimeout the archive's.
	SmallFileTimeout = time.Minute
	ArchiveTimeout   = 10 * time.Minute
)

// The release's files beside its archives.
const (
	ChecksumsFile = "checksums.txt"
	BundleFile    = "checksums.txt.sigstore.json"
)

// Verifier checks that checksums.txt is the one the release workflow
// signed at the tag of version.
type Verifier interface {
	Verify(ctx context.Context, checksums, bundle []byte, version string) error
}

// Fetch downloads and verifies one release's binary for a platform.
type Fetch struct {
	Releases Releases
	Verifier Verifier
	GOOS     string
	GOARCH   string
}

// ArchiveName is the release archive goreleaser names for a platform.
func ArchiveName(version, goos, goarch string) string {
	return fmt.Sprintf("spov_%s_%s_%s.tar.gz", version, goos, goarch)
}

// Binary downloads version's files into dir, verifies them in the
// order they vouch for each other, and unpacks the archive's spov entry
// into dir. It answers the unpacked binary's path. Nothing is unpacked
// before the signature and the checksum are checked.
//
// @decision(DL-199)
func (f Fetch) Binary(ctx context.Context, version, dir string) (string, error) {
	if !ValidVersion(version) {
		return "", fmt.Errorf("%q is not a version of the form N.N.N or N.N.N-prerelease", version)
	}
	checksums, err := f.Releases.small(ctx, version, ChecksumsFile, dir, MaxChecksumsBytes)
	if err != nil {
		return "", err
	}
	bundle, err := f.Releases.small(ctx, version, BundleFile, dir, MaxBundleBytes)
	if err != nil {
		return "", err
	}
	if err := f.Verifier.Verify(ctx, checksums, bundle, version); err != nil {
		return "", fmt.Errorf("the release's signature does not verify, so nothing was installed: %w", err)
	}
	name := ArchiveName(version, f.GOOS, f.GOARCH)
	want, err := checksumOf(checksums, name)
	if err != nil {
		return "", err
	}
	archive := filepath.Join(dir, name)
	actx, cancel := context.WithTimeout(ctx, ArchiveTimeout)
	defer cancel()
	if err := f.Releases.download(actx, f.Releases.asset(version, name), archive, MaxArchiveBytes); err != nil {
		return "", err
	}
	return unpackVerified(archive, want, filepath.Join(dir, "spov"))
}

// small downloads one of the release's small files and reads it back.
func (r Releases) small(ctx context.Context, version, name, dir string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, SmallFileTimeout)
	defer cancel()
	path := filepath.Join(dir, name)
	if err := r.download(ctx, r.asset(version, name), path, limit); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// errTooLarge is a download or an entry over its bound.
var errTooLarge = errors.New("is larger than spov accepts")

// download writes url's body to a new file at path, refusing a body
// over limit.
func (r Releases) download(ctx context.Context, url, path string, limit int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := r.client().Do(req)
	if err != nil {
		return fmt.Errorf("downloading %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("downloading %s: %s", url, resp.Status)
	}
	if resp.ContentLength > limit {
		return fmt.Errorf("%s %w (%d bytes)", url, errTooLarge, limit)
	}
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(resp.Body, limit+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
		return fmt.Errorf("downloading %s: %w", url, err)
	case n > limit:
		return fmt.Errorf("%s %w (%d bytes)", url, errTooLarge, limit)
	}
	return nil
}

// checksumOf is the SHA-256 checksums.txt names for a file.
func checksumOf(checksums []byte, name string) ([]byte, error) {
	sc := bufio.NewScanner(bytes.NewReader(checksums))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 2 || fields[1] != name {
			continue
		}
		sum, err := hex.DecodeString(fields[0])
		if err != nil || len(sum) != sha256.Size {
			return nil, fmt.Errorf("the release's checksums name %s with a malformed checksum", name)
		}
		return sum, nil
	}
	return nil, fmt.Errorf("the release has no %s; it may not be built for this platform", name)
}

// unpackVerified hashes the archive and, from the same open file, writes
// its spov entry to dest once the hash matches want.
func unpackVerified(archive string, want []byte, dest string) (string, error) {
	f, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	if !bytes.Equal(h.Sum(nil), want) {
		return "", fmt.Errorf("%s does not match its checksum, so nothing was installed", filepath.Base(archive))
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if err := unpackEntry(f, "spov", dest, MaxBinaryBytes); err != nil {
		return "", fmt.Errorf("unpacking %s: %w", filepath.Base(archive), err)
	}
	return dest, nil
}

// writeNew writes r to a file that must not exist yet, synced to disk.
func writeNew(path string, r io.Reader, mode fs.FileMode) error {
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, r)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}
