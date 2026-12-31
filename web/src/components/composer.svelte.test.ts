import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";
import { SentImages } from "../lib/attachments";

/**
 * The composer, mounted: what is left after steer.ts holds the logic is
 * markup-only — which control is drawn for which job state, and whether
 * a keystroke is wired to the send.
 *
 * @decision(DL-059) @decision(DL-052)
 */

/**
 * Installed by vi.hoisted: openapi-fetch binds `globalThis.fetch` when
 * the client is CREATED and `client.ts` creates it at import, so a stub
 * installed in the test body is captured by nothing and the request
 * goes to the real network.
 */
const stub = vi.hoisted(() => {
  let release!: (r: Response) => void;
  let failInFlight!: (e: unknown) => void;
  // openapi-fetch hands `fetch` a Request object and no init, so the
  // body is read off the Request rather than out of the call arguments.
  // A helper that looked at `init.body` sees nothing and every
  // assertion about what was SENT passes vacuously.
  const bodies: Record<string, unknown>[] = [];
  const urls: string[] = [];
  let breaks = false;
  // Only a MESSAGE hangs. Stop and Resume answer at once, because what
  // this file asserts about them is what they said and where they went
  // rather than what the page looks like mid-request.
  let stopped = true;
  let resumeStatus = 204;
  let sessionResume: "ok" | "unreadable" | "refused" = "ok";
  // The session's skills, as GET …/skills answers. @decision(DL-211)
  let skills: unknown[] = [];
  let skillReads = 0;
  let skillsFail = false;
  // What the compaction route answers: in flight like a message, or a
  // refusal. @decision(DL-261)
  let compactRefused = false;
  const json = (body: unknown, status: number) =>
    new Response(JSON.stringify(body), {
      status,
      headers: { "content-type": status === 204 ? "text/plain" : "application/json" },
    });
  const sent = vi.fn(async (input: RequestInfo | URL) => {
    const req = input instanceof Request ? input : new Request(String(input));
    // The model list, which says which models take images. @decision(DL-207)
    if (req.method === "GET" && new URL(req.url).pathname === "/api/v1/models") {
      return json({ providers: [{ provider: "p", name: "P", key_env: "K", have_key: true, models: ["p/vision", "p/text"], image_input: ["p/vision"] }], catalogue: { source: "snapshot", as_of: "2026-11-29T00:00:00Z" } }, 200);
    }
    if (req.method === "GET" && new URL(req.url).pathname.endsWith("/skills")) {
      skillReads++;
      if (skillsFail) return json({ title: "Bad Gateway", status: 502 }, 502);
      return json({ skills }, 200);
    }
    if (req.method !== "POST") return new Response(null, { status: 404 });
    const path = new URL(req.url).pathname;
    urls.push(path);
    const raw = await req.text();
    bodies.push((raw ? JSON.parse(raw) : {}) as Record<string, unknown>);
    if (breaks) throw new TypeError("Failed to fetch");
    if (path.endsWith("/compact") && compactRefused) {
      return json({ title: "Conflict", status: 409, detail: "the session has no conversation recorded yet" }, 409);
    }
    if (path.endsWith("/interrupt")) {
      return json({ interrupted: stopped, conversation: "ses_1" }, 200);
    }
    // A session's resume answers with the session, starting again; an
    // unreadable answer is `sessionResume: "unreadable"`.
    if (path.startsWith("/api/v1/sessions/") && path.endsWith("/resume")) {
      if (sessionResume === "unreadable") return json({}, 202);
      if (sessionResume === "refused") return json({ title: "Conflict", status: 409, detail: "the session is running" }, 409);
      return json({ id: "ses_1", state: "starting" }, 202);
    }
    if (path.endsWith("/resume")) {
      if (resumeStatus === 204) return new Response(null, { status: 204 });
      return new Response(JSON.stringify({ title: "the job is running, so it cannot be resumed" }), {
        status: resumeStatus,
        headers: { "content-type": "application/problem+json" },
      });
    }
    // Never answers until the test says so, which is what makes "in
    // flight" a state an assertion can hold.
    return new Promise<Response>((resolve, reject) => {
      release = resolve;
      failInFlight = reject;
    });
  });
  globalThis.fetch = sent as unknown as typeof globalThis.fetch;
  return {
    sent,
    bodies: () => bodies,
    // Module-scoped, so it has to be cleared between tests or every
    // count is the whole file's rather than this test's.
    urls: () => urls,
    reset: () => {
      breaks = false;
      stopped = true;
      resumeStatus = 204;
      sessionResume = "ok";
      skills = [];
      skillReads = 0;
      skillsFail = false;
      compactRefused = false;
      bodies.splice(0, bodies.length);
      urls.splice(0, urls.length);
    },
    /** What the sandbox lists, and how often it was asked. @decision(DL-211) */
    offerSkills: (list: unknown[]) => (skills = list),
    skillReads: () => skillReads,
    failSkills: (on: boolean) => (skillsFail = on),
    refuseCompaction: () => (compactRefused = true),
    /** The request never arrives at all, which is not an ApiError. */
    breakTheNetwork: () => (breaks = true),
    mendTheNetwork: () => (breaks = false),
    /** What the sandbox answers to an interrupt. */
    stopAnswers: (was: boolean) => (stopped = was),
    refuseTheResume: (status: number) => (resumeStatus = status),
    sessionResumeAnswers: (how: "ok" | "unreadable" | "refused") => (sessionResume = how),
    /** The request in flight fails as a dropped connection would. */
    fail: () => failInFlight(new TypeError("Failed to fetch")),
    answer: () =>
      release(
        new Response(JSON.stringify({ id: "msg_1", conversation: "ses_1", delivery: "steer" }), {
          status: 202,
          headers: { "content-type": "application/json" },
        }),
      ),
  };
});

// Imported AFTER the stub is installed, which is what the hoisting is
// for.
import Composer from "./Composer.svelte";
import type { JobState } from "../lib/steer";
import type { SubagentNode } from "../lib/subagentview";

beforeEach(() => stub.reset());

async function settle() {
  for (let i = 0; i < 30; i++) await Promise.resolve();
  flushSync();
}

interface Drawn {
  jobKnown?: boolean;
  /** `null` means "pass none", which `undefined` cannot say here: a
   *  job's id is synthesised for every state so the ordinary tests need
   *  not name one, and without this the `no id` branch is unreachable
   *  from the harness and could only be asserted about. */
  jobId?: string | null;
  /** Whether a turn is running, which is what Stop turns on. */
  inFlight?: boolean;
  /** Whether a compaction is running. @decision(DL-262) */
  compacting?: boolean;
  /** The sandbox is still starting. @decision(DL-229) */
  starting?: boolean;
  /** How many subagents are working. @decision(DL-144) */
  working?: number;
  /** The working subagents the status line lists. @decision(DL-265) */
  workingSubagents?: readonly SubagentNode[];
  onview?: (ev: MouseEvent, agent: string) => void;
  /** Supplied when a test needs to control WHEN the re-read lands. */
  onJobChanged?: () => void | Promise<void>;
  /** The session's model, which the composer's chip names. */
  model?: string;
  /** The models' reasoning modes, as the page read them. @decision(DL-161) */
  variants?: { read: boolean; models: Record<string, string[]> };
  /** A stopped session's resume, which turns the box into its resume. @decision(DL-165) */
  resume?: { mode: "snapshot" | "transcript" };
  onResumed?: () => void | Promise<void>;
  /** The running sandbox, which skills are offered for. @decision(DL-211) */
  sandbox?: string;
  /** Where the page keeps the images it sent. @decision(DL-206) */
  sent?: import("../lib/attachments").SentImages;
}

