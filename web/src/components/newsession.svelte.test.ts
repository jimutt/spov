import { describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";

/**
 * NewSession warns when the caller's stored default model cannot run on
 * this deployment, matching the job form.
 *
 * @decision(DL-232) @decision(DL-228)
 */
vi.hoisted(() => {
  const json = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
  globalThis.fetch = (async (input: RequestInfo | URL) => {
    const req = input instanceof Request ? input : new Request(String(input));
    const path = new URL(req.url).pathname;
    if (path === "/api/v1/repos") return json({ repos: [], platforms: [] });
    if (path === "/api/v1/me") return json({ user_id: "u1", default_model: "groq/llama-4-scout" });
    if (path === "/api/v1/me/templates") return json({ templates: [] });
    if (path === "/api/v1/models") {
      return json({
        providers: [
          {
            provider: "groq",
            name: "Groq",
            have_key: false,
            key_env: "GROQ_API_KEY",
            models: ["groq/llama-4-scout"],
          },
        ],
      });
    }
    return new Response(null, { status: 404 });
  }) as typeof globalThis.fetch;
});

import NewSession from "./NewSession.svelte";

async function settle() {
  for (let i = 0; i < 40; i++) await Promise.resolve();
  flushSync();
}

describe("NewSession", () => {
  it("warns when the account default model cannot run on this deployment", async () => {
    const target = document.createElement("div");
    document.body.append(target);
    const app = mount(NewSession, { target });
    await settle();
    const note = target.querySelector("#session-model-note")?.textContent ?? "";
    expect(note).toContain("groq/llama-4-scout");
    expect(note).toContain("a launch that names no model will be refused");
    expect(note).toContain("Choose another");
    unmount(app);
    target.remove();
  });
});
