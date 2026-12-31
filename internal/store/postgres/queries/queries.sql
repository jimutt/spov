-- name: CreateSession :exec
insert into sessions (id, org_id, owner_id, name, state, sandbox_id, request, clones,
                      landing, error, created_at, updated_at, stopped_at, credentials, booted,
                      routed_credentials)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16);

-- name: GetSessionByID :one
select * from sessions where id = $1 and org_id = $2;

-- name: GetLiveSessionByName :one
select * from sessions
where org_id = $1 and name = $2 and state in ('starting', 'running');

-- name: UpdateSession :execrows
update sessions
set owner_id = $3, name = $4, state = $5, sandbox_id = $6, request = $7, clones = $8,
    landing = $9, error = $10, updated_at = $11, stopped_at = $12, credentials = $13, booted = $14,
    routed_credentials = $15
where id = $1 and org_id = $2;

-- name: MarkSessionStopped :execrows
-- @decision(DL-011)
update sessions
set state = $3, stopped_at = $4, error = $5, updated_at = $6
where id = $1 and org_id = $2 and state in ('starting', 'running');

-- name: PutSessionProxyCA :execrows
-- @decision(DL-034)
insert into session_proxy_cas (session_id, org_id, ciphertext, nonce, key_version, created_at)
select s.id, s.org_id, $3, $4, $5, $6 from sessions s where s.id = $1 and s.org_id = $2
on conflict (session_id) do update
set ciphertext = excluded.ciphertext, nonce = excluded.nonce, key_version = excluded.key_version;

-- name: DeleteSessionProxyCA :exec
-- @decision(DL-034)
delete from session_proxy_cas where session_id = $1 and org_id = $2;

-- name: GetSessionProxyCA :one
-- @decision(DL-034)
select ciphertext, nonce, key_version from session_proxy_cas
where session_id = $1 and org_id = $2;

-- name: PutSessionModelVariants :execrows
-- @decision(DL-159)
insert into session_model_variants (session_id, org_id, sandbox_id, models, updated_at)
-- Only while the session runs on that sandbox; the row is held for
-- share, so a stop waits for the write and then deletes it.
select s.id, s.org_id, $3, $4, $5 from sessions s
where s.id = $1 and s.org_id = $2 and s.sandbox_id = $3 and s.state = 'running'
for share of s
on conflict (session_id) do update
set sandbox_id = excluded.sandbox_id, models = excluded.models, updated_at = excluded.updated_at;

-- name: GetSessionModelVariants :one
-- @decision(DL-159)
select s.id, v.sandbox_id, v.models from sessions s
left join session_model_variants v on v.session_id = s.id and v.org_id = s.org_id
where s.id = $1 and s.org_id = $2;

-- name: DeleteSessionModelVariants :exec
-- @decision(DL-159)
delete from session_model_variants where session_id = $1 and org_id = $2;

-- name: SetSessionGitToken :execrows
-- @decision(DL-021)
update sessions
set git_token_minted_at = $3, git_token_expires_at = $4, updated_at = $5
where id = $1 and org_id = $2;

-- name: SetSessionOpenCodeGrant :execrows
-- @decision(DL-015)
update sessions
set opencode_grant = $3, updated_at = $4
where id = $1 and org_id = $2;

-- name: SetSessionHeartbeat :execrows
-- @decision(DL-216)
update sessions
set last_heartbeat_at = $3
where id = $1 and org_id = $2;

-- name: SessionsByIDs :many
-- @decision(DL-101)
select * from sessions where org_id = $1 and id = any(sqlc.arg(ids)::text[]);

-- name: GetSessionBySandbox :one
select * from sessions where sandbox_id = $1 and sandbox_id <> '';

-- name: ListLiveSessions :many
select * from sessions where state in ('starting', 'running') order by id;

-- name: CountLiveSessionsForOwner :one
-- The session of an UNFINISHED job is excluded: jobs have their own
-- quota, and counting one against both would let a queue of jobs lock a
-- person out of their own interactive tooling — which is the
-- interference the separate limit exists to prevent.
--
-- The job's state is what decides it, not merely the existence of a job
-- row. A terminal job stops counting against the job quota, so a
-- session still running under one — a terminate that failed, leaving a
-- billing sandbox — would otherwise be counted by neither limit. It
-- falls back to the session quota here, which is where an unowned live
-- sandbox belongs.
--
-- A held sync job's session (a finished sync job whose session is live
-- with a sandbox) is excluded too: the job quota counts it.
--
-- @decision(DL-045) @decision(DL-101)
select count(*) from sessions s
where s.org_id = $1 and s.owner_id = $2 and s.state in ('starting', 'running')
  and not exists (
    select 1 from jobs j
    where j.session_id = s.id and j.org_id = s.org_id
      and (j.state not in ('succeeded', 'failed', 'cancelled')
           or (j.kind = 'sync' and j.state in ('succeeded', 'failed') and s.sandbox_id <> ''))
  );

-- name: LockOwnerForQuota :exec
-- Serialises a user's concurrent creates. count(*) takes no locks, so
-- without this two transactions both read "one short of the limit" and
-- both insert; the transaction gives atomicity, not mutual exclusion.
-- Transaction-scoped, so it releases on commit or rollback with no
-- unlock call to leak.
select pg_advisory_xact_lock(hashtext($1), hashtext($2));

-- name: LockUserCredential :exec
-- Serialises the refresh of one user's credential across replicas. The
-- first key is namespaced so it never meets LockOwnerForQuota's.
-- @decision(DL-015)
select pg_advisory_xact_lock(hashtext('credential:' || sqlc.arg(org_id)::text), hashtext(sqlc.arg(user_id)::text || ':' || sqlc.arg(platform)::text));

