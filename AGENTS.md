# spov

Go CLI and control plane (`spov serve`) that launches OpenCode 2 sessions in on-demand Modal sandboxes. The CLI and web app are both HTTP clients of `spov serve` (DL-001, DL-002).

**How to navigate this repo:** This file is a map, not a specification. Design rationale, measurements, and detailed rules live in `decisions/records/<namespace>/DL-NNN.md` — look them up with `/dld-lookup DL-NNN`, browse `decisions/INDEX.md`, or read `decisions/OVERVIEW.md` for narrative architecture. User/operator docs live in `docs/`. UI copy rules and domain terms live in `docs/style-guide.md` and `VOCABULARY.md`. **Do not add per-decision prose paragraphs here**; add or update an index row and put the detail in the decision record.

## Layout & package walls

<!-- @decision(DL-001) -->

| Path | Role |
|---|---|
| `cmd/spov`, `cmd/spov-proxy` | Thin entrypoints; logic lives in `internal/`. |
| `internal/cli` | Cobra tree and TUI. Talks to the server over HTTP; never calls `session.Launcher` (DL-002). |
| `internal/server` | HTTP API (huma), middleware, `spov serve`, recorder, reconciler, `*Service` job HTTP surface. |
| `internal/jobs` | Job `*Supervisor`: run loop, state machine, three gates (DL-050), River worker, sweeps. Reaches `server` only via function seams (DL-046). |
| `internal/prep` | Control plane's only outbound model call (job prep pass, DL-047) and provider catalogue. |
| `internal/store` | `Store` interface: indexed/journaled memory (local) and Postgres (hosted) (DL-003, DL-071, DL-091). |
| `internal/auth`, `credentials`, `redact` | Principals, authenticators, secret storage, shared credential redaction. |
| `internal/session`, `sandbox`, `opencode`, `git`, `proxy` | Launch core, Modal provider, OpenCode config/entrypoint/plugin, git/forge adapters, client proxy. |
| `internal/credproxy`, `proxybin`, `routedcred` | Credential-proxy sidecar, embedded proxy binary, routed-credential presets/storage (DL-034, DL-072). |
| `internal/toolchain`, `addonindex`, `modelcat`, `console` | Image toolchain/add-ons, version index, models.dev catalogue + variant snapshot, OpenCode Console OAuth. |
| `internal/config`, `statefile`, `safego`, `version` | Layered config (DL-026), local state files, panic-catching goroutines (DL-135), build identity. |
| `internal/telemetry` | OpenTelemetry/Prometheus metrics through nil-safe `*telemetry.Metrics` (DL-011). |
| `internal/selfupdate`, `desktopplugin` | Sigstore-verified `spov update` (DL-199), embedded OpenCode desktop app plugin (DL-281). |
| `internal/webui`, `web/` | Embedded built dashboard and its Astro + Svelte 5 + Tailwind source (Bun, DL-055). |
| `docs/api/openapi.yaml`, `web/src/lib/api/types.ts` | Generated API contract and TS client — never hand-edit; run `scripts/gen-api-client.sh` (DL-005). |
| `decisions/` | DLD records, `INDEX.md`, `OVERVIEW.md`, `PRACTICES.md`. |

**Package walls** (enforced by depguard in `.golangci.yml`): Modal SDK only in `internal/sandbox`; `openai-go` only in `internal/prep`; `sigstore-go`/`go-tuf` only in `internal/selfupdate`; OTel/Prometheus only in `internal/telemetry`; no `net/http` or huma in `internal/jobs`; cobra/Charm only in `internal/cli`; `internal/opencode/contract` is test-only.

## Toolchain, builds & checks

<!-- @decision(DL-055) @decision(DL-005) -->

- **Pins:** Go `1.27.3` (`go.mod`, CI, release, `deploy/Dockerfile` must match — DL-197); Bun `1.5.0` (`web/package.json`, `.github/workflows/ci.yml`, `scripts/install-bun.sh`, `deploy/Dockerfile`); TypeScript `5.9.3` exact (do not upgrade — TS 6/7 break `astro check` and `openapi-typescript`).
- **Full local build:** Plain `go build` embeds a placeholder web page and no credential proxy (hosted refuses to start without it unless `SPOV_TOKENS_IN_SANDBOX=1`). Build with:
  ```sh
  scripts/build-web.sh && scripts/build-proxy.sh && go build ./cmd/spov
  ```
