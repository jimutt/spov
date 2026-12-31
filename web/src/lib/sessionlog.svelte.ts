import { untrack } from "svelte";
import { api, unwrap } from "./api/client";
import { logStream, steadyConnection, type LogEvent } from "./api/live";
import { activated } from "./kept";
import { renamesMain, type Conversation } from "./timeline";

/**
 * A session's log as its page holds it: the conversations read once, and
 * the stream of what is recorded. Construct it while the component sets
 * up; it registers its own effects.
 *
 * @decision(DL-058) @decision(DL-017)
 */
export class SessionLog {
  // Raw, not proxied: both are only ever replaced whole, and a deep
  // proxy over a long conversation makes every read of it a trap.
  //
  // @decision(DL-070)
  read = $state.raw<Conversation[]>([]);
  activity = $state.raw<LogEvent[]>([]);
  warnings = $state<string[]>([]);
  /** Why the conversations could not be read. */
  readError = $state<unknown>(undefined);
  /** Whether they have been, now or when they were kept. */
  hasRead = $state(false);
  connected = $state(true);
  /** Whether the recording is over. @decision(DL-018) */
  ended = $state(false);
  /** Why the stream broke for good. */
  tailError = $state<unknown>(undefined);

  #ref: string;
  #refresh: () => void;
  // Bumped to open the stream again, after the last position held.
  // @decision(DL-090)
  #epoch = $state(0);
  // Reads can overlap: mount, a break and the end of the stream all
  // trigger one, and they finish in whatever order the network gives them.
  // Only the newest may write.
  #reading = 0;
  #pending: LogEvent[] = [];
  #flush = 0;

  /** refresh reads the session's own row again. */
  constructor(ref: string, kept: { read?: Conversation[]; activity?: LogEvent[] } | undefined, refresh: () => void) {
    this.#ref = ref;
    this.#refresh = refresh;
    this.read = kept?.read ?? [];
    this.activity = kept?.activity ?? [];
    this.hasRead = kept?.read !== undefined;
    $effect(() => {
      if (!ref) return;
      const ctl = new AbortController();
      void this.#load(ctl.signal);
      return () => ctl.abort();
    });
    $effect(() => {
      if (!ref) return;
      void this.#epoch;
      return this.#follow(untrack(() => this.activity.at(-1)?.pos));
    });
  }

  /** The session runs again: its log goes on from what is held. */
  reopen(): void {
    this.ended = false;
    this.tailError = undefined;
    untrack(() => this.#again());
  }

  /** What is held was another reader's: everything is read from its start. */
  startOver(): void {
    this.read = [];
    this.activity = [];
    this.#again();
  }

  #again(): void {
    this.#epoch++;
    void this.#load(new AbortController().signal);
  }

  /** On mount, after a break, and once when the stream ends; never on a
   *  timer. */
  async #load(signal: AbortSignal): Promise<void> {
    const mine = ++this.#reading;
    try {
      const body = await unwrap(
        await api.GET("/api/v1/sessions/{ref}/messages", { params: { path: { ref: this.#ref } }, signal }),
      );
      if (signal.aborted || mine !== this.#reading) return;
      this.read = (body?.conversations ?? []) as Conversation[];
      this.warnings = body?.warnings ?? [];
      this.readError = undefined;
      this.hasRead = true;
    } catch (err) {
      if (!signal.aborted && mine === this.#reading) this.readError = err;
    }
  }

  #follow(after: number | undefined): () => void {
    const ctl = new AbortController();
    void (async () => {
      // A page nobody sees yet holds no stream. @decision(DL-304)
      await activated();
      if (ctl.signal.aborted) return;
      const events = logStream(this.#ref, {
        signal: ctl.signal,
        after,
        onConnected: steadyConnection((c) => (this.connected = c), ctl.signal),
        // @decision(DL-058)
        onGap: () => void this.#load(ctl.signal),
        onEnded: () => {
          this.ended = true;
          void this.#load(ctl.signal);
          // The row is polled only while it is starting, so without this
          // the header keeps saying `running` after the sandbox has gone.
          // @decision(DL-017)
          this.#refresh();
        },
      });
      for await (const ev of events) this.#absorb(ev);
    })().catch((err) => {
      // The page keeps whatever it already read, but a tail that broke for
      // good must say so: silence there reads as "still live".
      if (!ctl.signal.aborted) this.tailError = err;
    });
    return () => {
      ctl.abort();
      clearTimeout(this.#flush);
      this.#flush = 0;
      this.#pending = [];
    };
  }

  // Batches a burst of replayed frames into one update on the following
  // macrotask, rather than sorting and grouping again for each.
  //
  // @decision(DL-058)
  #absorb(ev: LogEvent): void {
    this.#pending.push(ev);
    if (this.#flush) return;
    this.#flush = setTimeout(() => {
      this.#flush = 0;
      // A rename of the main conversation reads the session again, once
      // for each batch, for its title. @decision(DL-151)
      const renamed = renamesMain(this.#pending);
      this.activity = [...this.activity, ...this.#pending];
      this.#pending = [];
      if (renamed) this.#refresh();
    }, 0) as unknown as number;
  }
}