-- name: LockSession :one
select id from sessions where id = $1 and org_id = $2 for no key update;

-- name: RequestSessionCancel :execrows
update sessions
set cancel_requested_at = $3, updated_at = $3
where id = $1 and org_id = $2 and state = 'starting';

-- name: ClearSessionCancel :exec
update sessions
set cancel_requested_at = null
where id = $1 and org_id = $2 and state not in ('starting', 'running');

-- name: SessionCancelRequested :one
select coalesce(cancel_requested_at is not null, false)::boolean as cancelled
from sessions where id = $1 and org_id = $2 for update;

-- name: CreateMint :exec
insert into mints (id, org_id, session_id, user_id, port, expires_at, created_at)
values ($1, $2, $3, $4, $5, $6, $7);

-- name: ListMintsBySession :many
select * from mints where org_id = $1 and session_id = $2 order by id;

-- name: CountMintsSince :one
select count(*) from mints where org_id = $1 and session_id = $2 and created_at >= $3;

-- name: SetMintExpiry :execrows
update mints set expires_at = $3 where id = $1 and org_id = $2;

-- name: CreateUser :exec
insert into users (id, org_id, email, name, github_login, admin, git_name, git_email,
                   default_model, quota, last_login_at, created_at, updated_at,
                   default_git_access, default_job_git_access, default_job_duration_seconds,
                   github_id, kind)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18);

-- name: GetUser :one
select * from users where id = $1 and org_id = $2;

-- name: GetUserByEmail :one
select * from users where org_id = $1 and lower(email) = lower($2);

-- name: GetUserByGithubID :one
select * from users where org_id = $1 and github_id = $2;

-- name: ListUsersByGithubLogin :many
-- Only rows bound to an account: a login is a label of one.
-- @decision(DL-128)
select * from users
where org_id = $1 and github_id is not null and lower(github_login) = lower(sqlc.arg(login)::text)
order by id;

-- name: BindUserGithub :execrows
-- Binds a row to its account once. A row already bound is never moved:
-- the update touches only a row with no account yet.
-- @decision(DL-128)
-- A service account is never bound (DL-140).
update users set github_id = $3, updated_at = $4
where id = $1 and org_id = $2 and github_id is null and kind = 'person';

-- name: ListUsers :many
select * from users where org_id = $1 order by id;

-- name: UpdateUser :execrows
update users
set email = $3, name = $4, github_login = $5, admin = $6, git_name = $7,
    git_email = $8, default_model = $9, quota = $10, last_login_at = $11,
    updated_at = $12, default_git_access = $13, default_job_git_access = $14,
    default_job_duration_seconds = $15
where id = $1 and org_id = $2;

-- name: DisableUser :execrows
-- Sets a service account's disabled_at once; a person's row is never
-- matched.
-- @decision(DL-140)
update users set disabled_at = coalesce(disabled_at, $3), updated_at = $4
where id = $1 and org_id = $2 and kind = 'service';

-- name: DeleteUser :execrows
delete from users where id = $1 and org_id = $2;

-- name: CreateAPIToken :exec
insert into api_tokens (id, org_id, user_id, token_hash, name, last_used_at,
                        expires_at, revoked_at, created_at, updated_at, issued_by)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: GetAPITokenByHash :one
select * from api_tokens where token_hash = $1;

-- name: GetAPIToken :one
select * from api_tokens where id = $1 and org_id = $2;

-- name: ListAPITokensByUser :many
select * from api_tokens where org_id = $1 and user_id = $2 order by id;

-- name: ListAPITokensIssuedBy :many
-- The tokens an admin issued for service accounts (DL-141).
select * from api_tokens where org_id = $1 and issued_by = $2 order by id;

-- name: TouchAPIToken :execrows
update api_tokens set last_used_at = $3 where id = $1 and org_id = $2;

-- name: RevokeAPIToken :execrows
update api_tokens
set revoked_at = coalesce(revoked_at, $3), updated_at = $4
where id = $1 and org_id = $2;

