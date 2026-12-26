// The window half: the title bar item, the list of sandboxes, the panel
// over a tab whose sandbox is not connected, the pill above a sandbox's
// composer, and the commands. The process half does the work.

const plugin = require("@opencode/plugin");
const ui = require("@opencode/ui");
const words = require("./words");

const KEY = "spov:";

module.exports = plugin.defineWindow((ctx) => {
    const spov = ctx.GetService("Contracts").Use("spov");
    const offered = ctx.GetService("Contracts").Use("spov.repos");
    const App = ctx.GetService("App");
    const Dialog = ctx.GetService("Dialog");
    const Menu = ctx.GetService("Menu");
    const Toast = ctx.GetService("Toast");
    const Tabs = ctx.GetService("Tabs");
    const Servers = ctx.GetService("Servers");
    const Composer = ctx.GetService("Composer");
    const Sessions = ctx.GetService("Sessions");
    const System = ctx.GetService("System");
    const Workspace = ctx.GetService("Workspace");

    const api = () => spov.Get();
    const session = (id) => {
        const a = api();
        return a ? a.sessions.find((s) => s.id === id) : undefined;
    };

    // ---- What this window shows, told to the process half.
    // @decision(DL-282) @decision(DL-284)

    const me = System.RandomId();
    let visible = true;
    // The plugin's dialog on show: "", "sandboxes", "send" or "new".
    let dialog = "";
    let told = "";

    function tell() {
        const a = api();
        if (!a) return;
        const tabs = Tabs.List()
            .filter((t) => t.server.startsWith(KEY))
            .map((t) => t.server.slice(KEY.length));
        const state = { tabs: [...new Set(tabs)].sort(), dialog: dialog === "sandboxes", visible, census: a.census };
        const text = JSON.stringify(state);
        if (text === told) return;
        told = text;
        a.report(me, state);
    }
    Tabs.Changed.Connect(tell);
    spov.Changed.Connect(tell);
    App.VisibilityChanged.Connect((shown) => {
        visible = shown;
        tell();
    });

    // Opening one closes the other without its onDismiss.
    function show(id) {
        dialog = id;
        Dialog.Open(id);
        tell();
    }
    const showList = () => show("sandboxes");
    function hide(id) {
        if (dialog !== id) return;
        dialog = "";
        Dialog.Close();
        tell();
    }

    // A reload starts this half again under another id.
    ctx.Disposing.Connect(() => {
        const a = api();
        if (a) a.gone(me);
    });

    // ---- Asking the process half; see app.js.

    async function ask(kind, payload) {
        const a = api();
        if (!a) return { ok: false, error: "The plugin is still starting." };
        const key = System.RandomId();
        a.request(key, kind, payload);
        for (;;) {
            const now = api();
            if (now && now.answers[key]) return now.answers[key];
            await spov.Changed.Wait();
        }
    }

    // An error stays until it is dismissed, so the next act clears it.
    // @decision(DL-284)
    let failure = null;
    function settled() {
        if (failure) failure.Dismiss();
        failure = null;
    }
    function failed(text) {
        settled();
        failure = Toast.Error("spov", text);
    }

    // The answer, or null with the failure said.
    async function done(kind, payload) {
        settled();
        const out = await ask(kind, payload);
        if (out.ok) return out;
        failed(out.error);
        return null;
    }

    // A question replaces the list, so the list comes back after it.
    async function asked(question) {
        const back = dialog === "sandboxes";
        const answer = await question;
        if (back) showList();
        return answer;
    }
    const confirm = (spec) => asked(Dialog.ConfirmAsync(spec));

    // ---- Acts.

    // `sent` is the conversation that should be there, if one was sent.
    async function open(id, sent) {
        const c = await done("connect", id);
        if (!c) return;
        // @decision(DL-293)
        if (sent && c.conversation !== sent) {
            failed("The conversation did not come along, so the sandbox starts with a new one. The project is there.");
        }
        hide("sandboxes");
        // The app lists a server a moment after its source does, and opens
        // nothing on one it does not list.
        for (let tries = 0; tries < 40; tries += 1) {
            if (Tabs.Open({ server: KEY + id, sessionId: c.conversation, directory: c.directory })) return;
            await task.wait(0.25);
        }
        failed("The sandbox is running, but its tab did not open. Open it from the list.");
    }

    // The folder of a tab on this computer, or null.
    function here() {
        const key = Servers.Current();
        const server = Servers.List().find((s) => s.key === key);
        if (!server || !server.isLocal || key.startsWith(KEY)) return null;
        // A subagent's conversation has no composer.
        const s = Sessions.Routed();
        return (Composer.Active() ? Composer.Directory() : s && s.directory) || null;
    }

    // What the send dialog is about to send: the folder, the conversation
    // on screen and whether it goes along.
    let sending = null;

    // A draft has no conversation, so nothing is asked.
    // @decision(DL-283) @decision(DL-293)
    async function send() {
        const directory = here();
        if (!directory) {
            Toast.Info("spov", "Open a project on this computer first.");
            return;
        }
        const s = Sessions.Routed();
        if (!s) {
            await launchHere(directory);
            return;
        }
        sending = { directory, id: s.id, server: Servers.Current(), include: true, fromList: dialog === "sandboxes" };
        show("send");
    }

    async function launchHere(directory, conversation) {
        const out = await done("send", { directory, conversation });
        if (out) await open(out.id, out.sent);
    }

    function closeSend() {
        const back = sending && sending.fromList;
        hide("send");
        sending = null;
        if (back) showList();
    }

    async function confirmSend() {
        if (!sending) return;
        const { directory, id, server, include } = sending;
        closeSend();
        await launchHere(directory, include ? { id, server } : undefined);
    }

    // @decision(DL-283)
    async function bringBack(id, elsewhere) {
        const s = session(id);
        if (!s) return;
        const folder = (!elsewhere && api().origins[id]) || (await Workspace.PickDirectoryAsync({ title: "The checkout this sandbox was started from" }));
        if (!folder) return;
        const ok = await confirm({
            title: "Bring the work back?",
            body: `The changes in "${words.name(s)}" go to ${folder}, and the sandbox stops.`,
            confirmLabel: "Bring back",
        });
        if (!ok) return;
        const out = await done("stop", { id, folder });
        if (out) Toast.Show({ title: "Work brought back", description: words.landed(out.back, folder), variant: "success", duration: 12 });
    }

    async function stop(id) {
        const s = session(id);
        if (!s) return;
        const ok = await confirm({
            title: `Stop "${words.name(s)}"?`,
            body: words.stopQuestion(s),
            confirmLabel: "Stop",
            destructive: true,
        });
        if (ok && (await done("stop", { id }))) Toast.Success("spov", "The sandbox is stopped.");
    }

    // Reopens a stopped session, and its tab unless one shows it already.
    async function resume(id, tabbed) {
        const s = session(id);
        if (!s) return;
        const question = words.resumeQuestion(s);
        if (question) {
            const ok = await confirm({ title: `Resume "${words.name(s)}"?`, body: question, confirmLabel: "Resume" });
            if (!ok) return;
        }
        const out = await done("resume", { id });
        if (!out) return;
        if (tabbed) await done("connect", out.id);
        else await open(out.id);
    }

    async function more(id) {
        const picked = await Menu.OpenAsync({
            anchorKey: `spov-more-${id}`,
            label: "More",
            items: [{ id: "elsewhere", title: "Bring back to another folder..." }, { id: "stop", title: "Stop without bringing the work back", danger: true }],
        });
        if (picked === "elsewhere") await bringBack(id, true);
        if (picked === "stop") await stop(id);
    }

    // ---- The list. @decision(DL-284)

    const small = (key, text, onPress, props) => ui.button({ key, text, size: "small", onPress, ...props });
    const quiet = { variant: "ghost-muted" };

    function row(a, s) {
        const live = words.live(s);
        const off = a.busy !== "";
        const buttons = [];
        if (live) {
            const connecting = a.connecting.includes(s.id);
            buttons.push(small(`spov-open-${s.id}`, "Open", () => open(s.id), { loading: connecting, disabled: connecting }));
            if (s.sync && s.state === "running") {
                buttons.push(small(`spov-back-${s.id}`, "Bring back", () => bringBack(s.id), { ...quiet, disabled: off }));
                buttons.push(small(`spov-more-${s.id}`, "More", () => more(s.id), { ...quiet, disabled: off }));
            } else {
                buttons.push(small(`spov-stop-${s.id}`, "Stop", () => stop(s.id), { ...quiet, disabled: off }));
            }
        } else {
            buttons.push(small(`spov-resume-${s.id}`, "Resume", () => resume(s.id, false), { ...quiet, disabled: off }));
        }
        return ui.row({ key: `spov-row-${s.id}`, w: "full", px: 16, py: 10, gap: 10, align: "center" }, [
            ui.box({ w: 8, h: 8, radius: 4, fill: live ? "status-success" : "icon-weak" }),
            ui.col({ grow: 1, shrink: true, minW: 0, gap: 3 }, [
                ui.text(words.name(s), { size: 13, weight: "medium", color: "text-strong" }),
                ui.text(words.facts(s, System.Now()), { size: 12, color: "text-weak" }),
            ]),
            ...buttons,
        ]);
    }

    const heading = (text) => ui.box({ px: 16, pt: 12, pb: 4 }, [ui.text(text, { size: 11, weight: "medium", color: "text-weak" })]);
    const line = (text, color) => ui.box({ px: 16, py: 8 }, [ui.text(text, { size: 12, color, wrap: true, selectable: true })]);

    ctx.AddDialog({
        id: "sandboxes",
        title: "spov sandboxes",
        size: "large",
        onDismiss: () => {
            dialog = "";
            tell();
        },
        render: () => {
            const a = api();
            const off = !a || a.busy !== "";
            const top = ui.row({ w: "full", pad: 16, gap: 8, align: "center" }, [
                // The mark sits low in its box; the padding lifts it 2 px, level with this larger text.
                ui.box({ pb: 4 }, [ui.icon("spov", { size: 18, color: "text-strong" })]),
                ui.text("Sandboxes", { size: 15, weight: "semibold", color: "text-strong" }),
                ui.spacer(),
                small("spov-send", "Send this project", send, { ...quiet, disabled: off || here() === null }),
                small("spov-new", "New sandbox", () => choose(true), { disabled: off }),
            ]);
            if (!a || !a.loaded) return ui.col({ key: "spov", w: "full" }, [top, ui.row({ pad: 24, center: true }, [ui.loader({ size: 16 })])]);
            const below = [];
            if (a.stale) {
                below.push(
                    ui.row({ px: 16, pb: 8, gap: 8, align: "center" }, [
                        ui.text("This plugin is older than your spov.", { size: 12, color: "text-weak" }),
                        small("spov-update", "Update", async () => {
                            if (await done("update")) Toast.Success("spov", "Updated. OpenCode asks to allow the new files when it next starts.");
                        }, { ...quiet, disabled: off }),
                    ]),
                );
            }
            if (a.busy) {
                below.push(
                    ui.row({ px: 16, pb: 8, gap: 8, align: "center" }, [ui.loader({ size: 12 }), ui.text(`${a.busy}...`, { size: 12, color: "text-weak" })]),
                );
            }
            if (a.error) below.push(line(a.error, "status-danger"));
            const { live, stopped } = words.shown(a.sessions);
            if (live.length) below.push(heading("RUNNING"), ...live.map((s) => row(a, s)));
            if (stopped.length) below.push(heading("STOPPED"), ...stopped.map((s) => row(a, s)));
            if (!live.length && !stopped.length && !a.error) below.push(line("No sandboxes yet.", "text-weak"));
            return ui.col({ key: "spov", w: "full", h: "full" }, [top, ui.col({ key: "spov-rows", w: "full", grow: 1, minH: 0, scrollY: true, pb: 12 }, below)]);
        },
    });

    // ---- Send this project. @decision(DL-293)

    ctx.AddDialog({
        id: "send",
        title: "Send this project to a sandbox",
        onDismiss: () => {
            const back = sending && sending.fromList;
            sending = null;
            dialog = "";
            if (back) showList();
            else tell();
        },
        render: () => {
            if (!sending) return null;
            const s = Sessions.Get(sending.id, sending.server);
            const a = api();
            return ui.col({ key: "spov-sending", w: "full", px: 16, py: 16, gap: 14 }, [
                ui.text("Send this project to a sandbox?", { size: 15, weight: "semibold", color: "text-strong" }),
                ui.checkbox({
                    key: "spov-include", text: "Include this conversation", checked: sending.include,
                    onChange: (event) => {
                        if (sending) sending.include = event.checked;
                        redraw.Fire();
                    },
                }),
                ui.text(words.included(!!s && s.busy), { size: 12, color: "text-weak", wrap: true }),
                ui.row({ w: "full", gap: 8, align: "center" }, [
                    ui.spacer(),
                    ui.button({ key: "spov-send-cancel", text: "Cancel", variant: "ghost", onPress: closeSend }),
                    ui.button({ key: "spov-send-go", text: "Send", variant: "primary", disabled: !a || a.busy !== "", onPress: confirmSend }),
                ]),
            ]);
        },
    });

    // ---- New sandbox: a search over the repositories, and those chosen.
    // The keyboard stays in the field, and `at` is the row Enter ticks.
    // @decision(DL-290)

    const search = ctx.CreateEditor();
    const redraw = ctx.CreateSignal();
    const NOTHING = { list: [], platforms: [], warnings: [], error: "", loaded: false, reading: true };
    const ROW = 34;
    let choice = [];
    let at = -1;
    let marked = "";
    let starting = false;
    let fromList = false;

    const listing = () => offered.Get() || NOTHING;
    const rows = () => words.found(listing(), search.Text());
    function mark(i) {
        const r = rows()[i];
        at = r ? i : -1;
        marked = r ? words.ref(r) : "";
    }

    // A press on the field's own clear button or on a row takes the
    // keyboard from the field, and an opening dialog may not give it.
    const keepKeyboard = () =>
        task.delay(0.05, () => {
            if (dialog === "new" && !starting) search.Focus();
        });

    function choose(back) {
        fromList = back === true;
        search.SetText("");
        mark(-1);
        show("new");
        keepKeyboard();
        task.spawn(async () => {
            while (!api()) await spov.Changed.Wait();
            await ask("repos");
        });
    }

    function toggle(r) {
        if (starting) return;
        choice = words.toggled(choice, r);
        keepKeyboard();
        redraw.Fire();
    }

    function press() {
        const r = rows()[at];
        if (!r || starting) return;
        toggle(r);
        if (search.Text() === "") return;
        search.SetText("");
        mark(-1);
    }

    const startable = () => choice.length > 0 && !starting && !!api() && api().busy === "";

    async function launch() {
        if (!startable()) return;
        settled();
        starting = true;
        redraw.Fire();
        const out = await ask("launch", { choice });
        starting = false;
        // Started or perhaps started: a second press must not follow.
        if (out.ok || out.left) {
            choice = [];
            if (dialog === "new") showList();
        }
        choice = words.reconciled(choice, listing().list);
        redraw.Fire();
        if (out.ok) await open(out.id);
        else failed(out.error);
        keepKeyboard();
    }

    search.Changed.Connect((text) => {
        mark(text.trim() === "" ? -1 : 0);
        if (text === "") keepKeyboard();
        redraw.Fire();
    });
    search.Submitted.Connect(press);
    search.KeyPressed.Connect((key) => {
        if (key === "ArrowDown") mark(Math.min(at + 1, rows().length - 1));
        else if (key === "ArrowUp") mark(Math.max(at - 1, 0));
        else return void launch();
        redraw.Fire();
    });
    offered.Changed.Connect(() => {
        if (!starting) choice = words.reconciled(choice, listing().list);
        // The highlight stays on its repository, wherever it is now.
        const now = rows().findIndex((r) => words.ref(r) === marked);
        mark(now < 0 && search.Text().trim() !== "" ? 0 : now);
        redraw.Fire();
    });

    function repoRow(r, i, several) {
        const on = words.chosen(choice, r);
        const facts = [r.archived && "Archived", (several || r.typed) && r.platform, r.typed && "not in the list"].filter(Boolean).join(" · ");
        const name = words.plain(r.path);
        return ui.option(
            {
                key: `spov-repo-${words.ref(r)}`, label: name, selected: on, direction: "row", w: "full", h: ROW, px: 10, gap: 10, align: "center",
                radius: 6, fill: i === at ? "surface-selected" : undefined, hover: "surface-hover", disabled: starting, onPress: () => toggle(r),
            },
            [
                ui.checkbox({ text: "", checked: on, presentation: true }),
                ui.text(name, { size: 13, color: "text-strong", grow: 1, shrink: true, minW: 0 }),
                facts ? ui.text(facts, { size: 12, color: "text-weak" }) : null,
            ],
        );
    }

    ctx.AddDialog({
        id: "new",
        title: "New sandbox",
        size: "large",
        onDismiss: () => {
            dialog = "";
            if (fromList) showList();
            else tell();
        },
        render: () => {
            const a = api();
            const all = listing();
            const found = rows();
            const several = all.platforms.length > 1;
            const chips = choice.map((c) =>
                ui.button({
                    key: `spov-chip-${words.ref(c)}`, text: words.plain(c.path), label: `Remove ${words.plain(c.path)}`, icon: "close-small",
                    size: "small", disabled: starting, onPress: () => toggle(c),
                }),
            );
            const said = [all.error, ...all.warnings].filter(Boolean).map((text) => line(text, text === all.error ? "status-danger" : "text-weak"));
            const nothing = all.reading && !all.list.length ? "Asking spov for your repositories... You can type owner/name meanwhile." : search.Text().trim() ? "No repository matches. Type owner/name for one that is not listed." : "No repositories. Type one as owner/name.";
            const busy = starting ? "Starting the sandbox..." : a && a.busy !== "" ? `${a.busy}...` : "";
            return ui.col({ key: "spov-choose", w: "full", h: "full" }, [
                ui.col({ w: "full", px: 16, pt: 16, pb: 8, gap: 10 }, [
                    ui.row({ gap: 8, align: "center" }, [
                        ui.box({ pb: 4 }, [ui.icon("spov", { size: 18, color: "text-strong" })]),
                        ui.text("New sandbox", { size: 15, weight: "semibold", color: "text-strong" }),
                        ui.spacer(),
                        all.reading ? ui.loader({ size: 14 }) : null,
                    ]),
                    ui.field({
                        key: "spov-search", editor: search, w: "full", placeholder: "Search repositories, or type owner/name", label: "Search repositories",
                        icon: "magnifying-glass", clearable: search.Text() !== "", readOnly: starting, keys: ["ArrowDown", "ArrowUp", "Mod+Enter", "Ctrl+Enter"],
                    }),
                    chips.length ? ui.row({ key: "spov-chips", w: "full", gap: 6, wrap: true }, chips) : null,
                ]),
                ...said,
                found.length
                    ? ui.listbox({ key: "spov-repos", label: "Repositories", w: "full", grow: 1, minH: 0, px: 8 }, [
                          ui.virtualList({
                              key: "spov-repo-rows", w: "full", h: "full", count: found.length, estimatedRowHeight: ROW,
                              version: JSON.stringify([found, choice, at, starting, several]),
                              rowKey: (i) => words.ref(found[i]), renderRow: (i) => repoRow(found[i], i, several),
                              scrollToIndex: at >= 0 ? at : undefined,
                          }),
                      ])
                    : ui.col({ w: "full", grow: 1, minH: 0 }, [line(nothing, "text-weak")]),
                ui.row({ w: "full", px: 16, py: 12, gap: 10, align: "center" }, [
                    // @decision(DL-296)
                    ui.text(busy || `${choice.length ? `${choice.length} chosen` : "Choose one or more repositories"}${all.reading && all.list.length ? " · refreshing the list" : ""}`, { size: 12, color: "text-weak" }),
                    ui.spacer(),
                    ui.button({ key: "spov-start", text: "Start", variant: "primary", loading: starting, disabled: !startable(), onPress: launch }),
                ]),
            ]);
        },
    });

    // ---- Over a tab whose sandbox is not connected. @decision(DL-282)

    ctx.AddServerSource({
        id: "spov",
        title: "spov sandboxes",
        order: 1,
        connect: async (id) => (await ask("connect", id)).ok,
        cover: (view, props) => {
            const a = api();
            if (!a) return null;
            const id = props.id;
            const s = session(id);
            const cover = words.cover(s, {
                why: a.ended[id],
                connecting: a.connecting.includes(id),
                busy: a.busy,
                loaded: a.loaded,
                error: a.error,
            });
            const press = { again: () => done("again"), connect: () => done("connect", id), resume: () => resume(id, true) }[cover.act];
            /** @type {UiTextProps} */
            const muted = { size: 13, lineHeight: 20, color: "text-muted", textAlign: "center", wrap: true, maxW: 420 };
            const children = [ui.icon("spov", { size: 32, color: "icon-weak" }), ui.text(cover.title, { size: 16, weight: "medium", color: "text-chrome", textAlign: "center" })];
            if (s) {
                const about = [words.name(s), words.repos(s)].filter(Boolean);
                children.push(ui.col({ gap: 4, align: "center" }, about.map((text) => ui.text(text, muted))));
            }
            if (cover.text) children.push(ui.text(cover.text, muted));
            if (cover.waiting) children.push(ui.loader({ size: 16 }));
            else if (press) children.push(ui.button({ key: `spov-cover-${id}`, variant: "neutral", text: cover.button, onPress: press }));
            return ui.col(
                { key: `spov-cover-panel-${id}`, w: "full", h: "full", fill: "bg-base", px: 24, py: 32, gap: 16, align: "center", justify: "center" },
                children,
            );
        },
    });

    // ---- The title bar and the commands.

    ctx.AddTitlebarItem({
        id: "running",
        alwaysInTitlebar: true,
        show: () => {
            const a = api();
            if (!a || !a.loaded) return null;
            const label = a.error ? "spov" : `spov ${words.shown(a.sessions).live.length}`;
            return { label, title: "spov sandboxes", icon: "spov", busy: a.busy !== "" };
        },
        run: showList,
    });

    const current = () => {
        const key = Servers.Current() || "";
        return key.startsWith(KEY) ? session(key.slice(KEY.length)) : undefined;
    };
    // @decision(DL-287)
    ctx.AddComposerPill({
        id: "sandbox",
        show: () => {
            const s = current();
            const a = api();
            if (!s || s.job || !words.live(s)) return null;
            if (a.busy !== "") return { label: `${a.busy}...`, icon: "spov" };
            const rows = [];
            if (s.sync && s.state === "running") {
                rows.push(
                    { id: "back", label: "Bring the work back", run: () => bringBack(s.id) },
                    { id: "elsewhere", label: "Bring back to another folder...", run: () => bringBack(s.id, true) },
                    { id: "stop", label: "Stop without bringing the work back", tone: "danger", run: () => stop(s.id) },
                );
            } else {
                rows.push({ id: "stop", label: "Stop sandbox", tone: "danger", run: () => stop(s.id) });
            }
            rows.push({ id: "list", label: "All sandboxes", run: showList });
            return { label: "Sandbox", title: "This spov sandbox", icon: "spov", rows };
        },
    });

    const group = "spov";
    ctx.AddCommand({ id: "sandboxes", title: "spov: Sandboxes", group, featured: true, slash: { name: "spov" }, run: showList });
    ctx.AddCommand({ id: "new", title: "spov: New sandbox", group, run: () => choose(false) });
    ctx.AddCommand({ id: "send", title: "spov: Send this project to a sandbox", group, enabled: () => here() !== null, run: send });
    ctx.AddCommand({
        id: "back",
        title: "spov: Bring this sandbox's work back",
        group,
        enabled: () => {
            const s = current();
            return !!(s && s.sync && s.state === "running");
        },
        run: () => {
            const s = current();
            if (s) return bringBack(s.id);
        },
    });

    tell();
});
