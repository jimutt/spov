package cli

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jimutt/spov/internal/config"
	"github.com/jimutt/spov/internal/credentials"
	"github.com/jimutt/spov/internal/server/client"
)

// reposEnv is an Env whose server answers the repository listing with
// body, and the query it was asked with.
func reposEnv(t *testing.T, status int, body string) (Env, *string) {
	t.Helper()
	query := new(string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos" {
			t.Errorf("asked for %s", r.URL.Path)
		}
		*query = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	f := newAPIFixtureWithConfig(t, `platforms:
  - name: gh
    kind: github
    prefer: shared
`)
	f.env.Client = client.New(srv.URL, "tok")
	return f.env, query
}

const twoTierRepos = `{"repos":[
 {"platform":"gh","owner":"acme","name":"older","private":true,"archived":false,"updated_at":"2025-01-02T00:00:00Z","via":["org"]},
 {"platform":"gh","owner":"acme","name":"api","private":true,"archived":false,"updated_at":"2026-01-02T00:00:00Z","via":["org"],"maybe_read_only":true},
 {"platform":"gh","owner":"acme","name":"old","private":false,"archived":true,"via":["user","org"]},
 {"platform":"gh","owner":"me","name":"mine","private":true,"archived":false,"via":["user"]}],
 "warnings":["cf: could not be listed"],"platforms":[{"platform":"gh","tier":"org"}]}`

// `spov repos` lists what a launch reaches under the config's prefer, in
// the server's order, and says what it left out: on stderr beside the
// table, in the body's warnings with --json.
//
// @decision(DL-289) @decision(DL-042)
func TestReposListsWhatALaunchReaches(t *testing.T) {
	env, query := reposEnv(t, http.StatusOK, twoTierRepos)
	out, errOut, err := runWith(t, env, "repos")
	if err != nil {
		t.Fatal(err)
	}
	if *query != "prefer_shared=gh" {
		t.Errorf("asked with %q; the config prefers the shared credential", *query)
	}
	api, old := strings.Index(out, "acme/api"), strings.Index(out, "acme/old")
	if older := strings.Index(out, "acme/older"); older < api || old < older {
		t.Errorf("not the most recently updated first:\n%s", out)
	}
	if api < 0 || old < api || strings.Contains(out, "me/mine") || !strings.Contains(out, "archived") {
		t.Errorf("the table:\n%s", out)
	}
	for _, want := range []string{"cf: could not be listed", "remove prefer: shared for gh"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr %q does not say %q", errOut, want)
		}
	}

	out, errOut, err = runWith(t, env, "repos", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var got repoListing
	decodeOnly(t, out, &got)
	if len(got.Repos) != 3 || got.Repos[0].MaybeReadOnly || len(got.Warnings) != 2 || len(got.Platforms) != 1 || errOut != "" {
		t.Errorf("--json printed %+v, stderr %q", got, errOut)
	}
}

// Nothing to list is an answer, a failed request is not.
//
// @decision(DL-289)
func TestReposWithNothingToList(t *testing.T) {
	env, _ := reposEnv(t, http.StatusOK, `{"repos":null}`)
	if out, _, err := runWith(t, env, "repos"); err != nil || out != "No repositories.\n" {
		t.Errorf("printed %q, %v", out, err)
	}
	if out, _, err := runWith(t, env, "repos", "--json"); err != nil || !strings.Contains(out, `"repos": []`) {
		t.Errorf("--json printed %q, %v", out, err)
	}
	env, _ = reposEnv(t, http.StatusInternalServerError, `{"title":"no","detail":"the forge is away"}`)
	if out, _, err := runWith(t, env, "repos", "--json"); err == nil || out != "" || !strings.Contains(err.Error(), "listing repositories") {
		t.Errorf("a failed listing printed %q, %v", out, err)
	}
}

// Completion takes an older listing, since it has a second; what prints
// the list, once, does not. A synced launch on a hosted server asks for
// the tiers alone.
//
// @decision(DL-296) @decision(DL-295)
func TestWhoTakesAnOlderRepositoryListing(t *testing.T) {
	env, query := reposEnv(t, http.StatusOK, twoTierRepos)
	if got := completions(t, env, "fly", "--repo", "acme/a"); len(got) != 1 {
		t.Errorf("--repo offers %v", got)
	}
	if *query != "prefer_shared=gh&stale=true" {
		t.Errorf("completion asked with %q", *query)
	}

	env.ServerURL = "https://spov.example"
	res, err := env.config()
	if err != nil {
		t.Fatal(err)
	}
	if !env.hasPlatformCredential(t.Context(), env.Client, res.Config, "gh") {
		t.Error("the organisation's credential was not seen")
	}
	if *query != "prefer_shared=gh&tiers_only=true" {
		t.Errorf("a synced launch asked with %q", *query)
	}
}

// A local server's listing is kept under this name, so each credential
// change is another one.
//
// @decision(DL-295)
func TestTheCredentialNameChangesWithEachCredential(t *testing.T) {
	tokens := map[string]string{"gh": "one", "cf": "two"}
	env := &Env{PlatformToken: func(_ context.Context, p config.Platform) (string, error) {
		if tokens[p.Name] == "" {
			return "", credentials.ErrNotFound
		}
		return tokens[p.Name], nil
	}}
	forge := &configForge{env: env, cfg: config.Config{Platforms: []config.Platform{{Name: "gh"}, {Name: "cf"}}}}
	seen := map[string]bool{}
	name := func(what string) {
		t.Helper()
		n := forge.CredentialName(t.Context())
		if seen[n] || n != forge.CredentialName(t.Context()) || strings.Contains(n, "one") {
			t.Errorf("%s: the name is %s", what, n)
		}
		seen[n] = true
	}
	name("both")
	tokens["gh"] = "other"
	name("a changed one")
	tokens["gh"] = ""
	name("a removed one")
	tokens["cf"], tokens["gh"] = "", "two"
	name("one moved to the other platform")
}
