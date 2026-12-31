import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Session } from "./format";
import * as kept from "./kept";

const row = (id: string, over: object = {}) => ({ id, name: id, state: "running", ...over }) as unknown as Session;

beforeEach(() => {
  sessionStorage.clear();
  vi.useFakeTimers({ now: 1_800_000_000_000 });
  kept.keepMe({ user_id: "u1" });
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  delete (document as unknown as Record<string, unknown>).prerendering;
  history.replaceState(null, "", "/");
});

// @decision(DL-302)
describe("what a tab keeps", () => {
  it("gives back the list, and a session's row from whichever was kept last", () => {
    kept.keepSession("a", { session: row("a", { state: "starting" }), read: [] });
    vi.advanceTimersByTime(10);
    kept.keepList([row("a", { state: "stopped" })]);
    expect(kept.keptList()?.map((s) => s.id)).toEqual(["a"]);
    expect(kept.keptSession("a")).toMatchObject({ session: { state: "stopped" }, read: [] });
    vi.advanceTimersByTime(10);
    kept.keepSession("a", { session: row("a", { state: "running" }) });
    expect(kept.keptSession("a")).toMatchObject({ session: { state: "running" }, read: [] });
    expect(kept.keptSession("b")).toBeUndefined();
  });

  it("does not take an old row for a new one because the words beside it were read again", () => {
    kept.keepSession("a", { session: row("a", { state: "running" }) });
    vi.advanceTimersByTime(10);
    kept.keepList([row("a", { state: "stopped" })]);
    vi.advanceTimersByTime(10);
    kept.keepSession("a", { read: [] });
    expect(kept.keptSession("a")).toMatchObject({ session: { state: "stopped" }, read: [] });
    vi.advanceTimersByTime(kept.MaxKeptAge - 5);
    expect(kept.keptSession("a"), "only the words are still new enough").toEqual({ read: [] });
  });

  it("draws nothing older than half an hour", () => {
    kept.keepList([row("a")]);
    vi.advanceTimersByTime(kept.MaxKeptAge + 1);
    expect(kept.keptList()).toBeUndefined();
    expect(kept.keptSession("a")).toBeUndefined();
  });

  it("keeps the newest eight sessions, and none that is too long", () => {
    for (let i = 0; i < kept.KeptSessions + 2; i++) {
      kept.keepSession(`s${i}`, { read: [] });
      vi.advanceTimersByTime(1);
    }
    expect(kept.keptSession("s0")).toBeUndefined();
    expect(kept.keptSession("s1")).toBeUndefined();
    expect(kept.keptSession("s2")).toBeDefined();
    kept.keepSession("s9", { read: [{ id: "c", messages: [{ role: "user", text: "x".repeat(kept.MaxKeptChars) }] }] as never });
    expect(kept.keptSession("s9"), "the earlier copy would be a stale one").toBeUndefined();
  });

  it("makes room by dropping the oldest session when the storage is full", () => {
    kept.keepSession("old", { read: [] });
    vi.advanceTimersByTime(1);
    kept.keepSession("newer", { read: [] });
    vi.advanceTimersByTime(1);
    const set = Storage.prototype.setItem;
    let full = true;
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(function (this: Storage, k: string, v: string) {
      if (full) {
        full = false;
        throw new DOMException("full", "QuotaExceededError");
      }
      set.call(this, k, v);
    });
    kept.keepSession("now", { read: [] });
    expect(kept.keptSession("now")).toBeDefined();
    expect(kept.keptSession("newer")).toBeDefined();
    expect(kept.keptSession("old")).toBeUndefined();
  });

  it("drops everything for another user, and nothing for the same one", () => {
    kept.keepList([row("a")]);
    kept.keepMe({ user_id: "u1", email: "a@example.com" });
    expect(kept.keptList()).toBeDefined();
    // However long ago: age hides it from a page, never from this.
    vi.advanceTimersByTime(kept.MaxKeptAge + 1);
    kept.keepMe({ user_id: "u2" });
    expect(Object.keys(sessionStorage)).toHaveLength(1);
    expect(kept.keptMe()?.user_id).toBe("u2");
  });

  it("lets a page of an earlier user, or of nobody, leave nothing", () => {
    // Another page of the tab signed out, then somebody else signed in.
    kept.clearKept();
    kept.keepSession("a", { read: [] });
    kept.keepList([row("a")]);
    expect(Object.keys(sessionStorage)).toHaveLength(0);
    sessionStorage.setItem("spov:kept:me", JSON.stringify({ user_id: "u2", at: Date.now() }));
    kept.keepSession("a", { read: [] });
    expect(Object.keys(sessionStorage)).toEqual(["spov:kept:me"]);
  });

  it("drops everything when the address says the browser signed out, and cleans the address", () => {
    sessionStorage.setItem("someone-elses", "1");
    kept.keepList([row("a")]);
    kept.forgetAfterSignOut();
    expect(kept.keptList()).toBeDefined();
    history.replaceState(null, "", "/" + kept.SignedOutHash);
    kept.forgetAfterSignOut();
    expect(kept.keptList()).toBeUndefined();
    expect(sessionStorage.getItem("someone-elses")).toBe("1");
    expect(location.hash).toBe("");
  });

  it("reads broken or refused storage as nothing kept", () => {
    sessionStorage.setItem("spov:kept:list", "{not json");
    expect(kept.keptList()).toBeUndefined();
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("denied");
    });
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("denied");
    });
    expect(kept.keptMe()).toBeUndefined();
    expect(() => kept.keepList([row("a")])).not.toThrow();
  });
});

// @decision(DL-304)
describe("a page that is prepared ahead", () => {
  it("leaves nothing behind and waits to be shown", async () => {
    Object.defineProperty(document, "prerendering", { configurable: true, value: true });
    kept.keepList([row("a")]);
    expect(kept.keptList()).toBeUndefined();
    let shown = false;
    void kept.activated().then(() => (shown = true));
    await Promise.resolve();
    expect(shown).toBe(false);
    document.dispatchEvent(new Event("prerenderingchange"));
    await vi.waitFor(() => expect(shown).toBe(true));
  });
});
