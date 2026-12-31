/**
 * Whether a media query holds, as state. False without `matchMedia`
 * (jsdom), which is the narrow page. Construct it while the component
 * sets up. `onchange` is told each answer, the first one included.
 */
export class Media {
  matches = $state(false);

  constructor(query: string, onchange?: (matches: boolean) => void) {
    this.matches = typeof window !== "undefined" && window.matchMedia?.(query).matches === true;
    $effect(() => {
      const mq = window.matchMedia?.(query);
      if (!mq) return;
      const on = () => {
        this.matches = mq.matches;
        onchange?.(mq.matches);
      };
      on();
      mq.addEventListener("change", on);
      return () => mq.removeEventListener("change", on);
    });
  }
}
