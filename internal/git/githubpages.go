package git

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"

	"golang.org/x/sync/errgroup"
)

// githubPagesAtOnce is how many pages of a listing are read together.
//
// @decision(DL-294)
const githubPagesAtOnce = 8

// githubPage is one page of a repository listing: the last page's number
// when the answer names it, else 0, and whether another page follows.
type githubPage struct {
	repos []Repo
	last  int
	more  bool
}

// githubPages reads a whole listing: page 1, the rest up to the last page
// it names together, then one at a time for as long as more follow. The
// repositories are in page order.
//
// @decision(DL-294)
func githubPages(ctx context.Context, host string, read func(ctx context.Context, page int) (githubPage, error)) ([]Repo, error) {
	tooMany := func() error {
		return fmt.Errorf("git: %s returned more than %d pages of repositories; "+
			"it may be ignoring the page parameter", host, githubMaxPages)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	first, err := read(ctx, 1)
	if err != nil {
		return nil, err
	}
	if first.last > githubMaxPages {
		return nil, tooMany()
	}
	pages := make([]githubPage, max(first.last, 1))
	pages[0] = first
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(githubPagesAtOnce)
	for i := 1; i < len(pages); i++ {
		g.Go(func() error {
			if err := gctx.Err(); err != nil {
				return err
			}
			p, err := read(gctx, i+1)
			pages[i] = p
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	for pages[len(pages)-1].more {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(pages) >= githubMaxPages {
			return nil, tooMany()
		}
		p, err := read(ctx, len(pages)+1)
		if err != nil {
			return nil, err
		}
		pages = append(pages, p)
	}
	var out []Repo
	for _, p := range pages {
		out = append(out, p.repos...)
	}
	return out, nil
}

var linkRel = regexp.MustCompile(`<([^>]*)>\s*;\s*rel="(\w+)"`)

// linkPages reads a Link header: the last page's number, or 0, whether a
// next page follows, and whether there was a header to read.
func linkPages(h http.Header) (last int, next, ok bool) {
	for _, m := range linkRel.FindAllStringSubmatch(h.Get("Link"), -1) {
		ok = true
		switch m[2] {
		case "next":
			next = true
		case "last":
			if u, err := url.Parse(m[1]); err == nil {
				last, _ = strconv.Atoi(u.Query().Get("page"))
			}
		}
	}
	return last, next, ok
}