-- name: CreateDeviceCode :exec
insert into device_codes (id, org_id, device_code_hash, user_code, user_id, status,
                          name, expires_at, last_polled_at, interval_s, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: GetDeviceCodeByHash :one
select * from device_codes where device_code_hash = $1;

-- name: GetDeviceCodeByUserCode :one
select * from device_codes where user_code = $1;

-- name: UpdateDeviceCode :execrows
-- org_id is written too: a device code is created in the default org and
-- takes the approving user's org, so omitting it would silently diverge
-- from the memory store the moment a second org exists.
update device_codes
set org_id = $2, user_id = $3, status = $4, name = $5, expires_at = $6,
    last_polled_at = $7, interval_s = $8, updated_at = $9
where id = $1;

-- name: DeleteDeviceCode :execrows
delete from device_codes where id = $1;

-- name: DeleteExpiredDeviceCodes :execrows
delete from device_codes where expires_at < $1;

-- name: PutUserCredential :exec
insert into user_credentials (id, org_id, user_id, platform, ciphertext, nonce,
                              key_version, verified_as, created_at, updated_at,
                              scopes, expires_at, route)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
on conflict (org_id, user_id, platform) do update
set ciphertext = excluded.ciphertext, nonce = excluded.nonce,
    key_version = excluded.key_version, verified_as = excluded.verified_as,
    updated_at = excluded.updated_at, scopes = excluded.scopes,
    expires_at = excluded.expires_at, route = excluded.route;

-- name: GetUserCredential :one
select * from user_credentials where org_id = $1 and user_id = $2 and platform = $3;

-- name: ListUserCredentials :many
select * from user_credentials where org_id = $1 and user_id = $2 order by platform;

-- name: DeleteUserCredential :execrows
delete from user_credentials where org_id = $1 and user_id = $2 and platform = $3;

-- name: ListAllowlist :many
-- collate "C" so the order is the same bytewise order the memory store
-- sorts by: under a locale collation the database ignores punctuation
-- on the first pass, and the two stores would disagree on addresses
-- like a-b@x.com and ab@x.com. Account entries have no address and
-- come first, by ID.
select * from allowlist_entries where org_id = $1 order by email collate "C", github_id;

-- name: GetAllowlistEntry :one
select * from allowlist_entries where org_id = $1 and email = $2 and github_id is null;

-- name: GetAllowlistAccount :one
-- @decision(DL-128)
select * from allowlist_entries where org_id = $1 and github_id = $2;

-- name: ListAllowlistByLogin :many
-- The login is a label, refreshed at sign-in; more than one row can
-- carry a stale one.
-- @decision(DL-128)
select * from allowlist_entries
where org_id = $1 and github_id is not null and lower(github_login) = lower(sqlc.arg(login)::text)
order by github_id;

-- name: PutAllowlistEntry :exec
-- created_at is kept on conflict: re-granting admin must not restate
-- when the address was first allowed in.
insert into allowlist_entries (org_id, email, admin, created_at)
values ($1, $2, $3, $4)
on conflict (org_id, email) where github_id is null do update set admin = excluded.admin;

-- name: PutAllowlistAccount :exec
-- @decision(DL-128)
insert into allowlist_entries (org_id, github_id, github_login, github_name, admin, created_at)
values ($1, $2, $3, $4, $5, $6)
on conflict (org_id, github_id) where github_id is not null do update
set admin = excluded.admin, github_login = excluded.github_login, github_name = excluded.github_name;

-- name: RelabelAllowlistAccount :exec
-- @decision(DL-128)
update allowlist_entries set github_login = $3, github_name = $4
where org_id = $1 and github_id = $2;

-- name: DeleteAllowlistEntry :execrows
delete from allowlist_entries where org_id = $1 and email = $2 and github_id is null;

-- name: DeleteAllowlistAccount :execrows
-- @decision(DL-128)
delete from allowlist_entries where org_id = $1 and github_id = $2;

-- name: CountAllowlistAdmins :one
select count(*) from allowlist_entries where org_id = $1 and admin;

-- name: LockAllowlist :exec
-- Serialises the org's allowlist changes and its first-boot seed.
-- count(*) takes no row locks, so without this two concurrent
-- demotions both see two admins and both proceed, leaving none. The
-- second key is a constant so the lock cannot collide with
-- LockOwnerForQuota's (org, user) pair.
-- Transaction-scoped: it releases on commit or rollback.
select pg_advisory_xact_lock(hashtext($1), hashtext('spov:allowlist'));

-- name: UpsertConversation :one
-- An existing row keeps its id and created_at; the title, the info and
-- the parent change only when the new one says something.
insert into conversations (id, org_id, session_id, opencode_id, title, created_at, updated_at, info, parent_opencode_id)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9)
on conflict (session_id, opencode_id) do update
set title              = case when excluded.title = '' then conversations.title else excluded.title end,
    info               = coalesce(excluded.info, conversations.info),
    parent_opencode_id = coalesce(excluded.parent_opencode_id, conversations.parent_opencode_id),
    updated_at         = excluded.updated_at
returning *;

-- name: ListConversations :many
-- Oldest first, by created_at rather than by id: a ULID is only
-- monotonic across milliseconds, so two conversations minted in the same
-- one sort by their random suffix. Id breaks the tie so the order is
-- total and stable.
--
-- Without info: a reader of a session's conversations is not made to
-- load what its sandbox chose to store there.
-- @decision(DL-131)
select id, org_id, session_id, opencode_id, title, created_at, updated_at, parent_opencode_id, seq_base, seq_after
from conversations where org_id = $1 and session_id = $2 order by created_at, id;

-- name: ConversationInfos :many
-- @decision(DL-131)
select id, info from conversations
where org_id = $1 and session_id = $2 and info is not null and octet_length(info) > 0;

-- name: StoredSize :one
-- octet_length reads a stored value's size without fetching it.
-- @decision(DL-131)
select
    (select count(*) from conversations c where c.org_id = $1 and c.session_id = $2)::bigint as conversations,
    (select count(*) from events e where e.org_id = $1 and e.session_id = $2)::bigint as event_rows,
    (select coalesce(sum(octet_length(e.text) + octet_length(e.raw)), 0) from events e
      where e.org_id = $1 and e.session_id = $2)::bigint as event_bytes,
    (select count(*) from messages m where m.org_id = $1 and m.session_id = $2)::bigint as message_rows,
    (select coalesce(sum(octet_length(m.text) + octet_length(m.raw)), 0) from messages m
      where m.org_id = $1 and m.session_id = $2)::bigint as message_bytes;

