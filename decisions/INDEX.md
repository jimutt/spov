# Decision Log

| ID | Title | Status | Namespace | Tags |
|----|-------|--------|-----------|------|
| DL-320 | Webapp copy style guide, domain vocabulary, and tone-of-voice alignment | accepted | web | copy, tone-of-voice, sessions-list, session-page |
| DL-319 | Select the model in the sessions-page start box | accepted | web | coming-back, sessions-list |
| DL-318 | What the agent does comes in as smoothly as what the reader sends | accepted | web | session-page, motion |
| DL-317 | The conversation shows that the agent works, from the moment a message is sent | accepted | web | session-page, motion |
| DL-316 | The panel of other sessions shows five stopped ones until asked for more | accepted | web | session-page, attention |
| DL-315 | The session page connects parts that each hold one concern | accepted | web | session-page, structure |
| DL-314 | A session can be started by typing its task on the sessions page | accepted | web | coming-back, sessions-list |
| DL-313 | A long conversation can be folded into its outline | accepted | web | coming-back, session-page |
| DL-312 | A session says what happened since the reader left it, and where they were | accepted | web | coming-back, session-page |
| DL-311 | Tool calls, sheets and questions grow out of what was pressed | accepted | web | motion |
| DL-310 | A sent message travels from the composer to its place | accepted | web | motion, composer |
| DL-309 | The web app moves by one small set of lengths, one curve and six rules | accepted | web | motion |
| DL-308 | The sessions that wait can be gone through one at a time | accepted | web | know-who-needs-you, mobile |
| DL-307 | The session page has the other sessions beside it, live only in the tab being looked at | accepted | web | know-who-needs-you, session-page |
| DL-306 | The sessions page opens with the sessions that wait for the reader, answered there | accepted | web | know-who-needs-you, sessions-list |
| DL-305 | The sessions listing says whether a running session works, asks, or waits for its owner | accepted | server | know-who-needs-you, sessions |
| DL-304 | A page about to be opened is prepared by the browser | accepted | web | instant-switching, performance |
| DL-303 | Moving between pages is animated by the browser, and the phone goes back through its history | accepted | web | instant-switching, motion |
| DL-302 | A page is filled in its first frame from what the tab already read | accepted | web | instant-switching, performance |
| DL-301 | A sent message and an opened run no longer move the page | accepted | web | steady-ground, session-page, transcript |
| DL-300 | Buttons answer a press, and a list is drawn in its shape before it is known | accepted | web | steady-ground, motion, lists |
| DL-299 | From lg the session page has a bar of its own, and its details fold away | accepted | web | steady-ground, session-page, layout |
| DL-298 | The composer is docked at the foot of the window at every width | accepted | web | steady-ground, session-page, composer |
| DL-297 | The launch forms show the kept repository list first and swap in the fresh one | accepted | web | repos, repo-cache |
| DL-296 | The plugin keeps the repository list across restarts, and shell completion takes an older one | accepted | cli | repos, repo-cache, desktop-plugin |
| DL-295 | A kept repository listing may be answered at once, up to a day old, while it is read again | accepted | server | repos, repo-cache |
| DL-294 | GitHub's repository pages are read several at a time | accepted | git | repos, repo-cache |
| DL-293 | Send this project brings the conversation along unless its box is unticked, and Bring back stays code only | accepted | cli | carry-conversation, desktop-plugin, desktop-app |
| DL-292 | spov fly --conversation takes an OpenCode export | accepted | cli | carry-conversation, desktop-plugin |
| DL-291 | A launch may carry a conversation from another OpenCode, imported before the session runs | accepted | server | carry-conversation, opencode, recorder, limits |
| DL-290 | New sandbox in the desktop plugin is a searchable list to choose several repositories from | accepted | cli | desktop-plugin, desktop-app |
| DL-289 | spov repos lists the repositories a launch from here can reach | accepted | cli | desktop-plugin, command-surface |
| DL-288 | A report preview copies its Markdown source to the clipboard | accepted | web | web, reports, deliverables, clipboard |
| DL-287 | The desktop plugin shows the spov mark, and a pill above a sandbox's composer | accepted | cli | desktop-plugin, desktop-app |
| DL-286 | The desktop app is found on macOS as it is built there, with its plugins in the Library folder | accepted | cli | desktop-app, desktop-plugin |
| DL-285 | The desktop plugin ships in the spov binary and is installed by a command | accepted | cli | desktop-plugin, desktop-app |
| DL-284 | The plugin's sandbox list, and when it asks spov for it | accepted | cli | desktop-plugin, desktop-app |
| DL-283 | Send this project launches the checkout the app shows, and Bring back lands the work there | accepted | cli | desktop-plugin, desktop-app |
| DL-282 | The plugin reaches a sandbox through spov attach --serve, only while a tab shows it | accepted | cli | desktop-plugin, desktop-app |
| DL-281 | A plugin shows spov inside the user's own OpenCode app, as a thin window onto the CLI | accepted | cli | desktop-plugin, desktop-app |
| DL-280 | The --desktop flag is shown, and warns where the app was not checked | accepted | cli | desktop-app, cli |
| DL-279 | Files downloaded in the desktop app go to the user's own Downloads folder | accepted | cli | desktop-app, cli |
| DL-278 | The composer's plus grows into a speech bubble holding its choices, Send is the size of the plus, and the options panel slides open | accepted | web | web, composer, image-attachments, phone |
| DL-277 | The desktop app is given an address it takes for another computer's | accepted | cli | desktop-app, security |
| DL-272 | The --desktop flag stays hidden until remote files work | superseded | cli | desktop-app, cli |
| DL-271 | spov runs the desktop app in reusable profiles of its own | accepted | cli | desktop-app, cli |
| DL-270 | The desktop app is found by what it says it is, and its version only ever warns | accepted | opencode | desktop-app, versions |
| DL-269 | The server opens the conversation the desktop app joins | accepted | server | desktop-app, api |
| DL-268 | The --desktop flag opens the OpenCode desktop app on a session, and closing the app ends it as quitting the TUI does | accepted | cli | desktop-app, cli |
| DL-267 | A turn that ended because a person refused a call is not a turn they stopped | accepted | jobs | jobs, steering, interrupt, opencode-2-5 |
| DL-266 | The contract validator reads a class lookahead in a pattern through its RE2 equivalent | accepted | opencode | opencode, contract, opencode-2-6 |
| DL-265 | The composer's working-subagents status opens a list of them, each linking to its own view | accepted | web | web, composer, subagents |
| DL-264 | The skill list names each skill's repository, and the browser's list shows it only when there are several | accepted | web | multi-repo-skills |
| DL-263 | A server plugin discovers sibling repository skills in /workspace and names each by its repository | accepted | opencode | multi-repo-skills |
| DL-262 | Compaction events and stored summaries render as quiet timeline entries | accepted | web | compact-command |
| DL-261 | The composer offers /compact in its slash menu and dispatches compaction | accepted | web | compact-command |
| DL-260 | POST /api/v1/sessions/{ref}/compact relays manual compaction to the sandbox | accepted | server | compact-command |
| DL-259 | A sandbox's egress reaches Modal as a route-based OutboundPolicy, and its sandboxes stay on the V2 backend, from Modal Go SDK 0.12.0 | accepted | sandbox | sandbox, egress, security, modal |
| DL-258 | spov init grades the OpenCode client against the pin and installs the pinned one | accepted | cli | command-surface, init |
| DL-257 | Every resource group lists with ls | accepted | cli | command-surface, naming |
| DL-256 | Tab completion covers models, repositories, credentials and fixed choices | accepted | cli | command-surface, completion |
| DL-255 | spov login --server saves the server it signed in to | accepted | cli | command-surface, login, config |
| DL-254 | spov resume takes the launch flags fly has | accepted | cli | command-surface, flags |
| DL-253 | A removal of stored state, or an act on many, asks first | accepted | cli | command-surface, confirmation |
| DL-252 | One form for times and durations in the CLI | accepted | cli | command-surface, formatting |
| DL-251 | The words of the command surface: missing arguments, job references and messages | accepted | cli | command-surface, messages |
| DL-250 | spov ls and spov jobs show titles | accepted | cli | command-surface, tables |
| DL-249 | The root help groups the commands and says where to start | accepted | cli | command-surface, help |
| DL-248 | spov resume and attach's wait for a starting session use the launch view | accepted | cli | cli-exit-experience, launch-view |
| DL-247 | A local server stays up while a live interactive session exists | accepted | server | cli-exit-experience, local-server |
| DL-246 | A session stopped under the TUI says what did not happen and how to get the work back | accepted | cli | cli-exit-experience |
| DL-245 | Launch notes are warnings or information; warnings are counted in the view, shown before OpenCode opens with a short pause, and repeated at the end | accepted | cli | cli-exit-experience, launch-view |
| DL-244 | The sync-back and the stop show one updating progress line on a terminal | accepted | cli | cli-exit-experience |
| DL-243 | A sync-back says where the work landed, why, and the one next step that fits; a failure leads with its cause | accepted | cli | cli-exit-experience, sync |
| DL-242 | A session ends in the terminal with one closing block: what ran, what came back, and what is kept | accepted | cli | cli-exit-experience |
| DL-241 | A local server that exits as it starts is reported at once with what it logged | accepted | cli | cli-robustness, local-server |
| DL-240 | fly and resume check the local OpenCode client before any sandbox starts | accepted | cli | cli-robustness, opencode |
| DL-239 | A hangup unwinds a command like Ctrl-C, a second signal ends the process, and an interrupt before the handover terminates the sandbox | accepted | cli | cli-robustness, signals |
| DL-238 | A CLI never stops a local server that a newer spov started after it, and says spov was updated | accepted | cli | cli-robustness, local-server |
| DL-237 | A sync-back that cannot land in place lands on spov/<session name>, and never moves a branch off commits it does not carry | accepted | cli | cli-robustness, sync |
| DL-236 | The session page keeps an expired report listed and says when it expired, with no preview or download | accepted | web | report-file-retention, jobs, deliverables |
| DL-235 | A job says when its files expired, the file endpoint answers 410 for an expired file, and spov jobs report says so | accepted | server | report-file-retention, jobs, api, cli |
| DL-234 | A finished job's collected files are deleted after reports.retention, off by default, by a pass where the reconciler runs | accepted | server | report-file-retention, retention, config, jobs |
| DL-233 | Session list shows snapshot expiry only when soon discarded, resume dividers suppress redundant time dividers, and composer draft images open full-size | accepted | web | web-polish, sessions, transcript, composer, image-attachments |
| DL-232 | Sessions navigation highlights /sessions/new/, New session warns on an unrunnable default model, and loading and empty states are consistent | accepted | web | web-polish, navigation, forms, settings |
| DL-231 | The model picker fits narrow screens, opens upward in the composer, and shows Loading while fetching | accepted | web | web-polish, composer, models, phone-layout |
| DL-230 | Every destructive action in Settings uses inline ConfirmAct instead of window.confirm | accepted | web | web-polish, settings, confirm |
| DL-229 | An interactive session shows its composer while starting and sends a queued message once running | accepted | web | web-polish, session-page, composer, resume |
| DL-228 | Settings copy matches its sub-page layout, and the Credentials page refreshes when OpenCode changes | accepted | web | web-polish, settings, copy, credentials |
| DL-227 | A resume is drawn as a quiet divider, not a seam | accepted | web | web, transcript, resume |
| DL-226 | A resumed session says it is resuming under its transcript while its sandbox starts | accepted | web | session-page, resume |
| DL-225 | The Credentials page stores a credential through a picker of its targets | accepted | web | credential-picker, credentials, settings |
| DL-224 | A credential target says when the server already provides one | accepted | server | credential-picker, credentials |
| DL-223 | A credential is stored only for a listed target | accepted | server | credential-picker, credentials |
| DL-222 | The credentials listing names every target a credential can be stored for | accepted | server | credential-picker, credentials |
| DL-221 | The interface explains only what a reader of similar tools would not know | accepted | web | web, design, copy |
| DL-220 | The header names Sessions, Jobs, Schedules, Usage and Settings | accepted | web | web, navigation, schedules |
| DL-219 | Settings is a set of sub-pages under a side navigation, Access tokens among them | accepted | web | web, settings, navigation |
| DL-218 | A job's session is found by any ref: the job filter resolves it, and job-<id> resolves through its job | accepted | server | jobs, schedules, session-ref |
| DL-217 | An idle stop is said as a quiet note on the page and in the CLI, with Resume offered as for any stop | accepted | web | idle-stop |
| DL-216 | The attached CLI's heartbeat also reaches spov, so reading in the TUI keeps a session alive | accepted | cli | idle-stop, attach |
| DL-215 | What counts as a session's activity: a person's acts, the agent's work, an attach and its heartbeat, never a reader | accepted | server | idle-stop, idle-clock |
| DL-214 | spov stops an idle interactive session on its own clock | accepted | server | idle-stop, idle-clock, reconciler |
| DL-213 | Modal SDK 0.11: a deleted image's name may still boot, so the registry alone says an image exists | accepted | server | images, modal, sdk |
| DL-212 | A message that attached a skill shows it, its instructions folded | accepted | web | skills |
| DL-211 | The composer offers skills after a slash at the start of a message | accepted | web | skills |
| DL-210 | A message can attach skills, relayed on the prompt route like any message | accepted | server | skills |
| DL-209 | The skill list is a live read spov proxies when someone asks, never stored | accepted | server | skills |
| DL-208 | The composer is one rounded container at every width, with its toolbar always shown from md | accepted | web | image-attachments, web, composer |
| DL-207 | The composer attaches images through a small round plus beside the model chip, by paste and by drop, and warns when the model may not read them | accepted | web | image-attachments, web, composer, phone |
| DL-206 | A message names its attachments, and the page shows the images it sent while it is open and a chip otherwise | accepted | web | image-attachments, web, security |
| DL-205 | The recorder reads frames and message pages that carry attachments, and keeps none of their bytes | accepted | server | image-attachments, recorder, limits |
| DL-204 | A message may carry images, sent to OpenCode as data: URLs in the prompt's files | accepted | server | image-attachments, steering, messages, limits |
| DL-203 | Ending a session asks what a resume would bring back | accepted | web | resume, web, sessions |
| DL-202 | The browser's job form offers the pull-request policy on a pr job | accepted | web | pull-request, jobs, web |
| DL-201 | spov update settles its local server before the swap, and asks before replacing one with live sessions | accepted | cli | self-update |
| DL-200 | The new binary finishes its own update: its OpenCode client, the sandbox image and the local server | accepted | cli | self-update |
| DL-199 | spov update verifies the release's signature with sigstore-go, then its checksum, and swaps the binary atomically | accepted | cli | self-update |
| DL-198 | The CLI checks for a newer release once a day and says so in one line, unless the user file turns it off | accepted | cli | self-update |
| DL-197 | spov builds on Go 1.27, the floor sigstore-go v1.4 sets | accepted | server | self-update, toolchain |
| DL-196 | spov jobs schedule manages schedules from the CLI | accepted | cli | scheduled-jobs |
| DL-195 | The browser manages schedules on a /schedules page with the job form and a cadence picker | accepted | web | scheduled-jobs |
| DL-194 | Schedules are served under /api/v1/schedules, walled per owner like jobs | accepted | server | scheduled-jobs |
| DL-193 | A due slot is skipped while its schedule is busy or at the job limit, and three failed fires in a row pause the schedule | accepted | jobs | scheduled-jobs |
| DL-192 | Schedules fire from the reconciler replica, each slot once, through the job create path | accepted | jobs | scheduled-jobs |
| DL-191 | A schedule is a stored job request with a cron cadence, at most hourly | accepted | jobs | scheduled-jobs |
| DL-190 | spov fly and spov jobs create take --reasoning | accepted | cli | reasoning-before-launch |
| DL-189 | The job, session and Settings forms offer the chosen model's reasoning modes | accepted | web | reasoning-before-launch |
| DL-188 | A conversation opens on its mode only when its sandbox offers it, and otherwise on the model's default with a note | accepted | server | reasoning-before-launch |
| DL-187 | The model list offers each model's reasoning modes, and a launch's own mode is checked against them | accepted | server | reasoning-before-launch |
| DL-186 | The newest reasoning modes a sandbox reported are kept for its organisation and pin | accepted | server | reasoning-before-launch |
| DL-185 | The pinned build's reasoning modes are recorded with the pin | accepted | opencode | reasoning-before-launch |
| DL-184 | A job's sandbox turns OpenCode's automations off | accepted | opencode | jobs, opencode-2.4, automations |
| DL-183 | Re-read a model list the sandbox has not built yet | accepted | server | models, recorder, opencode-2.4 |
| DL-182 | A job's loop waits for its own background shell commands as it waits for its subagents | accepted | jobs | opencode-2-3, jobs, plugin, completion |
| DL-181 | A thought with no words is neither drawn nor counted | accepted | web | session-page, transcript |
| DL-180 | A synthetic message OpenCode added is named by the server and drawn folded in every session, a shell result as one line | accepted | web | session-page, transcript, opencode-2-3 |
| DL-179 | The browser's repository picker draws no note on a public repository a fine-grained token may only read | accepted | web | repo-picker, github-access, wording |
| DL-178 | The CLI spools a sync archive to disk and lands it from files | accepted | cli | sync-streaming, sync, cli |
| DL-177 | A sync-back carries up to 1 GiB, and the seed keeps its 16 MiB | accepted | git | sync-streaming, sync, limits |
| DL-176 | Sync-back is a streamed archive on its own routes, and the JSON export stays for older clients | accepted | server | sync-streaming, sync, api, limits |
| DL-175 | A sandbox exec can stream its stdout to a writer under a byte bound | accepted | sandbox | sync-streaming, sandbox, exec, limits |
| DL-174 | A session that starts inside a repository lists spov's guide in its OpenCode config | accepted | opencode | workspace, landing |
| DL-173 | In a session without a job, a synthetic message is drawn as added by OpenCode or a plugin, folded | accepted | web | session-page, transcript, plugins |
| DL-172 | A session with plugins reaches the npm registry under the agent egress preset | accepted | sandbox | egress, plugins |
| DL-171 | sandbox.plugins adds OpenCode 2 plugins to every sandbox of a launch | accepted | opencode | plugins, config, templates |
| DL-170 | An interactive session with one repository starts inside it | accepted | opencode | workspace, landing, plugins |
| DL-169 | A session's view carries its current run's start, and the page times the sandbox from it | accepted | web | session-page, resume |
| DL-168 | While the agent works, the newest folded run names its latest action | accepted | web | session-page, transcript |
| DL-167 | An opened run is a sheet on a narrow screen, and from lg its summary sticks while the run is on screen | accepted | web | session-page, transcript, phone-layout |
| DL-166 | The agent's stored message is drawn where its text event is, after the reasoning of its own step | accepted | web | session-page, transcript |
| DL-165 | A stopped session keeps the ordinary message box to resume it, and a waiting message says one quiet word | accepted | web | session-page, composer |
| DL-164 | The limit meter's capped row fits a phone and fills in proportion past 24 units | accepted | web | quotas, listings, phone-layout |
| DL-163 | The transcript follows its end with a smooth scroll, because Firefox for Android stops drawing the phone's top bar after an instant one | accepted | web | phone-layout, session-page |
| DL-162 | The default concurrency limits are five sessions and four jobs | accepted | server | quotas, cost |
| DL-161 | A running session's composer offers the model's reasoning modes beside the model, and keeps the chosen mode across a switch when the new model offers it | accepted | web | reasoning-modes, models, session-page |
| DL-160 | A session serves its models' reasoning modes, and its model switch refuses a mode the model does not offer there | accepted | server | reasoning-modes, models |
| DL-159 | The recorder reads which reasoning modes each model offers from the running sandbox, once per run, and keeps them on the session | accepted | server | reasoning-modes, models |
| DL-158 | An opened run draws thoughts whole and readable, and each tool call opens on its own press | accepted | web | session-page, transcript |
| DL-157 | The page of spov sign-in tokens is called Access tokens and points to where session credentials live | accepted | web | settings, wording |
| DL-156 | A create form leaves for the new session by replacing itself in the history | accepted | web | session-page, navigation |
| DL-155 | The composer keeps its focus through a send and a jump to the end, and a drag of the conversation closes the keyboard | accepted | web | phone-layout, session-page |
| DL-154 | On a phone the composer sits at the foot of the screen, and a new session says it is starting, then asks what to work on | accepted | web | phone-layout, session-page |
| DL-153 | The light theme is a bright warm paper with white raised surfaces, and a hover darkens | accepted | web | web, theme, palette |
| DL-152 | spov init is styled on a colour terminal and plain elsewhere, with the same lines either way | accepted | cli | cli, init |
| DL-151 | The session list and the session page lead with the title when there is one | accepted | web | session-titles, web, layout, sessions |
| DL-150 | The prep pass gives a job its title | accepted | jobs | session-titles, jobs, prep |
| DL-149 | A session has a title: OpenCode's for its main conversation, else its job's | accepted | server | session-titles, sessions, jobs, api |
| DL-148 | A session's preview is the newest thing a person or the agent said | accepted | server | web, sessions, store |
| DL-147 | The session list leads with the repository at every width | accepted | web | web, layout, sessions |
| DL-146 | The job plugin's tools stop when OpenCode aborts their call, and an aborted completion is withdrawn | accepted | opencode | opencode-2-3, opencode, plugin, completion |
| DL-145 | Event frames in tests and probes are checked against the schemas the pinned OpenCode publishes | accepted | opencode | opencode-2-3, opencode, contract |
| DL-144 | Every subagent call is a background call, and the session page says when only subagents are working | accepted | web | opencode-2-3, web, subagents |
| DL-143 | A job ends whatever subagents still run, and its loop waits for a running subagent instead of continuing | accepted | jobs | opencode-2-3, jobs, plugin, subagents, completion |
| DL-142 | Administrators manage service accounts on the Settings page | accepted | web | service-accounts, settings, admin, tokens |
| DL-141 | A service account's tokens are issued and revoked by an admin | accepted | server | pipeline-jobs, service-accounts, auth, tokens, admin |
| DL-140 | Service accounts: an admin-created account with no sign-in | accepted | server | pipeline-jobs, service-accounts, auth, admin, access |
| DL-139 | The proxy refuses the REST merge of a pull request for a GitHub App token too | accepted | sandbox | pipeline-jobs, proxy, github, credentials |
| DL-138 | A job can skip the prep pass | accepted | jobs | pipeline-jobs, jobs, prep |
| DL-137 | A pr job can leave the branch and the pull request to its goal | accepted | jobs | pipeline-jobs, jobs, pull-request, plugin |
| DL-136 | The CLI runs git without the checkout hooks, lists what a sync-back changed, prints agent text safely, and the installer validates versions | accepted | cli | cli, sync, security, installer |
| DL-135 | A group of small hardening fixes in the server and the credential proxy | accepted | server | security, server, proxy, auth |
| DL-134 | Image builds are limited per user, and the repository listing is cached for a minute | accepted | server | images, quota, security, repos |
| DL-133 | Request limits: sign-ins per address and per replica, and each user's rate, creates, streams and requests in progress | accepted | server | security, limits, api, auth |
| DL-132 | Removing a person from the allowlist ends their sessions and jobs, revokes their CLI tokens and deletes their credentials | accepted | server | auth, allowlist, offboarding, security |
| DL-131 | One session stores a bounded number of conversations and a bounded size of history, and the verdict holds a bounded size | accepted | server | recorder, storage, security, limits |
| DL-130 | An exec reads a bounded amount of a sandbox program's output, and more is an error | accepted | sandbox | sandbox, exec, security, limits |
| DL-129 | Administrators manage the allowlist on the Settings page | accepted | web | allowlist, settings, admin, access |
| DL-128 | An allowlist entry names an e-mail address or a GitHub account, and a user is the GitHub account, not the address | accepted | server | auth, login, allowlist, access |
| DL-127 | The session store holds a hash of a browser session token, never the token | accepted | server | auth, login, security |
| DL-126 | Sync-back writes only what git status would show, and never lands in place over a hooks directory | accepted | cli | sync, security, cli |
| DL-125 | Getting started is install, spov init, spov fly, and a launch that finds nothing configured points at init | accepted | cli | init, onboarding, docs |
| DL-124 | spov init fixes a missing step only after asking: it writes the GitHub platform, opts into gh, stores a model key, and runs sign-ins and the image build | accepted | cli | init, onboarding, cli, credentials |
| DL-123 | spov init is a re-runnable checklist that gets a local setup ready, GitHub through gh first | accepted | cli | init, onboarding, cli |
| DL-122 | The CLI names a template with --template or the user file, never a project file, and lists and removes them | accepted | cli | sandbox-templates, cli, config |
| DL-121 | Settings has a Sandbox templates section, and both launch forms pick a template, None by default | accepted | web | sandbox-templates, web, settings |
| DL-120 | A launch that names a template takes its settings under the launch's own, and the session records what was resolved | accepted | server | sandbox-templates, sessions, jobs, credentials |
| DL-119 | A sandbox template is a personal, named set of sandbox settings kept by the server | accepted | server | sandbox-templates, config, api |
| DL-118 | Routed credentials are added and replaced from the Settings page, an admin's for the organisation too | accepted | web | sandbox-templates, routed-credentials, credentials, web |
| DL-117 | On a phone the composer is one container: the text over a toolbar holding the model chip and a small Send, folded to one row while idle | accepted | web | web, phone, composer |
| DL-116 | The interface calls the figure sandbox cost, shows it only beside the sandbox, and keeps model token cost visibly untracked | accepted | web | web, cost, usage, sessions |
| DL-115 | A session's last-message preview comes from its root conversations, never from a subagent | accepted | server | subagents |
| DL-114 | Only the job's own conversation can be a person's: the supervisor reads takeovers, withdrawals and the verdict's "a person wrote" from it alone | accepted | jobs | subagents |
| DL-113 | A subagent opens in its own read-only view on the session page, with a way back, its siblings and a list in the sidebar | accepted | web | subagents |
| DL-112 | A subagent is one card in its parent's transcript: its call, state and latest action, opened inline, with asks kept in view | accepted | web | subagents |
| DL-111 | The main transcript draws the root conversation only, and a subagent never speaks as the reader | accepted | web | subagents |
| DL-110 | A conversation records its parent, read from OpenCode when the recorder first sees it, and the wire says which conversations are subagents | accepted | server | subagents |
| DL-109 | An unnamed send steers into the session's oldest conversation | accepted | server | steering, conversations, subagent |
| DL-108 | The workspace guide says that a refused forge command is not an expired token | accepted | opencode | gh-pat-reads, workspace, credentials |
| DL-107 | A GitHub PAT also gets its credential on read-only Actions, releases and search | accepted | sandbox | gh-pat-reads, credentials, proxy |
| DL-106 | On a phone the header is one bar, a session is known by its repository, and the session page keeps its title and composer on screen | accepted | web | web, mobile, layout, composer, jobs |
| DL-105 | Deployment guides orient around the prebuilt release image, with a shipped server user file and a single-operator path | accepted | server | deployment, hosted, docs |
| DL-104 | spov resume syncs a synced session back on exit, and keeps it running outside its checkout | accepted | cli | sync, resume |
| DL-103 | spov jobs wait blocks until a job finishes and exits by its outcome | accepted | cli | sync-jobs, jobs, cli, orchestration |
| DL-102 | A sync job's state is exported over the API, and applied or released by the CLI | accepted | jobs | sync-jobs, jobs, sync, api |
| DL-101 | A sync job is stopped and judged on its live sandbox, finishes, and holds the sandbox for a bounded time | accepted | jobs | sync-jobs, jobs, sync, gates |
| DL-100 | A sync job starts from the local checkout and leaves its work in the repository | accepted | jobs | sync-jobs, jobs, sync |
| DL-099 | The README is for a first-time user; building from source lives in docs/development.md | accepted | cli | docs, onboarding, distribution |
| DL-098 | A transcript resume of a synced session is seeded from a bundle the CLI sends, else from the default branch | accepted | server | sync, resume |
| DL-097 | A user environment variable may not set what spov itself sets or relies on, and is bounded | accepted | sandbox | sandbox-env, sandbox, security |
| DL-096 | A session takes non-secret environment variables from sandbox.env and --env | accepted | server | sandbox-env, config, sandbox |
| DL-095 | A plain spov fly in a git checkout launches that repository, synced | accepted | cli | sync, fly, onboarding, config |
| DL-093 | A local server prunes a stopped session's history 30 days after it stopped, configurable, and never while its snapshot is kept | accepted | server | local-history, retention, config |
| DL-092 | The local journal is a directory per session: session.json rewritten whole, and transcript.jsonl appended record by record | accepted | server | local-history, store, format |
| DL-091 | A local server keeps its sessions in a journal on disk, with the memory store as its engine | accepted | server | local-history, store, local-mode, snapshot-resume |
| DL-090 | Resume is offered on a stopped session's page, in its composer, by spov resume and by spov attach, worded for what will come back | accepted | web | snapshot-resume, web, cli, composer, attach |
| DL-089 | Without a snapshot, a resume clones as at launch and imports each conversation from the store | accepted | server | snapshot-resume, recorder, opencode, store |
| DL-088 | A resume boots from the newest run's exit snapshot, waiting for one still being taken, and the entrypoint takes up the restored workspace | accepted | opencode | snapshot-resume, entrypoint, sandbox |
| DL-087 | Resume reopens a stopped interactive session in a new sandbox, with its settings as launched and only the timeout to change | accepted | server | snapshot-resume, sessions, lifecycle, credentials |
| DL-086 | Snapshot retention, a per-user cap and an off switch are deployment config, and a daily pass prunes past them | accepted | server | snapshot-resume, config, images, cost |
| DL-085 | Each sandbox of a session is a run, and its exit snapshot is collected after it ends | accepted | server | snapshot-resume, store, reconciler, cost |
| DL-084 | An interactive sandbox is created with an exit snapshot when the proxy holds its secrets | accepted | sandbox | snapshot-resume, sandbox, modal, lifecycle |
| DL-083 | A local server can use the gh CLI's own login, opted into once and read again at each launch, and never on a hosted server | accepted | cli | distribution, credentials, gh, local |
| DL-082 | Each release publishes a signed multi-architecture server image to ghcr.io, and the deployment examples pin it by digest | accepted | server | distribution, deployment, image, supply-chain |
| DL-081 | A Homebrew tap carries a cask that goreleaser writes on each published release | accepted | cli | distribution, homebrew |
| DL-080 | install.sh is the headline install: a release asset that verifies before it unpacks, installs to ~/.local/bin, and can fetch the pinned OpenCode | accepted | cli | distribution, install, security |
| DL-079 | A release is built by goreleaser from a tag, its checksums signed keylessly and its archives attested, and it refuses a binary without the web app or the proxy | accepted | server | distribution, release, security, supply-chain |
| DL-078 | A forge token also reads its forge's package registry, for the session's own namespaces | accepted | git | routed-credentials, git, credentials, proxy, packages |
| DL-077 | A server without the proxy refuses to attach a routed credential, and the session page names each one with its hosts | accepted | server | routed-credentials, credentials, security, web |
| DL-076 | Presets for npm, Maven, NuGet and PyPI fill in a routed credential's scheme and write the client's config, and Java trusts the sandbox's CA | accepted | sandbox | routed-credentials, sandbox, presets, toolchain |
| DL-075 | Every session gets the routed credentials it can by default, narrowed by the credential, the project file or the launch, with a default of its own for jobs | accepted | server | routed-credentials, credentials, config, jobs |
| DL-074 | An admin defines the organisation's routed credentials, sealed under the organisation's AAD and audited | accepted | server | routed-credentials, credentials, admin, security |
| DL-073 | A user stores a routed credential with spov credentials add, sealed with its route when hosted and in the keyring with an index file locally | accepted | server | routed-credentials, credentials, security, cli |
| DL-072 | A routed credential is a secret plus a route, and the proxy sidecar sets it only on the route's hosts and paths | accepted | sandbox | routed-credentials, sandbox, proxy, credentials, security |
| DL-071 | A long session costs no scan in the memory store, and its transcript and log are gzipped | accepted | server | server, store, performance, compression |
| DL-070 | The transcript draws a window of its newest 200 blocks, and the tail latch releases only when the reader scrolls up | accepted | web | web, transcript, performance, tail |
| DL-069 | The recorder reads a conversation's messages page by page, newest first, until a page changes nothing in the store | accepted | server | server, recorder |
| DL-068 | A launch carries the user's extra egress domains, bounded, beside the server's | accepted | sandbox | sandbox, egress, config |
| DL-067 | A bad Modal environment on a by-name sandbox lookup is an error, not a missing sandbox | accepted | sandbox | sandbox, modal |
| DL-066 | A synced launch whose checkout matches several platforms is an error | accepted | cli | cli, sync, platforms |
| DL-065 | The connect-token mint limit is exact across replicas | accepted | server | server, connect, postgres |
| DL-064 | A local server listens only on loopback, whatever --listen says | accepted | server | server, local, security |
| DL-063 | Agent-written Markdown is rendered through one sanitised renderer, and a report may show its own collected images | accepted | web | web, markdown, security |
| DL-062 | Settings is a page of independent sections that seed from the profile and clear a setting by sending an empty value | accepted | web | web, settings |
| DL-061 | Jobs and sessions can be started from the browser, through the CLI's own endpoints and with guards against spending twice | accepted | web | web, forms, jobs |
| DL-060 | The sessions and jobs pages are tables of state, show both limits as the server counts them, mark a partial success, and list fifty rows at a time | accepted | web | web, listings, jobs |
| DL-059 | The composer sends for the agent's next step, keeps Interrupt and Resume outside its form, and echoes a message by its id | accepted | web | web, composer, steering |
| DL-058 | The transcript is one timeline of stored messages and events, read once and resumed by cursor, drawing work rather than plumbing | accepted | web | web, transcript, live-read |
| DL-057 | A session's page shows its job in the sidebar, follows the tail as a latch, and offers Cancel and End behind a second press | accepted | web | web, session-page, jobs |
| DL-056 | The web app's design: bundled Atkinson faces, one job per colour at AA in both themes, a state as mark, colour and word, and plain copy | accepted | web | web, design, accessibility |
| DL-055 | The web app is Astro with Svelte 5 islands, embedded in the binary, and reads the API through one data layer | accepted | web | web, stack, embedding |
| DL-054 | Steered means a held loop, and Resume, or an answered permission on a blocked job, releases it | accepted | jobs | jobs, steering, resume |
| DL-053 | Interrupting a job's turn is a sandbox call plus a marker, reads a pending message at once, and holds the loop | accepted | jobs | jobs, steering, interrupt |
| DL-052 | A person's message takes a job over when it is delivered, unless it says to continue, and the plugin holds its loop | accepted | jobs | jobs, steering, plugin |
| DL-051 | A job's deliverables are recorded pull requests and collected reports, checked by spov and stored apart from the job row | accepted | jobs | jobs, deliverables, reports, pull-requests |
| DL-050 | A finished job is judged on three gates, the check, the deliverable and conduct, and never on its own claim | accepted | jobs | jobs, verdict, gates |
| DL-049 | A job's unattended time is one wall-clock allowance, and reaching it ends the run and judges what exists | accepted | jobs | jobs, wall-clock, budgets |
| DL-048 | A run ends on a signal the plugin sends, the completion tool, a stop marker or bounded failures, never on silence | accepted | jobs | jobs, completion, plugin |
| DL-047 | One model pass in the control plane prepares a job's goal, may propose a check, and never fails the job | accepted | jobs | jobs, prep, llm |
| DL-046 | The supervisor is a River worker in internal/jobs that learns everything from the store, never from the sandbox | accepted | jobs | jobs, supervisor, river |
| DL-045 | A job is a row with its own session and quota, carried through a state machine that only the supervisor writes | accepted | jobs | jobs, state-machine |
| DL-044 | A git author is resolved at launch and set in the sandbox, and a missing one only warns | accepted | git | git, identity |
| DL-043 | A sandbox's git credential reaches the session's repositories or, by choice, all of them, and is checked before launch and named on the page | accepted | git | git, credentials, security |
| DL-042 | A launch resolves each platform to a personal or shared credential tier, records it, and every later step uses only that tier | accepted | git | git, credentials, github-app, tiers |
| DL-041 | Four forge kinds sit behind one platform interface, with namespace paths, credential checks and a tested matrix | accepted | git | git, forges, github, forgejo, gitlab |
| DL-040 | A job's permissions are an in-sandbox allowlist per kind: a guardrail on the agent's tool calls, never a boundary | accepted | opencode | opencode, plugin, permissions, security |
| DL-039 | A job's run is continued by one import-free plugin that re-asserts the goal on every request and orients the agent | accepted | opencode | opencode, plugin, jobs |
| DL-038 | Every sandbox gets an OpenCode config file: an interactive one may work across /workspace, and a job's carries no permission keys | accepted | opencode | opencode, config, permissions |
| DL-037 | Every session lands at /workspace, with a generated AGENTS.md, an out directory and a scratchpad that no clone may take | accepted | opencode | opencode, workspace, landing, scratchpad |
| DL-036 | The entrypoint clones safely and in parallel, then starts OpenCode in the foreground with no credential in argv | accepted | opencode | opencode, entrypoint, sandbox |
| DL-035 | One exact OpenCode pin, published by the server, gates the sandbox exactly and the local client by version part, and a bump is checked against the pinned build's API | accepted | opencode | opencode, version, contract |
| DL-034 | Forge tokens and provider keys live in a proxy sidecar that sets them only on allowed hosts and endpoints | accepted | sandbox | sandbox, security, proxy, credentials |
| DL-033 | Add-ons are one curated list resolved to exact versions, installed from pinned sources, started before OpenCode and described to the agent | accepted | sandbox | sandbox, addons, toolchain |
| DL-032 | Sandboxes run a pinned, layered base image with the default toolchain and the forge CLIs, built by an operator command | accepted | sandbox | sandbox, image, toolchain |
| DL-031 | Egress is a required policy reserved open at create, chosen from presets, and it is never what contains a job | accepted | sandbox | sandbox, egress, security |
| DL-030 | A sandbox exposes no ports: the server mints connect tokens, a loopback proxy holds every credential, and the server reuses its own connections | accepted | sandbox | sandbox, security, proxy |
| DL-029 | Modal is reached only through a small Provider interface, and every sandbox is tagged, bounded and ephemeral | accepted | sandbox | sandbox, modal, lifecycle |
| DL-028 | One repository picker merges every platform, as spov's own bubbletea model with fuzzy ranking over the visible row | accepted | cli | cli, tui, picker |
| DL-027 | A session can start from the local branch and sync its work back, opt-in and for one repository | accepted | cli | cli, sync, git |
| DL-026 | Configuration is layered from the user file, the project file and the environment, and a project file cannot say where credentials go | accepted | cli | config |
| DL-025 | spov attach waits until a session can be joined, joins its conversation, and hands over the terminal or the browser | accepted | cli | cli, attach, tui |
| DL-024 | spov fly shows a terminal-only launch view of the steps it can observe, and hands the terminal straight to OpenCode | accepted | cli | cli, tui, launch |
| DL-023 | The command tree: session verbs at the top, a jobs group, one meaning per verb, --json for scripts, and completion from a running server | accepted | cli | cli, commands |
| DL-022 | Each combined scenario is validated in layers, on one harness built from spov serve's own wiring | accepted | server | testing, scenarios |
| DL-021 | The server re-mints a session's GitHub App token while the session is in use, and notes a failed renewal once | accepted | server | git, credentials, renewal |
| DL-020 | A pending ask is read from stored events and answered through the server, allow once or reject, on a card in the transcript | accepted | server | asks, permissions, steering |
| DL-019 | A message to a session goes through the server as a write, and is read at the agent's next step by default | accepted | server | steering, messages |
| DL-018 | Every read path answers from the store, and nothing a reader does keeps a sandbox alive | accepted | server | live-read, sse, idle-clock |
| DL-017 | One leader-run recorder writes each running session's events to the store, and marks a gap only where the durable sequence skips | accepted | server | recorder, store, events |
| DL-016 | The server records the images it publishes, builds a missing add-on variant on demand, and prunes what goes unused | accepted | server | images, sandbox-toolchain |
| DL-015 | The server runs the OpenCode Console sign-in, refreshes the grant only at launch, and the proxy sets its token only on listed paths | accepted | server | opencode-console, credentials |
| DL-014 | A session's model is one field, resolved from the request, the user's default or OpenCode's own, and switchable while it runs | accepted | server | models, sessions |
| DL-013 | The model list is models.dev's over a static provider literal, and a model is checked before a sandbox is bought | accepted | server | models, providers |
| DL-012 | Listings are newest first and paged by an ID cursor, and every live entry is always shown | accepted | server | api, listing, cli |
| DL-011 | Metrics are OpenTelemetry instruments with a closed catalogue, exported only when configured, and shared state is measured once | accepted | server | metrics, telemetry |
| DL-010 | A hosted server is one static binary behind one proxy, configured from the environment, with its own Modal credential | accepted | server | deployment, hosted |
| DL-009 | Per-user quotas are enforced before anything billable, with sessions and jobs counted apart under advisory locks | accepted | server | quotas, cost |
| DL-008 | Secrets live in the OS keyring locally and sealed in the database when hosted, and the CLI adds them with spov credentials | accepted | server | credentials, security, cli |
| DL-007 | Web login is GitHub OAuth gated by a store-backed allowlist, which alone says who is an administrator | accepted | server | auth, login, allowlist |
| DL-006 | One Principal behind pluggable authenticators, the browser guard on every listener, and spov's own device flow issuing hashed tokens | accepted | server | auth, security, device-flow |
| DL-005 | The HTTP API is Huma on the stdlib mux with the OpenAPI document as its contract, and the web client is generated from it | accepted | server | api, openapi, web |
| DL-004 | One leader-locked reconciler lists spov's sandboxes by tag, adopts, sweeps and reaps, and leaves a job's sandbox to its job | accepted | server | reconciler, control-plane |
| DL-003 | One Store interface with memory and Postgres implementations, and no request depends on the replica that launched | accepted | server | store, postgres, replicas |
| DL-002 | The CLI always speaks HTTP to a spov server, and a local server is a spawned child that exits when idle | accepted | server | architecture, cli, local-server |
| DL-001 | spov is one Go binary holding the CLI and the control plane, with Modal as the sandbox provider | accepted | server | architecture, go, stack |
