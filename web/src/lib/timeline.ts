import type { LogEvent } from "./api/live";
import { AskOpened, isAskFrame, type Ask } from "./asks";
import { delegatedCalls, pairSubagents, subagentState, type DelegatedCall, type SubagentState } from "./subagent";

/**
 * The session page's timeline: the recorded conversation and the event
 * log, laid on one chronological list. Both come from the store, so
 * both survive the sandbox they were recorded from. Plain data in,
 * plain data out, so it is testable outside the component.
 *
 * @decision(DL-058)
 */

export type Message = {
  /**
   * OpenCode's own message id (msg_…), carried so a client can
   * recognise a message it has already drawn. Empty for a message
   * stored without one.
   *
   * @decision(DL-019) @decision(DL-059)
   */
  id?: string;
  role?: string;
  text?: string;
  at?: string;
  /**
   * Set on a subagent's report to this conversation, which the page
   * never draws as a message.
   *
   * @decision(DL-144)
   */
  report?: Activity["report"];
  /**
   * The skills a person's message attached, as the server names them.
   *
   * @decision(DL-212)
   */
  skills?: Activity["skills"];
  /**
   * The files a message carried, as the server names them.
   *
   * @decision(DL-206)
   */
  attachments?: Activity["attachments"];
  /**
   * Set on a synthetic message OpenCode or a plugin added, never on
   * spov's own.
   *
   * @decision(DL-180)
   */
  injected?: Activity["injected"];
  /**
   * Set on a compaction's stored message: how it ended. A completed
   * one's summary is `text`.
   *
   * @decision(DL-262)
   */
  compaction?: Activity["compaction"];
};
/**
 * `parent` is the OpenCode id of the conversation that started this one as
 * a subagent, absent for a root.
 *
 * @decision(DL-111) @decision(DL-110)
 */
export type Conversation = { id: string; title?: string; parent?: string; messages?: Message[] };

/**
 * childIds is the set of conversations that are a subagent's. A session
 * named by no conversation here is not in it, so it counts as a root.
 *
 * @decision(DL-111)
 */
export function childIds(conversations: readonly Conversation[]): ReadonlySet<string> {
  return new Set(conversations.filter((c) => c.parent).map((c) => c.id));
}

/**
 * renamesMain says a batch of the log renames a root conversation, after
 * which the session's title may have changed: OpenCode's
 * `session.renamed` frame of a conversation with no parent.
 *
 * @decision(DL-151) @decision(DL-149)
 */
export function renamesMain(events: readonly LogEvent[]): boolean {
  return events.some((ev) => ev.name === "session.renamed" && ev.source === "opencode" && !ev.parent);
}

/** The marker the recorder writes when it stops recording a session (DL-131). */
export const RecordingStopped = "spov.recorder.stopped";

/**
 * recordingStopped says the session's recording has stopped: spov's
 * marker is the last thing the log holds from anyone but spov, so no
 * frame of the sandbox's will follow it.
 *
 * @decision(DL-144) @decision(DL-131)
 */
export function recordingStopped(activity: readonly Activity[]): boolean {
  for (let i = activity.length - 1; i >= 0; i--) {
    const ev = activity[i];
    if (ev.source === "spov" && ev.name === RecordingStopped) return true;
    if (ev.source !== "spov") return false;
  }
  return false;
}

/**
 * withLoggedChildren is the conversations plus one for each subagent the
 * log names that they do not list: the server puts each event's
 * conversation's parent on the log, so a child started after the
 * conversations were read is one at once, with no second read. The
 * same array when there is none to add.
 *
 * @decision(DL-144) @decision(DL-111)
 */
export function withLoggedChildren(conversations: Conversation[], activity: readonly Activity[]): Conversation[] {
  let listed: Set<string> | undefined;
  let added: Conversation[] | undefined;
  for (const ev of activity) {
    if (!ev.parent || !ev.session) continue;
    listed ??= new Set(conversations.map((c) => c.id));
    if (listed.has(ev.session)) continue;
    listed.add(ev.session);
    (added ??= []).push({ id: ev.session, parent: ev.parent, messages: [] });
  }
  return added ? [...conversations, ...added] : conversations;
}

/**
 * One frame of the log. It is the stream's event unchanged: the store
 * numbers it, so the page no longer needs an arrival counter of its own.
 *
 * @decision(DL-058)
 */
export type Activity = LogEvent;

/**
 * A seam is one of spov's own markers — where the recorder was not
 * listening, or gave up. Decided by `source`, never by the name: a
 * sandbox chooses event names, and keying on a `spov.` prefix would let
 * it draw a seam of its own wording. The server refuses to store an
 * OpenCode-sourced row claiming `source: "spov"`.
 *
 * @decision(DL-058) @decision(DL-017)
 */
export function isSeam(ev: Activity): boolean {
  return ev.source === "spov";
}

/**
 * Markers spov writes for the audit trail rather than for the reader:
 * who sent a message or ended a turn, as machine identifiers, above a
 * transcript that already carries the words themselves.
 *
 * Not what `isSeam` is keyed on — `source` decides that, since a name
 * is a sandbox's to choose. This is a narrower question asked only of
 * rows already known to be spov's: which describe the recording (shown
 * always) and which are this audit trail (hidden here, shown elsewhere
 * as raw rows if this build doesn't recognise them).
 *
 * @decision(DL-059) @decision(DL-019) @decision(DL-053) @decision(DL-054) @decision(DL-020) @decision(DL-014)
 */
const AuditMarkers = new Set<string>([
  "spov.session.steered",
  "spov.session.message.cancelled",
  "spov.session.permission.replied",
  "spov.session.form.answered",
  "spov.session.form.dismissed",
  "spov.session.model.switched",
  // @decision(DL-260) @decision(DL-262)
  "spov.session.compacted",
  "spov.job.interrupted",
  "spov.job.resumed",
  "spov.job.answered",
]);

/**
 * isAudit reports whether this is one of spov's own rows that belongs
 * in the audit trail rather than in the conversation.
 *
 * @decision(DL-059)
 */
export function isAudit(ev: Activity): boolean {
  return isSeam(ev) && AuditMarkers.has(ev.name ?? "");
}

/**
 * Markers that carry a record for the supervisor to judge from — the
 * plugin's evidence and outcome lines, stored whole. The verdict in the
 * sidebar is what they are read into, so the transcript does not draw
 * them. Asked only of spov's own rows, as `AuditMarkers` is.
 *
 * @decision(DL-058) @decision(DL-051)
 */
const RecordMarkers = new Set<string>(["spov.job.evidence", "spov.job.outcome"]);

/**
 * isRecord reports whether this is one of spov's own rows that holds a
 * record for the verdict rather than anything said to the reader.
 *
 * @decision(DL-058)
 */
export function isRecord(ev: Activity): boolean {
  return isSeam(ev) && RecordMarkers.has(ev.name ?? "");
}

/**
 * Markers that say what spov did with the job rather than that the
 * recording is incomplete: drawn as one of spov's quiet lines, like the
 * stop marker, not across the column as a gap is. Every other marker of
 * spov's stays a seam, including one this build has not heard of.
 *
 * @decision(DL-058) @decision(DL-013) @decision(DL-021) @decision(DL-188)
 */
const NoteMarkers = new Set<string>([
  "spov.job.collected",
  "spov.job.bounded",
  "spov.session.model.custom",
  "spov.session.credentials.renewal.failed",
  "spov.session.model.mode.dropped",
  // @decision(DL-205)
  "spov.recorder.frame.skipped",
  // @decision(DL-217)
  "spov.session.idle.stopped",
]);