-- name: PutMessage :one
-- The update is conditional so a row comes back only when it changed,
-- not when it was mentioned. Every part of a WITH reads the snapshot
-- from before the statement, so old is the row the upsert replaced:
-- the write's net size is new_bytes less old_bytes.
-- @decision(DL-131)
with old as (
    select octet_length(o.text) + octet_length(o.raw) as bytes from messages o
    where o.conversation_id = sqlc.arg(conversation_id) and o.opencode_id = sqlc.arg(opencode_id)
), up as (
    insert into messages (id, org_id, session_id, conversation_id, opencode_id, role, text, at, raw, created_at)
    values (sqlc.arg(id), sqlc.arg(org_id), sqlc.arg(session_id), sqlc.arg(conversation_id), sqlc.arg(opencode_id),
            sqlc.arg(role), sqlc.arg(text), sqlc.narg(at), sqlc.arg(raw), sqlc.arg(created_at))
    on conflict (conversation_id, opencode_id) do update
    set role = excluded.role, text = excluded.text, at = excluded.at, raw = excluded.raw
    where messages.role is distinct from excluded.role
       or messages.text is distinct from excluded.text
       or messages.at is distinct from excluded.at
       or messages.raw is distinct from excluded.raw
    returning octet_length(messages.text) + octet_length(messages.raw) as bytes
)
select up.bytes::bigint as new_bytes,
       coalesce((select old.bytes from old), 0)::bigint as old_bytes,
       not exists (select 1 from old) as inserted
from up;

-- name: ListMessages :many
select * from messages where org_id = $1 and session_id = $2
order by at nulls first, id;

-- name: RecentSessionMessages :many
-- A session's newest messages, newest first: at most row_limit, and each
-- with the bytes of it and every newer one (running). Rows that start
-- past max_bytes are left out, so at most one row past the bound comes
-- back, and its text and raw do not: the caller learns there is more
-- without loading it. octet_length and a case not taken read no value.
-- @decision(DL-131)
select t.id, t.org_id, t.session_id, t.conversation_id, t.opencode_id, t.role,
       case when t.running <= sqlc.arg(max_bytes)::bigint then t.text else '' end as text,
       t.at, t.created_at,
       case when t.running <= sqlc.arg(max_bytes)::bigint then t.raw else ''::bytea end as raw,
       t.running::bigint as running
from (
    select m.*, sum(octet_length(m.text) + octet_length(m.raw)) over w as running,
           octet_length(m.text) + octet_length(m.raw) as own
    from messages m
    where m.org_id = sqlc.arg(org_id) and m.session_id = sqlc.arg(session_id)
    window w as (order by m.at desc nulls last, m.id desc rows between unbounded preceding and current row)
    order by m.at desc nulls last, m.id desc
    limit sqlc.arg(row_limit)
) t
where t.running - t.own <= sqlc.arg(max_bytes)::bigint
order by t.at desc nulls last, t.id desc;

-- name: RecentConversationMessages :many
-- RecentSessionMessages over one conversation, by its own index.
-- @decision(DL-131)
select t.id, t.org_id, t.session_id, t.conversation_id, t.opencode_id, t.role,
       case when t.running <= sqlc.arg(max_bytes)::bigint then t.text else '' end as text,
       t.at, t.created_at,
       case when t.running <= sqlc.arg(max_bytes)::bigint then t.raw else ''::bytea end as raw,
       t.running::bigint as running
from (
    select m.*, sum(octet_length(m.text) + octet_length(m.raw)) over w as running,
           octet_length(m.text) + octet_length(m.raw) as own
    from messages m
    where m.org_id = sqlc.arg(org_id) and m.session_id = sqlc.arg(session_id)
      and m.conversation_id = sqlc.arg(conversation_id)
    window w as (order by m.at desc nulls last, m.id desc rows between unbounded preceding and current row)
    order by m.at desc nulls last, m.id desc
    limit sqlc.arg(row_limit)
) t
where t.running - t.own <= sqlc.arg(max_bytes)::bigint
order by t.at desc nulls last, t.id desc;

-- name: LastMessages :many
-- Root conversations only: a subagent's message is never a session's
-- preview. Nor is a message with no words, nor one that is neither a
-- person's nor the agent's (store.PreviewRole). @decision(DL-148)
select distinct on (m.session_id) m.* from messages m
join conversations c on c.id = m.conversation_id
where m.org_id = $1 and m.session_id = any(sqlc.arg(session_ids)::text[])
  and c.parent_opencode_id is null
  and btrim(m.text, E' \t\n\r') <> ''
  and m.role in ('user', 'assistant')
order by m.session_id, m.at desc nulls last, m.id desc;

-- name: AttentionEvents :many
-- Each session's newest turn frames and its newest ask frames, oldest
-- first: apart, so that neither kind pushes the other out. The names are
-- literals so that events_attention and events_ephemeral serve them. A
-- turn frame's raw is left out: only an ask's is read. @decision(DL-305)
select e.id, e.session_id, e.conversation_id, e.source, e.pos, e.name, e.at, e.created_at,
       (case when e.source = 'ephemeral' then e.raw end)::bytea as raw,
       (c.parent_opencode_id is null)::boolean as root,
       (e.name in ('permission.asked', 'form.created') and exists (
           select 1 from events t
           where t.session_id = e.session_id and t.conversation_id = e.conversation_id and t.pos > e.pos
             and t.name in ('session.execution.succeeded', 'session.execution.failed',
                            'session.execution.interrupted')))::boolean as ended
from unnest(sqlc.arg(session_ids)::text[]) as s(id)
cross join lateral (
    (select * from events
     where events.session_id = s.id and events.org_id = $1
       and events.name in ('session.execution.started', 'session.execution.succeeded',
                           'session.execution.failed', 'session.execution.interrupted')
     order by events.pos desc
     limit sqlc.arg(per_kind))
    union all
    (select * from events
     where events.session_id = s.id and events.org_id = $1 and events.source = 'ephemeral'
       and events.name in ('permission.asked', 'permission.replied',
                           'form.created', 'form.replied', 'form.cancelled')
     order by events.pos desc
     limit sqlc.arg(per_kind))
) e
join conversations c on c.id = e.conversation_id
order by e.session_id, e.pos;

