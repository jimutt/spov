package server

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/jimutt/spov/internal/auth"
)

// RepoListTTL is how long a user's repository listing is served from
// memory, per tier, before the forge is asked again.
//
// @decision(DL-134)
const RepoListTTL = 60 * time.Second

// RepoListStale is how old a listing may be and still answer a request
// that takes a stale one, while the forge is asked again.
//
// @decision(DL-295)
const RepoListStale = 24 * time.Hour

// RepoListMaxEntries bounds the cache. Past it the oldest go.
//
// @decision(DL-134)
const RepoListMaxEntries = 1024

// RepoListMaxRepos bounds the repositories all entries hold together.
//
// @decision(DL-295)
const RepoListMaxRepos = 200_000

// repoListTimeout bounds one shared read of a forge's listing, which
// runs apart from any one request so that its waiters do not share a
// cancelled caller's error.
//
// @decision(DL-134)
const repoListTimeout = 2 * time.Minute

// RepoListing is what one tier's credentials reach.
//
// @decision(DL-042) @decision(DL-134)
type RepoListing struct {
	Repos    []TieredRepo
	Warnings []string
	// Absent names each platform the tier holds no credential for, with
	// how to add one. The listing says so only for a platform neither
	// tier has.
	Absent []AbsentPlatform
	// Failed is set when a credential could not be read or a forge failed
	// for any platform. A failed listing is served once and never kept.
	Failed bool
}

// AbsentPlatform is a platform a tier has no credential for.
type AbsentPlatform struct {
	Name string
	Hint string
}

// CombineRepoListings joins the tiers' listings, as the browser and the
// CLI show them: every tier's repositories, each tier's warnings, and a
// warning for each platform none of them has a credential for.
//
// @decision(DL-042) @decision(DL-134)
func CombineRepoListings(listings ...RepoListing) ([]TieredRepo, []string) {
	var (
		repos    []TieredRepo
		warnings []string
	)
	for _, l := range listings {
		repos = append(repos, l.Repos...)
		warnings = append(warnings, l.Warnings...)
	}
	if len(listings) == 0 {
		return repos, warnings
	}
	for _, a := range listings[0].Absent {
		missing := true
		for _, l := range listings[1:] {
			if !l.absent(a.Name) {
				missing = false
			}
		}
		if missing {
			warnings = append(warnings, fmt.Sprintf("no credential reaches %s: %s", a.Name, a.Hint))
		}
	}
	return repos, warnings
}

func (l RepoListing) absent(name string) bool {
	for _, a := range l.Absent {
		if a.Name == name {
			return true
		}
	}
	return false
}

// repoKey names one cached listing: a user's, and the tier it was read
// through. A listing through the forge a request resolved to (local mode,
// or no tiered listing configured) is keyed by the tiers that resolution
// chose.
type repoKey struct {
	org, user, tier string
}

type repoEntry struct {
	at      time.Time
	listing RepoListing
	plain   []RepoView
	// warnings are the plain listing's.
	warnings []string
	// failed is a plain listing that a forge failed on.
	failed bool
}

func (e repoEntry) size() int { return len(e.listing.Repos) + len(e.plain) }

// repoCache keeps a user's repository listings in this process: fresh for
// RepoListTTL, so a loop on the listing endpoint cannot spend a forge's
// rate limit, the organisation's installation's included, and up to
// RepoListStale for a request that takes a stale one. An error from the
// forge is never kept (DL-134). Concurrent misses of one key share one
// read (flights).
//
// @decision(DL-134) @decision(DL-295)
type repoCache struct {
	mu       sync.Mutex
	ttl      time.Duration
	max      int
	maxRepos int
	now      func() time.Time
	entries  map[repoKey]repoEntry
	// held is the repositories in entries.
	held int
	// reading numbers each key's read in progress. A drop forgets the
	// numbers of the keys it matches: such a read is no longer joined, nor
	// kept.
	reading map[repoKey]uint64
	reads   uint64
	flights singleflight.Group
}

func (k repoKey) String() string { return k.org + "\x00" + k.user + "\x00" + k.tier }

