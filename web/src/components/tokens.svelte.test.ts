import { describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";

/**
 * The Access tokens page, mounted: revoking a token asks in place behind
 * ConfirmAct rather than calling window.confirm.
 *
 * @decision(DL-230)
 */
const stub = vi.hoisted(() => {
  const state = {
    tokens: [
      { id: "tok_1", name: "laptop", created_at: "2026-11-01T00:00:00Z", current: false },
    ],
    deletes: [] as string[],
  };
  const json = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
  globalThis.fetch = (async (input: RequestInfo | URL) => {
    const req = input instanceof Request ? input : new Request(String(input));
    if (req.method === "DELETE" && req.url.includes("/api/v1/me/tokens/")) {
      const id = decodeURIComponent(new URL(req.url).pathname.split("/").pop() ?? "");
      state.deletes.push(id);
      state.tokens = state.tokens.filter((t) => t.id !== id);
      return new Response(null, { status: 204 });
    }
    if (req.url.includes("/api/v1/me/tokens")) return json({ tokens: state.tokens });
    return new Response(null, { status: 404 });
  }) as typeof globalThis.fetch;
  return state;
});

import Tokens from "./Tokens.svelte";

async function settle() {
  for (let i = 0; i < 30; i++) await Promise.resolve();
  flushSync();
}

describe("Access tokens", () => {
  it("revokes a token behind ConfirmAct", async () => {
    const target = document.createElement("div");
    document.body.append(target);
    const app = mount(Tokens, { target });
    await settle();

    target.querySelector<HTMLButtonElement>('[data-testid="token-revoke-tok_1"]')!.click();
    await settle();
    expect(stub.deletes).toEqual([]);
    expect(target.textContent).toContain('Revoke "laptop"?');

    target.querySelector<HTMLButtonElement>('[data-testid="token-revoke-tok_1-keep"]')!.click();
    await settle();
    expect(stub.deletes).toEqual([]);

    target.querySelector<HTMLButtonElement>('[data-testid="token-revoke-tok_1"]')!.click();
    await settle();
    target.querySelector<HTMLButtonElement>('[data-testid="token-revoke-tok_1-yes"]')!.click();
    await settle();
    expect(stub.deletes).toEqual(["tok_1"]);
    unmount(app);
    target.remove();
  });
});
