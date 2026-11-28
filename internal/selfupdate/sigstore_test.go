package selfupdate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/testing/ca"
)

func readFixture(t *testing.T, parts ...string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(append([]string{"testdata"}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func realRelease(t *testing.T) (root.TrustedMaterial, *bundle.Bundle, []byte) {
	t.Helper()
	trusted, err := root.NewTrustedRootFromJSON(readFixture(t, "trusted_root.json"))
	if err != nil {
		t.Fatal(err)
	}
	var b bundle.Bundle
	if err := b.UnmarshalJSON(readFixture(t, "v0.10.2", BundleFile)); err != nil {
		t.Fatal(err)
	}
	return trusted, &b, readFixture(t, "v0.10.2", ChecksumsFile)
}

// The real release's bundle verifies under the policy an update uses,
// so a change to how releases are signed shows here first.
func TestTheReleasedBundleVerifies(t *testing.T) {
	trusted, b, checksums := realRelease(t)
	if err := verifyEntity(trusted, b, checksums, "0.10.2", true); err != nil {
		t.Fatalf("v0.10.2's own bundle does not verify: %v", err)
	}
}

func TestTheReleasedBundleVouchesForItsOwnTagAndFileOnly(t *testing.T) {
	trusted, b, checksums := realRelease(t)
	if err := verifyEntity(trusted, b, checksums, "0.10.1", true); err == nil {
		t.Error("v0.10.2's signature verified as v0.10.1's")
	}
	forged := []byte(strings.Replace(string(checksums), "8858318f", "00000000", 1))
	if err := verifyEntity(trusted, b, forged, "0.10.2", true); err == nil {
		t.Error("an altered checksums file verified")
	}
}

func TestOnlyTheReleaseWorkflowAtTheTagIsTrusted(t *testing.T) {
	vs, err := ca.NewVirtualSigstore()
	if err != nil {
		t.Fatal(err)
	}
	checksums := []byte("abc  spov_1.2.3_linux_amd64.tar.gz\n")
	sign := func(identity, issuer string) error {
		t.Helper()
		entity, err := vs.Sign(identity, issuer, checksums)
		if err != nil {
			t.Fatal(err)
		}
		return verifyEntity(vs, entity, checksums, "1.2.3", false)
	}
	if err := sign(Identity("1.2.3"), Issuer); err != nil {
		t.Fatalf("the release workflow's signature at the tag: %v", err)
	}
	for name, id := range map[string][2]string{
		"another tag":      {Identity("1.2.4"), Issuer},
		"a branch":         {"https://github.com/jimutt/spov/.github/workflows/release.yml@refs/heads/main", Issuer},
		"another workflow": {"https://github.com/jimutt/spov/.github/workflows/ci.yml@refs/tags/v1.2.3", Issuer},
		"a fork":           {"https://github.com/someone/spov/.github/workflows/release.yml@refs/tags/v1.2.3", Issuer},
		"another issuer":   {Identity("1.2.3"), "https://accounts.google.com"},
	} {
		if err := sign(id[0], id[1]); err == nil {
			t.Errorf("%s verified", name)
		}
	}
}

func TestABundleThatIsNotJSONIsRefusedBeforeTheTrustRoot(t *testing.T) {
	err := Sigstore{CacheDir: t.TempDir()}.Verify(t.Context(), []byte("x"), []byte("{"), "1.2.3")
	if err == nil || !strings.Contains(err.Error(), "reading the signature bundle") {
		t.Fatalf("got %v", err)
	}
}
