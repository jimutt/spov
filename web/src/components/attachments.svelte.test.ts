import { afterEach, describe, expect, it } from "vitest";
import { flushSync, mount, unmount } from "svelte";
import Attachments from "./Attachments.svelte";

/**
 * A message's files: the images this page sent as thumbnails that open
 * whole, and every other file as a chip naming it.
 *
 * @decision(DL-206)
 */
const mounted: { app: Record<string, unknown>; target: HTMLElement }[] = [];
afterEach(() => {
  for (const m of mounted.splice(0)) {
    unmount(m.app);
    m.target.remove();
  }
});

function draw(props: Record<string, unknown>) {
  const target = document.createElement("div");
  document.body.append(target);
  const app = mount(Attachments, { target, props: props as never });
  mounted.push({ app, target });
  return target;
}

const image = { name: "shot.png", url: "data:image/png;base64,iVBORw0KGgo=" };
const pdf = { sha256: "b".repeat(64), name: "notes <b>.pdf", mime: "application/pdf", size: 2048 };

describe("a message's attachments", () => {
  it("draws a chip that names a file the page does not hold, as text", () => {
    const target = draw({ images: [], chips: [pdf] });
    const chip = target.querySelector('[data-testid="attachment-chip"]')!;
    expect(chip.textContent).toContain("notes <b>.pdf");
    expect(chip.textContent).toContain("2 KB");
    expect(chip.querySelector("b")).toBeNull();
  });

  it("opens a thumbnail whole, and Escape and Back close it", () => {
    const target = draw({ images: [image], chips: [] });
    const thumb = target.querySelector('[data-testid="attachment-thumbnail"]') as HTMLButtonElement;
    expect(thumb.querySelector("img")!.getAttribute("src")).toBe(image.url);
    thumb.click();
    flushSync();
    expect(document.querySelector('[data-testid="attachment-dialog"]')).not.toBeNull();
    // Escape goes back through the entry the dialog pushed.
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    window.dispatchEvent(new PopStateEvent("popstate"));
    flushSync();
    expect(document.querySelector('[data-testid="attachment-dialog"]')).toBeNull();
  });
});
