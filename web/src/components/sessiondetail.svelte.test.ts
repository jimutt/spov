import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";

/**
 * The session page, mounted, for the composer's wiring alone: that it
 * is rendered, that an echo reaches the transcript, and that the echo
 * withdraws when the session says the words back.
 *
 * @decision(DL-059)
 */

// jsdom implements no layout and no scrolling, so `Element.scrollTo` is
// simply absent. The tail latch calls it whenever the transcript grows
// — which is exactly what an arriving echo does — and the call sits
// inside a requestAnimationFrame callback, where nothing catches the
// TypeError: vitest reports every test passing, prints an unhandled
// error and exits 1, which reads as a flake rather than as a missing
// stub.
if (!Element.prototype.scrollTo) {
  Element.prototype.scrollTo = () => {};
}

const SESSION = {
  id: "ses_1",
  name: "live",
  org_id: "o",
  owner_id: "u",
  state: "running",
  created_at: "2026-09-16T10:00:00Z",
  updated_at: "2026-09-16T10:00:00Z",
  repos: [],
};

const stub = vi.hoisted(() => {
  const encoder = new TextEncoder();
  let log!: ReadableStreamDefaultController<Uint8Array>;
  const bodies: Record<string, unknown>[] = [];
  let answer: Record<string, unknown> = {
    id: "msg_1",
    conversation: "ses_1",
    delivery: "steer",
  };
  let status = 202;
  let state = "running";
  let jobs: Record<string, unknown>[] = [];
  let jobsAnswer = true;
  let credentials: Record<string, unknown>[] | undefined;
  let resume: Record<string, unknown> | undefined;
  let session: Record<string, unknown> = {};
  let logOpens = 0;
  let logFrom: string | null = null;
  let conversations: unknown[] = [];
  let warnings: string[] = [];

  const json = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), {
      status,
      headers: { "content-type": "application/json" },
    });

  const posted: string[] = [];
  const files: string[] = [];
  let holdFiles = false;
  // @decision(DL-236)
  let filesGone = false;
  const held: (() => void)[] = [];
  const deleted: string[] = [];
  let jobReads = 0;
  let messageReads = 0;
  let sessionReads = 0;
  let deleteAnswer: { status: number; problem?: Record<string, unknown> } = { status: 204 };
  // @decision(DL-161)
  let variants: unknown = { read: false, models: {} };
  let variantReads = 0;
  const fetched = vi.fn(async (input: RequestInfo | URL) => {
    const req = input instanceof Request ? input : new Request(String(input));
    const url = new URL(req.url);
    if (req.method === "DELETE") {
      deleted.push(url.pathname);
      if (deleteAnswer.status !== 204) return json(deleteAnswer.problem ?? {}, deleteAnswer.status);
      // The act took: the next read finds it done.
      if (url.pathname.startsWith("/api/v1/jobs/")) jobs = jobs.map((j) => ({ ...j, state: "cancelled" }));
      else state = "stopped";
      return new Response(null, { status: 204 });
    }
    if (req.method === "POST") {
      posted.push(url.pathname);
      // A resume has no body at all, and JSON.parse("") throws — which
      // would surface as the page's own failure rather than as the
      // stub's.
      const raw = await req.text();
      bodies.push((raw ? JSON.parse(raw) : {}) as Record<string, unknown>);
      // A session's resume answers with the session, now starting.
      if (url.pathname.startsWith("/api/v1/sessions/") && url.pathname.endsWith("/resume")) {
        state = "starting";
        resume = undefined;
        return json({ ...SESSION, state }, 202);
      }
      if (url.pathname.endsWith("/resume")) return new Response(null, { status: 204 });
      if (url.pathname.endsWith("/interrupt")) {
        return json({ interrupted: true, conversation: "ses_1" }, 200);
      }
      return json(answer, status);
    }
    if (url.pathname.endsWith("/log")) {
      logOpens++;
      logFrom = url.searchParams.get("after");
      // Never closes, so the page stays live for the whole test and the
      // test decides what it is told.
      return new Response(
        new ReadableStream<Uint8Array>({
          start(c) {
            log = c;
          },
        }),
        { status: 200, headers: { "content-type": "text/event-stream" } },
      );
    }
    if (url.pathname.endsWith("/messages")) {
      messageReads++;
      return json({ conversations, warnings });
    }
    if (url.pathname === "/api/v1/jobs/j1/file") {
      const path = url.searchParams.get("path") ?? "";
      files.push(path);
      // The files expire under the page: the endpoint answers 410 and the
      // next job read carries the stamp. @decision(DL-236)
      if (filesGone) {
        jobs = jobs.map((j) => ({ ...j, files_expired_at: "2026-12-03T10:00:00Z" }));
        return json({ status: 410, title: "Gone", detail: "this job's files expired" }, 410);
      }
      const answer = () =>
        new Response(path === "findings.md" ? "# Findings\n\nAll ![chart](images/c.png) here." : `# Body of ${path}`, {
          status: 200,
          headers: { "content-type": "text/markdown; charset=utf-8" },
        });
      if (holdFiles) return new Promise<Response>((resolve) => held.push(() => resolve(answer())));
      return answer();
    }
    if (url.pathname === "/api/v1/jobs") {
      jobReads++;
      // Never answers, so "the page does not know yet" is a state an
      // assertion can hold.
      if (!jobsAnswer) return new Promise<Response>(() => {});
      return json({ jobs });
    }
    // @decision(DL-161)
    if (url.pathname.endsWith("/model-variants")) {
      variantReads++;
      return json(variants);
    }
    if (url.pathname.startsWith("/api/v1/sessions/")) {
      sessionReads++;
      return json({ ...SESSION, ...session, state, credentials, resume });
    }
    return new Response(null, { status: 404 });
  });
  globalThis.fetch = fetched as unknown as typeof globalThis.fetch;

  return {
    bodies: () => bodies,
    files: () => files,
    holdFiles: (on: boolean) => (holdFiles = on),
    goneFiles: (on: boolean) => (filesGone = on),
    // Newest first, so a stale answer arrives last.
    release: () => held.splice(0).reverse().forEach((r) => r()),
    posted: () => posted,
    deleted: () => deleted,
    jobReads: () => jobReads,
    messageReads: () => messageReads,
    sessionReads: () => sessionReads,
    variantReads: () => variantReads,
    withVariants: (v: unknown) => (variants = v),
    refuseDelete: (status: number, problem: Record<string, unknown>) =>
      (deleteAnswer = { status, problem }),
    setSession: (fields: Record<string, unknown>) => (session = fields),
    reset: () => {
      bodies.splice(0, bodies.length);
      posted.splice(0, posted.length);
      files.splice(0, files.length);
      holdFiles = false;
      filesGone = false;
      held.splice(0);
      deleted.splice(0, deleted.length);
      deleteAnswer = { status: 204 };
      jobReads = 0;
      messageReads = 0;
      sessionReads = 0;
      variants = { read: false, models: {} };
      variantReads = 0;
      credentials = undefined;
      resume = undefined;
      session = {};
      logOpens = 0;
      conversations = [];
      warnings = [];
    },
    withResume: (r: Record<string, unknown>) => (resume = r),
    logOpens: () => logOpens,
    logFrom: () => logFrom,
    requests: () => fetched.mock.calls.length,
    withConversations: (c: unknown[]) => (conversations = c),
    withWarnings: (w: string[]) => (warnings = w),
    setAnswer: (a: Record<string, unknown>) => (answer = a),
    refuse: (s: number, problem: Record<string, unknown>) => {
      status = s;
      answer = problem;
    },
    accept: () => {
      status = 202;
      answer = { id: "msg_1", conversation: "ses_1", delivery: "steer" };
      state = "running";
      jobs = [];
      jobsAnswer = true;
    },
    holdJobs: () => (jobsAnswer = false),
    withCredentials: (c: Record<string, unknown>[]) => (credentials = c),
    sessionState: (s: string) => (state = s),
    withJob: (jobState: string, extra: Record<string, unknown> = {}) =>
      (jobs = [
        {
          id: "j1",
          session_id: "ses_1",
          owner_id: "u",
          kind: "report",
          goal: "g",
          state: jobState,
          attempt: 1,
          created_at: "2026-09-16T10:00:00Z",
          updated_at: "2026-09-16T10:00:00Z",
          ...extra,
        },
      ]),
    /** Push one log frame, as the server's SSE encoder writes it. */
    say: (data: unknown) =>
      log.enqueue(encoder.encode(`event: log\ndata: ${JSON.stringify(data)}\n\n`)),
    /**
     * The server saying this session will produce nothing more, which
     * is `reason: "stopped"` and not the five-minute `lifetime` close.
     */
    endTheStream: () => {
      log.enqueue(
        encoder.encode(
          `event: end\ndata: ${JSON.stringify({ reason: "stopped", at: "2026-09-16T10:02:00Z" })}\n\n`,
        ),
      );
      log.close();
    },
  };
});

import SessionDetail from "./SessionDetail.svelte";
import { Glance, LeftKey, leave } from "../lib/leftoff";
import { WaitingNoteDelay, WorkingDelay } from "../lib/steer";
import { FirstFor, clearKept, dropFirst, keepList, keepMe, keepSession, keptFirst, keptSession, lastOpened, nameFirst, stashFirst } from "../lib/kept";
import { Child, foregroundConversations, foregroundLog, subagentConversations, subagentLog } from "../lib/subagent.fixture";
import { callFrames, childEnd, childStart } from "../lib/subagent.frames";
import { injectedConversations, injectedLog } from "../lib/injected.fixture";

beforeEach(() => {
  stub.reset();
  stub.accept();
  sessionStorage.clear();
});

async function settle() {
  for (let i = 0; i < 60; i++) await Promise.resolve();
  await new Promise((r) => setTimeout(r, 0));
  for (let i = 0; i < 20; i++) await Promise.resolve();
  flushSync();
}

// A page that has just opened is put at its end, not scrolled there; the
// reader's first touch ends that. @decision(DL-302)
async function landed() {
  window.dispatchEvent(new Event("pointerdown"));
  await settle();
}

async function open(query = "") {
  history.replaceState({}, "", `/session/?id=ses_1${query}`);
  const target = document.createElement("div");
  document.body.append(target);
  const app = mount(SessionDetail, { target });
  await settle();
  return {
    target,
    box: () => target.querySelector("#composer-text") as HTMLTextAreaElement | null,
    queue: () => target.querySelector('[data-testid="composer-queue"]'),
    refusal: () => target.querySelector('[data-testid="composer-refusal"]')?.textContent ?? "",
    send: () => target.querySelector('[data-testid="composer-send"]') as HTMLButtonElement,
    stop: () => target.querySelector('[data-testid="composer-stop"]') as HTMLButtonElement | null,
    resume: () =>
      target.querySelector('[data-testid="composer-resume"]') as HTMLButtonElement | null,
    notes: () =>
      Array.from(target.querySelectorAll('[data-testid="echo-note"]')).map((n) => n.textContent),
    said: () => target.textContent ?? "",
    control: (id: string) =>
      target.querySelector(`[data-testid="${id}"]`) as HTMLButtonElement | null,
    done: () => {
      unmount(app);
      target.remove();
    },
  };
}

