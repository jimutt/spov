package postgres

import (
	"context"
	"errors"
	"math"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/jimutt/spov/internal/store"
	"github.com/jimutt/spov/internal/store/postgres/sqlcgen"
)

// pgConversations implements store.ConversationStore. Idempotency is the
// schema's: the unique indexes and the conflict clauses in queries.sql
// are what make a repeated write one row.
//
// @decision(DL-017)
type pgConversations struct{ s *Store }

func (p pgConversations) UpsertConversation(ctx context.Context, c store.Conversation) (store.Conversation, error) {
	now := p.s.now()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	// A nil parent keeps the stored one. @decision(DL-110)
	var parent *string
	if c.ParentOpenCodeID != "" {
		parent = &c.ParentOpenCodeID
	}
	row, err := p.s.q.UpsertConversation(ctx, sqlcgen.UpsertConversationParams{
		ID: c.ID, OrgID: c.OrgID, SessionID: c.SessionID, OpencodeID: c.OpenCodeID,
		Title: c.Title, CreatedAt: ts(c.CreatedAt), UpdatedAt: ts(now), Info: nonEmpty(c.Info),
		ParentOpencodeID: parent,
	})
	if err != nil {
		return store.Conversation{}, mapErr("upsert conversation", err)
	}
	return conversationFromRow(row), nil
}

func (p pgConversations) ListConversations(ctx context.Context, orgID, sessionID string) ([]store.Conversation, error) {
	rows, err := p.s.q.ListConversations(ctx, sqlcgen.ListConversationsParams{OrgID: orgID, SessionID: sessionID})
	if err != nil {
		return nil, mapErr("list conversations", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]store.Conversation, 0, len(rows))
	for _, r := range rows {
		out = append(out, conversationFromRow(sqlcgen.Conversation{
			ID: r.ID, OrgID: r.OrgID, SessionID: r.SessionID, OpencodeID: r.OpencodeID, Title: r.Title,
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ParentOpencodeID: r.ParentOpencodeID,
			SeqBase: r.SeqBase, SeqAfter: r.SeqAfter,
		}))
	}
	return out, nil
}

// ConversationInfos implements store.ConversationStore.
//
// @decision(DL-131)
func (p pgConversations) ConversationInfos(ctx context.Context, orgID, sessionID string) (map[string][]byte, error) {
	rows, err := p.s.q.ConversationInfos(ctx, sqlcgen.ConversationInfosParams{OrgID: orgID, SessionID: sessionID})
	if err != nil {
		return nil, mapErr("conversation infos", err)
	}
	out := make(map[string][]byte, len(rows))
	for _, r := range rows {
		out[r.ID] = r.Info
	}
	return out, nil
}

// StoredSize implements store.ConversationStore.
//
// @decision(DL-131)
func (p pgConversations) StoredSize(ctx context.Context, orgID, sessionID string) (store.StoredSize, error) {
	r, err := p.s.q.StoredSize(ctx, sqlcgen.StoredSizeParams{OrgID: orgID, SessionID: sessionID})
	if err != nil {
		return store.StoredSize{}, mapErr("stored size", err)
	}
	return store.StoredSize{
		Conversations: int(r.Conversations),
		Rows:          r.EventRows + r.MessageRows,
		Bytes:         r.EventBytes + r.MessageBytes,
	}, nil
}

// PutMessages writes the batch in one transaction. The composite
// foreign key is what refuses a message naming a different org or
// session than its conversation, and mapErr turns that into
// ErrNotFound, so both stores answer the same. A message that changed
// nothing returns no row.
//
// @decision(DL-131)
func (p pgConversations) PutMessages(ctx context.Context, msgs []store.Message) (store.MessageWrite, error) {
	if len(msgs) == 0 {
		return store.MessageWrite{}, nil
	}
	var w store.MessageWrite
	put := func(s *Store) error {
		for _, m := range msgs {
			if m.CreatedAt.IsZero() {
				m.CreatedAt = s.now()
			}
			// Never nil, matching what the events path does and what
			// the column's default gives.
			raw := m.Raw
			if raw == nil {
				raw = []byte{}
			}
			row, err := s.q.PutMessage(ctx, sqlcgen.PutMessageParams{
				ID: m.ID, OrgID: m.OrgID, SessionID: m.SessionID, ConversationID: m.ConversationID,
				OpencodeID: m.OpenCodeID, Role: m.Role, Text: m.Text, At: ts(m.At),
				Raw: raw, CreatedAt: ts(m.CreatedAt),
			})
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return mapErr("put message", err)
			}
			w.Changed++
			if row.Inserted {
				w.Added++
			}
			w.Bytes += row.NewBytes - row.OldBytes
		}
		return nil
	}
	if err := p.s.atomically(ctx, put); err != nil {
		return store.MessageWrite{}, err
	}
	return w, nil
}

