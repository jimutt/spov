import { describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";

/**
 * The settings pages, mounted: which buttons are disabled while a
 * request is in flight on the Defaults page, and who gets an
 * organisation page — only the rendered markup knows that.
 *
 * @decision(DL-062) @decision(DL-014) @decision(DL-219)
 */

const profile = {
  user_id: "u",
  org_id: "o",
  admin: false,
  default_model: "anthropic/claude-sonnet-5",
  git_name: "Ada",
  git_email: "ada@example.com",
  quota: {
    max_concurrent_sessions: 3,
    max_concurrent_jobs: 2,
    max_timeout: "8h0m0s",
    max_cpu: 4,
    max_memory_mib: 16384,
  },
};

/**
 * Installed by vi.hoisted, which is the load-bearing part: openapi-fetch
 * binds `globalThis.fetch` when the client is CREATED, and `client.ts`
 * creates it at import. A stub installed in the test body is captured by
 * nothing and every request goes to the real network.
 */
const stub = vi.hoisted(() => {
  const json = (body: unknown) =>
    new Response(JSON.stringify(body), {
      status: 200,
      headers: { "content-type": "application/json" },
    });
  let release!: () => void;
  const held = new Promise<Response>((resolve) => {
    release = () =>
      resolve(
        json({
          user_id: "u",
          org_id: "o",
          admin: false,
          default_model: "anthropic/claude-opus-5",
          git_name: "Grace",
          git_email: "ada@example.com",
          quota: {
            max_concurrent_sessions: 3,
            max_concurrent_jobs: 2,
            max_timeout: "8h0m0s",
            max_cpu: 4,
            max_memory_mib: 16384,
          },
        }),
      );
  });
  // Whether /me says the caller is an admin, and the server local.
  const state = { admin: false, local: false, defaultModel: "anthropic/claude-sonnet-5" };
  const fetched = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input instanceof Request ? input.url : input);
    const method = init?.method ?? (input instanceof Request ? input.method : "GET");
    // Never answers, so "in flight" is a state the test can hold.
    if (method === "PATCH") return held;
    if (url.includes("/api/v1/models")) {
      return json({
        providers: [
          {
            provider: "anthropic",
            name: "Anthropic",
            key_env: "ANTHROPIC_API_KEY",
            have_key: true,
            models: ["anthropic/claude-sonnet-5", "anthropic/claude-opus-5"],
            variants: { "anthropic/claude-sonnet-5": ["low", "high"], "anthropic/claude-opus-5": ["low"] },
          },
        ],
      });
    }
    if (url.includes("/api/v1/service-accounts")) return json({ accounts: [] });
    if (url.includes("/api/v1/allowlist")) return json({ entries: [] });
    if (url.includes("/api/v1/me/credentials")) {
      return json({ enabled: true, credentials: [] });
    }
    if (url.includes("/api/v1/me")) {
      return json({
        user_id: "u",
        org_id: "o",
        admin: state.admin,
        local: state.local,
        default_model: state.defaultModel,
        git_name: "Ada",
        git_email: "ada@example.com",
        quota: {
          max_concurrent_sessions: 3,
          max_concurrent_jobs: 2,
          max_timeout: "8h0m0s",
          max_cpu: 4,
          max_memory_mib: 16384,
        },
      });
    }
    return new Response(null, { status: 404 });
  });
  globalThis.fetch = fetched as unknown as typeof globalThis.fetch;
  return { fetched, release: () => release(), state };
});

// Imported AFTER the hoisted stub is installed, which is what the
// hoisting is for.
import Settings from "./Settings.svelte";
import AdminPage from "./AdminPage.svelte";
import GitIdentity from "./GitIdentity.svelte";

/** Lets the resources' promises land before the next assertion. */
async function settle() {
  for (let i = 0; i < 30; i++) await Promise.resolve();
  flushSync();
}

/** The Defaults page's saves, in page order. */
const saves = (root: HTMLElement) =>
  ["#model-form", "#access-form", "#duration-form"].map(
    (id) => root.querySelector(`${id} button[type=submit]`) as HTMLButtonElement,
  );
