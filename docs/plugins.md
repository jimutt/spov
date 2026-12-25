# OpenCode plugins

spov runs OpenCode 2, so OpenCode 2 plugins work in a sandbox just as they do locally: OpenCode installs them from npm and loads them when the first conversation starts.

> Looking for spov's own plugin for the OpenCode desktop app? See [spov inside your own OpenCode app](sessions.md#spov-inside-your-own-opencode-app).

> **OpenCode 2 only.** Plugins written for OpenCode 1 use a different API and do not run until ported. Check a plugin's README or dependencies: OpenCode 2 plugins depend on `@opencode/plugin` (OpenCode 1 used `@opencode-ai/plugin`), and OpenCode 2's config key is `plugins` (plural).

## Adding plugins

### 1. In config, CLI, or templates (`sandbox.plugins`)

List npm package specs in `~/.config/spov/config.yaml` or `.spov.yaml` to attach plugins to every interactive session, regardless of which or how many repos you launch:

```yaml
sandbox:
  plugins:
    - envsitter-guard@0.1.1
    - opencode-rules@2.0.0
```

- **CLI override:** `--plugin <spec>` on `spov fly` replaces `sandbox.plugins` for that launch (repeatable).
- **Sandbox templates:** Set **OpenCode plugins** under **Settings → Templates** (or `plugins` via API) — this is how browser launches attach plugins.
- **Allowed specs:** Package names (`name` or `@scope/name`) with an optional `@version`, tag (`@latest`), or semver range (`@^2.0.0`), up to **16** plugins. URLs, git repos, and local paths are rejected so plugins only come from npm.
- spov writes the list to `~/.config/opencode/opencode.json` in the sandbox and displays active plugins under **Workspace** on the session page.

Pin exact versions (`name@1.2.3`) if you want reproducible sandboxes — bare names and tags install the latest version at startup.

### 2. From a repository's own `opencode.json`

When an interactive session launches with a **single repository** on a server running the credential proxy, OpenCode starts inside that repo's directory and automatically loads its `opencode.json` and `.opencode/` directory (local plugins, rules, commands, agents).

- Everything in the repo's `opencode.json` applies — including `permission` rules, `model`, MCP servers, and agents. To prevent loading an untrusted repo's config, set `landing: .` to start in `/workspace` instead.
- Multi-repo sessions start in `/workspace`, so individual repo `opencode.json` files are not loaded unless you set `landing: <dir>`. `sandbox.plugins` loads either way.
- When both `sandbox.plugins` and a repo's `opencode.json` define plugins, OpenCode merges them.

## What plugins need from the sandbox

- **npm access:** Included under `open` (default) and `install` egress. Under `agent`, spov automatically allows `registry.npmjs.org` when `sandbox.plugins` is set. For plugins defined only in a repo's `opencode.json`, add `registry.npmjs.org` to `sandbox.egress_extra_domains` yourself under `agent` (spov cannot see repo configs before cloning).
- **External APIs:** If a plugin calls another host (telemetry, model downloads, external services), add it to `sandbox.egress_extra_domains` under `install` or `agent`.
- **Secrets:** Never put plugin API keys in `sandbox.env` (they are stored in plain text). Store them as [routed credentials](credentials.md#private-registries-and-other-services) for the plugin's host and header; the proxy replaces whatever placeholder the plugin sends.
- **Startup time:** Plugins install on the first conversation, adding a few seconds (or more for large native dependencies). Snapshot resumes preserve installed plugins; transcript resumes reinstall them.

## How plugins appear in the transcript

Synthetic messages injected by OpenCode or a plugin (such as rules or recalled memories) appear folded in the session transcript as **Added by OpenCode or a plugin**, never attributed to you, the agent, or spov. Plugin tool calls render just like built-in tool calls.

## Current limitations

- **Jobs:** `spov jobs create` ignores `sandbox.plugins` (and template plugins) because a job's permission allowlist blocks unknown plugin tools. A job landed inside a repo (`sync` jobs or `--landing <repo>`) still loads that repo's own `opencode.json`.
- **TUI extensions:** Because `spov attach` runs your local `opencode` binary, any TUI-side plugin UI must be installed locally rather than in the sandbox.
- **Server-wide defaults:** Hosted servers don't apply a global plugin list to every user — use a sandbox template instead.

## Tested plugins

Verified in real spov sandboxes on OpenCode 2.3.0:

| Plugin | Purpose | Result |
|---|---|---|
| `envsitter-guard` | Blocks reading `.env` files, adds safe `envsitter_*` tools | All 15 tools worked; `read` and shell `cat` on `.env` were blocked |
| `opencode-rules` | Injects Markdown rules from `.opencode/rules/` | Repo rules were injected and followed |
| `opencode-mem` | Persistent memory with a local vector store | Installed (1.3 GB with native deps), downloaded its embedding model through the proxy, persisted memories across resume |