// recentRow is one row of a RecentMessages read, with the bytes of it
// and every newer one.
type recentRow struct {
	msg     store.Message
	running int64
}

// RecentMessages implements store.ConversationStore: one query, which
// reads the newest rows of the session's (or the conversation's) index
// and stops at the limit.
//
// @decision(DL-131)
func (p pgConversations) RecentMessages(ctx context.Context, orgID, sessionID, conversationID string, limit int, maxBytes int64) ([]store.Message, bool, error) {
	if limit <= 0 {
		return nil, false, nil
	}
	if maxBytes <= 0 {
		maxBytes = math.MaxInt64
	}
	// One more than the limit, so a full read says whether more exist.
	rowLimit := int32(min(limit, math.MaxInt32-1) + 1)
	var rows []recentRow
	if conversationID == "" {
		got, err := p.s.q.RecentSessionMessages(ctx, sqlcgen.RecentSessionMessagesParams{
			OrgID: orgID, SessionID: sessionID, RowLimit: rowLimit, MaxBytes: maxBytes,
		})
		if err != nil {
			return nil, false, mapErr("recent messages", err)
		}
		for _, r := range got {
			rows = append(rows, recentRow{messageFromRow(sqlcgen.Message{
				ID: r.ID, OrgID: r.OrgID, SessionID: r.SessionID, ConversationID: r.ConversationID,
				OpencodeID: r.OpencodeID, Role: r.Role, Text: r.Text, At: r.At, CreatedAt: r.CreatedAt, Raw: r.Raw,
			}), r.Running})
		}
	} else {
		got, err := p.s.q.RecentConversationMessages(ctx, sqlcgen.RecentConversationMessagesParams{
			OrgID: orgID, SessionID: sessionID, ConversationID: conversationID, RowLimit: rowLimit, MaxBytes: maxBytes,
		})
		if err != nil {
			return nil, false, mapErr("recent messages", err)
		}
		for _, r := range got {
			rows = append(rows, recentRow{messageFromRow(sqlcgen.Message{
				ID: r.ID, OrgID: r.OrgID, SessionID: r.SessionID, ConversationID: r.ConversationID,
				OpencodeID: r.OpencodeID, Role: r.Role, Text: r.Text, At: r.At, CreatedAt: r.CreatedAt, Raw: r.Raw,
			}), r.Running})
		}
	}
	// Newest first: keep those that fit, then put them oldest first.
	var out []store.Message
	for _, r := range rows {
		if len(out) == limit || r.running > maxBytes {
			break
		}
		out = append(out, r.msg)
	}
	slices.Reverse(out)
	return out, len(rows) > len(out), nil
}

// atomically runs fn inside the current transaction, or a new one when
// there is none.
func (s *Store) atomically(ctx context.Context, fn func(*Store) error) error {
	if s.inTx {
		return fn(s)
	}
	return s.Tx(ctx, func(tx store.Store) error { return fn(tx.(*Store)) })
}

func (p pgConversations) ListMessages(ctx context.Context, orgID, sessionID string) ([]store.Message, error) {
	rows, err := p.s.q.ListMessages(ctx, sqlcgen.ListMessagesParams{OrgID: orgID, SessionID: sessionID})
	if err != nil {
		return nil, mapErr("list messages", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]store.Message, 0, len(rows))
	for _, r := range rows {
		out = append(out, messageFromRow(r))
	}
	return out, nil
}

