import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount, type Component } from "svelte";

// The three places that show who waits, over one stubbed API.
const stub = vi.hoisted(() => {
  const encoder = new TextEncoder();
  let streams: ReadableStreamDefaultController<Uint8Array>[] = [];
  let opened = 0;
  let posts: { path: string; body: unknown }[] = [];
  let refuse = 0;
  const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
  Element.prototype.scrollTo = () => {};
  globalThis.fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const req = input instanceof Request ? input : new Request(new URL(String(input), "http://localhost"), init);
    const path = new URL(req.url).pathname;
    if (path === "/api/v1/me") return json({ user_id: "u", quota: {} });
    if (path === "/api/v1/sessions/events") {
      opened++;
      let mine: ReadableStreamDefaultController<Uint8Array>;
      const body = new ReadableStream<Uint8Array>({ start: (c) => void streams.push((mine = c)) });
      req.signal.addEventListener("abort", () => (streams = streams.filter((c) => c !== mine)));
      return new Response(body, { headers: { "content-type": "text/event-stream" } });
    }
    if (req.method === "POST") {
      posts.push({ path, body: await req.json() });
      if (refuse) return json({ status: refuse, title: "Bad Gateway", detail: "Modal did not answer" }, refuse);
      return json({ id: "x", conversation: "c" }, 202);
    }
    if (path.endsWith("/messages")) return json({ conversations: [{ id: "c", messages: [{ role: "user", text: "please" }, { role: "assistant", text: "which one?" }] }] });
    return json({}, 404);
  }) as unknown as typeof globalThis.fetch;
  return {
    list: (sessions: unknown[]) =>
      streams.forEach((c) => c.enqueue(encoder.encode(`event: sessions\ndata: ${JSON.stringify({ at: "2026-12-31T10:00:00Z", sessions })}\n\n`))),
    live: () => streams.length,
    opened: () => opened,
    posts: () => posts,
    refuse: (status: number) => (refuse = status),
    reset: () => ((streams = []), (opened = 0), (posts = []), (refuse = 0)),
  };
});

import OtherSessions from "./OtherSessions.svelte";
import Sessions from "./Sessions.svelte";
import Waiting from "./Waiting.svelte";
import { SettleMs } from "../lib/attention";
import { keepList, keepMe } from "../lib/kept";

const base = (id: string, attention?: object) => ({
  id, name: id, title: `Title ${id}`, org_id: "o", owner_id: "u", state: "running", created_at: "2026-12-31T09:00:00Z", updated_at: "2026-12-31T09:00:00Z",
  repos: [{ platform: "github", owner: "acme", name: "web" }], estimated_cost: 0, sandbox: {}, attention, last_message: { role: "assistant", text: `said ${id}`, at: "2026-12-31T09:20:00Z" },
});
const turn = (id: string, since = "2026-12-31T09:30:00Z") => base(id, { state: "turn", since });
const asks = (id: string, ask = `per_${id}`) =>
  base(id, { state: "asking", since: "2026-12-31T09:40:00Z", asks: 1, asked: `do ${id}`, said: `about ${id}`, ask: { id: ask, kind: "permission", action: "shell", resources: [`run ${id}`] } });

beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  stub.reset();
});
afterEach(() => vi.restoreAllMocks());

async function settle() {
  for (let i = 0; i < 60; i++) await Promise.resolve();
  await new Promise((r) => setTimeout(r, 0));
  for (let i = 0; i < 20; i++) await Promise.resolve();
  flushSync();
}
async function open(component: Component<never>, props: object = {}) {
  const target = document.createElement("div");
  document.body.append(target);
  const app = mount(component as Component<object>, { target, props });
  await settle();
  const all = (id: string) => [...target.querySelectorAll<HTMLElement>(`[data-testid="${id}"]`)];
  return { target, all, rows: () => all("waiting-row").map((e) => e.dataset.session), done: () => (unmount(app), target.remove()) };
}
const press = (el: Element, detail = 1) => el.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, detail }));
/** Past the moment in which a press is not taken. */
const later = () => {
  const now = performance.now();
  vi.spyOn(performance, "now").mockReturnValue(now + SettleMs + 1);
};

