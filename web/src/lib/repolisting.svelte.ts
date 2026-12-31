import { api, unwrap } from "./api/client";
import { repoKey } from "./jobform";
import { resource } from "./resource.svelte";

type Listing = Awaited<ReturnType<typeof read>>;

const read = async (signal: AbortSignal, stale: boolean) =>
  unwrap(await api.GET("/api/v1/repos", { params: { query: stale ? { stale } : {} }, signal }));

/** filled is a listing a forge failed on, with what the last one had. */
function filled(next: Listing, last: Listing | undefined): Listing {
  if (!next.incomplete || !last) return next;
  const has = new Set(next.repos?.map(repoKey));
  return { ...next, repos: [...(next.repos ?? []), ...(last.repos ?? []).filter((r) => !has.has(repoKey(r)))] };
}

/**
 * repoListing is the caller's repositories as the launch forms read them:
 * the server's kept list at once, then the fresh one in its place when
 * that was a stale one. A Resource in shape, with `refreshing` while the
 * second read runs. With `when`, nothing is read before it is true.
 * Construct it during component initialisation.
 *
 * @decision(DL-297)
 */
export function repoListing(when?: () => boolean) {
  let shown = $state.raw<Listing | undefined>(undefined);
  let refreshing = $state(false);
  const latest = resource(async (signal) => {
    refreshing = false;
    const first = await read(signal, true);
    if (signal.aborted) return;
    shown = filled(first, shown);
    if (!first.stale) return;
    refreshing = true;
    try {
      const fresh = await read(signal, false);
      if (!signal.aborted) shown = filled(fresh, shown);
    } finally {
      // An aborted read has been replaced, and the flag with it.
      if (!signal.aborted) refreshing = false;
    }
  }, { when });
  return {
    get data() {
      return shown;
    },
    get error() {
      return latest.error;
    },
    get loaded() {
      return shown !== undefined;
    },
    get loading() {
      return latest.loading;
    },
    get refreshing() {
      return refreshing;
    },
  };
}
