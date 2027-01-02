import { afterEach, describe, expect, it, vi } from "vitest";
import { answerable, badge, byWait, inPlace, lastExchange, stopsAt, waitWord, waited, waits } from "./attention";
import { listState, type Session } from "./format";

const s = (id: string, attention?: object, over: object = {}) => ({ id, name: id, state: "running", attention, ...over }) as unknown as Session;
const at = (min: number) => new Date(Date.UTC(2026, 11, 31, 10, min)).toISOString();
const turn = (min: number) => ({ state: "turn", since: at(min) });
const ask = (min: number, id = "per_1", kind = "permission") => ({ state: "asking", since: at(min), ask: { id, kind } });

// @decision(DL-306)
describe("who waits for the reader", () => {
  it("is a running session that asks or whose turn is over", () => {
    expect(waits(s("a", turn(1)))).toBe(true);
    expect(waits(s("a", ask(1)))).toBe(true);
    expect(waits(s("a", { state: "working", since: at(1) }))).toBe(false);
    expect(waits(s("a"))).toBe(false);
    expect(waits(s("a", turn(1), { state: "stopped" })), "a row kept from before it stopped").toBe(false);
  });

  it("says it in the same words on every list, a job's included", () => {
    expect(waitWord(ask(1) as never)).toBe("Needs permission");
    expect(listState(s("a", ask(1, "frm_1", "form")))).toEqual({ mark: "wait", word: "Needs input", why: "" });
    expect(listState(s("a", turn(1), { job: { id: "j", kind: "pr", state: "steered" } })).word).toBe("Your turn");
    expect(listState(s("a", { state: "working", since: at(1) })).word).toBe("Running");
  });

  it("comes asks first, then the longest wait", () => {
    const rows = [s("t9", turn(9)), s("a8", ask(8)), s("t2", turn(2)), s("a5", ask(5))];
    expect([...rows].sort(byWait).map((r) => r.id)).toEqual(["a5", "a8", "t2", "t9"]);
    expect(inPlace([], rows).map((r) => r.id)).toEqual(["a5", "a8", "t2", "t9"]);
  });

  it("never moves one that is drawn, and puts a new one last", () => {
    const rows = [s("t9", turn(9)), s("t2", turn(2)), s("a1", ask(1)), s("off")];
    expect(inPlace(["t9", "gone", "t2"], rows).map((r) => r.id)).toEqual(["t9", "t2", "a1"]);
  });

  it("knows when a press would mean something else", () => {
    const before = answerable([s("a", ask(1, "per_1")), s("b", turn(1))]);
    expect(answerable([s("a", ask(1, "per_1")), s("b", turn(1))])).toBe(before);
    expect(answerable([s("a", ask(1, "per_2")), s("b", turn(1))])).not.toBe(before);
    expect(answerable([s("b", turn(1))])).not.toBe(before);
  });

  it("stops with the idle stop or the sandbox's lifetime, whichever is first", () => {
    const idle = { state: "turn", since: at(1), idle_stops_at: at(31) };
    const run = (secs: number) => s("a", idle, { created_at: at(0), sandbox: { timeout_secs: secs } });
    expect(stopsAt(run(3600))).toBe(at(31));
    expect(stopsAt(run(600))).toBe(at(10));
    expect(stopsAt(s("a", turn(1), { created_at: at(0), sandbox: {} }))).toBeUndefined();
  });

  it("says how long in few words", () => {
    const now = new Date(at(30));
    expect(waited(at(30), now)).toBe("just now");
    expect(waited(at(12), now)).toBe("18 min");
    expect(waited(at(30 - 150), now)).toBe("2 h 30 min");
    expect(waited(at(30 - 60 * 27), now)).toBe("1 d 3 h");
    expect(waited("", now)).toBe("just now");
  });

  it("takes the last thing asked and answered from the main conversation", () => {
    const main = { id: "c1", messages: [{ role: "user", text: "one" }, { role: "assistant", text: "first" }, { role: "user", text: "two" }, { role: "assistant", text: "second" }, { role: "assistant", text: " " }] };
    const kid = { id: "c0", parent: "c1", messages: [{ role: "user", text: "sub" }] };
    expect(lastExchange([kid, main] as never)).toEqual({ asked: "two", said: "second" });
    expect(lastExchange(undefined)).toEqual({ asked: "", said: "" });
  });
});

// @decision(DL-306)
describe("the tab's badge", () => {
  afterEach(() => {
    document.head.innerHTML = "";
    vi.unstubAllGlobals();
  });
  it("counts in the title and marks the icon, and takes both back", async () => {
    document.head.innerHTML = '<link rel="icon" href="/favicon.svg">';
    vi.stubGlobal("fetch", vi.fn(async () => new Response("<svg></svg>")));
    const icon = document.querySelector("link")!;
    await badge(2, "Sessions — spov");
    expect(document.title).toBe("(2) Sessions — spov");
    expect(decodeURIComponent(icon.href)).toContain("<circle");
    await badge(0, "Sessions — spov");
    expect(document.title).toBe("Sessions — spov");
    expect(new URL(icon.href).pathname).toBe("/favicon.svg");
  });
});
