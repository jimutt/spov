# Configuration reference

spov loads configuration in four layers, with each layer overriding the previous one:

1. Built-in defaults
2. **User file:** `~/.config/spov/config.yaml` (or `$XDG_CONFIG_HOME/spov/config.yaml`)
3. **Project file:** `.spov.yaml` in the current directory or nearest ancestor
4. **`SPOV_*` environment variables**

Later layers **replace** lists rather than appending to them (so a project `.spov.yaml` declaring `repos:` replaces your user `repos:`), while `sandbox.env` maps merge by key. Never put secrets in config files — store them with `spov credentials add`. Run `spov config show` to inspect the merged config and where each value came from.

**Project file restrictions:** Because `.spov.yaml` comes from a repository you may not control, spov refuses a project file that sets `platforms`, `server` (`server.url`), `updates`, `desktop`, `snapshots`, `history`, `sandbox.template`, or `sandbox.job_template`. Set those in your user file (or use `SPOV_SERVER` / `--server` / `SPOV_UPDATES_CHECK` / `SPOV_DESKTOP_PATH`).

**`spov serve` never reads `.spov.yaml`:** Both local and hosted servers load only their user config file and environment variables. See [`deploy/README.md`](../deploy/README.md) for hosted server config.

## Every key

This sample sets every key spov recognizes as a user config file (two mutually exclusive/unsupported keys are commented out so the sample validates cleanly). `scripts/check.sh` verifies this sample loads, sets every schema key, and round-trips through `spov config show`.