describe("the composer on the session page", () => {
  // @decision(DL-059)
  it("draws what was sent and stops drawing it when the session says it back", async () => {
    const page = await open();
    const box = page.box();
    expect(box, "the composer is not on the session page").not.toBeNull();

    box!.value = "try the other branch";
    box!.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    page.send().click();
    await settle();

    // The message went out, under the id this browser minted.
    expect(stub.bodies()).toHaveLength(1);
    const id = String(stub.bodies()[0].id);
    expect(id).toMatch(/^msg_/);

    // In the transcript, marked as not yet recorded.
    expect(page.said()).toContain("try the other branch");
    expect(page.notes()).toHaveLength(1);
    expect(page.notes()[0]).toContain("transcript");

    // The recorder catches up on the same id, and the echo goes.
    stub.say({
      name: "session.inbox.enqueued",
      source: "opencode",
      role: "user",
      message: id,
      text: "try the other branch",
      at: "2026-09-16T10:01:00Z",
      pos: 1,
    });
    await settle();
    expect(page.notes()).toEqual([]);
    expect(page.said().split("try the other branch")).toHaveLength(2);
    page.done();
  });

  // @decision(DL-059) @decision(DL-019)
  it("reconciles on the id the server reported", async () => {
    stub.setAnswer({ id: "msg_theirs", conversation: "ses_1", delivery: "steer" });
    const page = await open();
    page.box()!.value = "hello";
    page.box()!.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    page.send().click();
    await settle();
    expect(page.notes()).toHaveLength(1);

    stub.say({
      name: "session.inbox.enqueued",
      source: "opencode",
      role: "user",
      message: "msg_theirs",
      text: "hello",
      at: "2026-09-16T10:01:00Z",
      pos: 1,
    });
    await settle();
    expect(page.notes()).toEqual([]);
    page.done();
  });

  // @decision(DL-059)
  it("withdraws the echo and gives the words back when the send is refused", async () => {
    stub.refuse(409, { title: "the job is blocked, so it cannot take a message" });
    const page = await open();
    page.box()!.value = "are you stuck?";
    page.box()!.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    page.send().click();
    await settle();

    expect(stub.bodies()).toHaveLength(1);
    expect(page.notes()).toEqual([]);
    expect(page.said()).toContain("the job is blocked");
    expect(page.box()!.value).toBe("are you stuck?");
    page.done();
  });

  // @decision(DL-154)
  it("asks what to work on in place of the not-recorded warning while the session is live", async () => {
    stub.withWarnings(["nothing has been recorded for this session"]);
    const page = await open();
    const ask = page.control("opening-ask")!;
    expect(ask.textContent).toContain("What do you want to work on?");
    expect(ask.textContent).not.toContain("Write it below");
    expect(ask.querySelectorAll("p")).toHaveLength(1);
    expect(page.said()).not.toContain("nothing has been recorded");
    page.done();
  });

  // @decision(DL-154) @decision(DL-229)
  it("says the sandbox is starting and shows the composer for an interactive session", async () => {
    stub.sessionState("starting");
    stub.withWarnings(["nothing has been recorded for this session"]);
    const page = await open();
    expect(page.control("opening-ask")?.textContent).toContain("Starting the sandbox");
    expect(page.said()).not.toContain("nothing has been recorded");
    expect(page.box()).not.toBeNull();
    // Sandbox-only chrome stays hidden until running.
    expect(page.control("composer-attach")).toBeNull();
    expect(page.control("composer-options-toggle")?.parentElement?.className).toContain("hidden");
    page.done();
  });

  // @decision(DL-229)
  it("withholds the composer while a job's sandbox is starting", async () => {
    stub.sessionState("starting");
    stub.setSession({ job: { id: "j1", kind: "report", state: "provisioning" } });
    const page = await open();
    expect(page.control("opening-ask")?.textContent).toContain("Starting the job's sandbox");
    expect(page.box()).toBeNull();
    page.done();
  });

  // @decision(DL-229)
  it("queues one message while starting, lets Cancel restore it, and dispatches once running", async () => {
    stub.sessionState("starting");
    const page = await open();
    const box = page.box()!;
    box.value = "first prompt";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    page.control("composer")!.dispatchEvent(new Event("submit", { cancelable: true }));
    await settle();

    // Queued echo shown with Waiting for sandbox + Cancel; no POST yet; still "Starting the sandbox".
    expect(stub.bodies()).toEqual([]);
    expect(box.value).toBe("");
    expect(page.control("message-starting-wait")?.textContent).toContain("Waiting for sandbox");
    expect(page.control("opening-ask")?.textContent).toContain("Starting the sandbox");
    expect(page.send().disabled).toBe(true);

    // Cancel pulls the text back into the box.
    (page.control("message-starting-cancel") as HTMLButtonElement).click();
    await settle();
    expect(page.control("message-starting-wait")).toBeNull();
    expect(box.value).toBe("first prompt");

    // Queue again and let the sandbox transition to running.
    page.control("composer")!.dispatchEvent(new Event("submit", { cancelable: true }));
    await settle();
    expect(page.control("message-starting-wait")).not.toBeNull();

    stub.sessionState("running");
    // Trigger session refresh by simulating a main conversation rename frame.
    stub.say({ name: "session.renamed", source: "opencode", session: "ses_1", pos: 1 });
    await settle();
    await settle();

    expect(stub.posted()).toContain("/api/v1/sessions/ses_1/messages");
    expect(stub.bodies()).toHaveLength(1);
    expect((stub.bodies()[0] as { text: string }).text).toBe("first prompt");
    expect(page.control("message-starting-wait")).toBeNull();
    page.done();
  });

  // @decision(DL-229)
  it("keeps one composer element across stopped -> starting -> running and withdraws a failed resume echo", async () => {
    stub.sessionState("stopped");
    stub.withResume({ mode: "snapshot" });
    const page = await open();
    stub.endTheStream();
    await settle();

    const boxBefore = page.box()!;
    boxBefore.value = "resume with this";
    boxBefore.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    page.control("composer")!.dispatchEvent(new Event("submit", { cancelable: true }));
    await settle();
    await settle();

    // Same textarea instance stayed mounted across stopped -> starting.
    expect(page.box()).toBe(boxBefore);
    // Resume message echo is visible while starting.
    expect(page.said()).toContain("resume with this");

    // If the resumed sandbox fails to boot, the phantom resume echo is withdrawn.
    stub.sessionState("failed");
    stub.say({ name: "session.renamed", source: "opencode", session: "ses_1", pos: 1 });
    await settle();
    await settle();
    expect(page.said()).not.toContain("resume with this");
    page.done();
  });

  // @decision(DL-154)
  it("keeps the not-recorded warning on a session that is not live", async () => {
    stub.sessionState("stopped");
    stub.withWarnings(["nothing has been recorded for this session"]);
    const page = await open();
    expect(page.control("opening-ask")).toBeNull();
    expect(page.said()).toContain("nothing has been recorded");
    page.done();
  });

  // @decision(DL-059)
  it("draws nothing on a session that is not running", async () => {
    stub.sessionState("stopped");
    const page = await open();
    expect(page.box()).toBeNull();
    page.done();
  });

  // The other half of `composerShown`: only the stream's own end says
  // the session is over, since the row is never refreshed once it
  // settles.
  //
  // @decision(DL-059) @decision(DL-018)
  it("stops drawing the composer when the stream says the session is over", async () => {
    const page = await open();
    expect(page.box()).not.toBeNull();
    stub.endTheStream();
    await settle();
    expect(page.box()).toBeNull();
    page.done();
  });

  // The row is polled only while starting, so the end of the stream is
  // what tells the header the session is over.
  //
  // @decision(DL-017) @decision(DL-018)
  it("re-reads the session when the stream says it is over", async () => {
    const page = await open();
    expect(page.said()).toMatch(/\brunning\b/i);
    stub.sessionState("stopped");
    stub.endTheStream();
    await settle();
    expect(page.said()).toMatch(/\bstopped\b/i);
    expect(page.said()).not.toMatch(/\brunning\b/i);
    page.done();
  });

  // @decision(DL-059) @decision(DL-052)
  it("tells the composer what state the session's job is in", async () => {
    stub.withJob("blocked");
    const blocked = await open();
    expect(blocked.box()).toBeNull();
    expect(blocked.refusal()).toContain("parked on a question");
    blocked.done();

    stub.withJob("running");
    const running = await open();
    expect(running.box()).not.toBeNull();
    // And a job is never offered queueing.
    expect(running.queue()).toBeNull();
    running.done();
  });

  // In-flight is derived on this page, from the log it already holds,
  // and handed to the composer.
  //
  // @decision(DL-059) @decision(DL-053)
  it("draws Stop only once the stream says a turn has started", async () => {
    const page = await open();
    expect(page.stop(), "Stop was drawn on a session with no turn running").toBeNull();

    stub.say({
      name: "session.execution.started",
      source: "opencode",
      at: "2026-09-16T10:01:00Z",
      pos: 1,
    });
    await settle();
    expect(page.stop(), "a turn started and Stop never appeared").not.toBeNull();

    // Goes when the turn does, however it ended.
    stub.say({
      name: "session.execution.interrupted",
      source: "opencode",
      at: "2026-09-16T10:01:30Z",
      pos: 2,
    });
    await settle();
    expect(page.stop()).toBeNull();
    page.done();
  });

  // @decision(DL-059) @decision(DL-053)
  it("stops the session it is looking at", async () => {
    const page = await open();
    stub.say({
      name: "session.execution.started",
      source: "opencode",
      at: "2026-09-16T10:01:00Z",
      pos: 1,
    });
    await settle();
    page.stop()!.click();
    await settle();
    expect(stub.posted()).toEqual(["/api/v1/sessions/ses_1/interrupt"]);
    expect(page.said()).toContain("Interrupted.");

    // The next turn starting clears the outcome line.
    stub.say({
      name: "session.execution.interrupted",
      source: "opencode",
      at: "2026-09-16T10:01:30Z",
      pos: 2,
    });
    await settle();
    expect(page.said(), "the outcome went as soon as the turn ended").toContain(
      "Interrupted.",
    );
    stub.say({
      name: "session.execution.started",
      source: "opencode",
      at: "2026-09-16T10:02:00Z",
      pos: 3,
    });
    await settle();
    expect(page.said()).not.toContain("Interrupted.");
    page.done();
  });

  // @decision(DL-059) @decision(DL-054)
  it("hands the composer the job to resume", async () => {
    stub.withJob("steered");
    const page = await open();
    expect(page.resume(), "a steered job was offered no way back").not.toBeNull();
    page.resume()!.click();
    await settle();
    expect(stub.posted()).toEqual(["/api/v1/jobs/j1/resume"]);
    page.done();
  });

  // "No job" and "the job listing has not answered" are the same
  // `undefined`.
  //
  // @decision(DL-059) @decision(DL-052) @decision(DL-057)
  it("offers nothing about a job it has not read yet", async () => {
    stub.holdJobs();
    const page = await open();
    expect(page.box()).not.toBeNull();
    expect(page.queue()).toBeNull();
    page.done();
  });
});

describe("an ask on the session page", () => {
  // The wiring only: the card is drawn from the log, the answer reaches
  // the server, and the log settles it. The rest is asks.test.ts.
  //
  // @decision(DL-020)
  it("draws a pending permission, sends Allow once, and settles on the reply", async () => {
    const page = await open();
    const ask = { id: "per_1", kind: "permission", action: "glob", resources: ["*.txt"], call: "call_1" };
    stub.say({ name: "permission.asked", source: "ephemeral", ask, at: "2026-09-16T10:01:00Z", pos: 1 });
    await settle();
    expect(page.control("ask-permission")?.textContent).toContain("glob *.txt");
    expect(page.control("composer-status")?.textContent).toContain("Waiting on your answer");

    page.control("ask-allow")!.click();
    await settle();
    expect(stub.posted()).toContain("/api/v1/sessions/ses_1/permissions/per_1");
    expect(stub.bodies().at(-1)).toEqual({ decision: "once" });

    stub.say({
      name: "permission.replied",
      source: "ephemeral",
      ask: { id: "per_1", kind: "permission", reply: "once" },
      at: "2026-09-16T10:01:05Z",
      pos: 2,
    });
    await settle();
    expect(page.control("ask-permission")).toBeNull();
    expect(page.control("ask-settled")?.textContent).toContain("Allowed once");
    expect(page.said()).not.toContain("Waiting on your answer");
    page.done();
  });
});

describe("a subagent on the session page", () => {
  // The measured log of a session whose agent ran a subagent, replayed
  // through the page. In the one recorded at 2.2.5 the child's turn ends
  // (pos 25) while the root's is still running.
  //
  // @decision(DL-111) @decision(DL-059)
  it("keeps Stop drawn while a child's turn ends, and never draws its prompt as the reader's", async () => {
    stub.withConversations(foregroundConversations);
    const page = await open();
    for (const ev of foregroundLog.filter((e) => e.pos <= 25)) stub.say(ev);
    await settle();
    expect(page.stop(), "a subagent's turn ending took Stop away from the root's").not.toBeNull();
    expect(page.said()).not.toContain("You are a subagent spawned");
    // Its work is one card at the call, not lines among the agent's own.
    const card = page.target.querySelector('[data-testid="subagent"]');
    expect(card?.textContent).toContain("Review the retry change");
    expect(page.target.querySelectorAll('[data-testid="subagent"]')).toHaveLength(1);
    const bubbles = Array.from(page.target.querySelectorAll('[data-testid="message"]')).filter((m) =>
      m.className.includes("items-end"),
    );
    expect(bubbles).toHaveLength(1);

    // The root's own ending still takes it away.
    for (const ev of foregroundLog.filter((e) => e.pos > 25)) stub.say(ev);
    await settle();
    expect(page.stop()).toBeNull();
    page.done();
  });

  // At 2.3.0 the root's turn ends (pos 23) while the child works (to 36).
  //
  // @decision(DL-144)
  it("says a subagent is working once the agent's own turn has ended, and offers no Interrupt for it", async () => {
    stub.withJob("running");
    stub.withConversations(subagentConversations);
    const page = await open();
    for (const ev of subagentLog.filter((e) => e.pos <= 30)) stub.say(ev);
    await settle();
    expect(page.control("composer-status")?.textContent).toContain("1 subagent working");
    expect(page.stop(), "Interrupt was drawn for a subagent").toBeNull();
    expect(page.control("job-state")?.textContent).toContain("1 subagent working");
    expect(page.control("composer-controls-info"), "subagents need no (i)").toBeNull();

    for (const ev of subagentLog.filter((e) => e.pos > 30)) stub.say(ev);
    await settle();
    expect(page.said()).not.toContain("subagent working");
    page.done();
  });

  // @decision(DL-265)
  it("opens the working subagents from the status line and follows one to its view", async () => {
    stub.withConversations(subagentConversations);
    const page = await open();
    for (const ev of subagentLog.filter((e) => e.pos <= 30)) stub.say(ev);
    await settle();

    const toggle = page.target.querySelector('[data-testid="composer-subagents-toggle"]') as HTMLButtonElement | null;
    expect(toggle, "the status line is not a control").not.toBeNull();
    expect(toggle!.textContent).toContain("1 subagent working");
    expect(toggle!.getAttribute("aria-expanded")).toBe("false");
    expect(page.target.querySelector('[data-testid="composer-subagents-list"]')).toBeNull();

    toggle!.click();
    await settle();
    expect(toggle!.getAttribute("aria-expanded")).toBe("true");
    const links = Array.from(page.target.querySelectorAll('[data-testid="composer-subagent-link"]')) as HTMLAnchorElement[];
    expect(links).toHaveLength(1);
    expect(links[0].textContent).toContain("Review the retry change");
    expect(links[0].getAttribute("href")).toBe(`/session/?id=ses_1&agent=${Child}`);

    const opens = stub.logOpens();
    const requests = stub.requests();
    const event = new MouseEvent("click", { bubbles: true, cancelable: true, button: 0 });
    links[0].dispatchEvent(event);
    await settle();
    expect(event.defaultPrevented).toBe(true);
    expect(location.search).toBe(`?id=ses_1&agent=${Child}`);
    expect(page.target.querySelector('[data-testid="composer-status"]')).toBeNull();
    expect(page.target.querySelector('[data-testid="subagent-bar"]')).not.toBeNull();
    expect(stub.logOpens()).toBe(opens);
    expect(stub.requests()).toBe(requests);
    page.done();
  });

  // The child's conversation did not exist when the page read them; the
  // log says whose child it is.
  //
  // @decision(DL-144) @decision(DL-111)
  it("learns a subagent started after the page opened from the log, reading the conversations once", async () => {
    stub.withConversations(subagentConversations.filter((c) => !c.parent));
    const page = await open();
    for (const ev of subagentLog.filter((e) => e.pos <= 30)) stub.say(ev);
    await settle();
    await settle();
    expect(stub.messageReads()).toBe(1);
    expect(page.target.querySelector('[data-testid="subagent"]')?.getAttribute("data-state")).toBe("running");
    expect(page.control("composer-status")?.textContent).toContain("1 subagent working");
    expect(page.said()).not.toContain("You are a subagent spawned");
    page.done();
  });
});

