package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/jimutt/spov/internal/auth"
)

// TestRemovingACredentialThatIsNotThereDropsNoListing is DL-134: a
// delete that found nothing changes nothing, so a loop of them and of
// listings reads the forge, the organisation's App included, once.
func TestRemovingACredentialThatIsNotThereDropsNoListing(t *testing.T) {
	f, calls, _ := repoFixture(t)
	for range 11 {
		if res, body := f.do(http.MethodDelete, "/api/v1/me/credentials/gitlab:gitlab.example.com", nil); res.StatusCode >= 300 {
			t.Fatalf("DELETE = %d %s", res.StatusCode, body)
		}
		if code, body := f.listRepos(); code != http.StatusOK {
			t.Fatalf("listing: %d %s", code, body)
		}
	}
	for _, tier := range []Tier{TierUser, TierOrg} {
		if n := calls.of(auth.LocalID, auth.LocalID, tier); n != 1 {
			t.Errorf("the %s tier was read %d times, want once", tier, n)
		}
	}
}

// TestAUsersCredentialChangeKeepsTheOrganisationTiersListing is DL-134:
// storing or removing a credential of one's own drops one's own tier and
// plain listings, never the organisation tier's, which it cannot change.
func TestAUsersCredentialChangeKeepsTheOrganisationTiersListing(t *testing.T) {
	f, calls, _ := repoFixture(t)
	f.listRepos()
	if res, body := f.do(http.MethodPut, "/api/v1/me/credentials/github", map[string]string{"token": "github_pat_x"}); res.StatusCode != http.StatusOK {
		t.Fatalf("PUT = %d %s", res.StatusCode, body)
	}
	f.listRepos()
	if res, body := f.do(http.MethodDelete, "/api/v1/me/credentials/github", nil); res.StatusCode >= 300 {
		t.Fatalf("DELETE = %d %s", res.StatusCode, body)
	}
	f.listRepos()
	if n := calls.of(auth.LocalID, auth.LocalID, TierUser); n != 3 {
		t.Errorf("own tier read %d times, want 3", n)
	}
	if n := calls.of(auth.LocalID, auth.LocalID, TierOrg); n != 1 {
		t.Errorf("organisation tier read %d times, want once", n)
	}
	// Off-boarding drops all of it.
	f.srv.Service().ForgetRepoListings(auth.LocalID, auth.LocalID)
	f.listRepos()
	if n := calls.of(auth.LocalID, auth.LocalID, TierOrg); n != 2 {
		t.Errorf("organisation tier read %d times after an off-boarding's drop, want 2", n)
	}
}

// slowTiers answers each listing after a pause, so concurrent callers
// overlap.
type slowTiers struct {
	tierCalls
	wait time.Duration
}

func (s *slowTiers) list(ctx context.Context, orgID, userID string, tier Tier) (RepoListing, error) {
	time.Sleep(s.wait)
	return s.tierCalls.list(ctx, orgID, userID, tier)
}

// TestConcurrentListingsOfAColdEntryReadTheForgeOnce is DL-134: misses
// of one key at the same time share one read.
func TestConcurrentListingsOfAColdEntryReadTheForgeOnce(t *testing.T) {
	f, _, _ := repoFixture(t)
	slow := &slowTiers{wait: 100 * time.Millisecond}
	svc := f.srv.Service()
	svc.deps.UserRepos = slow.list
	p := auth.Principal{OrgID: "acme", UserID: "alice"}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if repos, _, _, err := svc.tieredListing(context.Background(), p, false); err != nil || len(repos) != 2 {
				t.Errorf("listing: %d repositories, %v", len(repos), err)
			}
		})
	}
	wg.Wait()
	for _, tier := range []Tier{TierUser, TierOrg} {
		if n := slow.of("acme", "alice", tier); n != 1 {
			t.Errorf("20 concurrent listings read the %s tier %d times, want once", tier, n)
		}
	}
}

