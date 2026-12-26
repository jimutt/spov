// Package client is the Go client for the spov HTTP API. It is written by
// hand against the server's own request and response types, so the two
// cannot drift apart without a compile error.
//
// @decision(DL-002) @decision(DL-005)
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jimutt/spov/internal/routedcred"
	"github.com/jimutt/spov/internal/server"
)

// Client talks to one spov server as one principal.
//
// @decision(DL-002)
type Client struct {
	// BaseURL is the server's address, without the /api/v1 prefix.
	BaseURL string
	// Token is the bearer credential. It is sent and never printed.
	Token string
	// HTTP is the transport; nil means a client with a request timeout
	// that streams disable for themselves.
	HTTP *http.Client
	// UserAgent identifies the client build to the server.
	UserAgent string
}

// New builds a client for baseURL authenticating with token.
func New(baseURL, token string) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), Token: token}
}

// DefaultTimeout bounds a plain request. Streams are unbounded.
const DefaultTimeout = 30 * time.Second

// Error is a problem response from the server (RFC 9457).
//
// @decision(DL-005)
type Error struct {
	Status int    `json:"status"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Type   string `json:"type"`
	// RetryAfter is the response's Retry-After, zero when it had none.
	//
	// @decision(DL-133)
	RetryAfter time.Duration `json:"-"`
	// Problem says the server answered with a problem document, as every
	// route spov registers does; a plain 404 is a path it does not serve.
	//
	// @decision(DL-178)
	Problem bool `json:"-"`
	// Errors name what a 422 refused, by its place in the request.
	Errors []FieldError `json:"errors"`
}

// FieldError is one field a request was refused for.
type FieldError struct {
	Location string `json:"location"`
	Message  string `json:"message"`
}

func (e *Error) Error() string {
	if e.Detail != "" {
		return e.Detail
	}
	if e.Title != "" {
		return e.Title
	}
	return http.StatusText(e.Status)
}

// StatusOf returns the HTTP status behind err, or zero when err is not a
// server problem.
func StatusOf(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

// IsNotFound reports whether the server answered 404.
func IsNotFound(err error) bool { return StatusOf(err) == http.StatusNotFound }

// IsSessionStopped reports whether the server refused because the
// session is no longer running.
func IsSessionStopped(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Type == server.ProblemTypeSessionStopped
}

// ErrNoServer means the client has no address to talk to.
var ErrNoServer = errors.New("client: no server URL")

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: DefaultTimeout}
}

// forUpload is c with the time the server gives a large body, in place
// of a shorter limit of its own.
//
// @decision(DL-292)
func (c *Client) forUpload() *Client {
	up, hc := *c, *c.httpClient()
	if hc.Timeout > 0 {
		hc.Timeout = max(hc.Timeout, server.BundleReadTimeout)
	}
	up.HTTP = &hc
	return &up
}

// newRequest builds an authenticated request for an API path.
func (c *Client) newRequest(ctx context.Context, method, path string, body any) (*http.Request, error) {
	if c.BaseURL == "" {
		return nil, ErrNoServer
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+server.APIPrefix+strings.TrimPrefix(path, "/"), rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	return req, nil
}

// do sends a request and decodes a JSON body into out when out is not
// nil. Any status outside 2xx is returned as an *Error.
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	req, err := c.newRequest(ctx, method, path, body)
	if err != nil {
		return err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("client: %s %s: %w", method, path, redactURL(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return problemOf(resp)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("client: %s %s: decode response: %w", method, path, err)
	}
	return nil
}

var unknownField = regexp.MustCompile(`"message":"unexpected property","location":"(body\.[a-z_]+)"`)

// problemOf turns a failed response into an Error, whatever the server
// managed to send.
func problemOf(resp *http.Response) error {
	e := &Error{Status: resp.StatusCode}
	// Bounded: the body of an error response is one problem document,
	// not something a misbehaving server should be able to inflate.
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if json.Unmarshal(raw, e) != nil || (e.Title == "" && e.Detail == "") {
		e.Title = http.StatusText(resp.StatusCode)
		if text := strings.TrimSpace(string(raw)); text != "" && !strings.HasPrefix(text, "{") && !strings.HasPrefix(text, "<") {
			e.Detail = text
		}
		// A 422 repeats the request it refused, which can be cut off.
		//
		// @decision(DL-292)
		for _, m := range unknownField.FindAllSubmatch(raw, -1) {
			e.Errors = append(e.Errors, FieldError{Message: "unexpected property", Location: string(m[1])})
		}
	}
	e.Status = resp.StatusCode
	e.RetryAfter = retryAfter(resp.Header.Get("Retry-After"), time.Now())
	e.Problem = strings.HasPrefix(resp.Header.Get("Content-Type"), "application/problem+json")
	return e
}

// IsUnknownField reports whether the server refused a body field it has
// never heard of: a server from before the field existed.
//
// @decision(DL-292)
func IsUnknownField(err error, field string) bool {
	var e *Error
	if !errors.As(err, &e) || e.Status != http.StatusUnprocessableEntity {
		return false
	}
	for _, what := range e.Errors {
		if what.Location == "body."+field && strings.Contains(what.Message, "unexpected property") {
			return true
		}
	}
	return false
}

// IsUnservedRoute reports whether the server answered a 404 that no
// route of its own wrote: a server from before the route existed.
//
// @decision(DL-178)
func IsUnservedRoute(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.Status == http.StatusNotFound || e.Status == http.StatusMethodNotAllowed) && !e.Problem
}

// retryAfter reads a Retry-After header, in seconds or as a date, as
// the wait it asks for, or zero.
//
// @decision(DL-133)
func retryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil {
		return time.Duration(max(n, 0)) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(t.Sub(now), 0)
	}
	return 0
}

// redactURL strips credentials a transport error might echo from a URL.
// The client never puts a credential in a URL, so this is belt and
// braces against a server address configured with one.
func redactURL(err error) error {
	var uerr *url.Error
	if errors.As(err, &uerr) {
		if u, perr := url.Parse(uerr.URL); perr == nil && u.User != nil {
			u.User = url.UserPassword("xxx", "xxx")
			uerr.URL = u.Redacted()
		}
		return uerr
	}
	return err
}

// Me returns the caller's principal, which is also the cheapest probe of
// whether the server is up and the token is accepted.
func (c *Client) Me(ctx context.Context) (server.MeView, error) {
	var out server.MeView
	err := c.do(ctx, http.MethodGet, "me", nil, &out)
	return out, err
}

// CreateSession asks for a session and returns its ID. The launch runs on
// the server; Follow reports its progress.
func (c *Client) CreateSession(ctx context.Context, req server.SessionRequest) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	if req.Conversation != "" || (req.Sync != nil && req.Sync.Bundle != "") {
		c = c.forUpload()
	}
	if err := c.do(ctx, http.MethodPost, "sessions", req, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// GetSession resolves a session by ID or name.
func (c *Client) GetSession(ctx context.Context, ref string) (server.SessionView, error) {
	var out server.SessionView
	err := c.do(ctx, http.MethodGet, "sessions/"+url.PathEscape(ref), nil, &out)
	return out, err
}

// Page names one page of a listing: the states to keep, how many, and
// the cursor of the page before it. Zero is the newest page of the
// server's default size.
//
// @decision(DL-012)
type Page struct {
	States []string
	Limit  int
	Before string
}

// query is the page as the listing's parameters. The states are one
// comma-separated parameter, not one per state: the server keeps only
// the first of a repeated parameter and drops the rest silently, so the
// repeated form filters on one state and looks like an empty result.
//
// @decision(DL-045) @decision(DL-012)
func (p Page) query() string {
	q := url.Values{}
	if len(p.States) > 0 {
		q.Set("state", strings.Join(p.States, ","))
	}
	if p.Limit > 0 {
		q.Set("limit", strconv.Itoa(p.Limit))
	}
	if p.Before != "" {
		q.Set("before", p.Before)
	}
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

// SessionPage is one page of the session listing, as the API sends it.
//
// @decision(DL-012)
type SessionPage struct {
	Sessions []server.SessionView `json:"sessions"`
	Next     string               `json:"next,omitempty"`
	Total    int                  `json:"total"`
}

// ListSessions reads one page of the sessions the caller may see,
// newest first.
//
// @decision(DL-012)
func (c *Client) ListSessions(ctx context.Context, p Page) (SessionPage, error) {
	var out SessionPage
	err := c.do(ctx, http.MethodGet, "sessions"+p.query(), nil, &out)
	return out, err
}

// Conversations lists the session's recorded conversations. The IDs are
// OpenCode's own (`ses_…`), which is what the client's --session flag
// takes.
//
// It is a store read: the recorder is the only thing that reads the
// sandbox, so this costs the sandbox's idle clock nothing.
//
// @decision(DL-025) @decision(DL-018)
func (c *Client) Conversations(ctx context.Context, ref string) ([]server.ConversationView, error) {
	var out struct {
		Conversations []server.ConversationView `json:"conversations"`
	}
	err := c.do(ctx, http.MethodGet, "sessions/"+url.PathEscape(ref)+"/messages", nil, &out)
	return out.Conversations, err
}

// OpenConversation returns a running interactive session's main
// conversation, which the server creates when there is none.
//
// @decision(DL-269)
func (c *Client) OpenConversation(ctx context.Context, ref string) (string, error) {
	slow := *c.httpClient()
	slow.Timeout = server.OpenConversationTimeout + 10*time.Second
	patient := *c
	patient.HTTP = &slow
	var out server.OpenedConversation
	err := patient.do(ctx, http.MethodPost, "sessions/"+url.PathEscape(ref)+"/conversation", nil, &out)
	return out.ID, err
}

// Resume reopens a stopped session in a new sandbox.
//
// @decision(DL-087)
func (c *Client) Resume(ctx context.Context, ref string, req server.ResumeRequest) (server.SessionView, error) {
	var out server.SessionView
	err := c.do(ctx, http.MethodPost, "sessions/"+url.PathEscape(ref)+"/resume", req, &out)
	return out, err
}

// DeleteSession terminates a session's sandbox. A session that is already
// stopped is not an error.
func (c *Client) DeleteSession(ctx context.Context, ref string) error {
	return c.do(ctx, http.MethodDelete, "sessions/"+url.PathEscape(ref), nil, nil)
}

// Heartbeat tells the server a person is reading the session in an
// attached client. A session that stopped is IsSessionStopped, with the
// server's words for why in the error's detail.
//
// @decision(DL-216)
func (c *Client) Heartbeat(ctx context.Context, ref string) error {
	return c.do(ctx, http.MethodPost, "sessions/"+url.PathEscape(ref)+"/heartbeat", nil, nil)
}

// ListTokens lists the caller's CLI tokens.
//
// @decision(DL-006)
func (c *Client) ListTokens(ctx context.Context) ([]server.TokenView, error) {
	var out struct {
		Tokens []server.TokenView `json:"tokens"`
	}
	if err := c.do(ctx, http.MethodGet, "me/tokens", nil, &out); err != nil {
		return nil, err
	}
	return out.Tokens, nil
}

// RevokeToken revokes one of the caller's CLI tokens.
//
// @decision(DL-006)
func (c *Client) RevokeToken(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "me/tokens/"+url.PathEscape(id), nil, nil)
}

// RevokeCurrentToken revokes the token this client authenticates with,
// which is what `spov server-logout` does.
//
// @decision(DL-006)
func (c *Client) RevokeCurrentToken(ctx context.Context) error {
	return c.RevokeToken(ctx, server.CurrentToken)
}

// ListCredentials reports which platform credentials the caller has
// stored. No credential is returned; there is no endpoint that returns
// one.
//
// @decision(DL-008)
func (c *Client) ListCredentials(ctx context.Context) ([]server.CredentialView, bool, error) {
	var out struct {
		Credentials []server.CredentialView `json:"credentials"`
		Enabled     bool                    `json:"enabled"`
	}
	if err := c.do(ctx, http.MethodGet, "me/credentials", nil, &out); err != nil {
		return nil, false, err
	}
	return out.Credentials, out.Enabled, nil
}

// CredentialTargets is what the server takes a credential for: its
// forges and the providers' key variables (DL-222).
//
// @decision(DL-256)
func (c *Client) CredentialTargets(ctx context.Context) ([]server.CredentialTarget, error) {
	var out struct {
		Targets []server.CredentialTarget `json:"targets"`
	}
	if err := c.do(ctx, http.MethodGet, "me/credentials", nil, &out); err != nil {
		return nil, err
	}
	return out.Targets, nil
}

// PutCredential stores the caller's credential for one platform. The
// server verifies it against the platform before storing it.
//
// @decision(DL-008)
func (c *Client) PutCredential(ctx context.Context, platform, token string) (server.CredentialView, error) {
	body := struct {
		Token string `json:"token"`
	}{Token: token}
	var out server.CredentialView
	err := c.do(ctx, http.MethodPut, "me/credentials/"+url.PathEscape(platform), body, &out)
	return out, err
}

// DeleteCredential removes the caller's credential for one platform.
//
// @decision(DL-008)
func (c *Client) DeleteCredential(ctx context.Context, platform string) error {
	return c.do(ctx, http.MethodDelete, "me/credentials/"+url.PathEscape(platform), nil, nil)
}

// ListRoutedCredentials lists the caller's routed credentials, never
// their secrets.
//
// @decision(DL-073)
func (c *Client) ListRoutedCredentials(ctx context.Context) ([]server.RoutedCredentialView, error) {
	var out struct {
		RoutedCredentials []server.RoutedCredentialView `json:"routed_credentials"`
	}
	if err := c.do(ctx, http.MethodGet, "me/routed-credentials", nil, &out); err != nil {
		return nil, err
	}
	return out.RoutedCredentials, nil
}

// PutRoutedCredential stores a routed credential, replacing its route
// and secret together.
//
// @decision(DL-073)
func (c *Client) PutRoutedCredential(ctx context.Context, r routedcred.Route, secret string) (server.RoutedCredentialView, error) {
	body := struct {
		Secret string           `json:"secret"`
		Route  routedcred.Route `json:"route"`
	}{Secret: secret, Route: r}
	var out server.RoutedCredentialView
	err := c.do(ctx, http.MethodPut, "me/routed-credentials/"+url.PathEscape(r.Name), body, &out)
	return out, err
}

// DeleteRoutedCredential removes one of the caller's routed credentials.
//
// @decision(DL-073)
func (c *Client) DeleteRoutedCredential(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "me/routed-credentials/"+url.PathEscape(name), nil, nil)
}

// ListModels reads what the caller can run a session or job on, each
// provider's models with their reasoning modes.
//
// @decision(DL-190)
func (c *Client) ListModels(ctx context.Context) ([]server.ModelProviderView, error) {
	var out struct {
		Providers []server.ModelProviderView `json:"providers"`
	}
	if err := c.do(ctx, http.MethodGet, "models", nil, &out); err != nil {
		return nil, err
	}
	return out.Providers, nil
}

// ListTemplates lists the caller's sandbox templates.
//
// @decision(DL-119)
func (c *Client) ListTemplates(ctx context.Context) ([]server.TemplateView, error) {
	var out struct {
		Templates []server.TemplateView `json:"templates"`
	}
	if err := c.do(ctx, http.MethodGet, "me/templates", nil, &out); err != nil {
		return nil, err
	}
	return out.Templates, nil
}

// GetTemplate reads one of the caller's sandbox templates.
//
// @decision(DL-119)
func (c *Client) GetTemplate(ctx context.Context, name string) (server.TemplateView, error) {
	var out server.TemplateView
	err := c.do(ctx, http.MethodGet, "me/templates/"+url.PathEscape(name), nil, &out)
	return out, err
}

// DeleteTemplate removes one of the caller's sandbox templates.
//
// @decision(DL-119)
func (c *Client) DeleteTemplate(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "me/templates/"+url.PathEscape(name), nil, nil)
}

// ListOrgRoutedCredentials lists the organisation's routed credentials,
// never their secrets.
//
// @decision(DL-074)
func (c *Client) ListOrgRoutedCredentials(ctx context.Context) ([]server.RoutedCredentialView, error) {
	var out struct {
		RoutedCredentials []server.RoutedCredentialView `json:"routed_credentials"`
	}
	if err := c.do(ctx, http.MethodGet, "org/routed-credentials", nil, &out); err != nil {
		return nil, err
	}
	return out.RoutedCredentials, nil
}

// PutOrgRoutedCredential stores one of the organisation's routed
// credentials; only an admin may.
//
// @decision(DL-074)
func (c *Client) PutOrgRoutedCredential(ctx context.Context, r routedcred.Route, secret string) error {
	body := struct {
		Secret string           `json:"secret"`
		Route  routedcred.Route `json:"route"`
	}{Secret: secret, Route: r}
	return c.do(ctx, http.MethodPut, "org/routed-credentials/"+url.PathEscape(r.Name), body, nil)
}

// DeleteOrgRoutedCredential removes one; only an admin may.
//
// @decision(DL-074)
func (c *Client) DeleteOrgRoutedCredential(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "org/routed-credentials/"+url.PathEscape(name), nil, nil)
}

// OpenCodeConnection reports the caller's OpenCode Console sign-in.
//
// @decision(DL-015)
func (c *Client) OpenCodeConnection(ctx context.Context) (server.OpenCodeConnectionView, error) {
	var out server.OpenCodeConnectionView
	err := c.do(ctx, http.MethodGet, "me/opencode", nil, &out)
	return out, err
}

// StartOpenCodeConnection starts an OpenCode Console sign-in, which the
// server runs.
//
// @decision(DL-015)
func (c *Client) StartOpenCodeConnection(ctx context.Context) (server.OpenCodeAttemptView, error) {
	var out server.OpenCodeAttemptView
	err := c.do(ctx, http.MethodPost, "me/opencode/connect", nil, &out)
	return out, err
}

// CheckOpenCodeConnection reports where a sign-in attempt stands.
//
// @decision(DL-015)
func (c *Client) CheckOpenCodeConnection(ctx context.Context, id string) (server.OpenCodeAttemptView, error) {
	var out server.OpenCodeAttemptView
	err := c.do(ctx, http.MethodGet, "me/opencode/connect/"+url.PathEscape(id), nil, &out)
	return out, err
}

// DeleteOpenCodeConnection forgets the caller's OpenCode sign-in.
//
// @decision(DL-015)
func (c *Client) DeleteOpenCodeConnection(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, "me/opencode", nil, nil)
}

// UpdateIdentity sets the git author for the caller's sessions. A nil
// field is left as it was.
//
// @decision(DL-044)
func (c *Client) UpdateIdentity(ctx context.Context, name, email *string) (server.MeView, error) {
	body := struct {
		GitName  *string `json:"git_name,omitempty"`
		GitEmail *string `json:"git_email,omitempty"`
	}{GitName: name, GitEmail: email}
	var out server.MeView
	err := c.do(ctx, http.MethodPatch, "me", body, &out)
	return out, err
}

// Connect mints connection credentials for a running session.
//
// @decision(DL-030)
func (c *Client) Connect(ctx context.Context, ref string) (server.ConnectionView, error) {
	var out server.ConnectionView
	err := c.do(ctx, http.MethodPost, "sessions/"+url.PathEscape(ref)+"/connect", nil, &out)
	return out, err
}

// ExportSessionSync exports a running single-repository session's git
// commits and working-tree changes for local sync-back.
//
// @decision(DL-027)
func (c *Client) ExportSessionSync(ctx context.Context, ref string) (server.SyncExportView, error) {
	var out server.SyncExportView
	err := c.do(ctx, http.MethodPost, "sessions/"+url.PathEscape(ref)+"/sync-export", nil, &out)
	return out, err
}

// ListRepos lists the repositories the server can bootstrap, and the
// platforms it could not list.
//
// @decision(DL-028)
func (c *Client) ListRepos(ctx context.Context) (repos []server.RepoView, warnings []string, err error) {
	l, err := c.ListReposFor(ctx, ReposQuery{})
	return l.Repos, l.Warnings, err
}

// ReposTimeout bounds the repository listing, which reads every forge
// page by page: about 20 s for an account with 1,700 repositories.
//
// @decision(DL-289)
const ReposTimeout = 110 * time.Second

// ReposQuery is what a repository listing is asked with.
type ReposQuery struct {
	// PreferShared are the platforms whose launch prefers the
	// organisation's credential. @decision(DL-042)
	PreferShared []string
	// Stale takes a kept listing up to a day old rather than wait, and
	// TiersOnly the platforms with no listing. An older server ignores
	// both. @decision(DL-295)
	Stale     bool
	TiersOnly bool
}

// RepoListing is the server's answer to ReposQuery.
type RepoListing struct {
	Repos     []server.RepoView     `json:"repos"`
	Warnings  []string              `json:"warnings"`
	Platforms []server.PlatformTier `json:"platforms"`
	// Incomplete is set when a forge failed, so repositories may be
	// missing. @decision(DL-295)
	Incomplete bool `json:"incomplete"`
}

// ListReposFor is ListRepos as q asks, with the tier each platform
// resolves to under q's preference.
//
// @decision(DL-042)
func (c *Client) ListReposFor(ctx context.Context, q ReposQuery) (RepoListing, error) {
	var out RepoListing
	query := url.Values{}
	if len(q.PreferShared) > 0 {
		query.Set("prefer_shared", strings.Join(q.PreferShared, ","))
	}
	if q.Stale {
		query.Set("stale", "true")
	}
	if q.TiersOnly {
		query.Set("tiers_only", "true")
	}
	path := "repos"
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	slow := *c.httpClient()
	slow.Timeout = ReposTimeout
	reader := *c
	reader.HTTP = &slow
	err := reader.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// CreateJob asks for an autonomous job and returns it. The run happens
// on the server; the job outlives the terminal that started it.
//
// @decision(DL-045)
func (c *Client) CreateJob(ctx context.Context, req server.JobRequest) (server.JobView, error) {
	var out server.JobView
	err := c.do(ctx, http.MethodPost, "jobs", req, &out)
	return out, err
}

// JobPage is one page of the job listing, as the API sends it.
//
// @decision(DL-012)
type JobPage struct {
	Jobs  []server.JobView `json:"jobs"`
	Next  string           `json:"next,omitempty"`
	Total int              `json:"total"`
}

// ListJobs reads one page of the jobs the caller may see, newest first.
//
// @decision(DL-045) @decision(DL-012)
func (c *Client) ListJobs(ctx context.Context, p Page) (JobPage, error) {
	var out JobPage
	err := c.do(ctx, http.MethodGet, "jobs"+p.query(), nil, &out)
	return out, err
}

// GetJob resolves one job by id.
//
// @decision(DL-045)
func (c *Client) GetJob(ctx context.Context, id string) (server.JobView, error) {
	var out server.JobView
	err := c.do(ctx, http.MethodGet, "jobs/"+url.PathEscape(id), nil, &out)
	return out, err
}

// maxJobFileBytes bounds a file read back, above the server's own
// collection limit.
const maxJobFileBytes = 16 << 20

// GetJobFile reads one file a job delivered, by its path under the out
// directory, with the type the server stored it as.
//
// @decision(DL-051)
func (c *Client) GetJobFile(ctx context.Context, id, path string) ([]byte, string, error) {
	q := url.Values{"path": {path}}
	req, err := c.newRequest(ctx, http.MethodGet, "jobs/"+url.PathEscape(id)+"/file?"+q.Encode(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", "*/*")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("client: GET job file: %w", redactURL(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, "", problemOf(resp)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJobFileBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("client: GET job file: %w", err)
	}
	if len(body) > maxJobFileBytes {
		return nil, "", fmt.Errorf("client: %s is larger than %d bytes", path, maxJobFileBytes)
	}
	return body, resp.Header.Get("Content-Type"), nil
}

// CancelJob cancels a job and terminates its sandbox.
//
// @decision(DL-045)
func (c *Client) CancelJob(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "jobs/"+url.PathEscape(id), nil, nil)
}

// ExportSessionSyncArchive asks for a session's sync-back as DL-176's
// archive and returns its body, which the caller closes. The request
// has no timeout of its own; ctx bounds it.
//
// @decision(DL-178)
func (c *Client) ExportSessionSyncArchive(ctx context.Context, ref string) (io.ReadCloser, error) {
	return c.archive(ctx, "sessions/"+url.PathEscape(ref)+"/sync-archive")
}

// ExportJobSyncArchive is ExportSessionSyncArchive for a sync job.
//
// @decision(DL-178)
func (c *Client) ExportJobSyncArchive(ctx context.Context, id string) (io.ReadCloser, error) {
	return c.archive(ctx, "jobs/"+url.PathEscape(id)+"/sync-archive")
}

func (c *Client) archive(ctx context.Context, path string) (io.ReadCloser, error) {
	req, err := c.newRequest(ctx, http.MethodPost, path, nil)
	if err != nil {
		return nil, err
	}
	transport := http.DefaultTransport
	if c.HTTP != nil && c.HTTP.Transport != nil {
		transport = c.HTTP.Transport
	}
	resp, err := (&http.Client{Transport: transport}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("client: POST %s: %w", path, redactURL(err))
	}
	if resp.StatusCode != http.StatusOK {
		defer func() { _ = resp.Body.Close() }()
		return nil, problemOf(resp)
	}
	return resp.Body, nil
}

// ExportJobSync exports a sync job's state from its sandbox.
//
// @decision(DL-102)
func (c *Client) ExportJobSync(ctx context.Context, id string) (server.SyncExportView, error) {
	var out server.SyncExportView
	err := c.do(ctx, http.MethodPost, "jobs/"+url.PathEscape(id)+"/sync-export", nil, &out)
	return out, err
}

// ReleaseJob ends a held sync job's sandbox, recording an apply when
// applied, and answers the job's view.
//
// @decision(DL-102)
func (c *Client) ReleaseJob(ctx context.Context, id string, applied bool) (server.JobView, error) {
	var out server.JobView
	body := struct {
		Applied bool `json:"applied,omitempty"`
	}{applied}
	err := c.do(ctx, http.MethodPost, "jobs/"+url.PathEscape(id)+"/release", body, &out)
	return out, err
}

// ResumeJob hands a suspended job back to its loop.
//
// @decision(DL-054)
func (c *Client) ResumeJob(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "jobs/"+url.PathEscape(id)+"/resume", nil, nil)
}

// SchedulePage is one page of the schedule listing, as the API sends it.
//
// @decision(DL-196)
type SchedulePage struct {
	Schedules []server.ScheduleView `json:"schedules"`
	Next      string                `json:"next,omitempty"`
	Total     int                   `json:"total"`
}

// CreateSchedule stores a schedule of the caller's and returns its view.
//
// @decision(DL-196)
func (c *Client) CreateSchedule(ctx context.Context, req server.ScheduleRequest) (server.ScheduleView, error) {
	var out server.ScheduleView
	err := c.do(ctx, http.MethodPost, "schedules", req, &out)
	return out, err
}

// ListSchedules reads one page of the caller's schedules, newest first;
// the listing has no states, so p.States is not sent.
//
// @decision(DL-196)
func (c *Client) ListSchedules(ctx context.Context, p Page) (SchedulePage, error) {
	var out SchedulePage
	p.States = nil
	err := c.do(ctx, http.MethodGet, "schedules"+p.query(), nil, &out)
	return out, err
}

// GetSchedule reads one schedule, by the caller's name for it or its
// id, with its history.
//
// @decision(DL-196)
func (c *Client) GetSchedule(ctx context.Context, ref string) (server.ScheduleView, error) {
	var out server.ScheduleView
	err := c.do(ctx, http.MethodGet, "schedules/"+url.PathEscape(ref), nil, &out)
	return out, err
}

// UpdateSchedule changes the fields patch sets and keeps the rest.
//
// @decision(DL-196)
func (c *Client) UpdateSchedule(ctx context.Context, ref string, patch server.SchedulePatch) (server.ScheduleView, error) {
	var out server.ScheduleView
	err := c.do(ctx, http.MethodPatch, "schedules/"+url.PathEscape(ref), patch, &out)
	return out, err
}

// PauseSchedule pauses a schedule.
//
// @decision(DL-196)
func (c *Client) PauseSchedule(ctx context.Context, ref string) (server.ScheduleView, error) {
	var out server.ScheduleView
	err := c.do(ctx, http.MethodPost, "schedules/"+url.PathEscape(ref)+"/pause", nil, &out)
	return out, err
}

// ResumeSchedule resumes a schedule from its next slot.
//
// @decision(DL-196)
func (c *Client) ResumeSchedule(ctx context.Context, ref string) (server.ScheduleView, error) {
	var out server.ScheduleView
	err := c.do(ctx, http.MethodPost, "schedules/"+url.PathEscape(ref)+"/resume", nil, &out)
	return out, err
}

// DeleteSchedule removes a schedule and its history; its jobs stay.
//
// @decision(DL-196)
func (c *Client) DeleteSchedule(ctx context.Context, ref string) error {
	return c.do(ctx, http.MethodDelete, "schedules/"+url.PathEscape(ref), nil, nil)
}

// RunSchedule fires a schedule now and returns the job it started; a
// skip is a 409 whose detail is the reason.
//
// @decision(DL-196)
func (c *Client) RunSchedule(ctx context.Context, ref string) (string, error) {
	var out struct {
		JobID string `json:"job_id"`
	}
	err := c.do(ctx, http.MethodPost, "schedules/"+url.PathEscape(ref)+"/run", nil, &out)
	return out.JobID, err
}

// Steer sends a message into a running session. No CLI command wraps
// it; an attached CLI already talks to the sandbox through DL-030's
// proxy.
//
// @decision(DL-019)
func (c *Client) Steer(ctx context.Context, ref string, req server.SteerRequest) (server.SteeredMessage, error) {
	var out server.SteeredMessage
	err := c.do(ctx, http.MethodPost, "sessions/"+url.PathEscape(ref)+"/messages", req, &out)
	return out, err
}

// Interrupt stops the turn a session is running. `spov jobs interrupt`
// is the CLI command that calls it, for a job's session.
//
// @decision(DL-053) @decision(DL-023)
func (c *Client) Interrupt(ctx context.Context, ref string, req server.InterruptRequest) (server.Interrupted, error) {
	var out server.Interrupted
	err := c.do(ctx, http.MethodPost, "sessions/"+url.PathEscape(ref)+"/interrupt", req, &out)
	return out, err
}

// PinTimeout bounds the pin read. Short on purpose: it sits on the
// launch path and its failure means the client's own configuration decides, so waiting on it
// is a worse outcome than not asking.
//
// @decision(DL-035)
const PinTimeout = 5 * time.Second

// OpenCodePin asks the deployment which OpenCode build its sandboxes
// run. Unauthenticated and outside APIPrefix, so it needs none of
// newRequest: no bearer is sent, which is the point — a client wants
// this before it has one. A scheme this build does not know is not an
// answer.
//
// @decision(DL-035)
func (c *Client) OpenCodePin(ctx context.Context) (server.OpenCodePin, error) {
	var pin server.OpenCodePin
	if c.BaseURL == "" {
		return pin, ErrNoServer
	}
	ctx, cancel := context.WithTimeout(ctx, PinTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+server.OpenCodePinPath, nil)
	if err != nil {
		return pin, err
	}
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return pin, fmt.Errorf("client: GET %s: %w", server.OpenCodePinPath, redactURL(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return server.OpenCodePin{}, problemOf(resp)
	}
	// Bounded: two fields from a server this client has not
	// authenticated to.
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return server.OpenCodePin{}, fmt.Errorf("client: GET %s: %w", server.OpenCodePinPath, err)
	}
	if err := json.Unmarshal(raw, &pin); err != nil {
		return server.OpenCodePin{}, fmt.Errorf("client: GET %s: decode response: %w", server.OpenCodePinPath, err)
	}
	if pin.Scheme != server.PinScheme {
		return server.OpenCodePin{}, fmt.Errorf("client: %s answered scheme %d, and this build reads %d",
			server.OpenCodePinPath, pin.Scheme, server.PinScheme)
	}
	return pin, nil
}
