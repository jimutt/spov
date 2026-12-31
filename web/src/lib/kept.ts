import type { LogEvent } from "./api/live";
import type { Session } from "./format";
import { LeftKey, onlyFor } from "./leftoff";
import type { Conversation } from "./timeline";

/**
 * What one page leaves for the next in the same tab, so that the next
 * one's first frame is filled: who is signed in, the sessions list, and
 * for the sessions last opened or pointed at, their conversations.
 * `sessionStorage`, because it can be read before the first frame and
 * goes with the tab.
 *
 * @decision(DL-302)
 */
const Prefix = "spov:kept:";
const MeKey = `${Prefix}me`;
const ListKey = `${Prefix}list`;
const OpenedKey = `${Prefix}opened`;
/** When each kept session was last written, so that making room for one
 *  reads none of the others. */
const IndexKey = `${Prefix}index`;
const SessionPrefix = `${Prefix}session:`;

/** How many sessions are kept, how large one may be in characters, and
 *  how old, in ms, what is drawn from here may be. */
export const KeptSessions = 8;
export const MaxKeptChars = 600_000;
export const MaxKeptAge = 30 * 60_000;

/** Where the server sends a browser that has signed out; the twin of
 *  `SignedOutPath` in internal/server/login.go. */
export const SignedOutHash = "#signed-out";

export interface KeptMe {
  user_id?: string;
  email?: string;
  quota?: { max_concurrent_sessions?: number; max_concurrent_jobs?: number };
}
export interface KeptSession {
  session?: Session;
  read?: Conversation[];
  activity?: LogEvent[];
  /** The jobs listing's answer for this session. */
  jobs?: unknown;
}
type Part = keyof KeptSession;
const Parts: Part[] = ["session", "read", "activity", "jobs"];
/** A session as stored: each part with the time it was read. */
interface StoredSession {
  parts: KeptSession;
  times: Partial<Record<Part, number>>;
}

function storage(): Storage | undefined {
  try {
    return typeof sessionStorage === "undefined" ? undefined : sessionStorage;
  } catch {
    return undefined;
  }
}

function parse<T>(key: string): T | undefined {
  try {
    const raw = storage()?.getItem(key);
    return raw ? ((JSON.parse(raw) as T | null) ?? undefined) : undefined;
  } catch {
    return undefined;
  }
}
function remove(key: string): void {
  try {
    storage()?.removeItem(key);
  } catch {
    /* unavailable */
  }
}

const fresh = (at: unknown): boolean => typeof at === "number" && Date.now() - at <= MaxKeptAge;

/** get reads an entry, and removes one that is too old to be drawn. */
function get<T>(key: string): (T & { at: number }) | undefined {
  const v = parse<T & { at: number }>(key);
  if (v && !fresh(v.at)) {
    remove(key);
    return undefined;
  }
  return v;
}

// Who this page is for: whoever the tab's entries belonged to as it
// loaded, then whoever `/me` answers with.
let mine = parse<KeptMe>(MeKey)?.user_id;

/**
 * ours is whether this page may keep anything: the entries in the tab are
 * still its own user's. A sign-out, a 401 or another user in any page of
 * the tab ends that, also for one the browser brings back from its cache.
 */
function ours(): boolean {
  return mine !== undefined && parse<KeptMe>(MeKey)?.user_id === mine;
}

function put(key: string, value: object): void {
  // A page nobody has seen yet leaves nothing. @decision(DL-304)
  if (prerendering() || !ours()) return;
  try {
    storage()?.setItem(key, JSON.stringify({ ...value, at: Date.now() }));
  } catch {
    /* full or unavailable: the next page loads as it would without this */
  }
}

/** clearKept drops everything: a 401 or a sign-out. */
export function clearKept(): void {
  clearTab();
  try {
    // Where the reader left each session. @decision(DL-312)
    localStorage.removeItem(LeftKey);
  } catch {
    /* unavailable */
  }
}

/** clearTab drops what this tab holds. */
function clearTab(): void {
  const store = storage();
  if (!store) return;
  try {
    Object.keys(store)
      .filter((k) => k.startsWith(Prefix))
      .forEach((k) => store.removeItem(k));
  } catch {
    /* unavailable */
  }
}

/** forgetAfterSignOut drops everything when the server says the browser
 *  has just signed out, and takes the mark out of the address. Called
 *  before a page reads anything from here. */
export function forgetAfterSignOut(): void {
  if (typeof location === "undefined" || location.hash !== SignedOutHash) return;
  clearKept();
  history.replaceState(history.state, "", location.pathname + location.search);
}

export const keptMe = (): KeptMe | undefined => get<KeptMe>(MeKey);

/** keepMe keeps who answered `/me`, after dropping what was kept for
 *  anybody else. */
export function keepMe(me: KeptMe): void {
  if (prerendering()) return;
  // A new tab holds nobody's, which says nothing of the browser's own.
  const before = parse<KeptMe>(MeKey)?.user_id;
  if (before !== me.user_id) clearTab();
  onlyFor(me.user_id);
  mine = me.user_id;
  try {
    storage()?.setItem(MeKey, JSON.stringify({ user_id: me.user_id, email: me.email, quota: me.quota, at: Date.now() }));
  } catch {
    /* full or unavailable: nothing is kept */
  }
  if (before !== undefined && before !== me.user_id) window.dispatchEvent(new Event(OtherUser));
}

const OtherUser = "spov:other-user";

/**
 * onOtherUser calls back when `/me` names another user than the one this
 * tab's entries were for, whichever part of the page asked. What was drawn
 * from them has to go. It returns the way to stop listening.
 *
 * @decision(DL-302)
 */