function draw(jobState?: JobState, opts: Drawn = {}) {
  const target = document.createElement("div");
  document.body.append(target);
  const track = { open: vi.fn(), sent: vi.fn(), failed: vi.fn() };
  const changed = vi.fn(opts.onJobChanged);
  const given = opts.jobId === undefined ? (jobState ? "job_1" : undefined) : opts.jobId;
  const app = mount(Composer, {
    target,
    props: {
      ref: "ses_1",
      jobKnown: opts.jobKnown ?? true,
      jobState,
      jobId: given ?? undefined,
      inFlight: opts.inFlight ?? false,
      working: opts.working,
      workingSubagents: opts.workingSubagents,
      onview: opts.onview,
      compacting: opts.compacting,
      starting: opts.starting,
      model: opts.model,
      variants: opts.variants,
      onEcho: track,
      onJobChanged: changed,
      resume: opts.resume,
      onResumed: opts.onResumed,
      sandbox: opts.sandbox,
      sent: opts.sent,
    },
  });
  const pick = <T extends Element>(id: string) =>
    target.querySelector(`[data-testid="${id}"]`) as T | null;
  const opened = (toggle: string, note: string) => {
    if (!pick(note)) {
      pick(toggle)?.querySelector("button")?.click();
      flushSync();
    }
    return pick(note)?.textContent ?? "";
  };
  return {
    target,
    track,
    changed,
    box: () => target.querySelector("#composer-text") as HTMLTextAreaElement | null,
    button: () => pick<HTMLButtonElement>("composer-send"),
    after: () => pick<HTMLSelectElement>("composer-after"),
    interruptSend: () => pick<HTMLButtonElement>("composer-interrupt-send"),
    stop: () => pick<HTMLButtonElement>("composer-stop"),
    stopped: () => pick("composer-stopped")?.textContent ?? "",
    resume: () => pick<HTMLButtonElement>("composer-resume"),
    // Resume job's explanation sits behind an (i); this opens it first.
    resumeNote: () => opened("composer-controls-info", "composer-resume-note"),
    refusal: () => pick("composer-refusal")?.textContent ?? "",
    chip: () => pick<HTMLButtonElement>("composer-options-toggle")!,
    options: () => target.querySelector("#composer-options") as HTMLElement,
    form: () => pick<HTMLFormElement>("composer") as HTMLFormElement,
    done: () => {
      unmount(app);
      target.remove();
    },
  };
}

describe("which control the composer draws", () => {
  // A job parked on a question draws the reason instead of a box.
  //
  // @decision(DL-059) @decision(DL-052)
  it("draws the reason instead of a box on a job that cannot take a message", () => {
    const c = draw("blocked");
    expect(c.box()).toBeNull();
    expect(c.refusal()).toContain("parked on a question");
    c.done();
  });

  it("draws the box on a running job", () => {
    const c = draw("running");
    expect(c.box()).not.toBeNull();
    c.done();
  });

  // @decision(DL-052)
  it("draws the box on a job already steered", () => {
    const c = draw("steered");
    expect(c.box()).not.toBeNull();
    c.done();
  });

  // What follows a message is asked on a running job only.
  //
  // @decision(DL-059) @decision(DL-052)
  it("asks what follows only on a running job", () => {
    const job = draw("running");
    expect(job.after()).not.toBeNull();
    job.done();

    for (const state of [undefined, "steered"] as const) {
      const other = draw(state);
      expect(other.after(), String(state)).toBeNull();
      other.done();
    }
  });

  // The after choice's words are its explanation: no (i) beside it, and
  // Send has no line of its own on any screen.
  //
  // @decision(DL-117) @decision(DL-221)
  it("explains neither the after choice nor Send", () => {
    for (const state of ["running", undefined, "steered"] as const) {
      const c = draw(state, { inFlight: true });
      expect(c.target.querySelector('[data-testid="composer-note-info"]'), String(state)).toBeNull();
      expect(c.target.textContent, String(state)).not.toContain("Read once the current step finishes");
      c.done();
    }
  });
});

describe("sending from the box", () => {
  // Enter sends, Shift-Enter does not — wired in the template, so only
  // a mounted component can check it. Does not assert that Shift-Enter
  // inserts a newline: jsdom does no default text editing, so only the
  // absence of a send is observable here.
  //
  // @decision(DL-059)
  it("sends on Enter and not on Shift-Enter", async () => {
    const c = draw("running");
    const box = c.box()!;
    box.value = "carry on";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();

    const shifted = new KeyboardEvent("keydown", {
      key: "Enter",
      shiftKey: true,
      bubbles: true,
      cancelable: true,
    });
    box.dispatchEvent(shifted);
    await settle();
    expect(stub.bodies()).toHaveLength(0);
    expect(shifted.defaultPrevented).toBe(false);

    const plain = new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true });
    box.dispatchEvent(plain);
    await settle();
    expect(plain.defaultPrevented).toBe(true);
    expect(stub.bodies()).toHaveLength(1);
    expect(stub.bodies()[0].text).toBe("carry on");
    expect(String(stub.bodies()[0].id)).toMatch(/^msg_/);

    stub.answer();
    await settle();
    c.done();
  });

  // Where the message went, which nothing else in this suite says. A
  // send posted at the wrong `ref` reaches a session the reader is not
  // looking at and can be one they do not own — the server refuses
  // that, but the page must not be the thing asking.
  //
  // @decision(DL-059) @decision(DL-019)
  it("posts to the session it was given, and clears the box on success", async () => {
    const c = draw("running");
    const box = c.box()!;
    box.focus();
    box.value = "hello";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    c.button()!.click();
    await settle();
    expect(stub.urls()).toEqual(["/api/v1/sessions/ses_1/messages"]);
    // Cleared at once and never disabled, so the box keeps its focus
    // through the send and a phone keeps its keyboard up.
    //
    // @decision(DL-155)
    expect(c.box()!.value).toBe("");
    expect(c.box()!.disabled).toBe(false);
    expect(document.activeElement).toBe(c.box());

    stub.answer();
    await settle();
    // Still cleared, or the next Enter sends the same words again.
    expect(c.box()!.value).toBe("");
    expect(document.activeElement).toBe(c.box());
    c.done();
  });

  // Words written while a send was in flight are kept behind the
  // refused ones.
  //
  // @decision(DL-155)
  it("gives refused words back ahead of what was written since", async () => {
    const c = draw("running");
    const box = c.box()!;
    box.value = "first";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    c.button()!.click();
    await settle();
    box.value = "second";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    // The request already went out; its answer fails as a dropped
    // connection would.
    stub.fail();
    await settle();
    expect(c.box()!.value).toBe("first\nsecond");
    c.done();
  });

  // The echo opens before the answer arrives, `sent` only once it does.
  //
  // @decision(DL-059)
  it("reports the echo before the server answers", async () => {
    const c = draw("running");
    const box = c.box()!;
    box.value = "hello";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    c.button()!.click();
    await settle();

    expect(c.track.open).toHaveBeenCalledTimes(1);
    expect(c.track.sent).not.toHaveBeenCalled();
    stub.answer();
    await settle();
    expect(c.track.sent).toHaveBeenCalledTimes(1);
    c.done();
  });

  // A disabled button dispatches nothing, so the submit is fired
  // directly on the form to check the handler's own guard.
  //
  // @decision(DL-059) @decision(DL-019)
  it("refuses a second send while one is in flight", async () => {
    const c = draw("running");
    const box = c.box()!;
    box.value = "hello";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    c.button()!.click();
    await settle();
    expect(stub.bodies()).toHaveLength(1);
    expect(c.button()!.disabled).toBe(true);

    c.form().dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await settle();
    expect(stub.bodies()).toHaveLength(1);

    stub.answer();
    await settle();
    c.done();
  });

  // Send steers, with the reader's choice of what follows, and the
  // choice goes back to continue after the send.
  //
  // @decision(DL-059) @decision(DL-019) @decision(DL-052)
  it("sends the message with what the reader chose to follow it", async () => {
    const c = draw("running");
    c.after()!.value = "handover";
    c.after()!.dispatchEvent(new Event("change", { bubbles: true }));
    const box = c.box()!;
    box.value = "over to me after this";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();

    c.button()!.click();
    await settle();
    expect(stub.bodies()[0].delivery).toBe("steer");
    expect(stub.bodies()[0].after).toBe("handover");

    stub.answer();
    await settle();
    expect(c.after()!.value).toBe("continue");
    c.done();
  });

  // There is no combined Interrupt & send: Send, then Interrupt, does the same.
  //
  // @decision(DL-059)
  it("draws no Interrupt & send", () => {
    const c = draw("running", { inFlight: true });
    expect(c.interruptSend()).toBeNull();
    c.done();
  });

  // A transport failure must reach the reader, with the text given back
  // and the button offered again.
  //
  // @decision(DL-059)
  it("shows a transport failure and gives the words back", async () => {
    stub.breakTheNetwork();
    const c = draw("running");
    const box = c.box()!;
    box.value = "still there?";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    c.button()!.click();
    await settle();

    expect(c.track.failed).toHaveBeenCalledTimes(1);
    expect(c.target.querySelector('[role="alert"]')?.textContent).toContain("Failed to fetch");
    expect(c.box()!.value).toBe("still there?");
    expect(c.button()!.disabled).toBe(false);
    c.done();
  });

  // A retry with another choice of what follows is another message: it
  // mints its own id rather than replaying the one the failed send minted.
  //
  // @decision(DL-059)
  it("mints a new id when the retry chooses differently", async () => {
    stub.breakTheNetwork();
    const c = draw("running");
    const box = c.box()!;
    box.value = "use the other branch";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    c.button()!.click();
    await settle();
    stub.mendTheNetwork();
    c.after()!.value = "handover";
    c.after()!.dispatchEvent(new Event("change", { bubbles: true }));
    flushSync();
    c.button()!.click();
    await settle();
    const [first, second] = stub.bodies();
    expect(first.after).toBe("continue");
    expect(second.after).toBe("handover");
    expect(second.id).not.toBe(first.id);
    stub.answer();
    await settle();
    c.done();
  });

  // A retry after an indeterminate failure carries the same id, never a
  // fresh one, so it cannot deliver the message twice.
  //
  // @decision(DL-059)
  it("sends the same id again after a failure that may have arrived", async () => {
    stub.breakTheNetwork();
    const c = draw("running");
    const box = c.box()!;
    box.value = "are you there?";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    c.button()!.click();
    await settle();
    const first = String(stub.bodies()[0].id);

    stub.mendTheNetwork();
    c.button()!.click();
    await settle();
    expect(stub.bodies()).toHaveLength(2);
    expect(stub.bodies()[1].id).toBe(first);

    stub.answer();
    await settle();
    // And once it lands, the NEXT message is a new one.
    box.value = "again";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    c.button()!.click();
    await settle();
    expect(stub.bodies()[2].id).not.toBe(first);
    stub.answer();
    await settle();
    c.done();
  });

  // An empty box sends nothing, by the handler as well as by the
  // attribute — Enter reaches the handler directly.
  it("sends nothing from an empty box", async () => {
    const c = draw("running");
    const before = stub.bodies().length;
    c.box()!.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
    await settle();
    expect(stub.bodies()).toHaveLength(before);
    expect(c.button()!.disabled).toBe(true);
    c.done();
  });
});

