/**
 * The way back to the sessions list from a session's page, through the
 * tab's own history, so the list is as the reader left it.
 *
 * @decision(DL-303)
 */

/** The part of the Navigation API this needs. */
export interface HistoryEntry {
  key: string;
  url: string | null;
  index: number;
}
export interface NavigationLike {
  currentEntry: HistoryEntry | null;
  entries(): HistoryEntry[];
  traverseTo(key: string): { finished?: Promise<unknown>; committed?: Promise<unknown> };
}

function place(url: string | null): { path: string; id: string } | undefined {
  if (!url) return undefined;
  const u = new URL(url);
  return { path: u.pathname, id: u.searchParams.get("id") ?? "" };
}

/**
 * listBehind is the history entry of the list this session was opened
 * from: the first entry back that is not this session's own page, which
 * adds entries for its subagents and sheets, if that is the list.
 */
export function listBehind(nav: NavigationLike | undefined, list = "/"): string | undefined {
  const here = nav?.currentEntry;
  const now = place(here?.url ?? null);
  if (!nav || !here || !now) return undefined;
  const behind = nav
    .entries()
    .slice(0, here.index)
    .reverse()
    .find((e) => {
      const at = place(e.url);
      return !at || at.path !== now.path || at.id !== now.id;
    });
  return behind && place(behind.url)?.path === list ? behind.key : undefined;
}

/** goBack takes a click on a link to the list there, and reports whether
 *  it did; the link does the rest. */
export function goBack(nav: NavigationLike | undefined): boolean {
  const key = listBehind(nav);
  if (!nav || key === undefined) return false;
  const going = nav.traverseTo(key);
  // Both are rejected when another navigation takes over, which is fine.
  going.committed?.catch(() => {});
  going.finished?.catch(() => {});
  return true;
}
