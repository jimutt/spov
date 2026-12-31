import { beforeEach, describe, expect, it, vi } from "vitest";
import { DetailsKey, DetailsPanel, isDetailsKey, slideFrom } from "./details.svelte";
import { Grow } from "./motion";

beforeEach(() => localStorage.clear());

// @decision(DL-299)
describe("the details panel's state", () => {
  it("starts closed for a conversation and open for a job", () => {
    const panel = new DetailsPanel();
    expect(panel.open("chat")).toBe(false);
    expect(panel.open("job")).toBe(true);
  });

  it("remembers the choice for each kind apart", () => {
    const panel = new DetailsPanel();
    panel.toggle("job");
    expect(panel.open("job")).toBe(false);
    expect(panel.open("chat")).toBe(false);
    const next = new DetailsPanel();
    expect(next.open("job")).toBe(false);
    next.toggle("chat");
    expect(new DetailsPanel().open("chat")).toBe(true);
  });

  it("falls back to the default for a value it does not know", () => {
    localStorage.setItem(`${DetailsKey}-job`, "ajar");
    expect(new DetailsPanel().open("job")).toBe(true);
  });

  it("still opens and closes when storage is refused", () => {
    const get = vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("denied");
    });
    const set = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("denied");
    });
    const panel = new DetailsPanel();
    panel.toggle("chat");
    expect(panel.open("chat")).toBe(true);
    get.mockRestore();
    set.mockRestore();
  });

  it("answers Ctrl or Cmd with a full stop, and nothing near it", () => {
    const press = (over: object) => isDetailsKey({ key: ".", ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, ...over });
    expect(press({ ctrlKey: true })).toBe(true);
    expect(press({ metaKey: true })).toBe(true);
    expect(press({})).toBe(false);
    expect(press({ ctrlKey: true, metaKey: true })).toBe(false);
    expect(press({ ctrlKey: true, shiftKey: true })).toBe(false);
    expect(press({ ctrlKey: true, key: "," })).toBe(false);
  });

  it("slides an element from where it was, and leaves one that did not move alone", () => {
    const el = document.createElement("div");
    const animate = vi.fn();
    el.animate = animate as unknown as typeof el.animate;
    el.getBoundingClientRect = () => ({ left: 150 }) as DOMRect;
    // Nothing slides where there is no animation, as in jsdom.
    slideFrom(el, 290);
    expect(animate).not.toHaveBeenCalled();
    Element.prototype.animate = animate as unknown as typeof el.animate;
    slideFrom(el, 290);
    expect(animate).toHaveBeenCalledWith([{ transform: "translateX(140px)" }, { transform: "none" }], expect.objectContaining({ duration: Grow }));
    slideFrom(el, 150);
    expect(animate).toHaveBeenCalledTimes(1);
    delete (Element.prototype as unknown as Record<string, unknown>).animate;
  });
});
