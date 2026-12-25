// What the plugin says and how it reads spov's output. It touches nothing
// of the app, so internal/desktopplugin tests it by running it.

const words = {};

// Control and bidirectional characters, which a sandbox could put in a
// title to make it read as something else.
const UNSAFE = /[\u0000-\u0009\u000b-\u001f\u007f-\u009f\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]/g;

words.plain = (text) => String(text || "").replace(UNSAFE, " ").trim();

const MAX_FAILURE = 600;

// Why a command failed, from its stderr: the closing block's failure or
// spov's last error to the end, without the progress lines before it.
words.failure = (stderr) => {
    const lines = words
        .plain(stderr)
        .split("\n")
        .map((l) => l.trimEnd())
        .filter((l) => l.trim() !== "");
    let from = -1;
    lines.forEach((l, i) => {
        if (/^(✗|! )/.test(l) || (/^spov: /.test(l) && !/^spov: (warning|note)\b/.test(l))) from = i;
    });
    const said = (from < 0 ? lines.slice(-3) : lines.slice(from)).join("\n").replace(/^(✗|!|spov:) ?/, "");
    return said.length > MAX_FAILURE ? `${said.slice(0, MAX_FAILURE)}...` : said || "spov failed without saying why";
};

// A refused send without what only the command line can act on.
// @decision(DL-283)
words.refused = (error) => {
    const said = error
        .replace(/^inside a git checkout, fly syncs it by default: /, "")
        .replace(/[,;]? or pass --no-sync( to launch without it)?$/, "");
    return said.charAt(0).toUpperCase() + said.slice(1);
};

words.live = (s) => s.state === "running" || s.state === "starting";

const STOPPED_SHOWN = 10;

// The sessions the list shows. A job's is never one.
words.shown = (sessions) => {
    const mine = sessions.filter((s) => !s.job);
    return {
        live: mine.filter(words.live),
        stopped: mine.filter((s) => !words.live(s) && s.resume).slice(0, STOPPED_SHOWN),
    };
};

words.name = (s) => words.plain(s.title || s.name);

function age(s, now) {
    const minutes = Math.max(0, Math.floor((now - Date.parse(s.run_started_at || s.created_at)) / 60000));
    if (minutes < 60) return `${minutes}m`;
    return `${Math.floor(minutes / 60)}h ${String(minutes % 60).padStart(2, "0")}m`;
}

words.repos = (s) => {
    const repos = (s.clones || []).length ? s.clones : (s.repos || []).map((r) => `${r.owner}/${r.name}`);
    return words.plain(repos.join(", "));
};

words.facts = (s, now) => {
    const parts = [words.repos(s) || "no repository", `sandbox about $${(s.estimated_cost || 0).toFixed(2)}`];
    if (s.state === "running") parts.unshift(`running ${age(s, now)}`);
    else if (words.live(s)) parts.unshift("starting");
    return parts.join(" · ");
};

function kept(hours) {
    if (!hours) return "";
    if (hours === 1) return " for up to 1 hour";
    return hours < 48 ? ` for up to ${hours} hours` : ` for up to ${Math.floor(hours / 24)} days`;
}

words.stopQuestion = (s) => {
    const ending = s.ending || {};
    if (ending.resume === "snapshot") return `You can resume it with its files as they are${kept(ending.kept_hours)}.`;
    return "Resuming it later starts from a fresh clone, so anything not pushed is lost.";
};

// What to ask before a resume, or null when nothing is lost by it.
words.resumeQuestion = (s) =>
    s.resume && s.resume.mode === "transcript"
        ? "Its conversation comes back on a fresh clone. Uncommitted changes and installed packages are gone."
        : null;

// Where a sync-back landed.
words.landed = (back, folder) => {
    if (!back || back.no_changes) return "The sandbox had changed nothing. It is stopped.";
    if (back.in_place) return `The work is in ${words.plain(folder)}, on ${words.plain(back.branch)}. The sandbox is stopped.`;
    const why = back.reason ? ` ${words.plain(back.reason)}.` : "";
    const care = back.vetoed ? " Read it before you check it out." : "";
    return `The work is on a new branch, ${words.plain(back.fallback_branch)}, in ${words.plain(folder)}.${why}${care} The sandbox is stopped.`;
};

// What the panel over a tab says while its sandbox is not connected, for
// session s or undefined.
words.cover = (s, { why, connecting, busy, loaded, error }) => {
    if (!loaded) return { title: "Asking spov about this sandbox", text: "", waiting: true };
    if (!s && error) return { title: "spov could not be asked about this sandbox", text: error, act: "again", button: "Try again" };
    if (!s) return { title: "spov does not list this sandbox", text: "It was removed, or many newer sessions have come since." };
    if (connecting) return { title: "Connecting to the sandbox", text: "", waiting: true };
    // spov's own words for how it ended, unless they are only "stopped".
    const said = why && why !== "stopped" ? `${why[0].toUpperCase()}${why.slice(1)}${/[.!?]$/.test(why) ? "" : "."}` : "";
    if (words.live(s)) {
        const text = said || "Connecting keeps it running, and billing, while its tab is open.";
        return { title: "This sandbox is not connected", text, act: "connect", button: "Connect" };
    }
    if (busy !== "") return { title: `${busy}...`, text: "", waiting: true };
    const cover = { title: "This sandbox has stopped", text: said };
    return s.resume ? { ...cover, act: "resume", button: "Resume" } : cover;
};

// Seconds until the list is asked for again, or null for not until
// something happens.
words.pause = ({ dialog, visible, live }) => {
    if (dialog) return 20;
    return visible && live ? 60 : null;
};

module.exports = words;
