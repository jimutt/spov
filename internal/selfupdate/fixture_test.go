package selfupdate

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestWriteTheTrustRootFixture fetches the public-good trust root over
// TUF, as an update does, and writes it to testdata, so the real
// release's bundle is checked offline. Run it with
// SPOV_WRITE_TRUST_ROOT=1 when Sigstore rotates a key.
//
// @decision(DL-199)
func TestWriteTheTrustRootFixture(t *testing.T) {
	if os.Getenv("SPOV_WRITE_TRUST_ROOT") != "1" {
		t.Skip("set SPOV_WRITE_TRUST_ROOT=1 to fetch the trust root")
	}
	trusted, err := Sigstore{CacheDir: t.TempDir()}.trustRoot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.MarshalIndent(trusted, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("testdata", "trusted_root.json"), append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}