-- name: TurnWords :many
-- The newest things said in each session's root conversations, oldest
-- first, by the same rule about names. @decision(DL-305)
select e.*
from unnest(sqlc.arg(session_ids)::text[]) as s(id)
cross join lateral (
    select events.* from events
    join conversations c on c.id = events.conversation_id
    where events.session_id = s.id and events.org_id = $1
      and events.name in ('session.text.ended', 'session.inbox.enqueued')
      and c.parent_opencode_id is null
    order by events.pos desc
    limit sqlc.arg(per_session)
) e
order by e.session_id, e.pos;

-- name: ConversationTitles :many
-- Each session's main conversation, its oldest root in ListConversations'
-- order, with its title; a subagent's never stands in. @decision(DL-149)
select distinct on (session_id) session_id, title from conversations
where org_id = $1 and session_id = any(sqlc.arg(session_ids)::text[])
  and parent_opencode_id is null
order by session_id, created_at, id;

-- name: InsertEvent :one
-- A frame already stored is not an error and not a row: the caller
-- learns it was skipped by not getting it back.
--
-- `seq` is nullable: a spov marker and an ephemeral frame have none,
-- and a null is absent from the dedup key rather than colliding with
-- every other seq-less row of the conversation.
--
-- @decision(DL-017)
insert into events (id, org_id, session_id, conversation_id, source, seq, name, text, at, raw, created_at)
values (sqlc.arg(id), sqlc.arg(org_id), sqlc.arg(session_id), sqlc.narg(conversation_id),
        sqlc.arg(source), sqlc.narg(seq), sqlc.arg(name), sqlc.arg(text),
        sqlc.arg(at), sqlc.arg(raw), sqlc.arg(created_at))
on conflict (conversation_id, seq) where source = 'opencode' do nothing
returning *;

-- name: ListEvents :many
select * from events where org_id = $1 and session_id = $2 and pos > $3
order by pos limit $4;

-- name: LastEvent :one
select * from events where org_id = $1 and session_id = $2
order by pos desc limit 1;

-- name: FindEvent :one
-- @decision(DL-052)
select * from events where org_id = $1 and session_id = $2 and name = $3
  and position(@contains::bytea in raw) > 0
order by pos desc limit 1;

-- name: SetSeqOffset :execrows
-- @decision(DL-089)
update conversations set seq_base = $3, seq_after = $4 where id = $1 and org_id = $2;

-- name: LastSeqs :many
-- One index probe per conversation, on events_opencode_seq.
-- @decision(DL-017)
select c.id as conversation_id,
       coalesce((select max(e.seq) from events e
         where e.conversation_id = c.id and e.source = 'opencode'), 0)::bigint as last_seq
from conversations c
where c.org_id = $1 and c.session_id = $2;

-- name: LastEventExcept :one
-- @decision(DL-021)
select * from events where org_id = $1 and session_id = $2
  and not (name = any(@skipped_names::text[]))
order by pos desc limit 1;

-- name: CreateJob :exec
-- EVERY column the row carries, not only the ones a job happens to be
-- created with. A column left out of this insert silently takes its
-- default, because cursor, verdict, branch and assessment all default to
-- a zero value rather than refusing. The one production caller sets none
-- of them; the contract test is what checks them. files_expired_at is the
-- one column left out on purpose: only ExpireJobFiles writes it (DL-234).
insert into jobs (id, org_id, owner_id, session_id, kind, state, goal, unfinished, error,
                  attempt, created_at, updated_at, started_at, stopped_at, check_command,
                  check_proposed, cursor, verdict, assessment, model,
                  max_duration_seconds, clock_started_at, clock_used_seconds, sync_applied_at,
                  pr_policy, skip_prep, title, schedule_id, scheduled_for)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18,
        $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29);

-- name: GetJob :one
select * from jobs where org_id = $1 and id = $2;

-- name: GetJobForUpdate :one
-- The row lock is what makes read-then-write one step: the supervisor
-- runs behind the leader lock, but a restart or a failover can leave
-- two replicas briefly both believing they hold it, and the transition
-- check would otherwise be decided on a stale read.
select * from jobs where org_id = $1 and id = $2 for update;

-- name: GetJobBySession :one
select * from jobs where org_id = $1 and session_id = $2;

-- name: JobsBySessions :many
-- The session list's decoration, in one query for the page rather than
-- one per row. session_id is unique among a session's jobs (the
-- composite foreign key), so `distinct on` returns at most one each;
-- the id tie-break makes a corrupt store answer consistently rather
-- than differently on each request.
--
-- @decision(DL-060)
select distinct on (session_id) * from jobs
where org_id = $1 and session_id = any(sqlc.arg(session_ids)::text[])
order by session_id, id desc;

-- name: ListJobs :many
-- Newest first, one page: rows below `before`, at most `row_limit`. A
-- null limit is no limit.
select * from jobs
where org_id = $1
  and (sqlc.narg(session_id)::text is null or session_id = sqlc.narg(session_id)::text)
  and (sqlc.narg(owner_id)::text is null or owner_id = sqlc.narg(owner_id)::text)
  and (cardinality(sqlc.arg(states)::text[]) = 0 or state = any(sqlc.arg(states)::text[]))
  and (sqlc.narg(before)::text is null or id < sqlc.narg(before)::text)
  and (sqlc.narg(schedule_id)::text is null or schedule_id = sqlc.narg(schedule_id)::text)
order by id desc
limit sqlc.narg(row_limit)::int;

