import { describe, expect, it } from "vitest";
import type { Session } from "./format";
import { EarlierRows, PanelRows, keepMore, othersWaiting, panelGroups, panelTitle, refreshed, wantsMore } from "./othersessions";

const s = (n: number, state: string, over: object = {}) =>
  ({ id: `s${n}`, name: `s${n}`, state, created_at: new Date(Date.UTC(2026, 11, 1, 0, n)).toISOString(), ...over }) as unknown as Session;

// @decision(DL-307)
describe("the sessions beside a session", () => {
  it("are every live one, then the newest stopped ones up to the limit", () => {
    const rows = [...Array.from({ length: 30 }, (_, i) => s(i, "stopped")), s(40, "running"), s(41, "starting")];
    const [live, earlier] = panelGroups(rows, undefined, true).groups;
    expect(live.sessions.map((r) => r.id)).toEqual(["s41", "s40"]);
    expect(earlier.sessions).toHaveLength(PanelRows - 2);
    expect(earlier.sessions[0].id).toBe("s29");
    expect(panelGroups(Array.from({ length: 25 }, (_, i) => s(i, "running")), undefined, false).groups).toMatchObject([{ title: "Live", sessions: { length: 25 } }]);
  });

  // @decision(DL-316)
  it("are a few stopped ones until more is asked for, and always the one being read", () => {
    const rows = [...Array.from({ length: 12 }, (_, i) => s(i, "stopped")), s(40, "running")];
    const ids = (here?: string, all = false) => panelGroups(rows, here, all).groups.map((g) => g.sessions.map((r) => r.id).join(" "));
    expect(ids()).toEqual(["s40", "s11 s10 s9 s8 s7"]);
    expect(panelGroups(rows, undefined, false).more).toBe(12 - EarlierRows);
    expect(ids("s2")).toEqual(["s40", "s11 s10 s9 s8 s7 s2"]);
    expect(panelGroups(rows, "s2", false).more).toBe(12 - EarlierRows - 1);
    expect(ids("s2", true)[1].split(" ")).toHaveLength(12);
    expect(panelGroups(rows.slice(0, EarlierRows), undefined, false).more).toBe(0);
  });

  it("stay unfolded in the tab, since going to one is a page load", () => {
    sessionStorage.clear();
    expect(wantsMore()).toBe(false);
    keepMore(true);
    expect(wantsMore()).toBe(true);
    keepMore(false);
    expect(wantsMore()).toBe(false);
  });

  it("count the others that wait, never the one being read", () => {
    const wait = { attention: { state: "turn", since: "2026-12-31T10:00:00Z" } };
    expect(othersWaiting([s(1, "running", wait), s(2, "running", wait), s(3, "running")], "s1")).toBe(1);
  });

  it("drop a kept live one that the stream no longer has", () => {
    const kept = [s(1, "running"), s(2, "running"), s(3, "stopped")];
    expect(refreshed([s(1, "stopped")], kept).map((r) => `${r.id} ${r.state}`)).toEqual(["s1 stopped", "s3 stopped"]);
  });

  it("lead with the title, the repository or the name", () => {
    expect(panelTitle(s(1, "running", { title: "Fix it" }))).toBe("Fix it");
    expect(panelTitle(s(1, "running", { repos: [{ owner: "acme", name: "web" }] }))).toBe("acme/web");
    expect(panelTitle(s(1, "running"))).toBe("s1");
  });
});