// @decision(DL-306)
describe("the sessions page's waiting list", () => {
  it("leads with who waits, each session in one place", async () => {
    const page = await open(Sessions as never);
    stub.list([base("busy", { state: "working", since: "2026-12-31T09:50:00Z" }), turn("idle"), asks("ask")]);
    await settle();
    expect(page.rows()).toEqual(["ask", "idle"]);
    expect(document.title).toBe("(2) Sessions — spov");
    expect([...page.target.querySelectorAll('[role="table"] a')].map((a) => a.textContent)).toEqual(["Title busy"]);
    const row = page.all("waiting-row")[0].textContent;
    expect(row).toContain("shell run ask");
    expect(row).toContain("about ask");
    expect(row, "the stored message is the turn before's").not.toContain("said ask");
    page.done();
  });

  it("allows from the row with one press", async () => {
    const page = await open(Sessions as never);
    stub.list([asks("a")]);
    await settle();
    press(page.all("ask-allow")[0]);
    await settle();
    expect(stub.posts()).toEqual([{ path: "/api/v1/sessions/a/permissions/per_a", body: { decision: "once" } }]);
    page.done();
  });

  it("takes no press that was aimed at what stood there before", async () => {
    const page = await open(Sessions as never);
    stub.list([asks("a"), asks("b")]);
    await settle();
    stub.list([asks("a", "per_other"), asks("b")]);
    await settle();
    press(page.all("ask-allow")[0]);
    await settle();
    expect(stub.posts()).toEqual([]);
    later();
    press(page.all("ask-allow")[0]);
    await settle();
    expect(stub.posts()).toHaveLength(1);
    page.done();
  });

  it("takes no press just after a row grew, whatever is below it", async () => {
    let grew = () => {};
    const watched: Element[] = [];
    vi.stubGlobal("ResizeObserver", class { constructor(f: () => void) { grew = f; } observe(el: Element) { watched.push(el); } disconnect() {} });
    const page = await open(Sessions as never);
    stub.list([asks("a")]);
    await settle();
    expect(watched.some((el) => el.contains(page.all("waiting")[0])), "what comes above the list moves it too").toBe(true);
    later();
    grew();
    press(page.all("ask-allow")[0]);
    await settle();
    expect(stub.posts()).toEqual([]);
    vi.unstubAllGlobals();
    page.done();
  });

  it("keeps a reply being written when the session goes on by itself", async () => {
    const page = await open(Sessions as never);
    stub.list([turn("drafty")]);
    await settle();
    const box = () => page.all("reply-text")[0] as HTMLTextAreaElement;
    box().value = "half a tho";
    box().dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    stub.list([base("drafty", { state: "working", since: "2026-12-31T09:50:00Z" })]);
    await settle();
    expect(page.all("reply-text")).toHaveLength(0);
    stub.list([turn("drafty", "2026-12-31T09:55:00Z")]);
    await settle();
    expect(box().value).toBe("half a tho");
    page.done();
  });

  it("shows no part of an ask that was too long to list", async () => {
    const page = await open(Sessions as never);
    stub.list([base("a", { state: "asking", since: "2026-12-31T09:40:00Z", asks: 1, ask_truncated: true, ask: { id: "per_a", kind: "permission" } })]);
    await settle();
    expect(page.all("ask-allow")).toHaveLength(0);
    expect(page.all("waiting-open")[0].getAttribute("href")).toBe("/session/?id=a");
    page.done();
  });

  it("sends a reply once, keeps it when refused, and tries again under the same id", async () => {
    const page = await open(Sessions as never);
    stub.list([turn("a")]);
    await settle();
    const box = () => page.all("reply-text")[0] as HTMLTextAreaElement;
    box().value = "Use the token";
    box().dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    stub.refuse(502);
    press(page.all("reply-send")[0]);
    await settle();
    expect(box().value).toBe("Use the token");
    expect(page.target.textContent).toContain("Modal did not answer");
    stub.refuse(0);
    press(page.all("reply-send")[0]);
    await settle();
    const [first, second] = stub.posts().map((p) => p.body as { id: string; text: string });
    expect(second).toMatchObject({ id: first.id, text: "Use the token" });
    expect(page.all("reply-sent")).toHaveLength(1);
    // It went on and waits again: the box is back.
    stub.list([turn("a", "2026-12-31T09:55:00Z")]);
    await settle();
    expect(box().value).toBe("");
    page.done();
  });
});

