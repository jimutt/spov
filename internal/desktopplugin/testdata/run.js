// Runs the plugin's process half against a stand-in app: node run.js
// <plugin folder> <scenario>. Time is a counter the scenario moves.
const assert = require("node:assert");
const path = require("node:path");

const [, , dir, scenario] = process.argv;
const words = require(path.join(dir, "words.js"));

let now = 0;
let timers = [];
const settle = async () => {
    for (let i = 0; i < 50; i += 1) await Promise.resolve();
};
global.task = {
    delay: (s, fn) => {
        const t = { at: now + s, fn };
        timers.push(t);
        return t;
    },
    cancel: (t) => {
        timers = timers.filter((x) => x !== t);
    },
    spawn: (fn) => fn(),
    wait: async () => {},
};
async function pass(seconds) {
    const end = now + seconds;
    for (;;) {
        await settle();
        const next = timers.filter((t) => t.at <= end).sort((a, b) => a.at - b.at)[0];
        if (!next) break;
        timers = timers.filter((t) => t !== next);
        now = next.at;
        next.fn();
    }
    now = end;
    await settle();
}

const signal = () => {
    const fns = [];
    return { Connect: (fn) => fns.push(fn), fire: (...a) => fns.forEach((fn) => fn(...a)) };
};

const live = (id, extra) => ({ id, name: `s-${id}`, state: "running", clones: ["o/r"], created_at: "2026-01-01T00:00:00Z", ...extra });
const stopped = (id, extra) => live(id, { state: "stopped", resume: { mode: "snapshot" }, ...extra });

function start(sessions, stored = {}) {
    const app = { sessions, runs: [], procs: [], entries: [], ready: false, value: null, repos: null, provided: 0, stored, results: {}, hold: null, open: 1, asked: [], local: null };
    app.provide = (id, v) => {
        app[id === "spov" ? "value" : "repos"] = v;
        if (id !== "spov") app.provided += 1;
    };
    // A fly whose stdin is written: it acts once stdin closes, as spov does.
    app.fed = (p) => {
        let done;
        const over = new Promise((r) => (done = r));
        const written = [];
        // As in the app: it counts as running, and takes nothing, until it
        // has started.
        let started = false;
        settle().then(() => (started = true));
        app.killed = false;
        return {
            ...p,
            Running: () => p.running,
            Write: (text, close) => {
                if (!p.running || !started) return false;
                if (app.deaf && written.length > app.deaf) {
                    p.running = false;
                    p.Output.fire("stderr", app.results.fly.stderr);
                    done({ code: 1, killed: false, timedOut: false });
                    return false;
                }
                if (text) written.push(text);
                app.longest = Math.max(app.longest || 0, text.length);
                if (!close) return true;
                p.running = false;
                app.runs.push({ ...p.spec, stdin: written.join("") });
                const out = app.results.fly;
                if (out.stdout) p.Output.fire("stdout", out.stdout);
                if (out.stderr) p.Output.fire("stderr", out.stderr);
                done({ code: out.ok ? 0 : 1, killed: false, timedOut: false });
                return true;
            },
            Kill: () => {
                p.running = false;
                app.killed = true;
                done({ killed: true });
            },
            WaitAsync: () => over,
        };
    };
    const closed = signal();
    const services = {
        Process: {
            RunAsync: async (spec) => {
                app.runs.push(spec);
                if (spec.cwd && spec.cwd === app.missing) return { ok: false, error: "No such file or directory", stderr: "" };
                const verb = spec.args[0];
                if (verb === "ls") return app.results.ls || { ok: true, stdout: JSON.stringify({ sessions: app.sessions, total: app.sessions.length }) };
                if (verb === "version") return { ok: true, stdout: "spov" };
                if (app.hold && verb !== "desktop-plugin") await app.hold;
                return app.results[verb] || { ok: false, stderr: "spov: no answer prepared" };
            },
            Spawn: (spec) => {
                const p = { spec, running: true, stdin: true, Output: signal(), Exited: signal() };
                if (spec.args[0] === "fly") return app.fed(p);
                p.Running = () => p.running;
                p.Write = (_, close) => {
                    if (close) p.stdin = false;
                    return true;
                };
                p.exit = () => {
                    p.running = false;
                    p.Exited.fire({ code: 0 });
                };
                p.Kill = p.exit;
                p.say = (v) => p.Output.fire("stdout", JSON.stringify(v));
                app.procs.push(p);
                return p;
            },
        },
        Contracts: { Provide: (id, v) => app.provide(id, v) },
        // This computer's own OpenCode: conversations by id.
        Server: {
            RequestAsync: async (method, target, body, options) => {
                assert.equal(method, "GET", "the plugin only reads");
                app.asked.push([target, options.server]);
                if (!app.local) return { ok: false, status: 0 };
                const url = new URL(target, "http://x");
                const answer = (json) => ({ ok: true, status: 200, json, text: JSON.stringify(json) });
                const limit = Number(url.searchParams.get("limit"));
                const id = url.pathname.split("/").at(url.pathname.endsWith("/message") ? -2 : -1);
                if (url.pathname.endsWith("/message")) {
                    const all = (app.said && app.said[id]) || [];
                    const start = Number(url.searchParams.get("cursor") || 0);
                    const got = all.slice(start, start + limit);
                    // The app gives up on an answer past its bound.
                    if (JSON.stringify(got).length > 4000) return { ok: false, status: 0 };
                    return answer({ data: got, cursor: { next: String(start + got.length) } });
                }
                if (url.pathname !== "/api/session") return answer({ data: app.local[id] });
                const all = Object.values(app.local).filter((s) => s.parentID === url.searchParams.get("parentID"));
                const from = Number(url.searchParams.get("cursor") || 0);
                const page = all.slice(from, from + limit);
                return answer({ data: page, cursor: { next: String(from + page.length) } });
            },
        },
        App: { HostWindowClosed: closed, HostWindowCount: () => app.open },
        Store: { Value: (name, d) => ({ Get: () => app.stored[name] ?? d, Set: (v) => (app.stored[name] = v) }) },
    };
    app.closeWindow = () => closed.fire((app.open -= 1));
    const half = require(path.join(dir, "app.js"));
    half({
        GetService: (n) => services[n],
        AddServerSource: (spec) => {
            app.source = spec;
            return { SetEntries: (e, ready) => Object.assign(app, { entries: e, ready }) };
        },
    });
    app.report = (id, tabs, extra) => app.value.report(id, { tabs, dialog: false, visible: true, census: app.value.census, ...extra });
    let keys = 0;
    app.ask = async (kind, payload) => {
        const key = `k${(keys += 1)}`;
        app.value.request(key, kind, payload);
        await settle();
        return () => app.value.answers[key];
    };
    app.entry = (id) => app.entries.find((e) => e.id === id);
    app.lists = () => app.runs.filter((r) => r.args[0] === "ls").length;
    return app;
}

