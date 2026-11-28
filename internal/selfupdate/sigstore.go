package selfupdate

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/sigstore/sigstore-go/pkg/verify"
	"github.com/theupdateframework/go-tuf/v2/metadata/fetcher"
)

// The signer a release's checksums must name: the release workflow, run
// by GitHub Actions at the release's own tag.
//
// @decision(DL-199) @decision(DL-079)
const (
	Issuer         = "https://token.actions.githubusercontent.com"
	identityPrefix = "https://github.com/jimutt/spov/.github/workflows/release.yml@refs/tags/v"
	// TrustRootTimeout bounds each request of the trust root's fetch.
	TrustRootTimeout = 30 * time.Second
	// TrustRootHost is where the public-good trust root is fetched.
	TrustRootHost = "tuf-repo-cdn.sigstore.dev"
)

// Identity is the certificate identity a version's signature must carry.
func Identity(version string) string { return identityPrefix + version }

// Sigstore verifies a release's checksums with sigstore-go against the
// public-good trust root, fetched over TUF.
//
// @decision(DL-199)
type Sigstore struct {
	// CacheDir keeps the TUF metadata between runs.
	CacheDir string
	// UserAgent names spov in the trust root's requests.
	UserAgent string
}

// Verify checks bundle against checksums under the release workflow's
// identity at version's tag.
func (s Sigstore) Verify(ctx context.Context, checksums, bundleJSON []byte, version string) error {
	var b bundle.Bundle
	if err := b.UnmarshalJSON(bundleJSON); err != nil {
		return fmt.Errorf("reading the signature bundle: %w", err)
	}
	trusted, err := s.trustRoot(ctx)
	if err != nil {
		return fmt.Errorf("fetching Sigstore's trust root from %s: %w", TrustRootHost, err)
	}
	return verifyEntity(trusted, &b, checksums, version, true)
}

func (s Sigstore) trustRoot(ctx context.Context) (root.TrustedMaterial, error) {
	f := fetcher.NewDefaultFetcher()
	f.SetHTTPClient(&http.Client{Timeout: TrustRootTimeout})
	if s.UserAgent != "" {
		f.SetHTTPUserAgent(s.UserAgent)
	}
	opts := tuf.DefaultOptions().WithCachePath(s.CacheDir).WithFetcher(f).WithContext(ctx)
	client, err := tuf.New(opts)
	if err != nil {
		return nil, err
	}
	return root.GetTrustedRoot(client)
}

// verifyEntity is the policy: the artifact is checksums, the identity
// the release workflow at version's tag, and the signature must be in a
// transparency log, with a certificate timestamp, at an observed time.
// A Rekor v1 entry's integrated time or a timestamp authority's both
// count as observed. sct is off only for a test's virtual Sigstore,
// which issues none; Verify, the only caller outside tests, always
// passes true.
func verifyEntity(trusted root.TrustedMaterial, entity verify.SignedEntity, checksums []byte, version string, sct bool) error {
	opts := []verify.VerifierOption{verify.WithTransparencyLog(1), verify.WithObserverTimestamps(1)}
	if sct {
		opts = append(opts, verify.WithSignedCertificateTimestamps(1))
	}
	v, err := verify.NewVerifier(trusted, opts...)
	if err != nil {
		return err
	}
	id, err := verify.NewShortCertificateIdentity(Issuer, "", Identity(version), "")
	if err != nil {
		return err
	}
	_, err = v.Verify(entity, verify.NewPolicy(verify.WithArtifact(bytes.NewReader(checksums)), verify.WithCertificateIdentity(id)))
	return err
}