describe("stopping a turn", () => {
  // Stop is drawn only while a turn is running.
  //
  // @decision(DL-059) @decision(DL-053)
  it("draws Stop only while a turn is running", () => {
    const idle = draw("running", { inFlight: false });
    expect(idle.stop()).toBeNull();
    idle.done();

    const busy = draw("running", { inFlight: true });
    expect(busy.stop()).not.toBeNull();
    busy.done();
  });

  // @decision(DL-059) @decision(DL-053)
  it("draws no Stop on a job whose turn must not be stopped", () => {
    for (const state of ["blocked", "queued", "provisioning", "delivering"] as JobState[]) {
      const c = draw(state, { inFlight: true });
      expect(c.stop(), state).toBeNull();
      c.done();
    }
  });

  // An interactive session has no job and none of DL-052's or DL-053's
  // job rules apply to it.
  it("draws Stop on an interactive session", () => {
    const c = draw(undefined, { inFlight: true });
    expect(c.stop()).not.toBeNull();
    c.done();
  });

  // @decision(DL-059) @decision(DL-019) @decision(DL-053)
  it("posts the interrupt to the session it was given, naming no conversation", async () => {
    const c = draw("running", { inFlight: true });
    c.stop()!.click();
    await settle();
    expect(stub.urls()).toEqual(["/api/v1/sessions/ses_1/interrupt"]);
    expect(stub.bodies()[0]).toEqual({});
    expect(c.stopped()).toContain("The turn was interrupted");
    // Does not re-read the job; see DL-059.
    expect(c.changed).not.toHaveBeenCalled();
    c.done();
  });

  // The interrupted turn's end and the resumed turn's start can land
  // together, so `inFlight` never falls; the outcome still goes once
  // the resumed turn has ended.
  //
  // @decision(DL-059)
  it("drops the outcome once a later turn has ended, even if in-flight never fell", async () => {
    const target = document.createElement("div");
    document.body.append(target);
    const props = $state({
      ref: "ses_1",
      jobKnown: true,
      inFlight: true,
      turnsEnded: 3,
      onEcho: { open: vi.fn(), sent: vi.fn(), failed: vi.fn() },
    });
    const app = mount(Composer, { target, props });
    const said = () => target.querySelector('[data-testid="composer-stopped"]')?.textContent ?? "";
    (target.querySelector('[data-testid="composer-stop"]') as HTMLButtonElement).click();
    await settle();
    expect(said()).toContain("The turn was interrupted");
    // The interrupted turn ends, and the turn reading what was sent has
    // already begun: still the outcome of the last turn to end.
    props.turnsEnded = 4;
    flushSync();
    expect(said()).toContain("The turn was interrupted");
    props.turnsEnded = 5;
    props.inFlight = false;
    flushSync();
    expect(said()).toBe("");
    unmount(app);
    target.remove();
  });

  // `interrupted: false` is an ordinary success and must not read as
  // "the session was idle".
  //
  // @decision(DL-059) @decision(DL-053)
  it("reports a false as success without claiming the session was idle", async () => {
    stub.stopAnswers(false);
    const c = draw("running", { inFlight: true });
    c.stop()!.click();
    await settle();
    expect(c.target.querySelector('[role="alert"]')).toBeNull();
    const said = c.stopped().toLowerCase();
    expect(said).toContain("accepted");
    expect(said).toContain("either");
    c.done();
  });

  // @decision(DL-059)
  it("shows a stop that failed", async () => {
    stub.breakTheNetwork();
    const c = draw("running", { inFlight: true });
    c.stop()!.click();
    await settle();
    expect(c.target.querySelector('[role="alert"]')?.textContent).toContain("Failed to fetch");
    expect(c.stopped()).toBe("");
    c.done();
  });

});

