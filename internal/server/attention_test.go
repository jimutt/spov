package server

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jimutt/spov/internal/auth"
	"github.com/jimutt/spov/internal/jobs"
	"github.com/jimutt/spov/internal/store"
)

// attn is one attention event for the table below, minute by minute.
func attn(minute int, conv, name, id string) store.AttentionEvent {
	at := recordedAt.Add(time.Duration(minute) * time.Minute)
	ev := store.Event{ConversationID: conv, Source: store.SourceOpenCode, Name: name, At: at, CreatedAt: at}
	if !strings.HasPrefix(name, "session.") {
		ev.Source = store.SourceEphemeral
		data := `{"id":"` + id + `","requestID":"` + id + `","action":"shell","resources":["npm publish"]}`
		if name == eventFormCreated {
			data = `{"form":{"id":"` + id + `","title":"Which one?","fields":[]}}`
		}
		ev.Raw = []byte(`{"type":"` + name + `","data":` + data + `}`)
	}
	return store.AttentionEvent{Event: ev, Root: conv == "root"}
}

// dropped is an ask whose conversation has ended a turn since.
func dropped(a store.AttentionEvent) store.AttentionEvent {
	a.Ended = true
	return a
}

// TestAttentionIsReadFromTheTurnAndItsAsks decides a session's attention
// by the rules the page reads its own log with.
//
// @decision(DL-305) @decision(DL-020)
func TestAttentionIsReadFromTheTurnAndItsAsks(t *testing.T) {
	const started, done, interrupted = "session.execution.started", "session.execution.succeeded", "session.execution.interrupted"
	run := recordedAt
	for name, tc := range map[string]struct {
		frames []store.AttentionEvent
		state  string
		since  int
		ask    string
		asks   int
		sub    bool
	}{
		"nothing yet waits for the first message": {nil, AttentionTurn, 0, "", 0, false},
		"a turn runs":                      {[]store.AttentionEvent{attn(1, "root", started, "")}, AttentionWorking, 1, "", 0, false},
		"a turn is over":                   {[]store.AttentionEvent{attn(1, "root", started, ""), attn(4, "root", done, "")}, AttentionTurn, 4, "", 0, false},
		"a permission is asked":            {[]store.AttentionEvent{attn(1, "root", started, ""), attn(2, "root", eventPermissionAsked, "per_1")}, AttentionAsking, 2, "per_1", 1, false},
		"it was answered":                  {[]store.AttentionEvent{attn(1, "root", started, ""), attn(2, "root", eventPermissionAsked, "per_1"), attn(3, "root", eventPermissionReplied, "per_1")}, AttentionWorking, 1, "", 0, false},
		"the oldest of two":                {[]store.AttentionEvent{attn(1, "root", started, ""), attn(2, "root", eventPermissionAsked, "per_1"), attn(3, "root", eventFormCreated, "frm_1")}, AttentionAsking, 2, "per_1", 2, false},
		"the second is left":               {[]store.AttentionEvent{attn(1, "root", started, ""), attn(2, "root", eventPermissionAsked, "per_1"), attn(3, "root", eventFormCreated, "frm_1"), attn(4, "root", eventPermissionReplied, "per_1")}, AttentionAsking, 3, "frm_1", 1, false},
		"an interrupt drops it":            {[]store.AttentionEvent{attn(1, "root", started, ""), attn(2, "root", eventPermissionAsked, "per_1"), attn(3, "root", interrupted, "")}, AttentionTurn, 3, "", 0, false},
		"a subagent asks":                  {[]store.AttentionEvent{attn(1, "root", started, ""), attn(2, "kid", started, ""), attn(3, "kid", eventPermissionAsked, "per_1")}, AttentionAsking, 3, "per_1", 1, true},
		"a subagent's own end":             {[]store.AttentionEvent{attn(1, "root", started, ""), attn(2, "kid", started, ""), attn(3, "kid", done, "")}, AttentionWorking, 1, "", 0, false},
		"a subagent works on":              {[]store.AttentionEvent{attn(1, "root", started, ""), attn(2, "kid", started, ""), attn(3, "root", done, "")}, AttentionWorking, 2, "", 0, false},
		"an interrupt ends both":           {[]store.AttentionEvent{attn(1, "root", started, ""), attn(2, "kid", started, ""), attn(3, "root", interrupted, "")}, AttentionTurn, 3, "", 0, false},
		"an earlier run's turn":            {[]store.AttentionEvent{attn(-9, "root", started, ""), attn(-8, "root", eventPermissionAsked, "per_1")}, AttentionTurn, 0, "", 0, false},
		"a turn longer than was read":      {slices.Repeat([]store.AttentionEvent{attn(3, "kid", started, ""), attn(3, "kid", done, "")}, attentionFrames/2), AttentionWorking, 3, "", 0, false},
		"an ask before a long log's turns": {append([]store.AttentionEvent{attn(2, "root", eventPermissionAsked, "per_1")}, slices.Repeat([]store.AttentionEvent{attn(3, "kid", started, ""), attn(3, "kid", done, "")}, attentionFrames/2)...), AttentionAsking, 2, "per_1", 1, false},
		"an ask its turn's end dropped":    {[]store.AttentionEvent{dropped(attn(2, "root", eventPermissionAsked, "per_1")), attn(4, "root", done, "")}, AttentionTurn, 4, "", 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			got := attentionOf(tc.frames, run)
			if got.State != tc.state || !got.Since.Equal(run.Add(time.Duration(tc.since)*time.Minute)) {
				t.Errorf("attention = %s since %s, want %s since minute %d", got.State, got.Since, tc.state, tc.since)
			}
			var id string
			if got.Ask != nil {
				id = got.Ask.ID
			}
			if id != tc.ask || got.Asks != tc.asks || got.FromSubagent != tc.sub {
				t.Errorf("ask = %q of %d, subagent %t; want %q of %d, %t", id, got.Asks, got.FromSubagent, tc.ask, tc.asks, tc.sub)
			}
		})
	}
}

