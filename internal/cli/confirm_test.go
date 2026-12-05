package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/jimutt/spov/internal/store"
)

// stop --all asks before it cancels a job, refuses without a terminal
// unless --yes, and asks nothing when no job is among the sessions.
//
// @decision(DL-253)
func TestStopAllAsksBeforeItCancelsAJob(t *testing.T) {
	f := newAPIFixture(t)
	f.seedSession("plain", time.Minute)
	if _, _, err := runWith(t, f.env, "stop", "--all"); err != nil {
		t.Fatalf("no job among them: %v", err)
	}

	// A job that has already finished is not cancelled, so nothing asks.
	f = newAPIFixture(t)
	f.seedSession("finishing", time.Minute)
	f.seedJob("finishing", store.JobSucceeded)
	if _, _, err := runWith(t, f.env, "stop", "--all"); err != nil {
		t.Fatalf("a finished job among them: %v", err)
	}

	f = newAPIFixture(t)
	f.seedSession("worker", time.Minute)
	job := f.seedJob("worker", store.JobRunning)
	_, _, err := runWith(t, f.env, "stop", "--all")
	if err == nil || !strings.Contains(err.Error(), "pass --yes") || f.provider.Running() != 1 {
		t.Fatalf("off a terminal without --yes: %v, running %d", err, f.provider.Running())
	}
	var asked string
	f.env.Confirm = func(q string) (bool, error) { asked = q; return false, nil }
	if _, _, err := runWith(t, f.env, "stop", "--all"); err == nil || f.provider.Running() != 1 {
		t.Fatalf("a no: %v, running %d", err, f.provider.Running())
	}
	if !strings.Contains(asked, "Stop 1 session, cancelling 1 job ("+job.ID+")?") {
		t.Errorf("the question = %q", asked)
	}
	if _, _, err := runWith(t, f.env, "stop", "--all", "--yes"); err != nil || f.provider.Running() != 0 {
		t.Errorf("--yes: %v, running %d", err, f.provider.Running())
	}
}

// A removal asks, says what goes, and needs --yes off a terminal.
//
// @decision(DL-253)
func TestARemovalAsksAndNeedsYesOffATerminal(t *testing.T) {
	f := newAPIFixtureWithConfig(t, defaultConfig)
	f.putTemplate("acme", store.TemplateSettings{Description: "the backend"})
	if _, _, err := runWith(t, f.env, "templates", "remove", "acme"); err == nil || !strings.Contains(err.Error(), "pass --yes") {
		t.Errorf("templates remove off a terminal: %v", err)
	}
	var asked []string
	f.env.Confirm = func(q string) (bool, error) { asked = append(asked, q); return false, nil }
	_, _, _ = runWith(t, f.env, "templates", "remove", "acme")
	_, _, _ = runWith(t, f.env, "credentials", "remove", "codefloe")
	_, _, _ = runWith(t, f.env, "credentials", "remove", "npm", "--org")
	want := []string{"Remove the template acme?", "Remove the credential codefloe?", "Every member's new sessions lose it."}
	for i, w := range want {
		if i >= len(asked) || !strings.Contains(asked[i], w) {
			t.Errorf("question %d = %q, want it to say %q", i, asked, w)
		}
	}
	if _, _, err := runWith(t, f.env, "templates", "show", "acme"); err != nil {
		t.Errorf("a no removed the template: %v", err)
	}
}