describe("the status bar", () => {
  // One row holds the state and every control, not a row per control.
  //
  // @decision(DL-059)
  it("puts Interrupt and Resume in one bar under one state", () => {
    const c = draw("steered", { inFlight: true });
    const bar = c.target.querySelector('[data-testid="composer-status"]')!;
    expect(bar.textContent).toContain("Paused for you");
    expect(bar.querySelector('[data-testid="composer-stop"]')).not.toBeNull();
    expect(bar.querySelector('[data-testid="composer-resume"]')).not.toBeNull();
    // Resume job's explanation stays closed until asked for, and
    // Interrupt has none.
    //
    // @decision(DL-221)
    expect(c.target.querySelector('[data-testid="composer-resume-note"]')).toBeNull();
    expect(c.resumeNote()).toContain("The job carries on");
    expect(c.resumeNote()).not.toContain("Interrupt");
    c.done();
  });

  // @decision(DL-221)
  it("has no (i) while only Interrupt is drawn", () => {
    const c = draw("running", { inFlight: true });
    expect(c.stop()).not.toBeNull();
    expect(c.target.querySelector('[data-testid="composer-controls-info"]')).toBeNull();
    c.done();
  });

  it("is not drawn on a running job between steps", () => {
    const c = draw("running", { inFlight: false });
    expect(c.target.querySelector('[data-testid="composer-status"]')).toBeNull();
    c.done();
  });

  // @decision(DL-265)
  it("opens the working subagents from the status line, and a choice opens its view", () => {
    const worker = (id: string, label: string, state: SubagentNode["state"] = "running"): SubagentNode => ({
      id,
      parent: "",
      depth: 0,
      label,
      agent: "general",
      state,
      calls: 0,
      at: 0,
      seq: 0,
    });
    const onview = vi.fn((ev: MouseEvent, _agent: string) => ev.preventDefault());
    const c = draw(undefined, {
      working: 2,
      workingSubagents: [worker("ses_a", "Review client"), worker("ses_g", "Read the tests", "starting")],
      onview,
    });
    const q = (id: string) => c.target.querySelector(`[data-testid="${id}"]`) as HTMLElement | null;
    const toggle = q("composer-subagents-toggle") as HTMLButtonElement | null;
    expect(toggle, "the status line is not a control").not.toBeNull();
    expect(toggle!.textContent).toContain("2 subagents working");
    expect(toggle!.getAttribute("aria-expanded")).toBe("false");
    expect(q("composer-subagents-list")).toBeNull();

    toggle!.click();
    flushSync();
    expect(toggle!.getAttribute("aria-expanded")).toBe("true");
    const list = q("composer-subagents-list")!;
    // The list grows the composer's own column under the status row,
    // rather than floating over the page in a box of its own.
    expect(list.className).not.toContain("absolute");
    expect(list.closest('[data-testid="composer-status"]')).not.toBeNull();
    expect(toggle!.compareDocumentPosition(list) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    const links = Array.from(c.target.querySelectorAll('[data-testid="composer-subagent-link"]')) as HTMLAnchorElement[];
    expect(links.map((a) => a.textContent?.replace(/\s+/g, " ").trim())).toEqual([
      "Review client Running",
      "Read the tests Delegating…",
    ]);
    expect(links.map((a) => a.getAttribute("href"))).toEqual([
      "/session/?id=ses_1&agent=ses_a",
      "/session/?id=ses_1&agent=ses_g",
    ]);

    const event = new MouseEvent("click", { bubbles: true, cancelable: true, button: 0 });
    links[0].dispatchEvent(event);
    flushSync();
    expect(onview).toHaveBeenCalledTimes(1);
    expect(onview.mock.calls[0][1]).toBe("ses_a");
    expect(event.defaultPrevented).toBe(true);
    expect(q("composer-subagents-list")).toBeNull();
    expect(toggle!.getAttribute("aria-expanded")).toBe("false");

    toggle!.click();
    flushSync();
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    flushSync();
    expect(q("composer-subagents-list")).toBeNull();

    toggle!.click();
    flushSync();
    document.body.dispatchEvent(new Event("pointerdown", { bubbles: true }));
    flushSync();
    expect(q("composer-subagents-list")).toBeNull();
    c.done();
  });

  // @decision(DL-265)
  it("leaves the status line plain when only the agent's own turn is in flight", () => {
    const c = draw(undefined, {
      inFlight: true,
      working: 1,
      workingSubagents: [{ id: "ses_a", parent: "", depth: 0, label: "Review client", agent: "general", state: "running", calls: 0, at: 0, seq: 0 }],
    });
    expect(c.target.querySelector('[data-testid="composer-subagents-toggle"]')).toBeNull();
    // Interrupt stands alone: that the agent works is said in the
    // conversation. @decision(DL-317)
    expect(c.target.querySelector('[data-testid="composer-status"]')?.textContent?.trim()).toBe("Interrupt");
    c.done();
  });
});

describe("resuming a job", () => {
  // @decision(DL-059) @decision(DL-054)
  it("offers Resume on a steered job and on no other running one", () => {
    const steered = draw("steered");
    expect(steered.resume()).not.toBeNull();
    steered.done();

    const running = draw("running");
    expect(running.resume()).toBeNull();
    running.done();

    const interactive = draw(undefined);
    expect(interactive.resume()).toBeNull();
    interactive.done();
  });

  // The state Resume matters most in, and the one a nested control
  // would have missed: the send is REFUSED on a blocked job, so a
  // Resume inside the form would be absent exactly here.
  //
  // @decision(DL-059) @decision(DL-054)
  it("offers Resume on a blocked job, where the box is refused", () => {
    const c = draw("blocked");
    expect(c.box()).toBeNull();
    expect(c.refusal()).toContain("parked on a question");
    expect(c.resume()).not.toBeNull();
    expect(c.resumeNote().toLowerCase()).toContain("answer it in the transcript");
    c.done();
  });

  // @decision(DL-059) @decision(DL-054)
  it("posts to the job's own endpoint", async () => {
    const c = draw("steered", { jobId: "job_9" });
    c.resume()!.click();
    await settle();
    expect(stub.urls()).toEqual(["/api/v1/jobs/job_9/resume"]);
    expect(c.changed).toHaveBeenCalled();
    c.done();
  });

  // Stays disabled until the page has read that the job moved, not
  // merely until the 204 lands.
  //
  // @decision(DL-059) @decision(DL-054)
  it("holds the button until the page has read that the job moved", async () => {
    let readTheRow!: () => void;
    const c = draw("steered", {
      onJobChanged: () => new Promise<void>((resolve) => (readTheRow = resolve)),
    });
    c.resume()!.click();
    await settle();
    expect(stub.urls()).toHaveLength(1);
    expect(c.resume()!.disabled, "re-enabled before the page knew").toBe(true);

    // A second press in that window is the one that would 409.
    c.resume()!.click();
    await settle();
    expect(stub.urls()).toHaveLength(1);

    readTheRow();
    await settle();
    expect(c.resume()!.disabled).toBe(false);
    c.done();
  });

  // @decision(DL-059)
  it("draws no Resume without a job to name", () => {
    const c = draw("steered", { jobId: null });
    expect(c.resume()).toBeNull();
    c.done();
  });

  // @decision(DL-059) @decision(DL-054)
  it("shows a refused resume and offers the button again", async () => {
    stub.refuseTheResume(409);
    const c = draw("steered");
    c.resume()!.click();
    await settle();
    expect(c.target.querySelector('[role="alert"]')?.textContent).toContain("cannot be resumed");
    expect(c.resume()!.disabled).toBe(false);
    c.done();
  });
});

// Below `md` the model and the choice of what follows are behind one chip.
// CSS decides what is drawn, and jsdom has none, so these assert the chip's
// words and the state it toggles.
//
// @decision(DL-106) @decision(DL-014) @decision(DL-059)
describe("the options a phone folds away", () => {
  it("names the model on the chip and opens the options on a press", () => {
    const c = draw("running", { model: "anthropic/claude-sonnet-4-5#high" });
    // @decision(DL-161)
    expect(c.chip().textContent).toContain("claude-sonnet-4-5 · high");
    expect(c.chip().textContent).not.toContain("anthropic/");
    expect(c.chip().getAttribute("aria-expanded")).toBe("false");
    expect(c.options().className).toContain("hidden");

    c.chip().click();
    flushSync();
    expect(c.chip().getAttribute("aria-expanded")).toBe("true");
    expect(c.options().className).not.toContain("hidden");
    expect(c.options().contains(c.after())).toBe(true);
    c.done();
  });

  // The panel shrinks away before it is hidden, and is out of reach from
  // the press on. Focus in it goes to the chip, so the toolbar stays.
  //
  // @decision(DL-278)
  it("closes the options out of reach, and gives their focus back to the chip", async () => {
    const c = draw("running", { model: "anthropic/claude-sonnet-4-5" });
    c.chip().click();
    flushSync();
    expect(c.options().inert).toBe(false);
    await vi.waitFor(() => expect(c.options().style.height).toBe("auto"));
    c.after()!.focus();
    c.chip().click();
    flushSync();
    expect(document.activeElement).toBe(c.chip());
    expect(c.options().inert).toBe(true);
    await vi.waitFor(() => expect(c.options().className).toContain("hidden"));
    expect(c.form().getAttribute("data-toolbar")).toBe("open");
    c.done();
  });

  // @decision(DL-161) @decision(DL-117)
  it("folds the reasoning choice away with the model, as one cell of the options", () => {
    const c = draw("running", {
      model: "anthropic/claude-sonnet-4-5",
      variants: { read: true, models: { "anthropic/claude-sonnet-4-5": ["low", "high"] } },
    });
    flushSync();
    const reasoning = c.target.querySelectorAll('[data-testid="composer-reasoning"]');
    expect(reasoning).toHaveLength(1);
    expect(c.options().contains(reasoning[0])).toBe(true);
    expect(reasoning[0].closest('[data-testid="model-switch"]')).toBeNull();
    expect(c.chip().textContent).not.toContain("·");
    c.done();
  });

  it("says on the chip that the next message hands the job over", () => {
    const c = draw("running", { model: "anthropic/claude-sonnet-4-5" });
    expect(c.chip().textContent).not.toContain("hand over");
    c.after()!.value = "handover";
    c.after()!.dispatchEvent(new Event("change", { bubbles: true }));
    flushSync();
    expect(c.chip().textContent).toContain("hand over");
    c.done();
  });

  it("falls back to a plain word when no model is known", () => {
    const c = draw("running");
    expect(c.chip().textContent).toContain("Options");
    c.done();
  });
});

// Below `md` the form is one container whose toolbar (the chip and Send)
// is folded away while the box is empty, unfocused and the options shut.
// jsdom has no layout, so this asserts the state the stylesheet reads,
// `data-toolbar`, and which controls are where.
//
// @decision(DL-117) @decision(DL-106) @decision(DL-059)
describe("the phone toolbar", () => {
  // Below `md`, so the toolbar can fold: stub the viewport narrow.
  // jsdom 31.2 answers matchMedia for real (at 1024px that is wide),
  // so narrow is no longer "matchMedia is absent".
  const real = window.matchMedia;
  beforeEach(() => {
    window.matchMedia = (() => ({
      matches: false,
      addEventListener: () => {},
      removeEventListener: () => {},
    })) as unknown as typeof window.matchMedia;
  });
  afterEach(() => {
    window.matchMedia = real;
  });

  function type(c: ReturnType<typeof draw>, words: string) {
    c.box()!.value = words;
    c.box()!.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
  }
  const state = (c: ReturnType<typeof draw>) => c.form().getAttribute("data-toolbar");

  it("is folded while the box is empty, unfocused and the options are shut", () => {
    const c = draw("running");
    expect(state(c)).toBe("folded");
    // The chip folds with the toolbar's left group. @decision(DL-208)
    expect(c.chip().parentElement!.classList.contains("hidden")).toBe(true);
    expect(c.button()!.disabled).toBe(true);
    c.done();
  });

  it("opens on focus and folds again when focus leaves the form", () => {
    const c = draw("running");
    c.box()!.focus();
    flushSync();
    expect(state(c)).toBe("open");
    expect(c.chip().parentElement!.classList.contains("hidden")).toBe(false);

    c.box()!.blur();
    flushSync();
    expect(state(c)).toBe("folded");
    c.done();
  });

  it("stays open while focus moves between the form's own controls", () => {
    const c = draw("running", { model: "anthropic/claude-sonnet-4-5" });
    c.box()!.focus();
    c.chip().focus();
    flushSync();
    expect(state(c)).toBe("open");
    c.done();
  });

  it("stays open for as long as there are words, and folds when they go", () => {
    const c = draw("running");
    type(c, "half a thought");
    expect(state(c)).toBe("open");
    expect(c.button()!.disabled).toBe(false);
    c.box()!.blur();
    flushSync();
    expect(state(c)).toBe("open");
    type(c, "");
    expect(state(c)).toBe("folded");
    expect(c.button()!.disabled).toBe(true);
    c.done();
  });

  it("never folds while the options are open", () => {
    const c = draw("running", { model: "anthropic/claude-sonnet-4-5" });
    c.box()!.focus();
    c.chip().click();
    flushSync();
    expect(c.chip().getAttribute("aria-expanded")).toBe("true");
    c.box()!.blur();
    flushSync();
    expect(state(c)).toBe("open");

    c.chip().click();
    flushSync();
    expect(c.chip().getAttribute("aria-expanded")).toBe("false");
    expect(state(c)).toBe("folded");
    c.done();
  });

  it("keeps the box focused on a press of the chip or Send", () => {
    const c = draw("running");
    for (const el of [c.chip(), c.button()!]) {
      const press = new MouseEvent("mousedown", { bubbles: true, cancelable: true });
      el.dispatchEvent(press);
      expect(press.defaultPrevented).toBe(true);
    }
    c.done();
  });

  it("draws each control once, with Send and the chip inside the form", () => {
    const c = draw("running", { model: "anthropic/claude-sonnet-4-5" });
    expect(c.target.querySelectorAll('[data-testid="composer-send"]')).toHaveLength(1);
    expect(c.target.querySelectorAll('[data-testid="composer-options-toggle"]')).toHaveLength(1);
    expect(c.target.querySelectorAll("#composer-options")).toHaveLength(1);
    expect(c.form().contains(c.chip())).toBe(true);
    expect(c.form().contains(c.button())).toBe(true);
    expect(c.form().contains(c.options())).toBe(true);
    c.done();
  });

  it("keeps Interrupt and Resume outside the form", () => {
    const running = draw("running", { inFlight: true });
    expect(running.stop()).not.toBeNull();
    expect(running.form().contains(running.stop())).toBe(false);
    running.done();

    const steered = draw("steered");
    expect(steered.resume()).not.toBeNull();
    expect(steered.form().contains(steered.resume())).toBe(false);
    steered.done();
  });
});

// Enter on a touch screen writes a new line and the button sends. The
// pointer is what decides, so the stub answers only the coarse query.
//
// @decision(DL-106) @decision(DL-059)
describe("Enter on a touch screen", () => {
  const real = window.matchMedia;
  const coarse = (on: boolean) => {
    window.matchMedia = ((q: string) => ({ matches: on && q.includes("pointer: coarse") })) as typeof window.matchMedia;
  };
  afterEach(() => {
    window.matchMedia = real;
  });

  function typed(c: ReturnType<typeof draw>, words: string) {
    c.box()!.value = words;
    c.box()!.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
  }

  it("leaves Enter to write a new line while the skill list is open", async () => {
    coarse(true);
    stub.offerSkills([{ id: "review", name: "review" }]);
    const c = draw(undefined, { sandbox: "sb-1" });
    c.box()!.value = "/re";
    c.box()!.setSelectionRange(3, 3);
    c.box()!.dispatchEvent(new Event("input", { bubbles: true }));
    await settle();
    expect(c.target.querySelectorAll('[data-testid="composer-skill"]')).toHaveLength(1);
    const enter = new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true });
    c.box()!.dispatchEvent(enter);
    await settle();
    expect(enter.defaultPrevented).toBe(false);
    expect(c.box()!.value).toBe("/re");
    expect(stub.bodies()).toHaveLength(0);
    c.done();
  });

  it("leaves Enter to write a new line, and sends from the button", async () => {
    coarse(true);
    const c = draw("running");
    typed(c, "first line");
    const enter = new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true });
    c.box()!.dispatchEvent(enter);
    await settle();
    expect(enter.defaultPrevented).toBe(false);
    expect(stub.bodies()).toHaveLength(0);
    expect(c.box()!.getAttribute("enterkeyhint")).toBe("enter");

    c.button()!.click();
    await settle();
    expect(stub.bodies()).toHaveLength(1);
    stub.answer();
    await settle();
    c.done();
  });

  it("still sends on Ctrl-Enter, for a tablet with a keyboard", async () => {
    coarse(true);
    const c = draw("running");
    typed(c, "from a keyboard");
    c.box()!.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", ctrlKey: true, bubbles: true, cancelable: true }));
    await settle();
    expect(stub.bodies()).toHaveLength(1);
    stub.answer();
    await settle();
    c.done();
  });

  it("says Enter sends only where Enter does", () => {
    coarse(false);
    const keyboard = draw("running");
    expect(keyboard.target.textContent).toContain("to send");
    expect(keyboard.box()!.getAttribute("enterkeyhint")).toBe("send");
    keyboard.done();

    coarse(true);
    const touch = draw("running");
    expect(touch.target.textContent).not.toContain("to send");
    touch.done();
  });
});