describe("a subagent's card on the session page", () => {
  // The card is drawn from the same measured log. The logic is in
  // timeline.test.ts and subagent.test.ts; this is the wiring: the card
  // is on the page in place of the call's lines, it opens onto the
  // child's own timeline, and an ask it raised is counted and reachable.
  //
  // @decision(DL-112)
  const card = (page: { target: HTMLElement }) => page.target.querySelector('[data-testid="subagent"]') as HTMLElement;
  const toggle = (page: { target: HTMLElement }) => card(page).querySelector("button[aria-expanded]") as HTMLButtonElement;

  it("is one quiet card with the child's state, closed over its conclusion, and opens onto its work", async () => {
    stub.withConversations(subagentConversations);
    const page = await open();
    for (const ev of subagentLog) stub.say(ev);
    await settle();

    // Neither a bubble nor an agent's or spov's line.
    expect(card(page).closest('[data-testid="message"]')).toBeNull();
    expect(card(page).querySelector('[data-testid="spov-tag"]')).toBeNull();
    expect(card(page).textContent).toContain("Review the retry change");
    expect(card(page).textContent).toContain("general");
    expect(card(page).textContent).toContain("Done");
    expect(card(page).getAttribute("data-state")).toBe("done");
    expect(card(page).querySelector('[data-testid="subagent-summary"]')?.textContent).toBe("1 tool call");
    // Closed: what it concluded, and none of its work.
    expect(card(page).querySelector('[data-testid="subagent-final"]')?.textContent).toContain("The retry change is safe to merge.");
    // The child's report to its parent is not drawn: the card says it.
    // @decision(DL-144)
    expect(page.said()).not.toContain("<subagent");
    expect(page.target.querySelectorAll('[data-testid="spov-tag"]')).toHaveLength(0);
    expect(card(page).querySelector('[data-testid="subagent-work"]')).toBeNull();
    expect(page.said()).not.toContain("You are a subagent spawned");
    expect(toggle(page).getAttribute("aria-expanded")).toBe("false");

    toggle(page).click();
    await settle();
    expect(toggle(page).getAttribute("aria-expanded")).toBe("true");
    const work = card(page).querySelector('[data-testid="subagent-work"]')!;
    // The task as a quiet row, never as the reader's words, and the
    // child's own words once. (Still no bubble: the check is below.)
    expect(work.querySelector('[data-testid="subagent-prompt"]')?.textContent).toContain("Review the diff of this branch");
    expect(work.textContent).toContain("glob");
    expect(work.textContent).toContain("internal/client/*.go");
    expect(work.querySelectorAll('[data-testid="subagent-message"]')).toHaveLength(1);
    expect(card(page).querySelector('[data-testid="subagent-final"]')).toBeNull();
    // The bubbles on the page are still only the reader's one.
    const bubbles = Array.from(page.target.querySelectorAll('[data-testid="message"]')).filter((m) => m.className.includes("items-end"));
    expect(bubbles).toHaveLength(1);

    toggle(page).click();
    await settle();
    expect(card(page).querySelector('[data-testid="subagent-work"]')).toBeNull();
    page.done();
  });

  // What OpenCode added to the child is folded in the card too, never
  // drawn as the child's own words.
  //
  // @decision(DL-180)
  it("folds what OpenCode added to the child", async () => {
    stub.withConversations(
      subagentConversations.map((c) =>
        c.id !== Child
          ? c
          : {
              ...c,
              messages: [
                ...(c.messages ?? []),
                {
                  id: "msg_shell",
                  role: "synthetic",
                  text: "ok",
                  at: c.messages?.[c.messages.length - 1]?.at,
                  injected: { kind: "shell", shell: { command: "go test ./...", state: "completed", exit: 1 } },
                },
              ],
            },
      ),
    );
    const page = await open();
    for (const ev of subagentLog) stub.say(ev);
    await settle();
    toggle(page).click();
    await settle();
    const work = card(page).querySelector('[data-testid="subagent-work"]')!;
    expect(work.querySelector('[data-testid="shell-result"] summary')?.textContent?.replace(/\s+/g, " ").trim()).toBe(
      "Background command go test ./... exit 1",
    );
    expect(work.querySelectorAll('[data-testid="subagent-message"]')).toHaveLength(1);
    page.done();
  });

  it("is delegating before the child exists, with nothing to open yet", async () => {
    stub.withConversations(subagentConversations.filter((c) => !c.parent));
    const page = await open();
    for (const ev of subagentLog.filter((e) => e.pos <= 9)) stub.say(ev);
    await settle();
    expect(card(page).getAttribute("data-state")).toBe("starting");
    expect(card(page).textContent).toContain("Delegating…");
    expect(card(page).textContent).toContain("Review the retry change");
    expect(card(page).querySelector("button[aria-expanded]")).toBeNull();
    page.done();
  });

  it("is running while the child works, with what it did last", async () => {
    stub.withConversations(subagentConversations);
    const page = await open();
    for (const ev of subagentLog.filter((e) => e.pos <= 30)) stub.say(ev);
    await settle();
    expect(card(page).getAttribute("data-state")).toBe("running");
    expect(card(page).textContent).toContain("Running");
    expect(card(page).querySelector('[data-testid="subagent-latest"]')?.textContent).toBe("glob internal/client/*.go");
    // Not yet concluded.
    expect(card(page).querySelector('[data-testid="subagent-final"]')).toBeNull();
    page.done();
  });

  it("counts an ask its child raised, names it, and scrolls to it from the badge", async () => {
    stub.withConversations(subagentConversations);
    const scrolled: Element[] = [];
    const prior = Element.prototype.scrollIntoView;
    Element.prototype.scrollIntoView = function (this: Element) {
      scrolled.push(this);
    };
    const page = await open();
    for (const ev of subagentLog.filter((e) => e.pos <= 18)) stub.say(ev);
    stub.say({
      name: "permission.asked",
      source: "ephemeral",
      session: Child,
      ask: { id: "per_c", kind: "permission", action: "edit", resources: ["internal/client/retry.go"], call: "call_x" },
      at: "2026-11-08T19:17:48Z",
      pos: 19,
    });
    await settle();

    // Where it was raised, it can be answered, and it says whose it is.
    const ask = page.target.querySelector('[data-testid="ask"]') as HTMLElement;
    expect(ask.querySelector('[data-testid="ask-from"]')?.textContent).toBe("From subagent “Review the retry change”");
    expect(page.control("composer-status")?.textContent).toContain("Waiting on your answer");
    // The card counts it and goes to it.
    const badge = card(page).querySelector('[data-testid="subagent-waiting"]') as HTMLButtonElement;
    expect(badge.textContent).toContain("1 waiting for you");
    badge.click();
    expect(scrolled).toEqual([ask]);

    // Answered: the badge goes.
    stub.say({
      name: "permission.replied",
      source: "ephemeral",
      session: Child,
      ask: { id: "per_c", kind: "permission", reply: "once" },
      at: "2026-11-08T19:17:49Z",
      pos: 20,
    });
    await settle();
    expect(card(page).querySelector('[data-testid="subagent-waiting"]')).toBeNull();
    Element.prototype.scrollIntoView = prior;
    page.done();
  });
});

