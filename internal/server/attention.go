package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jimutt/spov/internal/auth"
	"github.com/jimutt/spov/internal/jobs"
	"github.com/jimutt/spov/internal/redact"
	"github.com/jimutt/spov/internal/store"
)

// The states of AttentionView.
//
// @decision(DL-305)
const (
	AttentionWorking = "working"
	AttentionAsking  = "asking"
	AttentionTurn    = "turn"
)

const (
	// attentionFrames is how many of a session's newest turn frames, and
	// of its newest ask frames, the listing reads.
	attentionFrames = 60
	// maxListedAsk is how large an ask the listing carries, as JSON.
	maxListedAsk = 8 << 10
	// wordEvents is how many of the newest things said are looked
	// through for the last of each side.
	wordEvents = 12
	// maxListedWords is how much of them the listing carries, in runes.
	maxListedWords = 600
)

// AttentionView says whether a running session works, asks something or
// waits for its owner, read from its stored log.
//
// @decision(DL-305)
type AttentionView struct {
	State string    `json:"state" enum:"working,asking,turn" doc:"working: the agent is at it; asking: a permission or a question is pending; turn: its turn is over and it waits for a message"`
	Since time.Time `json:"since" doc:"When it began to work, ask or wait"`
	// Ask is the oldest pending one, without its content when that is
	// too large for a listing.
	Ask          *AskEvent `json:"ask,omitempty" doc:"The oldest pending ask, when asking"`
	AskTruncated bool      `json:"ask_truncated,omitempty" doc:"The ask's content was left out for its size; the session's log has it"`
	Asks         int       `json:"asks,omitempty" doc:"How many asks are pending"`
	FromSubagent bool      `json:"from_subagent,omitempty" doc:"A subagent raised the ask"`
	// Asked and Said are the current turn's, from its log: the stored
	// messages an ask comes with are the turn before's.
	Asked string `json:"asked,omitempty" doc:"When asking, the last thing a person wrote in the main conversation, shortened"`
	Said  string `json:"said,omitempty" doc:"When asking, the last thing the agent said after it, shortened"`
	// @decision(DL-214)
	IdleStopsAt *time.Time `json:"idle_stops_at,omitempty" doc:"The earliest time the idle stop ends the sandbox, unless something happens in the session"`
}

// attentionOf reads a session's attention from its turn and ask frames,
// oldest first, leaving out what was stored before the current run
// started. The page reads an ask by the same rules (web/src/lib/asks.ts).
//
// @decision(DL-305) @decision(DL-020)
func attentionOf(frames []store.AttentionEvent, runStart time.Time) AttentionView {
	type pending struct {
		ask  *AskEvent
		conv string
		root bool
		at   time.Time
	}
	var asks []pending
	settle := func(done func(pending) bool) {
		kept := asks[:0]
		for _, a := range asks {
			if !done(a) {
				kept = append(kept, a)
			}
		}
		asks = kept
	}
	// The conversations with a turn running, by when it started.
	running := map[string]time.Time{}
	ended := runStart
	rootSeen := false
	turns := 0
	var firstTurn time.Time
	for _, f := range frames {
		ev := f.Event
		if ev.Source == store.SourceOpenCode {
			if turns++; turns == 1 {
				firstTurn = ev.CreatedAt
			}
		}
		if ev.CreatedAt.Before(runStart) {
			continue
		}
		at := ev.At
		if at.IsZero() {
			at = ev.CreatedAt
		}
		if ev.Source == store.SourceOpenCode {
			rootSeen = rootSeen || f.Root
			if !turnEnded(ev.Name) {
				running[ev.ConversationID] = at
				continue
			}
			delete(running, ev.ConversationID)
			// An interrupt drops a pending ask with no reply.
			settle(func(a pending) bool { return a.conv == ev.ConversationID })
			if f.Root {
				ended = at
				// The root's interrupt stops its subagents too, whose own
				// ends may never be stored.
				if ev.Name == "session.execution.interrupted" {
					clear(running)
				}
			}
			continue
		}
		ask := storedAsk(ev)
		if ask == nil {
			continue
		}
		if store.AskOpened(ev.Name) {
			if f.Ended {
				continue
			}
			asks = append(asks, pending{ask: ask, conv: ev.ConversationID, root: f.Root, at: at})
			continue
		}
		settle(func(a pending) bool { return a.ask.ID == ask.ID })
	}
	if len(asks) > 0 {
		first := asks[0]
		out := AttentionView{State: AttentionAsking, Since: first.at, Asks: len(asks), FromSubagent: !first.root}
		out.Ask, out.AskTruncated = listedAsk(first.ask)
		return out
	}
	if len(running) > 0 {
		var since time.Time
		for _, at := range running {
			if since.IsZero() || at.Before(since) {
				since = at
			}
		}
		return AttentionView{State: AttentionWorking, Since: since}
	}
	// A turn with more frames than were read began before the first of them.
	if turns >= attentionFrames && !rootSeen && !firstTurn.Before(runStart) {
		return AttentionView{State: AttentionWorking, Since: firstTurn}
	}
	return AttentionView{State: AttentionTurn, Since: ended}
}