// A stopped session's box is the ordinary one: it resumes the session
// with what is written, on one press, and keeps nothing else.
//
// @decision(DL-165) @decision(DL-090)
describe("the box on a stopped session", () => {
  it("resumes the session with what is written, under its own placeholder", async () => {
    const onResumed = vi.fn();
    const c = draw(undefined, { resume: { mode: "transcript" }, onResumed, model: "anthropic/claude" });
    expect(c.box()!.placeholder).toBe("Resume session");
    expect(c.target.querySelector('[data-testid="composer-status"]')).toBeNull();
    expect(c.chip().parentElement!.className).toContain("hidden");
    c.box()!.focus();
    c.box()!.value = "carry on";
    c.box()!.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    c.form().dispatchEvent(new Event("submit", { cancelable: true }));
    flushSync();
    expect(c.box()!.value).toBe("");
    await settle();
    expect(stub.urls()).toEqual(["/api/v1/sessions/ses_1/resume"]);
    const body = stub.bodies()[0] as { message: { text: string; id: string } };
    expect(body.message.text).toBe("carry on");
    expect(body.message.id).toMatch(/^msg_/);
    // Echoes the resume message immediately under its client-minted id. @decision(DL-229)
    expect(c.track.open).toHaveBeenCalledTimes(1);
    expect(c.track.open.mock.calls[0][0]).toMatchObject({ id: body.message.id, text: "carry on" });
    expect(c.track.sent).toHaveBeenCalledWith(body.message.id, body.message.id);
    expect(onResumed).toHaveBeenCalledTimes(1);
    expect(document.activeElement).toBe(c.box());
    c.done();
  });

  it("gives the words back on a refusal", async () => {
    stub.sessionResumeAnswers("refused");
    const c = draw(undefined, { resume: { mode: "transcript" } });
    c.box()!.value = "carry on";
    c.box()!.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    c.form().dispatchEvent(new Event("submit", { cancelable: true }));
    await settle();
    expect(c.box()!.value).toBe("carry on");
    expect(c.button()!.disabled).toBe(false);
    expect(c.track.failed).toHaveBeenCalledTimes(1);
    c.done();
  });

  it("keeps Send off after an answer it cannot read, so it never resumes twice", async () => {
    stub.sessionResumeAnswers("unreadable");
    const c = draw(undefined, { resume: { mode: "transcript" } });
    c.box()!.value = "carry on";
    c.box()!.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    c.form().dispatchEvent(new Event("submit", { cancelable: true }));
    await settle();
    expect(c.target.textContent).toContain("Reload the page");
    c.box()!.value = "again";
    c.box()!.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    expect(c.button()!.disabled).toBe(true);
    c.form().dispatchEvent(new Event("submit", { cancelable: true }));
    await settle();
    expect(stub.urls()).toEqual(["/api/v1/sessions/ses_1/resume"]);
    c.done();
  });
});


