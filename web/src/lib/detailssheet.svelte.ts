import { tick } from "svelte";
import { Grow, Settle, Travel, ms, sheetFrom } from "./motion";
import { lockScroll } from "./scrolllock";

/** The id of the element that is the sheet, and the panel on a wide page. */
export const DetailsID = "session-details";

/**
 * The session's details as a sheet over the page, below `lg`, opened from
 * the title bar. Escape closes it, focus moves in on open and back to the
 * button on close, and the page behind does not scroll. It unfolds out of
 * its button and folds back into it; the sheet is the same element as the
 * wide page's panel, so that is no transition.
 *
 * @decision(DL-106) @decision(DL-311)
 */
export class DetailsSheet {
  open = $state(false);
  /** Whether it is on its way out. */
  leaving = $state(false);
  /** What opens it, and what closes it. */
  opener = $state<HTMLElement | null>(null);
  closer = $state<HTMLElement | null>(null);
  #wide: () => boolean;

  constructor(wide: () => boolean) {
    this.#wide = wide;
    $effect(() => {
      if (!this.open) return;
      const onKey = (e: KeyboardEvent) => {
        if (e.key === "Escape") void this.close();
      };
      window.addEventListener("keydown", onKey);
      const release = lockScroll();
      const frame = requestAnimationFrame(() => this.closer?.focus());
      return () => {
        window.removeEventListener("keydown", onKey);
        release();
        cancelAnimationFrame(frame);
        this.opener?.focus();
      };
    });
  }

  toggle = (): void => void (this.open ? this.close() : this.#unfold());

  close = async (): Promise<void> => {
    if (!this.open || this.leaving) return;
    const run = this.#move(true);
    if (run) {
      this.leaving = true;
      await run.finished.catch(() => {});
    }
    this.open = this.leaving = false;
    await tick();
    run?.cancel();
  };

  async #unfold(): Promise<void> {
    this.open = true;
    await tick();
    this.#move(false);
  }

  #move(leaving: boolean): Animation | undefined {
    const el = document.getElementById(DetailsID);
    if (!el || !this.opener || this.#wide() || ms(Travel) === 0) return undefined;
    const at = sheetFrom(el, this.opener.getBoundingClientRect());
    const frames = [at(0), at(1)];
    return el.animate(leaving ? frames.reverse() : frames, {
      duration: leaving ? Grow : Travel,
      easing: Settle,
      fill: leaving ? "forwards" : "none",
    });
  }
}
