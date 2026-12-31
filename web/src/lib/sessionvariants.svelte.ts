import { untrack } from "svelte";
import { api, unwrap } from "./api/client";
import { VariantsRetries, VariantsRetryMs, type ModelVariants } from "./reasoning";

/**
 * The reasoning modes a running session's sandbox lists: read once for
 * each sandbox, at the page's level so a composer drawn again asks for
 * nothing, and while none are read again now and then, a bounded number of
 * times. A store read. `sandbox` is "" while none runs.
 *
 * @decision(DL-161) @decision(DL-018)
 */
export class SessionVariants {
  list = $state<ModelVariants | undefined>(undefined);
  #ref: string;
  // Reads are numbered, so an older answer never replaces a newer one.
  #reads = 0;

  constructor(ref: string, sandbox: () => string) {
    this.#ref = ref;
    const current = $derived(sandbox());
    $effect(() => {
      if (!current) return;
      this.list = undefined;
      void this.read();
      // Only a read made counts: a hidden tab's ticks ask for nothing.
      let tries = 0;
      const timer = setInterval(() => {
        if (untrack(() => this.list?.read) || tries >= VariantsRetries) {
          clearInterval(timer);
          return;
        }
        if (document.visibilityState !== "visible") return;
        tries++;
        void this.read();
      }, VariantsRetryMs);
      return () => clearInterval(timer);
    });
  }

  read = async (): Promise<void> => {
    const n = ++this.#reads;
    try {
      const body = await unwrap(
        await api.GET("/api/v1/sessions/{ref}/model-variants", { params: { path: { ref: this.#ref } } }),
      );
      if (n === this.#reads && body) this.list = body;
    } catch {
      // No list, no reasoning choice.
    }
  };
}
