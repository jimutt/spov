# Local session history

A local `spov serve` journals sessions under `$XDG_DATA_HOME/spov/sessions/` (default `~/.local/share/spov/sessions/`), so stopped sessions stay visible in `spov ls` and can be resumed even after the local server exits. Hosted servers store the same data in Postgres.

spov writes one append-only JSONL transcript per session alongside a small metadata file, keeping the local server's in-memory store durable without needing a local database.

## Directory layout

```text
sessions/
  .lock                  held by the running local server (prevents concurrent instances)
  <session-id>/          mode 0700
    session.json         session metadata and runs (atomically rewritten)
    transcript.jsonl     conversations, messages, and events (append-only)
```

`session.json` is a single JSON object (`{"format":1,"session":{...},"runs":[...]}`) updated atomically via temp file + rename.

`transcript.jsonl` starts with a header followed by one JSON record per line:

```json
{"type":"header","format":1,"session":"01K...","created":"2026-11-06T09:00:00Z"}
{"type":"conversation","conversation":{"id":"01K...","opencode_id":"ses_...","title":"...","info":{"json":{...}}}}
{"type":"message","message":{"id":"01K...","conversation_id":"01K...","role":"assistant","text":"...","raw":{"json":{...}}}}
{"type":"event","event":{"id":"01K...","pos":42,"seq":17,"source":"opencode","name":"session.step.started","raw":{"json":{...}}}}
```

- Later records with the same conversation or message ID supersede earlier ones (letting messages update at the end of a turn without rewriting the file).
- Raw byte fields (`raw`, `info`) are stored as `{"json": ...}` when valid compact JSON, or `{"base64": "..."}` otherwise.
- Image attachment bytes are never stored — file entries keep only name, media type, `spov_sha256`, and `spov_size`.

## Inspecting with `jq`

```sh
cd ~/.local/share/spov/sessions/<session-id>
jq -c 'select(.type=="message") | {role: .message.role, text: .message.text}' transcript.jsonl
jq '.session | {name, state, stopped_at}' session.json
```

## Retention and repair

- **Automatic cleanup:** When the local server starts, it deletes stopped session directories older than `history.retention` (default `720h` / 30 days; `0` keeps forever). Sessions with an active exit snapshot are kept until the snapshot is pruned.
- **Crash recovery & compaction:** Truncated trailing lines from a crash are dropped on next startup, and transcripts with many superseded records are compacted automatically.
- **Unreadable or newer formats:** Directories with unreadable `session.json` or unknown format versions are skipped with a warning and left untouched on disk.
- **Manual deletion:** Deleting a session directory while no local server is running forgets that session (if its Modal sandbox is still alive, the reconciler adopts it again).
