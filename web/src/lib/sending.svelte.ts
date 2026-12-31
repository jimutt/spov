import { untrack } from "svelte";
import { SvelteSet } from "svelte/reactivity";
import { api } from "./api/client";
import type { LogEvent } from "./api/live";
import { FirstFor, activated, dropFirst, keptFirst } from "./kept";
import { Failed, cancel, echoNote, send, unseen, type Echo, type EchoTrack } from "./steer";
import type { Conversation } from "./timeline";

/** What the log says of a session, as far as sending goes. */
export interface Sendable {
  state: string | undefined;
  /** Whether its recording is over and not about to go on. */
  closed: boolean;
  /** Whether it runs a job. */
  job: boolean;
  /** Whether the server has said so, and not only what the tab kept. */
  known: boolean;
  /** Whether the page has a box to give words back to. */
  box: boolean;
}

/**
 * Messages this browser has sent and the session has not said back. Held
 * by the page, not in the composer: an echo sorts, keys and renders as the
 * message it is about to become, on this transcript.
 *
 * `onopen` is told of each as it is sent, before it is drawn.
 *
 * @decision(DL-059)
 */
export class Echoes {
  #list = $state<Echo[]>([]);
  #conversations: () => Conversation[];
  #activity: () => LogEvent[];
  #onopen: (e: Echo) => void;

  constructor(
    conversations: () => Conversation[],
    activity: () => LogEvent[],
    state: () => string | undefined,
    onopen: (e: Echo) => void,
  ) {
    this.#conversations = conversations;
    this.#activity = activity;
    this.#onopen = onopen;
    // Withdraws a resume's message if the boot fails or its first message
    // could not be delivered. @decision(DL-229)
    let sawBoot = false;
    $effect(() => {
      const now = state();
      const undelivered = activity().some((ev) => ev.name === "spov.session.resume.message_failed");
      untrack(() => {
        if (!this.#list.some((e) => e.resuming && !e.sending)) {
          sawBoot = false;
          return;
        }
        if (now === "starting") sawBoot = true;
        if (undelivered || (sawBoot && (now === "failed" || now === "stopped"))) {
          this.#list = this.#list.filter((e) => !e.resuming);
          sawBoot = false;
        }
      });
    });
  }

  readonly track: EchoTrack = {
    open: (e) => {
      this.#onopen(e);
      this.#list = [...this.#list, e];
    },
    sent: (key, id) => (this.#list = this.#list.map((e) => (e.key === key ? { ...e, id, sending: false } : e))),
    failed: (key) => (this.#list = this.#list.filter((e) => e.key !== key)),
  };

  /** For one that is already drawn, and goes out only now. */
  readonly again: EchoTrack = {
    ...this.track,
    open: (e) => {
      this.#list = this.#list.some((x) => x.key === e.key)
        ? this.#list.map((x) => (x.key === e.key ? e : x))
        : [...this.#list, e];
    },
  };

  // Reconciled by filtering on every render, never removed on arrival:
  // pruning it in an effect would dirty its own dependency.
  //
  // @decision(DL-059)
  /** The ones to draw, as the timeline takes them. */
  readonly drawn = $derived.by(() =>
    unseen(this.#list, this.#conversations(), this.#activity()).map((e) => ({
      key: e.key,
      id: e.id,
      at: e.at,
      text: e.text,
      note: echoNote(e),
      // @decision(DL-212)
      ...(e.skills?.length ? { skills: e.skills } : {}),
      // @decision(DL-206)
      ...(e.images ? { images: e.images } : {}),
    })),
  );
}

/**
 * The one message held in the browser while an interactive session's
 * sandbox starts, sent by itself once it runs: written in the composer, or
 * by the page that started the session. What cannot be sent is given back
 * to the composer, or shown where there is none.
 *
 * @decision(DL-229) @decision(DL-314)
 */
export class HeldMessage {
  message = $state<{ key: string; text: string } | null>(null);
  /** Words for the composer to take back, with the id they may already
   *  have arrived under. */
  restored = $state<{ seq: number; text: string; key?: string } | null>(null);
  /** Words that no box was there to take. */
  neverSent = $state("");
  failure = $state<unknown>(undefined);

