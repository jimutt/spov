import { describe, expect, it, vi } from "vitest";
import { goBack, listBehind, type NavigationLike } from "./wayback";

const history = (...paths: string[]): NavigationLike & { traverseTo: ReturnType<typeof vi.fn> } => {
  const entries = paths.map((p, index) => ({ key: `k${index}`, index, url: `https://spov.example${p}` }));
  return { currentEntry: entries.at(-1)!, entries: () => entries, traverseTo: vi.fn(() => ({})) };
};

// @decision(DL-303)
describe("the way back to the list", () => {
  it("is the entry the session was opened from", () => {
    expect(listBehind(history("/jobs/", "/", "/session/?id=a"))).toBe("k1");
  });
  it("goes past the entries the session's own page added", () => {
    expect(listBehind(history("/", "/session/?id=a", "/session/?id=a&agent=x", "/session/?id=a"))).toBe("k0");
  });
  it("is not there when something else is behind, or nothing", () => {
    expect(listBehind(history("/", "/jobs/", "/session/?id=a"))).toBeUndefined();
    expect(listBehind(history("/", "/session/?id=b", "/session/?id=a"))).toBeUndefined();
    expect(listBehind(history("/session/?id=a"))).toBeUndefined();
    expect(listBehind(undefined)).toBeUndefined();
  });
  it("goes there, and leaves the link alone when it cannot", () => {
    const nav = history("/", "/session/?id=a");
    expect(goBack(nav)).toBe(true);
    expect(nav.traverseTo).toHaveBeenCalledWith("k0");
    expect(goBack(history("/session/?id=a"))).toBe(false);
  });
});