-- name: CountJobs :one
select count(*) from jobs
where org_id = $1
  and (sqlc.narg(session_id)::text is null or session_id = sqlc.narg(session_id)::text)
  and (sqlc.narg(owner_id)::text is null or owner_id = sqlc.narg(owner_id)::text)
  and (cardinality(sqlc.arg(states)::text[]) = 0 or state = any(sqlc.arg(states)::text[]))
  and (sqlc.narg(schedule_id)::text is null or schedule_id = sqlc.narg(schedule_id)::text);

-- name: CountLiveJobsForOwner :one
-- Every state that is not terminal, `queued` included: a queued job
-- holds no sandbox yet but is committed to getting one. A held sync job
-- (finished, its session still live with a sandbox) keeps its slot.
--
-- @decision(DL-101)
select count(*) from jobs j
where j.org_id = $1 and j.owner_id = $2
  and (j.state not in ('succeeded', 'failed', 'cancelled')
       or (j.kind = 'sync' and j.state in ('succeeded', 'failed') and exists (
         select 1 from sessions s
         where s.id = j.session_id and s.org_id = j.org_id
           and s.state in ('starting', 'running') and s.sandbox_id <> '')));

-- name: LockOwnerForJobQuota :exec
-- LockOwnerForQuota's counterpart for jobs, and deliberately a
-- different key: jobs and sessions have separate quotas, so a job
-- create and a session create by the same user must not serialise on
-- each other. The caller passes an already-prefixed owner key (see
-- pgJobs.CountLive), which is what separates the two keyspaces —
-- concatenating here would make the parameter nullable, and
-- hashtext(null) is null, which pg_advisory_xact_lock refuses.
-- Transaction-scoped, so it releases on commit or rollback.
select pg_advisory_xact_lock(hashtext($1), hashtext($2));

-- name: ListLiveJobs :many
-- The supervisor's restart query, and the only job listing with no org:
-- a restarted replica has no principal to scope by.
select * from jobs
where state not in ('succeeded', 'failed', 'cancelled')
order by id desc;

-- name: UpdateJob :execrows
update jobs
set state = $3, goal = $4, unfinished = $5, error = $6, attempt = $7,
    updated_at = $8, started_at = $9, stopped_at = $10, cursor = $11,
    verdict = $12, assessment = $13, check_command = $14,
    check_proposed = $15, clock_started_at = $16, clock_used_seconds = $17,
    -- Set while the row has none, and kept after. @decision(DL-150)
    title = coalesce(jobs.title, sqlc.narg(title)::text)
where org_id = $1 and id = $2;

-- name: PutDeliverable :execrows
-- A member is inserted, or updated unless the stored one is verified, so
-- a later write never makes it worse. The org check rides on the job.
-- @decision(DL-051)
insert into job_deliverables (org_id, job_id, key, kind, status, detail, platform, owner,
                              name, branch, number, url, title, path, size, created_at, updated_at,
                              forge, images_lost, head_commit, commits, files)
select j.org_id, j.id, @key, @kind, @status, @detail, @platform, @owner, @name, @branch,
       @number, @url, @title, @path, @size, @now, @now, @forge, @images_lost,
       @head_commit, @commits, @files
from jobs j where j.org_id = @org_id and j.id = @job_id
on conflict (job_id, key) do update
set status = excluded.status, detail = excluded.detail, platform = excluded.platform,
    owner = excluded.owner, name = excluded.name, branch = excluded.branch,
    number = excluded.number, url = excluded.url, title = excluded.title,
    path = excluded.path, size = excluded.size, updated_at = excluded.updated_at,
    forge = case when excluded.forge <> '' then excluded.forge else job_deliverables.forge end,
    images_lost = excluded.images_lost, head_commit = excluded.head_commit,
    commits = excluded.commits, files = excluded.files
where job_deliverables.status <> 'verified';

-- name: SetJobSyncApplied :execrows
-- @decision(DL-102)
update jobs set sync_applied_at = @applied_at, updated_at = @now
where org_id = @org_id and id = @id;

-- name: PutJobSeed :execrows
-- A sync job's seed, written in the create's transaction.
-- @decision(DL-100)
insert into job_seeds (job_id, bundle, created_at)
select j.id, @bundle, @now from jobs j where j.org_id = @org_id and j.id = @job_id
on conflict (job_id) do update set bundle = excluded.bundle;

-- name: GetJobSeed :one
-- @decision(DL-100)
select s.bundle from job_seeds s join jobs j on j.id = s.job_id
where j.org_id = $1 and s.job_id = $2;

-- name: DeleteJobSeed :exec
-- @decision(DL-100)
delete from job_seeds s using jobs j
where j.id = s.job_id and j.org_id = $1 and s.job_id = $2;

-- name: JobExists :one
select exists (select 1 from jobs where org_id = $1 and id = $2);

-- name: DeliverablesForJobs :many
-- @decision(DL-051)
select * from job_deliverables
where org_id = $1 and job_id = any(sqlc.arg(job_ids)::text[])
order by job_id, key;

-- name: PutJobFile :execrows
-- Inserted once: a stored file is never replaced.
-- @decision(DL-051)
insert into job_files (org_id, job_id, path, content_type, size, body, created_at)
select j.org_id, j.id, @path, @content_type, @size, @body, @now
from jobs j where j.org_id = @org_id and j.id = @job_id
on conflict (job_id, path) do nothing;

-- name: GetJobFile :one
select * from job_files where org_id = $1 and job_id = $2 and path = $3;

-- name: ListJobFiles :many
select org_id, job_id, path, content_type, size, created_at from job_files
where org_id = $1 and job_id = $2
order by path;

