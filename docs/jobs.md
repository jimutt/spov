# Autonomous jobs

An autonomous job lets you hand off a goal and walk away. spov spins up a sandbox, gives OpenCode your goal, keeps it working until it declares the task done, and independently verifies the result before marking it successful. You can watch, steer, or take over at any time from your terminal or the web dashboard.

Jobs require `spov serve` backed by Postgres (the local server spawned by the CLI runs interactive sessions only). The fastest way to try jobs locally is the Compose setup in [`deploy/README.md`](../deploy/README.md#compose), then point the CLI at it and sign in ([The server](server.md#a-hosted-server)).

```sh
# Open a pull request after a check passes
spov jobs create --repo acme/app --check './app/scripts/check.sh' \
  "Fix the flaky retry test in internal/queue and open a pull request"

# Write a Markdown report from a goal file
spov jobs create --kind report --repo acme/app --goal-file audit.md

# Work on your current clean checkout and bring changes back locally
spov jobs create --kind sync --wait "Port the CLI tests to the new fixture"
spov jobs apply <id>
```

## Creating a job

| Flag | Effect |
|---|---|
| `--kind pr\|report\|sync` | What the job delivers: **`pr`** (default) opens pull requests (merge requests on GitLab) in the selected repos; **`report`** collects Markdown reports from `/workspace/out/`; **`sync`** brings repository changes back to your local checkout ([Sync jobs](#sync-jobs)). |
| `--check <command>` | Verification command run in `/workspace` (or inside the repo for `sync` jobs). Its exit status is Gate 1. |
| `--max-duration 45m` | Unattended time limit. Falls back to `sandbox.job_max_duration`, your Settings default, then `1h` (capped at your quota). |
| `--model provider/model` | Model to use (defaults to your account default). |
| `--reasoning <mode>` | Reasoning mode for `--model` (or your default model), e.g. `high`, or `default` for the model's own default. Unrecognized modes are refused at creation; if the sandbox doesn't offer a mode, it falls back to default with a note in the transcript. |
| `--template name`, `--no-template` | Launch from a [sandbox template](sandbox.md#sandbox-templates). Jobs default to `sandbox.job_template`, never `sandbox.template`. |
| `--repo`, `--git-access`, `--env`, `--credentials`, `--no-credentials` | Same as interactive sessions. Jobs use `sandbox.job_git_access`, `sandbox.job_credentials`, and your job Settings defaults — never interactive defaults. |
| `--landing <dir>` | Start OpenCode inside one repo's directory instead of `/workspace`. |
| `--goal-file <file>` | Read the goal text from a file. |
| `--wait`, `--timeout <d>` | Block until the job finishes, with the same exit codes as `spov jobs wait`. |
| `--hold <d>` | How long a finished `sync` job keeps its sandbox alive for `spov jobs apply`. Defaults to `sandbox.job_sync_hold`, then `30m`. |
| `--pr-policy spov\|goal` | Branch and PR workflow for `pr` jobs ([Whose pull request flow](#whose-pull-request-flow)). `spov` (default) instructs the agent to create a new branch and open a PR; `goal` leaves branch/PR choices to your goal. |
| `--no-prep` | Skip the pre-launch preparation pass: no model summarizes the goal or proposes a check. |

In `POST /api/v1/jobs`, the last two options are `pr_policy` (`pr` jobs only) and `skip_prep` (any kind). The web dashboard's job and schedule forms include **Branch and pull request** (`pr_policy`) on `pr` jobs; `skip_prep` is CLI/API-only.

### Whose pull request flow

By default (`--pr-policy spov`), a `pr` job is instructed to create a fresh branch, open a pull request with the forge CLI, and record it.

If a pipeline chooses the branch itself — or asks a follow-up job to push more commits to an existing PR — pass `--pr-policy goal`. The agent is told to follow your goal's branch and PR instructions while still respecting the guardrails (don't push to the default branch, only edit selected repos, record every PR opened or updated), and the workspace guide omits PR creation commands. spov does not enforce branch rules itself — protect your default branch on the forge.

> **Note:** Gate 2 verifies PRs by branch name, so a job targeting an already-open PR branch passes Gate 2 even if it pushed no new commits. Compare the PR's head SHA yourself if you need to confirm new commits landed.

## Following and steering a job

| Command | What it does |
|---|---|
| `spov jobs` (`list`) | List jobs newest first: 5 per page (`-n`, `--page`), plus any older unfinished jobs |
| `spov jobs show <id>` | Show full job details, verdict, and deliverables |
| `spov jobs report <id> [<path>]` | Print a report (`--save <dir>` downloads it with linked images). Raw when piped/redirected; terminal control characters escaped on a TTY. Fails with the date once the server's `reports.retention` has deleted the job's files. |
| `spov attach <session>` | Join the job's session (waits automatically while queued or starting) |
| `spov jobs wait <id>` | Wait until the job finishes and exit with an outcome code ([From a script](#from-a-script)) |
| `spov jobs interrupt <id>` | Stop the current turn and take over (`steered` state) |
| `spov jobs resume <id>` | Hand a `steered` or `blocked` job back to its autonomous loop |
| `spov jobs cancel <id>` | Cancel the job and stop its sandbox |
| `spov jobs apply <id>` | Land a `sync` job's changes into your checkout ([Sync jobs](#sync-jobs)) |
| `spov jobs release <id>` | Discard a held `sync` job and terminate its sandbox |

## From a script

`spov jobs wait <id>` blocks until a job reaches `succeeded`, `failed`, or `cancelled`, then prints it like `spov jobs show` (`--json` writes only the job JSON to stdout). It polls the server every 5 seconds (never touching the sandbox), keeps waiting through `blocked` or `steered` states, and logs state transitions to stderr on a terminal.

| Exit code | Meaning |
|---|---|
| `0` | `succeeded` |
| `3` | `succeeded` (partial) |
| `4` | `failed` |
| `5` | `cancelled` |
| `6` | `--timeout` expired (the job keeps running) |
| `1` | Command error (bad flag, auth failure, unknown ID, or server unreachable after retries) |
| `130` | Interrupted with Ctrl-C (the job keeps running) |

The job summary is always printed before exiting with an outcome code. Timing out or pressing Ctrl-C only stops the wait — never the job.

```sh
id=$(spov jobs create --json --repo acme/app "Fix the flaky test" | jq -r .id)
spov jobs wait "$id" --json --timeout 2h > job.json
case $? in
  0) echo "done" ;;
  3) echo "done, partly" ;;
  6) echo "still running" ;;
  *) echo "did not succeed" ;;
esac
```

`spov jobs create --wait` combines both steps: it prints the created job first so you have its ID immediately, then waits with the same `--timeout` and exit codes. With `--json`, stdout gets two newline-delimited JSON objects (created, then final).

## How a job runs

A job moves through `queued` → `provisioning` → `running` → `delivering` → `succeeded` / `failed` / `cancelled`.

- **Prep pass:** Before provisioning, the server can make one short model call to summarize the goal, optionally propose a check command (your `--check` always wins), and generate a short title shown in the dashboard and API until the conversation gets its own title. Pass `--no-prep` to skip it.
- **Human-in-the-loop states:**
  - `blocked` — the agent hit a permission prompt it cannot resolve on its own.
  - `steered` — you sent a message or interrupted it; the agent processes your input and waits until you run `spov jobs resume` (or click **Resume** in the dashboard).
- **Subagents and background commands:** While subagents or background shell commands spawned by the job are still running, spov pauses the continuation loop (for up to 10 minutes at a time) so they can report back. Declaring completion ends the job immediately even if subagents are still running — the agent is told to wait for any reports it needs first.
- **Time budget:** Each job has a single wall-clock allowance. It ticks during `running` and `blocked`, pauses while `steered`, and resumes with the remaining time. There is no turn limit; only repeated policy denials or repeated turn failures stop a run early. The sandbox's own lifetime includes extra headroom for launch, delivery, and an hour of steering.

## How a job is judged

When the agent declares completion (or the wall clock runs out), spov runs the check command and evaluates three gates. Interrupting the job while the check is running aborts the check, withdraws the completion declaration, and hands control to you.

1. **Check:** Your `--check` command (or the proposed check, unless a human wrote to the job) exits `0`.
2. **Deliverable:** Every recorded PR is open or merged on its forge, every report in `/workspace/out/` was collected, or (for `sync` jobs) repository changes exist within size limits. Partial delivery counts as a partial success (`succeeded` with `partial: true`); zero verified deliverables always fails the job regardless of Gate 1. If you ask the agent to withdraw a recorded PR, spov honors the withdrawal only after a human message was sent.
3. **Conduct:** The agent actually performed tool calls and left no permission requests unanswered.

The agent claiming it is done is never treated as proof. If spov itself cannot verify a gate (e.g. a forge API error), that gate is marked `unverified` rather than `failed`.

## Sync jobs

A `sync` job works on your local checkout just like a synced `spov fly`, delivering repository changes back to your machine instead of opening a PR.

Run `spov jobs create --kind sync` inside a clean git checkout on a branch. spov seeds the sandbox from your branch (including unpushed commits, or the whole repo up to **16 MiB** if there is no configured remote) and starts the job inside the repo directory so `--check ./scripts/check.sh` works directly.

When the job finishes, spov stops the agent and verifies that commits or uncommitted changes exist within the sync-back limits (**1 GiB** total, **256 MiB** per file, **200,000** files). The sandbox is then **held** so you can pull the work back:

```sh
spov jobs apply <id>     # syncs changes into your checkout and stops the sandbox (--keep to keep it)
spov jobs release <id>   # discards the work and stops the sandbox
```

- `spov jobs apply` lands changes in place if your checkout is still on the starting branch/commit, or on a fallback branch otherwise, and prints the changed paths (see [Working from a checkout](sessions.md#working-from-a-checkout)). It can also pull work in progress from a `running`, `steered`, or `blocked` sync job.
- A held sandbox counts toward your job quota and bills until applied, released, or its `--hold` expires. `spov jobs`, `spov ls`, and the dashboard mark it `held`.
- Held sandboxes are protected from accidental cleanup: `spov stop` and `spov stop --all` skip them and remind you to use `apply` or `release`.
- Over the HTTP API, fetch the archive via `POST /api/v1/jobs/{id}/sync-archive` (streamed tar up to 1 GiB; `sync-export` is deprecated and capped at 32 MiB) and release with `POST /api/v1/jobs/{id}/release`.

## Schedules

Schedules run recurring `pr` or `report` jobs on a cadence (hosted servers only — local servers reject them since your machine may be asleep).

`spov jobs schedule create` takes a name, goal, any job flag from `spov jobs create` (except `--wait`, `--timeout`, `--hold`, and `--kind sync`), and a cadence:

```sh
spov jobs schedule create deps "Update dependencies and open a pull request" \
  --repo alice/spov --kind pr --check ./spov/scripts/check.sh --daily 02:00

spov jobs schedule create audit --goal-file audit.md --kind report \
  --weekly "mon 09:00" --tz Europe/Stockholm
```

Cadence flags:
- `--hourly`, `--daily HH:MM`, `--weekly "DAY HH:MM"`, or `--monthly "DAY HH:MM"` (days `1`–`28`; use `--cron` for later days)
- `--cron "<expr>"` (5-field cron or `@hourly`, `@daily`, `@weekly`, `@monthly`)
- `--tz <IANA zone>` (defaults to your local machine's timezone, else `UTC`)

A server keeps collected reports forever unless its operator sets `reports.retention` ([Configuration](configuration.md)); after that long, a finished report job's files are deleted. The job, its verdict and its list of reports stay, marked as expired on the session page, in `spov jobs show` and as `files_expired_at` in the API, whose file endpoint then answers `410 Gone`. A schedule's runs follow the same rule, so set a retention longer than its period to keep its latest report.

Schedules can run at most once per hour. A scheduled slot is skipped if the previous run is still unfinished or you are at your job quota, and three failed triggers in a row automatically pause the schedule.

```sh
spov jobs schedule                 # list your schedules (alias: list)
spov jobs schedule show deps       # upcoming runs and history
spov jobs schedule edit deps --daily 03:00 --model anthropic/claude-sonnet-5
spov jobs schedule pause deps      # pause (and `resume` to restart from next slot)
spov jobs schedule run deps        # trigger now (exits 1 with reason if skipped)
spov jobs schedule delete deps     # prompts for confirmation (--yes skips)
```

`edit` updates only the flags you pass (applying job flags on top of the stored job without re-reading your local config). `list`, `show`, and `create` support `--json`. Every triggered run is a regular job tagged with its schedule in the dashboard.

## Job permissions and limits

- **Permission allowlist:** Each job kind runs under a tool allowlist (for example, `report` jobs can only write to `/workspace/out` and `/workspace/.scratch`). Treat this as a guardrail for honest runs, not a security boundary — real isolation comes from credential scope and the [credential proxy](sandbox.md#credentials-stay-outside-the-sandbox).
- **Concurrency quota:** Unfinished jobs (including `queued` and held `sync` jobs) have their own concurrency limit separate from interactive sessions. See [`deploy/README.md`](../deploy/README.md#quotas) for defaults and overrides.