/**
 * DividerMarkers are spov's markers of a normal turn in a session's
 * life, drawn as a quiet rule across the column with a short label (a
 * resume), never as a seam: a seam is where the record may be broken.
 *
 * @decision(DL-227)
 */
const DividerMarkers = new Set<string>(["spov.session.resumed"]);

/**
 * ResumedFromTranscript starts a resume marker's text when the session
 * came back without its snapshot. The server writes the same words
 * (TestTheResumeMarkerMatchesTheBrowser).
 *
 * @decision(DL-227)
 */
export const ResumedFromTranscript = "resumed from its transcript";

/**
 * dividerLabel is a divider's short label: "Resumed", and "fresh clone"
 * when the workspace did not come back from a snapshot.
 *
 * @decision(DL-227)
 */
export function dividerLabel(entry: EventEntry): string {
  return entry.text?.startsWith(ResumedFromTranscript) ? "Resumed · fresh clone" : "Resumed";
}

/**
 * The frames that end a compaction, and the names its entry takes.
 *
 * @decision(DL-262)
 */
export const CompactionStarted = "session.compaction.started";
export const CompactionEnded = "session.compaction.ended";
export const CompactionFailed = "session.compaction.failed";

/**
 * compactionLabel is a completed compaction's short label, which says
 * when OpenCode compacted on its own.
 *
 * @decision(DL-262)
 */
export function compactionLabel(c: Compaction): string {
  return c.reason === "auto" ? "Compacted context · automatic" : "Compacted context";
}

/**
 * compactionFailure is a failed compaction's line.
 *
 * @decision(DL-262)
 */
export function compactionFailure(c: Compaction): string {
  const why = (c.error ?? "").trim();
  return why ? `Compaction failed: ${why}` : "Compaction failed";
}

/**
 * SeamTextLimit bounds how much of a seam's text is drawn, in
 * characters. A seam is normally one short sentence but `spov.job.evidence`
 * carries the plugin's whole evidence file, which must not print as
 * unbounded prose.
 *
 * @decision(DL-058)
 */
export const SeamTextLimit = 120;

/**
 * seamText is what a seam actually shows: its text if short enough to
 * read, otherwise the marker's name rather than a truncated head — a
 * head of JSONL reads as though it were the whole payload.
 *
 * @decision(DL-058)
 */
export function seamText(ev: { name?: string; text?: string }): string {
  const text = (ev.text ?? "").trim();
  const name = ev.name ?? "";
  if (!text) return name;
  if (text.length > SeamTextLimit || text.includes("\n")) return name || text.slice(0, SeamTextLimit);
  return text;
}

/**
 * NoteTextLimit bounds a quiet note's text, in characters. A note's
 * text is spov's own sentence, never a payload, so it is longer than a
 * seam's and a long one is shortened rather than replaced by its name.
 *
 * @decision(DL-021)
 */
export const NoteTextLimit = 400;

/**
 * noteText is what a quiet note shows: its text on one line, shortened
 * past NoteTextLimit, or the marker's name when it has none.
 *
 * @decision(DL-021)
 */
export function noteText(ev: { name?: string; text?: string }): string {
  const text = (ev.text ?? "").replace(/\s*\n\s*/g, " ").trim();
  if (!text) return ev.name ?? "";
  return text.length > NoteTextLimit ? text.slice(0, NoteTextLimit - 1).trimEnd() + "…" : text;
}

/**
 * shownWarnings drops a transcript warning once anything is on screen.
 * A warning describes the read that produced it and would otherwise
 * outlive that read as entries keep arriving on the live stream —
 * derived rather than cleared, so a later re-read that finds the same
 * thing again says so again.
 *
 * @decision(DL-017)
 */
export function shownWarnings(warnings: string[], entries: number, quiet = false): string[] {
  if (entries > 0) return [];
  // A session starting, or live with nothing in it yet, is a new one,
  // not a fault: the page says so instead (`openingAsk`).
  return quiet ? warnings.filter((w) => w !== NotRecorded) : warnings;
}

/**
 * NotRecorded is the server's warning for a session with no rows
 * (`notRecorded` in internal/server/transcript.go), word for word.
 *
 * @decision(DL-154)
 */
export const NotRecorded = "nothing has been recorded for this session";

/** Opening is what an empty transcript says in place of a warning. */
export interface Opening {
  ask: string;
  hint: string;
  /** Still starting: drawn with a spinner, and nothing to write into yet. */
  busy: boolean;
}

/**
 * openingAsk is what a transcript says while its session is new or coming
 * back. Starting: the sandbox is booting; with recorded history (`resuming`)
 * it is a resume and says so under the transcript. Live: a question for a
 * person's own session, a quiet line for a job's, whose goal is already on
 * its way. Null once anything is on screen while live, or for any other
 * state.
 *
 * @decision(DL-154) @decision(DL-226) @decision(DL-229)
 */
export function openingAsk(
  entries: number,
  phase: "starting" | "live" | "other",
  job: boolean,
  resuming = entries > 0,
): Opening | null {
  if (phase === "starting" && resuming) {
    return job
      ? { ask: "Resuming the job's sandbox", hint: "The agent carries on once it is up.", busy: true }
      : { ask: "Resuming the session", hint: "Write below — it sends once the agent is ready.", busy: true };
  }
  if (phase === "starting") {
    return job
      ? { ask: "Starting the job's sandbox", hint: "The agent starts on the goal once it is up.", busy: true }
      : { ask: "Starting the sandbox", hint: "Write below — it sends once the agent is ready.", busy: true };
  }
  if (entries > 0) return null;
  if (phase === "live") {
    return job
      ? { ask: "The agent is starting on the job", hint: "Its work shows here as it goes.", busy: false }
      : { ask: "What do you want to work on?", hint: "Write it below and the agent starts.", busy: false };
  }
  return null;
}

/**
 * The marker the plugin says into the session when its loop stops. A
 * fourth place this literal is written, after the Go constant, the
 * JavaScript one and the supervisor's matcher; must not be reworded.
 *
 * @decision(DL-058) @decision(DL-048)
 */
const StopMarker = "SPOV_LOOP_STOPPED";

/**
 * stopNote turns the stop marker into a sentence, or returns null when
 * the text is not one. Fails soft: an unreadable payload returns null
 * and the caller shows the raw line rather than losing the event.
 *
 * @decision(DL-058) @decision(DL-048)
 */
/** TurnLimit is the largest turn count worth believing. */
const TurnLimit = 100_000;

/** ReasonLimit bounds an unrecognised reason, which a sandbox writes. */
const ReasonLimit = 60;

function clampReason(reason: string): string {
  return reason.length <= ReasonLimit ? reason : `${reason.slice(0, ReasonLimit)}…`;
}

export function stopNote(text: string | undefined): string | null {
  const body = (text ?? "").trim();
  if (!body.startsWith(StopMarker)) return null;
  let payload: Record<string, unknown> = {};
  const brace = body.indexOf("{");
  if (brace >= 0) {
    try {
      payload = JSON.parse(body.slice(brace)) as Record<string, unknown>;
    } catch {
      // Fails soft: show the raw line rather than lose the marker.
      return null;
    }
  }
  const reason = typeof payload.reason === "string" ? payload.reason : "";
  // The reasons the plugin actually sends. A pause announces
  // nothing (DL-039), so there is no wording for it here.
  //
  // Object.create(null), not an object literal: the reason comes from a
  // sandbox, and `said["constructor"]` on a plain object would return a
  // function rather than undefined.
  const said: Record<string, string> = Object.assign(Object.create(null), {
    declared: "the agent declared the goal met",
    stopped: "a person stopped the loop",
    "continue-failed": "the loop could not be continued",
    // @decision(DL-049)
    "no-completion-tool": "the completion tool could not be registered",
    // @decision(DL-049)
    "wall-clock": "the job's wall clock ran out",
    // @decision(DL-040)
    denied: "the same call kept being denied",
  });
  const why = said[reason] ?? (reason ? `reason: ${clampReason(reason)}` : "");
  // Number.isInteger alone is not enough: 1e21 passes it and renders as
  // "after 1e+21 turns". The bound is far above any real continuation
  // limit, so it only ever rejects a payload that was never a turn count.
  const claimed = payload.turns;
  const turns =
    typeof claimed === "number" && Number.isInteger(claimed) && claimed >= 0 && claimed <= TurnLimit
      ? claimed
      : null;
  // "0 turns" beside every declared stop would be noise, since the
  // count is of continuations rather than of work done.
  const count = turns && turns > 0 ? ` after ${turns} turn${turns === 1 ? "" : "s"}` : "";
  return why ? `the run stopped: ${why}${count}` : `the run stopped${count}`;
}