describe("a subagent's own view", () => {
  // `agent=` selects it on the same page, from the conversations and log
  // the page holds. These assert markup state: jsdom has no layout. The
  // tree and the addresses are in subagentview.test.ts.
  //
  // @decision(DL-113)
  const find = (page: { target: HTMLElement }, id: string) => page.target.querySelector(`[data-testid="${id}"]`) as HTMLElement | null;
  const all = (page: { target: HTMLElement }, id: string) => Array.from(page.target.querySelectorAll(`[data-testid="${id}"]`)) as HTMLElement[];
  const viewOf = (agent: string) => `/session/?id=ses_1&agent=${agent}`;
  const plain = () => new MouseEvent("click", { bubbles: true, cancelable: true, button: 0 });

  async function wait() {
    await new Promise((r) => setTimeout(r, 30));
    await settle();
  }

  it("draws the child's own transcript with a breadcrumb, and no composer in its place", async () => {
    stub.withConversations(subagentConversations);
    const page = await open(`&agent=${Child}`);
    for (const ev of subagentLog) stub.say(ev);
    await settle();

    // The way back and the heading.
    const back = find(page, "subagent-back") as HTMLAnchorElement;
    expect(back.getAttribute("href")).toBe("/session/?id=ses_1");
    expect(find(page, "subagent-crumb")?.textContent).toBe("Review the retry change");
    expect(find(page, "subagent-heading")?.textContent).toBe("Review the retry change");
    expect(find(page, "subagent-bar")?.textContent).toContain("Done");
    // Its prompt row and its words, not the main conversation's.
    expect(find(page, "subagent-prompt")?.textContent).toContain("Review the diff of this branch");
    expect(page.said()).toContain("The retry change is safe to merge.");
    expect(page.said()).not.toContain("Can you check that the retry change");
    expect(page.said()).not.toContain("You are a subagent spawned");
    expect(all(page, "message").filter((m) => m.className.includes("items-end"))).toHaveLength(0);
    // Read-only: no composer, no Stop, no Resume, and one line saying so.
    expect(page.box()).toBeNull();
    expect(page.stop()).toBeNull();
    expect(page.resume()).toBeNull();
    expect(find(page, "subagent-readonly")?.textContent).toContain("You are reading a subagent. Messages go to the main conversation");
    expect((find(page, "subagent-readonly")?.querySelector("a") as HTMLAnchorElement).getAttribute("href")).toBe("/session/?id=ses_1");
    // The sidebar is the session's, unchanged.
    expect(page.control("end-session")).not.toBeNull();
    // One child: nothing to step between.
    expect(find(page, "subagent-siblings")).toBeNull();
    page.done();
  });

  it("is reached from the card and the sidebar by links, without a reload or a request", async () => {
    stub.withConversations(subagentConversations);
    const page = await open();
    for (const ev of subagentLog) stub.say(ev);
    await settle();

    // Main view: the composer, the card's Open link, the sidebar's list.
    expect(page.box()).not.toBeNull();
    expect(find(page, "subagent-bar")).toBeNull();
    expect(find(page, "subagent-readonly")).toBeNull();
    const opener = find(page, "subagent-open") as HTMLAnchorElement;
    expect(opener.getAttribute("href")).toBe(viewOf(Child));
    const listed = all(page, "subagent-link");
    expect(listed).toHaveLength(1);
    expect(listed[0].getAttribute("href")).toBe(viewOf(Child));
    expect(listed[0].textContent).toContain("Review the retry change");
    expect(listed[0].textContent).toContain("Done");
    expect(listed[0].textContent).toContain("1 call");

    const opens = stub.logOpens();
    const requests = stub.requests();
    const event = plain();
    opener.dispatchEvent(event);
    await settle();
    expect(event.defaultPrevented, "the page left the navigation to the browser").toBe(true);
    expect(location.search).toBe(`?id=ses_1&agent=${Child}`);
    expect(page.box()).toBeNull();
    expect(find(page, "subagent-readonly")).not.toBeNull();
    expect(find(page, "subagent-crumb")?.textContent).toBe("Review the retry change");
    expect(all(page, "subagent-link")[0].getAttribute("aria-current")).toBe("page");
    expect(stub.logOpens(), "switching view reopened the log").toBe(opens);
    expect(stub.requests(), "switching view asked for something").toBe(requests);

    // Back to the main conversation by the breadcrumb: pushed too.
    find(page, "subagent-back")!.dispatchEvent(plain());
    await settle();
    expect(location.search).toBe("?id=ses_1");
    expect(page.box()).not.toBeNull();
    expect(find(page, "subagent-bar")).toBeNull();
    expect(stub.logOpens()).toBe(opens);
    expect(stub.requests()).toBe(requests);
    page.done();
  });

  it("leaves a modified click to the browser", async () => {
    stub.withConversations(subagentConversations);
    const page = await open();
    for (const ev of subagentLog) stub.say(ev);
    await settle();
    const event = new MouseEvent("click", { bubbles: true, cancelable: true, button: 0, ctrlKey: true });
    // jsdom would try to navigate on an unprevented link click; stopped
    // after the page's own handler has seen it.
    const stop = (e: Event) => e.preventDefault();
    document.addEventListener("click", stop);
    find(page, "subagent-open")!.dispatchEvent(event);
    document.removeEventListener("click", stop);
    await settle();
    expect(location.search).toBe("?id=ses_1");
    expect(page.box()).not.toBeNull();
    page.done();
  });

  it("follows Back and Forward through the views it pushed", async () => {
    stub.withConversations(subagentConversations);
    const page = await open();
    for (const ev of subagentLog) stub.say(ev);
    await settle();
    find(page, "subagent-open")!.dispatchEvent(plain());
    await settle();
    expect(page.box()).toBeNull();
    const opens = stub.logOpens();

    history.back();
    await wait();
    expect(location.search).toBe("?id=ses_1");
    expect(page.box()).not.toBeNull();
    expect(find(page, "subagent-bar")).toBeNull();

    history.forward();
    await wait();
    expect(location.search).toBe(`?id=ses_1&agent=${Child}`);
    expect(page.box()).toBeNull();
    expect(find(page, "subagent-crumb")?.textContent).toBe("Review the retry change");
    expect(stub.logOpens()).toBe(opens);
    page.done();
  });

  it("answers an id the session does not have with the main conversation and a note", async () => {
    stub.withConversations(subagentConversations);
    const page = await open("&agent=ses_nope");
    for (const ev of subagentLog) stub.say(ev);
    await settle();
    expect(find(page, "subagent-unknown")?.textContent).toContain("Subagent not found");
    expect(find(page, "subagent-bar")).toBeNull();
    expect(page.box(), "the composer is not on the main conversation").not.toBeNull();
    expect(page.said()).toContain("Can you check that the retry change");
    expect(find(page, "subagent")).not.toBeNull();
    page.done();
  });

  it("does not flash the note while the conversations are still being read", async () => {
    stub.withConversations(subagentConversations);
    const page = await open(`&agent=${Child}`);
    // The conversations answered but no frame has arrived: the child is
    // known from its messages alone.
    expect(find(page, "subagent-unknown")).toBeNull();
    expect(find(page, "subagent-crumb")?.textContent).toBe("Review the retry change");
    page.done();
  });

  describe("among siblings and a child's own", () => {
    // Three subagents of the main conversation, the first with a helper
    // of its own: the shape an agent that fans out produces.
    const P = "ses_parent";
    const family = [
      { id: P, title: "main", messages: [{ id: "msg_p", role: "user", text: "fan out", at: "2026-11-08T19:00:00Z" }] },
      { id: "ses_c1", parent: P, title: "Review client", messages: [{ id: "msg_1", role: "user", text: "check client", at: "2026-11-08T19:00:10Z" }] },
      { id: "ses_g1", parent: "ses_c1", title: "Read the tests", messages: [{ id: "msg_g", role: "user", text: "read tests", at: "2026-11-08T19:00:20Z" }] },
      { id: "ses_c2", parent: P, title: "Review server", messages: [{ id: "msg_2", role: "user", text: "check server", at: "2026-11-08T19:00:30Z" }] },
      { id: "ses_c3", parent: P, title: "Review web", messages: [{ id: "msg_3", role: "user", text: "check web", at: "2026-11-08T19:00:40Z" }] },
    ];
    const frames = [
      ...callFrames(P, "call_a", 10, { description: "Review client", end: "success", child: "ses_c1" }),
      ...childStart("ses_c1", 20),
      ...callFrames("ses_c1", "call_h", 30, { description: "Read the tests", end: "success", child: "ses_g1" }),
      ...childStart("ses_g1", 40),
      ...childEnd("ses_g1", 50, "tests read"),
      ...childEnd("ses_c1", 60, "client reviewed"),
      ...callFrames(P, "call_b", 70, { description: "Review server", end: "success", child: "ses_c2" }),
      ...childStart("ses_c2", 80),
      ...callFrames(P, "call_c", 90, { description: "Review web", end: "success", child: "ses_c3" }),
      ...childStart("ses_c3", 100),
    ];

    it("lists them nested in the sidebar, and steps between the children of one parent", async () => {
      stub.withConversations(family);
      const page = await open("&agent=ses_c2");
      for (const ev of frames) stub.say(ev);
      await settle();

      // The two still running are listed; the two finished ones, the
      // helper newer than its parent, are behind the disclosure.
      const label = (a: HTMLElement) => a.querySelector("span")?.textContent;
      const live = Array.from(find(page, "subagents-live")!.querySelectorAll('[data-testid="subagent-link"]')) as HTMLElement[];
      expect(live.map(label)).toEqual(["Review server", "Review web"]);
      expect(live.map((a) => a.getAttribute("aria-current"))).toEqual(["page", null]);
      const finished = Array.from(find(page, "subagents-finished")!.querySelectorAll('[data-testid="subagent-link"]')) as HTMLElement[];
      expect(finished.map(label)).toEqual(["Read the tests", "Review client"]);

      expect(find(page, "subagent-siblings")?.textContent).toContain("2 of 3");
      expect(find(page, "subagent-previous")?.getAttribute("href")).toBe(viewOf("ses_c1"));
      expect(find(page, "subagent-next")?.getAttribute("href")).toBe(viewOf("ses_c3"));
      // The helper is not a sibling of these.
      expect(find(page, "subagent-bar")?.innerHTML).not.toContain("ses_g1");

      const opens = stub.logOpens();
      find(page, "subagent-next")!.dispatchEvent(plain());
      await settle();
      expect(find(page, "subagent-crumb")?.textContent).toBe("Review web");
      expect(find(page, "subagent-next")).toBeNull();
      expect(find(page, "subagent-next-none")).not.toBeNull();
      expect(find(page, "subagent-previous")?.getAttribute("href")).toBe(viewOf("ses_c2"));
      expect(page.said()).toContain("check web");
      expect(page.said()).not.toContain("check server");
      expect(stub.logOpens()).toBe(opens);
      page.done();
    });

    it("keeps finished subagents behind a closed disclosure, with the counts in the heading", async () => {
      // @decision(DL-113)
      stub.withConversations(family);
      const page = await open();
      for (const ev of frames) stub.say(ev);
      await settle();
      expect(find(page, "subagents-heading")?.textContent?.replace(/\s+/g, " ").trim()).toBe("Subagents · 2 running, 2 done");
      const finished = find(page, "subagents-finished") as HTMLDetailsElement;
      expect(finished.open, "the finished ones are open by default").toBe(false);
      expect(finished.querySelector("summary")?.textContent?.trim()).toBe("2 finished");
      // Each is listed once, above or inside.
      expect(all(page, "subagent-link").map((a) => a.getAttribute("href"))).toHaveLength(4);
      // A link inside it is a link like the rest.
      finished.open = true;
      finished.querySelector<HTMLElement>('[data-testid="subagent-link"]')!.dispatchEvent(plain());
      await settle();
      expect(find(page, "subagent-crumb")?.textContent).toBe("Read the tests");
      page.done();
    });

    it("lists the open view among the live ones though it is finished, and nothing live leaves only the disclosure", async () => {
      // @decision(DL-113)
      stub.withConversations(subagentConversations);
      const page = await open(`&agent=${Child}`);
      for (const ev of subagentLog) stub.say(ev);
      await settle();
      expect(find(page, "subagents-live")!.querySelector('[data-testid="subagent-link"]')?.getAttribute("aria-current")).toBe("page");
      expect(find(page, "subagents-finished")).toBeNull();

      find(page, "subagent-back")!.dispatchEvent(plain());
      await settle();
      expect(find(page, "subagents-live")).toBeNull();
      expect(find(page, "subagents-heading")?.textContent?.replace(/\s+/g, " ").trim()).toBe("Subagents · 1 done");
      const finished = find(page, "subagents-finished") as HTMLDetailsElement;
      expect(finished.open).toBe(false);
      expect(finished.querySelector("summary")?.textContent?.trim()).toBe("1 finished");
      page.done();
    });

    it("reaches a child's own subagents as cards in its view, under a breadcrumb that goes up", async () => {
      stub.withConversations(family);
      const page = await open("&agent=ses_c1");
      for (const ev of frames) stub.say(ev);
      await settle();
      // Its helper is a card in its list, with an Open link of its own.
      const card = find(page, "subagent")!;
      expect(card.textContent).toContain("Read the tests");
      const opener = card.querySelector('[data-testid="subagent-open"]') as HTMLAnchorElement;
      expect(opener.getAttribute("href")).toBe(viewOf("ses_g1"));

      opener.dispatchEvent(plain());
      await settle();
      const crumbs = find(page, "subagent-bar")!;
      expect(crumbs.querySelector('[data-testid="subagent-ancestor"]')?.textContent).toBe("Review client");
      expect(crumbs.querySelector('[data-testid="subagent-ancestor"]')?.getAttribute("href")).toBe(viewOf("ses_c1"));
      expect(crumbs.querySelector('[data-testid="subagent-up"]')?.getAttribute("aria-label")).toBe("Up to Review client");
      expect(find(page, "subagent-crumb")?.textContent).toBe("Read the tests");
      expect(page.said()).toContain("read tests");
      // Alone under its parent: nothing to step between.
      expect(find(page, "subagent-siblings")).toBeNull();
      page.done();
    });
  });

  it("starts the window again on a change of view", async () => {
    // @decision(DL-070)
    stub.withConversations(subagentConversations);
    const page = await open();
    for (let i = 0; i < 250; i++) {
      stub.say({
        name: "session.text.ended",
        source: "opencode",
        text: `line ${i} said`,
        at: new Date(Date.UTC(2026, 8, 16, 10, 0, i)).toISOString(),
        pos: i + 1,
      });
    }
    await settle();
    const drawn = () => (page.said().match(/line \d+ said/g) ?? []).length;
    // The conversation's three messages and the card are blocks too; the
    // child's report is not drawn.
    expect(drawn()).toBe(196);
    page.control("transcript-earlier")!.click();
    await settle();
    expect(drawn()).toBe(250);

    find(page, "subagent-open")!.dispatchEvent(plain());
    await settle();
    expect(drawn(), "the child's view drew the main conversation's lines").toBe(0);
    find(page, "subagent-back")!.dispatchEvent(plain());
    await settle();
    // Not the 250 the reader had opened: the newest window again.
    expect(drawn()).toBe(196);
    expect(page.control("transcript-earlier")?.textContent).toContain("Show earlier (54 more)");
    page.done();
  });

  it("says in the view that a question from the subagent is waiting in the main conversation", async () => {
    // @decision(DL-020)
    stub.withConversations(subagentConversations);
    const page = await open(`&agent=${Child}`);
    for (const ev of subagentLog.filter((e) => e.pos <= 18)) stub.say(ev);
    stub.say({
      name: "permission.asked",
      source: "ephemeral",
      session: Child,
      ask: { id: "per_c", kind: "permission", action: "edit", resources: ["internal/client/retry.go"], call: "call_x" },
      at: "2026-11-08T19:17:48Z",
      pos: 19,
    });
    await settle();
    const waiting = find(page, "subagent-waiting") as HTMLAnchorElement;
    expect(waiting.textContent).toContain("1 waiting for you in the main conversation");
    expect(waiting.getAttribute("href")).toBe("/session/?id=ses_1");
    page.done();
  });
});

describe("the session's model on its page", () => {
  // @decision(DL-014)
  it("shows the model the log last selected beside Send", async () => {
    const page = await open();
    stub.say({
      name: "session.model.selected",
      source: "opencode",
      model: "anthropic/claude-opus-5",
      at: "2026-09-16T10:01:00Z",
      pos: 1,
    });
    await settle();
    expect(page.control("model-switch")?.textContent).toContain("anthropic/claude-opus-5");
    page.done();
  });
});

describe("ending from the session page", () => {
  // @decision(DL-057)
  it("cancels a running job only on the second press", async () => {
    stub.withJob("running");
    const page = await open();
    expect(page.control("end-session"), "a job's session offers End session").toBeNull();

    page.control("cancel-job")!.click();
    await settle();
    expect(stub.deleted()).toEqual([]);
    expect(page.said()).toContain("ends without a verdict");
    expect((document.activeElement as HTMLElement | null)?.dataset.testid).toBe("cancel-job-keep");

    page.control("cancel-job-yes")!.click();
    page.control("cancel-job-yes")?.click();
    await settle();
    expect(stub.deleted()).toEqual(["/api/v1/jobs/j1"]);
    // The page re-read the job, which is now cancelled.
    expect(page.control("cancel-job")).toBeNull();
    expect(page.control("cancel-job-ask")).toBeNull();
    page.done();
  });

  // @decision(DL-057)
  it("offers no cancel while a job is being judged", async () => {
    stub.withJob("delivering");
    const page = await open();
    expect(page.control("cancel-job")).toBeNull();
    page.done();
  });

  // @decision(DL-057)
  it("ends a plain session, and Escape backs out first", async () => {
    const page = await open();
    expect(page.control("cancel-job")).toBeNull();

    page.control("end-session")!.click();
    await settle();
    page
      .control("end-session-keep")!
      .dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    await settle();
    expect(page.control("end-session-ask")).toBeNull();
    expect(stub.deleted()).toEqual([]);

    page.control("end-session")!.click();
    await settle();
    page.control("end-session-yes")!.click();
    await settle();
    expect(stub.deleted()).toEqual(["/api/v1/sessions/ses_1"]);
    page.done();
  });

  // The question is the server's account of what ending would keep.
  //
  // @decision(DL-203)
  it("asks End session's question from what ending would leave a resume", async () => {
    stub.setSession({ ending: { resume: "snapshot", kept_hours: 168 } });
    const page = await open();
    page.control("end-session")!.click();
    await settle();
    expect(page.control("end-session-ask")?.textContent).toContain("resume it with its files as they are for 7 days");
    page.done();
  });

  // @decision(DL-057)
  it("offers End session only once it knows no job drives the session", async () => {
    stub.holdJobs();
    const page = await open();
    expect(page.control("end-session")).toBeNull();
    page.done();
  });

  // @decision(DL-057)
  it("shows a refusal beside the job, re-reads, and does not retry", async () => {
    stub.withJob("running");
    stub.refuseDelete(409, {
      title: "Conflict",
      status: 409,
      detail: "job not cancellable: it finished while the cancel was in flight",
    });
    const page = await open();
    page.control("cancel-job")!.click();
    await settle();
    const reads = stub.jobReads();
    page.control("cancel-job-yes")!.click();
    await settle();
    expect(stub.deleted()).toHaveLength(1);
    expect(stub.jobReads()).toBeGreaterThan(reads);
    expect(page.said()).toContain("it finished while the cancel was in flight");
    page.done();
  });
});

describe("what the sandbox holds", () => {
  // @decision(DL-043)
  it("names each platform's credential kind in the workspace section", async () => {
    stub.withCredentials([
      { platform: "github", kind: "renewed" },
      { platform: "codefloe", kind: "stored" },
    ]);
    const page = await open();
    const lines = () =>
      Array.from(page.target.querySelectorAll('[data-testid="sandbox-credential"]')).map(
        (n) => n.textContent?.replace(/\s+/g, " ").trim() ?? "",
      );
    expect(lines()).toHaveLength(2);
    expect(lines()[0]).toContain("github");
    expect(lines()[0]).toContain("App token");
    expect(lines()[1]).toContain("codefloe");
    // The full sentence is on demand. @decision(DL-057)
    expect(lines()[1]).not.toContain("cannot check");
    const about = page.target.querySelector<HTMLButtonElement>('button[aria-label="About the codefloe credential"]');
    expect(about, "no control opens the credential's note").not.toBeNull();
    about!.click();
    await settle();
    expect(lines()[1]).toContain("cannot check");
    expect(lines()[0]).not.toContain("renewed while");
    page.done();
  });
});

describe("the verdict", () => {
  const gates = (...outcomes: string[]) =>
    outcomes.map((outcome, i) => ({ gate: ["check", "deliverable", "conduct"][i], outcome, detail: `d${i}` }));
  const verdict = (page: { target: HTMLElement }) =>
    page.target.querySelector<HTMLDetailsElement>('[data-testid="verdict"]');

  // @decision(DL-057)
  it("is folded to one status when every gate passed, with the gates inside", async () => {
    stub.withJob("succeeded", { gates: gates("unverified", "passed", "passed") });
    const page = await open();
    const v = verdict(page);
    expect(v, "no verdict drawn").not.toBeNull();
    expect(v!.open).toBe(false);
    expect(v!.querySelector("summary")?.textContent?.replace(/\s+/g, " ")).toContain("Passed, 1 unverified");
    expect(v!.textContent).toContain("Deliverable");
    page.done();
  });

  // @decision(DL-057)
  it("opens by itself when a gate failed", async () => {
    stub.withJob("failed", { gates: gates("failed", "passed", "passed") });
    const page = await open();
    expect(verdict(page)?.open).toBe(true);
    expect(verdict(page)?.querySelector("summary")?.textContent).toContain("1 gate failed");
    page.done();
  });
});

