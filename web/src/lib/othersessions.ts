import { byLiveThenRecent, live, sessionHeadline, type Session } from "./format";
import { waits } from "./attention";
import { merged } from "./paging";

/** How many sessions the panel beside a session holds. Every live one is
 *  among them, however many those are. @decision(DL-307) */
export const PanelRows = 20;
/** How many stopped ones it shows until asked for more. @decision(DL-316) */
export const EarlierRows = 5;

export interface PanelGroup {
  title: string;
  sessions: Session[];
}

/**
 * panelGroups is the panel's rows: the live sessions, then the newest
 * stopped ones, a few of them unless `all` is asked for. The one being
 * read is always among them. The order changes only as a session starts or
 * stops. `more` is how many stopped ones there are beyond the few.
 *
 * @decision(DL-307) @decision(DL-316)
 */
export function panelGroups(
  sessions: readonly Session[],
  here: string | undefined,
  all: boolean,
): { groups: PanelGroup[]; more: number } {
  const ordered = [...sessions].sort(byLiveThenRecent);
  const alive = ordered.filter(live);
  const stopped = ordered.filter((s) => !live(s)).slice(0, Math.max(0, PanelRows - alive.length));
  const few = stopped.filter((s, i) => i < EarlierRows || s.id === here);
  const groups = [
    { title: "Live", sessions: alive },
    { title: "Earlier", sessions: all ? stopped : few },
  ].filter((g) => g.sessions.length > 0);
  return { groups, more: stopped.length - few.length };
}

const MoreKey = "spov-sessions-more";

/** Whether the reader asked for more, in this tab: going to one of them is
 *  a page load, which would fold the list again. @decision(DL-316) */
export function wantsMore(): boolean {
  try {
    return sessionStorage.getItem(MoreKey) === "yes";
  } catch {
    return false;
  }
}

export function keepMore(more: boolean): void {
  try {
    if (more) sessionStorage.setItem(MoreKey, "yes");
    else sessionStorage.removeItem(MoreKey);
  } catch {
    /* storage unavailable: it lasts as long as the page */
  }
}

/** othersWaiting counts the sessions that wait for the reader, but for the
 *  one being looked at. */
export function othersWaiting(sessions: readonly Session[], here: string | undefined): number {
  return sessions.filter((s) => s.id !== here && waits(s)).length;
}

/** panelTitle is a row's one line. */
export function panelTitle(s: Session): string {
  const h = sessionHeadline(s);
  return h.kind === "title" ? h.title : h.kind === "repo" ? `${h.repo.owner}${h.repo.name}` : h.name;
}

/** refreshed is the kept list with what a shorter stream just said. The
 *  stream holds every live session, so a kept one that is live and not in
 *  it has stopped since. */
export function refreshed(streamed: readonly Session[], kept: readonly Session[]): Session[] {
  return merged(streamed, kept.filter((s) => !live(s)));
}