const patches = () =>
  stub.fetched.mock.calls.filter(
    ([input, init]) =>
      (init?.method ?? (input instanceof Request ? input.method : "GET")) === "PATCH",
  ).length;

describe("the Defaults page's save buttons", () => {
  it("blocks every one while any save is in flight", async () => {
    const target = document.createElement("div");
    document.body.append(target);
    const app = mount(Settings, { target });
    await settle();

    const access = target.querySelector("#session-access") as HTMLSelectElement;
    const model = target.querySelector("#settings-model") as HTMLButtonElement;
    expect(access.value).toBe("repos");
    expect(model.textContent).toContain(profile.default_model);

    // Two forms dirty, so their buttons are enabled on their own
    // account and what follows is about the shared guard rather than
    // about nothing having changed.
    access.value = "all";
    access.dispatchEvent(new Event("change", { bubbles: true }));
    // The model picker: open it, then choose an option.
    model.click();
    flushSync();
    const option = Array.from(target.querySelectorAll('[data-testid="model-picker-option"]')).find(
      (o) => o.textContent?.trim() === "claude-opus-5",
    ) as HTMLButtonElement;
    option.click();
    flushSync();
    expect(saves(target).map((b) => b.disabled)).toEqual([false, false, true]);

    // One save starts and does not answer.
    saves(target)[1].click();
    await settle();
    expect(patches()).toBe(1);

    expect(saves(target).map((b) => b.disabled)).toEqual([true, true, true]);

    // And the guard is not only the attribute. A disabled button
    // dispatches nothing, so clicking it would prove nothing either —
    // the form is submitted DIRECTLY, which is what a stray Enter, an
    // extension or a `requestSubmit` does, and the handler's own check
    // is the half that has to stop it.
    const form = target.querySelector("#model-form") as HTMLFormElement;
    form.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await settle();
    expect(patches()).toBe(1);

    stub.release();
    await settle();
    unmount(app);
    target.remove();
  });
});

/** Mounts a component and lets its reads land. */
async function mounted(component: typeof AdminPage | typeof GitIdentity, props: Record<string, unknown> = {}) {
  const target = document.createElement("div");
  document.body.append(target);
  const app = mount(component as typeof AdminPage, { target, props: props as { page: "people" } });
  await settle();
  await settle();
  return {
    target,
    asked: (path: string) =>
      stub.fetched.mock.calls.some(([input]) => String(input instanceof Request ? input.url : input).includes(path)),
    headings: () => [...target.querySelectorAll("h2")].map((h) => h.textContent),
    done: () => {
      unmount(app);
      target.remove();
    },
  };
}

/**
 * An organisation page draws its section for an admin only, and on a
 * local server for nobody; anyone else is told in a line and the
 * section's reads are never made.
 *
 * @decision(DL-219) @decision(DL-129) @decision(DL-142)
 */
describe("an organisation settings page", () => {
  it("is refused to a non-admin, who never reads the allowlist or the accounts", async () => {
    for (const page of ["people", "service-accounts"]) {
      stub.fetched.mockClear();
      const p = await mounted(AdminPage, { page });
      expect(p.asked("/api/v1/allowlist"), page).toBe(false);
      expect(p.asked("/api/v1/service-accounts"), page).toBe(false);
      expect(p.target.querySelector('[data-testid="admin-page-refused"]')?.textContent).toContain("Only an admin");
      p.done();
    }
  });

  it("is drawn for an admin", async () => {
    stub.state.admin = true;
    try {
      const p = await mounted(AdminPage, { page: "service-accounts" });
      expect(p.headings()).toContain("Service accounts");
      p.done();
    } finally {
      stub.state.admin = false;
    }
  });

  it("says a local server has none, and reads nothing for it", async () => {
    stub.state.admin = true;
    stub.state.local = true;
    try {
      stub.fetched.mockClear();
      const p = await mounted(AdminPage, { page: "people" });
      expect(p.asked("/api/v1/allowlist")).toBe(false);
      expect(p.target.querySelector('[data-testid="admin-page-refused"]')?.textContent).toContain("local server");
      p.done();
    } finally {
      stub.state.admin = false;
      stub.state.local = false;
    }
  });
});