- **Commit gate:** `./scripts/check.sh` mirrors CI: `gofmt`, `go vet`, `scripts/comment-blocks.py` (fails on comment blocks >20 lines; `comment-block: allow` overrides), integration typecheck (`go test -tags integration -run '^$' ./...`), API client drift, web (`astro check`, `bun run test`, `bun run build` — `astro check` does not compile Svelte templates), `golangci-lint` (`v2.16.0`), `go test -race`, and coverage floor (`87%`, Linux only; root reads ~0.4% lower). Use `SKIP_WEB=1` / `SKIP_LINT=1` while iterating on Go-only changes.
- **API client generation:** After changing Go types under `internal/server`, run `scripts/gen-api-client.sh` (needs Bun). Keep `info.version` at `server.APIVersion` (`v1`). Edit `web/src/lib/api/client.ts` and `sse.ts`, never `types.ts` or `openapi.yaml`.
- **Web dev & mounted tests:** Run `bun run dev` in `web/` against `spov serve` (Vite proxy must rewrite `Host` and `Origin` or `BrowserGuard` answers 403). Keep logic in `web/src/lib/*.ts`. In mounted Svelte tests: stub `fetch` in `vi.hoisted`; stub `Element.prototype.scrollTo` (jsdom lacks it and throws inside `rAF`); dispatch `submit` on the form to test disabled-button guards.
- **Integration tests (`-tags integration`):**
  - Modal (`go test -tags integration ./internal/sandbox/ -run Integration -v`): billable; always clean up in `t.Cleanup` with `context.WithoutCancel`.
  - Postgres: migrate first (`SPOV_DATABASE_URL=$SPOV_TEST_DATABASE_URL go run ./cmd/spov serve migrate up`), then `go test -tags integration ./internal/server/ ./internal/jobs/ ./internal/store/postgres/`. (`-run River` lives in `internal/jobs`.)
- **Test speed:** Don't shorten production constants — add a seam (`Deps.StorePoll`, `Supervisor.MaxVerdictEvents`). In CLI tests, set `Env.Spawn` or `Env.Client` so `Env.spawn` doesn't exec the test binary.
- **Scripts on Windows mounts:** Run `git update-index --chmod=+x scripts/x.sh` for new scripts.

## Import paths that are easy to get wrong

| Library | Correct import | Wrong, but widely published |
|---|---|---|
| Modal SDK | `github.com/modal-labs/modal-client/go` | `github.com/modal-labs/libmodal/modal-go` |
| Charm TUI | `charm.land/bubbletea/v2`, `charm.land/lipgloss/v2` | `github.com/charmbracelet/*` |
| koanf | `github.com/knadh/koanf/v2`, `…/providers/env/v2` | v1 paths without `/v2` |
| Charm colour/ANSI | `github.com/charmbracelet/colorprofile`, `github.com/charmbracelet/x/ansi` | `charm.land/colorprofile`, `charm.land/x/ansi` |

## Cross-cutting invariants

- **Tenant isolation & auth (DL-006):** Every new API operation must be added to `internal/server/tenantisolation_test.go` (`TestEveryOperationIsInTheTenantIsolationSweep`); every raw mux route outside OpenAPI to `unauthenticated` in `authsweep_test.go`; every unscoped store query to `unscopedQueries` in `boundaries_test.go`. Ownership errors are always 404, never 403.
- **No billing read paths (DL-018):** <!-- @decision(DL-018) --> Any HTTP request or exec to a sandbox resets Modal's idle clock. Ordinary read paths must answer from the store (`TestNoReadPathTouchesTheSandbox`); `sandboxio.go` and `frames.go` belong to the recorder alone (exceptions: job-end collection, per-act steering/skills, conversation-opening model check).
- **Hardening (DL-135):** Every sandbox exec needs a caller deadline (`sandbox.Fake` refuses none). Every server goroutine/loop runs under `safego.Do`/`safego.Loop`. Unexpected store errors return a fixed 500 (`toHumaError`; add deliberate errors to `storeSentinels`). Hosted `SPOV_SERVER_TOKEN` must be ≥32 chars.
- **Git & terminal safety (DL-136):** All git subprocesses go through `git.Command` (`TestEveryGitCommandIsBuiltByCommand`). Agent/sandbox text prints through `Printable`/`printableLine` or `encodeJSON`. Every `spov <command>` string literal in Go or `web/` must exist (`TestEveryNamedCommandExists`).
- **Config trust boundary (DL-026):** A project `.spov.yaml` may never set `server.url`, `platforms`, `updates`, `sandbox.template`, or `sandbox.job_template`, and `spov serve` reads no project file.
- **Metrics (DL-011):** New metrics need a row in `docs/metrics.md` (`TestEveryMetricIsDocumented`); shared-state gauges come only from `Service.RunMetricsSnapshot`.

