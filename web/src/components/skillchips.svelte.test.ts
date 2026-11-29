import { afterEach, describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";

/**
 * The chips on a person's message: the instructions are read only when
 * a chip is opened, once, and drawn as text.
 *
 * @decision(DL-212)
 */
const stub = vi.hoisted(() => {
  const urls: string[] = [];
  globalThis.fetch = vi.fn(async (input: RequestInfo | URL) => {
    const req = input instanceof Request ? input : new Request(String(input));
    urls.push(new URL(req.url).pathname);
    return new Response(JSON.stringify({ id: "review", name: "review", text: "# Review\n\n<b>not bold</b>" }), {
      status: 200,
      headers: { "content-type": "application/json" },
    });
  }) as unknown as typeof globalThis.fetch;
  return { urls };
});

import SkillChips from "./SkillChips.svelte";

async function settle() {
  for (let i = 0; i < 30; i++) await Promise.resolve();
  flushSync();
}

const mounted: { app: Record<string, unknown>; target: HTMLElement }[] = [];
afterEach(() => {
  for (const m of mounted.splice(0)) {
    unmount(m.app);
    m.target.remove();
  }
  stub.urls.splice(0);
});

function draw(message?: string) {
  const target = document.createElement("div");
  document.body.append(target);
  const app = mount(SkillChips, { target, props: { ref: "ses_1", message, skills: [{ id: "review", name: "review" }] } });
  mounted.push({ app, target });
  return target;
}

describe("a message's skill chips", () => {
  it("reads a skill's instructions only when opened, once, and draws them as text", async () => {
    const target = draw("msg_a");
    expect(target.textContent).toContain("Skill: review");
    expect(stub.urls).toEqual([]);
    const details = target.querySelector("details") as HTMLDetailsElement;
    details.open = true;
    details.dispatchEvent(new Event("toggle"));
    await settle();
    expect(stub.urls).toEqual(["/api/v1/sessions/ses_1/messages/msg_a/skills/review"]);
    const text = target.querySelector('[data-testid="skill-text"]') as HTMLElement;
    expect(text.textContent).toContain("<b>not bold</b>");
    expect(text.querySelector("b")).toBeNull();
    details.open = false;
    details.dispatchEvent(new Event("toggle"));
    details.open = true;
    details.dispatchEvent(new Event("toggle"));
    await settle();
    expect(stub.urls).toHaveLength(1);
  });

  it("draws an echo's skill as a label with nothing to open", () => {
    const target = draw(undefined);
    expect(target.textContent).toContain("Skill: review");
    expect(target.querySelector("details")).toBeNull();
  });
});