/**
 * The Git identity page seeds its fields from the profile and saves
 * only a change.
 *
 * @decision(DL-219) @decision(DL-062)
 */
describe("the Git identity page", () => {
  it("seeds from the profile and enables Save only on a change", async () => {
    const p = await mounted(GitIdentity);
    const name = p.target.querySelector("#git-name") as HTMLInputElement;
    const save = p.target.querySelector("#identity-form button[type=submit]") as HTMLButtonElement;
    expect(name.value).toBe(profile.git_name);
    expect(save.disabled).toBe(true);
    name.value = "Grace";
    name.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    expect(save.disabled).toBe(false);
    p.done();
  });
});

/**
 * The default model's reasoning mode: seeded from the stored default's
 * #mode, kept across a choice of a model that offers it, back to
 * Default for one that does not, and a mode no longer offered drawn
 * disabled with a note.
 *
 * @decision(DL-189)
 */
describe("the default model's reasoning choice on the Settings page", () => {
  async function open(defaultModel: string) {
    stub.state.defaultModel = defaultModel;
    const target = document.createElement("div");
    document.body.append(target);
    const app = mount(Settings, { target });
    await settle();
    return {
      target,
      reasoning: () => target.querySelector("#settings-reasoning") as HTMLSelectElement | null,
      pick: (label: string) => {
        (target.querySelector("#settings-model") as HTMLButtonElement).click();
        flushSync();
        (Array.from(target.querySelectorAll('[data-testid="model-picker-option"]')).find(
          (o) => o.textContent?.trim() === label,
        ) as HTMLButtonElement).click();
        flushSync();
      },
      done: () => {
        unmount(app);
        target.remove();
        stub.state.defaultModel = "anthropic/claude-sonnet-5";
      },
    };
  }

  it("seeds the mode from the stored default and follows the model", async () => {
    const page = await open("anthropic/claude-sonnet-5#high");
    try {
      await seededAndFollowed(page);
    } finally {
      page.done();
    }
  });

  async function seededAndFollowed(page: Awaited<ReturnType<typeof open>>) {
    const picker = page.target.querySelector("#settings-model") as HTMLButtonElement;
    expect(picker.textContent).toContain("anthropic/claude-sonnet-5");
    expect(picker.textContent).not.toContain("#high");
    const select = page.reasoning()!;
    expect(Array.from(select.options).map((o) => o.value)).toEqual(["", "low", "high"]);
    expect(select.value).toBe("high");
    const save = page.target.querySelector("#model-form button[type=submit]") as HTMLButtonElement;
    expect(save.disabled).toBe(true);

    page.pick("claude-opus-5");
    expect(page.reasoning()!.value).toBe("");
    expect(save.disabled).toBe(false);

    page.reasoning()!.value = "low";
    page.reasoning()!.dispatchEvent(new Event("change", { bubbles: true }));
    flushSync();
    page.pick("claude-sonnet-5");
    expect(page.reasoning()!.value).toBe("low");
  }

  it("draws a stored mode no longer offered as disabled, with a note, and keeps it for the same model", async () => {
    const page = await open("anthropic/claude-sonnet-5#max");
    try {
      const select = page.reasoning()!;
      expect(select.value).toBe("max");
      const max = Array.from(select.options).find((o) => o.value === "max")!;
      expect(max.disabled).toBe(true);
      expect(max.textContent).toContain("not offered");
      expect(page.target.textContent).toContain("runs on the model's own default");
      // Choosing the same model again changes nothing.
      page.pick("claude-sonnet-5");
      expect(page.reasoning()!.value).toBe("max");
      const save = page.target.querySelector("#model-form button[type=submit]") as HTMLButtonElement;
      expect(save.disabled).toBe(true);
    } finally {
      page.done();
    }
  });
});