## Subsystem index

Look up the listed `DL-NNN` records with `/dld-lookup` before modifying an area.

### CLI & Desktop

| Area | Key files | Non-obvious invariant | Decisions |
|---|---|---|---|
| Command surface, `--json`, paging, completion | `internal/cli/root.go`, `listpage.go`, `completion.go`, `completeflags.go`, `repos.go`, `timefmt.go` | `stop`/`interrupt`/`cancel` have distinct meanings; `--json` prints only the API view on stdout; completions use `Env.existingClient` and never start/stop a server; every top-level command is in `commandGroups`. | DL-012, DL-023, DL-025, DL-249–258, DL-289 |
| Local server, signals & closing block | `cmd/spov`, `internal/cli/closing.go`, `attachwait.go` | Never stop a local server started by a newer spov; Ctrl-C before handover terminates the sandbox; all session exits flow through `Env.finishSession`. | DL-238–248 |
| Sync & hostile sync-back | `internal/cli/sync.go`, `internal/git/syncguard.go`, `internal/session/syncscript.go` | Plain `fly` in a checkout auto-syncs or refuses; `git.ApplySync` treats sandbox export as hostile (never overwrites untracked/ignored/hooks/git-config, fast-forward only, falls back to `spov/<name>`); streamed tar over `POST …/sync-archive` with no recovering middleware. | DL-027, DL-095, DL-126, DL-136, DL-175–178, DL-237 |
| First-time setup (`spov init`) | `internal/cli/init.go`, `initfix.go`, `initstyle.go` | Uses `Env.ServerConfig` (ignores project file); `check` is read-only; fixes run only interactively after yes. | DL-123–125, DL-152, DL-258 |
| Self-update & update check | `internal/cli/update.go`, `updatecheck.go`, `internal/selfupdate/` | Verifies Sigstore bundle at exact tag before downloading; hands off via `update --finish --from`; update check runs at most once/day in `fly` and `version` only. | DL-198–201 |
| Desktop app (`--desktop`) | `internal/cli/desktop.go`, `internal/opencode/` | **Never** give the app a local address (`localhost`/`127.0.0.1`/`::1`) — use `remoteAddress` (DL-277); isolated profiles under `$XDG_DATA_HOME/spov/desktop`; identified by `--version`. | DL-268–271, DL-277, DL-279, DL-280, DL-286 |
| Desktop plugin | `internal/desktopplugin/spov/{app,init,words}.js`, `internal/cli/desktopplugin.go`, `serve_session.go` | Thin window onto CLI only (permissions: `process`, `servers`); sandbox `ready` only while a tab shows it via `attach --serve`; tested by `testdata/run.js` (`TestThePluginRuns`); last repository list saved in the app's `Store`. | DL-281–285, DL-287, DL-290, DL-296 |
| Carrying a conversation | `internal/server/carry.go`, `internal/desktopplugin/spov/app.js` | Base64+gzip of OpenCode exports; imported before session runs then stored; plugin streams page-by-page to stdin (engine limit ~32 MiB). | DL-291–293 |

### Server, Auth & State

