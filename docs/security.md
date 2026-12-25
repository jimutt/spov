# Running a shared server safely

This guide is for anyone running a shared `spov serve` instance for multiple users. If you only run spov locally on your own machine, most of this does not apply — the local server binds to loopback only and holds only your own credentials.

**The short version:** A shared spov server is safe for teammates you trust with the deployment's Modal account and shared model keys — not yet for untrusted strangers. Spend is bounded by concurrency and rate limits rather than a hard dollar cap, and any model key set in the server's environment is available to every user's sessions.

## What spov protects (and what it doesn't)

spov treats **the AI agent as untrusted** — it reads arbitrary repos and issues that may contain prompt injections, and it has shell access:

- **Isolated sandboxes:** Agents run in Modal containers with no access to the control plane, database, or other users' sandboxes.
- **Credential proxy sidecar:** Forge tokens, model keys, and routed credentials live in a separate sidecar container and never enter the main container where the agent runs. The proxy injects them only into allowed requests and scrubs them from HTTP responses. Hosted servers refuse to start without the proxy unless `SPOV_TOKENS_IN_SANDBOX=1` ([The sandbox](sandbox.md#credentials-stay-outside-the-sandbox)).
- **User isolation:** Users can only see and control their own sessions, jobs, schedules, and templates (another user's resources return `404`, except for admins). Stored credentials are encrypted with `SPOV_CREDENTIAL_KEY` and never returned over the API.
- **Trust model:** Allowlisted users share one organization. Admins can view and manage all users' sessions and jobs. Only the operator controls the server environment, database, and Modal account.

Sidecar isolation was verified on Modal on 2026-11-12: from a root shell inside the main container, no sidecar processes, files, environment variables, shared memory, or loopback services are visible (only the proxy port answers), and neither the running main container nor its exit snapshot contains forge tokens or provider keys. Re-verify after image or sidecar changes with `TestIntegrationSidecarIsolationProbe` and `TestIntegrationAnExitSnapshotHoldsNoSecret`.

### Guardrails vs. boundaries

A **boundary** enforces a rule; a **guardrail** only steers an honest agent. These are guardrails:

- **Job permission allowlists:** The job plugin restricts tool calls inside OpenCode, but the agent's shell and sandbox APIs sit outside it.
- **Network egress defaults:** `sandbox.egress` defaults to `open` (including for jobs), and callers can override the server's default preset per request.
- **Regions and cloud providers:** Quotas cap CPU, memory, and duration, but callers choose Modal regions and cloud providers.

Real containment against a prompt-injected agent comes from **credential scope and the proxy's rules**: GitHub App tokens are scoped to the session's repos, stored tokens are limited to allowed repo endpoints (unless the user chooses `git_access: all`), and **branch protection on your forge** prevents pushes or merges to protected branches.

## Who can sign in

Only allowlisted users and admin-created service accounts can authenticate. Browser login uses GitHub OAuth keyed by GitHub's **numeric account ID** (so one GitHub account maps to one spov user regardless of email changes). `spov login` uses the same identity via spov's own device flow. An empty allowlist admits nobody.

- **Allowlist entries:** Add users by GitHub username (`@bob`, stored by numeric GitHub ID — immune to renames and recycled usernames) or by **primary, verified** GitHub email address. Legacy users from before numeric IDs were recorded only bind to their GitHub account while an email entry still covers them — an `@login` entry alone never inherits an older user's row or credentials.
- **Stored in Postgres:** Managed by admins in **Settings → People** or `/api/v1/allowlist`. `SPOV_ALLOWLIST_FILE` only seeds a fresh deployment (or recovers an org with zero admins).
- **Admin safeguards:** Admin status is re-verified against Postgres on every admin write. You cannot remove or demote your own last admin entry or leave the org with zero admins. Keep at least two admins.
- **Service accounts:** Created by admins for pipelines. They have no GitHub account, no browser/device login, cannot appear on the allowlist (addresses under `service.invalid` are rejected), and can never be admins. Tokens default to 1 year, are audited by ID/label (never value), and stop working immediately when revoked, expired, or deleted. With the credential proxy, a leaked service token cannot extract stored secrets or reach other users' data; without it (`SPOV_TOKENS_IN_SANDBOX=1`), secrets sit inside the account's sandboxes.
- **Removing an admin leaves their issued service tokens active:** This prevents breaking CI pipelines on off-boarding. Audit logs and server warnings list active tokens issued by the removed admin so you can rotate them.
- **`SPOV_SERVER_TOKEN`:** A static bearer token for a separate `local` user/org (not an admin of the allowlist org). Never share it with users — have them run `spov login`. Hosted servers refuse tokens shorter than 32 characters.

### What removing a user does

Removing the last allowlist entry covering a user immediately off-boards them (if another entry still covers them, nothing is ended):

- Blocks future logins and rejects existing browser sessions/CLI tokens across all replicas within 10 seconds
- Pauses all of their schedules
- Deletes browser sessions (so re-adding them doesn't revive old sessions)
- Cancels unfinished jobs and stops live sessions (including held `sync` jobs)
- Revokes all CLI tokens
- Deletes all stored credentials (forge tokens, provider keys, routed credentials, and OpenCode Console sign-in)
- Writes an audit log entry recording the admin, user, and counts

Past history (sessions, transcripts, reports, snapshots) and sandbox templates (which contain no secrets) are kept. If any step fails, the remaining steps still run and the request returns `500` naming what remains — repeating the same `DELETE` retries cleanup ([deploy/README.md](../deploy/README.md#the-allowlist)).

**Edge cases outside immediate off-boarding:**
- An already-open SSE stream can continue for up to 5 minutes.
- Their OpenCode Console grant is deleted from spov, not revoked upstream at OpenCode.
- A CLI device flow approved in the 10 minutes before removal can still mint a token (which is rejected while off the allowlist); repeat the `DELETE` before re-adding that user to revoke any late-minted tokens.
- A launch accepted by another replica during the 10-second cache window can start afterward; repeating the `DELETE` terminates it.

## Shared model keys

**Every model provider API key in the server's environment is given to every signed-in user's sessions** — including `ANTHROPIC_API_KEY`, which the example Compose, Kamal, and Kubernetes configs pass through.

At launch, spov layers a user's personal keys over the server's environment keys per provider. If a user hasn't stored their own key, the proxy injects the server's key on **any request** to that provider's API host (any path and method; only OpenCode's console API is path-restricted). The agent cannot read the key, but it can spend its budget and call any endpoint that key permits.

The **job prep pass** makes accidental sharing easy: with no `prep` config, `spov serve` auto-detects `OPENROUTER_API_KEY`, `GEMINI_API_KEY`, or `OPENAI_API_KEY` from its environment — the exact same variables forwarded to sandboxes.

**To avoid sharing model keys:**
- **Leave provider variables unset on the server.** Have users store their own keys (`spov credentials add` / **Settings → Credentials**) or sign in to OpenCode Go/Zen.
- **Isolate the prep pass key:** Set `prep.key_env` (`SPOV_PREP_KEY_ENV`) to a non-catalog name like `SPOV_PREP_API_KEY`, along with `prep.model` (and `prep.base_url` if not OpenAI). Custom variable names are never forwarded to sandboxes. Set a provider spending cap on that key.
- **Or skip prep:** With no prep key configured, jobs launch directly on the raw goal and everything else works normally.

If you intentionally share a key with your team, tell users, use a dedicated key, and enforce a spending cap at the provider.

## Cost

**Spend is bounded by rates and concurrency, not a total dollar cap.** `GET /api/v1/me/usage` estimates month-to-date sandbox hours and cost, but enforces nothing.

Default per-user quotas (`0` or unset means the built-in default, never unlimited):

| Limit | Default | Config key |
|---|---|---|
| Concurrent sessions (excluding job sessions) | 5 | `quotas.max_concurrent_sessions` |
| Unfinished jobs (including `queued` and held `sync`) | 4 | `quotas.max_concurrent_jobs` |
| Session lifetime | 8h (hard cap 12h) | `quotas.max_timeout` |
| Job wall clock | 4h | `quotas.max_job_duration` |
| CPU (request and burst ceiling) | 4 | `quotas.max_cpu` |
| Memory (request and burst ceiling) | 16384 MiB | `quotas.max_memory_mib` |

Every key also accepts a `SPOV_QUOTAS_*` env var. Admins can override quotas per user with `PATCH /api/v1/users/{id}` ([deploy/README.md](../deploy/README.md#quotas)).

**Worst-case exposure per user at defaults:** 5 sessions + 4 jobs = **9 concurrent sandboxes**. Relaunched continuously, that is 9 × 24 = **216 sandbox-hours/day**. At max size (4 CPUs, 16 GiB each), that is **36 CPUs and 144 GiB continuously** (**864 core-hours/day**) per user on the allowlist. Interactive sessions idle out after 30 minutes by default, but active scripts, TUIs, or desktop sessions keep them alive and jobs never idle out. Modal bills `max(requested, actual)` over wall-clock lifetime, and model token costs are billed directly through the provider keys.

**How to bound spend:**
- **Lower default quotas first** (e.g., 1 session, 1 job, 2 CPUs, 4 GiB, 2h timeout), then raise them for specific users via per-user overrides.
- **Set Modal spending limits and alerts** in a dedicated Modal workspace/environment (`MODAL_ENVIRONMENT`) — this is your only hard financial stop.
- **Alert on metrics** ([metrics.md](metrics.md)): monitor `spov_sessions`, `spov_jobs`, `spov_session_lifetime_seconds`, and `spov_quota_refusals_total`.
- **Disable on-demand image builds (`modal.build_on_demand: false`)** and prebuild approved add-on variants with `spov serve image build`.

Server request rate limits ([Limits](server.md#limits)) protect replica stability rather than Modal spend; note that distributed traffic across 20+ networks can temporarily fill a replica's in-progress sign-in cap (`503` for up to 15 minutes).

## Before you expose a server: a checklist

1. **Terminate TLS in front of spov.** `spov serve` speaks plain HTTP. Run it behind a reverse proxy with TLS and HSTS, never expose port `8080` publicly, pass the original `Host` header, and list your proxy's IP/CIDR in `server.trusted_proxies` ([configuration.md](configuration.md#behind-a-reverse-proxy-servertrusted_proxies)). Configure proxy write timeouts if needed (spov intentionally leaves write timeout unset for long downloads).
2. **Set `SPOV_PUBLIC_URL` to your `https://` origin.** Required for OAuth redirects and to enable `Secure` `__Host-spov_session` cookies.
3. **Generate a strong `SPOV_SERVER_TOKEN`:** `openssl rand -hex 32` (minimum 32 chars). Keep it in your secret store and don't hand it to regular users.
4. **Set and back up `SPOV_CREDENTIAL_KEY`** (`openssl rand -base64 32`) separately from Postgres. Never run with `SPOV_TOKENS_IN_SANDBOX=1` in production.
5. **Lock down Postgres and backups.** Postgres stores encrypted credentials, hashed auth tokens, and **plain-text** session transcripts, events, and job reports (image attachment bytes are never stored — only filename, type, size, and SHA-256). Use TLS and dedicated DB credentials, and size disk accordingly: each session stores up to `history.max_session_mib` (default 1024 MiB) before recording stops (a handover sent to a job after that still reaches the supervisor), and transcript reads cap at 20,000 messages or 64 MiB. Hosted mode does not auto-prune Postgres history yet (`history.retention` is local-only); collected report files are deleted after `reports.retention` when it is set (default: kept forever).
6. **Curate the allowlist and keep at least two admins.** Every allowlisted user can launch sandboxes up to quota and access every repo the organization's GitHub App is installed on ([github-access.md](github-access.md)). Leave organization credentials unset if users shouldn't share repo access.
7. **Keep `git.allow_all: false`** unless you want users to be able to grant sandboxes access to every repo your organization's credential can reach.
8. **Review [Shared model keys](#shared-model-keys) and set [quotas](#cost).**
9. **Set `modal.build_on_demand: false`** and prebuild needed add-on images with `spov serve image build`.
10. **Decide on exit snapshots.** Enabled by default (`7` days, `20` per user in Modal); snapshots hold checked-out repos and agent edits. Set `snapshots.enabled: false` to disable them.
11. **Keep `/metrics` private.** `metrics.prometheus_listen` is unauthenticated; bind it to loopback or a private network and verify it isn't publicly reachable.
12. **Use a dedicated Modal environment (`MODAL_ENVIRONMENT`)** and dedicated Modal tokens so spov's reaper only touches sandboxes belonging to this deployment.
13. **Run migrations as a deploy step** (`spov serve migrate up`), not `SPOV_MIGRATE_ON_START`.
14. **Deploy signed releases by digest and stay updated.** Verify release images and archives via Sigstore ([deploy/README.md](../deploy/README.md#the-published-image), [releasing.md](releasing.md#checking-a-release)) and pin images by `sha256` digest rather than mutable tags.

## Reporting a vulnerability

Do not open a public issue. Report vulnerabilities privately via GitHub Security Advisories — see [`SECURITY.md`](../SECURITY.md).
