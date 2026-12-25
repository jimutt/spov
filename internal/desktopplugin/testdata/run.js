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

function start(sessions) {
    const app = { sessions, runs: [], procs: [], entries: [], ready: false, value: null, stored: {}, results: {}, hold: null, open: 1 };
    app.provide = (v) => (app.value = v);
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
        Contracts: { Provide: (_, v) => app.provide(v) },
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
    const win = { commands: {}, toasts: [], tabs: [], server: "local" };
    const changed = signal();
    const provide = app.provide;
    app.provide = (v) => {
        provide(v);
        changed.fire();
    };
    changed.Wait = () => new Promise((r) => changed.Connect(r));
    const services = {
        Contracts: { Use: () => ({ Get: () => app.value, Changed: changed }) },
        App: { VisibilityChanged: signal() },
        Dialog: { Open: () => {}, Close: () => {}, ConfirmAsync: async () => true },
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
        Composer: { Active: () => true, Directory: () => "/home/me/r" },
        System: { RandomId: () => `id${(ids += 1)}` },
        Workspace: {},
    };
    let ids = 0;
    require(path.join(dir, "init.js"))({
        GetService: (n) => services[n],
        Disposing: signal(),
        AddDialog: () => {},
        AddServerSource: (s) => (win.source = s),
        AddTitlebarItem: () => {},
        AddComposerPill: (p) => (win.pill = p),
        AddCommand: (c) => (win.commands[c.id] = c.run),
    });
    return win;
}

const address = { url: "http://127.0.0.1:4000", conversation: "ses_1", directory: "/workspace/r" };

const scenarios = {
    async sendOpensAndLeavingDisconnects() {
        const app = start([]);
        await settle();
        app.report("w1", []);
        app.results.fly = { ok: true, stdout: JSON.stringify(live("A", { sync: {} })) };
        app.sessions = [live("A", { sync: {} })];
        const sent = await app.ask("fly", { directory: "/home/me/r" });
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
        const other = await app.ask("fly", { repo: "o/r" });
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