/**
 * `at` and `seq` order the list; `key` identifies an entry within it and
 * never changes, so the page can remember a decision about a particular
 * entry across a reconnect. `seq` shifts when a re-read returns more
 * messages; an event's key is its store position, stable across a break.
 *
 * @decision(DL-058)
 */
export interface MessageEntry {
  kind: "message";
  key: string;
  at: number;
  seq: number;
  role: string;
  text: string;
  /**
   * Set on a message this browser sent and the session has not said
   * back yet — the note to draw under it, never an empty string. A note
   * rather than a flag, so this file needs nothing from `steer.ts`.
   *
   * @decision(DL-059)
   */
  pending?: string;
  /**
   * A person's message's id, where it has one: what Cancel names.
   *
   * @decision(DL-019)
   */
  id?: string;
  /**
   * Where a person's message stands, from the stored inbox events. Unset
   * for everything else, and for a message older than the events.
   *
   * @decision(DL-019)
   */
  status?: MessageStatus;
  /** How it was sent and what follows it, from its enqueue. */
  delivery?: string;
  after?: string;
  /**
   * What OpenCode or a plugin added, on a synthetic message spov did not
   * send: the page folds it and never tags it spov.
   *
   * @decision(DL-180)
   */
  injected?: Injected;
  /**
   * The skills a person's message attached, by id and name, as the
   * server names them; never their instructions.
   *
   * @decision(DL-212)
   */
  skills?: SkillRef[];
  /**
   * The files a person's message carried, as the server names them;
   * never their bytes.
   *
   * @decision(DL-206)
   */
  attachments?: AttachmentRef[];
  /**
   * The id under which this page kept the images a pending echo sent;
   * a stored message is looked up by its own id.
   *
   * @decision(DL-206)
   */
  imageKey?: string;
}

/** A file a person's message carried. */
export type AttachmentRef = NonNullable<LogEvent["attachments"]>[number];

/** A skill a person's message attached. */
export type SkillRef = NonNullable<LogEvent["skills"]>[number];

/** What OpenCode or a plugin added to a conversation by itself. */
export type Injected = NonNullable<LogEvent["injected"]>;

/**
 * Where a person's message stands. `unprocessed` is a queued message on
 * a session or job that has ended without reaching it.
 *
 * @decision(DL-019) @decision(DL-048)
 */
export type MessageStatus = "queued" | "processed" | "cancelled" | "unprocessed";

/** A message's status and when it last changed. */
export interface Inbox {
  status: MessageStatus;
  at: number;
  delivery?: string;
  after?: string;
}

const Enqueued = "session.inbox.enqueued";
const Delivered = "session.inbox.delivered";
const Cancelled = "session.inbox.cancelled";

/**
 * messageStatuses reads every person's message's status out of the log:
 * queued from its enqueue, processed from its delivery, cancelled from
 * its cancellation, and unprocessed when `ended` finds it still queued.
 * The sandbox's own frames only; a delivery or cancel with no enqueue
 * before it names nothing this page drew.
 *
 * @decision(DL-019) @decision(DL-048)
 */
export function messageStatuses(activity: Activity[], ended: boolean): Map<string, Inbox> {
  const out = new Map<string, Inbox>();
  for (const ev of activity) {
    if (ev.source !== "opencode" || !ev.message) continue;
    const at = millis(ev.at);
    switch (ev.name) {
      case Enqueued:
        if (ev.role === "user" && !out.has(ev.message)) {
          out.set(ev.message, { status: "queued", at, delivery: ev.delivery, after: ev.after });
        }
        break;
      case Delivered:
        if (out.has(ev.message)) out.set(ev.message, { ...out.get(ev.message)!, status: "processed", at });
        break;
      case Cancelled:
        if (out.get(ev.message)?.status === "queued") {
          out.set(ev.message, { ...out.get(ev.message)!, status: "cancelled", at });
        }
        break;
    }
  }
  if (ended) {
    for (const [id, inbox] of out) {
      if (inbox.status === "queued") out.set(id, { ...inbox, status: "unprocessed" });
    }
  }
  return out;
}

export interface EventEntry {
  kind: "event";
  key: string;
  at: number;
  seq: number;
  name: string;
  text: string;
  /** Whether spov wrote this rather than the sandbox. See isSeam. */
  seam: boolean;
  /** The call a tool event belongs to, from the stream's `call`. */
  call?: string;
  /** The tool's name, on the event of a call that carries it. */
  tool?: string;
  /** Set by `condense` on the one line that stands for a whole call. */
  calls?: ToolCall;
  /**
   * The ask this event opened, drawn as a card (DL-020). Set on a
   * permission.asked or form.created only.
   */
  ask?: Ask;
  /** The conversation an ask was raised in, on an ask only (DL-112). */
  session?: string;
  /**
   * Set on an ask a subagent raised: the subagent's label, which may be
   * empty. Undefined on an ask the root raised (DL-112).
   */
  from?: string;
  /**
   * How a compaction ended, on its one entry; a completed one's summary
   * is `text` (DL-262).
   */
  compaction?: Compaction;
}

/** How a compaction ended, as the server reads it. */
export type Compaction = NonNullable<LogEvent["compaction"]>;

/**
 * compactionKey is what a compaction's live frame and its stored message
 * share: how it ended, why, and its summary or its error.
 *
 * @decision(DL-262)
 */
function compactionKey(c: Compaction, text: string): string {
  return `${c.status}|${c.reason ?? ""}|${c.status === "completed" ? text.trim() : (c.error ?? "")}`;
}

/**
 * One tool call, joined from the events OpenCode sends about it: the
 * name from `tool.input.started`, the input from `tool.input.ended` and
 * the ending from `tool.success` or `tool.failed`.
 *
 * @decision(DL-058)
 */
export interface ToolCall {
  name: string;
  input: string;
  state: "running" | "done" | "failed";
  error: string;
}

/**
 * One subagent, drawn in its parent's transcript as a card at the call
 * that started it (DL-112), else at the child's first entry (DL-111).
 * The child's own entries live in `Timelines.children`. The key is the
 * call's when there is one, so a card keeps its place in the list, and
 * its open state, when the child it was waiting for appears.
 *
 * @decision(DL-111) @decision(DL-112)
 */
export interface SubagentEntry {
  kind: "subagent";
  key: string;
  at: number;
  seq: number;
  /** The child conversation's OpenCode id; "" while the call has no child. */
  id: string;
  /** The parent's call that started it, "" for a child no call claimed. */
  call: string;
  /** The child's title, else the call's description; "" when neither says. */
  title: string;
  /** The agent type the call named, "" when it named none. */
  agent: string;
  state: SubagentState;
  /** How many tool calls the child made. */
  calls: number;
  /** The child's work in counts, as a folded run says it. */
  summary: string;
  /** What the child did last: a tool call or a thought. */
  latest: string;
  /** The child's last words, bounded. */
  final: string;
  /** The child and every conversation under it, whose asks its badge counts. */
  scope: string[];
}

