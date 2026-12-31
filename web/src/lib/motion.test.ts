import css from "../styles/global.css?raw";
import { afterEach, describe, expect, it, vi } from "vitest";
import * as motion from "./motion";

const withAnimations = () => {
  const animate = vi.fn(() => ({}) as Animation);
  Element.prototype.animate = animate as never;
  return animate;
};
afterEach(() => {
  delete (Element.prototype as unknown as Record<string, unknown>).animate;
  document.body.innerHTML = "";
});

// @decision(DL-309)
describe("the app's motion", () => {
  it("has the same lengths and curve in CSS", () => {
    const value = (name: string) => css.match(new RegExp(`${name}: ([^;]+);`))?.[1];
    expect(value("--t-press")).toBe(`${motion.Press}ms`);
    expect(value("--t-small")).toBe(`${motion.Small}ms`);
    expect(value("--t-grow")).toBe(`${motion.Grow}ms`);
    expect(value("--t-travel")).toBe(`${motion.Travel}ms`);
    expect(value("--ease-settle")).toBe(motion.Settle);
  });

  it("is none where nothing should move, with no style left behind", () => {
    const el = document.createElement("div");
    expect(motion.ms(motion.Grow)).toBe(0);
    for (const t of [motion.unroll(el), motion.roll(el, { out: true }), motion.join(el), motion.dim(el), motion.unfold(el, { from: () => undefined })]) {
      expect(t).toEqual({ duration: 0 });
    }
  });

  it("brings no row in that was only read from an older page", () => {
    withAnimations();
    const el = document.createElement("div");
    expect(motion.join(el).duration).toBe(motion.Travel);
    expect(motion.join(el, { still: true })).toEqual({ duration: 0 });
  });

  it("moves a row to its new place without stretching it, and none that is off the screen", () => {
    withAnimations();
    const el = document.createElement("div");
    const at = (top: number, height = 80) => ({ left: 0, top, bottom: top + height }) as DOMRect;
    const moved = motion.travel(el, { from: at(100, 60), to: at(200, 120) });
    expect(moved.css!(0, 1)).toBe("transform:translate(0px,-100px)");
    expect(motion.travel(el, { from: at(100, 60), to: at(100, 120) }), "it only grew").toEqual({ duration: 0 });
    const below = window.innerHeight + 50;
    expect(motion.travel(el, { from: at(below), to: at(below + 90) })).toEqual({ duration: 0 });
  });

  it("unfolds a sheet from the line that was pressed", () => {
    const el = document.createElement("div");
    el.getBoundingClientRect = () => ({ left: 0, right: 390, top: 0, bottom: 800 }) as DOMRect;
    const at = motion.sheetFrom(el, { left: 16, right: 200, top: 300, bottom: 320 } as DOMRect);
    expect(at(0)).toEqual({ clipPath: "inset(0px 190px 780px 16px round 12px)", transform: "translateY(300px)" });
    expect(at(1)).toEqual({ clipPath: "inset(0px 0px 0px 0px round 0px)", transform: "translateY(0px)" });
  });

  // @decision(DL-310)
  it("starts a sent message where its words stood, and leaves nothing on it", () => {
    document.body.innerHTML = '<textarea id="composer-text"></textarea><p></p>';
    expect(motion.liftFrom("a"), "no flight without animations").toBeUndefined();
    const animate = withAnimations();
    document.querySelector("textarea")!.getBoundingClientRect = () => ({ left: 100, top: 700 }) as DOMRect;
    const lift = motion.liftFrom("a")!;
    expect(lift).toMatchObject({ key: "a", left: 100, top: 700 });
    const bubble = document.querySelector("p")!;
    bubble.getBoundingClientRect = () => ({ left: 400, top: 500 }) as DOMRect;
    const run = {} as Animation;
    animate.mockReturnValue(run);
    motion.land(bubble, lift);
    const [frames] = animate.mock.calls[0] as unknown as [Keyframe[]];
    expect(frames[0].transform).toBe("translate(-300px, 200px)");
    expect(bubble.style.zIndex).toBe("16");
    run.onfinish!({} as never);
    expect(bubble.getAttribute("style") ?? "").toBe("");
    // Its place is far down the page: the page scrolls there instead.
    bubble.getBoundingClientRect = () => ({ left: 400, top: 700 + 2 * window.innerHeight }) as DOMRect;
    motion.land(bubble, lift);
    expect(animate).toHaveBeenCalledOnce();
  });
});

// @decision(DL-318)
describe("what arrives while the agent works", () => {
  const frames = (animate: ReturnType<typeof withAnimations>) => JSON.stringify(animate.mock.calls.map((c) => (c as unknown[])[0]));
  const block = (height: number, top = 0) => {
    const el = document.createElement("div");
    Object.defineProperty(el, "offsetHeight", { value: height });
    el.getBoundingClientRect = () => ({ top }) as DOMRect;
    return el;
  };

  it("uncovers words in their place, and lets more than a window of them rise", () => {
    const animate = withAnimations();
    const el = block(200);
    motion.speak(el);
    expect(frames(animate)).toContain("maskSize");
    expect(frames(animate)).not.toContain("translate");
    (animate.mock.results[0].value as Animation).onfinish?.({} as never);
    expect(el.style.mask).toBe("");
    animate.mockClear();
    motion.speak(block(window.innerHeight));
    expect(frames(animate)).toContain("translate");
  });

  it("glides a few lines, and not when the page changed under it", () => {
    const animate = withAnimations();
    expect(motion.glide(block(24, 100), 60)).toBeDefined();
    expect(frames(animate)).toContain("translateY(-40px)");
    animate.mockClear();
    motion.glide(block(24, 100), 100);
    motion.glide(block(24, 900), 100);
    expect(animate).not.toHaveBeenCalled();
  });

  it("is all immediate where nothing should move", () => {
    const el = block(200);
    motion.speak(el);
    expect(el.style.mask).toBe("");
    expect(motion.glide(el, 40)).toBeUndefined();
  });
});
