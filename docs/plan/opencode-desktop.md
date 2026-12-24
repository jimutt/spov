# Plan: launching the OpenCode desktop app from spov

Status: **phase 1 built, hidden**. The work is in three phases:

1. **Opening the app** (steps 1 to 4 below): built (DL-268 to DL-272, DL-277). The flag stays hidden until phase 2.
2. **Remote files** (step 5): tested, nothing decided. DL-277's address already makes nearly all of it work; see "What phase 2 has left".
3. **A spov plugin in the app**: an idea to prototype, perhaps. Decide once phases 1 and 2 are done.

The rest of this page is the desk spike of 2026-12-21. Where the records or the next section differ, they win.

## What the hands-on tests found (2026-12-23)

Run with the Linux app 2.6.7 on WSL (Ubuntu 24.04, WSLg), through spov's own proxy, against a local OpenCode 2.6.5 server and then a real Modal sandbox. No Mac was used.

| Test | Result |
|---|---|
| Runs on WSL | Yes, as a native Wayland window. |
| 2.6.7 app with a 2.6.5 server | Connects and opens a session. The terminal, diff and review views were not tried. |
| `--session` through the proxy, for a directory this computer does not have | Works. |
| `--directory` without `--session`, on a new profile | Ignored: the app creates and opens a local `Documents/Default Project` (DL-269). |
| A second launch on the same profile | Exits at once with code 0 and opens nothing. |
| `RUNE_DIRS_ROOT` in the release build | Honoured. Each new profile downloads a 358 MB browser engine (DL-271). |
| Process lifetime | One process until the window closes, then exit code 0. SIGTERM ends it. |
| The proxy goes away | The app stays open (DL-268). |
| The agent's browser, with the app on `127.0.0.1` | Reads pages from **this computer's** network (DL-277). |
| The same, with the app on `[::ffff:127.0.0.1]` | Reads the sandbox's. |
| Name of the executable | The `.deb` installs it as `/usr/bin/opencode`, the CLI's name. `--version` prints `opencode-rune 2.6.7 (stable)` (DL-270). |

### Files on a remote server (2026-12-24)

With the address of DL-277, headless, against a local 2.6.5 server whose files this computer cannot see. Rows marked "sandbox" were also run through `spov fly --desktop` on Modal.

| Feature | Result |
|---|---|
| Review and diffs, file tree, file search, text view, image preview, git branch | Work, from the server's files. |
| Terminal | Works, in the server's directory (sandbox). |
| An image the model reads | Sent inline; the model described it. |
| A file the model does not read | Uploaded to `/tmp/opencode/uploads/` on the server and named by that path; a 4.3 MB file arrived whole (sandbox). |
| A comment on a line | Reaches the agent with the file, the line and its text. |
| "Open in" and "Reveal" | Not offered for a remote server. |
| Download | Works, but saves into the app profile's own `downloads` folder. |
| The server's name | Shown as `[::ffff:127.0.0.1]:<port>`. |

Files were attached by pasting an image, on a model that takes images and on one that does not. The file picker, drag and drop, and folders were not tried; by the source they share the upload, and a folder is refused with a message. No control for a comment on a whole file was found.

### What phase 2 has left

- **Downloads.** `RUNE_DIRS_ROOT` moves the download folder into spov's profile, where nobody looks. A symlink from the profile's `downloads` to the user's own folder worked in a test. DL-271 says spov writes nothing inside a profile, so this needs a decision.
- **The server's name.** No launch flag or variable for it was found in the app's source.
- **Showing the flag** (DL-272), with the documentation.
- **A Mac**, before macOS is called supported. This includes DL-277's two-page test.

## The question

Can `spov fly` (and `attach`, `resume`) open the OpenCode desktop app on a sandbox's server, the way it opens the TUI today, for example as `spov fly --desktop`? And can that be built without a large increase in complexity?

## Short answer

Probably yes. A first version is small to medium work. But the desktop app is not as thin a client as the TUI, and three things need a hands-on test on a Mac before any design is fixed:

