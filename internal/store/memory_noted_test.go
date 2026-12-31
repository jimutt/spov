package store

import (
	"context"
	"testing"
	"time"
)

// TestTheListingReadsNoWholeLog pins that the local store keeps what the
// sessions listing reads apart, since that is read every two seconds under
// the store's lock, and that a write that is undone leaves nothing there.
//
// @decision(DL-305) @decision(DL-071)
func TestTheListingReadsNoWholeLog(t *testing.T) {
	m := NewMemory()
	for i, name := range []string{"session.step.started", TurnStarted, "session.usage.updated", "permission.asked", "session.text.ended"} {
		m.indexEvent(Event{ID: name, SessionID: "s", Name: name, Pos: int64(i), Source: SourceEphemeral, CreatedAt: time.Now()})
	}
	if got := len(m.notedBySession["s"]); got != 3 {
		t.Errorf("%d events are kept apart, want the 3 the listing reads: %v", got, m.notedBySession["s"])
	}
	var undo []func()
	m.undo = &undo
	m.indexEvent(Event{ID: "more", SessionID: "s", Name: "form.created", Source: SourceEphemeral})
	for _, back := range undo {
		back()
	}
	if got := len(m.notedBySession["s"]); got != 3 {
		t.Errorf("after an undone write %d events are kept apart, want 3", got)
	}
	if _, err := m.Conversations().AttentionEvents(context.Background(), "org", []string{"s"}, 5); err != nil {
		t.Error(err)
	}
}