export type Entry = MessageEntry | EventEntry | SubagentEntry;

/** millis parses a timestamp to 0 rather than NaN, which would make the
 *  comparator return NaN and leave the sort order undefined. */
function millis(iso: string | undefined): number {
  const t = Date.parse(iso ?? "");
  return Number.isNaN(t) ? 0 : t;
}

/**
 * spokenBy reports whom an event is quoting, or "" when it is machinery.
 * Matched by name, not by "has text": a retry also carries text, but
 * that is machinery talking about the session.
 *
 * The event's own role wins; the name is only a fallback for an event
 * carrying none (an older server, or an unprojected frame).
 *
 * @decision(DL-058) @decision(DL-045)
 */
function spokenBy(name: string, role?: string): string {
  // The name decides whether this is speech at all; the role only
  // decides whose. Letting a role alone promote an event would widen
  // the predicate to any future frame carrying an item type and text.
  if (name.endsWith(".text.ended")) return (role ?? "").trim() || "assistant";
  // A compaction's inbox item asks for one and says nothing. @decision(DL-262)
  if (name.endsWith(".inbox.enqueued")) return role === "compaction" ? "" : (role ?? "").trim() || "user";
  // OpenCode's own synthetic message, published without the inbox: the
  // stored message repeats it. @decision(DL-180)
  if (name === "session.synthetic" && role === "synthetic") return role;
  return "";
}

/**
 * buildTimeline merges the two sources into one ordered list.
 *
 * Entries with no timestamp sort first among themselves and keep arrival
 * order, rather than being scattered by a NaN comparison.
 */
/**
 * PendingSeq puts an echo after everything else that shares its
 * timestamp. An event's own seq is `seq + pos`, which is a store
 * position and unbounded, so the offset has to be well clear of one —
 * and well inside 2^53, or adding the index to it rounds every echo to
 * the same number and the sort stops distinguishing them.
 *
 * @decision(DL-059)
 */
const PendingSeq = 1e15;

/**
 * WaitingSeq puts a queued message after the log and before the echoes.
 *
 * @decision(DL-019)
 */
const WaitingSeq = PendingSeq / 2;

export interface Pending {
  /** The minted id; the entry's key comes from it and never changes. */
  key: string;
  /**
   * The message's id once the server answered, which the transcript's
   * copy will carry; the entry is keyed by it so the two are one element.
   *
   * @decision(DL-059)
   */
  id?: string;
  /** When the browser sent it. */
  at: number;
  text: string;
  /** What to draw under it. See MessageEntry.pending. */
  note: string;
  /** The skills it attaches. @decision(DL-212) */
  skills?: SkillRef[];
  /** How many images it carried, which the page drew from what it kept. @decision(DL-206) */
  images?: number;
}

/**
 * messageKey is a person's message's entry key, by its id, shared by the
 * echo and the transcript's copy so the page keeps one element as the
 * message arrives.
 *
 * @decision(DL-059)
 */
export function messageKey(id: string): string {
  return `msg:${id}`;
}

/**
 * The main list and each subagent's own, by the child's conversation id.
 *
 * @decision(DL-111)
 */
export interface Timelines {
  entries: Entry[];
  children: Map<string, Entry[]>;
}

/**
 * lay puts one conversation set's messages and events on a list, unsorted.
 * Roots and a child go through it alike; `child` changes who is speaking:
 * a `user` message is the parent agent's task prompt, a quiet row and
 * never a person's bubble, and an inbox frame is never promoted at all.
 *
 * @decision(DL-111) @decision(DL-058)
 */