// TestACallerThatHangsUpLeavesTheSharedReadToTheOthers is DL-134: one
// caller's cancelled context ends its own wait, not the read the others
// share.
func TestACallerThatHangsUpLeavesTheSharedReadToTheOthers(t *testing.T) {
	f, _, _ := repoFixture(t)
	slow := &slowTiers{wait: 100 * time.Millisecond}
	svc := f.srv.Service()
	svc.deps.UserRepos = slow.list
	p := auth.Principal{OrgID: "acme", UserID: "alice"}
	gone, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, _, _, err := svc.tieredListing(gone, p, false)
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-done; err == nil {
		t.Error("a cancelled caller kept waiting")
	}
	if repos, _, _, err := svc.tieredListing(context.Background(), p, false); err != nil || len(repos) != 2 {
		t.Errorf("the next caller: %d repositories, %v", len(repos), err)
	}
	for _, tier := range []Tier{TierUser, TierOrg} {
		if n := slow.of("acme", "alice", tier); n != 1 {
			t.Errorf("the %s tier was read %d times, want once", tier, n)
		}
	}
}

// namedForge is a forge that can name the credentials it holds.
type namedForge struct {
	*countingListForge
	name string
}

func (n *namedForge) CredentialName(context.Context) string { return n.name }

// TestALocalServersListingIsKeptPerCredential is DL-295: a local server's
// CLI changes credentials without telling it, so its listing is kept
// under their name, and never for a forge that cannot name them.
//
// @decision(DL-295)
func TestALocalServersListingIsKeptPerCredential(t *testing.T) {
	tiers := []PlatformTier{{Platform: "gh", Tier: TierUser}}
	f := newAPIFixtureWith(t, func(d *Deps) { d.Local = true })
	svc := f.srv.Service()
	counting := &countingListForge{Forge: f.forge}
	named := &namedForge{countingListForge: counting, name: "one"}
	p := auth.Principal{OrgID: auth.LocalID, UserID: auth.LocalID}
	list := func(forge Forge, want int, what string) {
		t.Helper()
		if _, _, _, err := svc.plainListing(context.Background(), p, forge, tiers, true); err != nil {
			t.Fatal(err)
		}
		if counting.n != want {
			t.Errorf("%s: %d forge reads, want %d", what, counting.n, want)
		}
	}
	list(named, 1, "the first")
	list(named, 1, "the same credential")
	named.name = "two"
	list(named, 2, "another credential")
	list(counting, 3, "no name")
	list(counting, 4, "no name again")
}

// listing is GET /repos with a query, decoded.
func (f *apiFixture) listing(query string) (out struct {
	Repos      []RepoView     `json:"repos"`
	Platforms  []PlatformTier `json:"platforms"`
	Stale      bool           `json:"stale"`
	Incomplete bool           `json:"incomplete"`
}) {
	f.t.Helper()
	res, body := f.do(http.MethodGet, "/api/v1/repos"+query, nil)
	if res.StatusCode != http.StatusOK {
		f.t.Fatalf("GET /repos%s = %d: %s", query, res.StatusCode, body)
	}
	if err := json.Unmarshal(body, &out); err != nil {
		f.t.Fatal(err)
	}
	return out
}

// TestAStaleListingAnswersAtOnceAndIsReadAgain is DL-295: past the minute
// a request that takes a stale listing has it while the forge is read,
// one that does not waits for that same read, and past a day nobody has
// it.
//
// @decision(DL-295)
func TestAStaleListingAnswersAtOnceAndIsReadAgain(t *testing.T) {
	f, calls, clk := repoFixture(t)
	if got := f.listing("?stale=true"); got.Stale || len(got.Repos) != 2 {
		t.Fatalf("with nothing kept: %+v", got)
	}
	clk.add(RepoListTTL)
	release := make(chan struct{})
	f.srv.svc.deps.UserRepos = func(ctx context.Context, org, user string, tier Tier) (RepoListing, error) {
		<-release
		return calls.list(ctx, org, user, tier)
	}
	if got := f.listing("?stale=true"); !got.Stale || len(got.Repos) != 2 {
		t.Fatalf("past the minute, with the forge held: %+v", got)
	}
	fresh := make(chan bool, 1)
	go func() { fresh <- !f.listing("").Stale }()
	select {
	case <-fresh:
		t.Fatal("a request that takes no stale listing did not wait")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if !<-fresh {
		t.Error("the listing read was called stale")
	}
	if n := calls.total(); n != 4 {
		t.Errorf("%d forge reads for two rounds of two tiers", n)
	}
	if got := f.listing("?stale=true"); got.Stale {
		t.Error("the listing just read was called stale")
	}
	clk.add(RepoListStale)
	if got := f.listing("?stale=true"); got.Stale {
		t.Error("a listing past a day was served")
	}
}

// TestAFailedReadKeepsTheStaleListing is DL-295.
//
// @decision(DL-295)
func TestAFailedReadKeepsTheStaleListing(t *testing.T) {
	c := newRepoCache((&clock{t: time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)}).now)
	c.ttl = 0
	k := repoKey{org: "o", user: "u", tier: "user"}
	c.put(k, repoEntry{plain: make([]RepoView, 1)})
	down := func(context.Context) (repoEntry, bool, error) { return repoEntry{}, false, errors.New("forge down") }
	if _, _, err := c.load(context.Background(), k, false, down); err == nil {
		t.Error("the error did not reach the request that waited")
	}
	if e, stale, err := c.load(context.Background(), k, true, down); err != nil || !stale || len(e.plain) != 1 {
		t.Errorf("after a failed read: %d repositories, stale %t, %v", len(e.plain), stale, err)
	}
}

