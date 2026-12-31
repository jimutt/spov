import type { Session } from "./format";
import { refOf, repoKey, repoUnreachable, type PlatformTier, type Repo, type RepoRef } from "./jobform";

/**
 * Where the start box starts a session: the repository, from what the
 * reader writes, what they last worked in, and what they can reach.
 *
 * @decision(DL-314)
 */
export interface Offer {
  recent: RepoRef[];
  others: RepoRef[];
}



/** offered is what can be chosen: the repositories of the sessions held,
 *  the newest first, then the rest of the listing. One the browser cannot
 *  launch in is left out, once the listing says so. */
export function offered(sessions: readonly Session[], repos: readonly Repo[] | null | undefined, platforms?: PlatformTier[] | null): Offer {
  const listed = new Map((repos ?? []).map((r) => [repoKey(r), r]));
  const barred = (key: string) => {
    const r = listed.get(key);
    return r !== undefined && (r.archived || repoUnreachable(r, platforms) !== "");
  };
  const recent = new Map<string, RepoRef>();
  for (const s of [...sessions].sort((a, b) => b.created_at.localeCompare(a.created_at))) {
    for (const r of s.repos ?? []) {
      // One with no platform came from a computer, not from a forge.
      const key = repoKey(r);
      if (r.platform && !barred(key) && !recent.has(key)) recent.set(key, r);
    }
  }
  const others = [...listed].filter(([key]) => !recent.has(key) && !barred(key)).map(([, r]) => refOf(r));
  return { recent: [...recent.values()], others };
}

/**
 * namedIn is the repository the text names: as owner/name, or by its name
 * alone when that cannot be a plain word, or stands where one would name a
 * repository ("in mobile", "the docs repo"). A path's parts name none, and
 * neither does a name that two repositories have.
 */
export function namedIn(text: string, repos: readonly RepoRef[]): RepoRef | undefined {
  const words = text.toLowerCase();
  const edge = (c: string | undefined) => c === undefined || !/[\p{L}\p{N}_/-]/u.test(c);
  const places = (name: string) => {
    const out: number[] = [];
    for (let i = words.indexOf(name); i >= 0; i = words.indexOf(name, i + 1)) {
      const after = words.slice(i + name.length);
      // A full stop ends a sentence; before a letter it is part of a name.
      if (edge(words[i - 1]) && edge(after[0]) && !/^\.[\p{L}\p{N}]/u.test(after)) out.push(i);
    }
    return out;
  };
  const longest = (found: RepoRef[]) => {
    const [first, second] = found.sort((a, b) => b.name.length - a.name.length);
    return second && second.name.toLowerCase() === first.name.toLowerCase() ? undefined : first;
  };
  const whole = repos.filter((r) => places(`${r.owner}/${r.name}`.toLowerCase()).length > 0);
  if (whole.length) return whole.length === 1 ? whole[0] : longest(whole);
  return longest(
    repos.filter((r) => {
      const name = r.name.toLowerCase();
      const distinct = /[-_.\d]/.test(name);
      return places(name).some(
        (i) => distinct || /\b(in|repo|repository)\s+$/.test(words.slice(0, i)) || /^\s+(repo|repository)\b/.test(words.slice(i + name.length)),
      );
    }),
  );
}
