import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";

/**
 * The sessions page, mounted, for what it draws before it knows: the
 * list's shape only for a browser that was signed in last time, and no
 * count that nobody has counted.
 *
 * @decision(DL-300)
 */
const stub = vi.hoisted(() => {
  const encoder = new TextEncoder();
  let me: (r: Response) => void = () => {};
  let events: ReadableStreamDefaultController<Uint8Array> | undefined;
  const json = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
  globalThis.fetch = vi.fn(async (input: RequestInfo | URL) => {
    const path = new URL(input instanceof Request ? input.url : String(input)).pathname;
    if (path === "/api/v1/me") return new Promise<Response>((resolve) => (me = resolve));
    if (path === "/api/v1/sessions/events")
      return new Response(new ReadableStream<Uint8Array>({ start: (c) => void (events = c) }), {
        headers: { "content-type": "text/event-stream" },
      });
    return json({}, 404);
  }) as unknown as typeof globalThis.fetch;
  return {
    signedIn: () => me(json({ user_id: "u", quota: { max_concurrent_sessions: 3, max_concurrent_jobs: 2 } })),
    signedOut: () => me(json({ status: 401, title: "Unauthorized" }, 401)),
    list: (sessions: unknown[]) =>
      events!.enqueue(encoder.encode(`event: sessions\ndata: ${JSON.stringify({ at: "2026-12-31T10:00:00Z", sessions })}\n\n`)),
  };
});

import Sessions from "./Sessions.svelte";

const Key = "spov-signed-in";
beforeEach(() => localStorage.clear());

async function settle() {
  for (let i = 0; i < 60; i++) await Promise.resolve();
  await new Promise((r) => setTimeout(r, 0));
  for (let i = 0; i < 20; i++) await Promise.resolve();
  flushSync();
}
async function open() {
  const target = document.createElement("div");
  document.body.append(target);
  const app = mount(Sessions, { target });
  await settle();
  return {
    q: (id: string) => target.querySelector(`[data-testid="${id}"]`),
    text: () => target.textContent ?? "",
    done: () => {
      unmount(app);
      target.remove();
    },
  };
}

describe("the sessions page before it knows", () => {
  it("draws nothing for a browser that was not signed in, and remembers one that is", async () => {
    const page = await open();
    expect(page.text().trim()).toBe("");
    stub.signedIn();
    await settle();
    expect(page.q("sessions-shape")).not.toBeNull();
    expect(localStorage.getItem(Key)).toBe("1");
    page.done();
  });

  it("draws the list's shape at once for one that was, and counts nothing until the list has come", async () => {
    localStorage.setItem(Key, "1");
    const page = await open();
    expect(page.q("sessions-shape")?.querySelector('[role="status"]')?.textContent).toBe("Loading your sessions");
    expect(page.text()).toContain("Start a session");
    stub.signedIn();
    await settle();
    expect(page.q("limit-sessions"), "a count before the list has come").toBeNull();
    stub.list([]);
    await settle();
    expect(page.q("sessions-shape")).toBeNull();
    expect(page.q("limit-sessions")?.textContent?.replace(/\s+/g, " ").trim()).toBe("0 of 3 sessions");
    page.done();
  });

  it("asks to sign in when the session has ended, and forgets the hint", async () => {
    localStorage.setItem(Key, "1");
    const page = await open();
    stub.signedOut();
    await settle();
    expect(page.text()).toContain("Sign in to see your sessions");
    expect(page.q("sessions-shape")).toBeNull();
    expect(localStorage.getItem(Key)).toBeNull();
    page.done();
  });
});
