import { untrack } from "svelte";
import type { LogEvent } from "./api/live";
import { activated, keptBy } from "./kept";
import { Glance, leave, leftOff, type LeftOff } from "./leftoff";
import type { ReadingPlace } from "./readingplace.svelte";
import type { Block } from "./timeline";
import { happened } from "./turns";

/**
 * Where the reader left this session, and what has happened since. The
 * place is noted as they leave the page or the tab, and looked up as they
 * come back. `id` is undefined until the session is known, and `blocks`
 * are those of the main conversation, empty in a subagent's view.
 *
 * @decision(DL-312)
 */
export class SinceLeft {
  left = $state.raw<LeftOff | undefined>(undefined);
  /** Whether the reader has been told, or has gone on by themselves. */
  caughtUp = $state(true);

  #activity: () => LogEvent[];
  #blocks: () => Block[];
  readonly events = $derived.by(() => {
    const { left } = this;
    return left ? this.#activity().filter((e) => e.pos > left.pos) : [];
  });
  readonly #missed = $derived.by(() => this.events.some(happened));
  /** The first block that is wholly from after the reader left. */
  readonly key = $derived.by(() => {
    const { left } = this;
    if (!left || !this.#missed) return undefined;
    return this.#blocks().find((b) => {
      const at = b.kind === "events" ? b.events[0]?.at : b.entry.at;
      return at !== undefined && new Date(at).getTime() > left.seen;
    })?.key;
  });

  constructor(id: () => string | undefined, activity: () => LogEvent[], blocks: () => Block[]) {
    this.#activity = activity;
    this.#blocks = blocks;
    const session = $derived(id());
    $effect(() => {
      if (session) return this.#watch(session);
    });
  }

  /** Whether there is something to tell. */
  get untold(): boolean {
    return this.left !== undefined && this.#missed && !this.caughtUp;
  }

  /** Takes the reader to the line where they left. */
  async read(place: ReadingPlace): Promise<void> {
    if (!this.key) return;
    this.caughtUp = true;
    await place.drawFrom(this.key);
    const line = document.querySelector<HTMLElement>('[data-testid="left-here"]');
    place.standAt(line);
    line?.focus({ preventScroll: true });
    place.measure();
  }

  #watch(id: string): () => void {
    let away = true;
    let cameAt = 0;
    const back = () => {
      if (!away || document.visibilityState === "hidden") return;
      away = false;
      cameAt = Date.now();
      const was = leftOff(id);
      if (!was) return;
      this.left = was;
      this.caughtUp = false;
    };
    const gone = () => {
      if (away) return;
      away = true;
      const last = this.#activity().at(-1);
      const user = keptBy();
      if (last && user && Date.now() - cameAt >= Glance) leave(user, id, last.pos, Date.parse(last.at));
    };
    const onLook = () => (document.visibilityState === "hidden" ? gone() : back());
    void activated().then(() => untrack(back));
    document.addEventListener("visibilitychange", onLook);
    window.addEventListener("pagehide", gone);
    window.addEventListener("pageshow", back);
    return () => {
      document.removeEventListener("visibilitychange", onLook);
      window.removeEventListener("pagehide", gone);
      window.removeEventListener("pageshow", back);
    };
  }
}
