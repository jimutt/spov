import { beforeEach, describe, expect, it } from "vitest";
import { clearKept, keepMe } from "./kept";
import { AwayFor, LeftKept, LeftKey, leave, leftOff } from "./leftoff";

beforeEach(() => localStorage.clear());

// @decision(DL-312)
describe("where a reader left a session", () => {
  it("is known once they were away long enough", () => {
    leave("u", "a", 7, 500, 1000);
    expect(leftOff("a", 1000 + AwayFor - 1)).toBeUndefined();
    expect(leftOff("a", 1000 + AwayFor)).toEqual({ pos: 7, at: 1000, seen: 500 });
    expect(leftOff("b", 1e9)).toBeUndefined();
    expect(leftOff("constructor", 1e9)).toBeUndefined();
  });
  it("is kept for the sessions last left, and dropped with the rest", () => {
    for (let i = 0; i < LeftKept + 3; i++) leave("u", `s${i}`, i, 0, i);
    expect(leftOff("s2", 1e9)).toBeUndefined();
    expect(leftOff("s3", 1e9)?.pos).toBe(3);
    clearKept();
    expect(localStorage.getItem(LeftKey)).toBeNull();
  });
  it("outlives the tab, and not another user", () => {
    leave("u", "a", 7, 0, 0);
    sessionStorage.clear();
    keepMe({ user_id: "u" });
    expect(leftOff("a", 1e9)?.pos, "a new tab of the same reader").toBe(7);
    leave("other", "b", 1, 0, 0);
    expect(leftOff("a", 1e9), "nobody's places are mixed").toBeUndefined();
    keepMe({ user_id: "u" });
    expect(localStorage.getItem(LeftKey)).toBeNull();
  });
  it("never moves back, as from a page that had read only part of the log", () => {
    leave("u", "a", 7, 500, 0);
    leave("u", "a", 3, 100, 10);
    expect(leftOff("a", 1e9)).toEqual({ pos: 7, at: 10, seen: 500 });
  });
  it("reads broken storage as nothing", () => {
    for (const v of ["{", "null", "[]", '{"user":"u","places":[]}', '{"user":"u","places":{"a":{"pos":"x"}}}', '{"user":"u","places":{"a":null}}']) {
      localStorage.setItem(LeftKey, v);
      expect(leftOff("a", 1e9)).toBeUndefined();
    }
  });
});
