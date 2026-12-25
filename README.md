<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/spov-logotype-dark.svg">
    <img alt="spov" src="docs/assets/spov-logotype-light.svg" width="280">
  </picture>
</p>

<p align="center">
  <strong>Run OpenCode in disposable, remote Modal sandboxes.</strong>
</p>

<p align="center">
  <a href="#get-started">Install</a>
  &nbsp;·&nbsp;
  <a href="docs/README.md">Docs</a>
  &nbsp;·&nbsp;
  <a href="docs/sessions.md">Sessions</a>
  &nbsp;·&nbsp;
  <a href="docs/jobs.md">Jobs</a>
  &nbsp;·&nbsp;
  <a href="docs/server.md">Dashboard</a>
  &nbsp;·&nbsp;
  <a href="https://github.com/jimutt/spov/releases">Releases</a>
</p>

<p align="center">
  <a href="https://spov.dev/#video"><img alt="Watch the video (3 min): spov fly's launch view, an ASCII curlew beside the launch steps" src="docs/assets/video-poster.png" width="720"></a>
</p>

spov runs an [OpenCode](https://opencode.ai) agent inside a fresh [Modal](https://modal.com) sandbox with only the repositories you choose. Work from your terminal or the OpenCode desktop app, and have the agent's commits and edits synced back to your local checkout when you quit — or hand off a goal and let it work unattended until it opens a pull request or writes a report.

```sh
cd your-repo
spov fly
```

> **OpenCode 2 only.** spov runs [OpenCode 2](https://opencode.ai/v2/docs) in its sandboxes and expects OpenCode 2 locally for the terminal UI. OpenCode 1 and v1-only plugins are not supported; see [OpenCode plugins](docs/plugins.md).

> **Early days.** Everything documented here works and is tested against real Modal, GitHub, GitLab, and Forgejo, though interfaces may still change between releases.

## Why spov

- **Off your laptop.** Each agent runs in its own disposable sandbox with only the repos it needs — no access to your home directory, SSH keys, or other projects.
- **Credentials stay out of the sandbox.** Git tokens, model API keys, and registry tokens live in a sidecar proxy that injects them only into allowed requests. Inside the sandbox, the agent only sees placeholders.
- **Work syncs back safely.** Inside a git checkout, `spov fly` starts from your current branch (including unpushed commits) and copies commits and uncommitted edits back when you exit. Nothing is overwritten.
- **Hand off whole tasks.** Autonomous jobs run unattended until they open a PR or write a report, and spov independently verifies the result (your check command passes, the PR or report exists) before marking a job successful.
- **Sandboxes don't linger.** Modal bills for wall-clock time, so spov stops sandboxes when you quit, shuts down idle sessions automatically, and enforces hard time limits.
- **Terminal, desktop app, or browser.** Use the OpenCode TUI, the OpenCode desktop app (`spov fly --desktop` or the [desktop plugin](docs/sessions.md#spov-inside-your-own-opencode-app)), OpenCode's web UI, or spov's own [web dashboard](docs/server.md) to launch, watch, and steer sessions and jobs.

## Get started

You need:

- Linux or macOS (WSL on Windows) with `git`
- A [Modal](https://modal.com) account (sandboxes run and are billed there)
- A GitHub account with [`gh`](https://cli.github.com) signed in, or a GitHub App (Forgejo, Gitea, and GitLab work too — see [Credentials](docs/credentials.md#forgejo-gitea-and-gitlab))
- A model: an OpenCode Go or Zen subscription, or an API key like `ANTHROPIC_API_KEY`

### 1. Install spov

Install spov along with the pinned OpenCode 2 client:

```sh
curl -fsSL https://github.com/jimutt/spov/releases/latest/download/install.sh | sh -s -- --with-opencode
```

This installs `spov` to `~/.local/bin` and updates cleanly with `spov update`. On Homebrew, `brew install jimutt/tap/spov` installs `spov` alone; install OpenCode 2 separately (`curl -fsSL https://opencode.ai/v2/install | bash`).

<details>
<summary>Install paths, signature verification, updates, and version pinning</summary>

- **Install locations:** `spov` goes into `~/.local/bin` (the script warns if it is not on your `PATH`). The pinned OpenCode binary goes into `~/.local/share/spov/bin/`.
- **Verification:** [scripts/install.sh](scripts/install.sh) verifies download checksums and checks the Sigstore signature when `cosign` is installed. Without `cosign`, it still verifies checksums and prints a one-line notice; set `SPOV_REQUIRE_SIGNATURE=1` to require a signature check.
- **Updating:** `spov update` always verifies the release signature (via Sigstore, no `cosign` needed; connects to `tuf-repo-cdn.sigstore.dev`), swaps the binary, installs the matching OpenCode version, and refreshes an installed desktop plugin (OpenCode asks you to approve updated plugin files on next start). Pass `--version 0.11.0` to install a specific release (downgrades prompt for confirmation). If Homebrew complains about an invalid cask, run `brew update` first.
- **Update notices:** spov checks for a newer release at most once a day and shows a one-line notice in `spov fly` and `spov version`. Set `updates.check: false` to disable it ([configuration.md](docs/configuration.md#update-notices-updatescheck)).
- **Pinning on install:** `… | SPOV_VERSION=0.2.0 sh -s -- --with-opencode` installs a specific release. Versions must match `N.N.N` or `N.N.N-prerelease`.

</details>

### 2. Run setup

```sh
spov init
```

`spov init` checks what a first launch needs and walks you through setting up anything missing, asking before every change:

- **Modal:** runs `modal setup` in your terminal
- **GitHub:** uses your `gh` login (running `gh auth login` if needed) and writes the `platforms` entry to `~/.config/spov/config.yaml`
- **Model:** signs in to OpenCode Go or Zen (no API key needed) or stores a pasted API key
- **Sandbox image:** builds the base image once (takes a few minutes)

You can re-run `spov init` anytime — completed steps are skipped. `spov init --check` only checks and exits `1` if anything required is missing.

### 3. Launch a session

From any clean git checkout on GitHub:

```sh
cd your-repo
spov fly
```

spov creates a sandbox, clones your repo at your current branch, waits for OpenCode, and opens the TUI (showing launch progress and an estimated hourly sandbox cost along the way). When you quit, commits and uncommitted edits are synced back to your checkout and the sandbox is terminated.

Your checkout must be clean and on a branch (untracked files count): commit or stash first, or pass `--no-sync` to skip syncing. From anywhere else, run `spov fly --repo owner/name` to start on a repo's default branch.

Prefer the desktop app? Run `spov fly --desktop` to open a session in the OpenCode desktop app, or run `spov desktop-plugin install` to launch sandboxes directly from inside your own OpenCode app.

<details>
<summary>Manual setup (for scripting, GitHub Apps, or Forgejo / Gitea / GitLab)</summary>

`spov init` runs the steps below automatically for GitHub via `gh`. Use manual commands to script setup or configure other forges and GitHub Apps.

**Connect Modal and build the base image:**

```sh
uvx modal setup        # or: pipx run modal setup, or pip install modal && python3 -m modal setup
spov serve image build # run once, and again when spov bumps its OpenCode pin
```

`modal setup` writes `~/.modal.toml` (`MODAL_TOKEN_ID` and `MODAL_TOKEN_SECRET` work too).

**Connect GitHub** in `~/.config/spov/config.yaml`:

```yaml
platforms:
  - name: github
    kind: github
    account: your-username
```

Then link your `gh` login (`gh auth login` first if needed):

```sh
spov credentials add github --from-gh
```

A GitHub App is even better because each session gets a short-lived token scoped to only its repositories ([credentials.md](docs/credentials.md#github)).

**Add a model:** store an API key or sign in to OpenCode Go/Zen:

```sh
spov credentials add ANTHROPIC_API_KEY   # or OPENROUTER_API_KEY, OPENAI_API_KEY, ...
# or:
spov login opencode
```

</details>

### Troubleshooting

- **Not sure what's missing?** Run `spov init --check`.
- **"image not published":** Build the base image with `spov serve image build`.
- **Agent can't reach a model:** Add a key via `spov init` or `spov credentials add`. If the local server is already running, it picks up new keys on restart (it exits automatically a minute after your last session has stopped).
- **OpenCode version mismatch:** Run `spov update` (or re-run the install script with `--with-opencode`).
- **Anything else:** Check `~/.local/state/spov/server.log` and inspect your active config with `spov config show`.

## What you can do

### Interactive sessions

| Command | What it does |
|---|---|
| `spov fly` | Launch a session in this checkout (or with `--repo owner/name`) |
| `spov fly --web` | Launch and open OpenCode's web UI in your browser |
| `spov fly --desktop` | Launch and open the OpenCode desktop app |
| `spov desktop-plugin install` | Add spov to your own OpenCode desktop app |
| `spov ls` | List your sessions with state and age |
| `spov attach <name>` | Rejoin a running session |
| `spov stop <name>` | Stop a session (`--sync` copies its work back first) |
| `spov resume <name>` | Reopen a stopped session in a new sandbox |

See [Interactive sessions](docs/sessions.md) for all flags, repo selection, syncing, resuming, and `--json` output.

### Autonomous jobs

```sh
spov jobs create --repo acme/app --check './app/scripts/check.sh' \
  "Fix the flaky retry test in internal/queue and open a pull request"
```

Jobs run unattended until they deliver a pull request, a report, or synced local changes, and spov checks three gates before marking them successful: your check passes, the deliverable exists, and the agent made progress with no unanswered questions. You can watch, steer, or take over anytime, or run recurring jobs on a cron schedule (`spov jobs schedule`).

Jobs require a server with Postgres — the Compose file in [deploy/README.md](deploy/README.md#compose) runs one locally. See [Autonomous jobs](docs/jobs.md).

### Web dashboard

A server with Postgres also serves a web dashboard (with GitHub sign-in) for starting, watching, and steering sessions and jobs, managing schedules, answering agent questions, and tracking estimated sandbox costs. See [The server and the dashboard](docs/server.md).

## How it works

```text
you ── spov (CLI, desktop app, or dashboard) ── spov serve ── Modal sandbox
                                                               ├── OpenCode + your repos in /workspace
                                                               └── credential proxy (holds all tokens)
```

`spov serve` is the control plane: it manages credentials, creates sandboxes, and supervises jobs. Both the CLI and the web dashboard talk to it over HTTP. Locally, the CLI starts and stops `spov serve` automatically on demand. Teams run a single shared server backed by Postgres for multi-user access, jobs, schedules, and the dashboard ([deploy/README.md](deploy/README.md)).

Every sandbox ships with a general-purpose toolchain (Python, Node, Bun, Go, build tools) and supports add-ons like Rust, Java, or Postgres. See [The sandbox](docs/sandbox.md) for installed tools, network rules, cost, and reusable [sandbox templates](docs/sandbox.md#sandbox-templates).

## Configuration

spov merges `~/.config/spov/config.yaml`, a project's `.spov.yaml`, and `SPOV_*` environment variables. Put repo-specific sandbox settings in `.spov.yaml`:

```yaml
# .spov.yaml
sandbox:
  addons: [rust, postgres@16]
  env:
    RUST_LOG: debug
```

Commit `.spov.yaml` before running `spov fly` (synced launches require a clean checkout). Run `spov config show` to inspect the merged config and where each value came from. Never put secrets in config files — store them with `spov credentials add`.

See [Configuration reference](docs/configuration.md) for every key.

## Documentation

Browse the [documentation index](docs/README.md), or jump straight to a guide:

- [Interactive sessions](docs/sessions.md) — launching, the OpenCode desktop app and plugin, syncing, resuming, and scripting with `--json`
- [Autonomous jobs](docs/jobs.md) — goals, checks, steering, sync jobs, schedules, and verdicts
- [Credentials](docs/credentials.md) — GitHub, Forgejo, Gitea, GitLab, model providers, and routed credentials
- [The sandbox](docs/sandbox.md) — toolchain, add-ons, env vars, security, network access, templates, and cost
- [OpenCode plugins](docs/plugins.md) — adding OpenCode 2 plugins via config, templates, or a repo's `opencode.json`
- [The server and the dashboard](docs/server.md) — local vs. hosted mode, login, allowlist, service accounts, and rate limits
- [Configuration reference](docs/configuration.md) — every config key and env var
- **Reference:** [Forges](docs/forges.md) · [GitHub access](docs/github-access.md) · [Local history](docs/local-history.md) · [Metrics](docs/metrics.md) · [HTTP API (OpenAPI)](docs/api/openapi.yaml)
- **Self-hosting:** [Deploying spov](deploy/README.md) · [Running a shared server safely](docs/security.md)
- **Security:** [Reporting a vulnerability](SECURITY.md)

## Contributing

<!-- Building from source lives in docs/development.md. @decision(DL-099) -->

See [docs/development.md](docs/development.md) for building from source, running checks, and integration tests. [`AGENTS.md`](AGENTS.md) maps the codebase.

## License

MIT. See [`LICENSE`](LICENSE).