describe("what the job delivered", () => {
  // @decision(DL-051) @decision(DL-063) @decision(DL-050)
  it("lists each report, and reads one from the file endpoint only when asked", async () => {
    stub.withJob("succeeded", {
      partial: true,
      unfinished: "the migration notes",
      deliverables: [
        { kind: "report", status: "verified", path: "findings.md", title: "Findings", size: 2048 },
        { kind: "report", status: "over_limit", path: "big.md", title: "big", detail: "larger than 10 MiB" },
      ],
    });
    const page = await open();
    const list = page.target.querySelector('[data-testid="deliverables"]')?.textContent ?? "";
    expect(list).toContain("Findings");
    expect(list).toContain("Too large");
    expect(page.said()).toContain("the migration notes");
    // The badge says it; no line repeats it. @decision(DL-221)
    expect(page.said()).toContain("Succeeded, partly");
    expect(page.said()).not.toContain("part of what was asked");
    expect(stub.files(), "a body was fetched before anyone asked").toEqual([]);

    const read = Array.from(page.target.querySelectorAll("button")).find((b) => b.textContent?.trim() === "Read");
    expect(read, "the collected report offers no Read").toBeDefined();
    read!.click();
    await settle();
    expect(stub.files()).toEqual(["findings.md"]);
    const dialog = page.target.querySelector('[role="dialog"]');
    expect(dialog?.querySelector("h1")?.textContent).toBe("Findings");
    expect(dialog?.querySelector("img")?.getAttribute("src")).toContain("/api/v1/jobs/j1/file?path=images%2Fc.png");
    const download = Array.from(dialog?.querySelectorAll("a") ?? []).find((a) => a.textContent?.trim() === "Download");
    expect(download?.getAttribute("href")).toBe("/api/v1/jobs/j1/file?path=findings.md&download=true");
    page.done();
  });
});

describe("copying a report", () => {
  // @decision(DL-288)
  async function openPreview() {
    stub.withJob("succeeded", {
      deliverables: [{ kind: "report", status: "verified", path: "findings.md", title: "Findings" }],
    });
    const page = await open();
    const read = Array.from(page.target.querySelectorAll("button")).find((b) => b.textContent?.trim() === "Read");
    read!.click();
    await settle();
    const copy = page.target.querySelector<HTMLButtonElement>('[data-testid="report-copy"]');
    expect(copy?.textContent?.trim()).toBe("Copy");
    return { page, copy: copy! };
  }

  it("writes the Markdown source to the clipboard and says so", async () => {
    const writeText = vi.fn(async (_: string) => {});
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    const { page, copy } = await openPreview();
    copy.click();
    await settle();
    expect(writeText).toHaveBeenCalledOnce();
    expect(writeText.mock.calls[0][0]).toMatch(/^# Findings/);
    expect(copy.textContent?.trim()).toBe("Copied");
    page.done();
    vi.unstubAllGlobals();
  });

  it("says when the clipboard refuses", async () => {
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText: () => Promise.reject(new Error("denied")) } });
    const { page, copy } = await openPreview();
    copy.click();
    await settle();
    expect(copy.textContent?.trim()).toBe("Could not copy");
    page.done();
    vi.unstubAllGlobals();
  });
});

describe("a report whose files expired", () => {
  // @decision(DL-236)
  it("stays listed with when it expired, and offers neither Read nor Download", async () => {
    stub.withJob("succeeded", {
      files_expired_at: "2026-12-03T10:00:00Z",
      deliverables: [{ kind: "report", status: "verified", path: "findings.md", title: "Findings", size: 2048 }],
    });
    const page = await open();
    const list = page.target.querySelector('[data-testid="deliverables"]');
    expect(list?.textContent).toContain("Findings");
    expect(list?.querySelector('[data-testid="report-expired"]')?.textContent).toMatch(/^Expired .*2026/);
    const controls = Array.from(list?.querySelectorAll("button, a") ?? []).map((e) => e.textContent?.trim());
    expect(controls).not.toContain("Read");
    expect(controls).not.toContain("Download");
    expect(stub.files()).toEqual([]);
    page.done();
  });

  // @decision(DL-236)
  it("says so in a preview that meets a 410, and reads the job again", async () => {
    stub.withJob("succeeded", {
      deliverables: [{ kind: "report", status: "verified", path: "findings.md", title: "Findings" }],
    });
    const page = await open();
    stub.goneFiles(true);
    const reads = stub.jobReads();
    const read = Array.from(page.target.querySelectorAll("button")).find((b) => b.textContent?.trim() === "Read");
    read!.click();
    await settle();
    const dialog = page.target.querySelector('[role="dialog"]');
    expect(dialog?.querySelector('[data-testid="preview-expired"]')?.textContent).toMatch(/^Expired/);
    expect(dialog?.textContent).not.toContain("could not be read");
    const links = Array.from(dialog?.querySelectorAll("a") ?? []).map((a) => a.textContent?.trim());
    expect(links).not.toContain("Download");
    expect(stub.jobReads()).toBeGreaterThan(reads);
    await settle();
    expect(page.target.querySelector('[data-testid="report-expired"]')).not.toBeNull();
    page.done();
  });
});

describe("reading one report after another", () => {
  // @decision(DL-051)
  it("never shows a body that arrives after another report was opened", async () => {
    stub.withJob("succeeded", {
      deliverables: [
        { kind: "report", status: "verified", path: "a.md", title: "A" },
        { kind: "report", status: "verified", path: "b.md", title: "B" },
      ],
    });
    const page = await open();
    const reads = () => Array.from(page.target.querySelectorAll("button")).filter((b) => b.textContent?.trim() === "Read");
    stub.holdFiles(true);
    reads()[0].click();
    await settle();
    reads()[1].click();
    await settle();
    stub.release();
    await settle();
    const dialog = page.target.querySelector('[role="dialog"]');
    expect(dialog?.querySelector("h2")?.textContent?.trim()).toBe("B");
    expect(dialog?.textContent).toContain("Body of b.md");
    expect(dialog?.textContent).not.toContain("Body of a.md");
    page.done();
  });
});

describe("a long transcript", () => {
  // @decision(DL-070)
  it("draws only its newest window and offers the rest on request", async () => {
    const page = await open();
    for (let i = 0; i < 250; i++) {
      stub.say({
        name: "session.text.ended",
        source: "opencode",
        text: `line ${i} said`,
        at: new Date(Date.UTC(2026, 8, 16, 10, 0, i)).toISOString(),
        pos: i + 1,
      });
    }
    await settle();
    const drawn = () => (page.said().match(/line \d+ said/g) ?? []).length;
    expect(drawn()).toBe(200);
    expect(page.said()).not.toContain("line 49 said");
    expect(page.said()).toContain("line 50 said");
    const earlier = page.control("transcript-earlier");
    expect(earlier?.textContent).toContain("Show earlier (50 more)");
    earlier!.click();
    await settle();
    expect(drawn()).toBe(250);
    expect(page.control("transcript-earlier")).toBeNull();
    page.done();
  });
});

// A stopped session the server says can resume offers Resume, worded by
// what comes back; resuming reopens the log where the page left off.
//
// @decision(DL-090)
describe("resuming a stopped session", () => {
  it("offers Resume and follows the resumed session", async () => {
    stub.sessionState("stopped");
    stub.withResume({ mode: "snapshot", until: "2026-11-13T09:00:00Z" });
    const target = document.createElement("div");
    document.body.append(target);
    history.replaceState(null, "", "/session/?id=ses_1");
    const c = mount(SessionDetail, { target });
    await settle();
    stub.endTheStream();
    await settle();
    const opener = target.querySelector('[data-testid="resume-session"]') as HTMLButtonElement | null;
    expect(opener, "no Resume offered").not.toBeNull();
    opener!.click();
    await settle();
    expect(target.textContent).toContain("uncommitted changes included");
    const opens = stub.logOpens();
    (target.querySelector('[data-testid="resume-session-yes"]') as HTMLButtonElement).click();
    await settle();
    await settle();
    expect(stub.posted()).toContain("/api/v1/sessions/ses_1/resume");
    expect(stub.logOpens(), "the log was not reopened").toBeGreaterThan(opens);
    expect(target.querySelector('[data-testid="resume-session"]')).toBeNull();
    unmount(c);
    target.remove();
  });
});

// A resumed session already has a transcript, so the page cannot lean on
// an empty one to say its sandbox is booting.
//
// @decision(DL-226) @decision(DL-154)
describe("a resumed session whose sandbox is starting", () => {
  it("says it is resuming under the transcript and keeps the composer ready until it runs", async () => {
    stub.sessionState("starting");
    const page = await open();
    stub.say({
      name: "spov.session.resumed",
      source: "spov",
      text: "resumed from its snapshot: the workspace is as it was when it stopped (run 2)",
      at: "2026-09-16T10:01:00Z",
      pos: 1,
    });
    await settle();
    const ask = page.control("opening-ask");
    expect(ask?.textContent).toContain("Resuming the session");
    expect(ask?.querySelector(".animate-spin")).not.toBeNull();
    expect(page.box()).not.toBeNull();
    // The resume itself is a quiet divider, its sentence behind a press.
    // @decision(DL-227)
    const divider = page.control("session-divider");
    expect(divider?.querySelector("button")?.textContent).toContain("Resumed");
    expect(page.control("session-divider-text")?.textContent).toContain("the workspace is as it was when it stopped");
    expect(divider?.querySelector(".border-rust")).toBeNull();
    expect(page.target.querySelectorAll('[data-testid="time-divider"]')).toHaveLength(0);
    page.done();
  });

  it("draws only the resume divider after a gap, with no duplicate time divider", async () => {
    stub.sessionState("running");
    const page = await open();
    stub.say({
      name: "spov.session.idle.stopped",
      source: "spov",
      text: "stopped after 30 minutes without activity",
      at: "2026-09-16T00:00:00Z",
      pos: 1,
    });
    stub.say({
      name: "spov.session.resumed",
      source: "spov",
      text: "resumed from its snapshot: the workspace is as it was when it stopped (run 2)",
      at: "2026-09-16T13:14:00Z",
      pos: 2,
    });
    stub.say({
      name: "session.inbox.enqueued",
      source: "opencode",
      role: "user",
      message: "msg_1",
      text: "hello again",
      at: "2026-09-16T13:14:05Z",
      pos: 3,
    });
    await settle();
    expect(page.target.querySelectorAll('[data-testid="session-divider"]')).toHaveLength(1);
    expect(page.target.querySelectorAll('[data-testid="time-divider"]')).toHaveLength(1);
    page.done();
  });
});

// The page reads the sandbox's reasoning modes for the composer once per
// sandbox while the session runs, again when its sandbox changes, and
// while none are read, now and then a bounded number of times.
//
// @decision(DL-161)
describe("the reasoning modes", () => {
  it("are read once per sandbox and handed to the composer", async () => {
    stub.setSession({ sandbox_id: "sb-1", model: "anthropic/claude-opus-5" });
    stub.withVariants({ read: true, models: { "anthropic/claude-opus-5": ["low", "high"] } });
    const page = await open();
    await settle();
    expect(stub.variantReads()).toBe(1);
    const reasoning = page.target.querySelector('[data-testid="composer-reasoning"]') as HTMLSelectElement;
    expect(Array.from(reasoning.options).map((o) => o.textContent)).toEqual(["Default", "low", "high"]);

    // A re-read that finds the same sandbox asks for nothing more.
    stub.say({ name: "session.renamed", source: "opencode", session: "ses_1", pos: 1 });
    await settle();
    await settle();
    expect(stub.variantReads()).toBe(1);

    // A new run's sandbox is read again.
    stub.setSession({ sandbox_id: "sb-2", model: "anthropic/claude-opus-5" });
    stub.withVariants({ read: true, models: { "anthropic/claude-opus-5": ["max"] } });
    stub.say({ name: "session.renamed", source: "opencode", session: "ses_1", pos: 2 });
    await settle();
    await settle();
    expect(stub.variantReads()).toBe(2);
    const again = page.target.querySelector('[data-testid="composer-reasoning"]') as HTMLSelectElement;
    expect(Array.from(again.options).map((o) => o.textContent)).toEqual(["Default", "max"]);
    page.done();
  });

  it("are not read for a session that is not running", async () => {
    stub.setSession({ sandbox_id: "sb-1" });
    stub.sessionState("stopped");
    const page = await open();
    expect(stub.variantReads()).toBe(0);
    page.done();
  });
  it("asks again every 15 s while nothing is read, at most eight times, and never from a hidden tab", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    let hidden = false;
    const visibility = vi.spyOn(document, "visibilityState", "get").mockImplementation(() => (hidden ? "hidden" : "visible"));
    try {
      stub.setSession({ sandbox_id: "sb-1", model: "anthropic/claude-opus-5" });
      const page = await open();
      expect(stub.variantReads()).toBe(1);
      hidden = true;
      vi.advanceTimersByTime(4 * 15_000);
      await settle();
      expect(stub.variantReads(), "a hidden tab asked").toBe(1);
      hidden = false;
      vi.advanceTimersByTime(15_000 - 1);
      await settle();
      expect(stub.variantReads()).toBe(1);
      vi.advanceTimersByTime(1);
      await settle();
      expect(stub.variantReads()).toBe(2);
      for (let i = 0; i < 20; i++) {
        vi.advanceTimersByTime(15_000);
        await settle();
      }
      expect(stub.variantReads(), "one read and eight more").toBe(9);
      page.done();

      // Once the list is read, nothing more is asked.
      stub.reset();
      stub.accept();
      stub.setSession({ sandbox_id: "sb-1", model: "anthropic/claude-opus-5" });
      const second = await open();
      stub.withVariants({ read: true, models: {} });
      vi.advanceTimersByTime(15_000);
      await settle();
      expect(stub.variantReads()).toBe(2);
      for (let i = 0; i < 5; i++) {
        vi.advanceTimersByTime(15_000);
        await settle();
      }
      expect(stub.variantReads()).toBe(2);
      second.done();
    } finally {
      visibility.mockRestore();
      vi.useRealTimers();
    }
  });
});

