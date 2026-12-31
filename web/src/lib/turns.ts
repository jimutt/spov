import type { LogEvent } from "./api/live";
import { AskOpened } from "./asks";
import { TurnEnders, isChildFrame } from "./steer";
import { messageKey, toolInput } from "./timeline";

/**
 * One thing a person asked for in the main conversation, and what came of
 * it, read from the log the page holds.
 *
 * @decision(DL-313)
 */
export interface Turn {
  /** The message's own entry in the transcript. */
  key: string;
  ask: string;
  /** The last thing the agent said in it. */
  answer: string;
  from: number;
  /** When it ended, undefined while it runs. */
  to: number | undefined;
  calls: number;
  files: string[];
  failed: boolean;
  /** The session ended in the middle of it. */
  cut: boolean;
}

/** What a stretch of the log did, counted. @decision(DL-312) */
export interface Tally {
  files: string[];
  commands: number;
  messages: number;
  calls: number;
  /** The last call's own line, "" for none. */
  doing: string;
}

const Enqueued = "session.inbox.enqueued";
const Delivered = "session.inbox.delivered";
/** The tools that change a file they name. */
const Edits = new Set(["edit", "write", "patch", "apply_patch", "multiedit"]);

/** filesOf is what an edit names: its path, or a patch's own headings. A
 *  long input arrives cut short, so it is read as text, not as JSON. */
function filesOf(input: string): string[] {
  const text = (raw: string) => {
    try {
      return JSON.parse(`"${raw}"`) as string;
    } catch {
      return raw;
    }
  };
  const path = /"(?:path|filePath|file_path)"\s*:\s*"((?:[^"\\]|\\.)*)"/.exec(input);
  if (path) return [text(path[1]).trim()].filter(Boolean);
  return [...input.matchAll(/\*\*\* (?:Add|Update|Delete) File: (.+?)(?=\\n|\\r|\n|"|$)/g)].map((m) => text(m[1]).trim());
}

/** tally counts what the given events did, a subagent's included. A file
 *  counts once the call that changed it succeeded. */
export function tally(events: readonly LogEvent[]): Tally {
  const out: Tally = { files: [], commands: 0, messages: 0, calls: 0, doing: "" };
  const calls = new Map<string, { tool: string; input: string }>();
  const files = new Set<string>();
  let last: { tool: string; input: string } | undefined;
  for (const e of events) {
    const call = calls.get(e.call ?? "");
    if (e.name === "session.tool.input.started") {
      out.calls++;
      calls.set(e.call ?? "", (last = { tool: e.tool ?? "", input: "" }));
      if (e.tool === "shell") out.commands++;
    } else if (e.name === "session.tool.input.ended" && call) {
      call.input = e.text ?? "";
    } else if (e.name === "session.tool.success" && call && Edits.has(call.tool)) {
      filesOf(call.input).forEach((f) => files.add(f));
    } else if (e.name === "session.text.ended" && e.text?.trim()) {
      out.messages++;
    }
  }
  out.files = [...files];
  if (last) out.doing = `${last.tool} ${toolInput(last.input)}`.trim();
  return out;
}

/**
 * turnsOf cuts the main conversation where the agent read each message a
 * person wrote, which is where the transcript has it. One read while a
 * turn runs starts its own, and ends the one before. One still waiting or
 * cancelled has none. `live` is whether a turn is running now: one with no
 * end otherwise was cut off by the session's.
 *
 * An execution starts before the message it reads is delivered, so a start
 * alone does not reopen the turn before; work without a message does.
 */
export function turnsOf(log: readonly LogEvent[], children: ReadonlySet<string>, live: boolean): Turn[] {
  const out: Turn[] = [];
  const written = new Map<string, string>();
  let since: LogEvent[] = [];
  let latest = 0;
  // A start whose message or work is still to come.
  let started = false;
  const close = () => {
    const turn = out.at(-1);
    if (!turn) return;
    const did = tally(since);
    turn.calls = did.calls;
    turn.files = did.files;
  };
  for (const e of log) {
    if (isChildFrame(e, children)) continue;
    const at = Date.parse(e.at);
    latest = at;
    if (e.name === Enqueued && e.role === "user" && e.message) written.set(e.message, e.text?.trim() ?? "");
    if (e.name === Delivered && e.message && written.has(e.message)) {
      close();
      const before = out.at(-1);
      if (before && before.to === undefined) before.to = at;
      out.push({ key: messageKey(e.message), ask: written.get(e.message)!, answer: "", from: at, to: undefined, calls: 0, files: [], failed: false, cut: false });
      written.delete(e.message);
      since = [];
      started = false;
      continue;
    }
    const turn = out.at(-1);
    if (!turn) continue;
    since.push(e);
    if (e.name === "session.execution.started") {
      started = true;
      continue;
    }
    const works = e.name === "session.tool.input.started" || (e.name === "session.text.ended" && !!e.text?.trim());
    if (works && started) {
      turn.to = undefined;
      started = false;
    }
    if (e.name === "session.text.ended" && e.text?.trim()) turn.answer = e.text.trim();
    else if (e.source === "opencode" && TurnEnders.includes(e.name)) {
      // One that ended with nothing done leaves the turn before as it was.
      if (!started || turn.to === undefined) {
        turn.to = at;
        turn.failed = e.name.endsWith(".failed");
      }
      started = false;
    }
  }
  close();
  const last = out.at(-1);
  if (last && last.to === undefined && !live) {
    last.to = Math.max(latest, last.from);
    last.cut = true;
  }
  return out;
}

/** asked counts the messages a person wrote and the agent read, without
 *  working out more. */
export function asked(log: readonly LogEvent[], children: ReadonlySet<string>): number {
  const written = new Set<string>();
  let n = 0;
  for (const e of log) {
    if (!e.message || isChildFrame(e, children)) continue;
    if (e.name === Enqueued && e.role === "user") written.add(e.message);
    else if (e.name === Delivered && written.delete(e.message)) n++;
  }
  return n;
}

/** happened reports whether an event is something a reader would call
 *  progress: a call, words, an ask, or a turn's end. */
export function happened(e: LogEvent): boolean {
  return (
    e.name === "session.tool.input.started" ||
    e.name === "session.text.ended" ||
    AskOpened.has(e.name) ||
    (e.source === "opencode" && TurnEnders.includes(e.name))
  );
}

/** took is a length of time in few words. */
export function took(ms: number): string {
  const mins = Math.round(ms / 60_000);
  if (mins < 1) return "under a minute";
  return mins < 60 ? `${mins} min` : `${Math.floor(mins / 60)} h ${mins % 60} min`;
}

/** gist is how an answer begins: its first sentence or two, without
 *  Markdown's marks. */
export function gist(answer: string): string {
  const plain = answer
    .replace(/```[\s\S]*?(```|$)/g, "")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/^\s*(#+|[-*]|\d+\.)\s+/gm, "")
    .replace(/[*`]/g, "")
    .trim()
    .split(/\n\s*\n/)[0]
    .replace(/\s+/g, " ");
  return plain.match(/^.*?[.!?](?=\s|$)(\s.*?[.!?](?=\s|$))?/)?.[0].trim() ?? plain;
}

/** fileNames is a few files by their last names: "a.ts, b.ts and 3 more". */
export function fileNames(paths: readonly string[], most = 3): string {
  const names = paths.map((p) => p.split("/").at(-1) || p);
  const rest = names.length - most;
  return rest > 0 ? `${names.slice(0, most).join(", ")} and ${rest} more` : names.join(", ");
}
