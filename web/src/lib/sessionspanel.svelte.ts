import { DetailsPanel, type DetailsKind } from "./details.svelte";

/**
 * The session page's two panels, from `lg` up: the other sessions on the
 * left and the details on the right. Where the window has room for one
 * only, the one opened last shows, and a job's details win at first.
 * Closing that one leaves none, and does not bring the other forward.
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
  // The one that shows where there is room for one; undefined until chosen.
  #front = $state<"sessions" | "details" | "none" | undefined>(undefined);
  #roomy: () => boolean;

  /** roomy is whether both fit beside the reading column. */
  constructor(roomy: () => boolean) {
    this.#roomy = roomy;
  }

  #shows(which: "sessions" | "details", kind: DetailsKind): boolean {
    const [mine, other] = which === "sessions" ? [this.#sessions, this.#details.open(kind)] : [this.#details.open(kind), this.#sessions];
    if (!mine || this.#roomy()) return mine;
    if (this.#front === "none") return false;
    return !other || which === (this.#front ?? (kind === "job" ? "details" : "sessions"));
  }

  sessions(kind: DetailsKind): boolean {
    return this.#shows("sessions", kind);
  }

  details(kind: DetailsKind): boolean {
    return this.#shows("details", kind);
  }

  toggleSessions(kind: DetailsKind): void {
    const next = !this.sessions(kind);
    this.#sessions = next;
    this.#front = next ? "sessions" : "none";
    try {
      localStorage.setItem(SessionsKey, next ? "open" : "closed");
    } catch {
      /* storage unavailable: the choice lasts as long as the page */
    }
  }

  toggleDetails(kind: DetailsKind): void {
    const next = !this.details(kind);
    this.#details.set(kind, next);
    this.#front = next ? "details" : "none";
  }
}

/** isSessionsKey is Ctrl or Cmd with B, and nothing else held. */
export function isSessionsKey(e: Pick<KeyboardEvent, "key" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey">): boolean {
  return e.key.toLowerCase() === "b" && e.ctrlKey !== e.metaKey && !e.altKey && !e.shiftKey;
}
