# spov documentation

spov runs [OpenCode](https://opencode.ai) agents in on-demand [Modal](https://modal.com) sandboxes — both interactive sessions and autonomous jobs. New to spov? Start with the [README](../README.md) for installation, `spov init`, and your first session.

## Using spov

| Guide | What it covers |
|---|---|
| [Interactive sessions](sessions.md) | `spov init`, `spov fly`, the OpenCode desktop app and plugin, attaching, syncing with a checkout, resuming, completion, and `--json` |
| [Autonomous jobs](jobs.md) | Goals, checks, PR / report / sync jobs, steering, schedules, and how verdicts work |
| [Credentials](credentials.md) | GitHub, Forgejo, Gitea, and GitLab tokens, model keys, OpenCode login, and routed credentials |
| [The sandbox](sandbox.md) | Installed toolchain, add-ons, env vars, credential proxy, network presets, templates, and cost |
| [OpenCode plugins](plugins.md) | Installing OpenCode 2 plugins with `sandbox.plugins` or a repo's `opencode.json` |
| [Configuration reference](configuration.md) | Every config key across user files, `.spov.yaml`, and `SPOV_*` environment variables |

## Running a server

| Guide | What it covers |
|---|---|
| [The server and the dashboard](server.md) | Local vs. hosted servers, the web dashboard, allowlist, service accounts, and rate limits |
| [Deploying spov](../deploy/README.md) | Compose, Kamal, Kubernetes, Postgres, GitHub OAuth, and operations |
| [Running a shared server safely](security.md) | Security boundaries, shared model keys, cost exposure, and pre-launch checklist |
| [GitHub access on a hosted spov](github-access.md) | Personal vs. organization credentials, GitHub App setup, and git access scopes |
| [Metrics](metrics.md) | Prometheus and OTLP control-plane metrics and the Grafana dashboard |

## Reference

| Page | What it covers |
|---|---|
| [Forges](forges.md) | Token scopes, proxy rules, package registries, and tested matrix for GitHub, Forgejo, Gitea, and GitLab |
| [Local session history](local-history.md) | On-disk journal layout, reading transcripts with `jq`, retention, and repair |
| [HTTP API](api/openapi.yaml) | OpenAPI specification shared by the CLI and web dashboard |

## Contributing

| Page | What it covers |
|---|---|
| [Developing spov](development.md) | Building from source, checks, integration tests, and Decision-Linked Development (DLD) |
| [Releasing spov](releasing.md) | Tagging, release checks, Sigstore verification, and Homebrew tap updates |
| [`AGENTS.md`](../AGENTS.md) | Codebase map, package boundaries, and guard tests |
| [`decisions/INDEX.md`](../decisions/INDEX.md) | Decision records explaining why things are built the way they are |
