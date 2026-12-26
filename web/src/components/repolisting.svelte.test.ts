import { afterEach, describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";

/**
 * The launch forms draw the server's kept repository list at once and
 * swap in the fresh one.
 *
 * @decision(DL-297)
 */
const server = vi.hoisted(() => {
  const json = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
  const s = {
    json,
    asked: [] as string[],
    kept: {} as object,
    fresh: undefined as undefined | ((r: Response) => void),
  };
  globalThis.fetch = (async (input: RequestInfo | URL) => {
    const url = new URL((input instanceof Request ? input : new Request(String(input))).url);
    if (url.pathname === "/api/v1/repos") {
      s.asked.push(url.search);
      if (url.searchParams.get("stale") === "true") return json(s.kept);
      return new Promise<Response>((r) => (s.fresh = r));
    }
    if (url.pathname === "/api/v1/me") return json({ user_id: "u1" });
    if (url.pathname === "/api/v1/me/templates") return json({ templates: [] });
    if (url.pathname === "/api/v1/models") return json({ providers: [] });
    return new Response(null, { status: 404 });
  }) as typeof globalThis.fetch;
  return s;
});

import NewSession from "./NewSession.svelte";

const repo = (name: string) => ({ platform: "gh", owner: "o", name, private: false, archived: false });
const platforms = [{ platform: "gh", tier: "user" }];

async function settle() {
  for (let i = 0; i < 60; i++) await Promise.resolve();
  await new Promise((r) => setTimeout(r, 0));
  flushSync();
}

let app: ReturnType<typeof mount> | undefined;
async function open(kept: object) {
  server.asked = [];
  server.fresh = undefined;
  server.kept = kept;
  const target = document.createElement("div");
  document.body.replaceChildren(target);
  app = mount(NewSession, { target });
  await settle();
  const rows = () => [...target.querySelectorAll("label")].map((l) => l.textContent ?? "").filter((t) => t.includes("o/"));
  return { target, rows };
}
afterEach(() => {
  if (app) unmount(app);
  app = undefined;
});

describe("the launch forms' repository list", () => {
  it("draws the kept list, can choose from it, and swaps in the fresh one", async () => {
    const { target, rows } = await open({ repos: [repo("old"), repo("both")], platforms, stale: true });
    expect(rows().length).toBe(2);
    expect(target.textContent).toContain("Refreshing the list…");
    target.querySelector<HTMLInputElement>('label input[type="checkbox"]')?.click();
    flushSync();
    server.fresh?.(server.json({ repos: [repo("both"), repo("new")], platforms }));
    await settle();
    expect(rows().join(" ")).toMatch(/o\/both.*o\/new/s);
    expect(rows().join(" ")).not.toContain("o/old");
    expect(target.textContent).not.toContain("Refreshing the list…");
    // Chosen from the kept list, it stays a chip.
    expect([...target.querySelectorAll("button")].some((b) => b.textContent?.includes("o/old"))).toBe(true);
    expect(server.asked).toEqual(["?stale=true", ""]);
  });

  it("asks once when the kept list is fresh", async () => {
    const { target, rows } = await open({ repos: [repo("a")], platforms });
    expect(rows().length).toBe(1);
    expect(target.textContent).not.toContain("Refreshing the list…");
    expect(server.asked).toEqual(["?stale=true"]);
  });

  it("keeps what a forge failed on from the kept list", async () => {
    const { target, rows } = await open({ repos: [repo("a"), repo("b")], platforms, stale: true });
    server.fresh?.(server.json({ repos: [repo("b"), repo("c")], platforms, incomplete: true, warnings: ["cf is away"] }));
    await settle();
    expect(rows().map((r) => r.match(/o\/\w+/)?.[0])).toEqual(["o/b", "o/c", "o/a"]);
    expect(target.textContent).toContain("Cf is away");
  });

  it("keeps the kept list beside the error of a failed refresh", async () => {
    const { target, rows } = await open({ repos: [repo("a")], platforms, stale: true });
    server.fresh?.(server.json({ title: "Bad Gateway", status: 502, detail: "the forge is away" }, 502));
    await settle();
    expect(rows().length).toBe(1);
    expect(target.textContent).toContain("the forge is away");
    expect(target.textContent).not.toContain("Refreshing the list…");
  });
});