function lay(conversations: Conversation[], activity: Activity[], child: boolean): { out: Entry[]; seq: number } {
  const out: Entry[] = [];
  // What has already been said, so a promoted event does not repeat
  // words the conversation already carries, or that another promoted
  // event carried first. Only promotion consults this: an event that is
  // never promoted stays a box even when it quotes a message verbatim.
  const said = new Set<string>();
  // The same question asked by identity rather than by wording, for a
  // user frame only, where ids exist to compare. `identified` keeps the
  // text fallback available for a transcript with no ids at
  // all; it is set only by a person's own message, since an assistant
  // id in an otherwise id-less transcript would disable the fallback
  // for the user messages that still need it.
  //
  // It rests on the inbox and the message store naming one message the
  // same way: `storedMessage` reads `inboxID` off the frame and
  // `parseMessages` reads `id` off /message, and two id spaces would
  // render every human message twice. Measured by S-LS1's
  // `steerMessageIDFor`; the text rule does not depend on it.
  //
  // @decision(DL-059) @decision(DL-019)
  const ids = new Set<string>();
  let identified = false;
  // What OpenCode added is joined apart from everything else: by its
  // message id where the frame names one (an inbox item), else by its
  // words among its own kind only, so a short shell output never hides,
  // or is hidden by, someone's message that says the same.
  //
  // @decision(DL-180)
  const injectedIds = new Set<string>();
  const injectedSaid = new Set<string>();
  const remember = (role: string, id: string, body: string) => {
    if (id && role === "user") {
      ids.add(id);
      identified = true;
    }
    // A message of images alone has no words to be known by.
    // @decision(DL-206)
    if (body) said.add(body);
  };
  // The agent's stored messages by their words, waiting for the log's
  // `.text.ended` that carries the same words. A stored message is dated
  // when OpenCode opened it, before the step's reasoning and tool calls;
  // its text event is where the words were finished, so that is where it
  // is drawn.
  //
  // @decision(DL-166)
  const unplaced = new Map<string, MessageEntry[]>();
  // A stored compaction by what its live frame will carry, waiting for
  // that frame, which places it where it ended. @decision(DL-262)
  const compactions = new Map<string, EventEntry[]>();
  let seq = 0;
  conversations.forEach((conv, c) => {
    (conv.messages ?? []).forEach((m, i) => {
      const text = m.text ?? "";
      // @decision(DL-262)
      if (m.compaction) {
        const entry: EventEntry = {
          kind: "event",
          key: m.id ? `c${m.id}` : `m${c}.${i}`,
          at: millis(m.at),
          seq: seq++,
          name: m.compaction.status === "failed" ? CompactionFailed : CompactionEnded,
          text,
          seam: false,
          compaction: m.compaction,
        };
        const k = compactionKey(m.compaction, text);
        compactions.set(k, [...(compactions.get(k) ?? []), entry]);
        out.push(entry);
        return;
      }
      // A message with nothing to show is dropped, not drawn empty: a
      // turn that spent itself on tool calls has no text at all, and a
      // tool's output is already on its own event row.
      //
      // @decision(DL-058)
      // A shell result with no output still says a command ended.
      //
      // @decision(DL-180)
      // A person's message may be images alone. @decision(DL-206)
      const files = !m.injected && m.role === "user" && !child ? (m.attachments ?? []) : [];
      if (!text.trim() && !m.injected?.shell && files.length === 0) return;
      // A subagent's report: its card says what the child concluded.
      //
      // @decision(DL-144)
      if (m.report) return;
      // A child's `user` message is its task prompt, written by the
      // parent agent.
      //
      // @decision(DL-111)
      const role = child && m.role === "user" ? "prompt" : (m.role ?? "");
      const injected = role === "synthetic" ? m.injected : undefined;
      if (injected) {
        if (m.id) injectedIds.add(m.id);
        injectedSaid.add(text.trim());
      } else remember(role, m.id ?? "", text.trim());
      const entry: MessageEntry = {
        kind: "message",
        key: `m${c}.${i}`,
        at: millis(m.at),
        seq: seq++,
        role,
        text: role === "prompt" ? taskOf(text) : text,
      };
      if (m.id && role === "user") {
        entry.id = m.id;
        entry.key = messageKey(m.id);
      }
      // @decision(DL-212)
      if (role === "user" && m.skills?.length) entry.skills = m.skills;
      // @decision(DL-206)
      if (role === "user" && files.length > 0) entry.attachments = files;
      // @decision(DL-180)
      if (injected) entry.injected = injected;
      if (role === "assistant") unplaced.set(text.trim(), [...(unplaced.get(text.trim()) ?? []), entry]);
      out.push(entry);
    });
  });

  for (const ev of activity) {
    // See AuditMarkers: not a message, not an event box, not a seam.
    //
    // @decision(DL-059)
    if (isAudit(ev)) continue;
    // @decision(DL-058)
    if (isRecord(ev)) continue;
    // An ask is one card where it was asked; the frames that settle it
    // are read into its status (askStates), not drawn.
    //
    // @decision(DL-020)
    if (isAskFrame(ev)) {
      if (AskOpened.has(ev.name)) {
        out.push({
          kind: "event",
          key: `e${ev.pos}`,
          at: millis(ev.at),
          seq: seq + ev.pos,
          name: ev.name,
          text: "",
          seam: false,
          ask: ev.ask!,
          session: ev.session,
        });
      }
      continue;
    }
    // A subagent's report is neither a message nor a line: its card
    // says what the child concluded.
    //
    // @decision(DL-144)
    if (ev.report) continue;
    const name = ev.name ?? "";
    const text = ev.text ?? "";
    const at = millis(ev.at);
    // A compaction's end: its stored message where the transcript holds
    // one, moved to where it ended, else the frame's own entry.
    //
    // @decision(DL-262)
    if (ev.compaction && !isSeam(ev)) {
      const waiting = compactions.get(compactionKey(ev.compaction, text));
      const stored = waiting?.shift();
      if (stored) {
        stored.at = at;
        stored.seq = seq + ev.pos;
        continue;
      }
      out.push({ kind: "event", key: `e${ev.pos}`, at, seq: seq + ev.pos, name, text, seam: false, compaction: ev.compaction });
      continue;
    }
    // `seq + pos` continues past the messages read before this event, so
    // an undated event still lands after an undated message, and the
    // log's own order is kept among events.
    const pos = ev.pos;
    // A seam is never promoted to speech: it is spov talking about the
    // recording, not anyone talking in the session.
    const seam = isSeam(ev);
    const spoke = seam ? "" : spokenBy(name, ev.role);
    // A child's inbox frame is the parent agent's prompt, never a
    // person's message: it repeats the prompt row or stays an event.
    //
    // @decision(DL-111)
    if (child && spoke === "user") {
      if (said.has(text.trim())) continue;
    } else if (spoke === "synthetic" && ev.injected) {
      // @decision(DL-180)
      const body = text.trim();
      const id = ev.message ?? "";
      if (id ? injectedIds.has(id) : injectedSaid.has(body)) continue;
      if (!body && !ev.injected.shell) continue;
      if (id) injectedIds.add(id);
      injectedSaid.add(body);
      out.push({ kind: "message", key: `e${pos}`, at, seq: seq + pos, role: spoke, text, injected: ev.injected });
      continue;
    } else if (spoke && (text.trim() || (spoke === "user" && (ev.attachments?.length ?? 0) > 0 && ev.message))) {
      // `.trim()`, not raw truthiness: "\n" is truthy and would promote a
      // bare newline to a speaker block with nothing readable in it.
      //
      // @decision(DL-058)
      const body = text.trim();
      // The id decides for a person's own words, and only where there
      // are ids to decide with. Everything else keeps the text rule.
      const id = spoke === "user" ? (ev.message ?? "") : "";
      const already = id ? ids.has(id) || (!identified && said.has(body)) : said.has(body);
      if (already) {
        // @decision(DL-166)
        // Taken only when it moves: an older event whose own message the
        // transcript no longer holds must not use up a newer one.
        const waiting = spoke === "assistant" ? unplaced.get(body) : undefined;
        const stored = waiting?.[0];
        if (stored && at >= stored.at) {
          waiting!.shift();
          stored.at = at;
          stored.seq = seq + pos;
        }
        continue;
      }
      remember(spoke, id, body);
      const entry: MessageEntry = { kind: "message", key: id ? messageKey(id) : `e${pos}`, at, seq: seq + pos, role: spoke, text };
      if (id) entry.id = id;
      // @decision(DL-212)
      if (spoke === "user" && ev.skills?.length) entry.skills = ev.skills;
      // @decision(DL-206)
      if (spoke === "user" && ev.attachments?.length) entry.attachments = ev.attachments;
      out.push(entry);
      continue;
    }
    const entry: EventEntry = { kind: "event", key: `e${pos}`, at, seq: seq + pos, name, text, seam };
    if (!seam && ev.call) entry.call = ev.call;
    if (!seam && ev.tool) entry.tool = ev.tool;
    out.push(entry);
  }
  return { out, seq };
}

/**
 * SubagentPreamble is the line OpenCode puts before every task it hands a
 * subagent (spike S-SA1). It says nothing the card does not, so the
 * prompt row drops it.
 *
 * @decision(DL-112)
 */
export const SubagentPreamble = "You are a subagent spawned by another session.";

/** taskOf is a child's prompt without OpenCode's preamble. */
export function taskOf(text: string): string {
  const t = text.trimStart();
  return t.startsWith(SubagentPreamble) ? t.slice(SubagentPreamble.length).trimStart() || text : text;
}

function byTime(a: Entry, b: Entry): number {
  return a.at - b.at || a.seq - b.seq;
}

/**
 * labelOf is what a subagent is called: its conversation's title, else
 * the description its call carried.
 */
function labelOf(conv: Conversation | undefined, call: DelegatedCall | undefined): string {
  return (conv?.title ?? "").trim() || call?.description || "";
}

/** FinalLimit bounds the child's closing words kept for its card. */
const FinalLimit = 1500;

/**
 * latestAction is the one line that says what a subagent did last: its
 * newest tool call, else its newest thought.
 *
 * @decision(DL-112)
 */
export function latestAction(events: EventEntry[]): string {
  for (let i = events.length - 1; i >= 0; i--) {
    const e = events[i];
    if (e.calls) return oneLine(`${e.calls.name || "tool"} ${toolInput(e.calls.input)}`);
    if (e.name === Thought && e.text.trim()) return oneLine(`thinking ${e.text}`);
  }
  return "";
}

/**
 * pendingAskIds lists the asks still waiting on the reader that were
 * raised in a conversation of `scope`, in the order they are drawn. A
 * card's badge counts these and its press scrolls to the first.
 *
 * @decision(DL-112) @decision(DL-020)
 */
export function pendingAskIds(
  entries: readonly Entry[],
  states: ReadonlyMap<string, { status: string }>,
  scope: readonly string[],
): string[] {
  const out: string[] = [];
  for (const e of entries) {
    if (e.kind !== "event" || !e.ask || !e.session || !scope.includes(e.session)) continue;
    if (states.get(e.ask.id)?.status === "pending") out.push(e.ask.id);
  }
  return out;
}