| Area | Key files | Non-obvious invariant | Decisions |
|---|---|---|---|
| Sessions, cookies & allowlist | `internal/auth/`, `internal/server/allowlist.go`, `offboard.go` | Browser session store hashes tokens (delete iterated sessions by key, not `Sessions.Destroy`, DL-127); GitHub entries key on numeric `github_id`; `Offboard` runs every cleanup step and retries on repeat DELETE. | DL-006, DL-007, DL-127, DL-128, DL-132 |
| Service accounts | `internal/server/serviceaccounts.go`, `internal/auth/` | `Kind=service`, never admin, never signs in; tokens shown once with `no-store`; removing an issuing admin does not revoke CI tokens; create/delete share `lockOwnerQuotas`. | DL-140, DL-141 |
| Request limits & timeouts | `internal/server/limits.go` | Per-replica in-memory limits; keep `http.Server` Read/WriteTimeout unset (per-request deadlines instead); `BrowserGuard` runs before sign-in limits; clients honour `Retry-After`. | DL-133, DL-204 |
| Store, memory indexes & local journal | `internal/store/`, `journal.go`, `postgres/` | Memory store maintains event/message indexes with undo journaling (DL-071) and emits every committed write to the local journal (DL-091). | DL-003, DL-071, DL-091–093 |
| Recorder, frames & bounds | `internal/server/sandboxio.go`, `frames.go`, `injected.go` | Primary conversation is `store.Primary` (oldest root); `source=="spov"` identifies spov events; attachment bytes are stripped to digests on read; history capped by `history.max_session_mib`; readers use `RecentMessages`, never `ListMessages` (except transcript import). | DL-017, DL-018, DL-030, DL-058, DL-069, DL-110, DL-130, DL-131, DL-145, DL-148, DL-149, DL-180, DL-205, DL-206 |
| Idle stop & CLI heartbeat | `internal/server/reconcile*`, `internal/cli/` | Reconciler stops idle interactive sessions (never jobs) using `lastAct`; attached CLI posts `/heartbeat` every quarter of idle timeout. | DL-214–217 |
| Steering, asks, skills, images & `/compact` | `internal/server/steer.go`, `interrupt.go`, `asks.go`, `skills.go`, `images.go`, `compact.go`, `cancelmessage.go` | Only `steer.go` calls the prompt route; Interrupt sends `resume=true`; asks are read from stored events (never `GET /permission`); `SteerRequest.images` typed by bytes (max 4 / 10 MiB / 20 MiB); `/compact` uses its own route and never hands a job over. | DL-019, DL-020, DL-052–054, DL-204, DL-209–212, DL-260–262, DL-264, DL-267 |
| Resuming & snapshots | `internal/server/resume.go`, `snapshots.go`, `transcriptimport.go` | Each sandbox is a `store.Run`; exit snapshots only with proxy + persistent store; transcript resume maps durable sequences via `seq_base`/`seq_after` (change import & recorder together). | DL-084–090, DL-098, DL-203, DL-227 |
| Models & reasoning modes | `internal/modelcat/`, `internal/prep/catalogue.go`, `internal/server/switchmodel.go` | `provider/model[#variant]` resolved request → user default → OpenCode default; variants read per-sandbox from `GET /api/model` and kept per org/pin (`model_modes_seen`, fallback `modelcat/variants.json`); opening drops unsupported modes with a note. | DL-013, DL-014, DL-159–161, DL-183, DL-185–190 |

### Sandboxes, Forges & Credentials