  #ref: string;
  #echoes: Echoes;
  #session: () => Sendable;
  #seq = 0;

  constructor(ref: string, echoes: Echoes, session: () => Sendable) {
    this.#ref = ref;
    this.#echoes = echoes;
    this.#session = session;
    const state = $derived(session().state);
    const closed = $derived(session().closed);
    const box = $derived(session().box);
    const settled = $derived(session().known && !session().job);
    this.#takeFirst(() => (settled ? state : undefined));
    $effect(() => {
      const item = this.message;
      if (!item) return;
      if (state === "running" && !closed) {
        this.message = null;
        untrack(() => this.#send(item));
      } else if (state === "stopped" || state === "failed" || closed) {
        dropFirst(ref);
        this.message = null;
        untrack(() => {
          echoes.track.failed(item.key);
          this.#giveBack(item.text);
        });
      }
    });
    $effect(() => {
      if (!box) this.restored = null;
    });
  }

  hold = (text: string, key: string): void => {
    this.failure = undefined;
    this.message = { key, text };
    this.#echoes.track.open({ key, id: key, text: text.trim(), at: Date.now(), sending: false, waiting: true });
  };

  withdraw = (): void => {
    dropFirst(this.#ref);
    if (!this.message) return;
    const { key, text } = this.message;
    this.message = null;
    this.#echoes.track.failed(key);
    this.#restore(text);
  };

  // What the page that started this session was told to say first. Kept
  // until the sandbox has it, so a reload tries again under one id. It is
  // sent by itself only into the run it was written for: a session that
  // ended meanwhile, or one found long after, gives it back as a draft.
  //
  // @decision(DL-314)
  #takeFirst(state: () => string | undefined): void {
    const first = this.#ref ? keptFirst(this.#ref) : undefined;
    let taken = false;
    $effect(() => {
      const now = state();
      if (!first || taken || !now) return;
      taken = true;
      if ((now === "starting" || now === "running") && Date.now() - first.at < FirstFor) {
        void activated().then(() => {
          if (!this.message) this.hold(first.text, first.key);
        });
        return;
      }
      dropFirst(this.#ref);
      untrack(() => this.#giveBack(first.text));
    });
  }

  #send(item: { key: string; text: string }): void {
    const params = { path: { ref: this.#ref } };
    void send(
      item.text,
      "steer",
      (body) => api.POST("/api/v1/sessions/{ref}/messages", { params, body }),
      this.#echoes.again,
      item.key,
      () => item.key,
    ).then(
      () => dropFirst(this.#ref),
      (err) => {
        // Kept unless it was refused for good: a page that is left in the
        // middle of this ends up here too.
        const again = err instanceof Failed && err.replay !== "";
        if (!again) dropFirst(this.#ref);
        this.failure = err instanceof Failed ? err.cause : err;
        this.#restore(item.text, again ? item.key : undefined);
      },
    );
  }

  /** Into the box, or onto the page where there is none. */
  #giveBack(text: string): void {
    if (this.#session().box) this.#restore(text);
    else this.neverSent = text;
  }

  #restore(text: string, key?: string): void {
    this.restored = { seq: ++this.#seq, text, ...(key ? { key } : {}) };
  }
}

/**
 * Cancelling queued messages. Whether one was still waiting is read from
 * the log, so its row says "Cancelling…" until the log says either way.
 *
 * @decision(DL-019)
 */
export class Cancelling {
  readonly ids = new SvelteSet<string>();
  failure = $state<unknown>(undefined);
  #ref: string;

  constructor(ref: string) {
    this.#ref = ref;
  }

  cancel = async (id: string): Promise<void> => {
    if (this.ids.has(id)) return;
    this.ids.add(id);
    this.failure = undefined;
    try {
      await cancel(id, (msg) =>
        api.DELETE("/api/v1/sessions/{ref}/messages/{id}", { params: { path: { ref: this.#ref, id: msg } } }),
      );
    } catch (err) {
      this.ids.delete(id);
      this.failure = err;
    }
  };
}
