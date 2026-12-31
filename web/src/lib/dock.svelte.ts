import { dragDismisses } from "./steer";

/**
 * The composer's dock at the foot of the session page.
 *
 * @decision(DL-155) @decision(DL-298)
 */
export class Dock {
  el = $state<HTMLElement | null>(null);
  /** Its height, which the transcript's controls keep clear of when focus
   *  scrolls to them. @decision(DL-298) */
  height = $state(0);

  constructor() {
    $effect(() => this.#dismissByDrag());
    $effect(() => {
      const el = this.el;
      if (!el || typeof ResizeObserver === "undefined") return;
      const watch = new ResizeObserver(() => (this.height = el.offsetHeight));
      watch.observe(el);
      return () => watch.disconnect();
    });
  }

  // A finger dragging the conversation while the composer's box has focus
  // takes the focus away, which closes a phone's keyboard, as a chat app
  // does. Touch only, and never for a drag inside the dock; a scroll the
  // page makes itself is not a touch.
  //
  // @decision(DL-155)
  #dismissByDrag(): () => void {
    let start: { y: number; inDock: boolean; focused: boolean } | undefined;
    const box = () => document.getElementById("composer-text");
    const onStart = (e: TouchEvent) => {
      const t = e.touches[0];
      start =
        t && e.touches.length === 1
          ? { y: t.clientY, inDock: this.el?.contains(e.target as Node) ?? false, focused: document.activeElement === box() }
          : undefined;
    };
    const onMove = (e: TouchEvent) => {
      const t = e.touches[0];
      if (!t || !dragDismisses(start, t.clientY)) return;
      start = undefined;
      box()?.blur();
    };
    window.addEventListener("touchstart", onStart, { passive: true });
    window.addEventListener("touchmove", onMove, { passive: true });
    return () => {
      window.removeEventListener("touchstart", onStart);
      window.removeEventListener("touchmove", onMove);
    };
  }
}
