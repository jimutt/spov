# Deploying spov

A single container image serves the control plane (`serve`) and runs database migrations (`serve migrate up`).

**Jump to:**
[Deploy with Compose](#compose) · [Kamal](#kamal) · [Kubernetes](#kubernetes) · [Published image](#the-published-image) · [Required environment](#required-environment) · [Server config file](#the-servers-user-file) · [Browser & CLI login](#browser-login) · [Allowlist](#the-allowlist) · [Service accounts](#service-accounts) · [Credentials](#credentials) · [Quotas & prep pass](#quotas) · [Reverse proxy setup](#long-responses-through-a-proxy) · [Operations & health](#health)

> **Before sharing a server with a team:** Any model API key set in the server environment is shared with every signed-in user's sessions, and spend is bounded by concurrency/rate limits rather than a dollar cap. Read [Shared model keys](../docs/security.md#shared-model-keys), [Cost](../docs/security.md#cost), and the [pre-launch checklist](../docs/security.md#before-you-expose-a-server-a-checklist) first.

---

## Compose

Fastest way to run a hosted server with Postgres on your own machine:

```sh
export SPOV_SERVER_TOKEN=$(openssl rand -hex 32)
export MODAL_TOKEN_ID=... MODAL_TOKEN_SECRET=...
docker compose -f deploy/compose.yaml up --build
```

To enable GitHub browser login and the web dashboard as well, create a GitHub OAuth app with callback `http://localhost:8080/oauth/github/callback` and seed an allowlist:

```sh
cp deploy/allowlist.example deploy/allowlist   # gitignored; add your @github-login or email
export SPOV_ALLOWLIST_SOURCE=./allowlist
export SPOV_GITHUB_OAUTH_CLIENT_ID=... SPOV_GITHUB_OAUTH_CLIENT_SECRET=...
docker compose -f deploy/compose.yaml up --build
```

- `SPOV_ALLOWLIST_SOURCE` defaults to `./allowlist.example` (which contains a placeholder nobody owns) so Docker always has an existing file to bind-mount.
- The allowlist file is imported once on first start; afterward, manage it under **Settings → People** or `/api/v1/allowlist` (drop the Postgres volume to start fresh).
- Over plain HTTP, the session cookie is not marked `Secure` (logged as a warning at startup). Once signed in, `/` loads the dashboard and `/api/v1/me` shows your authenticated identity.
- To run a published release image instead of building locally, replace `build:` in `deploy/compose.yaml` with `image: ghcr.io/jimutt/spov:<version>@sha256:<digest>`.

## Kamal

`deploy/kamal/` includes `config/deploy.yml` and a `pre-deploy` hook that runs `spov serve migrate up` and `spov serve image build` before switching traffic. Run Kamal from the repository root:

```sh
# 1. Copy the server config to the host (Kamal does not sync relative volume paths)
scp deploy/server-config.yaml <user>@<host>:/etc/spov/server-config.yaml

# 2. Create secrets file (Kamal requires every key listed in deploy.yml; optional ones may be empty)
cp deploy/kamal/secrets.example deploy/kamal/.kamal/secrets

# 3. Deploy
kamal setup  -c deploy/kamal/config/deploy.yml   # first time
kamal deploy -c deploy/kamal/config/deploy.yml
```

Fill in the registry, server, and host in `deploy/kamal/config/deploy.yml` and secrets in `deploy/kamal/.kamal/secrets` (gitignored).

### Deploying a published release with Kamal

To pull a published release instead of building from source, point `deploy.yml` at GHCR:

```yaml
image: ghcr.io/jimutt/spov
registry:
  server: ghcr.io
  username: <your-github-user>
  password:
    - KAMAL_REGISTRY_PASSWORD   # token with read:packages
```

```sh
kamal deploy -c deploy/kamal/config/deploy.yml --skip-push --version 0.2.1
```

- Images from `v0.2.1` onward include the `service=spov` label Kamal requires (older tags fail Kamal's label check).
- Prefer explicit version tags over `:latest` and verify the tag's digest first ([The published image](#the-published-image)).

<!-- @decision(DL-105) -->

## Kubernetes

`deploy/k8s/` provides plain YAML manifests (no Helm): a `Deployment` with liveness/readiness/startup probes, `Service`, `migrate` Job, `image-build` Job, ConfigMaps for the allowlist seed and server config, a `Secret` template, and an nginx `ingress.example.yaml`. Pin the image by `sha256` digest across the manifests.

Because Kubernetes Job pod templates are immutable, recreate the upgrade Jobs on each release after updating the image digest:

```sh
kubectl delete job spov-migrate spov-image-build --ignore-not-found
kubectl apply -f deploy/k8s/migrate-job.yaml
kubectl wait --for=condition=complete job/spov-migrate --timeout=5m
kubectl apply -f deploy/k8s/image-build-job.yaml
kubectl apply -f deploy/k8s/deployment.yaml
```

Both Jobs auto-delete one hour after completion (`ttlSecondsAfterFinished`).

## Smoke test

`./deploy/smoke.sh` verifies a running container and database end to end (image build, migrations, health endpoints, auth, browser guard, and optionally a full session restart test proving Postgres persistence):

```sh
export SPOV_SERVER_TOKEN=$(openssl rand -hex 32)
export MODAL_TOKEN_ID=... MODAL_TOKEN_SECRET=...
./deploy/smoke.sh                                  # health, auth, browser guard
./deploy/smoke.sh --repo owner/name                # also tests a real billable sandbox across restart
./deploy/smoke.sh --url https://spov.example.com   # test an existing deployment
```

`--repo` creates a billable sandbox and terminates it on exit (even on failure).

## The published image

Every release publishes signed multi-arch images (`linux/amd64`, `linux/arm64`) at `ghcr.io/jimutt/spov:<version>` with build provenance attestations. Deploy by `sha256` digest (printed in the release workflow notice, or via `docker buildx imagetools inspect ghcr.io/jimutt/spov:<version>`):

```sh
cosign verify ghcr.io/jimutt/spov@sha256:<digest> \
  --certificate-identity-regexp '^https://github.com/jimutt/spov/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
gh attestation verify oci://ghcr.io/jimutt/spov@sha256:<digest> --repo jimutt/spov
```

(`cosign` v3 works as shown; v2.6+ requires `--new-bundle-format`.) `:latest` tracks the newest non-prerelease tag.

**Distroless image notes:**
- There is no shell, `curl`, or `wget` inside the container — probe `/readyz` externally (as Kamal and Kubernetes do).
- Keep `HOME` set in the container environment; the Modal SDK resolves its config path via `os.UserHomeDir` before reading token env vars and fails without `HOME`.

---

## Required environment

| Variable | Purpose |
|---|---|
| `SPOV_PUBLIC_URL` | External origin (`https://spov.example.com`). **Required behind a proxy**: the browser guard validates `Host`/`Origin` against it before auth (missing it causes `403`). Also used for OAuth callbacks and cookie settings. |
| `SPOV_DATABASE_URL` | Postgres connection URL. Without it, the server falls back to in-memory storage (emptied on restart) with no jobs, schedules, or browser login. |
| `SPOV_SERVER_TOKEN` | Static bearer token (minimum 32 characters, e.g. `openssl rand -hex 32`). Required to start; keep it private — users should authenticate with `spov login`. |
| `MODAL_TOKEN_ID`, `MODAL_TOKEN_SECRET` | Dedicated Modal credentials for this deployment (do not reuse laptop tokens). |
| `MODAL_ENVIRONMENT` | Dedicated Modal environment. spov's reaper terminates expired `spov=1` sandboxes in this environment, so isolate it from personal dev sandboxes. |

**Optional:** `SPOV_LISTEN` (defaults to `127.0.0.1:8080`, so containers must set `:8080` as Compose/Kamal/K8s already do), `SPOV_MIGRATE_ON_START=true` (for Compose/dev only — production deploys should run `spov serve migrate up` separately), and model provider keys (see [Shared model keys](../docs/security.md#shared-model-keys)).

Any scalar config key can also be set via `SPOV_<PATH>` (e.g., `SPOV_SANDBOX_TIMEOUT`). See [`docs/configuration.md`](../docs/configuration.md).

## The server's user file

`spov serve` loads only its own user config file and environment variables (never `.spov.yaml`). Keep secrets and `SPOV_PUBLIC_URL` in env vars, and put server-wide config (`platforms`, `git.allow_all`, `sandbox` defaults, `quotas`, `prep`, `server.trusted_proxies`) in the config file:

- **Compose & Kamal** mount `deploy/server-config.yaml` at `/home/nonroot/.config/spov/config.yaml`.
- **Kubernetes** embeds the same file in the `spov-server-config` ConfigMap (`deploy/k8s/server-config.yaml`) — keep both copies in sync.

**Important:** Every platform used by `SPOV_PLATFORM_TOKEN_<NAME>` or user launches must be declared in `platforms:` here; env vars naming undeclared platforms are silently ignored.

<!-- @decision(DL-105) -->

## The credential proxy

Forge tokens and model keys run in a sidecar proxy container outside the agent's main container. Hosted servers **refuse to start** unless the binary embeds the proxy (`scripts/build-proxy.sh`, run automatically by releases and `deploy/Dockerfile`) — or `SPOV_TOKENS_IN_SANDBOX=1` is set to explicitly opt out (not recommended for shared servers).

## The sandbox image

Launches never build the base sandbox image. Run `spov serve image build` once on initial deploy and after every OpenCode pin bump (it's a fast no-op if already built, so Kamal's `pre-deploy` hook and `deploy/k8s/image-build-job.yaml` run it on every deploy).

Add-on variants build on first use unless `modal.build_on_demand: false` ([configuration.md](../docs/configuration.md#add-ons)). Hosted servers limit on-demand builds in memory to **1 concurrent build** and **5 new variants per 24 hours** per user (and 2 concurrent builds per replica overall). Set `modal.build_on_demand: false` and prebuild approved variants for untrusted or tightly budgeted deployments.

**Repository listing cache:** `GET /api/v1/repos` is cached in memory per replica for **60 seconds** per user and credential tier (coalescing concurrent misses) to protect your GitHub App rate limit. The launch forms show an older list, **up to 24 hours** old, while a new one is read. A credential update clears the user's lists on the replica that took it; another replica may still show the old one's repository names, to the same user, until its own next read finishes.

---

## Browser login

GitHub OAuth login is **disabled until configured** (without it, the server accepts only `SPOV_SERVER_TOKEN`).

| Variable | Purpose |
|---|---|
| `SPOV_GITHUB_OAUTH_CLIENT_ID`, `SPOV_GITHUB_OAUTH_CLIENT_SECRET` | GitHub OAuth app credentials (set both or neither). |
| `SPOV_ALLOWLIST_FILE` | Seed file for a brand-new deployment (default `/etc/spov/allowlist`). Ignored once Postgres has an admin. |

Browser login also requires `SPOV_DATABASE_URL` and `SPOV_PUBLIC_URL`. Register your GitHub OAuth app with callback `$SPOV_PUBLIC_URL/oauth/github/callback`.

- spov requests scopes `read:user` and `user:email` automatically (`user:email` is required to read private primary verified emails from `/user/emails`).
- `spov login` uses spov's own OAuth device flow (`/device/code`, `/device/token`, approval at `/device`) — nothing needs to be enabled on GitHub.
- Browser sessions live in Postgres (`web_sessions`), manageable via `GET/DELETE /api/v1/me/sessions`. Over HTTPS, the cookie is `HttpOnly; SameSite=Lax; Secure; Path=/` named `__Host-spov_session` (plain HTTP uses `spov_session`).

<!-- @decision(DL-105) -->

### The allowlist

The allowlist lives in Postgres and is managed under **Settings → People** or `/api/v1/allowlist`. Each replica caches it for 10 seconds.

Entries are either:
- **GitHub username (`@bob`, recommended):** Resolved to GitHub's numeric account ID when added, surviving username renames and recycled handles. (Adding a new `@login` makes one unauthenticated GitHub API call — subject to GitHub's 60 req/hr limit; existing entries are matched locally or by `id:<github_id>`.)
- **Email address (`bob@example.com`):** Matches the account's **primary, verified** GitHub email at sign-in.

Legacy users created before numeric IDs were tracked bind to their GitHub account on next sign-in *only* while an email entry still covers them. To migrate someone from email to `@login`: add `@login`, wait for them to sign in once, and then remove the email entry.

#### Managing via API

Calls require an admin token belonging to the allowlist's organization (`spov login` or browser session — `SPOV_SERVER_TOKEN` belongs to `local` and is rejected):

```sh
curl -H "Authorization: Bearer $TOKEN" https://spov.example.com/api/v1/allowlist

# Add or update admin status (by @login, email, or id:<github_id>)
curl -X PUT -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"admin":false}' https://spov.example.com/api/v1/allowlist/@bob

# Remove and off-board
curl -X DELETE -H "Authorization: Bearer $TOKEN" \
  https://spov.example.com/api/v1/allowlist/@bob
```

If two renamed accounts collide on a stale `@login`, the API returns `409` naming both `id:<github_id>` forms (the Settings UI always addresses existing rows by `id:`).

**Off-boarding on `DELETE`:** Removing the last entry covering a user immediately pauses their schedules, ends browser sessions, cancels unfinished jobs, stops live sessions (including held `sync` jobs), revokes CLI tokens, deletes all stored credentials, and writes an audit row (history and templates are kept). If any step fails, the remaining steps still run and the API returns `500` naming what's left — repeating the same `DELETE` retries cleanup. See [What removing a user does](../docs/security.md#what-removing-a-user-does) for edge cases.

**Self-lockout protection:** You cannot remove/demote your own last admin entry or leave the org with zero admins, and admin status is re-verified in Postgres on every write.

#### Seeding a new deployment

`SPOV_ALLOWLIST_FILE` is imported **once at startup whenever the org has zero admins** (which also acts as break-glass recovery if an org loses all admins in SQL). Format: one `@login` or email per line, optional `admin`, `#` comments, case-insensitive:

```text
# Initial users
@alice admin
bob@example.com
```

`@login` entries are resolved on GitHub within a 30-second startup budget. On a fresh database, a missing/invalid/empty seed file aborts startup; once an admin exists, the file is ignored.

#### SIGHUP

`spov serve` traps `SIGHUP` without exiting (logging where the allowlist lives) so accidental reload signals don't kill the process.

## CLI login

Once browser login is enabled, users authenticate their CLI via device flow:

```sh
spov login --server https://spov.example.com
```

Tokens expire after 90 days, are stored locally under `server:<host>` (and hashed in Postgres), and can be listed/revoked via **Settings → Access tokens** or `GET/DELETE /api/v1/me/tokens` (`current` revokes the calling token). Five wrong device codes lock out approval for 15 minutes.

## Service accounts

Service accounts are admin-managed non-human accounts (`<name>@service.invalid`) for CI/CD pipelines. They never sign in interactively, never appear on the allowlist, and can never be admins.

Manage them under **Settings → Service accounts** or `/api/v1/service-accounts` (admin credentials required; max **100** active accounts per org, **10** usable tokens per account):

```sh
# Create (name: 3-32 lowercase letters, digits, hyphens)
curl -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"release-bot","git_name":"Release Bot","git_email":"release-bot@example.com"}' \
  https://spov.example.com/api/v1/service-accounts

# List / update commit author
curl -H "Authorization: Bearer $TOKEN" https://spov.example.com/api/v1/service-accounts
curl -X PATCH -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"git_name":"Releases"}' https://spov.example.com/api/v1/service-accounts/release-bot

# Issue token (shown once; defaults to 365 days; 1-1095 or "no_expiry": true)
curl -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"release workflow","expires_in_days":180}' \
  https://spov.example.com/api/v1/service-accounts/release-bot/tokens

# List / revoke tokens
curl -H "Authorization: Bearer $TOKEN" \
  https://spov.example.com/api/v1/service-accounts/release-bot/tokens
curl -X DELETE -H "Authorization: Bearer $TOKEN" \
  https://spov.example.com/api/v1/service-accounts/release-bot/tokens/$TOKEN_ID

# Delete and off-board (repeats retry partial failures)
curl -X DELETE -H "Authorization: Bearer $TOKEN" \
  https://spov.example.com/api/v1/service-accounts/release-bot
```

- **Using a token:** Pass it via `SPOV_SERVER_TOKEN`. Store the account's own forge token with:
  ```sh
  SPOV_SERVER=https://spov.example.com SPOV_SERVER_TOKEN=$SERVICE_TOKEN spov credentials add github
  ```
- **Commit author:** Always enforced from the service account's configured `git_name`/`git_email` (request overrides are ignored).
- **Admin off-boarding:** Removing an admin does **not** revoke service tokens they issued (so pipelines keep running); audit logs and the token list identify the issuer so you can rotate them.
- **Quotas & control:** Adjust quotas with `PATCH /api/v1/users/{id}`. Admins can view, steer, interrupt, and cancel a service account's sessions and jobs. Deleting an account disables it immediately (`401`), off-boards its schedules/jobs/sessions/tokens/credentials, keeps its history, and reserves its name.

---

## Credentials

Launches resolve forge and model credentials in two tiers: **user's own first, then the organization's**.

| Variable | Purpose |
|---|---|
| `SPOV_CREDENTIAL_KEY` | 32-byte base64 AES-256-GCM key (`openssl rand -base64 32`) sealing user credentials and UI-stored GitHub Apps. Unset returns `501` for user credential writes. |
| `SPOV_CREDENTIAL_KEY_OLD` | Previous key during rotation (requires `SPOV_CREDENTIAL_KEY`). |
| `SPOV_GITHUB_APP_ID`, `SPOV_GITHUB_APP_PRIVATE_KEY` | Organization GitHub App (overrides **Settings → GitHub App**). See [GitHub access](../docs/github-access.md). |
| `SPOV_PLATFORM_TOKEN_<NAME>` | Organization token for a platform declared in `server-config.yaml` (uppercase; non-alphanumerics as `_`). |

### Single-operator deployments (no organization credential needed)

You don't need an organization credential at all for a personal hosted server: configure GitHub OAuth and `SPOV_CREDENTIAL_KEY`, sign in, and store your personal tokens via **Settings → Credentials** or `spov credentials add`.

<!-- @decision(DL-105) -->

### Key rotation and loss

- **Rotating `SPOV_CREDENTIAL_KEY`:** Set the new key as `SPOV_CREDENTIAL_KEY` and move the old key to `SPOV_CREDENTIAL_KEY_OLD`. Existing rows continue opening under the old key and re-encrypt under the new key when re-saved (there is no bulk re-encrypt yet).
- **Losing `SPOV_CREDENTIAL_KEY`:** Stored user credentials and UI-stored GitHub Apps become unreadable until re-entered (launches fail with a clear error rather than silently switching tiers). Back it up separately from Postgres.

---

## Quotas

Every quota is per user and enforced before creating billable sandboxes. Defaults apply automatically:

| Env var (or `quotas.*` in config) | Default | Applies to |
|---|---|---|
| `SPOV_QUOTAS_MAX_CONCURRENT_SESSIONS` | `5` | `starting` + `running` sessions, **excluding job sessions** |
| `SPOV_QUOTAS_MAX_CONCURRENT_JOBS` | `4` | Unfinished jobs (including `queued` and held `sync` jobs) |
| `SPOV_QUOTAS_MAX_JOB_DURATION` | `4h` | Maximum wall-clock budget per job |
| `SPOV_QUOTAS_MAX_TIMEOUT` | `8h` | Maximum session lifetime (hard cap `12h`) |
| `SPOV_QUOTAS_MAX_CPU` | `4` | Requested CPU **and** `cpu_limit` burst ceiling |
| `SPOV_QUOTAS_MAX_MEMORY_MIB` | `16384` | Requested memory **and** `memory_limit_mib` burst ceiling |

- Sessions and jobs use separate concurrency pools (enforced with Postgres advisory locks across replicas). Over-size requests return `422`; concurrency limits return `429`.
- A job's sandbox lifetime is its wall clock + 10 min launch/delivery margin + 1 hour steering headroom (capped at `max_timeout`).
- Burst ceilings count against quotas because Modal bills `max(requested, actual)`.
- **Per-user overrides (admin only):**
  ```sh
  curl -X PATCH "$SPOV_SERVER/api/v1/users/$ID" \
    -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
    -d '{"quota": {"max_concurrent_sessions": 6, "max_timeout": "4h"}}'
  ```
  Omitted fields inherit org defaults; `{"quota": {}}` resets to defaults. `GET /api/v1/users` lists effective quotas; `GET /api/v1/me` returns the caller's own.
- **Reaper backstop:** The reconciler lock holder terminates any spov sandbox older than `max_timeout + 1h` regardless of DB state.

### Preparing a job's goal

Before provisioning a job's sandbox, spov can run one control-plane model call to summarize the goal (appended alongside the original goal), title the job, and optionally suggest a check command.

With no `prep` config, spov auto-detects the first key present in the server's environment (never user credentials):

| Key | Auto-selected model (follows live catalog, with fallback) |
|---|---|
| `OPENROUTER_API_KEY` | newest `anthropic/claude-sonnet-*`, else `anthropic/claude-sonnet-5` |
| `GEMINI_API_KEY` | newest `gemini-*-flash`, else `gemini-3.8-flash` |
| `OPENAI_API_KEY` | newest `gpt-*-luna`, else `gpt-5.6-luna` |

> Remember that setting any of these three variables in the server environment also shares that key with users' sandboxes. To bill prep separately without sharing a key, set `SPOV_PREP_KEY_ENV` to a custom variable name (see [Shared model keys](../docs/security.md#shared-model-keys)).

To override (also configurable under `prep:` in `server-config.yaml`):

| Variable | Purpose |
|---|---|
| `SPOV_PREP_BASE_URL` | Any OpenAI-compatible endpoint (requires `SPOV_PREP_MODEL`) |
| `SPOV_PREP_MODEL` | Explicit model name (keeps detected endpoint if `BASE_URL` is unset) |
| `SPOV_PREP_KEY_ENV` | Env var holding the API key (requires `SPOV_PREP_MODEL`) |

If no key is configured, the prep pass is skipped cleanly and jobs open on the raw goal.

---

## Long responses through a proxy

Sync-backs (`spov fly`, `spov jobs apply`) stream up to **1 GiB** for up to **45 minutes**, live SSE views hold connections open, synced launches upload up to **24 MiB**, and messages with images upload up to **28 MiB**. Configure any reverse proxy in front of `spov serve` for:

- **No response buffering** (so streams and sync archives flow immediately)
- **Idle read timeout > 20 seconds** (SSE views send heartbeats every 20s and reopen every 5 min; sync-backs send keep-alives every 10s while packing)
- **Total response timeout > 45 minutes** (matching the server's sync-back bound)
- **Request bodies ≥ 30 MiB** (covering 24 MiB sync bundles and 28 MiB image messages)

Kamal's `deploy.yml` sets `proxy.response_timeout: 3600` and `proxy.buffering.responses: false` (kamal-proxy has no default body cap). For nginx ingress (`deploy/k8s/ingress.example.yaml`):

```yaml
nginx.ingress.kubernetes.io/proxy-buffering: "off"
nginx.ingress.kubernetes.io/proxy-read-timeout: "3600"
nginx.ingress.kubernetes.io/proxy-send-timeout: "3600"
nginx.ingress.kubernetes.io/proxy-body-size: "30m"
```

Also set `server.trusted_proxies` in `server-config.yaml` to your proxy's subnet (Kamal: `docker network inspect kamal`; Kubernetes: ingress controller pod CIDR) so sign-in rate limits see real client IPs ([Limits](../docs/server.md#limits)). A deploy drain (`25s`) aborts any sync-back in flight cleanly without modifying the user's checkout; retrying is safe.

<!-- @decision(DL-176) -->

---

## Health

| Path | Checks | Intended use |
|---|---|---|
| `/livez` | Process responsiveness only (never touches Postgres) | Liveness probe |
| `/readyz` | Postgres ping + migrations at head | Readiness & load balancer health check |
| `/startupz` | Same as `/readyz` with a longer timeout | Startup probe for cold databases |

All three are unauthenticated and return **`204 No Content`** when healthy — configure load balancers (such as AWS ALB, which defaults to `200`) to accept `204` or `2xx`.

## Metrics

Disabled by default ([`docs/metrics.md`](../docs/metrics.md)):

| Variable | Effect |
|---|---|
| `SPOV_METRICS_PROMETHEUS_LISTEN` | Serves unauthenticated `GET /metrics` on a separate listener (e.g. `127.0.0.1:9464` or private container network — never expose publicly) |
| `OTEL_EXPORTER_OTLP_ENDPOINT` / `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` | Pushes metrics via OTLP/HTTP (standard `OTEL_*` variables apply) |

With multiple replicas, sum counters/histograms across instances and use `max` for the shared gauges (`spov_jobs`, `spov_sessions`, `spov_job_oldest_queued_age_seconds`), which are emitted only by the reconciler lock holder. Import [`deploy/grafana/spov-dashboard.json`](grafana/spov-dashboard.json) for a prebuilt Grafana dashboard.

## Shutdown

On `SIGTERM`, `spov serve` stops accepting new connections, drains in-flight requests for up to **20 seconds**, stops the reconciler and job worker, and closes Modal/Postgres clients. In-flight launches continue running in Modal and are picked up by another replica.

Set your orchestrator's grace period above 20 seconds (`terminationGracePeriodSeconds: 30` in Kubernetes; `drain_timeout: 25` in Kamal).