// @decision(DL-307)
describe("the other sessions beside a session", () => {
  const props = (over: object) => ({ here: "a", now: new Date("2026-12-31T10:00:00Z"), wide: true, open: true, sheet: false, onclose: () => {}, ...over });
  const look = (state: string) => {
    Object.defineProperty(document, "visibilityState", { configurable: true, get: () => state });
    document.dispatchEvent(new Event("visibilitychange"));
    flushSync();
  };
  afterEach(() => delete (document as unknown as Record<string, unknown>).visibilityState);

  it("mark the one being read and say who waits", async () => {
    const page = await open(OtherSessions as never, props({}));
    stub.list([turn("b"), base("a")]);
    await settle();
    const rows = page.all("panel-session");
    expect(rows.map((r) => r.getAttribute("aria-current"))).toEqual([null, "page"]);
    expect(rows[0].textContent).toContain("Your turn");
    page.done();
  });

  // @decision(DL-316)
  it("show five stopped ones, and the rest when asked, also on the next page", async () => {
    const old = (n: number) => ({ ...base(`old${n}`), state: "stopped", attention: undefined, created_at: `2026-12-${10 + n}T10:00:00Z` });
    const list = [turn("b"), ...Array.from({ length: 8 }, (_, n) => old(n))];
    const page = await open(OtherSessions as never, props({ here: "b" }));
    stub.list(list);
    await settle();
    expect(page.all("panel-session")).toHaveLength(6);
    const more = page.all("panel-more")[0];
    expect(more.textContent!.trim()).toBe("Show 3 more");
    more.click();
    flushSync();
    expect(page.all("panel-session")).toHaveLength(9);
    expect(page.all("panel-more")[0], "the pressed button keeps its focus").toBe(more);
    expect(more.textContent!.trim()).toBe("Show fewer");
    page.done();
    const next = await open(OtherSessions as never, props({ here: "old0" }));
    stub.list(list);
    await settle();
    expect(next.all("panel-session")).toHaveLength(9);
    next.all("panel-more")[0].click();
    flushSync();
    expect(next.all("panel-session"), "the one being read stays").toHaveLength(7);
    next.done();
  });

  it("hold the stream only while the tab is looked at", async () => {
    const page = await open(OtherSessions as never, props({}));
    expect(stub.live()).toBe(1);
    look("hidden");
    await settle();
    expect(stub.live()).toBe(0);
    look("visible");
    await settle();
    expect(stub.live()).toBe(1);
    page.done();
  });

  it("hold none on a phone until the sheet is open", async () => {
    const shut = await open(OtherSessions as never, props({ wide: false }));
    expect(stub.opened()).toBe(0);
    shut.done();
    const onclose = vi.fn();
    const sheet = await open(OtherSessions as never, props({ wide: false, sheet: true, onclose }));
    expect(stub.live()).toBe(1);
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    expect(onclose).toHaveBeenCalled();
    sheet.done();
  });
});

// @decision(DL-308)
describe("going through them", () => {
  it("has one screen for each, and only the one shown can be answered", async () => {
    const page = await open(Waiting as never);
    stub.list([turn("b"), asks("a"), base("busy")]);
    await settle();
    await settle();
    const screens = page.all("waiting-screen");
    expect(screens).toHaveLength(2);
    expect(screens.map((s) => (s as HTMLElement & { inert: boolean }).inert || s.hasAttribute("inert"))).toEqual([false, true]);
    expect(page.all("waiting-place")[0].textContent).toBe("1 of 2");
    expect(screens[0].textContent, "an ask's words are its own turn's").toContain("about a");
    expect(screens[0].textContent).toContain("do a");
    expect(screens[1].textContent).toContain("which one?");
    expect(screens[1].textContent).toContain("please");
    page.done();
  });

  it("only moves on Later, and says when one has gone on", async () => {
    const page = await open(Waiting as never);
    stub.list([asks("a"), turn("b")]);
    await settle();
    const moved = vi.spyOn(Element.prototype, "scrollTo");
    later();
    press(page.all("waiting-later")[0]);
    expect(moved).toHaveBeenCalled();
    expect(stub.posts()).toEqual([]);
    stub.list([base("a", { state: "working", since: "2026-12-31T09:59:00Z" }), turn("b")]);
    await settle();
    expect(page.all("waiting-screen"), "the strip keeps its order").toHaveLength(2);
    expect(page.all("waiting-went-on")).toHaveLength(1);
    page.done();
  });

  it("takes no press while the strip moves, so the next one's Allow is not hit", async () => {
    const page = await open(Waiting as never);
    stub.list([asks("a"), asks("b")]);
    await settle();
    later();
    page.all("waiting-strip")[0].dispatchEvent(new Event("scroll"));
    press(page.all("ask-allow")[0]);
    await settle();
    expect(stub.posts()).toEqual([]);
    page.done();
  });

  // @decision(DL-302)
  it("shows nothing of one user to the next, whether the header or the list says so first", async () => {
    for (const first of ["header", "list"]) {
      stub.reset();
      sessionStorage.clear();
      keepMe({ user_id: "u" });
      keepList([asks("secret") as never]);
      const page = await open(Waiting as never);
      expect(page.target.textContent).toContain("Title secret");
      if (first === "header") keepMe({ user_id: "other" });
      else stub.list([turn("mine")]);
      await settle();
      expect(page.target.textContent, first).not.toContain("secret");
      page.done();
    }
  });
});

describe("the panel's kept rows", () => {
  it("go when somebody else is signed in", async () => {
    keepMe({ user_id: "u" });
    keepList([turn("secret") as never]);
    const page = await open(OtherSessions as never, { here: "a", now: new Date(), wide: true, open: true, sheet: false, onclose: () => {} });
    expect(page.target.textContent).toContain("Title secret");
    keepMe({ user_id: "other" });
    await settle();
    expect(page.target.textContent).not.toContain("secret");
    page.done();
  });
});
