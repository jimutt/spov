# Interactive sessions

An interactive session runs an OpenCode agent in its own disposable sandbox with the repositories you choose. Work with it in the terminal TUI, OpenCode's web UI, or spov's web dashboard. For unattended tasks, see [Autonomous jobs](jobs.md).

## First-time setup

```sh
spov init
```

`spov init` checks everything a first launch needs and offers to set up anything missing, asking before every change:

| Step | Ready when | What `spov init` offers |
|---|---|---|
| Modal | Credentials exist and Modal accepts them | Run `modal setup` in your terminal |
| Git platform | At least one configured platform has a working credential | Set up GitHub via `gh` (runs `gh auth login` if needed and adds `platforms` to your user config) |
| Model | OpenCode is signed in, or a provider key is stored/exported | Sign in to OpenCode Go or Zen (no API key needed) or paste a provider API key |
| OpenCode client | A compatible local `opencode` binary is installed | Prints the install command (`spov fly --web` works without one) |
| Sandbox image | The base image for the pinned OpenCode version is built | Build it once (takes a few minutes) |

You can safely re-run `spov init` anytime — completed steps are skipped, and answering no skips a step. After making changes, `spov init` stops any idle local server so your next command picks up the new config. It never stores a Modal token or copies your `gh` token, and it only creates `~/.config/spov/config.yaml` or appends a `platforms` block when none exists (if you already have a `platforms` list, it prints the snippet for you to add).

- `spov init --check` only inspects your setup and exits `1` if a required step is missing (also the behavior when run without a terminal).
- `spov init --json` prints the check results as JSON: `{ready, steps: [{name, state, required, detail, fix}]}` with step names `modal`, `git`, `model`, `client`, and `image`.
- Output is colored in a terminal; `NO_COLOR`, `TERM=dumb`, or piping produces plain text.

`spov init` only sets up GitHub on `github.com`. For Forgejo, Gitea, GitLab, GitHub Enterprise, or a GitHub App, use `spov credentials add` ([Credentials](credentials.md)) — `spov init` will then report the platform as ready. When pointed at a hosted server, `spov init` only checks that you are signed in and that your local OpenCode client matches the server's pin.

## Starting a session

```sh
cd your-repo
spov fly
```

Inside a git checkout, `spov fly` launches that repo from your current branch, waits for OpenCode, and opens the TUI. When you quit, the agent's commits and uncommitted edits are synced back to your checkout and the sandbox is terminated. See [Working from a checkout](#working-from-a-checkout).

Outside a checkout (or to launch specific repos), pass `--repo`:

```sh
spov fly --repo your-org/app --repo your-org/lib
```

A `--repo` launch clones each repo's default branch and does **not** sync back automatically — changes stay in the sandbox unless pushed (or pulled back with `--sync`).

### Session commands