/**
 * buildTimelines partitions its input by conversation before any speaker
 * rule: the roots are drawn as one list, each child as a list of its own
 * built by the same code. Only the roots' frames feed the reader's rules
 * (a person's message, its status, the echoes), so a subagent never
 * speaks as the reader. A frame naming no listed child is a root's.
 *
 * A subagent is one card in its parent's list, at the call that started
 * it (`pairSubagents`); a child's own children are cards in its list. An
 * ask a child raised stays in the main list, naming where it came from.
 *
 * @decision(DL-111) @decision(DL-112) @decision(DL-059) @decision(DL-019)
 */
export function buildTimelines(
  conversations: Conversation[],
  activity: Activity[],
  pending: Pending[] = [],
  ended = false,
): Timelines {
  const kids = childIds(conversations);
  const rootActivity: Activity[] = [];
  const byChild = new Map<string, Activity[]>();
  for (const ev of activity) {
    // An ask stays where the reader can answer it, whoever asked.
    if (ev.session && kids.has(ev.session) && !isAskFrame(ev)) {
      const list = byChild.get(ev.session);
      if (list) list.push(ev);
      else byChild.set(ev.session, [ev]);
    } else {
      rootActivity.push(ev);
    }
  }

  const { out, seq } = lay(
    conversations.filter((c) => !c.parent),
    rootActivity,
    false,
  );

  // Whose list a child is drawn in: its parent's, when that is itself a
  // child, else the main list. A parent loop is broken at the child
  // that closes it, so none is lost.
  const parents = new Map<string, string>();
  for (const c of conversations) if (c.parent) parents.set(c.id, kids.has(c.parent) && c.parent !== c.id ? c.parent : "");
  for (const id of parents.keys()) {
    const seen = new Set([id]);
    for (let p = parents.get(id); p; p = parents.get(p)) {
      if (seen.has(p)) {
        parents.set(id, "");
        break;
      }
      seen.add(p);
    }
  }
  const under = new Map<string, Conversation[]>();
  for (const c of conversations) {
    if (!c.parent) continue;
    const owner = parents.get(c.id) ?? "";
    const list = under.get(owner);
    if (list) list.push(c);
    else under.set(owner, [c]);
  }
  const scopeOf = (id: string): string[] => [id, ...(under.get(id) ?? []).flatMap((c) => scopeOf(c.id))];

  const children = new Map<string, Entry[]>();
  const labels = new Map<string, string>();
  // The frames of a child a call names that no conversation lists as one
  // (a log from before parentage): its own frames still say how it is
  // going, though they are drawn as a root's. Grouped by session once.
  //
  // @decision(DL-144)
  let unlisted: Map<string, Activity[]> | undefined;
  // How each child last reported it ended, from its reports to its
  // parent, on the log or in the transcript.
  //
  // @decision(DL-144)
  const reported = new Map<string, string>();
  for (const c of conversations) for (const m of c.messages ?? []) if (m.report?.child) reported.set(m.report.child, m.report.state ?? "");
  for (const ev of activity) if (ev.report?.child) reported.set(ev.report.child, ev.report.state ?? "");
  const unlistedFrames = (id: string): Activity[] | undefined => {
    if (!id || kids.has(id)) return undefined;
    if (!unlisted) {
      unlisted = new Map();
      for (const e of activity) {
        if (!e.session || kids.has(e.session)) continue;
        const list = unlisted.get(e.session);
        if (list) list.push(e);
        else unlisted.set(e.session, [e]);
      }
    }
    return unlisted.get(id);
  };

  // place draws the subagents of one list: a card for each call to a
  // subagent tool, at that call, and one for each child no call claims,
  // at its first entry. The calls' own lines leave the list.
  //
  // @decision(DL-112)
  const place = (owner: string, own: Activity[], entries: Entry[], base: number): Entry[] => {
    const here = under.get(owner) ?? [];
    const calls = delegatedCalls(own);
    if (here.length === 0 && calls.length === 0) return entries;
    for (const conv of here) {
      const events = byChild.get(conv.id) ?? [];
      const laid = lay([conv], events, true);
      children.set(conv.id, place(conv.id, events, laid.out, laid.seq).sort(byTime));
    }
    const firstOf = (id: string) => (byChild.get(id) ?? []).reduce((n, e) => Math.min(n, e.pos), Infinity);
    const { byCall, followUps, standalone } = pairSubagents(
      calls,
      here.map((c) => ({ id: c.id, first: firstOf(c.id) })),
    );
    const cardFor = (key: string, at: number, seq: number, call?: DelegatedCall, conv?: Conversation): SubagentEntry => {
      const mine = conv ? (children.get(conv.id) ?? []) : [];
      const plain = condense(mine).filter((e): e is EventEntry => e.kind === "event" && !e.seam);
      const closing = mine.filter((e): e is MessageEntry => e.kind === "message" && e.role === "assistant").pop();
      const label = labelOf(conv, call);
      if (conv) labels.set(conv.id, label);
      return {
        kind: "subagent",
        key,
        at,
        seq,
        id: conv?.id ?? "",
        call: call?.call ?? "",
        title: label,
        agent: call?.agent ?? "",
        state: subagentState(conv ? (byChild.get(conv.id) ?? []) : unlistedFrames(call?.child ?? ""), call, ended, reported.get(conv?.id ?? call?.child ?? "")),
        calls: plain.filter((e) => e.calls).length,
        summary: runSummary(plain),
        latest: latestAction(plain),
        final: (closing?.text ?? "").trim().slice(0, FinalLimit),
        scope: conv ? scopeOf(conv.id) : [],
      };
    };
    const delegated = new Set<string>();
    const cards: Entry[] = [];
    for (const call of calls) {
      if (followUps.has(call.call)) continue;
      delegated.add(call.call);
      const opened = entries.find((e) => e.kind === "event" && e.key === `e${call.start}`);
      const conv = here.find((c) => c.id === byCall.get(call.call));
      cards.push(cardFor(`sub:${call.call}`, opened?.at ?? call.at, opened?.seq ?? base + call.start, call, conv));
    }
    for (const id of standalone) {
      const conv = here.find((c) => c.id === id)!;
      const mine = children.get(id) ?? [];
      if (mine.length === 0) continue;
      const at = mine.reduce((n, e) => (n === 0 || (e.at !== 0 && e.at < n) ? e.at : n), 0);
      cards.push(cardFor(`sub:${id}`, at, base + firstOf(id), undefined, conv));
    }
    return [...entries.filter((e) => !(e.kind === "event" && !e.seam && e.call && delegated.has(e.call))), ...cards];
  };
  const placed = place("", rootActivity, out, seq);
  if (placed !== out) {
    out.length = 0;
    // A loop, not a spread: a long log would overflow the call.
    for (const e of placed) out.push(e);
  }

  // An ask a child raised says where it came from.
  for (const e of out) {
    if (e.kind === "event" && e.ask && e.session && labels.has(e.session)) e.from = labels.get(e.session);
  }

  // A person's message is drawn where it was read: at its delivery once
  // processed, and below everything else while it still waits.
  //
  // @decision(DL-019)
  const statuses = messageStatuses(rootActivity, ended);
  const last = out.reduce((n, e) => (e.at > n ? e.at : n), 0);
  let waiting = 0;
  for (const e of out) {
    if (e.kind !== "message" || !e.id) continue;
    const inbox = statuses.get(e.id);
    if (!inbox) continue;
    e.status = inbox.status;
    if (inbox.delivery) e.delivery = inbox.delivery;
    if (inbox.after) e.after = inbox.after;
    if (inbox.status === "processed") e.at = inbox.at;
    if (inbox.status === "queued" || inbox.status === "unprocessed") {
      e.at = Math.max(e.at, last);
      e.seq = WaitingSeq + waiting++;
    }
  }

  // Echoes last, and their timestamp is floored to whatever is already
  // on screen: `at` is this browser's clock, not the sandbox's.
  //
  // @decision(DL-059)
  if (pending.length > 0) {
    pending.forEach((p, i) => {
      out.push({
        kind: "message",
        key: messageKey(p.id || p.key),
        at: Math.max(p.at, last),
        seq: PendingSeq + i,
        role: "user",
        text: p.text,
        pending: p.note,
        ...(p.skills?.length ? { skills: p.skills } : {}),
        // @decision(DL-206)
        ...(p.images ? { imageKey: p.id || p.key } : {}),
      });
    });
  }

  return { entries: out.sort(byTime), children };
}