// The window half of app, on a tab of this computer's own server. Its
// commands are run by id, and toasts are the errors still shown.
function openWindow(app) {
    const win = { commands: {}, toasts: [], tabs: [], server: "local", routed: null, dialogs: {}, dialog: "", focused: 0 };
    const changed = { spov: signal(), "spov.repos": signal() };
    const provide = app.provide;
    app.provide = (id, v) => {
        provide(id, v);
        changed[id].fire();
    };
    changed.spov.Wait = () => new Promise((r) => changed.spov.Connect(r));
    const services = {
        Contracts: { Use: (id) => ({ Get: () => (id === "spov" ? app.value : app.repos), Changed: changed[id] }) },
        App: { VisibilityChanged: signal() },
        Dialog: { Open: (id) => (win.dialog = id), Close: () => (win.dialog = ""), ConfirmAsync: async () => true },
        Menu: {},
        Toast: {
            Success: () => {},
            Error: (_, text) => {
                win.toasts.push(text);
                return { Dismiss: () => (win.toasts = win.toasts.filter((t) => t !== text)) };
            },
        },
        Tabs: { List: () => win.tabs, Changed: signal(), Open: (t) => win.tabs.push(t) },
        Servers: { Current: () => win.server, List: () => [{ key: "local", isLocal: true }] },
        Composer: { Active: () => !(win.routed && win.routed.parentId), Directory: () => "/home/me/r" },
        Sessions: { Routed: () => win.routed, Get: () => win.routed },
        System: { RandomId: () => `id${(ids += 1)}` },
        Workspace: {},
    };
    let ids = 0;
    require(path.join(dir, "init.js"))({
        GetService: (n) => services[n],
        Disposing: signal(),
        AddDialog: (d) => (win.dialogs[d.id] = d),
        CreateSignal: () => {
            const s = signal();
            return { ...s, Fire: s.fire };
        },
        CreateEditor: () => {
            const e = { text: "", Changed: signal(), Submitted: signal(), KeyPressed: signal() };
            win.editor = { ...e, Text: () => e.text, SetText: (t) => {
                    if (t === e.text) return;
                    e.text = t;
                    e.Changed.fire(t);
                }, Focus: () => (win.focused += 1) };
            return win.editor;
        },
        AddServerSource: (s) => (win.source = s),
        AddTitlebarItem: () => {},
        AddComposerPill: (p) => (win.pill = p),
        AddCommand: (c) => (win.commands[c.id] = c.run),
    });
    // What a person does in the New sandbox dialog, and what it shows.
    win.type = (text) => {
        win.editor.SetText(text);
    };
    win.enter = () => win.editor.Submitted.fire(win.editor.Text());
    win.key = (k) => win.editor.KeyPressed.fire(k);
    win.dismiss = () => {
        const d = win.dialogs[win.dialog];
        win.dialog = "";
        d.onDismiss();
    };
    win.sendDialog = () => {
        const all = nodes(win.dialogs.send.render({}, {}));
        const by = (key) => all.find((n) => n.args[0] && n.args[0].key === key).args[0];
        return { box: by("spov-include"), go: by("spov-send-go"), cancel: by("spov-send-cancel"), texts: all.filter((n) => n.kind === "text").map((n) => n.args[0]) };
    };
    win.picker = () => {
        const all = nodes(win.dialogs.new.render({}, {}));
        const list = all.find((n) => n.kind === "virtualList");
        const rows = list ? Array.from({ length: list.args[0].count }, (_, i) => list.args[0].renderRow(i).args[0]) : [];
        const button = (test) => all.filter((n) => n.kind === "button" && test(n.args[0].key)).map((n) => n.args[0]);
        return {
            rows: rows.map((r) => r.key.replace("spov-repo-", "")),
            ticked: rows.filter((r) => r.selected).map((r) => r.key.replace("spov-repo-", "")),
            at: rows.findIndex((r) => r.fill),
            chips: button((k) => k.startsWith("spov-chip-")).map((b) => b.text),
            texts: all.filter((n) => n.kind === "text").map((n) => n.args[0]),
            start: button((k) => k === "spov-start")[0],
            press: (ref) => rows.find((r) => r.key === `spov-repo-${ref}`).onPress(),
        };
    };
    return win;
}

const nodes = (n) => (n && n.kind ? [n, ...n.args.flat().flatMap(nodes)] : []);

const listed = (...paths) => ({
    ok: true,
    stdout: JSON.stringify({ repos: paths.map((p) => ({ platform: p.split(":")[0], owner: p.split(":")[1].split("/")[0], name: p.split("/")[1], archived: false })) }),
});
const flown = (app) => app.runs.filter((r) => r.args[0] === "fly");

// A window with the New sandbox dialog open on these repositories.
async function choosing(...paths) {
    const app = start([]);
    await settle();
    app.results.repos = listed(...paths);
    const win = openWindow(app);
    win.commands.new();
    await settle();
    return { app, win };
}

const address = { url: "http://127.0.0.1:4000", conversation: "ses_1", directory: "/workspace/r" };

