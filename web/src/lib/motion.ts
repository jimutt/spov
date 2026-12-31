/**
 * The app's motion in one place: four lengths, one curve, and the shapes
 * that use them. global.css has the same numbers for CSS, which
 * motion.test.ts compares. Everything is immediate for a reader who asked
 * for less motion, and where there is no animation (jsdom).
 *
 * @decision(DL-309)
 */
import { cubicOut } from "svelte/easing";
import { prefersReducedMotion } from "svelte/motion";
import type { AnimationConfig } from "svelte/animate";
import type { TransitionConfig } from "svelte/transition";

/** A control answering a press, as every class with --t-press does. */
export const Press = 90;
/** A word, a mark, and anything leaving. */
export const Small = 150;
/** A shape growing out of what was pressed. */
export const Grow = 220;
/** Something crossing the page. */
export const Travel = 320;
/** cubicOut, as CSS and element.animate() take it. */
export const Settle = "cubic-bezier(0.215, 0.61, 0.355, 1)";

/** ms is a length, or none where nothing should move. */
export const ms = (length: number): number =>
  prefersReducedMotion.current || typeof Element === "undefined" || typeof Element.prototype.animate !== "function" ? 0 : length;

/** moving is a transition of this length, or none at all where nothing
 *  should move. */
export function moving(length: number, css: (t: number, u: number) => string, delay = 0): TransitionConfig {
  const duration = ms(length);
  return duration ? { duration, delay, easing: cubicOut, css } : { duration: 0 };
}

/** unroll opens downward from its own top edge: a run, a status line. */
export function unroll(node: Element, { duration = Grow }: { duration?: number } = {}) {
  const height = (node as HTMLElement).offsetHeight;
  const s = getComputedStyle(node);
  const [top, bottom] = [parseFloat(s.paddingTop) || 0, parseFloat(s.paddingBottom) || 0];
  return moving(
    duration,
    (t) => `height:${t * height}px;padding-top:${t * top}px;padding-bottom:${t * bottom}px;overflow:clip;opacity:${Math.min(1, t * 1.4)}`,
  );
}

/**
 * sheetFrom is a sheet over the window on its way out of the control that
 * opened it. Its top edge travels with its content, so its heading starts
 * on the line that was pressed; the other edges are clipped.
 *
 * @decision(DL-311)
 */
export function sheetFrom(node: Element, from: DOMRect | undefined): (t: number) => { clipPath: string; transform: string } {
  const to = node.getBoundingClientRect();
  const r = from ?? { left: to.left, right: to.right, top: to.bottom - 40, bottom: to.bottom };
  const gap = (n: number) => Math.max(0, n);
  const [above, right, below, left] = [gap(r.top - to.top), gap(to.right - r.right), gap(to.bottom - r.bottom), gap(r.left - to.left)];
  return (t) => {
    const u = 1 - t;
    return {
      clipPath: `inset(0px ${right * u}px ${(above + below) * u}px ${left * u}px round ${12 * u}px)`,
      transform: `translateY(${above * u}px)`,
    };
  };
}

/** unfold is sheetFrom as a transition. */
export function unfold(node: Element, { from, duration = Travel }: { from: () => DOMRect | undefined; duration?: number }) {
  const at = sheetFrom(node, from());
  return moving(duration, (t) => `clip-path:${at(t).clipPath};transform:${at(t).transform}`);
}

/** fromBelow brings a sheet up from the window's lower edge. */
export function fromBelow(_: Element, { duration = Travel }: { duration?: number } = {}) {
  return moving(duration, (_t, u) => `transform:translateY(${u * 100}%)`);
}

/** dim is the page behind a sheet going dark. */
export function dim(_: Element, { duration = Travel }: { duration?: number } = {}) {
  return moving(duration, (t) => `opacity:${t}`);
}

/** roll replaces one word by another in its place: the old lifts out, the
 *  new comes up. */
export function roll(_: Element, { out = false }: { out?: boolean } = {}) {
  return moving(out ? Press : Small, (t, u) => `opacity:${t};transform:translateY(${(out ? -0.5 : 0.5) * u}em)`, out ? 0 : 60);
}