/**
 * The skill autocomplete: a slash at the start reads the sandbox's list
 * once, the keyboard and a tap pick, and the send carries the skill
 * only while its token is written.
 *
 * @decision(DL-211) @decision(DL-210)
 */
describe("the skill autocomplete", () => {
  const typeIn = async (c: ReturnType<typeof draw>, value: string) => {
    const box = c.box()!;
    box.value = value;
    box.setSelectionRange(value.length, value.length);
    box.dispatchEvent(new Event("input", { bubbles: true }));
    await settle();
  };
  const key = async (c: ReturnType<typeof draw>, k: string) => {
    c.box()!.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true }));
    await settle();
  };
  const options = (c: ReturnType<typeof draw>) =>
    [...c.target.querySelectorAll('[data-testid="composer-skill"]')].map((o) => o.textContent?.trim() ?? "");

  it("reads the list on the first slash, once, and filters it as you type", async () => {
    stub.offerSkills([
      { id: "opencode", name: "OpenCode", description: "About OpenCode" },
      { id: "review", name: "review", description: "Review a diff" },
    ]);
    const c = draw(undefined, { sandbox: "sb-1" });
    await typeIn(c, "hello");
    expect(stub.skillReads()).toBe(0);
    await typeIn(c, "/");
    expect(stub.skillReads()).toBe(1);
    expect(options(c)).toHaveLength(2);
    await typeIn(c, "/rev");
    expect(options(c)).toHaveLength(1);
    expect(stub.skillReads()).toBe(1);
    expect(c.box()!.getAttribute("aria-expanded")).toBe("true");
    c.done();
  });

  it("picks with the keyboard and sends the skill with its mention", async () => {
    stub.offerSkills([{ id: "review", name: "review" }, { id: "report", name: "Report" }]);
    const c = draw(undefined, { sandbox: "sb-1" });
    await typeIn(c, "/re");
    await key(c, "ArrowDown");
    await key(c, "ArrowUp");
    await key(c, "Enter");
    expect(c.box()!.value).toBe("/review ");
    await typeIn(c, "/review the diff");
    c.form().dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await settle();
    const sent = stub.bodies().at(-1)!;
    expect(sent.text).toBe("/review the diff");
    expect(sent.skills).toEqual([{ id: "review", start: 0, end: 7 }]);
    expect(c.track.open).toHaveBeenCalledWith(expect.objectContaining({ skills: [{ id: "review", name: "review" }] }));
    c.done();
  });

  /** @decision(DL-264) */
  it("names each skill's repository when they come from several, and writes the prefixed id", async () => {
    const repos = (c: ReturnType<typeof draw>) =>
      [...c.target.querySelectorAll('[data-testid="composer-skill-repo"]')].map((o) => o.textContent?.trim());
    stub.offerSkills([
      { id: "opencode", name: "OpenCode" },
      { id: "lookup", name: "lookup", repo: "dld-kit" },
      { id: "spov:lookup", name: "spov:lookup", repo: "spov" },
    ]);
    const c = draw(undefined, { sandbox: "sb-1" });
    await typeIn(c, "/look");
    expect(options(c).map((o) => o.replace(/\s+/g, " "))).toEqual(["lookup dld-kit", "lookup spov"]);
    expect(repos(c)).toEqual(["dld-kit", "spov"]);
    await key(c, "ArrowDown");
    await key(c, "Enter");
    expect(c.box()!.value).toBe("/spov:lookup ");
    c.done();

    stub.offerSkills([{ id: "lookup", name: "lookup", repo: "spov" }, { id: "opencode", name: "OpenCode" }]);
    const one = draw(undefined, { sandbox: "sb-2" });
    await typeIn(one, "/");
    expect(repos(one)).toEqual([]);
    one.done();
  });

  it("sends no skill once its token is edited away, and closes on Escape", async () => {
    stub.offerSkills([{ id: "review", name: "review" }]);
    const c = draw(undefined, { sandbox: "sb-1" });
    await typeIn(c, "/re");
    await key(c, "Tab");
    expect(c.box()!.value).toBe("/review ");
    await key(c, "Escape");
    await typeIn(c, "/reviews it");
    c.form().dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await settle();
    expect(stub.bodies().at(-1)!.skills).toBeUndefined();
    await typeIn(c, "/");
    await key(c, "Escape");
    expect(c.target.querySelector('[data-testid="composer-skills"]')).toBeNull();
    c.done();
  });

  it("picks on a tap without taking the box's focus", async () => {
    stub.offerSkills([{ id: "review", name: "review" }]);
    const c = draw(undefined, { sandbox: "sb-1" });
    await typeIn(c, "/");
    const option = c.target.querySelector('[data-testid="composer-skill"]') as HTMLElement;
    const down = new MouseEvent("mousedown", { bubbles: true, cancelable: true });
    option.dispatchEvent(down);
    expect(down.defaultPrevented).toBe(true);
    option.click();
    await settle();
    expect(c.box()!.value).toBe("/review ");
    c.done();
  });

  it("says why there is nothing to pick, and reads an empty list again on the next slash", async () => {
    const c = draw(undefined, { sandbox: "sb-1" });
    await typeIn(c, "/");
    expect(c.target.querySelector('[data-testid="composer-skills-note"]')?.textContent).toContain("once the conversation has started");
    await typeIn(c, "");
    await typeIn(c, "/");
    expect(stub.skillReads()).toBe(2);
    c.done();
  });

  it("says a failed read and reads again on the next slash", async () => {
    stub.failSkills(true);
    const c = draw(undefined, { sandbox: "sb-1" });
    await typeIn(c, "/");
    expect(c.target.querySelector('[data-testid="composer-skills-note"]')?.textContent).toContain("could not be read");
    stub.failSkills(false);
    stub.offerSkills([{ id: "review", name: "review" }]);
    await typeIn(c, "");
    await typeIn(c, "/");
    expect(stub.skillReads()).toBe(2);
    expect(options(c)).toHaveLength(1);
    c.done();
  });

  it("leaves Enter to an input method that is composing", async () => {
    stub.offerSkills([{ id: "review", name: "review" }]);
    const c = draw(undefined, { sandbox: "sb-1" });
    await typeIn(c, "/re");
    const enter = new KeyboardEvent("keydown", { key: "Enter", isComposing: true, bubbles: true, cancelable: true });
    c.box()!.dispatchEvent(enter);
    await settle();
    expect(enter.defaultPrevented).toBe(false);
    expect(c.box()!.value).toBe("/re");
    c.done();
  });

  it("keeps a skill picked while the previous message is in flight", async () => {
    stub.offerSkills([{ id: "review", name: "review" }]);
    const c = draw(undefined, { sandbox: "sb-1" });
    await typeIn(c, "first");
    c.form().dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await settle();
    await typeIn(c, "/re");
    await key(c, "Enter");
    expect(c.box()!.value).toBe("/review ");
    stub.answer();
    await settle();
    await typeIn(c, "/review it");
    c.form().dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await settle();
    expect(stub.bodies().at(-1)!.skills).toEqual([{ id: "review", start: 0, end: 7 }]);
    c.done();
  });

  it("opens again after a send that left the list dismissed", async () => {
    stub.offerSkills([{ id: "review", name: "review" }]);
    const c = draw(undefined, { sandbox: "sb-1" });
    await typeIn(c, "/nothing");
    await key(c, "Escape");
    c.form().dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await settle();
    stub.answer();
    await settle();
    await typeIn(c, "/");
    expect(options(c)).toHaveLength(1);
    c.done();
  });

  it("offers nothing without a running sandbox", async () => {
    stub.offerSkills([{ id: "review", name: "review" }]);
    const c = draw(undefined, {});
    await typeIn(c, "/");
    expect(stub.skillReads()).toBe(0);
    expect(c.target.querySelector('[data-testid="composer-skills"]')).toBeNull();
    c.done();
  });
});


