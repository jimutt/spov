import { describe, expect, it } from "vitest";
import type { LogEvent } from "./api/live";
import { asked, fileNames, gist, happened, tally, took, turnsOf } from "./turns";

let pos = 0;
const ev = (min: number, name: string, over: object = {}): LogEvent =>
  ({ name, source: "opencode", session: "root", pos: ++pos, at: new Date(Date.UTC(2026, 11, 31, 10, min)).toISOString(), ...over }) as LogEvent;
const queued = (min: number, id: string, text: string, over = {}) => ev(min, "session.inbox.enqueued", { role: "user", message: id, text, ...over });
const read = (min: number, id: string, over = {}) => ev(min, "session.inbox.delivered", { message: id, ...over });
// As OpenCode records it: the execution starts, then the message is read.
const says = (min: number, id: string, text: string, over = {}) => [queued(min, id, text, over), ev(min, "session.execution.started", over), read(min, id, over)];
const call = (min: number, id: string, tool: string, input: object | string, how = "success") => [
  ev(min, "session.tool.input.started", { call: id, tool }),
  ev(min, "session.tool.input.ended", { call: id, text: typeof input === "string" ? input : JSON.stringify(input) }),
  ...(how ? [ev(min, `session.tool.${how}`, { call: id })] : []),
];
const words = (min: number, text: string, over = {}) => ev(min, "session.text.ended", { role: "assistant", text, ...over });
const end = (min: number, how = "succeeded", over = {}) => ev(min, `session.execution.${how}`, over);

// @decision(DL-313)
describe("a conversation as its turns", () => {
  it("is cut at what a person wrote, with what came of each", () => {
    const log = [
      ...says(0, "m1", "add retries"), words(1, "Looking."),
      ...call(2, "a", "edit", { filePath: "src/a.ts" }), ...call(3, "b", "write", { path: "src/b.ts" }), ...call(3, "c", "edit", { path: "src/a.ts" }), ...call(4, "d", "shell", { command: "npm test" }),
      words(5, "Done. It passes. More."), end(6),
      ...says(20, "m2", "now the docs"),
    ];
    const [one, two] = turnsOf(log, new Set(), true);
    expect(one).toMatchObject({ key: "msg:m1", ask: "add retries", answer: "Done. It passes. More.", calls: 4, files: ["src/a.ts", "src/b.ts"], failed: false });
    expect(one.to! - one.from).toBe(6 * 60_000);
    expect(two).toMatchObject({ key: "msg:m2", to: undefined, calls: 0 });
    expect(asked(log, new Set())).toBe(2);
  });

  it("counts no pause: the next message's start is not the turn before it going on", () => {
    const log = [...says(0, "m1", "a"), words(1, "did a"), end(2), ...says(62, "m2", "b"), words(63, "did b"), end(64)];
    expect(turnsOf(log, new Set(), false).map((t) => t.to! - t.from)).toEqual([120_000, 120_000]);
  });

  it("goes on when the agent does by itself, and not for a start that did nothing", () => {
    const first = [...says(0, "m1", "a"), words(1, "waiting for the tests"), end(2)];
    const on = [...first, ev(5, "session.execution.started"), words(6, "they pass"), end(7)];
    expect(turnsOf(on, new Set(), false)).toMatchObject([{ answer: "they pass", to: first[0] && Date.UTC(2026, 11, 31, 10, 7) }]);
    const idle = [...first, ev(5, "session.execution.started"), end(6, "failed")];
    expect(turnsOf(idle, new Set(), false)).toMatchObject([{ to: Date.UTC(2026, 11, 31, 10, 2), failed: false }]);
  });

  it("ends a turn where a message was read into it, and says when one failed", () => {
    const turns = turnsOf([...says(0, "m1", "a"), ...says(3, "m2", "wait"), end(5, "failed")], new Set(), false);
    expect(turns.map((t) => [t.to! - t.from, t.failed])).toEqual([[180_000, false], [120_000, true]]);
  });

  it("counts nothing of a subagent's as the reader's turn", () => {
    const kid = { session: "kid" };
    const log = [...says(0, "m1", "a"), ...says(1, "k1", "sub task", kid), words(2, "sub words", kid), end(3, "succeeded", kid)];
    expect(turnsOf(log, new Set(["kid"]), true)).toMatchObject([{ key: "msg:m1", answer: "", to: undefined }]);
    expect(asked(log, new Set(["kid"]))).toBe(1);
  });
});

