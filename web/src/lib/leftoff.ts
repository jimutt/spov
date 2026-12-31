/**
 * Where a reader left a session: the last event their page held, and when.
 * Kept in this browser for the sessions last left.
 *
 * @decision(DL-312)
 */
export interface LeftOff {
  /** The store position of the last event held. */
  pos: number;
  /** When, in ms, by this browser's clock. */
  at: number;
  /** The time that event carries, by the session's clock, which is what
   *  the transcript's own times are compared with. */
  seen: number;
}

export const LeftKey = "spov-left";
/** How many sessions are kept. */
export const LeftKept = 50;
/** How short a visit leaves the place as it was, in ms: the log may not
 *  even have been read. */
export const Glance = 1_500;
/** How long a reader has to be away for a word about it, in ms. */
export const AwayFor = 2 * 60_000;

interface Stored {
  /** Whose places these are. */
  user: string;
  places: Record<string, LeftOff>;
}

function stored(): Stored | undefined {
  try {
    const v = JSON.parse(localStorage.getItem(LeftKey) ?? "null") as Stored | null;
    const places = v?.places;
    return typeof v?.user === "string" && places && typeof places === "object" && !Array.isArray(places) ? v : undefined;
  } catch {
    return undefined;
  }
}

/** leave notes where the reader is, never further back than before. */
export function leave(user: string, id: string, pos: number, seen: number, now: number = Date.now()): void {
  const kept = stored();
  const places = kept?.user === user ? kept.places : {};
  const before = Object.hasOwn(places, id) ? places[id] : undefined;
  const place = before && before.pos > pos ? { ...before, at: now } : { pos, at: now, seen };
  const newest = Object.entries({ ...places, [id]: place })
    .sort((a, b) => b[1].at - a[1].at)
    .slice(0, LeftKept);
  try {
    localStorage.setItem(LeftKey, JSON.stringify({ user, places: Object.fromEntries(newest) } satisfies Stored));
  } catch {
    /* storage unavailable: nothing is said on return */
  }
}

/** leftOff is where the reader left, when that is long enough ago. */
export function leftOff(id: string, now: number = Date.now()): LeftOff | undefined {
  const places = stored()?.places ?? {};
  const v = Object.hasOwn(places, id) ? places[id] : undefined;
  if (!v || ![v.pos, v.at, v.seen].every(Number.isFinite)) return undefined;
  return now - v.at >= AwayFor ? v : undefined;
}

/** onlyFor drops the places of anybody but this user. */
export function onlyFor(user: string | undefined): void {
  try {
    if (stored()?.user !== user) localStorage.removeItem(LeftKey);
  } catch {
    /* unavailable */
  }
}