/**
 * Attaching images: the "+" and its menu, the picker, paste, what a send
 * carries and gives back, and where attaching is not offered.
 *
 * @decision(DL-207) @decision(DL-206) @decision(DL-204)
 */
describe("attaching images", () => {
  const png = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3]);
  const file = (name: string, bytes: Uint8Array) => {
    const f = new File([bytes as Uint8Array<ArrayBuffer>], name);
    // jsdom's File may lack arrayBuffer; the composer reads it this way.
    if (!("arrayBuffer" in f)) Object.defineProperty(f, "arrayBuffer", { value: async () => bytes.buffer });
    return f;
  };
  // FileReader answers on a later task than a microtask.
  const read = async () => {
    for (let i = 0; i < 5; i++) {
      await new Promise((r) => setTimeout(r, 5));
      await settle();
    }
  };
  const pick = async (c: ReturnType<typeof draw>, files: File[]) => {
    const input = c.target.querySelector('[data-testid="composer-picker"]') as HTMLInputElement;
    Object.defineProperty(input, "files", { value: files, configurable: true });
    input.dispatchEvent(new Event("change", { bubbles: true }));
    await read();
  };
  const q = (c: ReturnType<typeof draw>, id: string) => c.target.querySelector(`[data-testid="${id}"]`) as HTMLElement | null;

  it("opens a menu from the plus, which keeps the box's focus and closes on Escape", async () => {
    const sent = new SentImages();
    const c = draw(undefined, { sandbox: "sb-1", sent });
    // The toolbar, and the plus, are open while the box has focus.
    c.box()!.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
    flushSync();
    const plus = q(c, "composer-attach")!;
    const down = new MouseEvent("mousedown", { bubbles: true, cancelable: true });
    plus.dispatchEvent(down);
    expect(down.defaultPrevented).toBe(true);
    plus.click();
    flushSync();
    expect(q(c, "composer-attach-menu")!.inert).toBe(false);
    expect(plus.getAttribute("aria-expanded")).toBe("true");
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    flushSync();
    // Shut, the menu is still in the surface but out of reach.
    expect(q(c, "composer-attach-menu")!.inert).toBe(true);
    expect(plus.getAttribute("aria-expanded")).toBe("false");
    c.done();
  });

  it("sends a picked image with the message, keeps it for the page, and clears the box", async () => {
    const sent = new SentImages();
    const c = draw(undefined, { sandbox: "sb-1", sent });
    await pick(c, [file("shot.png", png)]);
    expect(c.target.querySelectorAll('[data-testid="composer-image"]')).toHaveLength(1);
    expect(c.form().getAttribute("data-toolbar")).toBe("open");
    // Images alone are a message.
    expect(c.button()!.disabled).toBe(false);
    c.form().dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await settle();
    const body = stub.bodies().at(-1)!;
    expect(body.images).toEqual([{ name: "shot.png", data: "iVBORw0KGgoBAgM=" }]);
    expect(c.target.querySelectorAll('[data-testid="composer-image"]')).toHaveLength(0);
    expect(sent.get(body.id as string)).toEqual([{ name: "shot.png", url: "data:image/png;base64,iVBORw0KGgoBAgM=" }]);
    expect(c.track.open).toHaveBeenCalledWith(expect.objectContaining({ images: 1 }));
    stub.answer();
    await settle();
    c.done();
  });

  it("says which files it did not attach, and gives a refused send's images back", async () => {
    const sent = new SentImages();
    const c = draw(undefined, { sandbox: "sb-1", sent });
    await pick(c, [file("diagram.bmp", new Uint8Array([0x42, 0x4d, 1])), file("shot.png", png)]);
    expect(q(c, "composer-attach-note")?.textContent).toContain("diagram.bmp is not PNG, JPEG, GIF or WebP");
    c.form().dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await settle();
    stub.fail();
    await settle();
    expect(c.target.querySelectorAll('[data-testid="composer-image"]')).toHaveLength(1);
    c.done();
  });

  it("attaches a pasted image instead of pasting it, and leaves a text paste alone", async () => {
    const sent = new SentImages();
    const c = draw(undefined, { sandbox: "sb-1", sent });
    const paste = (files: File[], types: string[] = files.length ? ["Files"] : ["text/plain"]) => {
      const ev = new Event("paste", { bubbles: true, cancelable: true });
      Object.defineProperty(ev, "clipboardData", { value: { files, types } });
      c.box()!.dispatchEvent(ev);
      return ev;
    };
    expect(paste([]).defaultPrevented).toBe(false);
    // Copied cells come with a picture of themselves: the text wins.
    expect(paste([file("cells.png", png)], ["text/plain", "Files"]).defaultPrevented).toBe(false);
    expect(paste([file("clip.png", png)]).defaultPrevented).toBe(true);
    await read();
    expect(c.target.querySelectorAll('[data-testid="composer-image"]')).toHaveLength(1);
    c.done();
  });

  it("says quietly when the session's model may not read images", async () => {
    const sent = new SentImages();
    const c = draw(undefined, { sandbox: "sb-1", sent, model: "p/text" });
    await pick(c, [file("shot.png", png)]);
    await read();
    expect(q(c, "composer-image-warning")?.textContent).toContain("This model may not read images");
    c.done();
    const v = draw(undefined, { sandbox: "sb-1", sent, model: "p/vision" });
    await pick(v, [file("shot.png", png)]);
    await read();
    expect(q(v, "composer-image-warning")).toBeNull();
    v.done();
  });

  it("opens an attached draft image whole on click, and closes on Escape and Back", async () => {
    const sent = new SentImages();
    const c = draw(undefined, { sandbox: "sb-1", sent });
    await pick(c, [file("shot.png", png)]);
    const openBtn = q(c, "composer-image-open") as HTMLButtonElement;
    expect(openBtn).not.toBeNull();
    openBtn.click();
    flushSync();
    const dialog = document.querySelector('[data-testid="attachment-dialog"]') as HTMLElement | null;
    expect(dialog).not.toBeNull();
    expect(dialog!.textContent).toContain("shot.png");
    expect(dialog!.querySelector("img")?.getAttribute("src")).toBe("data:image/png;base64,iVBORw0KGgoBAgM=");
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    window.dispatchEvent(new PopStateEvent("popstate"));
    flushSync();
    expect(document.querySelector('[data-testid="attachment-dialog"]')).toBeNull();
    q(c, "composer-image-remove")!.click();
    flushSync();
    expect(c.target.querySelectorAll('[data-testid="composer-image"]')).toHaveLength(0);
    c.done();
  });

  it("offers no attaching on a box that would resume, or without a running sandbox", () => {
    const sent = new SentImages();
    const r = draw(undefined, { resume: { mode: "transcript" }, sandbox: "sb-1", sent });
    expect(q(r, "composer-attach")).toBeNull();
    r.done();
    const n = draw(undefined, { sent });
    expect(q(n, "composer-attach")).toBeNull();
    n.done();
  });
});