func (p pgConversations) LastMessages(ctx context.Context, orgID string, sessionIDs []string) (map[string]store.Message, error) {
	out := map[string]store.Message{}
	if len(sessionIDs) == 0 {
		return out, nil
	}
	rows, err := p.s.q.LastMessages(ctx, sqlcgen.LastMessagesParams{OrgID: orgID, SessionIds: sessionIDs})
	if err != nil {
		return nil, mapErr("last messages", err)
	}
	for _, r := range rows {
		out[r.SessionID] = messageFromRow(r)
	}
	return out, nil
}

// AttentionEvents implements store.ConversationStore.
//
// @decision(DL-305)
func (p pgConversations) AttentionEvents(ctx context.Context, orgID string, sessionIDs []string, perKind int) (map[string][]store.AttentionEvent, error) {
	out := map[string][]store.AttentionEvent{}
	if len(sessionIDs) == 0 {
		return out, nil
	}
	rows, err := p.s.q.AttentionEvents(ctx, sqlcgen.AttentionEventsParams{
		OrgID: orgID, SessionIds: sessionIDs, PerKind: int32(perKind), //nolint:gosec // a small constant
	})
	if err != nil {
		return nil, mapErr("attention events", err)
	}
	for _, r := range rows {
		out[r.SessionID] = append(out[r.SessionID], store.AttentionEvent{Root: r.Root, Ended: r.Ended, Event: eventFromRow(sqlcgen.Event{
			ID: r.ID, OrgID: orgID, SessionID: r.SessionID, ConversationID: r.ConversationID,
			Source: r.Source, Pos: r.Pos, Name: r.Name, At: r.At, Raw: r.Raw, CreatedAt: r.CreatedAt,
		})})
	}
	return out, nil
}

// TurnWords implements store.ConversationStore.
//
// @decision(DL-305)
func (p pgConversations) TurnWords(ctx context.Context, orgID string, sessionIDs []string, perSession int) (map[string][]store.Event, error) {
	out := map[string][]store.Event{}
	if len(sessionIDs) == 0 {
		return out, nil
	}
	rows, err := p.s.q.TurnWords(ctx, sqlcgen.TurnWordsParams{
		OrgID: orgID, SessionIds: sessionIDs, PerSession: int32(perSession), //nolint:gosec // a small constant
	})
	if err != nil {
		return nil, mapErr("turn words", err)
	}
	for _, r := range rows {
		out[r.SessionID] = append(out[r.SessionID], eventFromRow(sqlcgen.Event(r)))
	}
	return out, nil
}

// Titles implements store.ConversationStore.
//
// @decision(DL-149)
func (p pgConversations) Titles(ctx context.Context, orgID string, sessionIDs []string) (map[string]string, error) {
	out := map[string]string{}
	if len(sessionIDs) == 0 {
		return out, nil
	}
	rows, err := p.s.q.ConversationTitles(ctx, sqlcgen.ConversationTitlesParams{OrgID: orgID, SessionIds: sessionIDs})
	if err != nil {
		return nil, mapErr("conversation titles", err)
	}
	for _, r := range rows {
		if r.Title != "" {
			out[r.SessionID] = r.Title
		}
	}
	return out, nil
}

// PutEvents inserts one at a time inside one transaction, so a batch
// lands whole or not at all. A frame the index already holds comes back
// as no row, which is the skip the interface promises.
func (p pgConversations) PutEvents(ctx context.Context, evs []store.Event) ([]store.Event, error) {
	if len(evs) == 0 {
		return nil, nil
	}
	for _, ev := range evs {
		if err := ev.Validate(); err != nil {
			return nil, err
		}
	}
	var out []store.Event
	put := func(s *Store) error {
		for _, ev := range evs {
			if ev.CreatedAt.IsZero() {
				ev.CreatedAt = s.now()
			}
			var conv *string
			if ev.ConversationID != "" {
				id := ev.ConversationID
				conv = &id
			}
			raw := ev.Raw
			if raw == nil {
				raw = []byte{}
			}
			// 0 means "no sequence" and is stored as NULL, so a
			// seq-less row is absent from the dedup key rather than
			// colliding with every other seq-less row of its
			// conversation.
			//
			// @decision(DL-017)
			var seq *int64
			if ev.Seq != 0 {
				n := ev.Seq
				seq = &n
			}
			row, err := s.q.InsertEvent(ctx, sqlcgen.InsertEventParams{
				ID: ev.ID, OrgID: ev.OrgID, SessionID: ev.SessionID, ConversationID: conv,
				Source: string(ev.Source), Seq: seq, Name: ev.Name, Text: ev.Text,
				At: ts(ev.At), Raw: raw, CreatedAt: ts(ev.CreatedAt),
			})
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return mapErr("insert event", err)
			}
			out = append(out, eventFromRow(row))
		}
		return nil
	}
	if err := p.s.atomically(ctx, put); err != nil {
		return nil, err
	}
	return out, nil
}