-- name: ExpireJobFiles :one
-- Up to @lim finished report jobs that stopped before @stopped_before and
-- are not yet expired, oldest first: their collected files are deleted and
-- the job stamped, in one statement. Across orgs: the expiry pass's own
-- query. SKIP LOCKED leaves a row another writer holds to the next batch.
-- @decision(DL-234)
with expiring as (
    select x.id from jobs x
    where x.kind = 'report' and x.files_expired_at is null
      and x.state in ('succeeded', 'failed', 'cancelled')
      and coalesce(x.stopped_at, x.updated_at) < @stopped_before
    order by coalesce(x.stopped_at, x.updated_at), x.id
    limit @lim
    for update skip locked
), removed as (
    delete from job_files f using expiring e where f.job_id = e.id
    returning f.size
), stamped as (
    update jobs j set files_expired_at = @now, updated_at = @now
    from expiring e where j.id = e.id
    returning j.id
)
select (select count(*) from stamped)::bigint as jobs,
       (select count(*) from removed)::bigint as files,
       (select coalesce(sum(size), 0) from removed)::bigint as bytes;

-- name: RecordImage :exec
-- @decision(DL-016)
insert into images (name, image_id, kind, request_key, versions, published_at, last_used_at, deleted_at)
values ($1, $2, $3, $4, $5, $6, $7, null)
on conflict (name) do update
set image_id = excluded.image_id, kind = excluded.kind, request_key = excluded.request_key,
    versions = excluded.versions, published_at = excluded.published_at,
    last_used_at = excluded.last_used_at, deleted_at = null;

-- name: GetImage :one
select * from images where name = $1;

-- name: NewestImage :one
-- @decision(DL-016)
select * from images
where kind = 'variant' and request_key = $1 and deleted_at is null
order by published_at desc
limit 1;

-- name: UseImage :exec
-- Enters an unknown name as published at its first use; moves a known,
-- undeleted one's last use forward.
--
-- @decision(DL-016)
insert into images (name, image_id, kind, request_key, versions, published_at, last_used_at)
values ($1, $2, $3, $4, $5, $6, $6)
on conflict (name) do update
set last_used_at = greatest(images.last_used_at, excluded.last_used_at)
where images.deleted_at is null;

-- name: ListImages :many
select * from images order by name;

-- name: MarkImageDeleted :execrows
-- @decision(DL-016)
update images set deleted_at = $2 where name = $1;

-- name: GetImagePrune :one
select pruned_at from image_prunes where id;

-- name: SetImagePrune :exec
insert into image_prunes (id, pruned_at) values (true, $1)
on conflict (id) do update set pruned_at = excluded.pruned_at;

