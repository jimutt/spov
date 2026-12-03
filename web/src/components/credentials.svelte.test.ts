import { describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";

/**
 * The Credentials section, mounted: a credential is stored for a target
 * chosen from the listing, and the form's words follow the choice.
 *
 * @decision(DL-225)
 */
const stub = vi.hoisted(() => {
  const json = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
  const state = {
    targets: [
      { platform: "forgejo:codefloe.com", kind: "forge", forge: "forgejo", host: "codefloe.com", name: "Codefloe", checked: true, stored: false, provided_by: "organisation" },
      { platform: "github", kind: "forge", forge: "github", name: "github", checked: true, stored: true },
      { platform: "provider:OPENROUTER_API_KEY", kind: "provider", variable: "OPENROUTER_API_KEY", name: "OpenRouter", checked: false, stored: false },
    ] as unknown[],
    credentials: [
      { platform: "github", present: true, verified_as: "alice" },
      { platform: "forgejo:gone.example", present: true },
    ] as unknown[],
    puts: [] as string[],
    deletes: [] as string[],
    credReads: 0,
    opencodeConnected: false,
  };
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const req = input instanceof Request ? input : new Request(String(input), init);
    if (req.method === "PUT") {
      state.puts.push(decodeURIComponent(new URL(req.url).pathname.split("/").pop() ?? ""));
      return json({ platform: "provider:OPENROUTER_API_KEY", present: true });
    }
    if (req.method === "DELETE" && req.url.includes("/api/v1/me/credentials/")) {
      state.deletes.push(decodeURIComponent(new URL(req.url).pathname.split("/").pop() ?? ""));
      return new Response(null, { status: 204 });
    }
    if (req.method === "DELETE" && req.url.includes("/api/v1/me/opencode")) {
      state.opencodeConnected = false;
      return new Response(null, { status: 204 });
    }
    if (req.url.includes("/api/v1/me/opencode")) {
      return json({ enabled: true, connected: state.opencodeConnected });
    }
    if (req.url.includes("/api/v1/me/credentials")) {
      state.credReads++;
      return json({ enabled: true, credentials: state.credentials, targets: state.targets });
    }
    return new Response(null, { status: 404 });
  }) as typeof globalThis.fetch;
  return { state };
});

import Credentials from "./Credentials.svelte";
import CredentialsPage from "./CredentialsPage.svelte";

async function settle() {
  for (let i = 0; i < 30; i++) await Promise.resolve();
  flushSync();
}

async function drawn() {
  const target = document.createElement("div");
  document.body.append(target);
  const app = mount(Credentials, { target });
  await settle();
  const q = <T extends Element = HTMLElement>(id: string) => target.querySelector<T>(`[data-testid="${id}"]`);
  const choose = async (key: string) => {
    const select = q<HTMLSelectElement>("credential-target")!;
    select.value = key;
    select.dispatchEvent(new Event("change", { bubbles: true }));
    await settle();
  };
  return {
    target,
    q,
    choose,
    notes: () => [...target.querySelectorAll('[data-testid="credential-target-note"]')].map((n) => n.textContent?.trim()),
    submit: () => target.querySelector<HTMLButtonElement>('button[type="submit"]')!,
    secretLabel: () => target.querySelector('label[for="cred-token"]')?.textContent?.trim(),
    done: () => {
      unmount(app);
      target.remove();
    },
  };
}

describe("storing a credential", () => {
  it("offers the targets grouped, and stores nothing before a choice", async () => {
    const p = await drawn();
    const groups = [...p.target.querySelectorAll("optgroup")].map((g) => [
      g.label,
      [...g.querySelectorAll("option")].map((o) => o.textContent),
    ]);
    expect(groups).toEqual([
      ["Git forges", ["Codefloe · codefloe.com", "github (stored)"]],
      ["Model providers", ["OpenRouter · OPENROUTER_API_KEY"]],
    ]);
    expect(p.q<HTMLSelectElement>("credential-target")!.value).toBe("");
    expect(p.submit().disabled).toBe(true);
    expect(p.notes()).toEqual([]);
    p.done();
  });

  it("says what is true of the chosen target", async () => {
    const p = await drawn();
    await p.choose("forgejo:codefloe.com");
    expect(p.notes()).toEqual([
      "The organisation provides one; yours would be used first.",
      "Checked with Codefloe before it is stored.",
    ]);
    expect(p.secretLabel()).toBe("Token");
    expect(p.q("forge-token-advice")).not.toBeNull();

    await p.choose("provider:OPENROUTER_API_KEY");
    expect(p.notes()).toEqual([]);
    expect(p.secretLabel()).toBe("API key");
    expect(p.q("forge-token-advice")).toBeNull();

    await p.choose("github");
    expect(p.notes()).toContain("You have one stored; storing another replaces it.");
    expect(p.submit().textContent?.trim()).toBe("Replace");
    p.done();
  });

  it("stores for the chosen key and says it was stored, not verified, for a provider", async () => {
    const p = await drawn();
    await p.choose("provider:OPENROUTER_API_KEY");
    const token = p.target.querySelector<HTMLInputElement>("#cred-token")!;
    token.value = "sk-or-x";
    token.dispatchEvent(new Event("input", { bubbles: true }));
    p.target.querySelector("form")!.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await settle();
    expect(stub.state.puts).toEqual(["provider:OPENROUTER_API_KEY"]);
    expect(p.target.textContent).toContain("Stored for OpenRouter.");
    expect(p.target.textContent).not.toContain("verified for OpenRouter");
    expect(p.q<HTMLSelectElement>("credential-target")!.value).toBe("");
    p.done();
  });

  it("names a stored credential by its target, and one no target names as unused", async () => {
    const p = await drawn();
    const rows = [...p.target.querySelectorAll('[data-testid="credential-row"]')].map((r) => r.textContent ?? "");
    expect(rows[0]).toContain("github");
    expect(rows[1]).toContain("Not used on this server");
    expect(rows[1]).toContain("forgejo:gone.example");
    p.done();
  });

  // @decision(DL-230)
  it("deletes a stored credential behind a second press", async () => {
    stub.state.deletes.length = 0;
    const p = await drawn();
    p.q<HTMLButtonElement>("credential-delete-github")!.click();
    await settle();
    expect(stub.state.deletes).toEqual([]);
    p.q<HTMLButtonElement>("credential-delete-github-keep")!.click();
    await settle();
    expect(stub.state.deletes).toEqual([]);

    p.q<HTMLButtonElement>("credential-delete-github")!.click();
    await settle();
    p.q<HTMLButtonElement>("credential-delete-github-yes")!.click();
    await settle();
    expect(stub.state.deletes).toEqual(["github"]);
    p.done();
  });

  // @decision(DL-228)
  it("refreshes credential targets when the sibling OpenCode sign-in changes", async () => {
    stub.state.opencodeConnected = true;
    stub.state.credReads = 0;
    const target = document.createElement("div");
    document.body.append(target);
    const app = mount(CredentialsPage, { target });
    await settle();
    expect(stub.state.credReads).toBe(1);
    target.querySelector<HTMLButtonElement>('[data-testid="opencode-disconnect"]')!.click();
    await settle();
    target.querySelector<HTMLButtonElement>('[data-testid="opencode-disconnect-yes"]')!.click();
    await settle();
    expect(stub.state.credReads).toBe(2);
    unmount(app);
    target.remove();
  });
});
