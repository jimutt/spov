import type { Conversation } from "./timeline";
import { runStart, type Session } from "./format";

/**
 * Who waits for the reader: a running session of theirs that asks
 * something or whose turn is over, as the listing says it (DL-305).
 *
 * @decision(DL-306)
 */
export type Attention = NonNullable<Session["attention"]>;

/** waits reports whether a session waits for the reader. */
export function waits(s: Session): boolean {
  return s.state === "running" && (s.attention?.state === "asking" || s.attention?.state === "turn");
}

/** waitWord is what a waiting session waits for, in the list's words. */
export function waitWord(a: Attention): string {
  if (a.state !== "asking") return "Your turn";
  return a.ask?.kind === "permission" ? "Needs permission" : "Needs input";
}

/** byWait puts asks first, since they hold up a call, then the longest wait. */
export function byWait(a: Session, b: Session): number {
  const asks = Number(b.attention?.state === "asking") - Number(a.attention?.state === "asking");
  return asks || Date.parse(a.attention?.since ?? "") - Date.parse(b.attention?.since ?? "");
}

/**
 * inPlace orders the waiting sessions without moving any that is already
 * drawn: those keep the order in `drawn`, and new ones follow. Nothing may
 * change places under a pointer about to press Allow.
 *
 * @decision(DL-306)
 */
export function inPlace(drawn: readonly string[], sessions: readonly Session[]): Session[] {
  const waiting = sessions.filter(waits).sort(byWait);
  const at = new Map(drawn.map((id, i) => [id, i]));
  return waiting.sort((a, b) => (at.get(a.id) ?? drawn.length) - (at.get(b.id) ?? drawn.length));
}

/** How long, in ms, a press is not taken after a row came or went: it was
 *  aimed at what stood there before. */
export const SettleMs = 400;

/**
 * Settling drops a press that comes just after what it was aimed at moved
 * or changed. A pointer's press only: a key's goes to what has the focus,
 * wherever that has moved.
 *
 * @decision(DL-306) @decision(DL-308)
 */
export class Settling {
  #at = -Infinity;
  /** To be called when a row came, went, changed or moved. */
  moved(): void {
    this.#at = performance.now();
  }
  /** For a click, in the capture phase. */
  guard = (e: MouseEvent): void => {
    if (e.detail === 0 || performance.now() - this.#at >= SettleMs) return;
    e.preventDefault();
    e.stopPropagation();
  };
}

/**
 * wordsBeside is what is shown with a wait, to decide it by. With an ask
 * those are its own turn's, from the listing: the stored messages end
 * with the turn before.
 *
 * @decision(DL-306) @decision(DL-305)
 */
export function wordsBeside(s: Session): { asked: string; said: string } {
  const a = s.attention;
  if (a?.state === "asking") return { asked: a.asked ?? "", said: a.said ?? "" };
  return { asked: "", said: s.last_message?.role === "assistant" ? (s.last_message.text ?? "") : "" };
}

/** stopsAt is when a waiting session's sandbox ends if nothing happens:
 *  the idle stop, or its own lifetime when that is over sooner. */
export function stopsAt(s: Session): string | undefined {
  const idle = Date.parse(s.attention?.idle_stops_at ?? "");
  const life = s.sandbox?.timeout_secs ? Date.parse(runStart(s)) + s.sandbox.timeout_secs * 1000 : NaN;
  const at = Math.min(...[idle, life].filter((t) => Number.isFinite(t)));
  return Number.isFinite(at) ? new Date(at).toISOString() : undefined;
}

/** answerable names what the buttons of a set of rows would answer, so a
 *  change of it is a change of what a press means. */
export function answerable(sessions: readonly Session[]): string {
  return sessions.map((s) => `${s.id}/${s.attention?.state}/${s.attention?.ask?.id ?? ""}`).join(" ");
}

/** waited is how long something has waited, in few words. */
export function waited(since: string, now: Date): string {
  const mins = Math.floor(Math.max(0, now.getTime() - Date.parse(since)) / 60_000);
  if (!Number.isFinite(mins) || mins < 1) return "just now";
  if (mins < 60) return `${mins} min`;
  const hours = Math.floor(mins / 60);
  return hours < 24 ? `${hours} h ${mins % 60} min` : `${Math.floor(hours / 24)} d ${hours % 24} h`;
}

/** lastExchange is what the reader last said in the main conversation and
 *  what the agent said after it. The main one is the oldest root, which
 *  the server lists first. */
export function lastExchange(read: readonly Conversation[] | undefined): { asked: string; said: string } {
  const main = read?.find((c) => !c.parent);
  let asked = "";
  let said = "";
  for (const m of main?.messages ?? []) {
    const text = m.text?.trim();
    if (!text) continue;
    if (m.role === "user") {
      asked = text;
      said = "";
    } else if (m.role === "assistant") {
      said = text;
    }
  }
  return { asked, said };
}

const Dot = '<circle cx="1140" cy="1180" r="270" fill="#b98a1c"/></svg>';
let plainIcon: { href: string; svg: Promise<string> } | undefined;

/**
 * badge puts the count before the tab's title and a gold dot on its icon,
 * so a tab nobody looks at says that somebody waits.
 *
 * @decision(DL-306)
 */
export async function badge(count: number, title: string): Promise<void> {
  document.title = count > 0 ? `(${count}) ${title}` : title;
  const icon = document.querySelector<HTMLLinkElement>('link[rel="icon"]');
  if (!icon) return;
  if (count === 0) {
    if (plainIcon) icon.href = plainIcon.href;
    return;
  }
  const href = icon.href;
  plainIcon ??= { href, svg: fetch(href).then((r) => (r.ok ? r.text() : "")) };
  const svg = await plainIcon.svg.catch(() => "");
  if (svg.includes("</svg>") && document.title.startsWith("(")) {
    icon.href = "data:image/svg+xml," + encodeURIComponent(svg.replace("</svg>", Dot));
  }
}