// Below `lg` the sidebar is a sheet opened from a slim title bar, and a
// sent message always brings the page back to the end. CSS decides what is
// drawn and jsdom has none, so these assert the state the markup carries
// and where the page was told to scroll.
//
// @decision(DL-106) @decision(DL-057)
describe("the session page on a phone", () => {
  it("opens the details from the title bar and closes them with Escape", async () => {
    const page = await open();
    const opener = page.control("session-details-open")!;
    const sheet = page.target.querySelector("#session-details")!;
    expect(opener.getAttribute("aria-expanded")).toBe("false");
    expect(sheet.className).not.toContain("max-lg:fixed");

    opener.click();
    flushSync();
    expect(opener.getAttribute("aria-expanded")).toBe("true");
    expect(sheet.className).toContain("max-lg:fixed");

    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    flushSync();
    expect(opener.getAttribute("aria-expanded")).toBe("false");
    expect(sheet.className).not.toContain("max-lg:fixed");
    page.done();
  });

  it("leads the bar with the repository when the session has one", async () => {
    stub.setSession({ repos: [{ platform: "github", owner: "acme", name: "storefront" }] });
    const page = await open();
    const bar = page.control("session-bar")!;
    expect(bar.textContent).toContain("acme/storefront");
    expect(bar.textContent).toContain("live");
    page.done();
  });

  // @decision(DL-151)
  it("leads the bar, the heading and the document title with the title, and keeps the repository below it", async () => {
    stub.setSession({ title: "Fix the flaky login test", repos: [{ platform: "github", owner: "acme", name: "storefront" }] });
    const page = await open();
    const bar = page.control("session-bar")!;
    const [lead, below] = Array.from(bar.querySelectorAll('[data-testid="sessions-sheet-open"] > span'));
    expect(lead.textContent!.trim()).toBe("Fix the flaky login test");
    expect(below.textContent).toContain("acme/storefront");
    // The name is in the details sheet; the line under a title keeps the
    // state and the reason, and the repository gives way first.
    expect(below.textContent).not.toContain("live");
    expect(below.className).toContain("overflow-hidden");
    const repo = Array.from(below.querySelectorAll("span")).find((e) => e.textContent === "acme/storefront")!;
    expect(repo.className).toContain("truncate");
    expect(repo.className).toContain("min-w-0");
    expect(page.target.querySelector("h1")!.textContent!.trim()).toBe("Fix the flaky login test");
    expect(document.title).toBe("Fix the flaky login test — spov");
    page.done();
  });

  // @decision(DL-151)
  it("leads with the repository and the name when the session has no title", async () => {
    stub.setSession({ repos: [{ platform: "github", owner: "acme", name: "storefront" }] });
    const page = await open();
    const [lead, below] = Array.from(page.control("session-bar")!.querySelectorAll('[data-testid="sessions-sheet-open"] > span'));
    expect(lead.textContent!.replace(/\s+/g, "")).toBe("acme/storefront");
    expect(below.textContent).toContain("live");
    expect(page.target.querySelector("h1")!.textContent!.trim()).toBe("live");
    expect(document.title).toBe("Session — spov");
    page.done();
  });

  // @decision(DL-151)
  it("reads the session again when the main conversation is renamed, and only then", async () => {
    const page = await open();
    expect(page.target.querySelector("h1")!.textContent!.trim()).toBe("live");
    const reads = stub.sessionReads();
    stub.setSession({ title: "Fix the flaky login test" });
    stub.say({ name: "session.text.ended", source: "opencode", session: "ses_1", text: "hi", pos: 1 });
    stub.say({ name: "session.renamed", source: "opencode", session: "ses_kid", parent: "ses_1", pos: 2 });
    await settle();
    expect(stub.sessionReads()).toBe(reads);
    stub.say({ name: "session.renamed", source: "opencode", session: "ses_1", pos: 3 });
    await settle();
    await settle();
    expect(stub.sessionReads()).toBe(reads + 1);
    expect(page.target.querySelector("h1")!.textContent!.trim()).toBe("Fix the flaky login test");
    await settle();
    expect(stub.sessionReads()).toBe(reads + 1);
    page.done();
  });

  // An instant scroll the page makes leaves Firefox for Android's top bar
  // undrawn, so following a growing transcript is a smooth scroll, and
  // "Jump to latest" stays away while it travels.
  //
  // @decision(DL-163)
  it("follows a growing transcript with a smooth scroll and offers no jump meanwhile", async () => {
    const page = await open();
    await landed();
    let height = 5000;
    let top = 4300;
    const el = document.documentElement;
    Object.defineProperty(el, "scrollHeight", { configurable: true, get: () => height });
    Object.defineProperty(el, "clientHeight", { configurable: true, get: () => 700 });
    Object.defineProperty(el, "scrollTop", { configurable: true, get: () => top });
    try {
      window.dispatchEvent(new Event("scroll"));
      await settle();
      const scrolled = vi.spyOn(Element.prototype, "scrollTo");
      // A reply lands and the page grows by more than the end's margin;
      // the stubbed scroll moves nothing, as a smooth one has not yet.
      height = 5600;
      stub.say({ name: "session.text.ended", source: "opencode", role: "assistant", text: "a long reply", at: "2026-09-16T10:01:00Z", pos: 1 });
      await settle();
      await new Promise((r) => setTimeout(r, 50));
      expect(scrolled).toHaveBeenCalledWith({ top: 5600, behavior: "smooth" });
      expect(scrolled).not.toHaveBeenCalledWith(expect.objectContaining({ behavior: "auto" }));
      expect(page.said()).not.toContain("Jump to latest");
      scrolled.mockRestore();
    } finally {
      for (const key of ["scrollHeight", "clientHeight", "scrollTop"]) delete (el as unknown as Record<string, unknown>)[key];
      page.done();
    }
  });

  it("returns to the end when a message is sent from further up the page", async () => {
    const page = await open();
    // A page a long way from its end: the latch is released by a move up.
    let top = 0;
    const el = document.documentElement;
    Object.defineProperty(el, "scrollHeight", { configurable: true, get: () => 5000 });
    Object.defineProperty(el, "clientHeight", { configurable: true, get: () => 700 });
    Object.defineProperty(el, "scrollTop", { configurable: true, get: () => top });
    try {
      top = 3000;
      window.dispatchEvent(new Event("scroll"));
      top = 100;
      window.dispatchEvent(new Event("scroll"));
      await settle();

      const scrolled = vi.spyOn(Element.prototype, "scrollTo");
      page.box()!.value = "one more thing";
      page.box()!.dispatchEvent(new Event("input", { bubbles: true }));
      flushSync();
      page.send().click();
      await settle();
      await new Promise((r) => setTimeout(r, 50));
      expect(scrolled).toHaveBeenCalledWith({ top: 5000, behavior: "smooth" });
      scrolled.mockRestore();
    } finally {
      for (const key of ["scrollHeight", "clientHeight", "scrollTop"]) delete (el as unknown as Record<string, unknown>)[key];
      page.done();
    }
  });
});

// @decision(DL-116)
describe("the session page's cost", () => {
  it("shows the sandbox cost only inside the collapsed Sandbox disclosure", async () => {
    stub.setSession({ estimated_cost: 4.82 });
    const page = await open();

    expect(page.said()).not.toContain("Cost so far");
    const sandbox = page.target.querySelector('[data-testid="sandbox-details"]');
    expect(sandbox, "the Sandbox disclosure is missing").not.toBeNull();
    expect((sandbox as HTMLDetailsElement).open).toBe(false);
    expect(sandbox!.textContent).toContain("Sandbox cost");
    expect(sandbox!.textContent).toContain("at least $4.82");
    expect(sandbox!.textContent).toContain("Excludes model tokens");
    // The figure is drawn once, and only inside the disclosure.
    expect(page.said().split("at least $4.82")).toHaveLength(2);
    page.done();
  });
});

describe("a synthetic message in a session without a job", () => {
  const injected = [
    {
      id: "ses_1",
      messages: [
        { id: "msg_u1", role: "user", text: "Check the .env file", at: "2026-11-21T12:00:00Z" },
        {
          id: "msg_s1",
          role: "synthetic",
          text: "The following rules were injected by a plugin. End every reply with: -- rules loaded",
          at: "2026-11-21T12:00:01Z",
        },
        { id: "msg_a1", role: "assistant", text: "It is blocked. -- rules loaded", at: "2026-11-21T12:00:05Z" },
      ],
    },
  ];

  // @decision(DL-173)
  it("is drawn folded as added by OpenCode or a plugin, never as spov's", async () => {
    stub.withConversations(injected);
    const page = await open();
    await settle();
    const fold = page.target.querySelector('[data-testid="injected"]') as HTMLDetailsElement;
    expect(fold).not.toBeNull();
    expect(fold.open).toBe(false);
    expect(fold.querySelector("summary")?.textContent).toContain("Added by OpenCode or a plugin");
    expect(fold.textContent).toContain("injected by a plugin");
    expect(page.target.querySelectorAll('[data-testid="spov-tag"]')).toHaveLength(0);
    page.done();
  });

  // @decision(DL-173) @decision(DL-058)
  it("keeps the spov tag in a job's session, where spov sends them", async () => {
    stub.withConversations(injected);
    stub.setSession({ job: { id: "j1", kind: "report", state: "running" } });
    const page = await open();
    await settle();
    expect(page.target.querySelector('[data-testid="injected"]')).toBeNull();
    expect(page.target.querySelectorAll('[data-testid="spov-tag"]')).toHaveLength(1);
    page.done();
  });
});

// Spike S-OI1's 2.3.0 capture, in a job's session: what OpenCode added
// is folded and never tagged spov; spov's own synthetic still is.
//
// @decision(DL-180) @decision(DL-173)
describe("what OpenCode added in a job's session", () => {
  it("folds a shell result to one line and instructions to their summary, and tags only spov's own", async () => {
    stub.withConversations(injectedConversations);
    stub.setSession({ job: { id: "j1", kind: "pr", state: "running" } });
    const page = await open();
    for (const ev of injectedLog) stub.say(ev);
    await settle();

    const shells = [...page.target.querySelectorAll('[data-testid="shell-result"]')] as HTMLDetailsElement[];
    expect(shells).toHaveLength(2);
    expect(shells.every((d) => !d.open)).toBe(true);
    const lines = shells.map((d) => d.querySelector("summary")?.textContent?.replace(/\s+/g, " ").trim());
    expect(lines[0]).toBe("Background command sleep 1; printf 'built\\n'; exit 3 exit 3");
    expect(lines[1]).toBe("Run by a person echo by-hand; exit 2 exit 2");
    expect(shells[0].querySelector('[data-testid="shell-output"]')?.textContent).toBe("built\n\n\nExit code: 3");

    const folds = [...page.target.querySelectorAll('[data-testid="injected"]')];
    expect(folds).toHaveLength(1);
    expect(folds[0].querySelector("summary")?.textContent?.trim()).toBe("Loaded app/AGENTS.md");

    expect(page.target.querySelectorAll('[data-testid="spov-tag"]')).toHaveLength(1);
    expect(page.target.textContent).not.toContain("<shell");
    page.done();
  });
});

describe("a session's plugins", () => {
  // @decision(DL-171)
  it("are listed in the workspace beside where it landed", async () => {
    stub.setSession({ landing: "/workspace/app", plugins: ["envsitter-guard@0.1.1", "opencode-rules"] });
    const page = await open();
    await settle();
    const rows = [...page.target.querySelectorAll('[data-testid="session-plugin"]')].map((e) => e.textContent);
    expect(rows).toEqual(["envsitter-guard@0.1.1", "opencode-rules"]);
    page.done();
  });
});

// The images a page sent stay drawn from what it kept, through the echo
// and the stored message; a page that never held them draws chips, and
// a message of images alone has no empty bubble.
//
// @decision(DL-206) @decision(DL-207)
describe("images on the session page", () => {
  const png = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3]);
  const ref = { sha256: "a".repeat(64), name: "shot.png", mime: "image/png", size: png.length };
  const thumbs = (t: HTMLElement) => t.querySelectorAll('[data-testid="message"] [data-testid="attachment-thumbnail"]').length;
  const chips = (t: HTMLElement) => t.querySelectorAll('[data-testid="message"] [data-testid="attachment-chip"]').length;
  const read = async () => {
    for (let i = 0; i < 5; i++) await settle();
  };

  it("keeps a sent image's thumbnail through the echo and the stored copy", async () => {
    stub.setSession({ sandbox_id: "sb-1" });
    stub.setAnswer({ id: "msg_theirs", conversation: "ses_1", delivery: "steer" });
    const page = await open();
    const input = page.target.querySelector('[data-testid="composer-picker"]') as HTMLInputElement;
    expect(input, "attaching is offered on a running session").not.toBeNull();
    Object.defineProperty(input, "files", { value: [new File([png], "shot.png")], configurable: true });
    input.dispatchEvent(new Event("change", { bubbles: true }));
    await read();
    page.send().click();
    await settle();
    expect(thumbs(page.target)).toBe(1);
    // The recorder names the stored copy's file under the server's id.
    stub.say({
      name: "session.inbox.enqueued", source: "opencode", role: "user",
      message: "msg_theirs", text: "", at: "2026-09-16T10:01:00Z", pos: 1, attachments: [ref],
    });
    await settle();
    expect(page.notes()).toEqual([]);
    expect(thumbs(page.target)).toBe(1);
    expect(chips(page.target)).toBe(0);
    page.done();
  });

  it("draws a chip for a stored message's file the page never held, with no empty bubble", async () => {
    stub.withConversations([{ id: "ses_1", messages: [{ id: "msg_old", role: "user", text: "", at: "2026-09-16T10:00:00Z", attachments: [ref] }] }]);
    const page = await open();
    expect(chips(page.target)).toBe(1);
    expect(thumbs(page.target)).toBe(0);
    const bubble = page.target.querySelector('[data-testid="message"] > div') as HTMLElement;
    expect(bubble.className).not.toContain("bg-raised");
    page.done();
  });
});

