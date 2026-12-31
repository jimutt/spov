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
  let me: ((r: Response) => void)[] = [];
  const asked: string[] = [];
  let events: ReadableStreamDefaultController<Uint8Array> | undefined;
  const json = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
  globalThis.fetch = vi.fn(async (input: RequestInfo | URL) => {
    const path = new URL(input instanceof Request ? input.url : String(input)).pathname;
    asked.push(path);
    if (path === "/api/v1/me") return new Promise<Response>((resolve) => me.push(resolve));
    if (path === "/api/v1/sessions/events")
      return new Response(new ReadableStream<Uint8Array>({ start: (c) => void (events = c) }), {
        headers: { "content-type": "text/event-stream" },
      });
    return json({}, 404);
  }) as unknown as typeof globalThis.fetch;
  return {
    signedIn: (user = "u") => me.forEach((r) => r(json({ user_id: user, quota: { max_concurrent_sessions: 3, max_concurrent_jobs: 2 } }))),
    signedOut: () => me.forEach((r) => r(json({ status: 401, title: "Unauthorized" }, 401))),
    asked,
    reset: () => {
      me = [];
      asked.length = 0;
    },
    list: (sessions: unknown[]) =>
      events!.enqueue(encoder.encode(`event: sessions\ndata: ${JSON.stringify({ at: "2026-12-31T10:00:00Z", sessions })}\n\n`)),
  };
});

import Identity from "./Identity.svelte";
import Sessions from "./Sessions.svelte";
import { nav } from "../lib/api/client";
import { keepList, keepMe, keptList } from "../lib/kept";

const Key = "spov-signed-in";
beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  stub.reset();
});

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

// @decision(DL-302) @decision(DL-303)
describe("the sessions page from what the tab kept", () => {
  const row = { id: "ses_a", name: "brave-otter", title: "Retry webhooks", org_id: "o", owner_id: "u", state: "running", created_at: "2026-12-31T09:00:00Z", updated_at: "2026-12-31T09:00:00Z", repos: [], estimated_cost: 0, sandbox: {} };
  const kept = () => {
    keepMe({ user_id: "u", quota: { max_concurrent_sessions: 3 } });
    keepList([row as never]);
  };

  it("draws the rows and the count before anything has answered", async () => {
    kept();
    const page = await open();
    expect(page.text()).toContain("Retry webhooks");
    expect(page.q("limit-sessions")?.textContent?.replace(/\s+/g, " ").trim()).toBe("1 of 3 sessions");
    page.done();
  });

  // The header asks who it is too, and its answer comes first.
  it("shows nothing of one user to the next", async () => {
    kept();
    const header = document.createElement("div");
    const identity = mount(Identity, { target: header });
    flushSync();
    const page = await open();
    expect(page.text()).toContain("Retry webhooks");
    stub.signedIn("somebody-else");
    await settle();
    expect(page.text()).not.toContain("Retry webhooks");
    expect(page.q("sessions-shape")).not.toBeNull();
    expect(keptList()).toBeUndefined();
    unmount(identity);
    page.done();
  });

  it("asks for nothing before it knows who is there, and offers to sign in when nobody is", async () => {
    const go = vi.spyOn(nav, "go").mockImplementation(() => {});
    kept();
    const page = await open();
    expect(page.text()).toContain("Retry webhooks");
    expect(stub.asked).toEqual(["/api/v1/me"]);
    stub.signedOut();
    await settle();
    expect(page.text()).not.toContain("Retry webhooks");
    expect(page.text()).toContain("Sign in");
    expect(keptList()).toBeUndefined();
    expect(stub.asked).toEqual(["/api/v1/me"]);
    expect(go).not.toHaveBeenCalled();
    go.mockRestore();
    page.done();
  });

  it("names the title of the row that is opened, and of no other", async () => {
    keepMe({ user_id: "u" });
    keepList([row as never, { ...row, id: "ses_b", title: "Dark mode" } as never]);
    const page = await open();
    expect(document.querySelectorAll(".vt-title")).toHaveLength(0);
    const link = document.querySelector('a[href="/session/?id=ses_b"]') as HTMLAnchorElement;
    link.addEventListener("click", (e) => e.preventDefault());
    link.click();
    expect([...document.querySelectorAll(".vt-title")].map((e) => e.textContent)).toEqual(["Dark mode"]);
    page.done();
  });
});
