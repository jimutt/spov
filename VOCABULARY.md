# Domain Vocabulary

Shared definitions for spov's core terms. Keep this document small and focused on words that are easy to misuse or confuse across the web app, CLI, and docs. For tone and mechanics, see [`docs/style-guide.md`](docs/style-guide.md).

| Term | Meaning in spov | Avoid / distinguish from |
|---|---|---|
| **Session** | The durable record of a piece of work (its title, state, repos, conversation, and event log). A session can outlive a sandbox and be resumed. | Don't use "session" to mean the running VM — that's a **sandbox**. |
| **Sandbox** | The on-demand Modal container where OpenCode runs a session or job. Stopping or terminating a sandbox does not delete the session. | Don't call it "machine", "box", or "session" when talking about booting, timeouts, or idle stops (`"Sandbox starting"`, `"Sandbox stops at 14:30"`). |
| **Run** | One sandbox lifetime of a session. A resumed session starts a new run while keeping the same session record. | Distinct from a **turn** (one exchange with the agent inside a run). |
| **Job** | An unattended, goal-driven run managed by the supervisor (kinds: Pull request, Report, Sync). Every job runs inside a session, with a wall-clock limit and a verdict at the end. | Don't call an interactive session a "job", and don't invent a separate "job page" concept — jobs live on their session page. |
| **Agent** | The OpenCode assistant doing the work inside a session. | Don't say "the bot", "the AI", or "the model" when referring to the assistant acting on the workspace. |
| **Subagent** | A child conversation spawned by an agent to handle a delegated subtask. Read-only in the web app; messages go to the main conversation. | Don't confuse with a separate **session**. |
| **Turn** | One cycle of the agent reading user input and running steps until it finishes, fails, or is interrupted. | Distinct from a **run** (the sandbox's lifetime). |
| **Prompt** | Text a user writes to start an interactive session or send a message in one. | For unattended jobs, call the instructions the **goal**. |
| **Goal** | The task description given to an unattended **job**. | Distinct from an interactive **prompt**. |
| **Conversation** | The live or recorded dialogue of messages in a session (or subagent). Used in navigation (`"Open conversation"`, `"Conversation outline"`). | Distinct from **transcript** (the full recorded message history read back from storage). |
| **Waiting for you** | Standard phrase for any session or job that needs the user's input before moving forward. | Don't mix with `"waiting on you"` or `"waits for you"`. |
| **Needs permission** / **Needs input** / **Your turn** | The three list statuses for a session that is waiting for you: a permission request, a question form, or an idle finished turn. | Don't use `"Asks permission"` or `"Asks you"`. |
| **Ask** | Internal umbrella term for either a permission request or a question form raised by the agent. In UI copy, prefer the specific label (`"Permission requested"`, `"Question"`). | — |
| **Interrupt** / **Cancel** / **End** | Distinct actions — don't treat them as synonyms:<br>• **Interrupt**: halt the current **turn** (queued messages proceed).<br>• **Cancel**: drop a queued message before it is read, or stop an unfinished **job** without a verdict.<br>• **End**: terminate a live interactive **session**'s sandbox. | Don't use `"Stop"` generically where the specific action matters. |
| **Resume** | Restart a stopped interactive session in a new sandbox (from its snapshot or transcript), or hand a `steered`/`blocked` **job** back to its autonomous loop. | Be clear from context which one is meant. |
| **Repository** | A git repo on a forge (`owner/name`). Shorten to `repo` only where space is genuinely tight. | Don't mix `"project"` and `"repository"`. |
| **Organisation** (`org`) | Shared tenant scope on a hosted deployment (App, people, service accounts, shared routed credentials). Use `organisation` in prose and `org` in compact tags (e.g., `App token, org`). | Don't use US spelling `"organization"` in the web app or API schema. |
