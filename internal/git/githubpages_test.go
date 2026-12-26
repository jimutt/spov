package git

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// pagedRepos serves n repositories by page with GitHub's Link header, and
// reports how many pages were asked for and the most at one time. A page
// numbered fail answers 502.
func pagedRepos(t *testing.T, n, fail int) (p *GitHubPAT, asked, most *atomic.Int32) {
	t.Helper()
	asked, most = &atomic.Int32{}, &atomic.Int32{}
	var now atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		cur := now.Add(1)
		defer now.Add(-1)
		for old := most.Load(); cur > old && !most.CompareAndSwap(old, cur); old = most.Load() {
		}
		time.Sleep(10 * time.Millisecond)
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page == fail {
			http.Error(w, `{"message":"bad gateway"}`, http.StatusBadGateway)
			return
		}
		last := (n + githubPageSize - 1) / githubPageSize
		if page < last {
			w.Header().Set("Link", fmt.Sprintf(`<http://x/user/repos?per_page=100&page=%d>; rel="next", <http://x/user/repos?per_page=100&page=%d>; rel="last"`, page+1, last))
		} else if page > 1 {
			w.Header().Set("Link", `<http://x/user/repos?per_page=100&page=1>; rel="first"`)
		}
		body := []map[string]any{}
		for i := (page - 1) * githubPageSize; i < min(n, page*githubPageSize); i++ {
			body = append(body, map[string]any{"name": fmt.Sprintf("r%d", i), "owner": map[string]string{"login": "acme"}})
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	p, err := NewGitHubPAT(GitHubPATConfig{Name: "gh", APIURL: srv.URL, Token: "github_pat_x"})
	if err != nil {
		t.Fatal(err)
	}
	return p, asked, most
}

// TestGitHubPagesAreReadTogetherAndKeepTheirOrder: every page once, at
// most eight at a time, in page order.
//
// @decision(DL-294)
func TestGitHubPagesAreReadTogetherAndKeepTheirOrder(t *testing.T) {
	p, asked, most := pagedRepos(t, 1650, 0)
	repos, err := p.ListRepos(context.Background())
	if err != nil || len(repos) != 1650 {
		t.Fatalf("%d repositories, %v", len(repos), err)
	}
	for i, r := range repos {
		if r.Name != fmt.Sprintf("r%d", i) {
			t.Fatalf("repository %d is %s", i, r.Name)
		}
	}
	if asked.Load() != 17 || most.Load() < 2 || most.Load() > githubPagesAtOnce {
		t.Errorf("%d requests, at most %d at a time", asked.Load(), most.Load())
	}
	p, asked, _ = pagedRepos(t, 200, 0)
	if repos, err := p.ListRepos(context.Background()); err != nil || len(repos) != 200 || asked.Load() != 2 {
		t.Errorf("a full last page: %d repositories in %d requests, %v", len(repos), asked.Load(), err)
	}
}

// TestAFailedGitHubPageFailsTheListing: a list with a hole is never
// returned.
//
// @decision(DL-294)
func TestAFailedGitHubPageFailsTheListing(t *testing.T) {
	p, _, _ := pagedRepos(t, 1650, 9)
	repos, err := p.ListRepos(context.Background())
	if err == nil || repos != nil || !strings.Contains(err.Error(), "bad gateway") {
		t.Errorf("%d repositories, %v", len(repos), err)
	}
}

// TestALinkNamingTooManyPagesIsRefused keeps the listing's bound.
//
// @decision(DL-294)
func TestALinkNamingTooManyPagesIsRefused(t *testing.T) {
	p, asked, _ := pagedRepos(t, (githubMaxPages+1)*githubPageSize, 0)
	if _, err := p.ListRepos(context.Background()); err == nil || asked.Load() != 1 {
		t.Errorf("%d requests, %v", asked.Load(), err)
	}
}

// TestAnInstallationsPagesAreReadTogether: an App's listing counts its
// pages from total_count, goes on page by page without one, and fails
// with any page.
//
// @decision(DL-294)
func TestAnInstallationsPagesAreReadTogether(t *testing.T) {
	s := newGitHubServer(t)
	s.pageSize = githubPageSize
	for i := range 350 {
		s.repos = append(s.repos, map[string]any{"name": fmt.Sprintf("r%d", i), "owner": map[string]any{"login": "o"}})
	}
	g := newTestGitHub(t, s)
	for _, noCount := range []bool{false, true} {
		s.noCount = noCount
		repos, err := g.ListRepos(context.Background())
		if err != nil || len(repos) != 350 || repos[349].Name != "r349" {
			t.Errorf("no count %t: %d repositories, %v", noCount, len(repos), err)
		}
	}
	s.noCount, s.failPage = false, 3
	if repos, err := g.ListRepos(context.Background()); err == nil {
		t.Errorf("%d repositories with a page missing", len(repos))
	}
}
