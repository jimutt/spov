import { tick } from "svelte";
import { activated, prerendering } from "./kept";
import { touchFirst } from "./steer";
import { Tail, atBottom } from "./tail";
import type { Block } from "./timeline";
import { earlier, held, windowOf, type Start } from "./transcriptwindow";

/** How long after the last addition a page has landed, and the longest it
 *  may take, in ms. */
const LandedAfter = 300;
const LandingMax = 1_500;

/** The page scrolls in the document rather than in a container, so the
 *  scrolling element is the document's. @decision(DL-057) */
function scroller(): HTMLElement | null {
  if (typeof document === "undefined") return null;
  return (document.scrollingElement as HTMLElement | null) ?? document.documentElement;
}

/** Firefox on a touch screen, which draws its top bar wrongly after a
 *  scroll that is not smooth. @decision(DL-163) */
const scrollsOnly = (): boolean =>
  touchFirst() && typeof CSS !== "undefined" && Boolean(CSS.supports?.("-moz-appearance", "none"));

/** Where a reader was, to be put back. */
export interface Place {
  following: boolean;
  start: Start;
  top: number;
}

/**
 * Where the reader is in a conversation: which blocks are drawn, whether
 * the page follows its end, and every scroll the page makes itself. It
 * registers its own effects, so construct it while the component sets up.
 *
 * `blocks` is the whole conversation, and `paused` is whether something
 * else stands in its place, whose scrolling says nothing about it.
 *
 * @decision(DL-057) @decision(DL-070) @decision(DL-163)
 */
export class ReadingPlace {
  /**
   * Whether the reader is at the end right now, as measured, not whether
   * the page follows. Content growth moves the end without a scroll event,
   * so a control keyed on the latch alone would go stale until the reader
   * next moved. A page that follows is at its end or on its way there.
   *
   * @decision(DL-057) @decision(DL-163)
   */
  atEnd = $state(true);
  /**
   * Whether the page is still landing. Until what it reads first has
   * settled it is put at its end, never seen travelling there. That ends a
   * moment after the last addition, or as the reader touches the page, and
   * a page prepared unseen has not begun to land.
   *
   * @decision(DL-302)
   */
  landing = !scrollsOnly();

  #blocks: () => Block[];
  #paused: () => boolean;
  #tail = new Tail();
  // Only a window of the newest blocks is drawn. It slides while the page
  // follows the tail and is held once the reader leaves the end.
  //
  // @decision(DL-070)
  #start = $state<Start>(undefined);
  #landed: ReturnType<typeof setTimeout> | undefined;
  readonly #drawn = $derived.by(() => windowOf(this.#blocks(), this.#start));

