package cli

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jimutt/spov/internal/server"
	"github.com/jimutt/spov/internal/server/client"
	"github.com/jimutt/spov/internal/store"
)

const anExport = `{"info":{"id":"ses_a","projectID":"p"},"messages":[]}`

func stdinOf(t *testing.T, text string) *os.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "in")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

// What --conversation cannot read starts nothing.
//
// @decision(DL-292)
func TestAConversationIsCheckedBeforeAnythingStarts(t *testing.T) {
	f := newAPIFixture(t)
	for name, tc := range map[string]struct {
		stdin string
		args  []string
		says  string
	}{
		"stdin for the TUI": {anExport, []string{"--conversation", "-"}, "--no-attach"},
		"no such file":      {"", []string{"--conversation", "nope.json"}, "nope.json"},
		"not an export":     {"{}", []string{"--json", "--conversation", "-"}, "not an OpenCode session export"},
	} {
		env := f.env
		env.Stdin = stdinOf(t, tc.stdin)
		if _, _, err := runWith(t, env, append([]string{"fly"}, tc.args...)...); err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: %v, want %q", name, err, tc.says)
		}
	}
	if f.provider.Running() != 0 {
		t.Error("a sandbox was started")
	}
}

// @decision(DL-292)
func TestFlySendsTheConversation(t *testing.T) {
	f := newAPIFixture(t)
	f.http.Close()
	f.srv.Close()
	var body string
	f.wrapHandler = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost && r.URL.Path == "/api/v1/sessions" {
				raw, _ := io.ReadAll(r.Body)
				body, r.Body = string(raw), io.NopCloser(bytes.NewReader(raw))
			}
			next.ServeHTTP(w, r)
		})
	}
	f.startServer()
	f.env.Client = client.New(f.http.URL, f.token)
	env := f.env
	env.Stdin = stdinOf(t, anExport)
	if _, stderr, err := runWith(t, env, "fly", "--json", "--name", "carry", "--conversation", "-"); err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	want, _ := server.PackConversations(strings.NewReader(anExport))
	if !strings.Contains(body, want) {
		t.Errorf("the request holds no conversation: %.200s", body)
	}
	if sess := f.session("carry"); sess.State != store.StateRunning || !sess.Request.Carried {
		t.Errorf("session %+v", sess)
	}
}

// @decision(DL-292)
func TestAnOlderServerIsSaidToBeTooOldForAConversation(t *testing.T) {
	f := newAPIFixture(t)
	f.http.Close()
	f.srv.Close()
	f.wrapHandler = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost && r.URL.Path == "/api/v1/sessions" {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"title":"Unprocessable Entity","status":422,"detail":"validation failed","errors":[{"message":"unexpected property","location":"body.conversation","value":{"conversation":"` + strings.Repeat("A", 200_000) + `"}}]}`))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	f.startServer()
	f.env.Client = client.New(f.http.URL, f.token)
	env := f.env
	env.Stdin = stdinOf(t, anExport)
	if _, _, err := runWith(t, env, "fly", "--json", "--conversation", "-"); err == nil || !strings.Contains(err.Error(), "too old for --conversation") {
		t.Errorf("got %v", err)
	}
}