/** join is a row coming into a list that is already drawn. */
export function join(_: Element, { still = false }: { still?: boolean } = {}) {
  return moving(still ? 0 : Travel, (t) => `opacity:${t}`);
}

/**
 * travel moves a row that has a new place in a list, by a translation
 * alone: Svelte's own flip also stretches a row whose height changed.
 * One that is off the screen before and after does not move.
 */
export function travel(_: Element, { from, to }: { from: DOMRect; to: DOMRect }): AnimationConfig {
  const [dx, dy] = [from.left - to.left, from.top - to.top];
  const seen = (r: DOMRect) => r.bottom > 0 && r.top < window.innerHeight;
  if ((!dx && !dy) || (!seen(from) && !seen(to))) return { duration: 0 };
  return moving(Travel, (_t, u) => `transform:translate(${dx * u}px,${dy * u}px)`);
}

/** arrive lets a block rise into place. */
export function arrive(node: Element): void {
  if (ms(Grow) === 0) return;
  node.animate([{ opacity: 0, transform: "translateY(8px)" }, { opacity: 1, transform: "none" }], { duration: Grow, easing: Settle });
}

/** How much of the window words may fill and still be uncovered: of more
 *  than that the page scrolls past the first lines at once. */
const Uncovered = 0.8;

/**
 * speak uncovers words that arrived whole, from their first line down
 * behind a soft edge. Nothing changes place or size.
 *
 * @decision(DL-318)
 */
export function speak(node: HTMLElement): void {
  if (ms(Travel) === 0) return;
  const height = node.offsetHeight;
  if (height > window.innerHeight * Uncovered) return arrive(node);
  const edge = 48;
  node.style.mask = `linear-gradient(#000 calc(100% - ${edge}px), transparent) top / 100% ${height + edge}px no-repeat`;
  const run = node.animate([{ maskSize: `100% ${edge}px`, opacity: 0 }, { opacity: 1, offset: 0.4 }, { maskSize: `100% ${height + edge}px` }], {
    duration: Travel,
    easing: Settle,
  });
  run.onfinish = run.oncancel = () => (node.style.mask = "");
}

/** glide brings an element from where it stood in the window to where it
 *  has just been put, by a transform alone. A longer way than a few lines
 *  is the page changing under it, and is not travelled. */
export function glide(node: HTMLElement, top: number): Animation | undefined {
  const dy = top - node.getBoundingClientRect().top;
  if (ms(Grow) === 0 || Math.abs(dy) < 1 || Math.abs(dy) > 200) return undefined;
  return node.animate([{ transform: `translateY(${dy}px)` }, { transform: "none" }], { duration: Grow, easing: Settle });
}

/** Where a sent message's words stood in the composer. */
export interface Lift {
  key: string;
  left: number;
  top: number;
}

/** liftFrom notes where the words stand, for the bubble they become. */
export function liftFrom(key: string): Lift | undefined {
  const box = document.getElementById("composer-text");
  if (!box || ms(Travel) === 0) return undefined;
  const r = box.getBoundingClientRect();
  const s = getComputedStyle(box);
  return { key, left: r.left + parseFloat(s.paddingLeft), top: r.top + parseFloat(s.paddingTop) };
}

/**
 * land starts a bubble with its first word where that was written, and
 * brings it to its place. A transform alone, so the compositor can carry
 * it while the page rebuilds the transcript, and the page's height knows
 * nothing of it. Not for a place more than a window away, which the page
 * is about to scroll to.
 *
 * @decision(DL-310)
 */
export function land(node: HTMLElement, lift: Lift): void {
  const r = node.getBoundingClientRect();
  const s = getComputedStyle(node);
  const dx = lift.left - (r.left + parseFloat(s.paddingLeft));
  const dy = lift.top - (r.top + parseFloat(s.paddingTop));
  if (Math.abs(dy) > window.innerHeight) return;
  // Over the dock it leaves (z-15).
  node.style.position = "relative";
  node.style.zIndex = "16";
  const run = node.animate(
    [{ transform: `translate(${dx}px, ${dy}px)`, opacity: 1 }, { opacity: 1, offset: 0.6 }, { transform: "none" }],
    { duration: Travel, easing: Settle },
  );
  run.onfinish = run.oncancel = () => {
    node.style.position = "";
    node.style.zIndex = "";
  };
}