  constructor(blocks: () => Block[], paused: () => boolean) {
    this.#blocks = blocks;
    this.#paused = paused;
    $effect(() => this.#land());
    $effect(() => {
      this.#anchoring();
      return () => {
        document.documentElement.style.overflowAnchor = "";
      };
    });
    $effect(() => {
      const onScroll = () => this.#onScroll();
      window.addEventListener("scroll", onScroll, { passive: true });
      return () => window.removeEventListener("scroll", onScroll);
    });
    // The page also follows growth no event announces: a font arriving, an
    // image, the dock changing height. So does the screen shrinking under
    // it: a phone's keyboard opening resizes the viewport
    // (`interactive-widget=resizes-content`), which changes no element's
    // size on a long page, and the end would slip behind the dock.
    //
    // @decision(DL-106) @decision(DL-057) @decision(DL-154)
    $effect(() => {
      const follow = () => this.#grew();
      window.addEventListener("resize", follow);
      const watch = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(follow);
      watch?.observe(document.body);
      return () => {
        window.removeEventListener("resize", follow);
        watch?.disconnect();
      };
    });
    // Runs again whenever the conversation grew, which reading the length
    // registers. The scroll waits a frame, so that it measures the layout
    // with the new rows.
    $effect(() => {
      void this.#blocks().length;
      const frame = requestAnimationFrame(() => this.#grew());
      return () => cancelAnimationFrame(frame);
    });
  }

  /** The blocks that are drawn, and how many above them are not. */
  get drawn(): ReturnType<typeof windowOf<Block>> {
    return this.#drawn;
  }

  measure(): void {
    const el = scroller();
    if (el) this.atEnd = this.#tail.following || atBottom(el);
  }

  /**
   * Something is opened or folded where the reader is. Opening stops the
   * page following its end, or it would carry the pressed line away as the
   * new lines open below it. Folding takes the follow up again if that
   * leaves the page at its end.
   *
   * @decision(DL-301) @decision(DL-070)
   */
  inPlace = (opening: boolean): void => {
    const el = scroller();
    if (opening) {
      this.#hold();
    } else if (el && atBottom(el)) {
      this.#tail.following = true;
      this.#start = undefined;
    }
    this.#anchoring();
    this.measure();
  };

  /** Stops following the end. */
  release(): void {
    this.#tail.release();
  }

  /** The same, with what is drawn held as it is. */
  #hold(): void {
    this.release();
    this.#start = held(this.#blocks(), this.#start);
  }

  /**
   * Draws one more window above the first block, then scrolls by what that
   * added, so the block the reader was looking at stays put. Anchoring is
   * off meanwhile, so only this correction moves the page.
   *
   * @decision(DL-070)
   */
  showEarlier = async (ev: MouseEvent): Promise<void> => {
    // The first block's own row, not its time divider, which goes once the
    // block is no longer first.
    let first = (ev.currentTarget as HTMLElement).parentElement?.nextElementSibling ?? null;
    while (first?.matches('[data-testid="time-divider"]')) first = first.nextElementSibling;
    const before = first?.getBoundingClientRect().top;
    this.#tail.release();
    document.documentElement.style.overflowAnchor = "none";
    this.#start = earlier(this.#blocks(), this.#start);
    await tick();
    const after = first?.getBoundingClientRect().top;
    if (before !== undefined && after !== undefined && after !== before) scroller()?.scrollBy(0, after - before);
    this.#anchoring();
  };

  /**
   * To the end once the page has changed, wherever the reader was: sending
   * is a request to see the answer, and another view starts at its end.
   *
   * @decision(DL-106) @decision(DL-057)
   */
  async backToEnd(): Promise<void> {
    this.#start = undefined;
    await tick();
    requestAnimationFrame(this.toEnd);
  }

  /** To the end, and following it. The latch is armed first and only a
   *  move up releases it, so the frames of the way down keep it.
   *  @decision(DL-163) */
  toEnd = (): void => {
    const el = scroller();
    if (!el) return;
    this.landing = false; // the reader asked to be taken there
    this.#followTo(el, this.#tail.resume(el));
    this.#anchoring();
    this.measure();
  };

  /** Draws from this block on, if it was not drawn before. */
  async drawFrom(key: string): Promise<void> {
    this.#hold();
    const index = this.#blocks().findIndex((b) => b.key === key);
    if (index >= 0 && index < this.#drawn.hidden) this.#start = { key, index };
    this.#anchoring();
    await tick();
  }

  /** A place is stood at, not travelled to, but for the browser where that
   *  has a fault. @decision(DL-313) @decision(DL-163) */
  standAt(el: Element | null | undefined, block: ScrollLogicalPosition = "start"): void {
    el?.scrollIntoView?.({ block, behavior: scrollsOnly() ? "smooth" : "instant" });
  }

  /** To an ask, from the badge of the subagent that raised it.
   *  @decision(DL-112) */
  toAsk = (id: string): void => {
    const el = Array.from(document.querySelectorAll<HTMLElement>("[data-ask-id]")).find((e) => e.dataset.askId === id);
    el?.scrollIntoView?.({ block: "center", behavior: "smooth" });
  };

  /** Where the reader is, for putBack. */
  here(): Place {
    return {
      following: this.#tail.following,
      start: held(this.#blocks(), this.#start),
      top: scroller()?.scrollTop ?? 0,
    };
  }

  /** The same blocks above, so the same distance from the top. */
  async putBack(place: Place): Promise<void> {
    this.#start = place.following ? undefined : place.start;
    await tick();
    const el = scroller();
    el?.scrollTo({ top: place.following ? this.#tail.resume(el) : place.top, behavior: "instant" });
    this.#anchoring();
  }

  #land(): () => void {
    const over = () => {
      this.landing = false;
      clearTimeout(this.#landed);
    };
    let longest: ReturnType<typeof setTimeout> | undefined;
    let here = true;
    const unseen = prerendering();
    void activated().then(() => {
      if (!here) return;
      longest = setTimeout(over, LandingMax);
      const el = scroller();
      if (unseen && el && this.#tail.following) this.#followTo(el, el.scrollHeight);
    });
    const touches = ["wheel", "touchstart", "pointerdown", "keydown"] as const;
    touches.forEach((t) => window.addEventListener(t, over, { passive: true }));
    return () => {
      here = false;
      clearTimeout(longest);
      clearTimeout(this.#landed);
      touches.forEach((t) => window.removeEventListener(t, over));
    };
  }

  // A scroll the page makes to keep up with the end as it moves: smooth,
  // never instant, since Firefox for Android stops drawing the top bar
  // after an instant one until the reader's next touch. Except while the
  // page is landing, which it never is in that browser.
  //
  // @decision(DL-163) @decision(DL-302)
  #followTo(el: HTMLElement, to: number): void {
    if (this.landing && !prerendering()) {
      clearTimeout(this.#landed);
      this.#landed = setTimeout(() => (this.landing = false), LandedAfter);
    }
    el.scrollTo({ top: to, behavior: this.landing ? "instant" : "smooth" });
  }

  #onScroll(): void {
    const el = scroller();
    if (!el || this.#paused()) return;
    this.#tail.onScroll(el);
    this.measure();
    // @decision(DL-070)
    this.#start = this.#tail.following ? undefined : held(this.#blocks(), this.#start);
    this.#anchoring();
  }

  // Follows only while the latch is armed: what arrives while the reader
  // is up the page must not take them back down. Growing also moves the
  // end away from them with no scroll event, so it is measured again.
  #grew(): void {
    const el = scroller();
    if (!el) return;
    const to = this.#tail.onGrow(el);
    if (to !== undefined) this.#followTo(el, to);
    this.measure();
  }

  // Scroll anchoring is off while the page follows the tail: a sliding
  // window drops blocks above the reader, and anchoring would move them up
  // by that height in the same frame the page moved them to the end.
  //
  // @decision(DL-070)
  #anchoring(): void {
    if (typeof document !== "undefined") {
      document.documentElement.style.overflowAnchor = this.#tail.following ? "none" : "";
    }
  }
}
