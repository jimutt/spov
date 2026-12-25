# The sandbox

Every session and job runs in its own isolated [Modal](https://modal.com) container with your repositories under `/workspace`, OpenCode running inside, and a credential proxy container beside it.

## What is installed

Every sandbox runs Debian 13 (trixie) with:

- **Core tools:** `git`, `ripgrep`, pinned `opencode`, and the forge CLIs — `gh` (GitHub), `tea` (Forgejo/Gitea), and `glab` (GitLab) — preconfigured with placeholders so traffic flows through the credential proxy.
- **Default toolchain (pinned):** build tools (`build-essential`, `pkg-config`), Python + `uv`, Node LTS + corepack (`pnpm`, `yarn`), Bun, Go, plus `jq`, `sqlite3`, `fd`, `zip`, `unzip`, and `openssh-client`.
- **Automatic version files:** A repo's `.nvmrc`, `.python-version`, `.tool-versions`, and `mise.toml` are respected via [mise](https://mise.jdx.dev), and `go.mod` via Go. Missing versions download on first use (requires egress).

spov writes `/workspace/AGENTS.md` so the agent knows what is installed. Docker is not available inside a sandbox.

## Add-ons

Add extra languages, databases, or system packages in your user config or a project's `.spov.yaml`:

```yaml
sandbox:
  addons: [rust, postgres@16, node@22]
  apt: [libvips-dev]
```

- **Curated add-ons:** `dotnet`, `java`, `php`, `playwright`, `postgres`, `redis`, `ruby`, and `rust`. A bare name installs spov's tested default; a partial version like `java@21` resolves to the newest matching release automatically (rebuilding new patches in the background while sessions keep booting the previous build).
- **Services:** `postgres`, `php`, and `redis` install from upstream apt repos and accept any published version (`postgres@14`, `php@8.1`, `redis@7.2`). Postgres and Redis start automatically when the sandbox boots.
- **Pinning default languages:** Include `node@22`, `python@3.12`, `go@1.24`, `bun@1.3`, or `uv@0.9` to bake that version into the image instead of downloading it every session (repo version files still take precedence).

Adding any add-on or extra `apt` package creates an image variant built on first launch (seconds to a few minutes, once) unless `modal.build_on_demand` is `false` (in which case prebuild with `spov serve image build --addons ... --apt ...`). Unused variants are automatically pruned over time. See [configuration.md](configuration.md#add-ons) for versions and defaults.

**Build limits on hosted servers:** Hosted servers limit each user to **1 concurrent build** (a second launch waits) and **5 new variants per 24 hours** (failed builds count; exceeding returns `429` with the reset time). Booting an already-built variant or running `spov serve image build` never counts or waits. Local servers have no build limits.

## Environment variables

Pass non-secret environment variables via `sandbox.env` (in `~/.config/spov/config.yaml` or `.spov.yaml`) or `--env KEY=VALUE` on `spov fly` and `spov jobs create`:

```yaml
sandbox:
  env:
    NODE_ENV: development
    OPENCODE_LOG_LEVEL: info
```

- User and project `sandbox.env` maps merge by key, and `--env` overrides both.
- Always quote values that YAML would coerce (`"true"`, `"1.10"`, `"0755"`).
- Variables are **not secret** — they are stored in plain text and shown on the session page. Use a [routed credential](credentials.md#private-registries-and-other-services) for tokens or API keys.
- Protected variable names (such as `PATH`, `GITHUB_TOKEN`, or `OPENCODE_CONFIG`) are rejected. See [configuration.md](configuration.md#environment-variables-in-the-sandbox) for the full list.

## Credentials stay outside the sandbox

Forge tokens, model API keys, and routed credentials never enter the main sandbox container where the agent and its shell run. Instead, a **credential proxy** runs in a separate sidecar container and injects credentials only into allowed requests:

- Git operations on the session's repositories
- Allowed REST API calls (blocking merge endpoints, repo settings, keys/secrets, and deletion on stored tokens)
- Model provider and configured routed-credential hosts

Inside the sandbox, `git remote -v` and config files show placeholders, never real tokens, and the proxy scrubs credentials from HTTP responses. See [forges.md](forges.md) for exact endpoint rules.

**What this means for security:** The agent cannot steal your raw tokens, *but it can still use the access those tokens grant* (for instance, pushing to unprotected branches). Always protect your default branch on the forge, use a GitHub App or narrowly scoped tokens where possible, and remember that a job's permission allowlist is a guardrail, not a security boundary.

Every official release embeds the credential proxy. Source builds made without `scripts/build-proxy.sh` fall back to placing tokens inside the sandbox locally (with a warning) and refuse to start in hosted mode unless `SPOV_TOKENS_IN_SANDBOX=1`. See [development.md](development.md#building-from-source).

## Network access

Sandboxes have open internet access by default unless `sandbox.egress` restricts it:

| Preset | Allowed outbound traffic |
|---|---|
| `open` (default) | Anywhere (for both sessions and jobs) |
| `install` | Everything in `agent`, plus package registries and toolchain downloads |
| `agent` | GitHub and the session's forges; Anthropic, OpenAI, Gemini, OpenRouter, and OpenCode APIs; OpenCode web search (`mcp.exa.ai`) |

- `install` and `agent` allow TLS (HTTPS) on port 443 only — plain HTTP registries, `git://`, SSH and a forge on another port fail.
- Add extra hosts to `install` or `agent` via `sandbox.egress_extra_domains` (not valid with `open`) — for example, for other model providers like Groq, xAI, DeepSeek, or Mistral. `*.example.com` covers subdomains at any depth but not `example.com` itself; a wildcard over a whole top-level domain (`*.com`) is refused, and an internationalised name must be written in punycode (`xn--…`).
- Under `install` and `agent`, a host the policy does not allow does not resolve inside the sandbox, so a blocked request fails as an unknown host.
- Routed credential hosts are allowed automatically, and sessions with `sandbox.plugins` automatically get `registry.npmjs.org` under `agent`.

## Sandbox templates

A **sandbox template** is a saved, named bundle of sandbox settings stored on the server. Templates let browser launches use non-default settings and help keep project-specific credentials isolated from other sessions.

A template can define any combination of:

| Setting | Behavior |
|---|---|
| Egress | Preset plus extra domains (for `install` or `agent`) |
| Routed credentials | Exact list of credentials to attach (or none) — the only way besides `--credentials` to attach `asked` credentials |
| Variables | Environment variables, merged under launch-time `--env` flags |
| Add-ons & `apt` | Image add-ons and packages, replacing server defaults |
| Git access | `repos` or `all` as a preference (falls back to `repos` with a note if `all` is not permitted) |
| OpenCode plugins | [Plugins](plugins.md) for interactive sessions, replacing `sandbox.plugins` (ignored for jobs) |

Unset fields keep their normal defaults. Templates never store secrets, repositories, or models, and they are personal to your account (though they can reference organization routed credentials).

Manage templates in the dashboard under **Settings → Templates**, pick one in either launch form (defaults to None), or use the CLI:

```sh
spov templates                       # list your templates
spov templates show acme             # inspect a template
spov fly --template acme             # launch a session from it
spov jobs create "..." --template acme
spov templates remove acme           # asks first; --yes when no terminal is attached
```

- CLI flags (`--env`, `--git-access`, `--credentials`, `--no-credentials`, `--plugin`) override the template; config-file values for settings a template covers are skipped for that launch ([configuration.md](configuration.md#a-project-file-cannot-name-a-sandbox-template)).
- Set `sandbox.template` (or `sandbox.job_template`) in your user config to apply a template by default, and pass `--no-template` to bypass it.
- Sessions snapshot their resolved settings at launch, so editing or deleting a template never affects existing or resumed sessions. Launching a template that references a removed routed credential fails until you restore the credential or update the template.

## Cost

Modal bills a sandbox for its entire wall-clock lifetime, whether idle or busy. To prevent surprise bills, spov:

- **Terminates on exit:** Quitting the TUI or closing a `--desktop` window terminates the sandbox unless you pass `--keep`.
- **Auto-stops idle sessions:** Interactive sessions with no activity for `idle_timeout` (**30 minutes** default) are stopped cleanly and can be resumed (from snapshot when enabled). Messages, agent work, an attached TUI / `--web` / `--desktop` session, and an open sandbox tab in the desktop plugin all count as activity; an open web dashboard tab does not. Jobs never idle out — they end on completion, wall-clock limit, or cancellation.
- **Caps lifetimes:** Interactive `timeout` defaults to **4 hours** and caps at **12 hours**. Jobs end when delivered and enforce their own wall-clock budget.
- **Shows estimates:** Displays sandbox age in `spov ls` and estimated sandbox cost at launch and in the dashboard.

If a launch fails midway, spov automatically terminates any partially created sandbox (or tells you how to clean it up manually if termination fails).
