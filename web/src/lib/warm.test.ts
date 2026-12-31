import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const stub = vi.hoisted(() => {
  const asked: string[] = [];
  let status = 200;
  globalThis.fetch = vi.fn(async (input: RequestInfo | URL) => {
    const path = new URL(input instanceof Request ? input.url : String(input)).pathname;
    asked.push(path);
    const body = path.endsWith("/messages") ? { conversations: [{ id: "c", messages: [] }] } : { id: "a", name: "a", state: "running" };
    return new Response(JSON.stringify(status === 200 ? body : { status }), { status, headers: { "content-type": "application/json" } });
  }) as unknown as typeof globalThis.fetch;
  return { asked, answer: (s: number) => (status = s) };
});

import { nav } from "./api/client";
import { keepList, keepMe, keptSession } from "./kept";
import { RestMs, about, forgetWarmed, readConversations, warm } from "./warm";

beforeEach(() => {
  sessionStorage.clear();
  keepMe({ user_id: "u" });
  forgetWarmed();
  stub.asked.length = 0;
  stub.answer(200);
});
afterEach(() => vi.useRealTimers());

// @decision(DL-302)
describe("reading a session ahead", () => {
  it("reads the conversation once, and the row only when the tab holds none", async () => {
    await warm("a");
    await warm("a");
    expect(stub.asked.sort()).toEqual(["/api/v1/sessions/a", "/api/v1/sessions/a/messages"]);
    expect(keptSession("a")).toMatchObject({ session: { name: "a" }, read: [{ id: "c" }] });
    stub.asked.length = 0;
    keepList([{ id: "b", name: "b", state: "running" } as never]);
    await warm("b");
    expect(stub.asked).toEqual(["/api/v1/sessions/b/messages"]);
  });

  it("keeps nothing of a refusal and sends nobody to sign in", async () => {
    const go = vi.spyOn(nav, "go").mockImplementation(() => {});
    stub.answer(401);
    keepList([{ id: "b" } as never]);
    await warm("a");
    expect(keptSession("a")).toBeUndefined();
    expect(Object.keys(sessionStorage), "what the tab kept goes with it").toEqual([]);
    keepMe({ user_id: "u" });
    await readConversations("a");
    expect(Object.keys(sessionStorage)).toEqual([]);
    expect(go).not.toHaveBeenCalled();
    go.mockRestore();
  });

  it("waits for the pointer to rest, and not for a press", () => {
    vi.useFakeTimers();
    const on = about("a");
    on.onpointerenter();
    vi.advanceTimersByTime(RestMs - 1);
    on.onpointerleave();
    vi.advanceTimersByTime(1000);
    expect(stub.asked).toEqual([]);
    on.onpointerdown();
    expect(stub.asked.length).toBeGreaterThan(0);
  });
});