| Command | What it does |
|---|---|
| `spov fly` | Launch a session and attach the TUI |
| `spov attach <name\|id>` | Join a session (waits automatically if it is still starting) |
| `spov ls` (`list`) | List sessions newest first, by name with each one's title: 5 per page (`-n`, `--page`), plus any older live sessions |
| `spov stop <name\|id>` | Stop a session and terminate its sandbox (`--all` stops all running sessions, and asks first when that would cancel a job, or needs `--yes` without a terminal; stopping a job's session cancels the job) |
| `spov resume <name\|id>` | Reopen a stopped session in a new sandbox and attach the TUI |

### `spov fly` flags

| Flag | Effect |
|---|---|
| `--repo owner/name` | Repo to clone (repeatable). Prefix `platform:owner/name` when multiple platforms are configured. Overrides configured `repos`. |
| `--model provider/model` | Starting model, e.g. `anthropic/claude-sonnet-5`. Can be switched inside the TUI. |
| `--reasoning <mode>` | Reasoning mode for `--model` (or your default model), e.g. `high`, or `default` for the model's default. Tab completion lists modes offered by the server. |
| `--web` | Open OpenCode's web UI in your browser instead of the terminal TUI |
| `--desktop` | Open the [OpenCode desktop app](#the-opencode-desktop-app) instead of the terminal TUI |
| `--keep` | Keep the sandbox running after the TUI exits |
| `--no-attach` | Launch and print connection details without opening the TUI |
| `--name` | Custom session name (generated automatically if omitted) |
| `--plain` | Print plain progress lines instead of the full-screen launch view |
| `--git-name`, `--git-email` | Commit author identity inside the sandbox (defaults to your local `git config`) |
| `--git-access repos\|all` | Limit git credentials to this session's repos (default) or allow every repo the credential can reach |
| `--env KEY=VALUE` | Set a non-secret env var in the sandbox over `sandbox.env` (repeatable). See [Environment variables](sandbox.md#environment-variables). |
| `--plugin <spec>` | Add an OpenCode 2 npm plugin, e.g. `envsitter-guard@0.1.1` (repeatable; replaces `sandbox.plugins`). See [OpenCode plugins](plugins.md). |
| `--credentials a,b`, `--no-credentials` | Select which [routed credentials](credentials.md#private-registries-and-other-services) to attach |
| `--template name`, `--no-template` | Launch from a [sandbox template](sandbox.md#sandbox-templates), or ignore `sandbox.template` in your config |
| `--sync`, `--no-sync` | Force syncing with the local checkout on or off (see below) |
| `--allow-version-mismatch` | Attach even if local and sandbox OpenCode versions differ |

## Choosing repositories

`spov fly` picks repositories from the first source that specifies any:

1. `--repo` flags
2. `repos:` in a project `.spov.yaml`
3. The current git checkout (synced automatically — see below)
4. `repos:` in your user config (`~/.config/spov/config.yaml`)
5. An interactive repository picker (when running in a terminal)

Multiple repos clone in parallel (up to 5 at a time). If any clone fails, the launch fails rather than starting with a missing repo.

### Working from a checkout

Running plain `spov fly` inside a git checkout starts the sandbox from your current branch (including unpushed commits) and copies commits and uncommitted edits back when you quit.

- **Clean checkout required:** Your checkout must be on a branch with no uncommitted changes or untracked files (including a new `.spov.yaml`). Commit or stash first, or pass `--no-sync`. Note that a subdirectory without its own `.git` still counts as inside any parent git repo.
- **Nothing is overwritten:** If your local checkout hasn't moved, changes land directly on your branch. If you edited or switched branches while the session ran, work lands on a `spov/<session>` branch instead.
- **Safety checks on sync-back:** Sync-back never modifies untracked or ignored files, and automatically falls back to `spov/<session>` if the sandbox touched anything risky (like git hooks or config files).
- **Clear summary:** After syncing, spov prints the landing branch, commit count/range, and up to 30 changed (`M`), added (`A`), or deleted (`D`) paths. Any terminal control characters in sandbox-written paths or messages are escaped (e.g. `\x1b`).
- **Size limits:** Up to **1 GiB** total (new git objects + uncommitted files), **256 MiB** per file, and **200,000** changed files. The sandbox checks these limits before packing and names the largest files if exceeded — add build artifacts to `.gitignore`, delete them in the sandbox, or push the branch from inside the sandbox instead. Transfers over 16 MiB display progress.
- **Safe interruption:** Pressing Ctrl-C during download stops the transfer without touching your checkout and leaves the sandbox running so you can retry. Once spov begins writing to your checkout, Ctrl-C waits for the write to finish. The sandbox is only terminated after sync-back succeeds.
- **Local-only repos:** If your checkout has no remote, or its remote isn't on a configured platform with a credential, spov bundles and uploads it directly from your machine (up to **16 MiB**). The sandbox won't be able to push, and over 16 MiB spov tells you what to configure so the sandbox can clone directly.

<details>
<summary>Sync-back safety details</summary>

- **Untracked/ignored files and git internals:** In-place sync never writes, replaces, or deletes files that `git status --ignored` reports as untracked or ignored (such as `.env` or `node_modules`). If the sandbox touched any of those, or changed git hooks (`core.hooksPath`, `.githooks`, `.husky/_`, or parent directories), included git config files, `.gitattributes`, `.lfsconfig`, `.gitmodules`, submodules, ignored paths, or case/short-name aliases on Windows/case-insensitive drives (e.g. `GITHOO~1`), spov lands the changes on `spov/<session>` and lists the paths so you can review them first.
- **Hooks and monitors disabled:** Every git command spov runs in your checkout disables hooks (`core.hooksPath`), filesystem monitors (`core.fsmonitor`), and pagers, and forces `core.protectNTFS` and `core.protectHFS` on. Sparse checkouts and relocated `core.worktree` checkouts always land on `spov/<session>`.
- **Disk space:** While unpacking, spov spools the transfer under your checkout's `.git` directory, so a near-1 GiB sync-back needs a few GiB of free space there.

</details>

To change the default behavior, set `sandbox.sync: false` (never auto-sync) or `sandbox.sync: true` (always require syncing, like `--sync`). `--sync` also works alongside `--repo` when it matches the current checkout.

You can also sync manually at any time:
- `spov attach <name> --sync` syncs changes back when you detach without stopping the sandbox.
- `spov stop <name> --sync` syncs changes back and then stops the sandbox.

## Joining, leaving, and stopping

`spov attach` supports `--web`, `--desktop`, `--no-tui`, `--sync`, and `--allow-version-mismatch`. Detaching from `spov attach` never stops the sandbox — use `spov stop` when you are done.

If a session is still starting (or a job is queued/provisioning), `spov attach` waits and prints state changes until it can join. Pressing Ctrl-C cancels only the wait, leaving the session or job running. Pass `--timeout 10m` to bound the wait, or `--no-wait` to fail immediately instead.

spov automatically stops interactive sessions after their idle timeout (**30 minutes** by default). Messages, agent activity, and an attached TUI, `--web` or `--desktop` session all keep it alive; an open dashboard tab does not. If a session stops while you are attached, the CLI prints why when you exit the TUI along with the `spov resume` command to reopen it. See [Cost](sandbox.md#cost).

## Resuming a stopped session

Reopen a stopped interactive session using `spov resume <name>`, the **Resume** button on the session page, or by sending a message in its composer. It keeps the same session and history in a fresh sandbox, restored in one of two ways:

- **Snapshot resume** (when the server took an exit snapshot, which happens whenever the credential proxy is enabled): restores the exact workspace filesystem, including uncommitted edits and installed packages. Snapshots are kept for **7 days** and up to **20 per user** by default (`snapshots` in server config).
- **Transcript resume** (fallback when no compatible snapshot exists): clones repositories fresh and restores the conversation transcript, without uncommitted files. The CLI prompts before proceeding (`--yes` skips the prompt). For a synced session, running `spov resume` inside the original checkout re-seeds from the starting commit (even if unpushed); resuming from the browser or another directory starts from the default branch if that commit wasn't pushed.

Resumed sessions keep their original settings (`--timeout` sets a new lifetime). Like `spov fly`, `spov resume` takes `--web` to use OpenCode's web UI in a browser, `--desktop` for the desktop app, and `--allow-version-mismatch` for a local client from another major release. Quitting the TUI stops the session again unless you pass `--keep`. Running `spov attach` on a stopped session offers to resume it. Jobs cannot be resumed.

### Resuming synced sessions

- **Inside the original checkout:** Leaving the TUI syncs changes back just like `spov fly` (landing on `spov/<session>` if the checkout has changed, so a clean checkout isn't required) and then stops the sandbox.
- **Outside the original checkout:** Leaving the TUI keeps the sandbox running so work isn't lost, and prints commands to sync from the checkout (`spov stop <name> --sync`, `spov attach <name> --sync`) or discard (`spov stop <name>`). The sandbox continues billing until stopped or idled out.
- `--no-sync` stops without syncing (preserving work in the next snapshot). `--sync` enforces syncing and fails before launch if you aren't in the matching checkout. `--keep`, `--no-attach`, and `--json` never sync on exit.

Local servers store session history in `~/.local/share/spov/sessions` for 30 days after a session stops (`history.retention`). See [Local session history](local-history.md).

## Where a session works

Each repository is cloned into its own directory under `/workspace`.

- **Single repository:** When running with the credential proxy, the session starts inside that repository's directory (set `landing: .` to stay in `/workspace`). OpenCode loads the repo's `opencode.json`, `.opencode/`, and `AGENTS.md` — including its [plugins](plugins.md), permission rules, model, and MCP servers.
- **Multiple repositories:** The session starts in `/workspace` (or inside one specific repo if you set `landing: <dir>`).

spov also generates `/workspace/AGENTS.md` listing the cloned repos, their hosts, and their forge CLIs, and instructs the agent to read each repo's own `AGENTS.md`. See [The sandbox](sandbox.md) for what else is installed.

## The OpenCode client

The terminal TUI uses your local `opencode` (OpenCode 2) binary talking to the sandbox server, so versions need to be compatible. `install.sh --with-opencode` (and `spov update`) installs the exact pinned version.

spov searches for `opencode` in `~/.local/share/spov/bin/<version>/`, then `~/.opencode/bin/`, then `$PATH`, preferring the version pinned by your server:

- **Different patch:** allowed with a note
- **Different minor:** allowed with a warning
- **Different major:** refused unless you pass `--allow-version-mismatch`

`spov fly --web` does not require a local `opencode` binary.

## The OpenCode desktop app

`spov fly --desktop` opens the session in the OpenCode desktop app instead of the terminal. `spov attach` and `spov resume` take it too. It works on macOS and on Linux, including WSL with a graphical display.

- **Install it first**, from [opencode.ai/download](https://opencode.ai/download), version 2.6 or newer. spov looks for `opencode-desktop` on your `$PATH` and then in `/Applications` and `~/Applications` on macOS, or where the Linux package puts it. For an AppImage or another place, set `desktop.path` in your user file (or `SPOV_DESKTOP_PATH`). A version other than the server's only gives a warning.
- **Closing the app ends the session**, as quitting the TUI does: its work is synced back and the sandbox stops, unless you pass `--keep`. Ctrl-C in the terminal does the same and closes the app. An app that closes within 10 seconds of opening leaves the sandbox running, in case it failed to start; `spov stop` ends it. After `spov attach`, both only detach.
- **It runs beside your own OpenCode**, with settings of its own, kept in `~/.local/share/spov/desktop`. The first launch downloads the app's browser (about 360 MB) in the background, and so does the first time you have two of these sessions open at once.
- **Files are the sandbox's.** The review, terminal, file and preview tabs show the sandbox. Images and files you attach are uploaded to it, and files you download go to your own Downloads folder (spov says where when it cannot arrange that, because you have no such folder or the app's own already holds files). "Open in" an editor on your computer is not offered.
- **The app's browser** opens pages from the sandbox's network rather than yours, so the agent should not reach your computer through it. That was tested on Linux and macOS with version 2.6.7 of the app and depends on how the app treats spov's address, so another version could behave differently.

### spov inside your own OpenCode app

`spov desktop-plugin install` adds spov to the OpenCode desktop app you already use, instead of opening a separate one. OpenCode asks you to allow it at its next start. It asks for two rights: to run programs, which is how it runs `spov`, and to add servers, which is how a sandbox gets a tab.

- **The list** opens from `spov` at the end of the title bar, or with `/spov`. It shows your running sandboxes and the newest stopped ones, with Open, Stop, Resume and New sandbox. Jobs are not listed.
- **Send this project** starts a sandbox from the project you have open and shows it in a tab beside it. As with `spov fly`, the checkout must be clean and on a branch. The sandbox starts with an empty conversation.
- **Bring back** puts the sandbox's work in the checkout it came from, or on a branch of its own when it cannot land there, and stops the sandbox.
- **In a sandbox's tab**, the **Sandbox** pill above the message box has Bring back and Stop.
- **A sandbox is connected only while a tab shows it.** That keeps it running, and billing. About 30 seconds after you close its last tab, or when the app exits, it is left to its idle timeout. It is not stopped at once.

`spov update` refreshes an installed plugin; after a Homebrew upgrade the list offers to. OpenCode then asks you to allow the new files. `spov desktop-plugin remove` takes it out again.

The app reads your user file, not your shell. A server set only with `SPOV_SERVER` in a terminal is not the one it uses.

## Shell completion

Run `spov completion bash|zsh|fish|powershell` to generate completion scripts (run `spov completion <shell> --help` for install instructions).

Beyond commands and flags, completion dynamically suggests:
- Live session names for `attach` and `stop`, and resumable stopped sessions for `resume`
- Job IDs for `spov jobs show|report|cancel|resume|interrupt|wait|apply|release`, which also take a job's session name, `job-<id>`, as `spov ls` shows it
- Schedule names for `spov jobs schedule show|edit|pause|resume|delete|run`
- Template names for `spov templates show|remove` and `--template`
- Credential names for `spov credentials remove`, and what `spov credentials add` takes: the server's platforms and provider key variables
- Models for `--model`, repositories for `--repo` (those a launch from here reaches), and routed credential names for `--credentials`, one after each comma
- Reasoning modes for `--reasoning` based on `--model`
- The fixed values of `--kind`, `--git-access` and `--pr-policy`

Completions only query a server that is already running and time out after 1 second — they never spawn or stop a local server.

## Output for scripts

Pass `--json` to get machine-readable output on stdout with hints sent to stderr. Tables and human-readable output can change between releases; scripts should rely on `--json`.

Commands supporting `--json`:
- Sessions: `spov ls`, `spov fly` and `spov resume` (both without attaching), `spov stop` (not with `--all`; with `--sync` it adds `sync_back`, where the work landed)
- Jobs: `spov jobs` (`list`, `show`, `create`, `wait`, `apply`, `release`)
- Schedules: `spov jobs schedule` (`list`, `show`, `create`)
- Account & config: `spov credentials` (`list`), `spov templates` (`list`, `show`), `spov whoami`, `spov init`, `spov update`, `spov desktop-plugin status`

Each command (except `init`, `update` and `desktop-plugin status`, which have their own schemas) outputs the exact API response defined in [`docs/api/openapi.yaml`](api/openapi.yaml). A session or job `title` is a one-line summary written by a model (omitted when absent) — always reference sessions by `id` or `name`, never by title.

```sh
spov jobs --json | jq -r '.jobs[] | select(.state == "blocked") | .id'
```
