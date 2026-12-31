import { prefersReducedMotion } from "svelte/motion";

/**
 * Whether the session page's details panel is open, from `lg` up. A
 * job's details carry its goal and result, so they start open; a
 * conversation's are mostly launch settings, so they start closed. The
 * reader's choice is remembered for each kind, in this browser.
 *
 * @decision(DL-299)
 */
export type DetailsKind = "chat" | "job";

export const DetailsKey = "spov-details";
/** How long the panel and the reading column slide, as the panel's own class says. */
export const SlideMs = 240;
const SlideEase = "cubic-bezier(0.2, 0, 0, 1)";

function remembered(kind: DetailsKind): boolean | undefined {
  try {
    const v = localStorage.getItem(`${DetailsKey}-${kind}`);
    return v === "open" ? true : v === "closed" ? false : undefined;
  } catch {
    return undefined;
  }
}

export class DetailsPanel {
  #chosen = $state<Partial<Record<DetailsKind, boolean>>>({ chat: remembered("chat"), job: remembered("job") });

  open(kind: DetailsKind): boolean {
    return this.#chosen[kind] ?? kind === "job";
  }

  toggle(kind: DetailsKind): void {
    this.set(kind, !this.open(kind));
  }

  set(kind: DetailsKind, next: boolean): void {
    this.#chosen[kind] = next;
    try {
      localStorage.setItem(`${DetailsKey}-${kind}`, next ? "open" : "closed");
    } catch {
      /* storage unavailable: the choice lasts as long as the page */
    }
  }
}

/** isDetailsKey is Ctrl or Cmd with a full stop, and nothing else held. */
export function isDetailsKey(e: Pick<KeyboardEvent, "key" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey">): boolean {
  return e.key === "." && e.ctrlKey !== e.metaKey && !e.altKey && !e.shiftKey;
}

/**
 * slideFrom moves an element that has just been laid out in a new place
 * from its old left edge to the new one, by a transform alone, so its
 * text is laid out once.
 *
 * @decision(DL-299)
 */
export function slideFrom(el: HTMLElement, left: number): void {
  const dx = left - el.getBoundingClientRect().left;
  if (!dx || prefersReducedMotion.current) return;
  el.animate?.([{ transform: `translateX(${dx}px)` }, { transform: "none" }], { duration: SlideMs, easing: SlideEase });
}
