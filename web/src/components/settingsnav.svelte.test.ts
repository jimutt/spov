import { describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";

/**
 * The settings navigation, mounted: the current page is marked, and the
 * organisation's group appears once /me says the caller is an admin.
 *
 * @decision(DL-219)
 */
const stub = vi.hoisted(() => {
  const state = { admin: false };
  globalThis.fetch = (async (input: RequestInfo | URL) => {
    const url = String(input instanceof Request ? input.url : input);
    if (url.includes("/api/v1/me")) {
      return new Response(JSON.stringify({ user_id: "u", org_id: "o", admin: state.admin, quota: {} }), {
        status: 200,
        headers: { "content-type": "application/json" },
      });
    }
    return new Response(null, { status: 404 });
  }) as typeof globalThis.fetch;
  return { state };
});

import SettingsNav from "./SettingsNav.svelte";

async function drawn(current: string) {
  const target = document.createElement("div");
  document.body.append(target);
  const app = mount(SettingsNav, { target, props: { current } });
  for (let i = 0; i < 30; i++) await Promise.resolve();
  flushSync();
  return {
    labels: () => [...target.querySelectorAll("a")].map((a) => a.textContent?.trim()),
    current: () => target.querySelector('[aria-current="page"]')?.getAttribute("href"),
    done: () => {
      unmount(app);
      target.remove();
    },
  };
}

describe("the settings navigation", () => {
  it("marks the current page and leaves the organisation out for a member", async () => {
    const nav = await drawn("tokens");
    expect(nav.current()).toBe("/settings/tokens/");
    expect(nav.labels()).toContain("Access tokens");
    expect(nav.labels()).not.toContain("People");
    nav.done();
  });

  it("draws the organisation's pages for an admin", async () => {
    stub.state.admin = true;
    try {
      const nav = await drawn("people");
      expect(nav.labels()).toEqual(expect.arrayContaining(["GitHub App", "People", "Service accounts"]));
      expect(nav.current()).toBe("/settings/people/");
      nav.done();
    } finally {
      stub.state.admin = false;
    }
  });
});