// TestAReadThatBeganBeforeADropIsNotKept is DL-295: its answer may be the
// old credential's, so it is neither kept nor joined.
//
// @decision(DL-295)
func TestAReadThatBeganBeforeADropIsNotKept(t *testing.T) {
	c := newRepoCache(time.Now)
	k := repoKey{org: "o", user: "u", tier: "user"}
	begun, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		_, _, _ = c.load(context.Background(), k, false, func(context.Context) (repoEntry, bool, error) {
			close(begun)
			<-release
			return repoEntry{plain: make([]RepoView, 1)}, true, nil
		})
	}()
	<-begun
	// The organisation's tier, and another user's listing, are not what
	// the drop is about: their reads are joined and kept.
	others := []repoKey{{org: "o", user: "u", tier: string(TierOrg)}, {org: "o", user: "v", tier: "user"}}
	numbers := map[repoKey]uint64{}
	for _, o := range others {
		_, _, _, numbers[o] = c.begin(o)
	}
	c.dropUserOwn("o", "u")
	for _, o := range others {
		if _, _, _, n := c.begin(o); n != numbers[o] {
			t.Errorf("a read of %v was not joined after another's drop", o)
		}
		c.end(o, numbers[o], repoEntry{}, true)
		if _, ok := c.get(o); !ok {
			t.Errorf("a read of %v was not kept after another's drop", o)
		}
	}
	e, _, err := c.load(context.Background(), k, false, func(context.Context) (repoEntry, bool, error) {
		return repoEntry{plain: make([]RepoView, 2)}, true, nil
	})
	if err != nil || len(e.plain) != 2 {
		t.Errorf("a request after the drop had %d repositories, %v", len(e.plain), err)
	}
	if len(c.reading) != 0 {
		t.Errorf("%d reads in progress after the last ended", len(c.reading))
	}
	close(release)
	<-done
	if e, ok := c.get(k); !ok || len(e.plain) != 2 {
		t.Errorf("kept %d repositories, want the later read's", len(e.plain))
	}
}

// TestTheTiersAloneReadNoListing is DL-295.
//
// @decision(DL-295)
func TestTheTiersAloneReadNoListing(t *testing.T) {
	f, calls, _ := repoFixture(t)
	f.srv.svc.deps.UserForge = func(context.Context, string, string, TierPolicy) (Forge, []PlatformTier, error) {
		return f.forge, []PlatformTier{{Platform: "gh", Tier: TierUser}}, nil
	}
	if got := f.listing("?tiers_only=true"); len(got.Repos) != 0 || len(got.Platforms) != 1 {
		t.Errorf("the tiers alone: %+v", got)
	}
	if n := calls.total(); n != 0 {
		t.Errorf("%d forge reads for the tiers alone", n)
	}
}

// TestAListingAForgeFailedOnIsIncomplete is DL-295: it answers 200, so it
// says so itself.
//
// @decision(DL-295)
func TestAListingAForgeFailedOnIsIncomplete(t *testing.T) {
	f, calls, _ := repoFixture(t)
	calls.failed = true
	if got := f.listing(""); !got.Incomplete {
		t.Error("a listing one tier failed on was called complete")
	}
	if got := f.listing(""); got.Incomplete {
		t.Error("the whole listing was called incomplete")
	}
}
