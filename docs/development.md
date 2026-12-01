# Developing spov

## Building from source

Most users should install a prebuilt release (see the [README](../README.md#get-started)). Building from source requires **Go 1.27+** and **Bun** (for the web dashboard):

```sh
scripts/install-bun.sh       # if bun is not installed
scripts/build-web.sh         # builds the web dashboard into internal/webui/dist
scripts/build-proxy.sh       # builds the credential proxy binary into internal/proxybin
go build -o ~/.local/bin/spov ./cmd/spov
```

Re-run both build scripts whenever you rebuild:
- Without `build-web.sh`, `go build` embeds a placeholder page and `spov serve` logs a warning at startup.
- Without `build-proxy.sh`, the binary has no credential proxy: local servers place tokens inside the sandbox (with a warning) and hosted servers refuse to start ([The sandbox](sandbox.md#credentials-stay-outside-the-sandbox)).
- Run `spov version --embedded` to check which components a binary includes.

Building from source does not install OpenCode. Install the pinned client via `install.sh --with-opencode` or OpenCode's installer (`curl -fsSL https://opencode.ai/v2/install | bash`); see [The OpenCode client](sessions.md#the-opencode-client).

## Checks and local dev

```sh
./scripts/check.sh                     # full commit gate: Go, web, lint, tests, coverage
git config core.hooksPath .githooks    # run check.sh automatically before every push

cd web && bun run dev                  # Vite dev server against a running spov serve
```

`scripts/check.sh` mirrors CI: `gofmt`, `go vet`, the comment-block limit, integration typecheck, OpenAPI/TypeScript client drift gate, web checks (`astro check`, Vitest, `bun run build`), `golangci-lint`, `go test -race`, and the coverage floor.

## Integration tests

Integration tests live behind the `integration` build tag. Modal tests create real, billable sandboxes and clean them up automatically:

```sh
go test -tags integration ./internal/sandbox/ -run Integration -v
```

See [`AGENTS.md`](../AGENTS.md) for Postgres integration tests, OpenCode contract probes, and package boundaries. See [Releasing spov](releasing.md) for the release workflow.

## Decision-Linked Development (DLD)

spov uses Decision-Linked Development: every meaningful design decision lives in a short record, and the code that implements it points back with `@decision(DL-NNN)`. Records hold the *why* (context, rationale, measurements, consequences), keeping code comments focused on *what* the code does.

**Where files live:**
- `decisions/records/<namespace>/DL-NNN.md` — individual Markdown records with YAML frontmatter across namespaces `cli`, `sandbox`, `opencode`, `git`, `server`, `jobs`, and `web` ([`dld.config.yaml`](../dld.config.yaml)).
- [`decisions/INDEX.md`](../decisions/INDEX.md) — generated index of all decisions.
- [`decisions/PRACTICES.md`](../decisions/PRACTICES.md) — testing, style, and architecture conventions.
- `@decision(DL-NNN)` — inline comment annotations linking functions, types, or constants to their governing record.

**Workflow rules:**
- Read the referenced record before modifying annotated code.
- Never contradict an accepted record silently — create a new record that **amends** or **supersedes** it. Records already on `main` keep their prose immutable (`decision_edits: block`); draft records not yet on `main` can be edited freely.
- Records start as `proposed` and move to `accepted` when their code lands.
- `scripts/comment-blocks.py` (run by `check.sh`) fails on comment blocks over 20 lines — long rationale belongs in a decision record.

**Tooling:** The DLD skills under `.claude/skills/` expose `/dld-lookup`, `/dld-decide`, `/dld-plan`, `/dld-implement`, `/dld-adjust`, `/dld-audit`, and `/dld-status`. You can also invoke the underlying CLI directly with Node.js 22+:

```sh
node .claude/skills/dld-common/scripts/dld.mjs next-id
node .claude/skills/dld-common/scripts/dld.mjs verify-annotations DL-175
node .claude/skills/dld-common/scripts/dld.mjs regenerate-index
```

*Historical note:* Decisions up through `DL-069` were consolidated when spov moved from an earlier repository, so they share a midnight timestamp (`2026-11-04T00:00:00Z`) and often bundle earlier amendments. From `DL-070` onward, each record captures a single timestamped decision.
