# The server and the dashboard

`spov serve` is spov's control plane: it manages credentials, launches sandboxes, and supervises autonomous jobs. Both the CLI and the web dashboard are HTTP clients of it.

## Local vs. hosted server

| | **Local (default)** | **Hosted (with Postgres)** |
|---|---|---|
| Setup | Automatic — the CLI spawns it on demand | `spov serve` + Postgres ([deploy/README.md](../deploy/README.md)) |
| Interactive sessions (`spov fly`) | Yes | Yes |
| Autonomous jobs & schedules | No | Yes |
| Web dashboard | No | Yes (GitHub sign-in) |
| Credentials | Local OS keyring (or `0600` file) | Per-user, encrypted in Postgres |
| Users | Single user | Multi-user allowlist, quotas, service accounts |

You can also run `spov serve` with Postgres on your own machine — a database is what unlocks jobs, schedules, and the dashboard, not a remote host.

## The local server

By default, there is nothing to run or configure. When you run a CLI command, spov starts `spov serve --local` on an ephemeral loopback port, records it in `~/.local/state/spov/server.json`, and lets it exit automatically a minute after the last request once no session is live; while one is, it stays up to record it and to stop it after its idle timeout with its workspace kept (kill the process sooner if you want it to pick up newly stored model keys right away).

- Logs live at `~/.local/state/spov/server.log`.
- Upgrading `spov` automatically stops an older local server so mismatched builds never collide.
- Session history is journaled on disk so stopped sessions stay resumable across restarts ([local-history.md](local-history.md)).

## A hosted server

Point the CLI at a hosted server via `--server <url>`, `SPOV_SERVER`, or `server.url` in `~/.config/spov/config.yaml`. The first time, `spov login --server <url>` signs in and saves that URL as `server.url`, so later commands use it without the flag. If the file already names another server, login asks before replacing it, and it prints the lines to add when the file is laid out in a way it does not edit.

```sh
spov login       # prints a code to approve in your browser and stores a CLI token
spov whoami      # shows your authenticated user and org
spov logout      # revokes the CLI token
```

See [`deploy/README.md`](../deploy/README.md) for setting up Postgres, GitHub OAuth, the allowlist, quotas, image build limits, and repository listing caching.

