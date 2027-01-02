# Copy & Tone of Voice Guide

How spov talks to users in the web app, CLI help, and user-facing docs. Use the terms in [`VOCABULARY.md`](../VOCABULARY.md) alongside these rules.

## Voice

**Plain, calm, direct.** Write the way an experienced engineer writes a clear message to a colleague — never cute, never stiff, never literary.

- **Use natural English, not literal inversions.**
  - Prefer `"Session moved on."` over `"It has gone on."`
  - Prefer `"Nothing waiting for you."` over `"Nobody waits for you."`
  - Prefer `"No messages yet."` over `"Nothing has been said in this session yet."`
  - Prefer `"Subagent not found — showing the main conversation."` over `"This session has no subagent with that id, so this is the main conversation."`
- **Address the user as "you".** Don't distance them from the task when they're driving it.
  - Prefer `"What do you want to work on?"` over `"What should an agent work on?"`
- **Skip obvious instructions.** If a UI control already makes the next step obvious, don't add a sentence explaining it.
  - Omit `"Write it below and the agent starts."` under `"What do you want to work on?"` on the session detail page.
- **Keep short things short.** Don't swap a clear everyday word for a longer formal one (`"show"` beats `"display"` in `"Too long to show here"`).
- **Be honest about state.** Never claim a request succeeded, an agent is idle, or a default is known when the UI hasn't confirmed it yet.
  - `"Interrupt accepted — no turn was running, or a queued message just started one."`
  - `"Reconnecting — list may be out of date"`

## Spelling & conventions

- **British English** in the web app and API descriptions (matching `/settings/organisation/`, `organisation`, `cancelled`, `summarise`, `colour`, `behaviour`, `licence`).
  - Short inline tags may abbreviate `organisation` to `org` (e.g., `App token, org`).
- **Sentence case** for headings, labels, buttons, tooltips, and status chips (`"Start a job"`, `"Conversation outline"`, `"Needs permission"`). Keep proper nouns and product names as styled (`spov`, `OpenCode`, `GitHub`, `GitLab`, `Forgejo`, `Gitea`, `Modal`).
- **No unnecessary articles** in short navigation labels and tooltips:
  - `"Back to sessions"` not `"Back to the sessions"`
  - `"Show other sessions"` not `"Show the other sessions"`
  - `"Show details"` not `"Show the details"`
  - `"Open conversation"` not `"Open the conversation"`
- **Ellipsis (`…`)** for in-progress states and actions that open further input (`"Starting…"`, `"Loading repositories…"`, `"Use a custom model…"`).
- **Punctuation.**
  - Complete sentences end with a full stop (`"List may be out of date."`).
  - Short labels, status chips, headings, and button text omit the full stop (`"Your turn"`, `"Needs permission"`, `"Session ended"`).
  - Use em-dashes (`—`) sparingly to join a short status with its explanation (`"Not sent — the session ended first:"`).

## UI-specific patterns

- **Loading states:** Say `"Loading <noun>…"` consistently — don't mix `"Reading repositories…"` and `"Loading repositories…"`.
- **Empty states:** Keep them short and matter-of-fact (`"No messages yet."`, `"No jobs yet."`, `"Nothing waiting for you."`).
- **Waiting states:** Use `"waiting for you"` consistently, never `"waiting on you"` or `"waits for you"`.
- **Errors & refusals:** Say what failed and what the user can do next, without blaming the browser or lecturing.
  - Prefer `"Can't pass your prompt in this browser. Use “More options” to start the session and type it there."` over `"This browser does not let the page hand the text over. Start the session with “More options” and write it there."`
  - Show server error messages verbatim through `<Problem>` instead of inventing replacement text.
- **Confirmation prompts:** State what ends and what could be lost, plainly, before the user confirms (`"End this session? Its sandbox is terminated, and anything not pushed is lost."`).