export function onOtherUser(drop: () => void): () => void {
  window.addEventListener(OtherUser, drop);
  return () => window.removeEventListener(OtherUser, drop);
}

export const keptList = (): Session[] | undefined => get<{ sessions: Session[] }>(ListKey)?.sessions;
export const keepList = (sessions: Session[]): void => put(ListKey, { sessions });

/** keptSession is what is known of one session, by its id: the parts read
 *  lately enough, with the list's row when that is the newer one. */
export function keptSession(id: string): KeptSession | undefined {
  const one = parse<StoredSession>(SessionPrefix + id);
  const out: KeptSession = {};
  for (const part of Parts) {
    if (fresh(one?.times?.[part])) Object.assign(out, { [part]: one?.parts[part] });
  }
  const list = get<{ sessions: Session[] }>(ListKey);
  const row = list?.sessions.find((s) => s.id === id);
  if (row && (!out.session || (list?.at ?? 0) >= (one?.times.session ?? 0))) out.session = row;
  return Object.keys(out).length ? out : undefined;
}

/** keepSession keeps the parts given and leaves the others as they were.
 *  The oldest sessions make room for it. */
export function keepSession(id: string, value: KeptSession): void {
  const store = storage();
  if (!store || prerendering() || !ours()) return;
  const key = SessionPrefix + id;
  const index = parse<Record<string, number>>(IndexKey) ?? {};
  const drop = (gone: string) => {
    delete index[gone];
    store.removeItem(SessionPrefix + gone);
  };
  try {
    const before = parse<StoredSession>(key);
    const now = Date.now();
    const times = { ...before?.times };
    for (const part of Parts) if (value[part] !== undefined) times[part] = now;
    const parts = { ...before?.parts, ...value };
    const raw = tooLong(parts) ? "" : JSON.stringify({ parts, times } satisfies StoredSession);
    if (!raw || raw.length > MaxKeptChars) {
      drop(id);
    } else {
      const others = () => Object.keys(index).filter((k) => k !== id).sort((a, b) => index[a] - index[b]);
      others().filter((k) => !fresh(index[k])).forEach(drop);
      others().slice(0, Math.max(0, others().length - (KeptSessions - 1))).forEach(drop);
      for (;;) {
        try {
          store.setItem(key, raw);
          break;
        } catch (err) {
          const oldest = others()[0];
          if (oldest === undefined) throw err;
          drop(oldest);
        }
      }
      index[id] = now;
    }
    store.setItem(IndexKey, JSON.stringify(index));
  } catch {
    /* full or unavailable: the next page loads as it would without this */
  }
}

/** tooLong says from the words alone that a session is over the limit, so
 *  that a very long one is not written out only to be thrown away. */
function tooLong(value: KeptSession): boolean {
  let left = MaxKeptChars;
  for (const ev of value.activity ?? []) if ((left -= ev.text?.length ?? 0) < 0) return true;
  for (const c of value.read ?? []) for (const m of c.messages ?? []) if ((left -= m.text?.length ?? 0) < 0) return true;
  return false;
}
export function dropSession(id: string): void {
  remove(SessionPrefix + id);
}

/** keptBy is whose entries this page may write, once that is known. */
export const keptBy = (): string | undefined => (ours() ? mine : undefined);

/** A new session's first message, as the page that started it wrote it. */
export interface FirstMessage {
  /** The id it is sent under, however often that is tried. */
  key: string;
  text: string;
  at: number;
}
const firstKey = (id: string) => `${Prefix}first:${id}`;
/** Where a message is kept before its session has an id. */
const Unnamed = "";
/** How long a first message is sent by itself, in ms: far longer than a
 *  sandbox takes. After that it is a draft for the reader to look at. */
export const FirstFor = 10 * 60_000;

/**
 * stashFirst keeps a first message before its session is asked for, and
 * reports whether it could: older sessions make room for it. nameFirst
 * then puts it under the new session's id, and that page has it until
 * dropFirst.
 *
 * @decision(DL-314)
 */
export function stashFirst(first: FirstMessage): boolean {
  const store = storage();
  if (!store || !ours()) return false;
  const index = parse<Record<string, number>>(IndexKey) ?? {};
  const oldest = Object.keys(index).sort((a, b) => index[a] - index[b]);
  for (;;) {
    try {
      store.setItem(firstKey(Unnamed), JSON.stringify(first));
      return true;
    } catch {
      const gone = oldest.shift();
      if (gone === undefined) return false;
      remove(SessionPrefix + gone);
    }
  }
}
export function nameFirst(id: string): void {
  const raw = storage()?.getItem(firstKey(Unnamed));
  if (!raw) return;
  // Taken away first, so that there is room for it.
  remove(firstKey(Unnamed));
  storage()!.setItem(firstKey(id), raw);
}
export function keptFirst(id: string): FirstMessage | undefined {
  const v = parse<FirstMessage>(firstKey(id));
  return typeof v?.key === "string" && typeof v.text === "string" && typeof v.at === "number" ? v : undefined;
}
export const dropFirst = (id: string = Unnamed): void => remove(firstKey(id));

/** The row last opened, whose title travels. @decision(DL-303) */
export const lastOpened = (): string | undefined => get<{ id: string }>(OpenedKey)?.id;
export const keepOpened = (id: string): void => put(OpenedKey, { id });

/** prerendering is whether the browser loads this page ahead, unseen. */
export function prerendering(): boolean {
  return typeof document !== "undefined" && (document as Document & { prerendering?: boolean }).prerendering === true;
}

/** activated resolves once the page is one somebody looks at. @decision(DL-304) */
export function activated(): Promise<void> {
  return prerendering()
    ? new Promise((done) => document.addEventListener("prerenderingchange", () => done(), { once: true }))
    : Promise.resolve();
}