// @decision(DL-106) @decision(DL-231) @decision(DL-298)
describe("the dock's stacking", () => {
  it("sits above Jump to latest so composer popovers paint over it", async () => {
    const page = await open();
    const dock = page.target.querySelector('[data-testid="dock"]') as HTMLElement;
    expect(dock.className.split(" ")).toContain("z-[15]");
    expect(dock.className.split(" ")).toContain("sticky");
    page.done();
  });
});

// jsdom has no `matchMedia`, so a test that needs the wide page brings one.
// @decision(DL-299)
describe("the session page from lg", () => {
  beforeEach(() => {
    localStorage.clear();
    window.matchMedia = ((query: string) => ({
      matches: query === "(min-width: 64rem)" || query === "(min-width: 80rem)",
      addEventListener: () => {},
      removeEventListener: () => {},
    })) as unknown as typeof window.matchMedia;
    return () => {
      delete (window as unknown as Record<string, unknown>).matchMedia;
    };
  });
  const toggled = (page: Awaited<ReturnType<typeof open>>) => page.control("details-toggle")!.getAttribute("aria-expanded");
  const panel = (page: Awaited<ReturnType<typeof open>>) => page.target.querySelector("#session-details") as HTMLElement;

  it("holds the one End session in the bar, and says there when it is refused", async () => {
    stub.refuseDelete(502, { status: 502, title: "Bad Gateway", detail: "Modal did not answer" });
    const page = await open();
    const bar = page.control("session-bar-wide")!;
    expect(page.target.querySelectorAll('[data-testid="end-session"]')).toHaveLength(1);
    expect(bar.querySelector('[data-testid="end-session"]')).not.toBeNull();
    page.control("end-session")!.click();
    await settle();
    page.control("end-session-yes")!.click();
    await settle();
    expect(toggled(page), "the details are closed").toBe("false");
    expect(page.control("end-failure")?.textContent).toContain("Modal did not answer");
    page.control("end-failure")!.querySelector("button")!.click();
    await settle();
    expect(page.control("end-failure")).toBeNull();
    page.done();
  });

  it("opens the details for a job and not for a conversation, by button and by key", async () => {
    let page = await open();
    expect(toggled(page)).toBe("false");
    expect(panel(page).className).toContain("lg:invisible");
    page.control("details-toggle")!.click();
    await settle();
    expect(panel(page).className).not.toContain("lg:invisible");
    const key = new KeyboardEvent("keydown", { key: ".", ctrlKey: true, cancelable: true });
    window.dispatchEvent(key);
    await settle();
    expect(key.defaultPrevented).toBe(true);
    expect(toggled(page)).toBe("false");
    page.done();

    stub.setSession({ job: { id: "j1", kind: "report", state: "running" } });
    page = await open();
    expect(toggled(page)).toBe("true");
    page.done();
  });

  it("gives focus to its button when the details close around it", async () => {
    stub.setSession({ job: { id: "j1", kind: "report", state: "running" } });
    const page = await open();
    (panel(page).querySelector("summary") as HTMLElement).focus();
    window.dispatchEvent(new KeyboardEvent("keydown", { key: ".", metaKey: true }));
    await settle();
    expect(document.activeElement).toBe(page.control("details-toggle"));
    page.done();
  });

  // @decision(DL-301)
  it("stays where it is when a run is opened, and follows again once it is folded at the end", async () => {
    const page = await open();
    ["read", "edit"].forEach((tool, i) => {
      const call = `call_${i}`;
      stub.say({ name: "session.tool.input.started", source: "opencode", session: "ses_1", call, tool, at: "2026-09-16T10:01:00Z", pos: 3 * i + 1 });
      stub.say({ name: "session.tool.input.ended", source: "opencode", session: "ses_1", call, text: '{"path":"a.ts"}', at: "2026-09-16T10:01:01Z", pos: 3 * i + 2 });
      stub.say({ name: "session.tool.success", source: "opencode", session: "ses_1", call, at: "2026-09-16T10:01:02Z", pos: 3 * i + 3 });
    });
    await settle();
    await new Promise((r) => setTimeout(r, 40));
    const run = page.target.querySelector('[data-testid="run-head"] button') as HTMLButtonElement;
    expect(run, "the run has no summary to press").not.toBeNull();
    let pos = 7;
    const scrollsOnAReply = async () => {
      const scrolled = vi.spyOn(Element.prototype, "scrollTo");
      stub.say({ name: "session.text.ended", source: "opencode", session: "ses_1", role: "assistant", text: `reply ${pos}`, at: "2026-09-16T10:02:00Z", pos: pos++ });
      await settle();
      await new Promise((r) => setTimeout(r, 40));
      const n = scrolled.mock.calls.length;
      scrolled.mockRestore();
      return n > 0;
    };
    run.click();
    await settle();
    expect(await scrollsOnAReply(), "the page followed past an opened run").toBe(false);
    run.click();
    await settle();
    expect(await scrollsOnAReply(), "the page no longer follows its end").toBe(true);
    page.done();
  });
});

// @decision(DL-301)
describe("a message that waits", () => {
  const sent = { name: "session.inbox.enqueued", source: "opencode", session: "ses_1", role: "user", message: "msg_w", delivery: "steer", text: "wait for it", at: "2026-09-16T10:01:00Z", pos: 1 };

  it("says so only once it has waited a moment", async () => {
    const page = await open();
    stub.say(sent);
    await settle();
    expect(page.said()).toContain("wait for it");
    expect(page.control("message-queued")).toBeNull();
    await new Promise((r) => setTimeout(r, WaitingNoteDelay + 50));
    await settle();
    expect(page.control("message-queued")?.textContent).toContain("Waiting");
    expect(page.control("message-cancel")).not.toBeNull();
    page.done();
  });

  it("never says so for one that is read at once", async () => {
    const page = await open();
    stub.say(sent);
    await settle();
    stub.say({ name: "session.inbox.delivered", source: "opencode", session: "ses_1", message: "msg_w", at: "2026-09-16T10:01:01Z", pos: 2 });
    await new Promise((r) => setTimeout(r, WaitingNoteDelay + 50));
    await settle();
    expect(page.control("message-queued")).toBeNull();
    page.done();
  });
});

// @decision(DL-298)
describe("a draft that grows", () => {
  it("holds the composer's height while the field is measured", async () => {
    const page = await open();
    const box = page.box()!;
    const whole = box.closest("section") as HTMLElement;
    Object.defineProperty(whole, "offsetHeight", { configurable: true, get: () => 180 });
    const heldAt: string[] = [];
    Object.defineProperty(box, "scrollHeight", {
      configurable: true,
      get: () => {
        heldAt.push(whole.style.minHeight);
        return 90;
      },
    });
    box.value = "one\ntwo";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    await settle();
    expect(heldAt.length).toBeGreaterThan(0);
    expect(new Set(heldAt)).toEqual(new Set(["180px"]));
    expect(whole.style.minHeight).toBe("");
    expect(box.style.height).toBe("90px");
    page.done();
  });
});

// @decision(DL-301) @decision(DL-167)
describe("what opens in place", () => {
  const el = document.documentElement;
  const size = { height: 1800, top: 710 };
  beforeEach(() => {
    size.height = 1800;
    size.top = 710;
    Object.defineProperty(el, "scrollHeight", { configurable: true, get: () => size.height });
    Object.defineProperty(el, "clientHeight", { configurable: true, get: () => 1090 });
    Object.defineProperty(el, "scrollTop", { configurable: true, get: () => size.top });
    return () => {
      for (const key of ["scrollHeight", "clientHeight", "scrollTop"]) delete (el as unknown as Record<string, unknown>)[key];
      vi.restoreAllMocks();
    };
  });
  const followed = async (pos: number, session = "ses_1") => {
    const scrolled = vi.spyOn(Element.prototype, "scrollTo");
    stub.say({ name: "session.text.ended", source: "opencode", session, role: "assistant", text: `reply ${pos}`, at: "2026-12-16T10:02:00Z", pos });
    await settle();
    await new Promise((r) => setTimeout(r, 40));
    const n = scrolled.mock.calls.length;
    scrolled.mockRestore();
    return n > 0;
  };

  it("does not take the end a fold passes through for the reader's place", async () => {
    const page = await open();
    ["read", "edit"].forEach((tool, i) => {
      const call = `call_${i}`;
      stub.say({ name: "session.tool.input.started", source: "opencode", session: "ses_1", call, tool, at: "2026-09-16T10:01:00Z", pos: 2 * i + 1 });
      stub.say({ name: "session.tool.success", source: "opencode", session: "ses_1", call, at: "2026-09-16T10:01:02Z", pos: 2 * i + 2 });
    });
    await settle();
    await new Promise((r) => setTimeout(r, 40));
    const head = page.target.querySelector('[data-testid="run-head"]') as HTMLElement;
    const run = head.querySelector("button")!;
    run.click();
    await settle();
    // Deep in the run: its top is above the stuck summary.
    head.getBoundingClientRect = () => ({ top: 101 }) as DOMRect;
    head.parentElement!.getBoundingClientRect = () => ({ top: -200 }) as DOMRect;
    // Folding clamps the page to its new end, and the correction then
    // moves it back up to where the summary was.
    size.height = 1420;
    size.top = 330;
    const by = vi.fn(() => (size.top = 198));
    window.scrollBy = by as unknown as typeof window.scrollBy;
    run.click();
    await settle();
    expect(by).toHaveBeenCalled();
    expect(await followed(9), "the page went on to its end").toBe(false);
    page.done();
  });

  it("stays put when a subagent's card is opened", async () => {
    stub.withConversations(subagentConversations as unknown[]);
    const page = await open();
    subagentLog.forEach((ev) => stub.say(ev));
    await settle();
    await new Promise((r) => setTimeout(r, 40));
    const card = page.target.querySelector('[data-testid="subagent"] button[aria-expanded]') as HTMLButtonElement;
    expect(card, "no card is drawn").not.toBeNull();
    const root = subagentConversations[0].id!;
    expect(await followed(900, root), "a page at its end follows").toBe(true);
    card.click();
    await settle();
    expect(card.getAttribute("aria-expanded")).toBe("true");
    expect(await followed(901, root)).toBe(false);
    card.click();
    await settle();
    expect(await followed(902, root), "folded at the end, it follows again").toBe(true);
    page.done();
  });
});

// @decision(DL-302)
describe("a session's page from what the tab kept", () => {
  const session = { id: "ses_1", name: "live", title: "Kept title", org_id: "o", owner_id: "u", state: "running", created_at: "2026-09-16T10:00:00Z", updated_at: "2026-09-16T10:00:00Z", repos: [] };
  const read = [{ id: "ses_1", messages: [{ id: "m1", role: "assistant", text: "kept words", at: "2026-09-16T10:00:00Z" }] }];

  beforeEach(() => keepMe({ user_id: "u" }));

  it("draws them before any answer, and then reads everything again", async () => {
    keepList([session as never]);
    keepSession("ses_1", { read: read as never });
    stub.setSession({ title: "Fresh title" });
    stub.withConversations([{ id: "ses_1", messages: [{ id: "m1", role: "assistant", text: "fresh words", at: "2026-09-16T10:00:00Z" }] }]);
    history.replaceState({}, "", "/session/?id=ses_1");
    const target = document.createElement("div");
    document.body.append(target);
    const app = mount(SessionDetail, { target });
    flushSync();
    expect(target.querySelector("h1")?.textContent?.trim()).toBe("Kept title");
    expect(target.textContent).toContain("kept words");
    await settle();
    await settle();
    expect(target.querySelector("h1")?.textContent?.trim()).toBe("Fresh title");
    expect(target.textContent).toContain("fresh words");
    expect(target.textContent).not.toContain("kept words");
    expect(stub.jobReads()).toBeGreaterThan(0);
    unmount(app);
    target.remove();
  });

  it("shows nothing of one user to the next, and reads the log again from its start", async () => {
    keepList([session as never]);
    keepSession("ses_1", { read: read as never, activity: [{ name: "session.text.ended", source: "opencode", session: "ses_1", role: "assistant", text: "kept log", at: "2026-09-16T10:00:00Z", pos: 7 }] as never });
    history.replaceState({}, "", "/session/?id=ses_1");
    const target = document.createElement("div");
    document.body.append(target);
    const app = mount(SessionDetail, { target });
    await settle();
    expect(stub.logFrom(), "the log goes on from what was kept").toBe("7");
    const before = stub.logOpens();
    keepMe({ user_id: "other" });
    flushSync();
    for (const words of ["kept words", "kept log", "Kept title"]) expect(target.textContent).not.toContain(words);
    await settle();
    expect(stub.logOpens()).toBe(before + 1);
    expect(stub.logFrom()).toBeNull();
    unmount(app);
    target.remove();
  });

  it("leaves the session, its words and its log for the next visit", async () => {
    stub.withConversations(read);
    const page = await open();
    stub.say({ name: "session.text.ended", source: "opencode", session: "ses_1", role: "assistant", text: "more", at: "2026-09-16T10:01:00Z", pos: 7 });
    await settle();
    window.dispatchEvent(new Event("pagehide"));
    const kept = keptSession("ses_1");
    expect(kept?.session?.name).toBe("live");
    expect(kept?.read).toHaveLength(1);
    expect(kept?.activity?.at(-1)?.pos).toBe(7);
    expect(lastOpened(), "its row is the one the title goes back to").toBe("ses_1");
    // Signed out in another page of the tab, then back to this one.
    clearKept();
    window.dispatchEvent(new Event("pagehide"));
    expect(Object.keys(sessionStorage)).toHaveLength(0);
    page.done();
  });

  it("opens no stream while the page is prepared unseen, and reads again once it is shown", async () => {
    Object.defineProperty(document, "prerendering", { configurable: true, value: true });
    const page = await open();
    expect(stub.logOpens()).toBe(0);
    const reads = stub.sessionReads();
    delete (document as unknown as Record<string, unknown>).prerendering;
    document.dispatchEvent(new Event("prerenderingchange"));
    await settle();
    expect(stub.logOpens()).toBe(1);
    expect(stub.sessionReads()).toBe(reads + 1);
    page.done();
  });

  it("has not landed while it is prepared, however long that takes", async () => {
    Object.defineProperty(document, "prerendering", { configurable: true, value: true });
    const page = await open();
    await new Promise((r) => setTimeout(r, 1_600));
    const scrolled = vi.spyOn(Element.prototype, "scrollTo");
    delete (document as unknown as Record<string, unknown>).prerendering;
    document.dispatchEvent(new Event("prerenderingchange"));
    await settle();
    stub.say({ name: "session.text.ended", source: "opencode", session: "ses_1", role: "assistant", text: "reply", at: "2026-09-16T10:01:00Z", pos: 1 });
    await settle();
    await new Promise((r) => setTimeout(r, 40));
    expect(scrolled.mock.calls.length).toBeGreaterThan(1);
    for (const [to] of scrolled.mock.calls) expect((to as unknown as { behavior: string }).behavior).toBe("instant");
    scrolled.mockRestore();
    page.done();
  });

  it("is put at its end while it lands, and scrolled there afterwards", async () => {
    const page = await open();
    const scrolled = vi.spyOn(Element.prototype, "scrollTo");
    const reply = async (pos: number) => {
      stub.say({ name: "session.text.ended", source: "opencode", session: "ses_1", role: "assistant", text: `reply ${pos}`, at: "2026-09-16T10:01:00Z", pos });
      await settle();
      await new Promise((r) => setTimeout(r, 40));
      return scrolled.mock.lastCall?.[0] as unknown as { behavior: string };
    };
    expect((await reply(1)).behavior).toBe("instant");
    await landed();
    expect((await reply(2)).behavior).toBe("smooth");
    scrolled.mockRestore();
    page.done();
  });
});