// LastEvent reads the newest row by Pos. Backed by the events_tail
// index, so it costs one lookup rather than a scan of the log.
//
// @decision(DL-018)
func (p pgConversations) LastEvent(ctx context.Context, orgID, sessionID string) (store.Event, error) {
	row, err := p.s.q.LastEvent(ctx, sqlcgen.LastEventParams{OrgID: orgID, SessionID: sessionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Event{}, store.ErrNotFound
	}
	if err != nil {
		return store.Event{}, mapErr("last event", err)
	}
	return eventFromRow(row), nil
}

// FindEvent is the newest event of a name whose raw frame contains the
// given bytes.
//
// @decision(DL-052)
func (p pgConversations) FindEvent(ctx context.Context, orgID, sessionID, name string, contains []byte) (store.Event, error) {
	row, err := p.s.q.FindEvent(ctx, sqlcgen.FindEventParams{OrgID: orgID, SessionID: sessionID, Name: name, Contains: contains})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Event{}, store.ErrNotFound
	}
	if err != nil {
		return store.Event{}, mapErr("find event", err)
	}
	return eventFromRow(row), nil
}

// SetSeqOffset implements store.ConversationStore.
//
// @decision(DL-089)
func (p pgConversations) SetSeqOffset(ctx context.Context, orgID, conversationID string, base, after int64) error {
	n, err := p.s.q.SetSeqOffset(ctx, sqlcgen.SetSeqOffsetParams{ID: conversationID, OrgID: orgID, SeqBase: base, SeqAfter: after})
	if err != nil {
		return mapErr("set seq offset", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// LastSeqs is each conversation's highest stored durable sequence.
//
// @decision(DL-017)
func (p pgConversations) LastSeqs(ctx context.Context, orgID, sessionID string) (map[string]int64, error) {
	rows, err := p.s.q.LastSeqs(ctx, sqlcgen.LastSeqsParams{OrgID: orgID, SessionID: sessionID})
	if err != nil {
		return nil, mapErr("last sequences", err)
	}
	out := map[string]int64{}
	for _, r := range rows {
		if r.LastSeq > 0 {
			out[r.ConversationID] = r.LastSeq
		}
	}
	return out, nil
}

// LastEventExcept is LastEvent passing over the named events.
//
// @decision(DL-021)
func (p pgConversations) LastEventExcept(ctx context.Context, orgID, sessionID string, except []string) (store.Event, error) {
	if except == nil {
		except = []string{}
	}
	row, err := p.s.q.LastEventExcept(ctx, sqlcgen.LastEventExceptParams{OrgID: orgID, SessionID: sessionID, SkippedNames: except})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Event{}, store.ErrNotFound
	}
	if err != nil {
		return store.Event{}, mapErr("last event", err)
	}
	return eventFromRow(row), nil
}

func (p pgConversations) ListEvents(ctx context.Context, orgID, sessionID string, after int64, limit int) ([]store.Event, error) {
	if limit <= 0 {
		limit = math.MaxInt32
	}
	rows, err := p.s.q.ListEvents(ctx, sqlcgen.ListEventsParams{
		OrgID: orgID, SessionID: sessionID, Pos: after, Limit: int32(min(limit, math.MaxInt32)),
	})
	if err != nil {
		return nil, mapErr("list events", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]store.Event, 0, len(rows))
	for _, r := range rows {
		out = append(out, eventFromRow(r))
	}
	return out, nil
}
