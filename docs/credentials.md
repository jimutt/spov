# Credentials

A session needs two kinds of credentials, plus any optional routed credentials:

- **Git platform credential** — lets the sandbox clone and push (GitHub, Forgejo, Gitea, or GitLab)
- **Model provider** — an API key like `ANTHROPIC_API_KEY`, or an OpenCode Go/Zen sign-in
- **Routed credentials** (optional) — tokens for private package registries and internal APIs

None of these secrets enter the sandbox where the agent runs. A credential proxy sidecar holds them and injects each secret only into allowed requests; the agent only sees placeholders. See [Credentials stay outside the sandbox](sandbox.md#credentials-stay-outside-the-sandbox).

## Where credentials are stored

- **Local mode:** Stored in your OS keyring when available, or unencrypted in `~/.config/spov/credentials.json` (`0600`) with a one-time warning (common on WSL).
- **Hosted mode:** Stored encrypted on the server per user (`SPOV_CREDENTIAL_KEY`) and used only for that user's sessions and jobs. Manage them in the dashboard under **Settings → Credentials**, which lists every platform and provider the server can use and says when the organisation or the server already provides one, or with the same CLI commands when pointed at the server.

```sh
spov credentials add <name>      # prompts without echo (git tokens are verified before saving)
spov credentials                 # list stored credentials
spov credentials remove <name>   # remove one; asks first, or pass --yes when no terminal is attached
```

`<name>` is a platform name from your local config, a hosted platform key (`github`, `forgejo:<host>`, `gitea:<host>`, `gitlab:<host>`), or a model provider env var like `ANTHROPIC_API_KEY`. Only a platform the server is configured with, or a provider variable spov passes to sandboxes, can be stored; anything else would never be used, so it is refused with the names that are. No command ever prints a stored secret back.

Hosted deployments can also configure a shared organization credential for a platform. By default, launches use your personal credential first and fall back to the organization's (set `prefer: shared` on the platform in CLI config to flip that order). See [GitHub access](github-access.md).

## GitHub

Configure the platform in `~/.config/spov/config.yaml` (`base_url` defaults to `https://github.com`; set it for GitHub Enterprise):

```yaml
platforms:
  - name: github
    kind: github
    account: your-username     # or the org where your GitHub App is installed
```

Choose one of three ways to authenticate (local servers accept `gh` login or a GitHub App; hosted servers accept personal access tokens and a shared organization GitHub App):

### Reuse your `gh` login (local)

`spov init` sets this up for you automatically. To link it manually (after `gh auth login`):

```sh
spov credentials add github --from-gh
```

spov does not copy your token — it simply calls `gh auth token` at each launch, so `gh auth logout` takes effect immediately. The credential proxy still restricts what sandboxes can do with the token. Hosted servers do not accept `--from-gh`.

### GitHub App (recommended)

With a GitHub App, spov holds the private key and mints each session a short-lived installation token scoped strictly to that session's repositories.

Create the App under **GitHub Settings → Developer settings → GitHub Apps → New GitHub App**:
- **Repository permissions:** `Contents` (read & write), `Metadata` (read-only), plus `Pull requests` and `Issues` (read & write) if the agent should open PRs or work with issues.
- Uncheck **Webhook → Active**.
- Generate a private key and install the App on the repositories sandboxes should reach.

**Local server** (pass the private key path):

```sh
spov credentials add github --app-id YOUR_CLIENT_ID \
  --key-file ~/Downloads/your-app.private-key.pem \
  --installation-id 12345678     # optional; auto-discovered if omitted
```

**Hosted server:** An admin configures one organization App under **Settings → GitHub App** (verified before saving) or sets `SPOV_GITHUB_APP_ID` and `SPOV_GITHUB_APP_PRIVATE_KEY` in the server environment (env vars win). Individual users can still store personal tokens below. See [GitHub access](github-access.md).

Installation tokens expire after 1 hour. While a session is actively used, the server automatically mints a fresh token and pushes it to the proxy so git and `gh` keep working. Idle sessions are not renewed (to avoid resetting idle timeouts) and renew within a minute once activity resumes.

### Personal access token (hosted)

On a hosted server, `spov credentials add github` (or **Settings → Credentials**) stores a personal access token used as-is.

- Because fine-grained PATs can read all public repositories, the CLI repository picker marks public repos as possibly read-only (pushing only works on repos granted to the token); the web dashboard's picker does not show that note.
- Before launching a sandbox with any stored token, spov checks that the token can see every selected repository and fails early if not.

## Forgejo, Gitea, and GitLab

Add the platform to `~/.config/spov/config.yaml`:

```yaml
platforms:
  - name: codefloe
    kind: forgejo              # github | forgejo | gitea | gitlab
    base_url: https://codefloe.com
    account: your-username
```

Then store your token:

```sh
spov credentials add codefloe
```

For Forgejo, create a token under **Settings → Applications → Generate New Token** scoped to **Specific repositories** with `repository` (read/write) and `issue` (read/write, needed by `tea` to read labels when opening PRs). spov uses Forgejo, Gitea, and GitLab tokens as-is without narrowing them. See [Forges](forges.md) for required scopes and proxy rules on each platform.

## Model providers

### API keys

spov forwards recognized provider keys (`ANTHROPIC_API_KEY`, `OPENROUTER_API_KEY`, `OPENAI_API_KEY`, `GEMINI_API_KEY`, etc.) to the session's credential proxy, which injects them only into requests to each provider's API.

Locally, exported environment variables work automatically — or store keys so you don't need to export them in every shell:

```sh
spov credentials add ANTHROPIC_API_KEY
```

Exported keys override stored ones. A local server reads its keys at startup, so keys added while it is running take effect after it restarts (it exits automatically a minute after your last session has stopped, or you can stop the `spov serve --local` process). Hosted servers read your stored keys on every launch.

### OpenCode Go and Zen

Sign in to your OpenCode Console account with `spov login opencode` (or **Connect OpenCode** under **Settings → Credentials**). The server stores and refreshes the grant through the credential proxy so the sandbox never holds it.

- Use `opencode-go/<model>` for Go or `opencode/<model>` for Zen.
- This login is separate from your local OpenCode CLI sign-in.
- A console API key (`spov credentials add OPENCODE_API_KEY`) works too.
- Check status with `spov credentials` and disconnect with `spov logout opencode`.

Model selection follows `--model` → your account default (set in **Settings → Defaults** on a hosted server) → OpenCode's default. You can switch models anytime from the TUI, desktop app, or session page.

## Private registries and other services

A **routed credential** pairs a secret (for a private npm registry, Maven repo, internal API, etc.) with the exact hosts and optional path prefixes where it may be used. The proxy sidecar injects it only on matching requests; inside the sandbox, `SPOV_CREDENTIAL_<NAME>` holds a placeholder. Routed credentials require the credential proxy and are refused on servers running without it.

```sh
# Bearer token for one host
spov credentials add acme-api --host api.acme.com --bearer

# Basic auth or custom header restricted to a path prefix
spov credentials add acme-files --host files.acme.com --path /team/ --basic deploy
spov credentials add acme-search --host search.acme.com --header X-Api-Key
```

You can also manage routed credentials in the web dashboard under **Settings → Routed credentials** (admins can add organization-wide ones there or via `--org` in the CLI).

Secrets are prompted without echo (or read via `--secret-file`) and stored without verification. `--host` is repeatable and requires exact hostnames — routes can never match a forge or model provider host.

### Registry presets

Presets auto-configure the route and write the package manager's config file inside the sandbox using the placeholder:

| Preset | Options | File written in sandbox |
|---|---|---|
| `npm` | `--url`, `--scope @acme` (optional) | `~/.npmrc` (used by npm, pnpm, Bun) |
| `maven` | `--url`, `--id` (repo ID in `pom.xml`), `--user` | `~/.m2/settings.xml` |
| `nuget` | `--url` (feed `index.json`), `--user` | `~/.nuget/NuGet/NuGet.Config` |
| `pypi` | `--url` (index `/simple/` URL), `--user` | `pip.conf` and `uv.toml` (extra index) |

```sh
spov credentials add acme-npm --preset npm --url https://npm.acme.com/ --scope @acme
```

### Controlling which sessions get them

- By default, every session and job receives all your routed credentials (plus any organization-wide ones on a hosted server).
- Pass `--attach asked` when storing a credential so it is only attached when explicitly requested.
- Override per launch with `--credentials a,b` (exact list, including `asked` credentials) or `--no-credentials` on `spov fly` and `spov jobs create`.
- In config, `sandbox.credentials` (for sessions) and `sandbox.job_credentials` (for jobs) restrict the list or set `[none]`. A project `.spov.yaml` can only remove credentials, never add them ([configuration.md](configuration.md#a-project-file-can-only-take-routed-credentials-away)).
- `sandbox.needs` declares hosts a project expects, warning at launch if no routed credential covers one.

For non-secret values (like registry URLs or feature flags), use `sandbox.env` instead ([Environment variables](sandbox.md#environment-variables)).