// load answers k from the cache, else runs read once however many
// callers miss k at the same time, and keeps what it returns when keep
// says so. With takeStale an older kept entry answers at once, reported
// as stale, and the read goes on behind it. A caller whose context ends
// stops waiting; the read goes on for the others, bounded by
// repoListTimeout.
//
// @decision(DL-134) @decision(DL-295)
func (c *repoCache) load(ctx context.Context, k repoKey, takeStale bool, read func(context.Context) (repoEntry, bool, error)) (e repoEntry, stale bool, err error) {
	e, fresh, kept, n := c.begin(k)
	if fresh {
		return e, false, nil
	}
	ch := c.flights.DoChan(fmt.Sprintf("%d\x00%s", n, k), func() (any, error) {
		// A caller that arrived as the last flight finished finds it
		// kept.
		if e, ok := c.get(k); ok {
			return e, nil
		}
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), repoListTimeout)
		defer cancel()
		e, keep, err := read(rctx)
		c.end(k, n, e, err == nil && keep)
		return e, err
	})
	if takeStale && kept {
		return e, true, nil
	}
	select {
	case res := <-ch:
		if res.Err != nil {
			return repoEntry{}, false, res.Err
		}
		return res.Val.(repoEntry), false, nil
	case <-ctx.Done():
		return repoEntry{}, false, ctx.Err()
	}
}

func newRepoCache(now func() time.Time) *repoCache {
	return &repoCache{ttl: RepoListTTL, max: RepoListMaxEntries, maxRepos: RepoListMaxRepos, now: now, entries: map[repoKey]repoEntry{}, reading: map[repoKey]uint64{}}
}

// begin is k's entry, whether it is fresh, whether it may answer as a
// stale one, and, unless it is fresh, the number of k's read in progress,
// a new one when there is none.
func (c *repoCache) begin(k repoKey) (e repoEntry, fresh, kept bool, n uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, kept = c.entries[k]
	if kept {
		age := c.now().Sub(e.at)
		if age < c.ttl {
			return e, true, true, 0
		}
		if age >= RepoListStale {
			c.remove(k)
			e, kept = repoEntry{}, false
		}
	}
	n, ok := c.reading[k]
	if !ok {
		c.reads++
		n = c.reads
		c.reading[k] = n
	}
	return e, false, kept, n
}

// end finishes k's read n, and keeps e when keep says so and no drop came
// between.
//
// @decision(DL-295)
func (c *repoCache) end(k repoKey, n uint64, e repoEntry, keep bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reading[k] != n {
		return
	}
	delete(c.reading, k)
	if keep {
		c.keep(k, e)
	}
}

// get is k's entry while it is fresh.
func (c *repoCache) get(k repoKey) (repoEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[k]
	return e, ok && c.now().Sub(e.at) < c.ttl
}

func (c *repoCache) put(k repoKey, e repoEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.keep(k, e)
}

// keep stores e within the bounds; the caller holds the lock.
func (c *repoCache) keep(k repoKey, e repoEntry) {
	c.remove(k)
	e.at = c.now()
	if e.size() > c.maxRepos {
		return
	}
	for len(c.entries) > 0 {
		var oldest repoKey
		var at time.Time
		for key, old := range c.entries {
			if at.IsZero() || old.at.Before(at) {
				oldest, at = key, old.at
			}
		}
		if len(c.entries) < c.max && c.held+e.size() <= c.maxRepos && e.at.Sub(at) < RepoListStale {
			break
		}
		c.remove(oldest)
	}
	c.entries[k] = e
	c.held += e.size()
}

// remove deletes k's entry; the caller holds the lock.
func (c *repoCache) remove(k repoKey) {
	c.held -= c.entries[k].size()
	delete(c.entries, k)
}

// drop removes the entries that match, and what a read of them begun
// before now would keep.
//
// @decision(DL-295)
func (c *repoCache) drop(match func(repoKey) bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.entries {
		if match(k) {
			c.remove(k)
		}
	}
	for k := range c.reading {
		if match(k) {
			delete(c.reading, k)
		}
	}
}

// dropUser forgets every listing of one user, whichever tier.
func (c *repoCache) dropUser(org, user string) {
	c.drop(func(k repoKey) bool { return k.org == org && k.user == user })
}

// dropUserOwn forgets a user's own-tier and plain listings and keeps
// their organisation-tier one, which their own credentials do not reach.
//
// @decision(DL-134)
func (c *repoCache) dropUserOwn(org, user string) {
	c.drop(func(k repoKey) bool { return k.org == org && k.user == user && k.tier != string(TierOrg) })
}

// dropOrg forgets every listing in an organisation: the organisation's
// credential reaches each of its users' listings.
func (c *repoCache) dropOrg(org string) {
	c.drop(func(k repoKey) bool { return k.org == org })
}

