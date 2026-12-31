import { tick } from "svelte";
import { Grow, ms } from "./motion";
import type { Place, ReadingPlace } from "./readingplace.svelte";
import type { Block } from "./timeline";

/**
 * A conversation shown as its outline: opening it, and leading back to a
 * turn or to where the reader was. `busy` is whether something that is
 * open has Escape first.
 *
 * @decision(DL-313)
 */
export class OutlineView {
  open = $state(false);
  /** The turn the reader was at. */
  here = $state("");
  /** The message on its way to or from its row. */
  morph = $state("");

  #place: ReadingPlace;
  #blocks: () => Block[];
  #before: Place = { following: false, start: undefined, top: 0 };
  #changing = 0;

  constructor(place: ReadingPlace, blocks: () => Block[], busy: () => boolean) {
    this.#place = place;
    this.#blocks = blocks;
    $effect(() => {
      if (!this.open) return;
      const onKey = (e: KeyboardEvent) => {
        if (e.key === "Escape" && !busy()) void this.leave();
      };
      // Heard before what is open closes and is gone.
      window.addEventListener("keydown", onKey, { capture: true });
      return () => window.removeEventListener("keydown", onKey, { capture: true });
    });
  }

  toggle = (): void => void (this.open ? this.leave() : this.enter());

  async enter(): Promise<void> {
    this.#before = this.#place.here();
    this.here = this.#turnInView();
    await this.#within(this.here, async () => {
      this.open = true;
      this.#place.release();
      await tick();
      this.#place.standAt(document.querySelector("[data-outline][aria-current]"), "center");
      this.#place.measure();
    });
  }

  /** Back to the conversation, at a turn or where the reader was. */
  leave = async (key = ""): Promise<void> => {
    if (!this.open) return;
    await this.#within(key || this.here, async () => {
      this.open = false;
      if (key) {
        await this.#place.drawFrom(key);
        const row = document.querySelector<HTMLElement>(`[data-turn="${CSS.escape(key)}"]`);
        this.#place.standAt(row);
        row?.focus({ preventScroll: true });
      } else {
        await this.#place.putBack(this.#before);
      }
      this.#place.measure();
    });
  };

  #turnInView(): string {
    const rows = [...document.querySelectorAll<HTMLElement>("[data-turn]")];
    const line = window.innerHeight * 0.4;
    const at = this.#place.atEnd ? rows.at(-1) : rows.findLast((r) => r.getBoundingClientRect().top <= line);
    if (at) return at.dataset.turn ?? "";
    // The reader is in a turn that began before what is drawn.
    const mine = this.#blocks()
      .slice(0, this.#place.drawn.hidden)
      .findLast((b) => b.kind === "message" && b.entry.role === "user");
    return mine?.key ?? rows[0]?.dataset.turn ?? "";
  }

  // A view transition within the page, where the browser has them. A newer
  // one takes over from one still running.
  async #within(key: string, change: () => Promise<void>): Promise<void> {
    const doc = document as Document & {
      startViewTransition?: (f: () => Promise<void>) => { ready: Promise<void>; finished: Promise<void> };
    };
    if (!doc.startViewTransition || ms(Grow) === 0) return change();
    const mine = ++this.#changing;
    this.morph = key;
    document.documentElement.dataset.way = "within";
    await tick();
    const run = doc.startViewTransition(change);
    run.ready.catch(() => {});
    await run.finished.catch(() => {});
    if (mine !== this.#changing) return;
    this.morph = "";
    delete document.documentElement.dataset.way;
  }
}