```yaml
version: 1                          # the only schema version

# --- Git platforms and repositories (CLI) ---------------------------------
platforms:
  - name: codefloe                  # referenced by repos[].platform and `spov credentials add`
    kind: forgejo                   # github | forgejo | gitea | gitlab (docs/forges.md)
    base_url: https://codefloe.com  # required for forgejo and gitea; github defaults to https://github.com (set it for GHE), gitlab to https://gitlab.com
    account: alice                  # the user the token belongs to, or the org a GitHub App is installed on
  - name: github
    kind: github
    base_url: https://github.com
    account: acme
    prefer: personal                # personal | shared: which credential a launch tries first on a hosted server (docs/github-access.md)

repos:                              # cloned into /workspace/<dir> at launch; gitlab owners may be group paths (group/subgroup)
  - platform: codefloe
    owner: alice
    name: widgets
  - platform: github
    owner: acme
    name: api
    dir: backend                    # default: the repository's name

landing: widgets                    # repo directory OpenCode starts in, or . for /workspace; default: the single repo, else /workspace

# --- The sandbox ------------------------------------------------------------
sandbox:
  cpu: 1                            # default 0.5
  memory_mib: 4096                  # default 2048
  cpu_limit: 2                      # hard ceilings, at least the request; 0 means none
  memory_limit_mib: 8192
  timeout: 4h                       # interactive session lifetime; default 4h, max 12h (jobs derive theirs from wall clock)
  idle_timeout: 30m                 # interactive idle timeout; default 30m, min 1m, max timeout (jobs equal timeout)
  regions: [eu]                     # Modal regions, broad (us, eu, ap) or narrow (us-east, eu-west, ...)
  cloud: aws                        # aws | gcp | oci | auto
  workdir: /workspace               # absolute; sessions land under /workspace
  egress: install                   # open | install | agent; default open for sessions and jobs
  egress_extra_domains: [pkg.example.com]  # added to install/agent, max 16; not allowed with open
  inbound_cidrs: [203.0.113.0/24]   # CIDRs allowed to reach the sandbox edge
  git_access: repos                 # repos | all for spov fly (treated as a preference by the server)
  job_git_access: repos             # repos | all for spov jobs create; never inherits git_access
  credentials: [acme-npm]           # restrict routed credentials for spov fly, or [none]; only narrows
  job_credentials: [none]           # same for spov jobs create; never inherits credentials
  needs: [npm.acme.com]             # hosts the project expects; warns at launch if no routed credential covers one
  template: acme                    # user file only: default sandbox template for spov fly
  job_template: acme-jobs           # user file only: default sandbox template for spov jobs create; never inherits template
  job_max_duration: 2h              # default job wall clock when --max-duration is unset; min 1m, clamped to quotas.max_job_duration
  job_sync_hold: 1h                 # how long a finished sync job holds its sandbox when --hold is unset; default 30m, min 1m
  sync: false                       # unset (default): plain spov fly in a checkout syncs it; true: always; false: never
  addons: [rust, postgres@16, node@22]  # dotnet, java, php, playwright, postgres, redis, ruby, rust; or bun, go, node, python, uv
  apt: [libvips-dev]                # extra Debian packages
  env:                              # non-secret env vars in the sandbox for sessions and jobs (see below)
    NODE_ENV: development
    OPENCODE_LOG_LEVEL: info
  plugins: [envsitter-guard@0.1.1]  # OpenCode 2 npm plugins for interactive sessions; --plugin replaces it (docs/plugins.md)
  # image: my-custom-image          # custom image not built by spov; cannot be combined with addons or apt
  # gpu: a10g                       # recognized only to be refused: v2 sandboxes do not support GPUs

# --- OpenCode ------------------------------------------------------------------
opencode:
  version: 2.6.5                    # pinned OpenCode version: sandbox must match exactly, local client is graded against it
  port: 4096

# --- Modal -----------------------------------------------------------------------
modal:
  app: spov                         # default spov
  environment: main                 # default: Modal's default environment
  build_on_demand: true             # build add-on variants on first launch; default true

# --- Commit identity ----------------------------------------------------------------
git:
  name: Alice Example               # default: your local git config
  email: alice@example.com
  allow_all: false                  # server only: allows git_access=all on deployment credentials (always allowed locally)

# --- Server connection & proxy -------------------------------------------------------
server:
  url: https://spov.example.com     # --server and SPOV_SERVER override; empty means local server
  trusted_proxies: [10.0.0.0/8, 192.0.2.10]  # spov serve only: reverse proxies trusted for X-Forwarded-For; default none

# --- Update notices (user file only) ------------------------------------------------
updates:
  check: true                       # check GitHub once per day for a newer release; default true

# --- OpenCode desktop app (user file only) -------------------------------------------
desktop:
  path: ~/apps/opencode-desktop     # the app --desktop opens; default: opencode-desktop on PATH, then where its installer puts it

# --- Server-only settings (read only by spov serve) ----------------------------------
quotas:                             # per-user defaults; 0 means built-in default, not unlimited
  max_concurrent_sessions: 5
  max_concurrent_jobs: 4
  max_job_duration: 4h
  max_timeout: 8h
  max_cpu: 4
  max_memory_mib: 16384

snapshots:                          # exit snapshots for resume (requires credential proxy + persistent store)
  enabled: true                     # false disables new snapshots; existing ones age out
  retention: 168h                   # 1h to 720h (Modal retains snapshots up to 30 days)
  max_per_user: 20                  # oldest pruned first; 0 means no cap

history:                            # session history retention and storage limits
  retention: 720h                   # local server only: delete stopped sessions after this duration; 0 keeps forever
  max_session_mib: 1024             # any server: max stored events/messages per session before recording stops

reports:                            # collected report files of finished report jobs
  retention: 0s                     # delete them this long after the job finished; 0 keeps forever, else at least 1h

metrics:                            # see docs/metrics.md; OTLP uses OTEL_EXPORTER_OTLP_* env vars
  prometheus_listen: 127.0.0.1:9464 # serves unauthenticated GET /metrics on its own listener; empty disables

prep:                               # control-plane model call that prepares a job's goal
  base_url: https://openrouter.ai/api/v1  # any OpenAI-compatible endpoint; requires model
  model: anthropic/claude-haiku-4.5
  key_env: SPOV_PREP_API_KEY        # env var holding its API key; default: auto-detected from environment
```

## Who reads what

| Section / Key | Read by |
|---|---|
| `repos`, `landing`, `server.url`, `updates`, `desktop` | CLI |
| `platforms`, `opencode` | CLI and `spov serve` |
| `sandbox`, `git.name`, `git.email` | CLI (sent with each request); `spov serve` uses its own as defaults |
| `modal`, `quotas`, `snapshots`, `history`, `reports`, `metrics`, `prep`, `git.allow_all`, `server.trusted_proxies` | `spov serve` only |