/** buildTimeline is the main list of `buildTimelines`. */
export function buildTimeline(
  conversations: Conversation[],
  activity: Activity[],
  pending: Pending[] = [],
  ended = false,
): Entry[] {
  return buildTimelines(conversations, activity, pending, ended).entries;
}

/**
 * A message on its own, a seam on its own, or a run of consecutive
 * structural events.
 */
export type Block =
  | { kind: "message"; key: string; entry: MessageEntry }
  | { kind: "seam"; key: string; entry: EventEntry }
  | { kind: "note"; key: string; entry: EventEntry }
  | { kind: "divider"; key: string; entry: EventEntry }
  | { kind: "compaction"; key: string; entry: EventEntry & { compaction: Compaction } }
  | { kind: "ask"; key: string; entry: EventEntry & { ask: Ask } }
  | { kind: "subagent"; key: string; entry: SubagentEntry }
  | { kind: "events"; key: string; events: EventEntry[] };

/**
 * CollapseFrom is the shortest run worth collapsing. The control sits
 * inside the run's first row, so two is already a saving.
 *
 * @decision(DL-058)
 */
export const CollapseFrom = 2;

/**
 * blocksOf groups consecutive structural events into runs. A message
 * always breaks a run, so a collapsed run can never hide what anyone
 * said, and a seam is never folded into one either — a gap must stay
 * visible. A run is identified by its first entry's key, so a run the
 * reader expanded stays expanded when the next event lands.
 *
 * @decision(DL-058)
 */
export function blocksOf(entries: Entry[]): Block[] {
  const out: Block[] = [];
  for (const entry of entries) {
    if (entry.kind === "message") {
      out.push({ kind: "message", key: entry.key, entry });
      continue;
    }
    // A subagent's row breaks a run as a message does.
    //
    // @decision(DL-111)
    if (entry.kind === "subagent") {
      out.push({ kind: "subagent", key: entry.key, entry });
      continue;
    }
    // An ask breaks a run as a message does: it must never be folded away.
    //
    // @decision(DL-020)
    if (entry.ask) {
      out.push({ kind: "ask", key: entry.key, entry: { ...entry, ask: entry.ask } });
      continue;
    }
    // A compaction breaks a run: it is where the context was cut.
    //
    // @decision(DL-262)
    if (entry.compaction) {
      out.push({ kind: "compaction", key: entry.key, entry: { ...entry, compaction: entry.compaction } });
      continue;
    }
    if (entry.seam) {
      // @decision(DL-058) @decision(DL-227)
      const kind = DividerMarkers.has(entry.name) ? "divider" : NoteMarkers.has(entry.name) ? "note" : "seam";
      out.push({ kind, key: entry.key, entry });
      continue;
    }
    const last = out[out.length - 1];
    if (last && last.kind === "events") {
      last.events.push(entry);
      continue;
    }
    out.push({ kind: "events", key: entry.key, events: [entry] });
  }
  return out;
}

/**
 * shown is the part of a run that renders as lines: nothing until the
 * reader asks, since a folded run is drawn as its summary instead. A run
 * too short to collapse — one line — shows whole.
 *
 * @decision(DL-058)
 */
export function shown(events: EventEntry[], expanded: boolean): EventEntry[] {
  if (expanded || events.length < CollapseFrom) return events;
  return [];
}

/**
 * Plumbing is the OpenCode events that say a step, a text part, a
 * delivery or a turn began or ended. What they bracket is drawn already
 * — the words, the tool calls, the thoughts — so they are never drawn,
 * folded or open. A list of names to drop rather than to keep, so a
 * name this build has not heard of is still drawn.
 *
 * @decision(DL-058)
 */
export const Plumbing = new Set<string>([
  "session.step.started",
  "session.step.streamed",
  // The step's first token from the model, which carries no words.
  "session.step.first-token",
  "session.step.ended",
  "session.reasoning.started",
  "session.text.started",
  "session.inbox.delivered",
  "session.inbox.cancelled",
  "session.inbox.delivery.changed",
  "session.instructions.updated",
  "session.execution.started",
  "session.execution.succeeded",
  "session.compaction.started",
  // A compaction's summary as it streams; its end carries the whole.
  // @decision(DL-262)
  "session.compaction.delta",
  "session.viewed",
  // The model in use is the composer's to show (DL-014).
  "session.model.selected",
  // A client's choice of agent, such as an attached web UI opening on
  // its default; it says nothing about the work.
  "session.agent.selected",
  // OpenCode naming a conversation, which the page reads from the
  // conversation itself.
  "session.renamed",
]);

/**
 * Speech events that reached the timeline as events because they said
 * nothing, or nothing new: `buildTimeline` promotes the ones with words.
 */
const Spoken = new Set<string>(["session.text.ended", "session.inbox.enqueued", "session.synthetic"]);

const ToolPrefix = "session.tool.";

/**
 * condense prepares the timeline for drawing: it drops plumbing, and
 * joins every event of one tool call into one line at the call's first
 * event, wherever its others landed. An OpenCode event only: spov's own
 * rows pass through untouched, and an event with no call stays as it is.
 * Returns new entries; the input is not changed.
 *
 * @decision(DL-058)
 */
export function condense(entries: Entry[]): Entry[] {
  const out: Entry[] = [];
  const calls = new Map<string, ToolCall>();
  for (const e of entries) {
    if (e.kind !== "event" || e.seam) {
      out.push(e);
      continue;
    }
    if (Plumbing.has(e.name)) continue;
    if (Spoken.has(e.name) && !e.text.trim()) continue;
    // A thought with no words (a provider that keeps its reasoning to
    // itself) has nothing to draw or count. @decision(DL-181)
    if (e.name === Thought && !e.text.trim()) continue;
    if (e.call && e.name.startsWith(ToolPrefix)) {
      let call = calls.get(e.call);
      if (!call) {
        call = { name: "", input: "", state: "running", error: "" };
        calls.set(e.call, call);
        out.push({ ...e, calls: call });
      }
      joinCall(call, e);
      continue;
    }
    out.push(e);
  }
  return out;
}

/** joinCall folds one event of a call into what is known about it. */
function joinCall(call: ToolCall, e: EventEntry): void {
  if (e.tool) call.name = e.tool;
  switch (e.name) {
    case "session.tool.input.ended":
      call.input = e.text;
      break;
    case "session.tool.success":
      call.state = "done";
      break;
    case "session.tool.failed":
      call.state = "failed";
      call.error = e.text;
      break;
  }
}

/**
 * InputKeys are the fields that say what a call was about, best first:
 * the command a shell ran, the file a read or write touched, a search's
 * pattern, a fetch's address. Measured across every recorded call.
 */
const InputKeys = [
  "command",
  "path",
  "filePath",
  "pattern",
  "url",
  "query",
  "repository",
  "description",
  "summary",
  "code",
  "patchText",
  "id",
  // The question tool's, found here when its input was cut short;
  // a whole one is read by questionsOf.
  "question",
];

/**
 * DetailLimit bounds what an opened call draws of its input or its
 * error, in characters: a write's input can hold a whole file.
 *
 * @decision(DL-158)
 */