1. The app treats a server on a loopback address as sharing this computer's files. spov's proxy is on `127.0.0.1`, so the app would treat the sandbox's files as local.
2. Only one copy of the app runs at a time. If the user already has OpenCode open, a launch with `--server` brings that window forward and ignores the address.
3. A 2.6 app has never been tried against our pinned server. The Rune app exists only from 2.6.0, and spov pins 2.5.1 on `main` (#179 bumps the pin to 2.6.5).

## What the desktop app is now

Nearly everything below comes from reading OpenCode's source (`anomalyco/opencode` at `88784aa`, mostly `packages/desktop`), because the docs say almost nothing about the desktop app. Nothing was run. **[source]** marks a fact read in the code; **[inferred]** marks a guess still to test.

- **Stack.** From v2.6.0 (2026-12-17) the app is native Rust on "Rune", OpenCode's own rendering runtime. It is not Electron or Tauri and has no web view. The web UI that `opencode serve` embeds is the same app compiled to WebAssembly. **[source]**
- **Platforms.** macOS 13 or later, Windows 10 1803 or later, Linux with glibc 2.31 or later. It updates itself. The CLI and the app share one version number (2.6.6 at the time of the spike). **[source, changelog]**
- **Finding an install.** **[inferred]**
  - The executable is `opencode-desktop`.
  - The bundle ID is `ai.opencode.desktop`, and `ai.opencode.desktop.dev` on the Dev channel.
  - On macOS, check `/Applications/OpenCode.app/Contents/MacOS/opencode-desktop`, or `mdfind kMDItemCFBundleIdentifier=ai.opencode.desktop`.
  - On Linux, look under `/opt/OpenCode/` or for an AppImage on `PATH`.
  - On Windows, look up the uninstall registry key.
  - `opencode-desktop --version` prints the version.
- **Its own server.** By default the app starts its own server, `opencode serve --service`, from the user's CLI or a bundled one. **[source]**
- **Pointing it at a server.** **[source]**
  - `--server <url>` or `OPENCODE_SERVER_URL`: the app starts no server of its own and skips onboarding.
  - `--session <ses_…>` opens a session, and `--directory <path>` sets the project directory.
  - OpenCode's own test harness ("Drive") launches the app with exactly these, plus `OPENCODE_SERVER_PASSWORD`.
  - No `opencode://` link adds or opens a server.
- **Authentication.** HTTP Basic, user `opencode`, with the password from `OPENCODE_SERVER_PASSWORD`. spov's local proxy adds the credential itself, so the app needs none. **[source]**
- **spov's proxy guard (DL-030).** As a native client the app sends no `Origin` or `Sec-Fetch-Site` header, so the guard lets it through, as it does the TUI. The terminal runs over WebSockets, which the proxy already carries. **[source for the headers; inferred end to end]**
- **Version.** The app accepts any server that answers `/api/info`. **[source]**

### What the app does on the client and what on the server

The app decides whether a server shares this computer's files with `Server::is_local()` (`crates/opencode-kit/src/client.rs`). A server counts as local when its address is loopback and it is not marked `remote_files`. A server added by hand in Settings › Servers is marked remote; one given with `--server` on a loopback address is not. **[source]**

- **Breaks against spov's proxy as things stand:**
  - An attachment the model cannot read inline is sent as a local path (`/Users/you/x.pdf`) that the sandbox cannot open. Nothing reports an error.
  - A comment on a whole file is silently dropped.
  - "Open in" an editor or Finder, the git branch display and image previews read local paths.
- **Goes through the server's API either way:** sessions, the terminal, diffs and review, models, and reading files.
- **Local whatever the server:** the built-in browser (a Chromium helper of about 150 MB, downloaded on first use), Office previews, the app's settings and database, and GUI plugins.

### One copy at a time

A second launch of the app passes on only its `opencode://` links. The source says a `--server` value "isn't one, and a second launch with it still brings the window forward" (`apps/desktop/src/lib.rs`). `RUNE_DIRS_ROOT=<dir>` gives the app its own data folder, and with it its own lock, settings and database, and turns off self-updating. It is a test-harness setting, not a documented one. **[source; whether a release build honours it is inferred]**

## How it would fit spov

`spov fly --web` is nearly the whole template (`internal/cli/fly.go`, the `--web` branch, and `internal/cli/web.go`). It already:

- skips the local binary;
- checks the sandbox's version (`checkServerVersion`);
- keeps the proxy and the heartbeat running;
- waits, then calls `finishSession` for the sync-back, the stop and the closing block.

`--desktop` would be the same branch with a different opener:

1. **Flag.** `--desktop` on `fly`, `attach` and `resume`; it cannot be combined with `--web` or `--no-attach`.
2. **Locator and command.** `LocateDesktop()` (the per-OS places above, plus a `desktop.path` setting) and a command builder. It runs the executable directly, not through `open -a`, so spov has a child process to wait on, with:
   - arguments `--server <proxy URL> --session <id> --directory <landing>`;
   - a per-session `RUNE_DIRS_ROOT` under spov's state directory, so a copy of OpenCode the user already has open does not swallow the launch.
3. **Lifecycle.** End the session when the app exits or on Ctrl-C, through `finishSession`, as quitting the TUI does. `--keep` and the heartbeat need no change.
4. **Version (DL-035).** The sandbox check stays as it is. An app that updates itself can't be pinned, so the local-client check (`checkLocalClient`) becomes a warning from `opencode-desktop --version`, never a refusal.
5. **Remote files.** Pick one after testing:
   - **(a) An address the app does not treat as loopback** but that still reaches the proxy, such as `http://[::ffff:127.0.0.1]:PORT` or `http://localhost.:PORT`. The proxy's `allowedHost`/`allowedOrigin` (`internal/proxy/proxy.go`, DL-030) would have to accept it. That is a security-relevant change, and it relies on a quirk of the app that may not survive an OpenCode release.
   - **(b) Ask OpenCode upstream** for a `--remote-files` flag, for `--server` to imply remote files, or for an `opencode://add-server` link. This is the cleanest, but it is out of our hands.
   - **(c) Change nothing and document the limits.** This is not acceptable as the default, because attachments break silently.
6. **Docs and records.** `docs/sessions.md`, the words for `TestEveryNamedCommandExists`, and records amending DL-025 (the command), DL-035 (the client gate) and possibly DL-030 (the proxy's hosts).

**Size:**

- **Small (about 300–500 lines with tests):** steps 1–4.
- **Medium:** with step 5 and a version policy.
- **Large, and not proposed now:** a spov GUI plugin that lists a user's spov sessions as servers in their normal OpenCode window. The app already lists servers that plugins contribute, but the plugin API is experimental and already broke once in 2.6.0.

## Related: `--web` after the 2.6 bump

From 2.6 the web UI that `opencode serve` embeds is the Rune app compiled to WebAssembly, and it needs a browser with WebAssembly JSPI: Chrome or Edge 137+, Firefox 153+ or Safari 27+. Once the pin moves to 2.6 (#179), `spov fly --web` needs a recent browser, and it already shows the desktop app's interface. Check this independently of `--desktop`.

## To test on a Mac

Each test is cheap. Start a session with `spov fly --no-attach`, then `spov attach <name> --no-tui` prints how to reach it (or `--web` prints the proxy URL and holds it open).

1. **Version compatibility.** Does a 2.6.x app work against a 2.5.1 sandbox through spov's proxy, including sessions, the terminal, and the diff and review views? And against 2.6.5?
2. **A separate copy.** With OpenCode already open, does `RUNE_DIRS_ROOT=$(mktemp -d) /Applications/OpenCode.app/Contents/MacOS/opencode-desktop --server <proxy URL>` start a second, separate window on the sandbox in the signed release build?
3. **Process lifetime.** Does the executable run directly stay the one long-lived process until the window closes, or does it hand off and exit early? macOS start-up code exists for that (`stage_warm_macos`).
4. **Remote files.** Does `--server http://[::ffff:127.0.0.1]:PORT` (or `localhost.`) connect through the proxy, and does the app then upload a PDF attachment rather than send its path?
5. **Session and directory.** Do `--session` and `--directory /workspace/<repo>` open the right conversation and repository on a remote server?
6. **First launch.** Does Gatekeeper or a first-run privacy prompt get in the way of a launch from the terminal?
7. **`--web` on 2.6.** Does `spov fly --web` against a 2.6.5 sandbox load in your browser?

## Sources

- OpenCode source, `anomalyco/opencode` at `88784aa`, under `packages/desktop/`:
  - `apps/desktop/src/lib.rs`
  - `apps/desktop/src/workspace/servers/` (`mod.rs`, `runtime.rs`, `sidecar/`)
  - `apps/desktop/src/workspace/lifecycle/launch/` (`boot.rs`, `boot/evict.rs`, `drive.rs`)
  - `crates/opencode-kit/src/client.rs`
  - `crates/opencode-servers/src/health.rs`
  - `crates/opencode-runtime/src/machines/deep_link.rs`
  - `features/composer-input/src/attachments/transfer.rs`
- [OpenCode CHANGELOG, v2.6.0 to v2.6.6](https://github.com/anomalyco/opencode/blob/dev/CHANGELOG.md)
- [opencode.ai: CLI web docs](https://opencode.ai/docs/cli/web)
- [opencode#7371](https://github.com/anomalyco/opencode/issues/7371): an earlier request to point the desktop app at an existing server
- [The New Stack: OpenCode's Rust desktop rewrite](https://thenewstack.io/opencode-rust-desktop-rewrite/) (search summary only; the page answered 403)