| Area | Key files | Non-obvious invariant | Decisions |
|---|---|---|---|
| Modal provider & egress | `internal/sandbox/outbound.go`, `modal.go` | All Modal clients go through `v2Client` (`MODAL_SANDBOX_V2=1`); egress goes through `outboundPolicy` (SNI-only, no decryption). | DL-029, DL-031, DL-259 |
| Credential proxy sidecar | `internal/credproxy/`, `internal/server/` | Forge tokens & provider keys stay in `proxy` sidecar; per-sandbox CA kept sealed in `session_proxy_cas` for one-time sidecar recreation; `proxy` tag decides renewal target (never fall back to main container); responses scrubbed of tokens. | DL-034, DL-043, DL-107, DL-135, DL-139 |
| Forges, tiers & git token renewal | `internal/git/`, `internal/server/renew.go`, `orggithub.go` | Kinds: `github`, `forgejo`, `gitea`, `gitlab` (nested namespaces split at last `/`); launch records `TierPolicy` + `Access` and later steps never switch tiers; App token renewal gated on `inUse`; repo listing cached 60 s, and up to 24 h for `?stale=true` (`repocache.go`; a local server's under a hash of its credentials); GitHub pages read 8 at a time. | DL-021, DL-041–043, DL-134, DL-179, DL-222–224, DL-294, DL-295 |
| Routed credentials & presets | `internal/routedcred/`, `internal/credproxy/routes.go`, `internal/server/routedcreds.go`, `routedresolve.go` | Main container holds placeholder only; server refuses routed launch without proxy (never fall back); project file can only narrow; server expands preset routes. | DL-072–077, DL-118 |
| Sandbox templates | `internal/server/`, `internal/store/` | Applied before `withDefaults`; resolved snapshot stored on session; validated through launch rules; project file cannot name one. | DL-118–122 |
| OpenCode Console sign-in | `internal/console/`, `internal/server/opencodeconsole.go` | Refresh **only** at launch inside `ConsoleStore.Locked` (rotation invalidates previous token); proxy injects bearer only on `openCodeAPI.Paths`. | DL-015 |
| Toolchain, add-ons & image registry | `internal/toolchain/`, `internal/addonindex/`, `internal/sandbox/image.go`, `internal/session/` | Layered builds (OpenCode last); add-ons only via `toolchain.Parse`; image existence tracked in `ImageStore` (not Modal); hosted builds limited per owner (1 concurrent, 5/24h). | DL-016, DL-032, DL-033, DL-134, DL-213 |
| OpenCode plugins & user env | `internal/opencode/` | `CheckPlugins` (npm specs only, never on jobs); `CheckUserEnv` blocks spov/git/system/refused OpenCode vars (never secrets — use routed creds). | DL-096, DL-097, DL-171–174, DL-184 |

### Jobs, Verdicts & Schedules

<!-- @decision(DL-039) @decision(DL-040) @decision(DL-045) @decision(DL-009) -->

| Area | Key files | Non-obvious invariant | Decisions |
|---|---|---|---|
| Supervisor, quotas & wall clock | `internal/jobs/`, `internal/server/` | Job session inserted in same tx (`job-<id>`); separate job quota (`JobState.Counts()`, `job:` lock); one wall-clock allowance paused while steered; `delivering` calls `EndRun` before reading. | DL-009, DL-045, DL-046, DL-049, DL-162 |
| Prep pass | `internal/prep/`, `internal/jobs/` | One call before provisioning (returns assessment + title); failures never fail the job; `--no-prep` (`SkipPrep`) skips it completely. | DL-047, DL-138, DL-150 |
| Job plugin & completion | `internal/opencode/plugin/spov-goal.js`, `internal/opencode/` | Tested under real bun/node; continues via `synthetic` (never `prompt`); waits on direct child subagents & background shells; permission hook is allowlist (`shell`, `edit`, `external_directory`) with no config `permission` key; Go/plugin constants guarded by tests. | DL-037–040, DL-048, DL-052, DL-108, DL-114, DL-143, DL-146, DL-182, DL-184 |
| Deliverables, verdicts & retention | `internal/jobs/verdict.go`, `deliverables.go`, `internal/server/` | Three gates: check (1), deliverable (2), conduct (3); `/tmp/spov-outcome.jsonl` outlives evidence bound; reports live in `/workspace/out` (never in a repo); `reports.retention` expires `job_files` (410) while keeping inventory. | DL-050, DL-051, DL-137, DL-234–236 |
| Sync jobs | `internal/server/syncjobs.go`, `internal/cli/` | Seed stored in `job_seeds` (dropped on run/terminal); finished sandbox stays held (`store.SyncHeld`, counted in job quota) until `spov jobs apply` or `release`. | DL-100–102, DL-177 |
| Scheduled jobs | `internal/server/scheduleapi.go`, `internal/cli/schedules.go`, `web/src/lib/schedule.ts` | Hosted only; ≥hourly cron/descriptor in IANA zone; unique `(ScheduleID, ScheduledFor)`; CLI shares `addJobFlags` with `jobs create`. | DL-191–196, DL-202, DL-220 |
| Combined scenarios | `internal/cli/scenario*_integration_test.go`, `scripts/scenarios/` | Uses real `serverDeps`/`wireLogin`/`wireCredentials`/`wireJobs` against Postgres; new `spov serve` wiring belongs in those helpers. | DL-022 |

### Web App (`web/`)

| Area | Key files | Non-obvious invariant | Decisions |
|---|---|---|---|
| Session page, transcript & subagents | `web/src/components/SessionDetail.svelte`, `Transcript.svelte`, `Message.svelte`, `web/src/lib/sessionlog.svelte.ts`, `readingplace.svelte.ts`, `sending.svelte.ts`, `EventRun.svelte`, `SubagentCard.svelte`, `web/src/lib/timeline.ts`, `subagent.ts`, `subagentview.ts`, `tail.ts`, `transcriptwindow.ts`, `live.ts` | The page connects parts with one concern each: regions are components, behaviour with state is a class in `lib/*.svelte.ts`, and every scroll goes through `ReadingPlace`; no job detail route (sidebar shows job); subagent view is `?id=<ref>&agent=<id>`; `$state.raw` for `activity`/`conversations`; 200-block window; smooth scroll only (DL-167); from `lg` a session bar and a details panel that folds (`details.svelte.ts`), one column width whatever is open; `Plumbing` is a drop-list, never keep-list; partition by conversation before speaker rules. | DL-057, DL-058, DL-070, DL-111–113, DL-144, DL-151, DL-154, DL-158, DL-163, DL-166–168, DL-180, DL-181, DL-265, DL-298, DL-299, DL-301, DL-315 |
| Who waits for the reader | `internal/server/attention.go`, `web/src/lib/attention.ts`, `WaitingList.svelte`, `Waiting.svelte`, `OtherSessions.svelte`, `web/src/lib/sessionspanel.svelte.ts` | `attention` on a listing row comes from the stored turn and ask frames, by the page's own rules (`asks.ts`), for the owner only; its names are written three times (index, query, `store.AttentionNames`); an ask is listed whole or not at all; waiting rows never change places and a press within 400 ms of a change is dropped; a session page holds the list stream only in a visible tab. | DL-305–308, DL-316 |
| Motion | `web/src/lib/motion.ts`, `web/src/styles/global.css`, `StateMark.svelte`, `ConfirmAct.svelte` | Four lengths and one curve, written in both files; transitions are built with `moving`, which gives none under reduced motion and in jsdom; nothing loops but the signs that an agent works; what is already drawn never animates; a sent message flies by a transform alone, so the page's height never changes. | DL-309–311, DL-317, DL-318 |
| Coming back & starting | `web/src/lib/turns.ts`, `leftoff.ts`, `startbox.ts`, `Outline.svelte`, `CatchUp.svelte`, `StartBox.svelte` | The outline and "Since you left" are counted from the log the page holds, never by a model; the reader's place is `localStorage`, compared by the event's own time; a session started from the box has its first message in the tab's storage under one id until the sandbox has it; model list loads lazily on picker interaction; Enter never starts. | DL-312–314, DL-319 |
| Moving between pages | `web/src/lib/kept.ts`, `warm.ts`, `wayback.ts`, `web/src/entries/`, `web/astro.config.mjs`, `web/src/layouts/Base.astro` | `/` and `/session/` mount from their own render-blocking module, not an island (the build fails without it); the tab keeps list and sessions in `sessionStorage`, dropped on any 401 and by `/#signed-out` (twin in `login.go`); a prerendered page opens no stream and never starts a sign-in; speculation rules are an allowlist. | DL-302–304 |
| Composer, steering, attachments & `/` | `web/src/components/Composer.svelte`, `AttachMenu.svelte`, `ModelSwitch.svelte`, `web/src/lib/steer.ts`, `attachments.ts`, `slash.ts`, `reasoning.ts`, `asks.ts` | Docked at the foot at every width; never disable or script-refocus the textarea (phone keyboard), and hold the height while measuring it; `msg_` prefix shared with Go; reconcile echoes by filtering on render (never `$effect`); Interrupt/Resume stay outside `<form>`; Enter-to-send decided by `pointer: coarse`, not width. | DL-059, DL-106, DL-117, DL-155, DL-161, DL-165, DL-204–212, DL-229, DL-261, DL-264, DL-278, DL-298, DL-301 |
| Forms, lists & controls | `web/src/lib/jobform.ts`, `sessionform.ts`, `jobcontrols.ts`, `joblist.ts`, `deliverables.ts`, `paging.ts`, `resume.ts` | Forms suppress Enter submit, use `nav.replace`, never re-enable after `Committed`; `everyKindIsOffered` and `GROUP` enforce exhaustiveness at `astro check`; job form omits empty fields, Settings sends them; repositories read through `repoListing` (kept list first); a list draws its shape (`ListShape`) and no count before it is known; pressed styles live in `ui.ts`. | DL-060, DL-061, DL-156, DL-202, DL-203, DL-218, DL-236, DL-297, DL-300 |
| Settings, People & Service accounts | `web/src/lib/settingsnav.ts`, `settings.ts`, `allowlist.ts`, `serviceaccounts.ts` | Static sub-page per area in `SETTINGS_PAGES`; destructive actions use `ConfirmAct`; `seedField` must return same ref when unchanged (avoids `$effect` loop); issued service tokens live in component state only. | DL-062, DL-129, DL-142, DL-219–230 |
| Copy & vocabulary | `docs/style-guide.md`, `VOCABULARY.md` | British English, plain direct voice, "waiting for you" everywhere, and distinct terms for session/sandbox/run/turn and interrupt/cancel/end. | DL-320 |
| Agent Markdown rendering | `web/src/lib/markdown.ts` | Only two `{@html}` sites in the app (transcript & report preview); widening DOMPurify config is a security change; `img` admitted only for report previews with `imageSource` prefix hook. | DL-063 |

## Bumping the OpenCode pin

Server publishes its pin at `GET /opencode-pin.json` (DL-035). On every bump:

1. Run `scripts/opencode-contract.sh <binary>` to refresh `internal/opencode/contract/` (`openapi.json`, `version`), update `DefaultOpenCodeVersion`, and record the release's npm scope/binary/integrities in `openCodeReleases` (`internal/sandbox/image.go`, DL-032).
2. Run unit tests — all fake OpenCode servers use `contract.Checked` and event fixtures use `contract.Event`/`contract.Frame` (DL-145).
3. Regenerate the reasoning-mode snapshot: `SPOV_PROBE=1 go test -tags integration ./internal/server/ -run WriteTheVariantSnapshot -v` (DL-185).
4. Run local probes against the binary (no Modal/key): `SPOV_PROBE=1 go test -tags integration ./internal/server/ -run 'LocalOpenCodeProbe|SQ1|SF1|SSA1|SSA2|SSA3|STR1|SOI1|SMP1|SSK1|SIM1|SCP1|SAU1|SM1|SMV1' -v`.
5. Publish the base image (`spov serve image build --opencode-version <new>`) and run the Modal spikes (`SPOV_SPIKE_MODEL=openrouter/z-ai/glm-5.3-flash` for turn spikes; unset for `SK` proxy spikes), plus DL-277's desktop-app two-page test.
6. Diff `OPENCODE_*` env vars in the binary (`grep -aoE '\bOPENCODE_[A-Z0-9_]{3,}' <binary> | sort -u`) and classify any new ones for `opencode.RefusedOpenCodeEnv` (DL-097).

<!-- dld-kit:start -->
<!-- Generated by dld-kit 1.0.0-rc.6 from templates/rules/dld-workflow.md. Do not edit: updating the rule overwrites this block. -->

# DLD (Decision-Linked Development)

This project uses Decision-Linked Development. Decision records (DL-*.md) live in the `records/` subdirectory of the decisions directory set in `dld.config.yaml` (`decisions/` by default). High-level docs (INDEX.md, OVERVIEW.md) live in the decisions directory.

## Rules

- When you encounter `@decision(DL-XXX)` annotations in code, read the referenced decision with the dld-lookup skill BEFORE modifying the annotated code.
- ALWAYS look up and verify related decisions before modifying annotated code. Do not skip this step.
- NEVER modify code in a way that contradicts an existing decision without first confirming with the user. If the change requires breaking a previous decision, a new decision must be recorded (with the dld-decide skill) that explicitly supersedes the old one. If it only partially modifies a previous decision, record it as an amendment instead.
- Decision records that are not on the base branch yet (e.g. `main`), or still `proposed` there, are drafts: edit them freely, whatever their status. On records already on the base branch, the frontmatter can always be updated (except `id` and `timestamp`), but change the prose below it only through the dld-adjust skill, which follows `decision_edits` in `dld.config.yaml`: `block` (the default) never edits it and records an amendment or superseding decision instead, `ask` edits after the user confirms, `allow` edits.

## Skills

- dld-decide: record a new decision
- dld-plan: break down a feature into multiple grouped decisions
- dld-implement: implement proposed decisions
- dld-lookup: query decisions by ID, tag, or code path
- dld-adjust: adjust or update existing decisions
- dld-audit: scan for drift between decisions and code
- dld-snapshot: regenerate OVERVIEW.md, and any custom artifacts, from the decision log
- dld-status: a quick overview of the decision log state
- dld-retrofit: generate decisions from an existing codebase
- dld-reindex: resolve decision-ID collisions with the base branch and open PRs
<!-- dld-kit:end -->
