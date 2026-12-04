package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/jimutt/spov/internal/server"
	"github.com/jimutt/spov/internal/store"
)

// The session table names each session and leads its last column with
// the title, shown safely and clipped; the job table shows the title,
// else the goal, and a partial success.
//
// @decision(DL-250) @decision(DL-136)
func TestTheTablesShowTitles(t *testing.T) {
	now := time.Now()
	var out bytes.Buffer
	env := &Env{Out: &out, Err: &bytes.Buffer{}}
	long := strings.Repeat("word ", 30)
	sessions := []server.SessionView{
		{ID: "01SESSIONID000000000000001", Name: "morning", State: store.StateRunning, CreatedAt: now.Add(-time.Hour),
			Title: "Fix the \x1b[2Jflaky test"},
		{ID: "01SESSIONID000000000000002", Name: "evening", State: store.StateStopped, CreatedAt: now.Add(-time.Hour), Title: long},
		{ID: "01SESSIONID000000000000003", Name: "untitled", State: store.StateStopped, CreatedAt: now.Add(-time.Hour)},
	}
	if err := writeSessionTable(env, sessions, now); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.HasPrefix(got, "NAME") || !strings.Contains(strings.SplitN(got, "\n", 2)[0], "TITLE") ||
		strings.Contains(got, "01SESSIONID") {
		t.Errorf("header or ID column:\n%s", got)
	}
	if strings.ContainsRune(got, 0x1b) || !strings.Contains(got, `Fix the \x1b[2Jflaky test`) {
		t.Errorf("a title is not shown safely:\n%q", got)
	}
	for _, line := range strings.Split(got, "\n") {
		if strings.HasPrefix(line, "evening") && (!strings.HasSuffix(line, "…") || strings.Count(line, "word") > titleMax/5) {
			t.Errorf("a long title is not clipped: %q", line)
		}
		if strings.HasPrefix(line, "untitled") && !strings.HasSuffix(line, "-") {
			t.Errorf("a session with no title: %q", line)
		}
	}

	out.Reset()
	jobs := []server.JobView{
		{ID: "01JOBA", Kind: store.JobKindPR, State: store.JobSucceeded, Partial: true, CreatedAt: now, Title: "Bump OpenCode", Goal: "goal a"},
		{ID: "01JOBB", Kind: store.JobKindReport, State: store.JobRunning, CreatedAt: now, Goal: "audit the routes\nin detail"},
	}
	if err := writeJobTable(env, jobs, now); err != nil {
		t.Fatal(err)
	}
	got = out.String()
	for _, want := range []string{"TITLE", "succeeded, partly", "Bump OpenCode", "audit the routes"} {
		if !strings.Contains(got, want) {
			t.Errorf("the job table lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "goal a") || strings.Contains(got, "in detail") {
		t.Errorf("the job table shows a goal beside a title, or a goal's second line:\n%s", got)
	}
}
