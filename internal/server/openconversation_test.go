package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jimutt/spov/internal/store"
)

// The route opens a session's first conversation once, on the launch's
// model, and answers a recorded one without reaching the sandbox.
//
// @decision(DL-269)
func TestOpeningAConversationCreatesItOnce(t *testing.T) {
	f := newSteerFixture(t)
	inter := interactiveFixture(t, f)
	ctx := context.Background()
	stored, err := f.svc.deps.Store.Sessions().Get(ctx, inter.OrgID, inter.ID)
	if err != nil {
		t.Fatal(err)
	}
	stored.Request.Model = "anthropic/claude-sonnet-4-5"
	if err := f.svc.deps.Store.Sessions().Update(ctx, stored); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := f.svc.OpenConversation(ctx, f.p, inter.ID)
		if err != nil || got.ID != "ses_created" {
			t.Fatalf("opened %+v, %v", got, err)
		}
	}
	var paths []string
	for _, c := range f.calls() {
		paths = append(paths, c.method+" "+c.path[strings.Index(c.path, "/api/"):])
	}
	if got := strings.Join(paths, ","); got != "POST /api/session,POST /api/session/ses_created/model" {
		t.Errorf("the sandbox saw %s", got)
	}
	sent, err := f.svc.Steer(ctx, f.p, inter.ID, SteerRequest{Text: "hello"})
	if err != nil || sent.Conversation != "ses_created" {
		t.Errorf("a message went to %q, %v", sent.Conversation, err)
	}
}

// @decision(DL-269)
func TestOpeningAConversationIsRefusedForAJobAndAStoppedSession(t *testing.T) {
	f := newSteerFixture(t, "ses_1")
	ctx := context.Background()
	_, err := f.svc.OpenConversation(ctx, f.p, f.sess.ID)
	if !errors.Is(err, ErrJobNotSteerable) {
		t.Errorf("a job's session: %v", err)
	}
	var answer huma.StatusError
	if !errors.As(toSteerHumaError(err), &answer) || answer.GetStatus() != http.StatusConflict {
		t.Errorf("a job's session answers %v", answer)
	}
	inter := interactiveFixture(t, f)
	stored, err := f.svc.deps.Store.Sessions().Get(ctx, inter.OrgID, inter.ID)
	if err != nil {
		t.Fatal(err)
	}
	stored.State = store.StateStopped
	if err := f.svc.deps.Store.Sessions().Update(ctx, stored); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.OpenConversation(ctx, f.p, inter.ID); !errors.Is(err, ErrSessionNotRunning) {
		t.Errorf("a stopped session: %v", err)
	}
	if n := len(f.calls()); n != 0 {
		t.Errorf("the sandbox saw %d requests", n)
	}
}
