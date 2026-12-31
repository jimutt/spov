import { api } from "./api/client";
import { ended } from "./jobcontrols";

/**
 * Cancel job and Discard held work. Each failure is held here, not in the
 * control: a refusal reads the page again, which can withdraw the control,
 * and the message has to outlive it. That read is awaited, so the control
 * stays pending until the page shows the outcome.
 *
 * @decision(DL-057)
 */
export class JobActs {
  cancelFailure = $state<unknown>(undefined);
  discardFailure = $state<unknown>(undefined);
  #id: () => string;
  #reread: () => Promise<void>;

  constructor(id: () => string, reread: () => Promise<void>) {
    this.#id = id;
    this.#reread = reread;
  }

  cancel = async (): Promise<void> => {
    this.cancelFailure = undefined;
    try {
      await ended(() => api.DELETE("/api/v1/jobs/{id}", { params: { path: { id: this.#id() } } }));
    } catch (err) {
      this.cancelFailure = err;
    } finally {
      await this.#reread();
    }
  };

  /** Ends a held sync job's sandbox without applying its work.
   *  @decision(DL-101) @decision(DL-102) */
  discard = async (): Promise<void> => {
    this.discardFailure = undefined;
    try {
      await ended(() => api.POST("/api/v1/jobs/{id}/release", { params: { path: { id: this.#id() } } }));
    } catch (err) {
      this.discardFailure = err;
    } finally {
      await this.#reread();
    }
  };
}
