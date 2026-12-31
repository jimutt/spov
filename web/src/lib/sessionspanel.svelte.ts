import { DetailsPanel, type DetailsKind } from "./details.svelte";

/**
 * The session page's two panels, from `lg` up: the other sessions on the
 * left and the details on the right. Where the window has room for one
 * only, the one opened last shows, and a job's details win at first.
 *
 * @decision(DL-307) @decision(DL-299)
 */
export const SessionsKey = "spov-sessions-panel";

function remembered(): boolean {
  try {
    return localStorage.getItem(SessionsKey) !== "closed";
  } catch {
    return true;
  }
}

export class Panels {
  #details = new DetailsPanel();
  #sessions = $state(remembered());
  #front = $state<"sessions" | "details" | undefined>(undefined);
  #roomy: () => boolean;

  /** roomy is whether both fit beside the reading column. */
  constructor(roomy: () => boolean) {
    this.#roomy = roomy;
  }

  #inFront(kind: DetailsKind): "sessions" | "details" {
    return this.#front ?? (kind === "job" ? "details" : "sessions");
  }

  sessions(kind: DetailsKind): boolean {
    return this.#sessions && (this.#roomy() || !this.#details.open(kind) || this.#inFront(kind) === "sessions");
  }

  details(kind: DetailsKind): boolean {
    return this.#details.open(kind) && (this.#roomy() || !this.#sessions || this.#inFront(kind) === "details");
  }

  toggleSessions(kind: DetailsKind): void {
    const next = !this.sessions(kind);
    this.#sessions = next;
    this.#front = next ? "sessions" : "details";
    try {
      localStorage.setItem(SessionsKey, next ? "open" : "closed");
    } catch {
      /* storage unavailable: the choice lasts as long as the page */
    }
  }

  toggleDetails(kind: DetailsKind): void {
    const next = !this.details(kind);
    this.#details.set(kind, next);
    this.#front = next ? "details" : "sessions";
  }
}

/** isSessionsKey is Ctrl or Cmd with B, and nothing else held. */
export function isSessionsKey(e: Pick<KeyboardEvent, "key" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey">): boolean {
  return e.key.toLowerCase() === "b" && e.ctrlKey !== e.metaKey && !e.altKey && !e.shiftKey;
}