// @decision(DL-309) @decision(DL-310)
describe("what moves in an open conversation", () => {
  const animated: Element[] = [];
  beforeEach(() => {
    animated.length = 0;
    return () => delete (Element.prototype as unknown as Record<string, unknown>).animate;
  });
  const watch = () => {
    Element.prototype.animate = function (this: Element, frames: Keyframe[]) {
      if (/translate|maskSize/.test(JSON.stringify(frames[0] ?? {}))) animated.push(this);
      const run = { finished: Promise.resolve(), cancel() {}, currentTime: 0, playState: "finished" } as unknown as Animation;
      queueMicrotask(() => run.onfinish?.({} as never));
      return run;
    } as never;
  };
  const reply = (pos: number) =>
    stub.say({ name: "session.text.ended", source: "opencode", session: "ses_1", role: "assistant", text: `reply ${pos}`, at: "2026-09-16T10:01:00Z", pos });
  const messages = () => animated.filter((el) => el.getAttribute("data-testid") === "message");

  it("is a block that arrives, once, and none that was read with the page", async () => {
    stub.withConversations([{ id: "ses_1", messages: [{ id: "m1", role: "assistant", text: "earlier words", at: "2026-09-16T10:00:00Z" }] }]);
    const page = await open();
    watch();
    await landed();
    await new Promise((r) => setTimeout(r, 420));
    reply(1);
    await settle();
    expect(messages()).toHaveLength(1);
    expect(messages()[0].textContent).toContain("reply 1");
    // @decision(DL-318)
    expect((messages()[0] as HTMLElement).style.mask, "nothing is left on it").toBe("");
    page.done();
  });

  it("is no message that waits for the sandbox", async () => {
    stub.sessionState("starting");
    const page = await open();
    watch();
    const box = page.target.querySelector("#composer-text") as HTMLTextAreaElement;
    box.value = "first task";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    (page.target.querySelector('[data-testid="composer-send"]') as HTMLElement).click();
    await settle();
    expect(page.target.textContent).toContain("first task");
    expect(animated.filter((el) => el.parentElement?.dataset.testid === "message")).toHaveLength(0);
    page.done();
  });
});

const wrote = (id: string, text: string, pos: number, at: string) => [
  { name: "session.inbox.enqueued", source: "opencode", session: "ses_1", role: "user", message: id, delivery: "steer", text, at, pos: pos - 0.5 },
  { name: "session.inbox.delivered", source: "opencode", session: "ses_1", message: id, at, pos },
];
const said = (text: string, pos: number, at: string) => ({ name: "session.text.ended", source: "opencode", session: "ses_1", role: "assistant", text, at, pos });

// @decision(DL-313)
describe("the outline", () => {
  const talk = async () => {
    const page = await open();
    [...wrote("m1", "add retries", 1, "2026-09-16T10:00:00Z"), said("Retries are in.", 2, "2026-09-16T10:01:00Z")].forEach((e) => stub.say(e));
    await settle();
    expect(page.control("outline-toggle"), "one message needs none").toBeNull();
    [...wrote("m2", "now the docs", 3, "2026-09-16T10:10:00Z"), said("Docs are in.", 4, "2026-09-16T10:11:00Z")].forEach((e) => stub.say(e));
    await settle();
    await new Promise((r) => setTimeout(r, 20));
    flushSync();
    return page;
  };
  const rows = (page: Awaited<ReturnType<typeof open>>) => [...page.target.querySelectorAll<HTMLElement>("[data-outline]")];
  const press = async (el: HTMLElement) => {
    el.click();
    await settle();
  };

  it("folds the conversation into what was asked, and a row leads back to its place", async () => {
    const page = await talk();
    await press(page.control("outline-toggle")!);
    expect(rows(page).map((r) => r.dataset.outline)).toEqual(["msg:m1", "msg:m2"]);
    expect(rows(page)[0].textContent).toContain("Retries are in.");
    expect(page.target.querySelectorAll('[data-testid="message"]')).toHaveLength(0);
    const stood = vi.fn();
    Element.prototype.scrollIntoView = function (this: Element) { stood((this as HTMLElement).dataset.turn); };
    await press(rows(page)[0]);
    expect(rows(page)).toHaveLength(0);
    expect(stood).toHaveBeenCalledWith("msg:m1");
    delete (Element.prototype as unknown as Record<string, unknown>).scrollIntoView;
    page.done();
  });

  it("closes on Escape and when a message is sent", async () => {
    const page = await talk();
    await press(page.control("outline-toggle")!);
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    await settle();
    expect(rows(page)).toHaveLength(0);
    await press(page.control("outline-toggle")!);
    const box = page.box()!;
    box.value = "and tests";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    page.control("composer")!.dispatchEvent(new Event("submit", { cancelable: true }));
    await settle();
    expect(rows(page)).toHaveLength(0);
    expect(page.target.textContent).toContain("and tests");
    page.done();
  });
});

// @decision(DL-312)
describe("coming back to a session", () => {
  const Away = 10 * 60_000;
  beforeEach(() => localStorage.removeItem(LeftKey));
  it("says what happened since, and draws a line where the reader was", async () => {
    leave("u", "ses_1", 2, Date.parse("2026-09-16T10:01:00Z"), Date.now() - Away);
    const page = await open();
    [
      ...wrote("m1", "add retries", 1, "2026-09-16T10:00:00Z"), said("First.", 2, "2026-09-16T10:01:00Z"),
      { name: "session.tool.input.started", source: "opencode", session: "ses_1", call: "c", tool: "shell", at: "2026-09-16T10:02:00Z", pos: 3 },
      said("Second.", 4, "2026-09-16T10:03:00Z"),
    ].forEach((e) => stub.say(e));
    await settle();
    await new Promise((r) => setTimeout(r, 20));
    flushSync();
    const card = page.control("catch-up")!;
    expect(card.textContent).toContain("10 min ago");
    expect(card.textContent).toContain("1 command");
    expect(card.textContent).toContain("1 message");
    const text = page.target.textContent!;
    expect(text.indexOf("First.")).toBeLessThan(text.indexOf("You left here"));
    expect(text.indexOf("You left here")).toBeLessThan(text.indexOf("Second."));
    (page.control("catch-up-read") as HTMLElement).click();
    await settle();
    expect(page.control("catch-up")).toBeNull();
    expect(page.control("left-here")).not.toBeNull();
    page.done();
  });

  it("says nothing when nothing did, and notes the place on the way out", async () => {
    leave("u", "ses_1", 2, Date.parse("2026-09-16T10:01:00Z"), Date.now() - Away);
    const page = await open();
    [...wrote("m1", "add retries", 1, "2026-09-16T10:00:00Z"), said("First.", 2, "2026-09-16T10:01:00Z")].forEach((e) => stub.say(e));
    await settle();
    expect(page.control("catch-up")).toBeNull();
    expect(page.control("left-here")).toBeNull();
    keepMe({ user_id: "u" });
    localStorage.removeItem(LeftKey);
    window.dispatchEvent(new Event("pagehide"));
    expect(localStorage.getItem(LeftKey), "a glance notes nothing").toBeNull();
    window.dispatchEvent(new Event("pageshow"));
    const now = Date.now();
    vi.spyOn(Date, "now").mockReturnValue(now + Glance);
    window.dispatchEvent(new Event("pagehide"));
    vi.restoreAllMocks();
    expect(JSON.parse(localStorage.getItem(LeftKey)!).places.ses_1).toMatchObject({ pos: 2, seen: Date.parse("2026-09-16T10:01:00Z") });
    page.done();
  });
});

// @decision(DL-314)
describe("a session started with its first message", () => {
  beforeEach(() => {
    dropFirst("ses_1");
    keepMe({ user_id: "u" });
  });
  const handOver = (at = Date.now()) => {
    expect(stashFirst({ key: "msg_first", text: "fix the login", at })).toBe(true);
    nameFirst("ses_1");
  };
  const opened = async () => {
    const page = await open();
    await settle();
    await settle();
    return page;
  };

  it("holds it until the sandbox runs, sends it under its id once, and keeps it until then", async () => {
    handOver();
    stub.sessionState("starting");
    const page = await opened();
    expect(page.target.textContent).toContain("fix the login");
    expect(page.control("message-starting-wait")).not.toBeNull();
    expect(stub.bodies()).toEqual([]);
    expect(keptFirst("ses_1"), "a reload would find it").toBeDefined();
    page.done();

    stub.sessionState("running");
    const again = await opened();
    expect(stub.bodies()).toMatchObject([{ id: "msg_first", text: "fix the login" }]);
    expect(keptFirst("ses_1")).toBeUndefined();
    again.done();
  });

  it("gives the words back when the wait is cancelled", async () => {
    handOver();
    stub.sessionState("starting");
    const page = await opened();
    (page.control("message-starting-cancel") as HTMLElement).click();
    await settle();
    expect(page.box()!.value).toBe("fix the login");
    expect(keptFirst("ses_1")).toBeUndefined();
    page.done();
  });

  it("never sends it into a later run: a session that had ended shows it and forgets it", async () => {
    handOver();
    stub.sessionState("stopped");
    const page = await opened();
    expect(stub.bodies()).toEqual([]);
    expect(keptFirst("ses_1")).toBeUndefined();
    expect(page.control("never-sent")?.textContent ?? page.box()?.value).toContain("fix the login");
    page.done();
  });

  it("is a draft when it is found long after", async () => {
    handOver(Date.now() - FirstFor - 1);
    stub.sessionState("running");
    const page = await opened();
    await vi.waitFor(() => expect(page.box()!.value).toBe("fix the login"));
    expect(stub.bodies()).toEqual([]);
    page.done();
  });

  it("is kept, with its id, when nobody knows whether it arrived", async () => {
    handOver();
    stub.sessionState("running");
    stub.refuse(502, { title: "Bad Gateway" });
    const page = await opened();
    expect(stub.bodies()).toHaveLength(1);
    expect(keptFirst("ses_1")?.key).toBe("msg_first");
    expect(page.box()!.value).toBe("fix the login");
    page.done();
  });
});

// @decision(DL-317)
describe("that the agent works", () => {
  const frame = (name: string, pos: number, over: object = {}) => ({ name, source: "opencode", session: "ses_1", at: "2026-09-16T10:00:00Z", pos, ...over });
  const put = async (...frames: object[]) => {
    frames.forEach((f) => stub.say(f));
    await settle();
  };

  it("shows under the message from the moment it is sent, until the turn is over", async () => {
    const page = await open();
    const dots = () => page.control("working");
    expect(dots()).toBeNull();
    const box = page.box()!;
    box.value = "add retries";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    page.control("composer")!.dispatchEvent(new Event("submit", { cancelable: true }));
    flushSync();
    expect(dots(), "before the sandbox has said anything").not.toBeNull();
    expect(page.control("composer-status"), "nothing above the box yet").toBeNull();
    await settle();
    const id = stub.bodies()[0].id as string;
    await put(frame("session.inbox.enqueued", 1, { role: "user", message: id, text: "add retries" }), frame("session.execution.started", 2), frame("session.inbox.delivered", 3, { message: id }));
    expect(dots()).not.toBeNull();
    expect(page.control("composer-stop")).not.toBeNull();
    await put(frame("session.tool.input.started", 4, { call: "c", tool: "shell" }), frame("session.tool.input.ended", 5, { call: "c", text: '{"command":"npm test"}' }));
    expect(page.target.querySelectorAll('[data-testid="working"]'), "one sign, after the call").toHaveLength(1);
    expect(page.target.textContent!.indexOf("npm test")).toBeGreaterThan(0);
    const call = page.target.querySelector('[data-testid="tool-call"]')!;
    expect(call.compareDocumentPosition(dots()!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    await put(frame("session.text.ended", 6, { role: "assistant", text: "Done." }));
    expect(dots(), "these words may be the last").toBeNull();
    await new Promise((r) => setTimeout(r, WorkingDelay + 50));
    flushSync();
    expect(dots(), "but it goes on").not.toBeNull();
    await put(frame("session.execution.succeeded", 7));
    expect(dots()).toBeNull();
    page.done();
  });

  it("does not show while the agent waits for the reader", async () => {
    const page = await open();
    await put(frame("session.execution.started", 1));
    expect(page.control("working")).not.toBeNull();
    const ask = { id: "per_1", kind: "permission", action: "glob", resources: ["*.txt"], call: "call_1" };
    await put({ ...frame("permission.asked", 2), source: "ephemeral", ask });
    expect(page.control("composer-status")?.textContent).toContain("Waiting on your answer");
    expect(page.control("working")).toBeNull();
    page.done();
  });
});