// TestTheWordsBesideAnAskAreItsOwnTurns pins what a person decides an ask
// by: what they last wrote and what the agent said after it, never the
// turn before's.
//
// @decision(DL-305) @decision(DL-306)
func TestTheWordsBesideAnAskAreItsOwnTurns(t *testing.T) {
	put := func(minute int, name, role, text string) store.Event {
		return store.Event{
			Name: name, Text: text, Source: store.SourceOpenCode, CreatedAt: recordedAt.Add(time.Duration(minute) * time.Minute),
			Raw: []byte(`{"data":{"item":{"type":"` + role + `"}}}`),
		}
	}
	const ended = "session.text.ended"
	for name, tc := range map[string]struct {
		events      []store.Event
		asked, said string
	}{
		"both":                 {[]store.Event{put(1, jobs.EventInboxEnqueued, "user", "publish it"), put(2, ended, "", "the build is ready")}, "publish it", "the build is ready"},
		"nothing said yet":     {[]store.Event{put(1, ended, "", "done with the first"), put(2, jobs.EventInboxEnqueued, "user", "publish it")}, "publish it", ""},
		"spov's own is not it": {[]store.Event{put(1, jobs.EventInboxEnqueued, "user", "publish it"), put(2, jobs.EventInboxEnqueued, "synthetic", "go on")}, "publish it", ""},
		"an earlier run's":     {[]store.Event{put(-2, jobs.EventInboxEnqueued, "user", "old"), put(-1, ended, "", "old")}, "", ""},
	} {
		if asked, said := turnWords(tc.events, recordedAt); asked != tc.asked || said != tc.said {
			t.Errorf("%s: %q, %q; want %q, %q", name, asked, said, tc.asked, tc.said)
		}
	}
	if got := shorten(strings.Repeat("é", maxListedWords+5)); got != strings.Repeat("é", maxListedWords)+"…" {
		t.Errorf("long words came back %d bytes long", len(got))
	}
}

// TestAListedAskIsWholeOrEmpty pins that a person never allows a part of
// what they are shown.
//
// @decision(DL-305) @decision(DL-306)
func TestAListedAskIsWholeOrEmpty(t *testing.T) {
	small := &AskEvent{ID: "per_1", Kind: "permission", Action: "shell", Resources: []string{"npm publish"}, Call: "call_1"}
	if got, cut := listedAsk(small); cut || got != small {
		t.Errorf("a small ask came back as %+v, cut %t", got, cut)
	}
	large := &AskEvent{ID: "per_2", Kind: "permission", Action: "shell", Resources: []string{strings.Repeat("x", maxListedAsk)}}
	got, cut := listedAsk(large)
	if !cut || got.ID != "per_2" || got.Kind != "permission" || got.Action != "" || len(got.Resources) != 0 {
		t.Errorf("a large ask came back as %+v, cut %t", got, cut)
	}
}

