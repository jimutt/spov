import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushSync, mount, tick, unmount } from "svelte";
import ConfirmAct from "./ConfirmAct.svelte";

let app: Record<string, unknown>;
const run = vi.fn(async () => {});
const q = (id: string) => document.querySelector<HTMLButtonElement>(`[data-testid="${id}"]`);
const press = (el: Element, detail: number) => el.dispatchEvent(new MouseEvent("click", { bubbles: true, detail }));
beforeEach(() => {
  run.mockClear();
  const target = document.createElement("div");
  document.body.append(target);
  app = mount(ConfirmAct, { target, props: { label: "End session", question: "End it?", yes: "End", run, testid: "end" } });
});
afterEach(() => {
  vi.restoreAllMocks();
  unmount(app);
  document.body.innerHTML = "";
});
async function open() {
  press(q("end")!, 1);
  await tick();
  await tick();
  flushSync();
}

// @decision(DL-311)
describe("a confirming question", () => {
  it("is not answered by a double click or two quick taps", async () => {
    await open();
    press(q("end-yes")!, 2);
    press(q("end-yes")!, 1);
    expect(run).not.toHaveBeenCalled();
    const now = performance.now();
    vi.spyOn(performance, "now").mockReturnValue(now + 1000);
    press(q("end-yes")!, 1);
    expect(run).toHaveBeenCalledOnce();
  });

  it("is answered from the keyboard at once, and starts on the way out", async () => {
    await open();
    expect(document.activeElement).toBe(q("end-keep"));
    press(q("end-yes")!, 0);
    expect(run).toHaveBeenCalledOnce();
  });

  it("goes back into its button on Escape", async () => {
    await open();
    q("end-keep")!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    await tick();
    flushSync();
    expect(q("end-ask")).toBeNull();
    expect(document.activeElement).toBe(q("end"));
    expect(q("end")!.className, "a hidden button cannot take the focus").not.toContain("invisible");
  });

  // With the animation on, the box is still closing when focus goes back.
  it("shows its button again before the question is gone", async () => {
    Element.prototype.animate = (() => ({})) as never;
    await open();
    q("end-keep")!.click();
    await tick();
    flushSync();
    expect(q("end")!.className).not.toContain("invisible");
    delete (Element.prototype as unknown as Record<string, unknown>).animate;
  });

  it("stays within the window, to the left and upwards where there is no room", async () => {
    q("end")!.getBoundingClientRect = () => ({ left: window.innerWidth - 100, right: window.innerWidth - 10, top: window.innerHeight - 30, bottom: window.innerHeight - 4, width: 90, height: 26 }) as DOMRect;
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(110);
    await open();
    const box = q("end-ask")!.parentElement!.style;
    expect(parseFloat(box.left) + parseFloat(box.width)).toBe(window.innerWidth - 10);
    expect(parseFloat(box.top) + parseFloat(box.height)).toBe(window.innerHeight - 4);
  });
});