const scenarios = {
    async sendOpensAndLeavingDisconnects() {
        const app = start([]);
        await settle();
        app.report("w1", []);
        app.results.fly = { ok: true, stdout: JSON.stringify(live("A", { sync: {} })) };
        app.sessions = [live("A", { sync: {} })];
        const sent = await app.ask("send", { directory: "/home/me/r" });
        assert.deepEqual(sent(), { ok: true, id: "A" });
        const fly = app.runs.find((r) => r.args[0] === "fly");
        assert.deepEqual(fly.args, ["fly", "--no-attach", "--json", "--plain"]);
        assert.equal(fly.cwd, "/home/me/r");
        assert.deepEqual(app.stored.origins, { A: "/home/me/r" });
        // Listed, and not connected, until someone opens it.
        assert.equal(app.entry("A").state, "stopped");
        assert.equal(app.procs.length, 0);

        const opened = await app.ask("connect", "A");
        assert.equal(app.entry("A").state, "starting");
        app.procs[0].say(address);
        await settle();
        assert.deepEqual(opened(), { ok: true, conversation: "ses_1", directory: "/workspace/r" });
        assert.equal(app.entry("A").state, "ready");
        assert.deepEqual(app.entry("A").http, { url: address.url });
        app.report("w1", ["A"]);
        await pass(300);
        assert.ok(app.procs[0].stdin, "a shown sandbox stays connected");

        // A tab moved to another window within the wait keeps it.
        app.open = 2;
        app.report("w1", []);
        await pass(20);
        app.report("w2", ["A"]);
        await pass(60);
        assert.ok(app.procs[0].stdin);

        app.report("w2", []);
        await pass(29);
        assert.ok(app.procs[0].stdin);
        await pass(2);
        assert.ok(!app.procs[0].stdin, "closing the last tab ends the connection");
        assert.equal(app.entry("A").state, "stopped");
        assert.ok(!app.runs.some((r) => r.args[0] === "stop"), "leaving never stops the sandbox");
    },

    async aSendClearsTheLastFailure() {
        const app = start([]);
        await settle();
        const win = openWindow(app);
        const dirty = "local checkout in /home/me/r has uncommitted or untracked changes; commit or stash them before syncing";
        app.results.fly = { ok: false, stderr: `spov: inside a git checkout, fly syncs it by default: ${dirty}, or pass --no-sync\n` };
        win.commands.send();
        await settle();
        assert.deepEqual(win.toasts, [`L${dirty.slice(1)}`]);
        win.commands.send();
        await settle();
        assert.equal(win.toasts.length, 1, "a second failure takes the first one's place");

        app.results.fly = { ok: true, stdout: JSON.stringify(live("A", { sync: {} })) };
        app.sessions = [live("A", { sync: {} })];
        win.commands.send();
        await settle();
        assert.deepEqual(win.toasts, [], "gone as the next send starts");
        app.procs[0].say(address);
        await settle();
        assert.equal(win.tabs.length, 1);
        assert.deepEqual(win.toasts, []);
    },

    async aSendBringsTheConversationUnlessItIsUnticked() {
        const app = start([]);
        await settle();
        const win = openWindow(app);
        // Shown is a subagent's; more children than one page holds.
        app.local = { ses_1: { id: "ses_1" }, ses_2: { id: "ses_2", parentID: "ses_1" }, ses_3: { id: "ses_3", parentID: "ses_2" }, ses_x: { id: "ses_x" } };
        for (let i = 0; i < 150; i += 1) app.local[`ses_c${i}`] = { id: `ses_c${i}`, parentID: "ses_1" };
        // 120 messages, some too long for a whole page of them.
        const said = Array.from({ length: 120 }, (_, i) => ({ id: `msg_${i}`, text: i > 60 && i < 70 ? "long ".repeat(300) : "x" }));
        app.said = { ses_1: said };
        win.routed = { id: "ses_3", parentId: "ses_2", directory: "/home/me/r", title: "Fix", busy: false };
        app.results.fly = { ok: true, stdout: JSON.stringify(live("A", { sync: {} })) };
        app.sessions = [live("A", { sync: {} })];

        win.commands.send();
        await settle();
        assert.equal(win.dialog, "send");
        assert.equal(flown(app).length, 0, "nothing starts before the answer");
        assert.equal(win.sendDialog().box.checked, true);
        assert.match(win.sendDialog().texts[1], /files the agent has read/);
        assert.doesNotMatch(win.sendDialog().texts[1], /being written/);
        win.routed.busy = true;
        assert.match(win.sendDialog().texts[1], /being written now does not come along/);

        win.sendDialog().go.onPress();
        for (let i = 0; i < 100; i += 1) await settle();
        assert.equal(win.dialog, "");
        const [fly] = flown(app);
        assert.deepEqual(fly.args, ["fly", "--no-attach", "--json", "--plain", "--conversation", "-"]);
        assert.equal(fly.cwd, "/home/me/r");
        const sent = fly.stdin.trim().split("\n").map((l) => JSON.parse(l));
        const ids = sent.map((e) => e.info.id);
        assert.deepEqual(sent[0].messages, said, "every message once, in order");
        assert.ok(app.longest < 4000, "written in small pieces");
        assert.equal(ids[0], "ses_1", "the root first");
        assert.equal(ids.length, 153);
        assert.ok(ids.indexOf("ses_3") > ids.indexOf("ses_2"));
        assert.ok(!ids.includes("ses_x"));
        assert.ok(app.asked.every(([, server]) => server === "local"));
        app.procs[0].say(address);
        await settle();
        assert.equal(win.tabs.length, 1);
        assert.deepEqual(win.toasts, []);

        // Unticked: only the project, and ticked again the next time.
        app.asked = [];
        win.commands.send();
        win.sendDialog().box.onChange({ checked: false });
        assert.equal(win.sendDialog().box.checked, false);
        win.sendDialog().go.onPress();
        await settle();
        assert.deepEqual(flown(app)[1].args, ["fly", "--no-attach", "--json", "--plain"]);
        assert.equal(flown(app)[1].stdin, undefined);
        assert.deepEqual(app.asked, []);
        win.commands.send();
        assert.equal(win.sendDialog().box.checked, true);
        win.sendDialog().cancel.onPress();
        await settle();
        assert.equal(flown(app).length, 2);
    },

    async aConversationThatCannotComeIsSaid() {
        const app = start([]);
        await settle();
        const win = openWindow(app);
        win.routed = { id: "ses_9", title: "Fix", busy: false };
        const go = async () => {
            win.commands.send();
            win.sendDialog().go.onPress();
            for (let i = 0; i < 10; i += 1) await settle();
        };
        await go();
        assert.equal(flown(app).length, 0, "an unreadable conversation starts nothing");
        assert.deepEqual(win.toasts, [`The conversation could not be read from this computer's OpenCode. ${words.UNTICK}`]);

        app.local = { ses_9: { id: "ses_9", title: "x".repeat(129 * 1024 * 1024) } };
        await go();
        assert.equal(flown(app).length, 0, "one too large starts nothing");
        assert.ok(app.killed);
        assert.deepEqual(win.toasts, [`The conversation is too large to send. ${words.UNTICK}`]);

        app.local = { ses_9: { id: "ses_9" } };
        app.said = { ses_9: [{ id: "msg_1", text: "x".repeat(5000) }] };
        await go();
        assert.equal(flown(app).length, 0, "nor does one that breaks off halfway");
        assert.match(win.toasts[0], /could not be read/);

        // spov stops reading halfway, and its own words are shown.
        app.said = { ses_9: Array.from({ length: 30 }, (_, i) => ({ id: `msg_${i}` })) };
        app.deaf = 5;
        app.results.fly = { ok: false, stderr: "spov: --conversation: the conversation is too large to send: over 40 MiB compressed\n" };
        await go();
        assert.deepEqual(win.toasts, [`The conversation is too large to send: over 40 MiB compressed. ${words.UNTICK}`]);
        app.deaf = 0;

        app.said = null;
        app.results.fly = { ok: false, stderr: "spov: --conversation: the conversation is too large to send: over 32 MiB\n" };
        await go();
        assert.deepEqual(win.toasts, [`The conversation is too large to send: over 32 MiB. ${words.UNTICK}`]);
        app.results.fly = { ok: false, stderr: "spov: this spov server is too old for --conversation; update it, or launch without\n" };
        await go();
        assert.deepEqual(win.toasts, [`This spov server is too old for sending a conversation; update it. ${words.UNTICK}`]);

        // The sandbox opened on another conversation: the import failed.
        app.results.fly = { ok: true, stdout: JSON.stringify(live("A", { sync: {} })) };
        app.sessions = [live("A", { sync: {} })];
        await go();
        app.procs[0].say(address);
        await settle();
        assert.equal(win.tabs.length, 1, "the sandbox still opens");
        assert.match(win.toasts[0], /did not come along/);

        // From the list, Cancel goes back to it.
        win.commands.sandboxes();
        win.commands.send();
        win.dismiss();
        assert.equal(win.dialog, "sandboxes");
    },

    async thePillActsOnTheSandboxItsTabShows() {
        const app = start([live("A", { sync: {} }), live("B"), stopped("C")]);
        await settle();
        const win = openWindow(app);
        const rows = () => win.pill.show().rows.map((r) => r.id);
        assert.equal(win.pill.show(), null, "nothing on a tab of this computer");
        win.server = "spov:C";
        assert.equal(win.pill.show(), null, "nor on a stopped sandbox");
        win.server = "spov:A";
        assert.deepEqual(rows(), ["back", "elsewhere", "stop", "list"]);
        win.server = "spov:B";
        assert.deepEqual(rows(), ["stop", "list"]);

        let release;
        app.hold = new Promise((r) => (release = r));
        app.results.stop = { ok: true, stdout: JSON.stringify(stopped("B")) };
        win.pill.show().rows[0].run();
        await settle();
        assert.deepEqual(win.pill.show(), { label: "Stopping the sandbox...", icon: "spov" }, "no rows during an act");
        app.sessions = [stopped("B")];
        release();
        await settle();
        assert.deepEqual(app.runs.find((r) => r.args[0] === "stop").args, ["stop", "B", "--json"]);
        assert.equal(win.pill.show(), null);
    },

    async thePanelNamesTheSandboxAndItsRepositories() {
        const app = start([live("A", { title: "Fix it", clones: ["o/r", "g/p"] }), live("B", { clones: [] }), stopped("C")]);
        await settle();
        const win = openWindow(app);
        const texts = (node) => (node.kind === "text" ? [node.args[0]] : node.args.flat().filter((n) => n && n.kind).flatMap(texts));
        const panel = (id) => texts(win.source.cover({}, { id }));
        assert.deepEqual(panel("A").slice(0, 3), ["This sandbox is not connected", "Fix it", "o/r, g/p"]);
        assert.deepEqual(panel("B").slice(0, 3), ["This sandbox is not connected", "s-B", "Connecting keeps it running, and billing, while its tab is open."]);
        assert.deepEqual(panel("C"), ["This sandbox has stopped", "s-C", "o/r"]);
    },

    async nothingIsConnectedUnasked() {
        const app = start([live("A"), live("J", { job: { id: "1", state: "running" } }), stopped("B"), stopped("C")]);
        await settle();
        assert.ok(!app.ready, "the list is not complete before a window has said what it shows");
        app.report("w1", ["A", "B"]);
        await pass(600);
        assert.equal(app.procs.length, 0);
        assert.ok(app.ready);
        assert.deepEqual(app.entries.map((e) => [e.id, e.state, e.listed]), [["A", "stopped", true], ["B", "stopped", false]]);
        assert.ok(app.entries.every((e) => !e.http));
    },

    async aFailedListForgetsNothing() {
        const app = start([live("A")]);
        await settle();
        app.report("w1", ["A"]);
        app.results.ls = { ok: false, stderr: "spov: the server is away" };
        await pass(61);
        assert.equal(app.value.error, "the server is away");
        assert.ok(!app.ready);
        assert.equal(app.entries.length, 1);
    },

    async theListIsReadOnlyWhenItMatters() {
        const app = start([]);
        await settle();
        app.report("w1", []);
        await pass(3600);
        assert.equal(app.lists(), 1, "nothing live and the list closed: spov is left alone");
        app.report("w1", [], { dialog: true });
        await pass(41);
        assert.equal(app.lists(), 4);
        app.sessions = [live("A")];
        await pass(20);
        app.report("w1", []);
        const before = app.lists();
        await pass(121);
        assert.equal(app.lists(), before + 2);
        app.report("w1", [], { visible: false });
        await pass(3600);
        assert.equal(app.lists(), before + 2, "a hidden window asks for nothing");
    },

    async aClosedWindowsTabsAreForgotten() {
        const app = start([live("A")]);
        await settle();
        app.open = 2;
        app.report("w1", []);
        app.report("w2", ["A"]);
        await app.ask("connect", "A");
        app.procs[0].say(address);
        await pass(60);
        assert.ok(app.procs[0].stdin);
        app.closeWindow();
        app.report("w1", []);
        await pass(40);
        assert.ok(!app.procs[0].stdin);
    },

    async aReloadedWindowLeavesNoReportBehind() {
        const app = start([live("A")]);
        await settle();
        app.report("w1", ["A"]);
        await app.ask("connect", "A");
        app.procs[0].say(address);
        await settle();
        app.value.gone("w1");
        app.report("w1-reloaded", ["A"]);
        await pass(60);
        assert.ok(app.procs[0].stdin, "a reload does not disconnect");
        app.report("w1-reloaded", []);
        await pass(31);
        assert.ok(!app.procs[0].stdin);
    },

    async noTabIsLostWhileAWindowHasNotAnswered() {
        const app = start([stopped("B")]);
        app.open = 2;
        await settle();
        app.report("w1", []);
        await settle();
        assert.ok(!app.ready, "the second window has not said what it shows");
        app.report("w2", ["B", "OLD"]);
        assert.ok(app.ready);
        assert.ok(app.entry("B"));
        assert.equal(app.entry("OLD").listed, false, "a tab on a session off the list keeps its entry");

        app.open = 3;
        app.report("w3", []);
        app.closeWindow();
        assert.ok(!app.ready);
        app.report("w1", []);
        assert.ok(!app.ready);
        assert.ok(app.entry("B"));
        app.report("w2", ["B", "OLD"]);
        assert.ok(app.ready);
    },

    async anUnreadListIsReadAgainForATab() {
        const app = start([]);
        app.results.ls = { ok: false, stderr: "spov: the server is away" };
        await settle();
        app.report("w1", ["A"]);
        app.results.ls = undefined;
        app.sessions = [live("A")];
        await pass(61);
        assert.equal(app.value.error, "");
        assert.ok(app.entry("A"));
    },

    async aFolderThatIsGoneIsNamed() {
        const app = start([live("A", { sync: {} })]);
        app.stored.origins = { A: "/gone" };
        app.missing = "/gone";
        await settle();
        app.report("w1", []);
        const back = await app.ask("stop", { id: "A", folder: "/gone" });
        assert.equal(back().error, "/gone is not there any more.");
        app.results.resume = { ok: true, stdout: JSON.stringify(live("A")) };
        const resumed = await app.ask("resume", { id: "A" });
        assert.deepEqual(resumed(), { ok: true, id: "A" });
    },

    async openingAgainRestartsTheWait() {
        const app = start([live("A")]);
        await settle();
        app.report("w1", []);
        await app.ask("connect", "A");
        app.procs[0].say(address);
        await pass(29);
        await app.ask("connect", "A");
        await pass(5);
        assert.ok(app.procs[0].stdin);
        await pass(26);
        assert.ok(!app.procs[0].stdin);
    },

    async oneActAtATimeAndAFailedSyncKeepsTheSandbox() {
        const app = start([live("A", { sync: {} })]);
        await settle();
        app.report("w1", ["A"]);
        await app.ask("connect", "A");
        app.procs[0].say(address);
        let release;
        app.hold = new Promise((r) => (release = r));
        app.results.stop = { ok: false, stderr: "Syncing o/r from the sandbox...\n✗ Could not sync o/r back: too large\n    spov stop A\n" };
        const back = await app.ask("stop", { id: "A", folder: "/home/me/r" });
        const other = await app.ask("launch", { choice: [{ platform: "gh", path: "o/r" }] });
        assert.match(other().error, /^Bringing the work back first/);
        assert.equal(app.value.busy, "Bringing the work back");
        release();
        await settle();
        assert.equal(back().error, "Could not sync o/r back: too large\n    spov stop A");
        assert.equal(app.value.busy, "");
        assert.ok(app.procs[0].stdin, "the sandbox stays connected");
        const stop = app.runs.find((r) => r.args[0] === "stop");
        assert.deepEqual([stop.args, stop.cwd], [["stop", "A", "--json", "--sync"], "/home/me/r"]);

        app.results.stop = { ok: true, stdout: JSON.stringify({ ...stopped("A"), sync_back: { in_place: true, branch: "main" } }) };
        app.sessions = [stopped("A")];
        const again = await app.ask("stop", { id: "A", folder: "/home/me/r" });
        assert.deepEqual(again(), { ok: true, back: { in_place: true, branch: "main" } });
        assert.ok(!app.procs[0].stdin);
        assert.ok(app.entry("A"), "its tab keeps its entry");
    },

    async aSandboxThatStoppedSaysWhy() {
        const app = start([live("A")]);
        await settle();
        app.report("w1", ["A"]);
        await app.ask("connect", "A");
        app.procs[0].say(address);
        await settle();
        // The app says its stream dropped; the list says it stopped.
        app.sessions = [stopped("A")];
        app.source.reconnect("A");
        await settle();
        assert.ok(!app.procs[0].stdin);
        app.procs[0].say({ stopped: "stopped after 30 minutes without activity" });
        app.procs[0].exit();
        await settle();
        assert.equal(app.value.ended.A, "stopped after 30 minutes without activity");
        assert.equal(app.entry("A").state, "stopped");
    },

    async aConnectionThatFailsSaysWhy() {
        const app = start([live("A")]);
        await settle();
        app.report("w1", ["A"]);
        const opened = await app.ask("connect", "A");
        app.procs[0].Output.fire("stderr", "spov: could not reach the sandbox");
        app.procs[0].exit();
        await settle();
        assert.deepEqual(opened(), { ok: false, error: "could not reach the sandbox" });
        assert.equal(app.value.ended.A, "could not reach the sandbox");
        assert.equal(app.entry("A").state, "stopped");
    },

    // @decision(DL-290)
    async severalRepositoriesAreChosenAndLaunched() {
        const { app, win } = await choosing("gh:acme/web-app", "gh:acme/web", "gh:acme/api");
        assert.equal(win.dialog, "new");
        assert.deepEqual(win.picker().rows, ["gh:acme/web-app", "gh:acme/web", "gh:acme/api"]);
        assert.ok(win.picker().start.disabled, "nothing is chosen");
        win.type("w");
        win.type("");
        win.enter();
        assert.deepEqual(win.picker().chips, [], "Enter in an empty field chooses nothing");

        win.type("acme/web");
        assert.deepEqual([win.picker().rows, win.picker().at], [["gh:acme/web", "gh:acme/web-app"], 0], "the name typed comes first");
        win.enter();
        assert.equal(win.editor.Text(), "");
        win.enter();
        assert.deepEqual([win.picker().chips, win.picker().ticked], [["acme/web"], ["gh:acme/web"]]);

        win.key("ArrowDown");
        win.key("ArrowDown");
        win.key("ArrowDown");
        win.key("ArrowDown");
        assert.equal(win.picker().at, 2, "the highlight stops at the last row");
        win.enter();
        assert.deepEqual(win.picker().chips, ["acme/web", "acme/api"]);
        win.picker().press("gh:acme/web");
        win.picker().press("gh:acme/web");
        assert.deepEqual(win.picker().chips, ["acme/api", "acme/web"]);
        assert.equal(flown(app).length, 0, "Enter never starts one");

        const made = live("A", { repos: [{ owner: "acme", name: "api" }, { owner: "acme", name: "web" }] });
        app.results.fly = { ok: true, stdout: JSON.stringify(made) };
        app.sessions = [];
        let release;
        app.hold = new Promise((r) => (release = r));
        win.key("Mod+Enter");
        await settle();
        win.key("Mod+Enter");
        win.picker().press("gh:acme/web");
        assert.deepEqual(win.picker().chips, ["acme/api", "acme/web"], "the choice holds while it starts");
        app.sessions = [made];
        release();
        await settle();
        assert.deepEqual(flown(app).map((r) => [r.args, r.cwd]), [
            [["fly", "--no-attach", "--json", "--plain", "--no-sync", "--repo", "gh:acme/api", "--repo", "gh:acme/web"], undefined],
        ]);
        assert.equal(win.dialog, "sandboxes", "the list takes its place while the tab is on its way");
        assert.deepEqual(win.picker().chips, []);
        app.procs[0].say(address);
        await settle();
        assert.equal(win.dialog, "");
        assert.equal(win.tabs.length, 1);
    },

    // @decision(DL-290)
    async aFailedLaunchKeepsTheChoiceUnlessOneIsRunning() {
        const { app, win } = await choosing("gh:o/r", "gh:o/s");
        win.picker().press("gh:o/r");
        app.results.fly = { ok: false, stderr: "spov: too many sandboxes are running" };
        await pass(1);
        const focused = win.focused;
        win.picker().start.onPress();
        await settle();
        assert.deepEqual([win.dialog, win.picker().chips, win.toasts], ["new", ["o/r"], ["too many sandboxes are running"]]);
        assert.ok(!win.picker().start.disabled);
        await pass(1);
        assert.equal(win.focused, focused + 1, "the keyboard is back in the field");

        // Another sandbox on other repositories is not this launch's.
        let release;
        app.hold = new Promise((r) => (release = r));
        win.picker().start.onPress();
        await settle();
        app.sessions = [live("X", { repos: [{ owner: "o", name: "s" }] })];
        release();
        await settle();
        assert.deepEqual([win.dialog, win.picker().chips], ["new", ["o/r"]]);

        app.hold = new Promise((r) => (release = r));
        app.results.fly = { ok: false, stderr: "spov: could not reach the sandbox" };
        win.picker().start.onPress();
        await settle();
        app.sessions = [live("A", { repos: [{ owner: "O", name: "r" }] }), ...app.sessions];
        release();
        await settle();
        assert.deepEqual([win.dialog, win.picker().chips], ["sandboxes", []], "a second press would bill twice");
        assert.match(win.toasts[0], /^could not reach the sandbox\nA sandbox on the same repositories is running\./);

        // Nor is anything claimed when spov cannot be asked.
        app.hold = null;
        win.commands.new();
        win.picker().press("gh:o/r");
        app.hold = new Promise((r) => (release = r));
        win.picker().start.onPress();
        await settle();
        app.results.ls = { ok: false, stderr: "spov: away" };
        release();
        await settle();
        assert.match(win.toasts[0], /could not say whether a sandbox was started/);
        assert.deepEqual([win.dialog, win.picker().chips], ["sandboxes", []]);
    },

    // @decision(DL-290)
    async aNewListMovesTheHighlightWithItsRepository() {
        const { app, win } = await choosing("gh:o/a", "gh:o/b");
        win.key("ArrowDown");
        win.key("ArrowDown");
        app.results.repos = listed("gh:o/new", "gh:o/a", "gh:o/b");
        await app.ask("repos");
        assert.equal(win.picker().at, 2);
        app.results.repos = listed("gh:o/new");
        await app.ask("repos");
        assert.equal(win.picker().at, -1, "its repository is gone");
        const focuses = async (act) => {
            await pass(1);
            const before = win.focused;
            act();
            await pass(1);
            return win.focused > before;
        };
        assert.ok(await focuses(() => win.picker().press("gh:o/new")), "a press leaves the keyboard in the field");
        assert.ok(!(await focuses(() => win.type("left"))));
        assert.ok(await focuses(() => win.type("")), "and so does clearing it");
        assert.ok(!(await focuses(() => win.dismiss())), "a closed one asks for nothing");
        assert.ok(await focuses(() => win.commands.new()));
    },

    // @decision(DL-290)
    async aConnectionThatFailsAfterALaunchLeavesNoChoice() {
        const { app, win } = await choosing("gh:o/r");
        win.picker().press("gh:o/r");
        app.results.fly = { ok: true, stdout: JSON.stringify(live("A")) };
        app.sessions = [live("A")];
        win.picker().start.onPress();
        await settle();
        app.procs[0].Output.fire("stderr", "spov: no route");
        app.procs[0].exit();
        await settle();
        assert.deepEqual([win.dialog, win.picker().chips, win.toasts], ["sandboxes", [], ["no route"]]);
    },

    // @decision(DL-290)
    async aRepositoryThatIsNotListedCanBeTyped() {
        const app = start([]);
        await settle();
        let release;
        app.hold = new Promise((r) => (release = r));
        app.results.repos = listed("gh:acme/web", "cf:acme/web", "gh:acme/api");
        const win = openWindow(app);
        win.commands.new();
        await settle();
        for (const name of ["Acme/API", "acme/web"]) {
            win.type(name);
            assert.deepEqual(win.picker().rows, [name], "offered before the list is there");
            win.enter();
        }
        release();
        await settle();
        assert.deepEqual(win.picker().chips, ["acme/api", "acme/web"]);
        assert.deepEqual(win.picker().ticked, ["gh:acme/api"], "a name two platforms have stays as typed");
        win.type("other/thing");
        assert.deepEqual(win.picker().rows, ["gh:other/thing", "cf:other/thing"]);
        win.type("cf:Acme/Web");
        assert.deepEqual(win.picker().rows, ["cf:acme/web"]);
        win.type("nothing");
        assert.deepEqual(win.picker().rows, []);
    },

    // @decision(DL-290) @decision(DL-289)
    async theLastListIsKeptAndItsReadIsShared() {
        const { app, win } = await choosing("gh:o/r");
        const reads = () => app.runs.filter((r) => r.args[0] === "repos").length;
        assert.deepEqual(app.runs.find((r) => r.args[0] === "repos").args, ["repos", "--json"]);
        let release;
        app.hold = new Promise((r) => (release = r));
        app.results.repos = { ok: false, stderr: "spov: the forge is away" };
        await app.ask("repos");
        await app.ask("repos");
        assert.equal(reads(), 2, "two that ask at once share one read");
        assert.equal(app.value.busy, "", "a read is no act");
        assert.deepEqual(win.picker().rows, ["gh:o/r"]);
        release();
        await settle();
        assert.deepEqual(win.picker().rows, ["gh:o/r"]);
        assert.ok(win.picker().texts.includes("the forge is away"));
        const before = app.provided;
        app.report("w1", [], { dialog: true });
        await pass(60);
        assert.equal(app.provided, before, "the list goes out only when it changes");
    },

    // @decision(DL-296)
    async theListOutlivesTheAppAndStartsWhileItIsRead() {
        const first = await choosing("gh:o/r", "gh:o/s");
        const { repos } = first.app.stored;
        assert.deepEqual(repos, { list: [{ platform: "gh", path: "o/r", archived: false }, { platform: "gh", path: "o/s", archived: false }], platforms: ["gh"] });
        first.app.results.repos = { ok: false, stderr: "spov: the forge is away" };
        await first.app.ask("repos");
        assert.deepEqual(first.app.stored.repos, repos, "a failed read keeps the saved list");
        const part = JSON.parse(listed("gh:o/new", "gh:o/s").stdout);
        first.app.results.repos = { ok: true, stdout: JSON.stringify({ ...part, incomplete: true, warnings: ["cf is away"] }) };
        await first.app.ask("repos");
        assert.deepEqual(first.win.picker().rows, ["gh:o/new", "gh:o/s", "gh:o/r"], "what a forge failed on stays");
        assert.ok(first.win.picker().texts.includes("cf is away"));
        assert.deepEqual(first.app.stored.repos, repos, "and is not saved");

        // The app again, with a forge that does not answer.
        const app = start([], { repos });
        await settle();
        app.hold = new Promise(() => {});
        const win = openWindow(app);
        win.commands.new();
        await settle();
        assert.deepEqual(win.picker().rows, ["gh:o/r", "gh:o/s"]);
        assert.ok(win.picker().texts.some((t) => t.endsWith(" · refreshing the list")));
        win.type("o/s");
        win.enter();
        app.hold = null;
        app.results.fly = { ok: true, stdout: JSON.stringify(live("A")) };
        win.key("Mod+Enter");
        await settle();
        assert.deepEqual(flown(app)[0].args.slice(-2), ["--repo", "gh:o/s"]);
    },

    // @decision(DL-290)
    async closingTheDialogLeadsBackAndStopsNothing() {
        const { app, win } = await choosing("gh:o/r");
        win.dismiss();
        assert.equal(win.dialog, "", "opened by its command");
        win.commands.sandboxes();
        const openNew = nodes(win.dialogs.sandboxes.render({}, {})).find((n) => n.kind === "button" && n.args[0].key === "spov-new").args[0].onPress;
        openNew();
        await settle();
        const lists = app.lists();
        await pass(120);
        assert.equal(app.lists(), lists, "the sandbox list is not asked for behind it");
        win.picker().press("gh:o/r");
        let release;
        app.hold = new Promise((r) => (release = r));
        app.results.fly = { ok: true, stdout: JSON.stringify(live("A")) };
        win.picker().start.onPress();
        await settle();
        win.dismiss();
        assert.equal(win.dialog, "sandboxes");
        win.dismiss();
        app.sessions = [live("A")];
        release();
        await settle();
        app.procs[0].say(address);
        await settle();
        assert.deepEqual([win.dialog, win.tabs.length], ["", 1]);
    },

    async anOlderPluginSaysSo() {
        for (const [view, stale] of [[{ installed: true, current: false }, true], [{ installed: true, current: true }, false], [{ installed: false }, false]]) {
            delete require.cache[require.resolve(path.join(dir, "app.js"))];
            const real = JSON.stringify(view);
            const app = start([]);
            app.results["desktop-plugin"] = { ok: true, stdout: real };
            await settle();
            assert.equal(app.value.stale, stale);
        }
    },

    async wordsReadAsMeant() {
        assert.equal(words.failure("booting...\nspov: warning: no identity\nspov: commit or stash first\n"), "commit or stash first");
        assert.equal(words.failure("just this\n"), "just this");
        assert.equal(words.failure(""), "spov failed without saying why");
        assert.equal(words.refused("inside a git checkout, fly syncs it by default: this has no commits; or pass --no-sync to launch without it"), "This has no commits");
        assert.equal(words.refused("too many sandboxes are running"), "Too many sandboxes are running");
        assert.equal(words.name({ name: "x", title: "a\u202eb\u0007" }), "a b");
        assert.equal(words.facts(live("A", { estimated_cost: 0.128 }), Date.parse("2026-01-01T01:05:00Z")), "running 1h 05m · o/r · sandbox about $0.13");
        assert.equal(words.repos({ clones: ["o/r", "g/sub/p"] }), "o/r, g/sub/p");
        assert.equal(words.repos({}), "");
        assert.match(words.stopQuestion({ ending: { resume: "snapshot", kept_hours: 168 } }), /as they are for up to 7 days\./);
        assert.match(words.stopQuestion({ ending: { resume: "transcript" } }), /not pushed is lost/);
        assert.equal(words.resumeQuestion(stopped("B")), null);
        assert.match(words.resumeQuestion({ resume: { mode: "transcript" } }), /Uncommitted changes/);
        assert.match(words.landed({ in_place: true, branch: "main" }, "/r"), /in \/r, on main/);
        assert.match(words.landed({ fallback_branch: "spov/a", reason: "main moved" }, "/r"), /new branch, spov\/a, in \/r\. main moved\./);
        const quiet = { why: "", connecting: false, busy: "", loaded: true, error: "" };
        assert.ok(words.cover(undefined, { ...quiet, loaded: false }).waiting, "nothing is said to be gone before spov was asked");
        assert.equal(words.cover(undefined, { ...quiet, error: "away" }).act, "again");
        assert.match(words.landed({ fallback_branch: "spov/a", vetoed: true }, "/r"), /Read it before you check it out/);
        assert.deepEqual(words.cover(stopped("A"), { ...quiet, why: "stopped" }), { title: "This sandbox has stopped", text: "", act: "resume", button: "Resume" });
        assert.equal(words.cover(stopped("A"), { ...quiet, why: "stopped after 30 minutes without activity" }).text, "Stopped after 30 minutes without activity.");
        assert.equal(words.cover(live("A"), quiet).act, "connect");
        assert.ok(words.cover(live("A"), { ...quiet, connecting: true }).waiting);
        assert.ok(words.cover(stopped("A"), { ...quiet, busy: "Resuming the sandbox" }).waiting);
        assert.equal(words.cover(stopped("A", { resume: undefined }), quiet).act, undefined);
        assert.equal(words.cover(undefined, quiet).act, undefined);

        const some = words.listing({
            repos: [{ platform: "gh", owner: "acme", name: "web", archived: true }],
            platforms: [{ platform: "gh", tier: "user" }, { platform: "cf", tier: "org" }, { platform: "gl", tier: "none" }],
            warnings: ["a\u202eb"],
        });
        assert.deepEqual(some, { list: [{ platform: "gh", path: "acme/web", archived: true }], platforms: ["gh", "cf"], warnings: ["a b"] });
        const refs = (search) => words.found(some, search).map(words.ref);
        assert.deepEqual(refs(" WEB acme "), ["gh:acme/web"]);
        assert.deepEqual(refs("gh web"), ["gh:acme/web"]);
        assert.deepEqual(refs("acme/we"), ["gh:acme/web", "gh:acme/we", "cf:acme/we"], "a name typed halfway finds the listed one first");
        for (const part of ["gh:", "gh:ac", "gh:acme web"]) assert.deepEqual(refs(part), ["gh:acme/web"]);
        assert.deepEqual(refs("gl:group/sub/p"), ["gl:group/sub/p"]);
        assert.deepEqual(refs("--repo/x"), []);
        assert.deepEqual(words.reconciled([{ platform: "", path: "ACME/web" }, { platform: "gh", path: "acme/web" }], some.list), [{ platform: "gh", path: "acme/web" }]);

        const many = Array.from({ length: 12 }, (_, i) => stopped(`B${i}`));
        const shown = words.shown([live("A"), live("J", { job: {} }), stopped("X", { resume: undefined }), ...many]);
        assert.deepEqual([shown.live.length, shown.stopped.length], [1, 10]);
    },
};

if (scenario === "names") {
    console.log(Object.keys(scenarios).join("\n"));
} else {
    let finished = false;
    process.on("exit", (code) => {
        if (!finished && code === 0) process.exitCode = 1;
    });
    scenarios[scenario]().then(
        () => {
            finished = true;
        },
        (e) => {
            console.error(e);
            process.exit(1);
        },
    );
}
