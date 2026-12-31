import { probe } from "./api/client";
import type { Session } from "./format";
import { clearKept, keepSession, keptSession } from "./kept";
import type { Conversation } from "./timeline";

/** How long the pointer rests on a row, in ms, before it is read ahead. */
export const RestMs = 80;
/** How long one reading ahead stands, in ms, before a row is read again. */
const StandsMs = 10_000;

const warmed = new Map<string, number>();

/**
 * warm reads a session's conversation because the reader is about to open
 * it, and its row when this tab holds none. Store reads only, through
 * `probe`: a failure here is nobody's concern yet, a 401 included, but that what
 * the tab keeps goes with it.
 *
 * @decision(DL-302)
 */
export async function warm(ref: string): Promise<void> {
  const before = warmed.get(ref);
  if (before !== undefined && Date.now() - before < StandsMs) return;
  warmed.set(ref, Date.now());
  const params = { path: { ref } };
  try {
    const [messages, session] = await Promise.all([
      probe.GET("/api/v1/sessions/{ref}/messages", { params }),
      keptSession(ref)?.session ? undefined : probe.GET("/api/v1/sessions/{ref}", { params }),
    ]);
    if ([messages, session].some((r) => r?.response.status === 401)) clearKept();
    if (!messages.response.ok) return;
    keepSession(ref, {
      read: (messages.data?.conversations ?? []) as Conversation[],
      ...(session?.data ? { session: session.data as Session } : {}),
    });
  } catch {
    warmed.delete(ref);
  }
}

/** readConversations reads a session's conversations now, undefined when
 *  they cannot be read. */
export async function readConversations(ref: string): Promise<Conversation[] | undefined> {
  try {
    const { data, response } = await probe.GET("/api/v1/sessions/{ref}/messages", { params: { path: { ref } } });
    if (response.status === 401) clearKept();
    return response.ok ? ((data?.conversations ?? []) as Conversation[]) : undefined;
  } catch {
    return undefined;
  }
}

/** forgetWarmed lets a test start afresh. */
export const forgetWarmed = (): void => warmed.clear();

/** about returns a row link's handlers: a pointer at rest, focus or a
 *  press reads the session ahead. */
export function about(ref: string) {
  let rest: ReturnType<typeof setTimeout> | undefined;
  return {
    onpointerenter: () => (rest = setTimeout(() => void warm(ref), RestMs)),
    onpointerleave: () => clearTimeout(rest),
    onpointerdown: () => void warm(ref),
    onfocus: () => void warm(ref),
  };
}
