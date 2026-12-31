import { type Lift, arrive, land, liftFrom, speak } from "./motion";

/** How long after a view opens its blocks are taken as read with it, ms. */
const StillFor = 400;

/**
 * How what is new on the page comes into place. A sent message travels
 * from the composer to its bubble. Blocks that arrive at the end of an
 * open page rise, and the agent's words are uncovered. Those read with the page, drawn by "Show earlier", of
 * another view or drawn again are just there.
 *
 * `view` names what is shown, and `still` is whether the page is landing.
 *
 * @decision(DL-309) @decision(DL-310)
 */
export class Arrivals {
  #view: () => string;
  #still: () => boolean;
  #lift: Lift | undefined;
  #flying: string | undefined;
  #drawn = new Set<string>();
  #drawnView: string | undefined;
  #stillUntil = 0;

  constructor(view: () => string, still: () => boolean) {
    this.#view = view;
    this.#still = still;
  }

  /** A message leaves the composer; undefined for one that stays there. */
  leaves(key: string | undefined): void {
    this.#lift = key === undefined ? undefined : liftFrom(key);
    this.#flying = this.#lift?.key;
  }

  /** On a message's bubble: it lands if it is the one on its way. */
  landing = (node: HTMLElement, key: string): void => {
    if (this.#lift?.key !== key) return;
    const from = this.#lift;
    this.#lift = undefined;
    land(node, from);
  };

  /** On a block: it rises if it is new at the end of an open page, and
   *  `words` are uncovered instead. @decision(DL-318) */
  arriving = (node: HTMLElement, { key, last, words = false }: { key: string; last: boolean; words?: boolean }): void => {
    if (this.#view() !== this.#drawnView) {
      this.#drawnView = this.#view();
      this.#stillUntil = performance.now() + StillFor;
    }
    if (this.#drawn.has(key)) return;
    this.#drawn.add(key);
    if (last && !this.#still() && performance.now() > this.#stillUntil && this.#flying !== key) (words ? speak : arrive)(node);
  };
}