/**
 * One container at every width: the toolbar is always open from `md`,
 * the options open inside it, and Send is named for a screen reader.
 *
 * @decision(DL-208)
 */
describe("the composer at every width", () => {
  const real = window.matchMedia;
  afterEach(() => {
    window.matchMedia = real;
  });

  it("keeps the toolbar open from md, with the options inside the container", () => {
    window.matchMedia = ((q: string) => ({
      matches: q.includes("min-width: 48rem"),
      addEventListener: () => {},
      removeEventListener: () => {},
    })) as unknown as typeof window.matchMedia;
    const c = draw("running", { model: "anthropic/claude" });
    flushSync();
    expect(c.form().getAttribute("data-toolbar")).toBe("open");
    c.chip().click();
    flushSync();
    expect(c.form().contains(c.options())).toBe(true);
    expect(c.options().querySelector('[data-testid="composer-after"]')).not.toBeNull();
    expect(c.button()!.textContent).toContain("Send");
    c.done();
  });
});

/** @decision(DL-261) @decision(DL-262) */
describe("/compact", () => {
  const typeIn = async (c: ReturnType<typeof draw>, value: string) => {
    const box = c.box()!;
    box.value = value;
    box.setSelectionRange(value.length, value.length);
    box.dispatchEvent(new Event("input", { bubbles: true }));
    await settle();
  };
  const key = async (c: ReturnType<typeof draw>, k: string) => {
    c.box()!.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true }));
    await settle();
  };
  const commands = (c: ReturnType<typeof draw>) =>
    [...c.target.querySelectorAll('[data-testid="composer-command"]')].map((o) => o.textContent?.replace(/\s+/g, " ").trim());
  const submit = async (c: ReturnType<typeof draw>) => {
    c.form().dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await settle();
  };

  it("is offered first, even while the skills cannot be read", async () => {
    stub.failSkills(true);
    stub.offerSkills([{ id: "compactor", name: "compactor" }]);
    const c = draw(undefined, { sandbox: "sb-1" });
    await typeIn(c, "/comp");
    expect(commands(c)).toEqual(["/compact Summarize older conversation to free context"]);
    expect(c.target.querySelector('[data-testid="composer-skills-note"]')?.textContent).toBe("Skills could not be read");
    c.done();
  });

  it("fills the box on a pick, then Enter compacts with no bubble", async () => {
    const c = draw(undefined, { sandbox: "sb-1" });
    await typeIn(c, "/comp");
    await key(c, "Enter");
    expect(c.box()!.value).toBe("/compact");
    expect(c.target.querySelector('[data-testid="composer-skills"]')).toBeNull();
    await key(c, "Enter");
    expect(stub.urls().at(-1)).toBe("/api/v1/sessions/ses_1/compact");
    const body = stub.bodies().at(-1)!;
    expect(body.delivery).toBe("steer");
    expect(String(body.id)).toMatch(/^msg_/);
    expect(c.box()!.value).toBe("");
    expect(c.track.open).not.toHaveBeenCalled();
    c.done();
  });

  it("refuses words after it and images with it, and says why", async () => {
    const c = draw(undefined, { sandbox: "sb-1" });
    await typeIn(c, "/compact now please");
    expect(c.target.querySelector('[data-testid="composer-command-problem"]')?.textContent).toBe("/compact takes no arguments");
    await submit(c);
    expect(stub.urls()).toEqual([]);
    await typeIn(c, "/compaction is a word");
    expect(c.target.querySelector('[data-testid="composer-command-problem"]')).toBeNull();
    c.done();
  });

  it("gives the words back on a refusal and keeps the id after a dropped answer", async () => {
    stub.refuseCompaction();
    const c = draw(undefined, { sandbox: "sb-1" });
    await typeIn(c, "/compact");
    await submit(c);
    expect(c.box()!.value).toBe("/compact");
    expect(c.target.textContent).toContain("the session has no conversation recorded yet");
    expect(c.target.querySelector('[data-testid="composer-skills"]')).toBeNull();

    stub.reset();
    stub.breakTheNetwork();
    await submit(c);
    const first = stub.bodies().at(-1)!.id;
    stub.mendTheNetwork();
    await submit(c);
    expect(stub.bodies().at(-1)!.id).toBe(first);
    c.done();
  });

  it("is neither offered nor queued as a message while the sandbox is starting", async () => {
    const c = draw(undefined, { starting: true });
    await typeIn(c, "/compact");
    expect(commands(c)).toEqual([]);
    expect(c.target.querySelector('[data-testid="composer-command-problem"]')?.textContent).toBe("Compact once the session is running");
    await submit(c);
    expect(stub.urls()).toEqual([]);
    c.done();
  });

  it("leaves a list closed with Escape closed while the token is edited, and reopens one a pick closed", async () => {
    stub.offerSkills([{ id: "review", name: "review" }]);
    const c = draw(undefined, { sandbox: "sb-1" });
    await typeIn(c, "/re");
    await key(c, "Escape");
    await typeIn(c, "/rev");
    expect(c.target.querySelector('[data-testid="composer-skills"]')).toBeNull();
    await typeIn(c, "");
    await typeIn(c, "/comp");
    await key(c, "Enter");
    expect(c.target.querySelector('[data-testid="composer-skills"]')).toBeNull();
    await typeIn(c, "/compac");
    expect(commands(c)).toHaveLength(1);
    c.done();
  });

  it("still sends a message while the context is being compacted", async () => {
    const c = draw(undefined, { sandbox: "sb-1", inFlight: true, compacting: true });
    await typeIn(c, "and then check the tests");
    await submit(c);
    expect(stub.urls().at(-1)).toBe("/api/v1/sessions/ses_1/messages");
    expect(stub.bodies().at(-1)!.delivery).toBe("steer");
    c.done();
  });

  it("says when the context is being compacted", async () => {
    const c = draw(undefined, { sandbox: "sb-1", inFlight: true, compacting: true });
    expect(c.target.querySelector('[data-testid="composer-status"]')?.textContent).toContain("Compacting context");
    c.done();
  });
});