// turnWords is the last thing a person wrote and the last the agent said
// after it, since the current run started.
//
// @decision(DL-305)
func turnWords(events []store.Event, runStart time.Time) (asked, said string) {
	for _, ev := range events {
		text := strings.TrimSpace(ev.Text)
		if text == "" || ev.CreatedAt.Before(runStart) {
			continue
		}
		if ev.Name != jobs.EventInboxEnqueued {
			said = text
		} else if storedRole(ev) == "user" {
			asked, said = text, ""
		}
	}
	return shorten(asked), shorten(said)
}

func shorten(s string) string {
	if r := []rune(s); len(r) > maxListedWords {
		return string(r[:maxListedWords]) + "…"
	}
	return s
}

// listedAsk is an ask as a listing carries it: whole, or without its
// content when it is too large. Never a part of it, since a person allows
// what they read.
//
// @decision(DL-305) @decision(DL-306)
func listedAsk(ask *AskEvent) (*AskEvent, bool) {
	raw, err := json.Marshal(ask)
	if err == nil && len(raw) <= maxListedAsk {
		return ask, false
	}
	return &AskEvent{ID: ask.ID, Kind: ask.Kind}, true
}

// jobAttention reports whether a job's session may say this. A job is
// supervised, so its turn's end is nobody's to answer unless a person
// took it over; and its asks are answered only in the states
// answerableJob takes.
//
// @decision(DL-305) @decision(DL-052)
func jobAttention(state store.JobState, view AttentionView) bool {
	switch state {
	case store.JobSteered:
		return true
	case store.JobRunning:
		return view.State != AttentionTurn
	case store.JobBlocked:
		return view.State == AttentionAsking
	}
	return false
}

// attentions reads the attention of a page's running sessions that are
// the caller's own, in one query. A session whose run or job is not known
// has none.
//
// @decision(DL-305) @decision(DL-018)
func (s *Server) attentions(ctx context.Context, p auth.Principal, sessions []store.Session, runs map[string][]store.Run, bySession map[string]store.Job) (map[string]AttentionView, error) {
	var ids []string
	for _, sess := range sessions {
		if sess.State == store.StateRunning && sess.OwnerID == p.UserID && len(runs[sess.ID]) > 0 {
			ids = append(ids, sess.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	frames, err := s.deps.Store.Conversations().AttentionEvents(ctx, p.OrgID, ids, attentionFrames)
	if err != nil {
		return nil, err
	}
	var asking []string
	out := make(map[string]AttentionView, len(ids))
	for _, sess := range sessions {
		if sess.State != store.StateRunning || sess.OwnerID != p.UserID || len(runs[sess.ID]) == 0 {
			continue
		}
		rs := runs[sess.ID]
		view := attentionOf(frames[sess.ID], rs[len(rs)-1].StartedAt)
		if j, ok := bySession[sess.ID]; ok && !jobAttention(j.State, view) {
			continue
		}
		if _, isJob := bySession[sess.ID]; !isJob && view.State != AttentionWorking {
			view.IdleStopsAt = s.idleStopsAt(sess, view, frames[sess.ID])
		}
		if view.State == AttentionAsking {
			asking = append(asking, sess.ID)
		}
		out[sess.ID] = view
	}
	if len(asking) == 0 {
		return out, nil
	}
	words, err := s.deps.Store.Conversations().TurnWords(ctx, p.OrgID, asking, wordEvents)
	if err != nil {
		return nil, err
	}
	for _, id := range asking {
		view := out[id]
		view.Asked, view.Said = turnWords(words[id], runs[id][len(runs[id])-1].StartedAt)
		out[id] = view
	}
	return out, nil
}

// idleStopsAt is the earliest the idle stop can come: its timeout after
// the newest thing known here, which leaves out what only lastActivity
// reads.
//
// @decision(DL-305) @decision(DL-214)
func (s *Server) idleStopsAt(sess store.Session, view AttentionView, frames []store.AttentionEvent) *time.Time {
	idle := s.svc.idleTimeoutOf(sess)
	if idle <= 0 {
		return nil
	}
	last := view.Since
	if n := len(frames); n > 0 {
		last = later(last, frames[n-1].Event.CreatedAt)
	}
	// @decision(DL-216)
	if sess.LastHeartbeatAt != nil {
		last = later(last, *sess.LastHeartbeatAt)
	}
	at := last.Add(idle)
	return &at
}

// withAttention sets the attention of a page of views. A failed read is
// warned about and leaves it out.
//
// @decision(DL-305)
func (s *Server) withAttention(ctx context.Context, p auth.Principal, sessions []store.Session, views []SessionView, runs map[string][]store.Run, jobs map[string]store.Job) {
	attention, err := s.attentions(ctx, p, sessions, runs, jobs)
	if err != nil {
		if ctx.Err() == nil {
			s.deps.Warn(fmt.Sprintf("attention: %s", redact.Error(err)))
		}
		return
	}
	for i, sess := range sessions {
		if a, ok := attention[sess.ID]; ok {
			views[i].Attention = &a
		}
	}
}
