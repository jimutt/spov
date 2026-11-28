package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultReleases is where spov's releases are published.
const DefaultReleases = "https://github.com/jimutt/spov/releases"

// HeaderTimeout bounds each request until its response's headers.
const HeaderTimeout = 30 * time.Second

// Releases reads spov's releases page and downloads from it.
type Releases struct {
	// Base is the releases page; empty means DefaultReleases. A test
	// points it at a fake server.
	Base string
	// HTTP is the client; nil means one with HeaderTimeout.
	HTTP *http.Client
}

func (r Releases) base() string {
	if r.Base == "" {
		return DefaultReleases
	}
	return strings.TrimRight(r.Base, "/")
}

func (r Releases) client() *http.Client {
	if r.HTTP != nil {
		return r.HTTP
	}
	return NewHTTPClient()
}

// NewHTTPClient is a client whose requests give up when a connection,
// a TLS handshake or a response's headers take longer than
// HeaderTimeout. A body's time is its caller's context.
//
// @decision(DL-199)
func NewHTTPClient() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = (&net.Dialer{Timeout: HeaderTimeout, KeepAlive: 30 * time.Second}).DialContext
	t.TLSHandshakeTimeout = HeaderTimeout
	t.ResponseHeaderTimeout = HeaderTimeout
	return &http.Client{Transport: t}
}

// ErrNoLatest is a latest release that could not be read.
var ErrNoLatest = errors.New("could not read the latest release")

// Latest is the version releases/latest redirects to. The redirect is
// read, never followed: its Location must be the releases page's own
// tag path, on the same scheme and host, naming a version DL-136's rule
// takes.
//
// @decision(DL-198) @decision(DL-199) @decision(DL-136)
func (r Releases) Latest(ctx context.Context) (string, error) {
	base, err := url.Parse(r.base())
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoLatest, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, r.base()+"/latest", nil)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoLatest, err)
	}
	c := *r.client()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoLatest, err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 300 || resp.StatusCode > 399 {
		return "", fmt.Errorf("%w: %s answered %s, not a redirect", ErrNoLatest, req.URL, resp.Status)
	}
	loc, err := resp.Location()
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoLatest, err)
	}
	return versionAt(base, loc)
}

// versionAt reads the version from a tag page's address under base.
func versionAt(base, loc *url.URL) (string, error) {
	prefix := strings.TrimRight(base.Path, "/") + "/tag/v"
	v, ok := strings.CutPrefix(loc.Path, prefix)
	if loc.Scheme != base.Scheme || loc.Host != base.Host || loc.User != nil || !ok ||
		loc.RawQuery != "" || loc.Fragment != "" || !ValidVersion(v) {
		return "", fmt.Errorf("%w: the redirect names %q, not a release of %s", ErrNoLatest, loc.Redacted(), base)
	}
	return v, nil
}

// asset is a release file's address.
func (r Releases) asset(version, name string) string {
	return r.base() + "/download/v" + version + "/" + name
}
