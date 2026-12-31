-- What the sessions listing reads of a running session on every tick of
-- an open stream: its newest turn and ask frames, and for one that asks,
-- the newest words of its turn. Built without blocking the recorder's
-- writes, which a large table would hold up for the whole build. A build
-- that failed leaves an index behind that serves nothing, so it is
-- dropped first.
--
-- The names are written again in the AttentionEvents and TurnWords
-- queries, since the planner uses a partial index only where the query
-- says its condition, and in store.AttentionNames and store.WordNames.
--
-- @decision(DL-305)

-- +goose NO TRANSACTION
-- +goose Up
drop index concurrently if exists events_attention;
create index concurrently events_attention on events (session_id, pos desc)
    where name in ('session.execution.started', 'session.execution.succeeded',
                   'session.execution.failed', 'session.execution.interrupted',
                   'permission.asked', 'permission.replied',
                   'form.created', 'form.replied', 'form.cancelled');
drop index concurrently if exists events_words;
create index concurrently events_words on events (session_id, pos desc)
    where name in ('session.text.ended', 'session.inbox.enqueued');

-- +goose Down
drop index concurrently if exists events_words;
drop index concurrently if exists events_attention;