> **Before sharing a server with others,** read [Running a shared server safely](security.md). Model provider keys in the server's environment are shared with every signed-in user's sessions ([Shared model keys](security.md#shared-model-keys)), and spend is bounded by rate/concurrency limits rather than a total dollar cap ([Cost](security.md#cost)).

## The web dashboard

A server backed by Postgres serves the web dashboard with GitHub OAuth sign-in:

- **Sessions:** Live list of sessions with state, job badge, and age. Rows lead with the session's title (set by OpenCode or a job's prep pass) or its repository.
- **Jobs:** Filterable by **All**, **Active**, **Needs you** (`blocked` or `steered`), and **Finished**, leading with each job's title or goal.
- **Schedules:** Recurring jobs with upcoming runs and last run status (also linked from the Jobs page).
- **Start a session / Start a job:** Launch forms with a repository picker, template selector, model/reasoning pickers, and (for `pr` jobs) branch/PR policy.
- **Session & job detail page:** Shows the session and its job together in one view:
  - Live transcript (the browser talks only to `spov serve`, never directly to a sandbox — leaving a tab open does not keep a sandbox alive)
  - Job state, time budget, gate-by-gate verdict, deliverables (PRs or report previews), and sandbox credentials/env vars
  - Composer for steering messages, switching models and reasoning modes, and answering permission prompts
  - **Skills:** Type `/` at the start of a message to pick and attach a sandbox skill. In a session with several repositories, each repository's skills are listed under its name (`<repo>:<skill>`, shown as a label beside the skill), except those of the repository the session works in, which keep their own names
  - **Images:** Click **+**, paste, or drag-and-drop up to 4 images (`PNG`, `JPEG`, `GIF`, or `WebP`; 10 MiB each, 20 MiB total), with a note if the selected model may not accept images. spov does not store image bytes: thumbnails remain visible until reload, and afterward the message displays filename chips
  - **Controls:** **Interrupt** (stop current turn), **Resume** (hand a paused job back or reopen a stopped session), and confirmed **Cancel job** / **End session** (End session tells you what a resume would restore). Idle-stopped sessions show why they stopped in the transcript
- **Usage:** Month-to-date session count, sandbox hours, and estimated sandbox cost (model token cost is marked as untracked).
- **Settings:** Organized into sub-pages under a sidebar:
  - **Account:** **Defaults** (default model, git access, job time limit), **Git identity**, and **Access tokens** (active `spov login` tokens you can revoke)
  - **Sandboxes:** **Credentials** (OpenCode login, forge tokens, provider keys), **Routed credentials**, and **Templates**
  - **Organization** (hosted admins only): **GitHub App** ([credentials.md](credentials.md#github)), **People** ([below](#who-may-sign-in)), and **Service accounts** ([below](#service-accounts))

## Who may sign in

Hosted servers only allow users on the allowlist and [service accounts](#service-accounts) created by admins. Admins manage the allowlist under **Settings → People** (or via `/api/v1/allowlist`; initial deployments seed from a file — see [`deploy/README.md`](../deploy/README.md#the-allowlist)).

- **Prefer GitHub usernames (`@login`):** spov looks up the account on GitHub when added and stores its numeric GitHub ID. Access survives username renames, never transfers if a username is recycled, and doesn't care which email the user signs in with.
- **Email addresses also work:** Matches the user's **primary, verified** GitHub email at sign-in. If someone is denied access, the refusal page shows both their GitHub username and email so they can share either with an admin.
- **Migrating legacy email entries:** Entries created before GitHub IDs were tracked show *"has not signed in since accounts were added"*. Add their `@login`, let them sign in once to bind their account, and *then* remove the email entry — removing it beforehand off-boards them even if `@login` is already listed.
- **Preventing account takeover:** Someone admitted only by `@login` whose GitHub email already belongs to an earlier user row is refused until an admin adds the email entry too.
- **Off-boarding:** Removing the last entry covering a user immediately pauses their schedules, ends browser sessions, cancels unfinished jobs, stops live sessions, revokes CLI tokens, and deletes stored credentials (history and templates are preserved). If another entry still covers them, nothing is ended.

## Service accounts

For CI/CD pipelines that trigger jobs, use a **service account** rather than a personal token so jobs have their own quotas and keep running if an employee leaves.

- Admins create service accounts, set their commit author, and issue/revoke tokens under **Settings → Service accounts** or `/api/v1/service-accounts` (there is no CLI subcommand; see [`deploy/README.md`](../deploy/README.md#service-accounts) for `curl` examples).
- Service accounts never sign in via browser or device flow, never appear on the allowlist, and can never be admins.
- Tokens default to a 1-year lifetime (configurable up to 3 years, or non-expiring), with up to **10 usable tokens** per account for seamless rotation.
- Pipelines authenticate by setting `SPOV_SERVER_TOKEN` to the issued token. The account can run sessions/jobs, store its own forge credentials (`spov credentials add`), and revoke its own token, but cannot issue new tokens or override its configured git author.
- Removing an admin does **not** revoke service tokens they issued (so pipelines don't break); the token list shows who issued each token so you can rotate them.
- Deleting a service account immediately invalidates its tokens and off-boards its running jobs, sessions, schedules, and stored credentials (its name stays reserved and history is kept).

## Limits

The server enforces fixed in-memory rate and concurrency limits per replica to prevent overload. Only `server.trusted_proxies` is configurable. Rate-limited requests return `429` with a `Retry-After` header in seconds and a message naming the limit.

| Limit | Value | Response |
|---|---|---|
| Sign-ins started per IP (`GET /login`, `POST /device/code`) | 30 / min | `429` |
| Sign-ins started per network (IPv4 `/24`, IPv6 `/48`) | 300 / min | `429` |
| CLI device-token polls per IP (`POST /device/token`) | 120 / min | `429` (`slow_down`) |
| CLI device-token polls per network | 1,200 / min | `429` (`slow_down`) |
| In-progress browser sign-ins per replica (15 min window) | 10,000 | `503` with `Retry-After` |
| In-progress CLI device codes per replica (10 min window) | 10,000 | `503` with `Retry-After` |
| Share of either sign-in cap held by one network | 500 | `429` with wait time |
| API requests (`/api/v1/*`) per user | 600 / min (burst 100) | `429` |
| Session creates, job creates, resumes, and schedule run-nows per user | 20 / min | `429` |
| Open live event streams per user | 20 | `429` |
| Concurrent non-stream requests in flight per user | 32 | `429` |
| Request body size | 1 MiB (36 MiB for a session create, with its bundle and conversation; 24 MiB for job creates and resumes; 28 MiB for messages with images) | `413` |
| Request body read timeout | 30 s (5 min on those four routes) | `408` |
| In-flight messages with images | 2 per user, 8 per replica | `429` |
| Request header timeout | 10 s | connection closed |
| Idle keep-alive timeout | 2 min | connection closed |

Notes on how limits behave:
- IPv6 clients are grouped by `/64` for per-IP limits. Requests rejected by the browser guard spend no sign-in quota.
- `/livez`, `/readyz`, `/startupz`, `/opencode-pin.json`, static web assets, and the Prometheus listener are exempt. Live event streams reopen every 5 minutes without a cumulative time limit.
- `spov jobs wait` and `spov attach` automatically honor `Retry-After` (capped at 1 minute) instead of failing on `429`; the dashboard retries a `429` stream open once after `Retry-After`.
- Limits are per replica in memory (`N` replicas allow `N×` throughput and reset on restart).
- **Behind a reverse proxy:** Configure `server.trusted_proxies` ([configuration.md](configuration.md#behind-a-reverse-proxy-servertrusted_proxies)) so sign-in limits read client IPs from `X-Forwarded-For` instead of grouping all traffic under the proxy's IP. Refusals increment `spov_requests_limited_total` ([metrics.md](metrics.md)).
