// The process half: runs the spov CLI, keeps the list of sessions, and
// lists them as servers. It holds no credential. Windows ask it through
// the `spov` contract and read the answers from what it publishes.

const plugin = require("@opencode/plugin");
const words = require("./words");
const installed = require("./installed");

const LEAVE_SECONDS = 30;
const FOLDERS_KEPT = 200;
const LAUNCH_SECONDS = 900;
// It may start a local server and ask every forge.
const REPOS_SECONDS = 120;
const ANSWERS_KEPT = 32;
const REPOS_KEPT = 5000;
const EXPORT_SECONDS = 60;
const CHILDREN_PAGE = 100;
const MESSAGES_PAGE = 50;
// What spov takes at most, so a longer read is not finished.
const EXPORT_CHARS = 128 * 1024 * 1024;
const EXPORT_CONVERSATIONS = 800;
const FLY = ["fly", "--no-attach", "--json", "--plain"];

module.exports = plugin.defineApp((ctx) => {
    const Process = ctx.GetService("Process");
    const Contracts = ctx.GetService("Contracts");
    const App = ctx.GetService("App");
    const Store = ctx.GetService("Store");
    const Server = ctx.GetService("Server");

    // Session id to the folder it was sent from.
    const origins = Store.Value("origins", {});
    const conns = {};
    // Why a sandbox's connection ended, by session.
    const ended = {};
    const answers = {};
    // Each window's own report: the sandboxes its tabs show, whether the
    // list is open and the window visible.
    const windows = {};
    let census = 0;
    let sessions = [];
    let error = "";
    let loaded = false;
    let busy = "";
    let stale = false;
    let revision = 0;

    const source = ctx.AddServerSource({
        id: "spov",
        title: "spov sandboxes",
        order: 1,
        // The sandbox's stream dropped: most often it has stopped.
        reconnect: () => refresh(),
    });

    const find = (id) => sessions.find((s) => s.id === id);
    const reports = () => Object.values(windows);
    const hasTab = (id) => reports().some((w) => w.tabs.includes(id));
    const answered = () => reports().filter((w) => w.census === census).length;
    const allAnswered = () => answered() >= App.HostWindowCount();

    function publish() {
        // Only a sandbox a tab shows is `ready`: the app holds a stream to
        // every ready server, which keeps the sandbox billing. A stopped
        // one stays an entry while a tab shows it, or the tab would go.
        // @decision(DL-282)
        const shown = sessions.filter((s) => !s.job && (words.live(s) || hasTab(s.id)));
        const older = [...new Set(reports().flatMap((w) => w.tabs))].filter((id) => !find(id));
        const entries = shown
            .concat(older.map((id) => ({ id, name: "spov sandbox", state: "stopped" })))
            .map((s) => {
                const c = conns[s.id];
                const entry = {
                    id: s.id,
                    name: words.name(s),
                    label: "spov",
                    state: c ? c.state : "stopped",
                    listed: words.live(s),
                    managed: true,
                };
                if (c && c.http) entry.http = c.http;
                return entry;
            });
        // The app drops the tabs of a server missing from a complete list,
        // so it is complete only once every window has said what it shows.
        source.SetEntries(entries, loaded && error === "" && allAnswered());
        const connecting = Object.keys(conns).filter((id) => conns[id].state === "starting");
        revision += 1;
        Contracts.Provide("spov", {
            sessions, error, loaded, busy, stale, revision, census, connecting,
            ended: { ...ended }, answers: { ...answers }, origins: origins.Get() || {},
            request, report, gone,
        });
    }

    // Runs spov with `feed` writing its stdin, and answers as RunAsync
    // does. A feed that fails ends it, before it has read enough to act.
    async function fed(spec, feed) {
        const p = Process.Spawn({ ...spec, keepStdin: true });
        const said = { stdout: "", stderr: "" };
        p.Output.Connect((stream, chunk) => {
            said[stream] = `${said[stream]}${chunk}\n`;
        });
        // A write is refused, and lost, until the process has started, and
        // it counts as running before that.
        while (p.Running() && !p.Write("")) await task.wait(0.05);
        const over = {};
        try {
            await feed((text) => {
                if (!p.Write(text)) throw over;
            });
            p.Write("", true);
        } catch (e) {
            // A process that stopped listening is ending, and says why.
            if (e !== over) {
                p.Kill();
                return { ok: false, unfed: words.plain(e.message) };
            }
        }
        const exit = await p.WaitAsync();
        return { ...exit, ...said, ok: exit.code === 0 && !exit.killed };
    }

    // Runs spov to its end. Its stdin is closed, so it never asks, unless
    // `feed` writes it.
    async function run(args, cwd, timeout, feed) {
        const spec = { program: installed.spov, args, cwd, timeout: timeout || 60 };
        const out = feed ? await fed(spec, feed) : await Process.RunAsync(spec);
        if (out.unfed) return { ok: false, unfed: true, error: out.unfed };
        // A folder that is gone fails the start as a missing program does.
        if (out.error && cwd && (await Process.RunAsync({ program: installed.spov, args: ["version"], timeout: 10 })).ok) {
            return { ok: false, noFolder: true, error: `${words.plain(cwd)} is not there any more.` };
        }
        if (out.ok) return { ok: true, stdout: out.stdout };
        if (out.timedOut) return { ok: false, error: "spov took too long to answer." };
        if (out.error) {
            return { ok: false, error: `spov could not be started (${words.plain(out.error)}). Run \`spov desktop-plugin install\` again.` };
        }
        return { ok: false, error: words.failure(out.stderr) };
    }

    async function runJSON(args, cwd, timeout, feed) {
        const out = await run(args, cwd, timeout, feed);
        if (!out.ok) return out;
        try {
            return { ok: true, view: JSON.parse(out.stdout) };
        } catch (e) {
            return { ok: false, error: "spov's answer could not be read. Update spov, then try again." };
        }
    }

    // ---- The list. @decision(DL-284)

    let timer = null;
    let reading = null;

    function schedule() {
        if (timer !== null) task.cancel(timer);
        timer = null;
        const seconds = words.pause({
            dialog: reports().some((w) => w.dialog),
            visible: reports().some((w) => w.visible),
            live: words.shown(sessions).live.length > 0 || (error !== "" && reports().some((w) => w.tabs.length > 0)),
        });
        if (seconds !== null) timer = task.delay(seconds, refresh);
    }

    // One read at a time; whoever asks during one gets the next.
    async function refresh() {
        while (reading !== null) await reading;
        reading = read();
        try {
            await reading;
        } finally {
            reading = null;
        }
        publish();
        schedule();
    }

    async function read() {
        const out = await runJSON(["ls", "--json", "-n", "200"]);
        loaded = true;
        if (!out.ok) {
            error = out.error;
            return;
        }
        error = "";
        sessions = out.view.sessions || [];
        for (const id of Object.keys(ended)) {
            if (!find(id)) delete ended[id];
        }
        for (const id of Object.keys(conns)) {
            const s = find(id);
            if (conns[id].state === "ready" && !(s && words.live(s))) leave(id);
        }
    }

    // ---- The repositories New sandbox offers, in a contract of their own.
    // The last list outlives the app. @decision(DL-296)
    // @decision(DL-289) @decision(DL-290)

    const saved = Store.Value("repos", { list: [], platforms: [] });
    let repos = { ...saved.Get(), warnings: [], error: "", loaded: false, reading: false };
    let asking = null;

    function publishRepos(change) {
        repos = { ...repos, ...change };
        Contracts.Provide("spov.repos", repos);
    }

    async function readRepos() {
        publishRepos({ reading: true });
        const out = await runJSON(["repos", "--json"], undefined, REPOS_SECONDS);
        if (!out.ok) publishRepos({ reading: false, error: out.error });
        else {
            const read = words.listing(out.view);
            const { incomplete } = out.view;
            publishRepos({ ...(incomplete ? words.filled(read, repos) : read), reading: false, error: "", loaded: true });
            if (!incomplete) saved.Set({ list: read.list.slice(0, REPOS_KEPT), platforms: read.platforms });
        }
        return { ok: true };
    }

    // Windows that ask during a read share it.
    async function listRepos() {
        if (asking === null) asking = readRepos();
        try {
            return await asking;
        } finally {
            asking = null;
        }
    }

    // ---- Connections. @decision(DL-282)

    // Closing its stdin is what ends `attach --serve`.
    function leave(id) {
        const c = conns[id];
        if (!c) return;
        delete conns[id];
        if (c.leaving) task.cancel(c.leaving);
        c.proc.Write("", true);
        task.delay(10, () => {
            if (c.proc.Running()) c.proc.Kill();
        });
    }

    // Ends each connection that no tab has shown for a while.
    function settle() {
        for (const id of Object.keys(conns)) {
            const c = conns[id];
            if (c.state !== "ready") continue;
            if (hasTab(id)) {
                if (c.leaving) task.cancel(c.leaving);
                c.leaving = null;
            } else if (!c.leaving) {
                c.leaving = task.delay(LEAVE_SECONDS, () => {
                    c.leaving = null;
                    if (conns[id] !== c || hasTab(id)) return;
                    leave(id);
                    publish();
                });
            }
        }
    }

    function connect(id) {
        if (conns[id]) {
            // Its tab is on the way, so the wait to leave it starts again.
            if (conns[id].leaving) task.cancel(conns[id].leaving);
            conns[id].leaving = null;
            settle();
            return conns[id].reached;
        }
        const c = { state: "starting", http: null, proc: null, leaving: null, reached: null };
        conns[id] = c;
        delete ended[id];
        c.proc = Process.Spawn({ program: installed.spov, args: ["attach", id, "--serve", "--plain"], keepStdin: true });
        c.reached = new Promise((resolve) => {
            let said = "";
            c.proc.Output.Connect((stream, chunk) => {
                if (stream !== "stdout") {
                    said = (said + chunk + "\n").slice(-8000);
                    return;
                }
                let got;
                try {
                    got = JSON.parse(chunk);
                } catch (e) {
                    return;
                }
                if (got.stopped) {
                    ended[id] = words.plain(got.stopped);
                    publish();
                }
                if (!got.url) return;
                c.state = "ready";
                c.http = { url: got.url };
                resolve({ ok: true, conversation: got.conversation, directory: got.directory });
                settle();
                publish();
            });
            c.proc.Exited.Connect((exit) => {
                const why = exit.error ? `spov could not be started (${words.plain(exit.error)}).` : words.failure(said);
                resolve({ ok: false, error: why });
                if (conns[id] !== c) return;
                if (c.leaving) task.cancel(c.leaving);
                delete conns[id];
                if (!ended[id]) ended[id] = why;
                refresh();
            });
        });
        publish();
        return c.reached;
    }

    // ---- Acts, one at a time.

    async function act(what, fn) {
        if (busy !== "") return { ok: false, error: `${busy} first. Try again when it is done.` };
        busy = what;
        publish();
        try {
            return await fn();
        } finally {
            busy = "";
            await refresh();
        }
    }

    // Listed before its tab opens, which needs its entry.
    function started(view) {
        sessions = [view, ...sessions.filter((s) => s.id !== view.id)];
        return { ok: true, id: view.id };
    }

    async function local(path, server) {
        const out = await Server.RequestAsync("GET", path, undefined, { server, timeout: EXPORT_SECONDS });
        if (!out.ok || !out.json) throw new Error("The conversation could not be read from this computer's OpenCode.");
        return out.json;
    }

    // A page of a conversation's messages, a smaller one when it does not
    // come through: the app bounds an answer's size.
    async function messagePage(path, server, size) {
        for (;;) {
            try {
                return { size, ...(await local(`${path}&limit=${size}`, server)) };
            } catch (e) {
                if (size === 1) throw e;
                size = Math.ceil(size / 5);
            }
        }
    }

    const sessionPath = (id) => `/api/session/${encodeURIComponent(id)}`;

    // The Session.Info of the conversation a tab shows, or of its root.
    async function rootOf({ id, server }) {
        for (;;) {
            const info = (await local(sessionPath(id), server)).data;
            if (!info.parentID) return info;
            id = info.parentID;
        }
    }

    // Writes a conversation as spov takes it: the root's export, then its
    // subagents', each after the one that started it. It goes out a page
    // at a time, since the app's engine cannot hold a long one whole.
    // @decision(DL-293)
    async function writeExports(root, server, write) {
        const infos = [root];
        let sent = 0;
        const put = (text) => {
            sent += text.length;
            if (sent > EXPORT_CHARS) throw new Error("The conversation is too large to send.");
            write(text);
        };
        for (let i = 0; i < infos.length; i += 1) {
            if (infos.length > EXPORT_CONVERSATIONS) throw new Error("The conversation is too large to send.");
            const { id } = infos[i];
            put(`{"info":${JSON.stringify(infos[i])},"messages":[`);
            let query = "order=asc";
            let first = true;
            let size = MESSAGES_PAGE;
            while (query) {
                const page = await messagePage(`${sessionPath(id)}/message?${query}`, server, size);
                size = page.size;
                for (const m of page.data) {
                    put(`${first ? "" : ","}${JSON.stringify(m)}`);
                    first = false;
                }
                query = page.data.length === size && page.cursor && page.cursor.next ? `cursor=${encodeURIComponent(page.cursor.next)}` : "";
            }
            put("]}\n");
            let cursor = "";
            do {
                const page = await local(`/api/session?parentID=${encodeURIComponent(id)}&limit=${CHILDREN_PAGE}${cursor && `&cursor=${encodeURIComponent(cursor)}`}`, server);
                infos.push(...page.data.filter((s) => !infos.some((o) => o.id === s.id)));
                cursor = page.data.length === CHILDREN_PAGE && page.cursor && page.cursor.next ? page.cursor.next : "";
            } while (cursor);
        }
    }

    // `conversation` is {id, server}, or nothing to send only the project.
    // @decision(DL-283) @decision(DL-293)
    const send = ({ directory, conversation }) =>
        act("Starting a sandbox", async () => {
            let root;
            let out;
            if (conversation) {
                try {
                    root = await rootOf(conversation);
                } catch (e) {
                    return { ok: false, error: `${words.plain(e.message)} ${words.UNTICK}` };
                }
                out = await runJSON([...FLY, "--conversation", "-"], directory, LAUNCH_SECONDS, (write) => writeExports(root, conversation.server, write));
                if (out.unfed) return { ok: false, error: `${out.error} ${words.UNTICK}` };
            } else {
                out = await runJSON(FLY, directory, LAUNCH_SECONDS);
            }
            if (!out.ok) return { ...out, error: words.refused(out.error) };
            // Ids sort by age.
            const all = Object.entries({ ...(origins.Get() || {}), [out.view.id]: directory }).sort(([a], [b]) => (a < b ? -1 : 1));
            origins.Set(Object.fromEntries(all.slice(-FOLDERS_KEPT)));
            return root ? { ...started(out.view), sent: root.id } : started(out.view);
        });

    // Launches on the chosen repositories. A failure that may have left a
    // sandbox running says so in `left`.
    // @decision(DL-290)
    const launch = ({ choice }) =>
        act("Starting a sandbox", async () => {
            await refresh();
            const before = new Set(sessions.map((s) => s.id));
            const args = [...FLY, "--no-sync", ...choice.flatMap((c) => ["--repo", words.ref(c)])];
            const out = await runJSON(args, undefined, LAUNCH_SECONDS);
            if (out.ok) return started(out.view);
            await refresh();
            if (error !== "") {
                return { ...out, left: true, error: `${out.error}\nspov could not say whether a sandbox was started. Look at the list before you try again.` };
            }
            if (sessions.some((s) => !s.job && words.live(s) && !before.has(s.id) && words.onRepos(s, choice))) {
                return { ...out, left: true, error: `${out.error}\nA sandbox on the same repositories is running. Open or stop it in the list.` };
            }
            return out;
        });

    const stop = ({ id, folder }) =>
        act(folder ? "Bringing the work back" : "Stopping the sandbox", async () => {
            const args = ["stop", id, "--json"];
            if (folder) args.push("--sync");
            const out = await runJSON(args, folder, LAUNCH_SECONDS);
            if (!out.ok) return out;
            leave(id);
            ended[id] = "";
            return { ok: true, back: out.view.sync_back };
        });

    const resume = ({ id }) =>
        act("Resuming the sandbox", async () => {
            const args = ["resume", id, "--json", "--yes"];
            let out = await runJSON(args, (origins.Get() || {})[id], LAUNCH_SECONDS);
            // Only some resumes need the folder, and spov says when.
            if (out.noFolder) out = await runJSON(args, undefined, LAUNCH_SECONDS);
            if (!out.ok) return out;
            delete ended[id];
            return { ok: true, id: out.view.id };
        });

    const update = () =>
        act("Updating the plugin", async () => {
            const out = await run(["desktop-plugin", "install"]);
            if (out.ok) stale = false;
            return out;
        });

    // A contract's function returns nothing to the other half, so a window
    // asks with a key of its own and reads the answer from `answers`.
    const again = async () => {
        await refresh();
        return error === "" ? { ok: true } : { ok: false, error };
    };
    const kinds = { connect, send, launch, stop, resume, update, again, repos: listRepos };
    function request(key, kind, payload) {
        kinds[kind](payload).then(
            (out) => answer(key, out),
            (e) => answer(key, { ok: false, error: words.plain(e) }),
        );
    }

    function answer(key, out) {
        answers[key] = out;
        for (const old of Object.keys(answers).slice(0, -ANSWERS_KEPT)) delete answers[old];
        publish();
    }

    // ---- What the windows show.

    function report(id, state) {
        const before = windows[id];
        const opened = state.dialog && !(before && before.dialog);
        windows[id] = state;
        const complete = allAnswered();
        // Everyone open has answered: the rest have closed.
        if (complete) {
            for (const w of Object.keys(windows)) {
                if (windows[w].census !== census) delete windows[w];
            }
        }
        settle();
        if (opened) {
            refresh();
            return;
        }
        if (!before || before.census !== state.census || before.tabs.join() !== state.tabs.join()) publish();
        schedule();
    }

    // A window's half went away: reloaded, turned off or closed.
    function gone(id) {
        delete windows[id];
        settle();
        schedule();
    }

    // A closed window may say nothing, so the ones left report again.
    App.HostWindowClosed.Connect(() => {
        census += 1;
        publish();
    });

    publish();
    task.spawn(async () => {
        await refresh();
        // @decision(DL-285)
        const out = await runJSON(["desktop-plugin", "status", "--json"]);
        if (out.ok && out.view.installed && !out.view.current) {
            stale = true;
            publish();
        }
    });
});
