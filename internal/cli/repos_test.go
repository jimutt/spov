package cli

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