-- name: PutOrgCredential :exec
insert into org_credentials (id, org_id, platform, ciphertext, nonce, key_version,
                             meta, updated_by, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
on conflict (org_id, platform) do update
set ciphertext = excluded.ciphertext, nonce = excluded.nonce,
    key_version = excluded.key_version, meta = excluded.meta,
    updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: GetOrgCredential :one
select * from org_credentials where org_id = $1 and platform = $2;

-- name: ListOrgCredentials :many
-- @decision(DL-074)
select * from org_credentials where org_id = $1 order by platform;

-- name: DeleteOrgCredential :execrows
delete from org_credentials where org_id = $1 and platform = $2;

-- name: AppendAdminEvent :exec
insert into admin_events (id, org_id, actor, action, detail, at)
values ($1, $2, $3, $4, $5, $6);

-- name: ListAdminEvents :many
select * from admin_events where org_id = $1 order by at desc, id desc limit $2;

-- name: InsertRun :execrows
-- @decision(DL-085)
insert into session_runs (session_id, org_id, owner_id, n, sandbox_id, booted, booted_image_id, opencode,
                          origin, started_at, running_at, ended_at, snapshot, snapshot_state, snapshot_at, first_message)
select s.id, s.org_id, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16
from sessions s where s.id = $1 and s.org_id = $2;

-- name: UpdateRun :execrows
-- @decision(DL-085)
update session_runs
set sandbox_id = $4, booted = $5, booted_image_id = $6, opencode = $7, origin = $8,
    running_at = $9, ended_at = $10, snapshot = $11, snapshot_state = $12, snapshot_at = $13, first_message = $14
where session_id = $1 and org_id = $2 and n = $3;

-- name: CurrentRun :one
-- @decision(DL-085)
select * from session_runs where session_id = $1 and org_id = $2 order by n desc limit 1;

-- name: ListRuns :many
-- @decision(DL-085)
select * from session_runs where org_id = $1 and session_id = any($2::text[]) order by session_id, n;

-- name: SnapshotRuns :many
-- @decision(DL-085)
select * from session_runs
where ended_at is not null and snapshot_state = any($1::text[])
order by ended_at, session_id, n;

-- name: EndCurrentRun :exec
-- @decision(DL-085)
update session_runs u set ended_at = $3
where u.session_id = $1 and u.org_id = $2 and u.ended_at is null
  and u.n = (select max(r.n) from session_runs r where r.session_id = u.session_id);

-- name: ReopenCurrentRun :execrows
-- @decision(DL-085)
update session_runs u
set ended_at = null,
    snapshot_state = case when u.snapshot_state = 'failed' then 'pending' else u.snapshot_state end
where u.session_id = $1 and u.org_id = $2
  and u.n = (select max(r.n) from session_runs r where r.session_id = u.session_id);

-- name: PutSandboxTemplate :exec
insert into sandbox_templates (org_id, user_id, name, settings, created_at, updated_at)
values ($1, $2, $3, $4, $5, $5)
on conflict (org_id, user_id, name) do update
set settings = excluded.settings, updated_at = excluded.updated_at;

-- name: GetSandboxTemplate :one
select * from sandbox_templates where org_id = $1 and user_id = $2 and name = $3;

-- name: ListSandboxTemplates :many
select * from sandbox_templates where org_id = $1 and user_id = $2 order by name collate "C";

-- name: DeleteSandboxTemplate :execrows
delete from sandbox_templates where org_id = $1 and user_id = $2 and name = $3;

-- name: KeepModelModes :exec
-- @decision(DL-186)
-- Another version's row goes; each model named replaces its entry; a
-- merge over the byte bound keeps the report alone, and a report over
-- it alone writes nothing.
with gone as (
    delete from model_modes_seen where org_id = $1 and opencode <> $2
)
insert into model_modes_seen (org_id, opencode, models, updated_at)
select $1, $2, sqlc.arg(models)::jsonb, $3
where octet_length(sqlc.arg(models)::jsonb::text) <= sqlc.arg(max_bytes)::int
on conflict (org_id, opencode) do update
set models = case
        when octet_length((model_modes_seen.models || excluded.models)::text) <= sqlc.arg(max_bytes)::int
        then model_modes_seen.models || excluded.models
        else excluded.models
    end,
    updated_at = excluded.updated_at;

-- name: GetModelModes :one
-- @decision(DL-186)
select models from model_modes_seen where org_id = $1 and opencode = $2;

-- name: CreateSchedule :exec
-- @decision(DL-191)
insert into schedules (id, org_id, owner_id, name, request, cron, zone, state, paused_reason,
                       next_run_at, failures, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13);

-- name: GetSchedule :one
select * from schedules where org_id = $1 and id = $2;

-- name: GetScheduleByName :one
select * from schedules where org_id = $1 and owner_id = $2 and name = $3;

-- name: ListSchedules :many
select * from schedules
where org_id = $1
  and (sqlc.narg(owner_id)::text is null or owner_id = sqlc.narg(owner_id)::text)
  and (sqlc.narg(before)::text is null or id < sqlc.narg(before)::text)
order by id desc
limit sqlc.narg(row_limit)::int;

-- name: CountSchedules :one
select count(*) from schedules
where org_id = $1
  and (sqlc.narg(owner_id)::text is null or owner_id = sqlc.narg(owner_id)::text);

-- name: UpdateSchedule :execrows
-- @decision(DL-191)
update schedules
set name = $3, request = $4, cron = $5, zone = $6, state = $7, paused_reason = $8,
    next_run_at = $9, failures = $10, updated_at = $11
where org_id = $1 and id = $2;

-- name: DeleteSchedule :execrows
delete from schedules where org_id = $1 and id = $2;

-- name: DueSchedules :many
-- Across orgs: only the firing loop on the reconciler's replica reads it.
-- @decision(DL-192)
select * from schedules
where state = 'active' and next_run_at <= $1
order by next_run_at, id
limit $2;

-- name: AddScheduleFire :execrows
-- @decision(DL-193)
insert into schedule_fires (id, org_id, schedule_id, slot, fired_at, outcome, reason, job_id, missed)
select sqlc.arg(id)::text, s.org_id, s.id, sqlc.arg(slot)::timestamptz, sqlc.arg(fired_at)::timestamptz,
       sqlc.arg(outcome)::text, sqlc.arg(reason)::text, sqlc.arg(job_id)::text, sqlc.arg(missed)::int
from schedules s
where s.org_id = sqlc.arg(org_id)::text and s.id = sqlc.arg(schedule_id)::text;

-- name: TrimScheduleFires :exec
-- Keeps a schedule's newest fires.
-- @decision(DL-193)
delete from schedule_fires d
where d.schedule_id = sqlc.arg(schedule_id)::text and d.id not in (
    select k.id from schedule_fires k where k.schedule_id = sqlc.arg(schedule_id)::text
    order by k.id desc limit sqlc.arg(keep)::int
);

-- name: ListScheduleFires :many
select f.* from schedule_fires f
join schedules s on s.id = f.schedule_id and s.org_id = $1
where f.schedule_id = $2
order by f.id desc
limit $3;

-- name: PauseOwnedSchedules :execrows
-- @decision(DL-193)
update schedules set state = 'paused', paused_reason = $3, updated_at = $4
where org_id = $1 and owner_id = $2 and state = 'active';

-- name: LockSchedule :one
-- @decision(DL-192)
select * from schedules where org_id = $1 and id = $2 for update;

-- name: RecordScheduleFire :exec
-- Only the fields a fire owns, and only while the row still holds the
-- slot the fire read. SET reads the row's values from before it.
-- @decision(DL-192) @decision(DL-193)
update schedules set
    failures = case sqlc.arg(outcome)::text when 'started' then 0 when 'failed' then failures + 1 else failures end,
    state = case when state = 'active' and (sqlc.arg(pause)::bool or (sqlc.arg(outcome)::text = 'failed'
        and sqlc.arg(pause_after)::int > 0 and failures + 1 >= sqlc.arg(pause_after)::int)) then 'paused' else state end,
    paused_reason = case when state = 'active' and (sqlc.arg(pause)::bool or (sqlc.arg(outcome)::text = 'failed'
        and sqlc.arg(pause_after)::int > 0 and failures + 1 >= sqlc.arg(pause_after)::int)) then sqlc.arg(pause_reason)::text
        else paused_reason end,
    next_run_at = coalesce(sqlc.narg(next)::timestamptz, next_run_at),
    updated_at = sqlc.arg(now)::timestamptz
where org_id = sqlc.arg(org_id)::text and id = sqlc.arg(id)::text and next_run_at = sqlc.arg(from_slot)::timestamptz;