The server's own `sandbox.addons` and `sandbox.apt` apply whenever a launch doesn't specify them (such as sessions started from the web dashboard).

### Update notices: `updates.check`

At most once a day, spov sends a single `HEAD` request to `https://github.com/jimutt/spov/releases/latest` (exposing your IP to GitHub). When a newer release exists, `spov fly` prints a one-line notice as its launch view closes, and `spov version` prints it too:

```text
spov 0.11.2 is available (you have 0.11.0): spov update
```

Homebrew installs suggest `brew upgrade --cask spov` instead. Results (including failures) are cached in `update-check.json` under `$XDG_STATE_HOME/spov` (default `~/.local/state/spov`). Nothing is checked or printed when stderr is not a TTY, when `CI` is set, or on non-release builds.

Set `updates.check: false` in your user config or `SPOV_UPDATES_CHECK=false` to disable the check completely (`spov update` still works manually). Against a hosted server, `spov version` also notes if the server runs a different version — that check only queries your own server and stays enabled.

### Behind a reverse proxy: `server.trusted_proxies`

`spov serve` rate-limits sign-ins and CLI device-token polls by client IP ([Limits](server.md#limits)). Behind a reverse proxy or load balancer, every connection appears to come from the proxy's IP unless you list the proxy's IP or CIDR ranges in `server.trusted_proxies` (file-only, like all list keys).

- For requests from a trusted peer, spov reads `X-Forwarded-For` from the right and uses the first address not in `trusted_proxies`, preventing clients from spoofing their IP.
- For untrusted peers, `X-Forwarded-For` is ignored (logging one warning on the first occurrence).
- Invalid addresses or CIDRs with host bits set (`10.0.0.1/8`) prevent the server from starting.
- Only list proxies you control. `trusted_proxies` is used solely for rate limits — never for cookies, redirects, or the browser guard.

### A project file can only take routed credentials away

By default, sessions receive all your routed credentials except those stored with `--attach asked`. Setting `sandbox.credentials` (or `sandbox.job_credentials`) in your user file or `.spov.yaml` restricts that set (or clears it with `[none]`). A project file can **never** add credentials you wouldn't otherwise attach. To override explicitly on a single launch, pass `--credentials a,b` or `--no-credentials`.

### A project file cannot name a sandbox template

Because a [sandbox template](sandbox.md#sandbox-templates) can attach `--attach asked` routed credentials, `sandbox.template` and `sandbox.job_template` are only allowed in your user config file.

When a launch uses a template, the template replaces `sandbox.egress`, `egress_extra_domains`, `addons`, `apt`, `env`, `plugins`, and `git_access` (`job_git_access` for jobs) from your config files and notes which keys were replaced. Only CLI flags override a template. `sandbox.credentials` still narrows the template's credential list.

### A project file can ask for git access `all`

`sandbox.git_access` and `sandbox.job_git_access` *are* allowed in `.spov.yaml`. With `all`, the proxy injects your git token for **every** repository it can reach on that forge, not just the session's repos. Before launching inside an untrusted repo, check its `.spov.yaml` for `git_access: all` (pass `--git-access repos` to override).

## Environment variables

Every scalar config key maps to an uppercase `SPOV_*` variable with dots replaced by underscores — for example, `SPOV_SANDBOX_TIMEOUT=2h`, `SPOV_MODAL_BUILD_ON_DEMAND=false`, `SPOV_GIT_ALLOW_ALL=1`, and `SPOV_SERVER_URL`. List keys (`platforms`, `repos`, `regions`, `addons`, `apt`, `trusted_proxies`, etc.) and `sandbox.env` can only be set in YAML files.

Empty values count as unset. Run `spov config show` to see which `SPOV_*` variables were applied and which were ignored (variables read directly outside config layers, like `SPOV_SERVER`, appear as ignored there).

### Direct environment variables (not config keys)

See [`deploy/README.md`](../deploy/README.md) for full hosted deployment details.

| Variable | Read by | Meaning |
|---|---|---|
| `SPOV_SERVER` | CLI | Server URL (`--server` overrides it; it overrides `server.url`) |
| `SPOV_SERVER_TOKEN` | CLI, `spov serve` | Bearer token. Hosted servers require one of at least 32 characters (`openssl rand -hex 32`). |
| `SPOV_DATABASE_URL` | `spov serve` | Postgres connection string (required for jobs, schedules, and web login) |
| `SPOV_MIGRATE_ON_START` | `spov serve` | `1`/`true`/`yes`/`on` runs migrations before listening (for dev/Compose) |
| `SPOV_PUBLIC_URL` | `spov serve` | External origin used by the browser guard, cookies, and OAuth redirects |
| `SPOV_LISTEN` | `spov serve` | Bind address when `--listen` is unset (default `127.0.0.1:8080`) |
| `SPOV_TOKENS_IN_SANDBOX` | `spov serve` | `1` permits starting a hosted server built without the credential proxy |
| `SPOV_CREDENTIAL_KEY`, `SPOV_CREDENTIAL_KEY_OLD` | `spov serve` | AES-256-GCM encryption keys for stored credentials (`_OLD` is for key rotation) |
| `SPOV_GITHUB_APP_ID`, `SPOV_GITHUB_APP_PRIVATE_KEY` | `spov serve` | Organization GitHub App (overrides Settings) |
| `SPOV_PLATFORM_TOKEN_<NAME>` | `spov serve` | Organization token for platform `<name>` (uppercase, non-alphanumerics as `_`) |
| `SPOV_GITHUB_OAUTH_CLIENT_ID`, `SPOV_GITHUB_OAUTH_CLIENT_SECRET` | `spov serve` | GitHub OAuth app for web login (set both or neither) |
| `SPOV_ALLOWLIST_FILE` | `spov serve` | Seed file for a brand-new deployment's allowlist |

## Environment variables in the sandbox

`sandbox.env` sets non-secret environment variables in every session and job container (for things like `NODE_ENV`, test DB URLs, locales, feature flags, or `OPENCODE_LOG_LEVEL`). Values are stored in plain text, shown on the session page and in `spov ls --json`, and visible in Modal. Store secrets as [routed credentials](credentials.md#private-registries-and-other-services).

- **Strings only:** Quote values YAML would parse as booleans, numbers, or dates (`"true"`, `"1.10"`, `"0755"`, `"2024-01-01"`). Unquoted non-strings are rejected rather than coerced.
- **Merging:** Project `sandbox.env` merges key-by-key over user `sandbox.env` (an empty `env:` clears it). `--env KEY=VALUE` overrides both (`KEY=` sets an empty value). The server's `sandbox.env` serves as the base layer underneath every request.
- **Limits:** Case-insensitive names matching `[A-Za-z_][A-Za-z0-9_]*` (max 128 bytes), max 4 KiB per value, max 64 variables and 32 KiB total per session.
- **Reserved names (refused):**
  - Variables managed by spov: `HOME`, `PATH`, add-on vars, proxy vars, provider API keys (`ANTHROPIC_API_KEY`, etc.), and `OPENCODE_PASSWORD`
  - Prefixes: `SPOV_`, `GIT_`, `LD_`, `XDG_`, `MISE_`
  - Shell, proxy, and CA trust overrides: `BASH_ENV`, `ENV`, `SHELLOPTS`, `BASHOPTS`, `IFS`, `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`, `NO_PROXY`, `SSL_CERT_FILE`, `SSL_CERT_DIR`, `NODE_EXTRA_CA_CERTS`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, `JAVA_TOOL_OPTIONS`, `_JAVA_OPTIONS`, `JDK_JAVA_OPTIONS`
  - Forge CLI overrides: `GH_TOKEN`, `GITHUB_TOKEN`, `GH_ENTERPRISE_TOKEN`, `GITHUB_ENTERPRISE_TOKEN`, `GH_HOST`, `GH_CONFIG_DIR`, `GITLAB_TOKEN`, `GITLAB_ACCESS_TOKEN`, `GITLAB_HOST`, `GITLAB_URI`, `GL_HOST`, `GLAB_CONFIG_DIR`, `GITEA_TOKEN`, `GITEA_SERVER_URL`
  - Protected OpenCode vars: `OPENCODE_PASSWORD`, `OPENCODE_SERVER_PASSWORD`, `OPENCODE_API_KEY`, `OPENCODE_CONFIG`, `OPENCODE_CONFIG_CONTENT`, `OPENCODE_CONFIG_DIR`, `OPENCODE_CLI_CONFIG_CONTENT`, `OPENCODE_CONFIG_PROJECT_DISABLE`, `OPENCODE_DISABLE_PROJECT_CONFIG`, `OPENCODE_MODELS_URL`, `OPENCODE_MODELS_PATH`, `OPENCODE_BROWSER_ALLOW_PRIVATE_LAN`, `OPENCODE_EXPERIMENTAL_PUSH_RELAYS`, `OPENCODE_RIPGREP_PATH`, `OPENCODE_SERVICE_BIND_TIMEOUT_MS`, `OPENCODE_SERVICE_REGISTRATION_INTERVAL_MS`, `OPENCODE_CLIENT`, `OPENCODE_ROUTE`, `OPENCODE_SESSION_ID`, `OPENCODE_FLAGS`, `OPENCODE_WEB_DIR`, plus `OPENCODE_PTY_*` and `OPENCODE_SSH_ASKPASS_*` (all other `OPENCODE_*` vars are allowed)

## Add-ons

`sandbox.addons` accepts `name` (installs spov's default) or `name@version`. Version syntax is validated by format rather than a hardcoded list, so newer upstream releases work automatically:

| Add-on | Accepted versions | Default |
|---|---|---|
| `dotnet` | semver (`10`, `10.0`, `10.0.404`), via mise | `10.0.404` |
| `java` | Temurin major or full release (`21`, `21.0.13+9.0.LTS`), via mise | `21.0.13+9.0.LTS` |
| `php` | `major.minor` from `deb.sury.org` (`php@8.1`); includes Composer | `8.4` |
| `playwright` | exact semver (`1.65.1`); installs Chromium in `/ms-playwright` | `1.65.1` |
| `postgres` | major version from `apt.postgresql.org` (`postgres@14`); auto-started | `17` |
| `redis` | `major.minor` or exact from `packages.redis.io` (`redis@7.2`, `redis@7.2.16`); auto-started | `8.0` |
| `ruby` | semver (`3.4`, `3.4.13`), via mise | `3.4.13` |
| `rust` | `stable` or semver (`1.90`, `1.100.1`), via mise/rustup | `1.100.1` |
| `node`, `python`, `go`, `bun`, `uv` | any semver mise installs (`node@22`, `python@3.12`) | base image version |

Pinning a default language installs it alongside the base version (setting it as the sandbox default; repo version files still win). Requesting a default language at the base image's exact version is a no-op.

Any add-on or extra `apt` package creates a variant image built automatically on first launch (unless `modal.build_on_demand: false`, in which case prebuild via `spov serve image build --addons ... --apt ...`). On hosted servers, on-demand builds are limited per user in memory to **1 concurrent build** and **5 new variants per 24 hours** (`429` with retry time beyond that). Local servers have no build limits.

### Partial versions follow new releases

Partial versions (`node@22`, `java@21`, `postgres@14`, `rust@stable`) are resolved by the server against mise's version index or the upstream apt `Packages` index (cached for 1 hour; requires egress to `mise-versions.jdx.dev`, `apt.postgresql.org`, `packages.sury.org`, and `packages.redis.io`).

When a newer patch ships, launches immediately boot the previous build while building the new patch in the background so the next launch gets it. With `modal.build_on_demand: false`, launches stay on the last prebuilt image until an operator runs `spov serve image build --addons ...`. A session's `installed_addons` field records the exact versions booted.

Build metadata is stored in Postgres on hosted servers and in `~/.local/state/spov/variants.json` locally.

### Pruning unused images

The server tracks every image it publishes and prunes unused ones daily:

| Image type | Deleted after unused for |
|---|---|
| Variant replaced by a newer build of the same add-ons | 7 days |
| Latest variant of its add-ons (only when `build_on_demand` is enabled) | 30 days |
| Base image (or variants) from an older OpenCode pin | 30 days |
| Proxy image from an older spov build | 7 days |

Current base/proxy images and images backing live sessions are never deleted. Run `spov serve image prune --dry-run` to preview or `spov serve image prune` to prune immediately (run from the deployed build).

Each server maintains its own image registry — give separate deployments (like local vs. hosted) separate Modal environments so one doesn't prune an image the other still expects. Use `spov serve image build --rebuild` to manually republish a deleted image.