describe("a message the agent has not read", () => {
  it("has no turn while it waits or once it is cancelled, and takes nothing from the one that runs", () => {
    const log = [
      ...says(0, "m1", "a"), queued(1, "m2", "later"), queued(1, "m3", "never mind"), ev(2, "session.inbox.cancelled", { message: "m3" }),
      ...call(3, "c", "shell", { command: "ls" }), words(4, "did a"), end(5),
    ];
    expect(turnsOf(log, new Set(), false)).toMatchObject([{ key: "msg:m1", calls: 1, answer: "did a" }]);
    const then = [...log, read(6, "m2"), words(7, "did later"), end(8)];
    expect(turnsOf(then, new Set(), false)).toMatchObject([{ key: "msg:m1", answer: "did a" }, { key: "msg:m2", ask: "later", answer: "did later" }]);
    expect(asked(then, new Set())).toBe(2);
  });
  it("is cut off, not working, once the session has ended", () => {
    const log = [...says(0, "m1", "a"), words(3, "half")];
    expect(turnsOf(log, new Set(), true)[0]).toMatchObject({ to: undefined, cut: false });
    const [turn] = turnsOf(log, new Set(), false);
    expect([turn.to! - turn.from, turn.cut]).toEqual([180_000, true]);
  });
});

// @decision(DL-312)
describe("what a stretch of the log did", () => {
  it("is counted, with the last call's own line", () => {
    const did = tally([...call(1, "a", "edit", { path: "x/a.ts" }), ...call(2, "b", "shell", { command: "npm test" }), words(3, "ok"), words(3, "  ")]);
    expect(did).toEqual({ files: ["x/a.ts"], commands: 1, messages: 1, calls: 2, doing: "shell npm test" });
  });

  it("counts a file once it was changed, from an input cut short or a patch too", () => {
    const files = (...c: LogEvent[][]) => tally(c.flat()).files;
    expect(files(call(1, "a", "write", '{"filePath":"src/big.ts","content":"aaaa'))).toEqual(["src/big.ts"]);
    expect(files(call(1, "a", "patch", { patchText: "*** Begin Patch\n*** Update File: src/a.ts\n@@\n*** Add File: src/b c.ts\n+x" }))).toEqual(["src/a.ts", "src/b c.ts"]);
    expect(files(call(1, "a", "edit", { path: "a.ts" }, "failed"), call(1, "b", "edit", { path: "b.ts" }, ""), call(1, "c", "read", { path: "c.ts" }))).toEqual([]);
  });

  it("is progress only for what a reader would call that", () => {
    expect([...call(1, "a", "read", {}, ""), words(1, "x"), end(1), ev(1, "permission.asked"), ev(1, "session.execution.started"), ev(1, "session.usage.updated")].map(happened)).toEqual([true, false, true, true, true, false, false]);
  });
});

describe("few words", () => {
  it("begin an answer without its marks", () => {
    expect(gist("## Done\n\nmore")).toBe("Done");
    expect(gist("The **fix** is in `a.ts`. See [the docs](http://x). Third one.")).toBe("The fix is in a.ts. See the docs.");
    expect(gist("```ts\ncode.here();\n```\nIt works")).toBe("It works");
    expect(gist("")).toBe("");
  });
  it("name files and lengths", () => {
    expect(fileNames(["a/b.ts", "c.ts"])).toBe("b.ts, c.ts");
    expect(fileNames(["a", "b", "c", "d", "e"])).toBe("a, b, c and 2 more");
    expect([took(10_000), took(5 * 60_000), took(125 * 60_000)]).toEqual(["under a minute", "5 min", "2 h 5 min"]);
  });
});
