package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/prep"
)

// targetsOf decodes a credentials listing's targets.
func targetsOf(t *testing.T, f *apiFixture) []CredentialTarget {
	t.Helper()
	resp, body := f.do(http.MethodGet, "/api/v1/me/credentials", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET = %d: %s", resp.StatusCode, body)
	}
	var out struct {
		Targets []CredentialTarget `json:"targets"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	return out.Targets
}

func targetFor(t *testing.T, targets []CredentialTarget, key string) CredentialTarget {
	t.Helper()
	i := slices.IndexFunc(targets, func(tg CredentialTarget) bool { return tg.Platform == key })
	if i < 0 {
		t.Fatalf("no target %s in %+v", key, targets)
	}
	return targets[i]
}

// The listing names each configured forge, in the configuration's
// order and keyed as a store is, then each provider variable spov
// forwards, one per variable; a forge is checked when stored and a
// provider key is not.
//
// @decision(DL-222)
func TestTheListingNamesEveryTarget(t *testing.T) {
	f := credFixture(t, &fakeVerifier{as: "alice"})
	targets := targetsOf(t, f)

	var forges []string
	for _, tg := range targets {
		if tg.Kind == TargetForge {
			forges = append(forges, tg.Platform)
		}
	}
	if want := []string{"github", "forgejo:codefloe.com", "gitlab:gitlab.com", "gitlab:gitlab.example.com"}; !slices.Equal(forges, want) {
		t.Errorf("forges = %v, want %v", forges, want)
	}
	cf := targetFor(t, targets, "forgejo:codefloe.com")
	if cf.Forge != "forgejo" || cf.Host != "codefloe.com" || cf.Name != "codefloe" || !cf.Checked || cf.Stored {
		t.Errorf("codefloe target = %+v", cf)
	}

	var vars []string
	for _, tg := range targets {
		if tg.Kind == TargetProvider {
			vars = append(vars, tg.Variable)
			if tg.Checked || tg.Platform != ProviderPlatform(tg.Variable) {
				t.Errorf("provider target = %+v", tg)
			}
		}
	}
	if !slices.Equal(vars, prep.ProviderKeyEnvs()) {
		t.Errorf("provider variables = %v, want %v", vars, prep.ProviderKeyEnvs())
	}
	if oc := targetFor(t, targets, "provider:OPENCODE_API_KEY"); !strings.Contains(oc.Name, " and ") {
		t.Errorf("a shared variable names one provider: %+v", oc)
	}
	if slices.IndexFunc(targets, func(tg CredentialTarget) bool { return tg.Kind == TargetForge }) != 0 {
		t.Error("the forges do not come first")
	}

	if resp, body := f.do(http.MethodPut, "/api/v1/me/credentials/github", map[string]string{"token": "github_pat_x"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT = %d: %s", resp.StatusCode, body)
	}
	if !targetFor(t, targetsOf(t, f), "github").Stored {
		t.Error("a stored credential's target does not say so")
	}
}

// A key no target names is refused before the platform is asked, naming
// the keys that are; one stored before keeps being listed and can be
// deleted.
//
// @decision(DL-223)
func TestAKeyThatIsNotATargetIsRefused(t *testing.T) {
	verifier := &fakeVerifier{as: "alice"}
	f := credFixture(t, verifier)
	for _, key := range []string{"forgejo:elsewhere.example", "provider:OPENROUTER_KEY_API_KEY", "gitea:gitea.com"} {
		resp, body := f.do(http.MethodPut, "/api/v1/me/credentials/"+key, map[string]string{"token": "t"})
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("PUT %s = %d, want 422: %s", key, resp.StatusCode, body)
			continue
		}
		if !strings.Contains(string(body), "not used on this server") || !strings.Contains(string(body), "forgejo:codefloe.com") {
			t.Errorf("PUT %s does not name the targets: %s", key, body)
		}
	}
	if len(verifier.seen) != 0 {
		t.Errorf("the platform was asked about a key that is not a target: %d times", len(verifier.seen))
	}

	// A credential stored before the rule, for a host since dropped
	// from the configuration, is still listed and deletable.
	ctx := context.Background()
	if err := f.srv.deps.Credentials.Put(ctx, "local", "local", "forgejo:gone.example", "x", Verified{}); err != nil {
		t.Fatal(err)
	}
	if held := storedKeys(t, mustGet(t, f)); !slices.Contains(held, "forgejo:gone.example") {
		t.Errorf("an older credential is no longer listed: %v", held)
	}
	if resp, body := f.do(http.MethodDelete, "/api/v1/me/credentials/forgejo:gone.example", nil); resp.StatusCode >= 300 {
		t.Errorf("DELETE = %d: %s", resp.StatusCode, body)
	}
}

func mustGet(t *testing.T, f *apiFixture) []byte {
	t.Helper()
	_, body := f.do(http.MethodGet, "/api/v1/me/credentials", nil)
	return body
}

// A target says when the caller already gets a credential for it: the
// organisation's tier for a forge, the deployment's key for a provider.
// A failure to read the tiers leaves the listing whole.
//
// @decision(DL-224)
func TestATargetSaysWhoProvidesIt(t *testing.T) {
	var policies []TierPolicy
	f := credFixture(t, &fakeVerifier{})
	f.srv.deps.ProviderKeys = map[string]string{"ANTHROPIC_API_KEY": "sk-deployment"}
	f.srv.svc.deps.UserForge = func(_ context.Context, _, _ string, p TierPolicy) (Forge, []PlatformTier, error) {
		policies = append(policies, p)
		return nil, []PlatformTier{{Platform: "github", Tier: TierOrg}, {Platform: "codefloe", Tier: TierNone}}, nil
	}
	targets := targetsOf(t, f)
	if got := targetFor(t, targets, "github").ProvidedBy; got != ProvidedByOrganisation {
		t.Errorf("github provided_by = %q", got)
	}
	if got := targetFor(t, targets, "forgejo:codefloe.com").ProvidedBy; got != "" {
		t.Errorf("codefloe provided_by = %q", got)
	}
	if got := targetFor(t, targets, "provider:ANTHROPIC_API_KEY").ProvidedBy; got != ProvidedByServer {
		t.Errorf("anthropic provided_by = %q", got)
	}
	if got := targetFor(t, targets, "provider:GROQ_API_KEY").ProvidedBy; got != "" {
		t.Errorf("groq provided_by = %q", got)
	}
	// The organisation's tier alone, so the caller's own credentials
	// are never opened for the listing.
	if len(policies) != 1 || policies[0].Only["codefloe"] != TierOrg || policies[0].Only["github"] != TierOrg || policies[0].Prefer != nil {
		t.Errorf("the tiers were read with %+v, want the organisation's tier only", policies)
	}

	f.srv.svc.deps.UserForge = func(context.Context, string, string, TierPolicy) (Forge, []PlatformTier, error) {
		return nil, nil, context.DeadlineExceeded
	}
	targets = targetsOf(t, f)
	if len(targets) == 0 || targetFor(t, targets, "github").ProvidedBy != "" {
		t.Errorf("a failed tier read did not leave the listing whole and unmarked: %+v", targets)
	}
}

// With an OpenCode sign-in, the console key's target says the sign-in
// provides it, also once its access token has expired, since a launch
// refreshes it.
//
// @decision(DL-224) @decision(DL-015)
func TestTheOpenCodeSignInProvidesItsKey(t *testing.T) {
	f := newConsoleFixture(t, true, func(d *Deps) {
		d.Credentials = &CredentialStore{Store: d.Store.Credentials(), Sealer: testSealer(t)}
	})
	if got := targetFor(t, targetsOf(t, f.apiFixture), "provider:"+prep.OpenCodeKeyEnv).ProvidedBy; got != "" {
		t.Errorf("before a sign-in provided_by = %q", got)
	}
	f.connect()
	if got := targetFor(t, targetsOf(t, f.apiFixture), "provider:"+prep.OpenCodeKeyEnv).ProvidedBy; got != ProvidedBySignIn {
		t.Errorf("after a sign-in provided_by = %q, want %q", got, ProvidedBySignIn)
	}
	f.clock.advance(24 * time.Hour)
	if got := targetFor(t, targetsOf(t, f.apiFixture), "provider:"+prep.OpenCodeKeyEnv).ProvidedBy; got != ProvidedBySignIn {
		t.Errorf("with an expired access token provided_by = %q, want %q", got, ProvidedBySignIn)
	}
}

// The CLI and the server name a platform's credential with one
// function.
//
// @decision(DL-222)
func TestCredentialPlatformOf(t *testing.T) {
	for _, c := range []struct {
		p    config.Platform
		want string
		ok   bool
	}{
		{config.Platform{Kind: config.KindGitHub}, "github", true},
		{config.Platform{Kind: config.KindGitLab}, "gitlab:gitlab.com", true},
		{config.Platform{Kind: config.KindForgejo, BaseURL: "https://Codefloe.com/"}, "forgejo:codefloe.com", true},
		{config.Platform{Kind: config.KindGitea}, "", false},
	} {
		got, ok := CredentialPlatformOf(c.p)
		if got != c.want || ok != c.ok {
			t.Errorf("CredentialPlatformOf(%+v) = %q, %v; want %q, %v", c.p, got, ok, c.want, c.ok)
		}
	}
}

// A server that cannot store a credential (no encryption key here; a
// local server likewise) lists its targets bare: nothing checked,
// stored or provided.
//
// @decision(DL-222)
func TestAServerThatCannotStoreListsBareTargets(t *testing.T) {
	f := newAPIFixtureWith(t, func(d *Deps) {
		d.Verifier = &fakeVerifier{}
		d.ProviderKeys = map[string]string{"ANTHROPIC_API_KEY": "sk-deployment"}
	})
	targets := targetsOf(t, f)
	if len(targets) == 0 {
		t.Fatal("no targets")
	}
	for _, tg := range targets {
		if tg.Checked || tg.Stored || tg.ProvidedBy != "" {
			t.Errorf("target on a server that cannot store = %+v", tg)
		}
	}
}

// Two platforms on one key are one target naming both, provided by the
// organisation only when it provides for both.
//
// @decision(DL-222) @decision(DL-224)
func TestPlatformsSharingAKeyAreOneTarget(t *testing.T) {
	f := credFixture(t, &fakeVerifier{})
	f.srv.deps.CredentialPlatforms = []config.Platform{
		{Name: "public", Kind: config.KindGitHub},
		{Name: "enterprise", Kind: config.KindGitHub},
	}
	org := map[string]Tier{"public": TierOrg, "enterprise": TierNone}
	f.srv.svc.deps.UserForge = func(context.Context, string, string, TierPolicy) (Forge, []PlatformTier, error) {
		var tiers []PlatformTier
		for name, tier := range org {
			tiers = append(tiers, PlatformTier{Platform: name, Tier: tier})
		}
		return nil, tiers, nil
	}
	targets := targetsOf(t, f)
	gh := targetFor(t, targets, "github")
	if gh.Name != "public and enterprise" || gh.ProvidedBy != "" {
		t.Errorf("shared target = %+v", gh)
	}
	if n := len(slices.DeleteFunc(targets, func(tg CredentialTarget) bool { return tg.Kind != TargetForge })); n != 1 {
		t.Errorf("%d forge targets, want 1", n)
	}
	org["enterprise"] = TierOrg
	if got := targetFor(t, targetsOf(t, f), "github").ProvidedBy; got != ProvidedByOrganisation {
		t.Errorf("provided_by with both on the organisation = %q", got)
	}
}

// A key written in another case is the target it canonicalises to.
//
// @decision(DL-223)
func TestATargetIsMatchedInItsCanonicalForm(t *testing.T) {
	f := credFixture(t, &fakeVerifier{})
	for _, key := range []string{"FORGEJO:CodeFloe.com", "provider:anthropic_api_key", "GitHub"} {
		if resp, body := f.do(http.MethodPut, "/api/v1/me/credentials/"+key, map[string]string{"token": "t"}); resp.StatusCode != http.StatusOK {
			t.Errorf("PUT %s = %d: %s", key, resp.StatusCode, body)
		}
	}
}
