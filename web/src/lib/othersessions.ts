import { byLiveThenRecent, live, sessionHeadline, type Session } from "./format";
import { waits } from "./attention";
import { merged } from "./paging";

/** How many sessions the panel beside a session holds. Every live one is
 *  among them, however many those are. @decision(DL-307) */
export const PanelRows = 20;

export interface PanelGroup {
  title: string;
  sessions: Session[];
}

/** panelGroups is the panel's rows: the live sessions, then the newest
 *  stopped ones. The order changes only as a session starts or stops. */
export function panelGroups(sessions: readonly Session[]): PanelGroup[] {
  const ordered = [...sessions].sort(byLiveThenRecent);
  const alive = ordered.filter(live);
  const earlier = ordered.filter((s) => !live(s)).slice(0, Math.max(0, PanelRows - alive.length));
  return [
    { title: "Live", sessions: alive },
    { title: "Earlier", sessions: earlier },
  ].filter((g) => g.sessions.length > 0);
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