// TestAJobSaysOnlyWhatItsStateAllows decides every job state, since a new
// one must not put a supervised session among those that wait.
//
// @decision(DL-305) @decision(DL-052)
func TestAJobSaysOnlyWhatItsStateAllows(t *testing.T) {
	all := []string{AttentionWorking, AttentionAsking, AttentionTurn}
	want := map[store.JobState][]string{
		store.JobRunning: {AttentionWorking, AttentionAsking},
		store.JobSteered: all,
		store.JobBlocked: {AttentionAsking},
	}
	for _, state := range []store.JobState{
		store.JobQueued, store.JobProvisioning, store.JobRunning, store.JobDelivering, store.JobSucceeded,
		store.JobFailed, store.JobBlocked, store.JobSteered, store.JobCancelled,
	} {
		for _, a := range all {
			got := jobAttention(state, AttentionView{State: a})
			if says := strings.Contains(strings.Join(want[state], " "), a); got != says {
				t.Errorf("a job that is %s says %s = %t, want %t", state, a, got, says)
			}
		}
	}
}

// TestTheListingSaysWhoWaitsForItsOwner reads it through the API: the
// row, its idle stop, the stamp an open list is woken by, and that nobody
// but the owner is told.
//
// @decision(DL-305) @decision(DL-018)
func TestTheListingSaysWhoWaitsForItsOwner(t *testing.T) {
	f := newIdleFixture(t, func(d *Deps) { d.Defaults.Sandbox.IdleTimeout = 30 * time.Minute })
	ctx := context.Background()
	owner := auth.Principal{OrgID: auth.LocalID, UserID: auth.LocalID}
	row := func() *AttentionView { return listByName(t, f.apiFixture)[f.row().Name].Attention }
	stamp := func() string { return f.srv.decorationStamp(ctx, owner, []store.Session{f.row()}) }

	f.clock.advance(time.Minute)
	f.put("session.execution.started", store.SourceOpenCode)
	if got := row(); got == nil || got.State != AttentionWorking || got.IdleStopsAt != nil {
		t.Fatalf("while a turn runs the row says %+v", got)
	}
	before := stamp()
	f.clock.advance(time.Minute)
	askOn(t, f.srv.svc, f.row(), eventPermissionAsked, "per_1", store.SourceEphemeral)
	got := row()
	if got == nil || got.State != AttentionAsking || got.Ask == nil || got.Ask.ID != "per_1" || got.Ask.Action != "glob" {
		t.Fatalf("with a pending ask the row says %+v", got)
	}
	if want := f.clock.now().Add(f.srv.svc.idleTimeoutOf(f.row())); got.IdleStopsAt == nil || !got.IdleStopsAt.Equal(want) {
		t.Errorf("the idle stop is at %v, want %s", got.IdleStopsAt, want)
	}
	asked := stamp()
	if asked == before {
		t.Error("the stamp did not move when the session asked; an open list would not show it")
	}
	f.clock.advance(time.Minute)
	f.put("session.execution.interrupted", store.SourceOpenCode)
	if got := row(); got == nil || got.State != AttentionTurn || !got.Since.Equal(f.clock.now()) {
		t.Errorf("after the turn the row says %+v", got)
	}

	other, err := f.srv.attentions(ctx, auth.Principal{OrgID: auth.LocalID, UserID: "somebody"}, []store.Session{f.row()},
		map[string][]store.Run{f.id: {{StartedAt: f.clock.now()}}}, nil)
	if err != nil || len(other) != 0 {
		t.Errorf("somebody else was told %+v, %v", other, err)
	}
}

// TestTheAttentionIndexNamesTheEventsItIsReadBy holds the three lists of
// names together: a partial index serves only a query that says its
// condition.
//
// @decision(DL-305)
func TestTheAttentionIndexNamesTheEventsItIsReadBy(t *testing.T) {
	dir := filepath.Join("..", "store", "postgres")
	for path, lists := range map[string][][]string{
		filepath.Join(dir, "migrations", "00048_events_attention.sql"): {store.AttentionNames, store.WordNames},
		filepath.Join(dir, "queries", "queries.sql"):                   {store.TurnNames, store.AskNames, store.WordNames, store.TurnNames[1:]},
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Join(strings.Fields(string(raw)), " ")
		for _, names := range lists {
			if want := "name in ('" + strings.Join(names, "', '") + "')"; !strings.Contains(text, want) {
				t.Errorf("%s does not say\n%s", path, want)
			}
		}
	}
}
