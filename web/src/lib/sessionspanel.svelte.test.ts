import { beforeEach, describe, expect, it } from "vitest";
import { Panels, SessionsKey, isSessionsKey } from "./sessionspanel.svelte";

beforeEach(() => localStorage.clear());

// @decision(DL-307)
describe("the session page's two panels", () => {
  it("show side by side where both fit", () => {
    const p = new Panels(() => true);
    expect([p.sessions("job"), p.details("job")]).toEqual([true, true]);
    p.toggleSessions("job");
    expect([p.sessions("job"), p.details("job")]).toEqual([false, true]);
    expect(localStorage.getItem(SessionsKey)).toBe("closed");
    expect(new Panels(() => true).sessions("job")).toBe(false);
  });

  it("take turns where only one does, a job's details first", () => {
    const p = new Panels(() => false);
    expect([p.sessions("job"), p.details("job")]).toEqual([false, true]);
    p.toggleSessions("job");
    expect([p.sessions("job"), p.details("job")]).toEqual([true, false]);
    p.toggleDetails("job");
    expect([p.sessions("job"), p.details("job")]).toEqual([false, true]);
    expect([p.sessions("chat"), p.details("chat")]).toEqual([true, false]);
  });

  it("leave none when the one that shows is closed, and keep the choice for a wider window", () => {
    let roomy = false;
    const p = new Panels(() => roomy);
    p.toggleDetails("job");
    expect([p.sessions("job"), p.details("job")]).toEqual([false, false]);
    p.toggleSessions("job");
    expect([p.sessions("job"), p.details("job")]).toEqual([true, false]);
    p.toggleSessions("job");
    expect([p.sessions("job"), p.details("job")]).toEqual([false, false]);
    p.toggleDetails("job");
    roomy = true;
    expect([p.sessions("job"), p.details("job")]).toEqual([false, true]);
  });

  it("answer Ctrl or Cmd with B alone", () => {
    const key = { key: "b", ctrlKey: true, metaKey: false, altKey: false, shiftKey: false };
    expect(isSessionsKey(key)).toBe(true);
    expect(isSessionsKey({ ...key, ctrlKey: false, metaKey: true })).toBe(true);
    expect(isSessionsKey({ ...key, shiftKey: true })).toBe(false);
    expect(isSessionsKey({ ...key, ctrlKey: false })).toBe(false);
  });
});