// ForgetRepoListings drops every cached listing of a user, the
// organisation tier's included, for an off-boarding.
//
// @decision(DL-134) @decision(DL-132)
func (s *Service) ForgetRepoListings(orgID, userID string) {
	s.repos.dropUser(orgID, userID)
}

// ForgetOwnRepoListings drops what a user's own credentials reach: a
// credential they stored or removed changes that and nothing else.
//
// @decision(DL-134)
func (s *Service) ForgetOwnRepoListings(orgID, userID string) {
	s.repos.dropUserOwn(orgID, userID)
}

// ForgetOrgRepoListings drops every cached listing of an organisation,
// for a change to the organisation's own credential.
//
// @decision(DL-134)
func (s *Service) ForgetOrgRepoListings(orgID string) {
	s.repos.dropOrg(orgID)
}

// listingState is how far a listing answers for the forges: stale is an
// older one that is being read again, incomplete one that lacks what a
// forge or a credential failed on.
//
// @decision(DL-295)
type listingState struct{ stale, incomplete bool }

// tieredListing reads both of a user's tiers through Deps.UserRepos, each
// from the cache while it is fresh, or stale when the caller takes that.
//
// @decision(DL-134) @decision(DL-042) @decision(DL-295)
func (s *Service) tieredListing(ctx context.Context, p auth.Principal, takeStale bool) ([]TieredRepo, []string, listingState, error) {
	tiers := []Tier{TierUser, TierOrg}
	listings := make([]RepoListing, len(tiers))
	stales := make([]bool, len(tiers))
	errs := make([]error, len(tiers))
	var wg sync.WaitGroup
	for i, t := range tiers {
		wg.Go(func() {
			key := repoKey{org: p.OrgID, user: p.UserID, tier: string(t)}
			e, old, err := s.repos.load(ctx, key, takeStale, func(ctx context.Context) (repoEntry, bool, error) {
				l, err := s.deps.UserRepos(ctx, p.OrgID, p.UserID, t)
				return repoEntry{listing: l}, !l.Failed, err
			})
			listings[i], stales[i], errs[i] = e.listing, old, err
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, nil, listingState{}, err
		}
	}
	repos, warnings := CombineRepoListings(listings...)
	return repos, warnings, listingState{
		stale:      slices.Contains(stales, true),
		incomplete: slices.ContainsFunc(listings, func(l RepoListing) bool { return l.Failed }),
	}, nil
}

// plainListing reads the forge a request resolved to, from the cache
// while it is fresh. tiers are the resolution's platform tiers, which
// name the credentials the forge holds. A listing a forge failed on is
// not kept. A local
// server's key also names the credentials themselves, which its CLI
// changes without telling it; a forge that cannot name them is read every
// time.
//
// @decision(DL-134) @decision(DL-295)
func (s *Service) plainListing(ctx context.Context, p auth.Principal, forge Forge, tiers []PlatformTier, takeStale bool) ([]RepoView, []string, listingState, error) {
	read := func(ctx context.Context) (repoEntry, bool, error) {
		repos, warnings, failed, err := forge.ListRepos(ctx)
		if err != nil {
			return repoEntry{}, false, err
		}
		views := make([]RepoView, 0, len(repos))
		for _, r := range repos {
			views = append(views, RepoView{
				Platform: r.Platform.Name(), Owner: r.Repo.Owner, Name: r.Repo.Name,
				Private: r.Repo.Private, Archived: r.Repo.Archived, UpdatedAt: r.Repo.UpdatedAt,
			})
		}
		return repoEntry{plain: views, warnings: warnings, failed: failed}, !failed, nil
	}
	credentials := ""
	if s.deps.Local {
		named, ok := forge.(CredentialNamer)
		if !ok {
			e, _, err := read(ctx)
			return e.plain, e.warnings, listingState{incomplete: e.failed}, err
		}
		credentials = ":" + named.CredentialName(ctx)
	}
	parts := make([]string, len(tiers))
	for i, t := range tiers {
		parts[i] = t.Platform + "=" + string(t.Tier)
	}
	sort.Strings(parts)
	key := repoKey{org: p.OrgID, user: p.UserID, tier: "plain:" + strings.Join(parts, ",") + credentials}
	e, stale, err := s.repos.load(ctx, key, takeStale, read)
	if err != nil {
		return nil, nil, listingState{}, err
	}
	return e.plain, e.warnings, listingState{stale: stale, incomplete: e.failed}, nil
}