export const DetailLimit = 20_000;

/**
 * clipDetail cuts text past DetailLimit and says how much was left out.
 *
 * @decision(DL-158)
 */
export function clipDetail(text: string): string {
  if (text.length <= DetailLimit) return text;
  const rest = text.length - DetailLimit;
  return `${text.slice(0, DetailLimit)}\n… ${rest.toLocaleString("en")} more ${rest === 1 ? "character" : "characters"} not shown`;
}

/**
 * toolDetail is a call's input for its opened line: JSON indented when
 * it parses and is no longer than DetailLimit, else the text as it
 * arrived, cut at DetailLimit either way. The log carries no result for
 * a call, so this and the error are all there is to show.
 *
 * @decision(DL-158)
 */
export function toolDetail(input: string): string {
  const text = input.trim();
  if (!text) return "";
  if (text.length > DetailLimit) return clipDetail(text);
  try {
    return clipDetail(JSON.stringify(JSON.parse(text), null, 2));
  } catch {
    return text;
  }
}

/** InputLimit bounds the summary drawn for a call, in characters. */
export const InputLimit = 200;

/**
 * toolInput is one line that says what a call was about, from its input
 * text. The input is JSON when it is whole; a long one can arrive cut
 * short, so a field is also looked for in the raw text. Falls back to
 * the text itself, flattened and bounded.
 *
 * @decision(DL-058)
 */
export function toolInput(input: string): string {
  const text = input.trim();
  if (!text) return "";
  let picked = "";
  try {
    const parsed: unknown = JSON.parse(text);
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
      const fields = parsed as Record<string, unknown>;
      for (const k of InputKeys) {
        const v = fields[k];
        if (typeof v === "string" && v.trim()) {
          picked = v;
          break;
        }
      }
      if (!picked) picked = questionsOf(fields.questions);
      if (!picked && Object.keys(fields).length === 0) return "";
    }
  } catch {
    picked = rawField(text);
  }
  return oneLine(picked || text);
}

/**
 * questionsOf is what the question tool asks, from its `questions` list:
 * each question's text, joined. Empty when the list holds none.
 *
 * @decision(DL-058)
 */
function questionsOf(list: unknown): string {
  if (!Array.isArray(list)) return "";
  const asked: string[] = [];
  for (const q of list) {
    const text = q && typeof q === "object" ? (q as Record<string, unknown>).question : undefined;
    if (typeof text === "string" && text.trim()) asked.push(text.trim());
  }
  return asked.join(" · ");
}

/** rawField finds a known field's string in JSON that does not parse. */
function rawField(text: string): string {
  for (const k of InputKeys) {
    const m = new RegExp(`"${k}"\\s*:\\s*"((?:[^"\\\\]|\\\\.)*)`).exec(text);
    if (!m) continue;
    try {
      return JSON.parse(`"${m[1]}"`) as string;
    } catch {
      return m[1];
    }
  }
  return "";
}

/** oneLine flattens whitespace and bounds the result. */
function oneLine(s: string): string {
  const flat = s.replace(/\s+/g, " ").trim();
  return flat.length <= InputLimit ? flat : `${flat.slice(0, InputLimit)}…`;
}

/** Thought is the event that carries what the model thought. */
export const Thought = "session.reasoning.ended";

/**
 * runSummary says what a folded run holds, in counts: "3 tool calls,
 * 1 failed, 2 thoughts". It stands in for the run until the reader
 * opens it.
 *
 * @decision(DL-058)
 */
export function runSummary(events: EventEntry[]): string {
  let tools = 0;
  let failed = 0;
  let thoughts = 0;
  let retries = 0;
  let others = 0;
  for (const e of events) {
    if (e.calls) {
      tools++;
      if (e.calls.state === "failed") failed++;
    } else if (e.name === Thought) thoughts++;
    else if (e.name === Retry) retries++;
    else others++;
  }
  const parts: string[] = [];
  if (tools) parts.push(count(tools, "tool call"));
  if (failed) parts.push(`${failed} failed`);
  if (thoughts) parts.push(count(thoughts, "thought"));
  // @decision(DL-058)
  if (retries) parts.push(count(retries, "model retry", "model retries"));
  if (others) parts.push(count(others, tools || thoughts || retries ? "other event" : "event"));
  return parts.join(", ");
}

/**
 * subagentText is the one line a subagent's row says: its label, when
 * its conversation carries a title, and how many tool calls it made.
 *
 * @decision(DL-111)
 */
export function subagentText(entry: { title: string; calls: number }): string {
  const calls = entry.calls ? count(entry.calls, "tool call") : "no tool calls";
  return entry.title ? `Subagent · ${entry.title} · ${calls}` : `Subagent · ${calls}`;
}

function count(n: number, word: string, plural = `${word}s`): string {
  return `${n} ${n === 1 ? word : plural}`;
}

/** Retry is OpenCode retrying a model call that failed. */
const Retry = "session.retry.scheduled";

/**
 * trimBlankLines drops blank lines at either end of a message, keeping
 * the indentation of its first line. Plain text is drawn as written,
 * and a trailing "\n\n" would otherwise draw as an empty band.
 *
 * @decision(DL-058)
 */
export function trimBlankLines(text: string): string {
  return text.replace(/^(?:[ \t]*\r?\n)+/, "").trimEnd();
}

/**
 * TimeGap is how long the transcript must have been quiet before a time
 * divider is drawn.
 *
 * @decision(DL-058)
 */
export const TimeGap = 10 * 60 * 1000;

function blockAt(b: Block): number {
  return b.kind === "events" ? (b.events[0]?.at ?? 0) : b.entry.at;
}

function sameDay(a: Date, b: Date): boolean {
  return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();
}

function formatDividerAt(at: number, prev: number | null, now: Date): string {
  const when = new Date(at);
  const time = when.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", hour12: false });
  const other = prev ? new Date(prev) : now;
  return sameDay(when, other) ? time : `${when.toLocaleDateString(undefined, { day: "numeric", month: "short" })}, ${time}`;
}

/**
 * timeDividers is the time to draw before a block, by the block's key:
 * before the first dated block, and before any that follows the one
 * before it by more than TimeGap. A new day adds the date. An undated
 * block, or one after an undated block, gets none. A `divider` block
 * draws its own horizontal rule with its time, so it gets no extra
 * time divider before it while still advancing the clock for what
 * follows.
 *
 * @decision(DL-058) @decision(DL-227) @decision(DL-233)
 */
export function timeDividers(blocks: Block[], now: Date): Map<string, string> {
  const out = new Map<string, string>();
  let prev: number | null = null;
  for (const b of blocks) {
    const at = blockAt(b);
    if (!at) {
      prev = 0;
      continue;
    }
    if (b.kind === "divider") {
      prev = at;
      continue;
    }
    if (prev === null || (prev > 0 && at - prev > TimeGap)) {
      out.set(b.key, formatDividerAt(at, prev, now));
    }
    prev = at;
  }
  return out;
}

/**
 * dividerTimes is the timestamp drawn inside each `divider` block,
 * adding the date when the day changed since the block before it (or
 * `now` when it is first), matching `timeDividers`.
 *
 * @decision(DL-227) @decision(DL-233)
 */
export function dividerTimes(blocks: Block[], now: Date): Map<string, string> {
  const out = new Map<string, string>();
  let prev: number | null = null;
  for (const b of blocks) {
    const at = blockAt(b);
    if (!at) {
      prev = 0;
      continue;
    }
    if (b.kind === "divider") {
      out.set(b.key, formatDividerAt(at, prev, now));
    }
    prev = at;
  }
  return out;
}
