import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";

/**
 * The sessions page, mounted, for what it draws before it knows: the
 * list's shape only for a browser that was signed in last time, and no
 * count that nobody has counted.
 *
 * @decision(DL-300)
 */
const stub = vi.hoisted(() => {
  const encoder = new TextEncoder();
  let me: ((r: Response) => void)[] = [];
  const asked: string[] = [];
  const posts: unknown[] = [];
  let repos: Promise<void> | undefined;
  let created: { body: unknown; status: number } = { body: { id: "ses_new" }, status: 202 };
  let events: ReadableStreamDefaultController<Uint8Array> | undefined;
  const json = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
  globalThis.fetch = vi.fn(async (input: RequestInfo | URL) => {
    const path = new URL(input instanceof Request ? input.url : String(input)).pathname;
    asked.push(path);
    if (path === "/api/v1/repos") await repos;
    if (path === "/api/v1/repos") return json({ repos: [{ platform: "github", owner: "acme", name: "payments-api", via: ["user"] }], platforms: [{ platform: "github", tier: "user" }] });
    if (path === "/api/v1/models")
      return json({
        providers: [
          {
            provider: "anthropic",
            name: "Anthropic",
            key_env: "ANTHROPIC_API_KEY",
            have_key: true,
            models: ["anthropic/claude-sonnet-4", "anthropic/claude-opus-4"],
          },
        ],
      });
    if (path === "/api/v1/sessions" && input instanceof Request && input.method === "POST") {
      posts.push(await input.json());
      return json(created.body, created.status);
    }
    if (path === "/api/v1/me") return new Promise<Response>((resolve) => me.push(resolve));
    if (path === "/api/v1/sessions/events")
      return new Response(new ReadableStream<Uint8Array>({ start: (c) => void (events = c) }), {
        headers: { "content-type": "text/event-stream" },
      });
    return json({}, 404);
  }) as unknown as typeof globalThis.fetch;
  return {
    signedIn: (user = "u", defaultModel?: string) =>
      me.forEach((r) =>
        r(
          json({
            user_id: user,
            ...(defaultModel ? { default_model: defaultModel } : {}),
            quota: { max_concurrent_sessions: 3, max_concurrent_jobs: 2 },
          }),
        ),
      ),
    signedOut: () => me.forEach((r) => r(json({ status: 401, title: "Unauthorized" }, 401))),
    asked,
    posts,
    holdRepos: () => {
      let letGo = () => {};
      repos = new Promise((r) => (letGo = r));
      return letGo;
    },
    answerCreate: (body: unknown, status: number) => (created = { body, status }),
    reset: () => {
      posts.length = 0;
      repos = undefined;
      created = { body: { id: "ses_new" }, status: 202 };
      me = [];
      asked.length = 0;
    },
    list: (sessions: unknown[]) =>
      events!.enqueue(encoder.encode(`event: sessions\ndata: ${JSON.stringify({ at: "2026-12-31T10:00:00Z", sessions })}\n\n`)),
  };
});

import Identity from "./Identity.svelte";
import Sessions from "./Sessions.svelte";
import { nav } from "../lib/api/client";
import { keepList, keepMe, keptFirst, keptList } from "../lib/kept";

const Key = "spov-signed-in";
beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  stub.reset();
});

async function settle() {
  for (let i = 0; i < 60; i++) await Promise.resolve();
  await new Promise((r) => setTimeout(r, 0));
  for (let i = 0; i < 20; i++) await Promise.resolve();
  flushSync();
}
async function open() {
  const target = document.createElement("div");
  document.body.append(target);
  const app = mount(Sessions, { target });
  await settle();
  return {
    q: (id: string) => target.querySelector(`[data-testid="${id}"]`),
    text: () => target.textContent ?? "",
    done: () => {
      unmount(app);
      target.remove();
    },
  };
}

describe("the sessions page before it knows", () => {
  it("draws nothing for a browser that was not signed in, and remembers one that is", async () => {
    const page = await open();
    expect(page.text().trim()).toBe("");
    stub.signedIn();
    await settle();
    expect(page.q("sessions-shape")).not.toBeNull();
    expect(localStorage.getItem(Key)).toBe("1");
    page.done();
  });

  it("draws the list's shape at once for one that was, and counts nothing until the list has come", async () => {
    localStorage.setItem(Key, "1");
    const page = await open();
    expect(page.q("sessions-shape")?.querySelector('[role="status"]')?.textContent).toBe("Loading your sessions");
    expect(page.text()).toContain("Start a session");
    stub.signedIn();
    await settle();
    expect(page.q("limit-sessions"), "a count before the list has come").toBeNull();
    stub.list([]);
    await settle();
    expect(page.q("sessions-shape")).toBeNull();
    expect(page.q("limit-sessions")?.textContent?.replace(/\s+/g, " ").trim()).toBe("0 of 3 sessions");
    page.done();
  });

  it("asks to sign in when the session has ended, and forgets the hint", async () => {
    localStorage.setItem(Key, "1");
    const page = await open();
    stub.signedOut();
    await settle();
    expect(page.text()).toContain("Sign in to see your sessions");
    expect(page.q("sessions-shape")).toBeNull();
    expect(localStorage.getItem(Key)).toBeNull();
    page.done();
  });
});

// @decision(DL-302) @decision(DL-303)
describe("the sessions page from what the tab kept", () => {
  const row = { id: "ses_a", name: "brave-otter", title: "Retry webhooks", org_id: "o", owner_id: "u", state: "running", created_at: "2026-12-31T09:00:00Z", updated_at: "2026-12-31T09:00:00Z", repos: [], estimated_cost: 0, sandbox: {} };
  const kept = () => {
    keepMe({ user_id: "u", quota: { max_concurrent_sessions: 3 } });
    keepList([row as never]);
  };

  it("draws the rows and the count before anything has answered", async () => {
    kept();
    const page = await open();
    expect(page.text()).toContain("Retry webhooks");
    expect(page.q("limit-sessions")?.textContent?.replace(/\s+/g, " ").trim()).toBe("1 of 3 sessions");
    page.done();
  });

  // The header asks who it is too, and its answer comes first.
  it("shows nothing of one user to the next", async () => {
    kept();
    const header = document.createElement("div");
    const identity = mount(Identity, { target: header });
    flushSync();
    const page = await open();
    expect(page.text()).toContain("Retry webhooks");
    stub.signedIn("somebody-else");
    await settle();
    expect(page.text()).not.toContain("Retry webhooks");
    expect(page.q("sessions-shape")).not.toBeNull();
    expect(keptList()).toBeUndefined();
    unmount(identity);
    page.done();
  });

  it("asks for nothing before it knows who is there, and offers to sign in when nobody is", async () => {
    const go = vi.spyOn(nav, "go").mockImplementation(() => {});
    kept();
    const page = await open();
    expect(page.text()).toContain("Retry webhooks");
    expect(stub.asked).toEqual(["/api/v1/me"]);
    stub.signedOut();
    await settle();
    expect(page.text()).not.toContain("Retry webhooks");
    expect(page.text()).toContain("Sign in");
    expect(keptList()).toBeUndefined();
    expect(stub.asked).toEqual(["/api/v1/me"]);
    expect(go).not.toHaveBeenCalled();
    go.mockRestore();
    page.done();
  });

  it("names the title of the row that is opened, and of no other", async () => {
    keepMe({ user_id: "u" });
    keepList([row as never, { ...row, id: "ses_b", title: "Dark mode" } as never]);
    const page = await open();
    expect(document.querySelectorAll(".vt-title")).toHaveLength(0);
    const link = document.querySelector('a[href="/session/?id=ses_b"]') as HTMLAnchorElement;
    link.addEventListener("click", (e) => e.preventDefault());
    link.click();
    expect([...document.querySelectorAll(".vt-title")].map((e) => e.textContent)).toEqual(["Dark mode"]);
    page.done();
  });
});

// @decision(DL-314)
describe("the start box", () => {
  const recent = { id: "ses_a", name: "a", title: "A", org_id: "o", owner_id: "u", state: "stopped", created_at: "2026-12-31T09:00:00Z", updated_at: "2026-12-31T09:00:00Z", repos: [{ platform: "github", owner: "acme", name: "web" }], estimated_cost: 0, sandbox: {} };
  let go: ReturnType<typeof vi.spyOn>;
  beforeEach(() => (go = vi.spyOn(nav, "go").mockImplementation(() => {})));
  async function ready() {
    const page = await open();
    stub.signedIn();
    await settle();
    stub.list([recent]);
    await settle();
    const box = page.q("start-text") as HTMLTextAreaElement;
    const write = async (text: string) => {
      box.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
      box.value = text;
      box.dispatchEvent(new Event("input", { bubbles: true }));
      await settle();
    };
    const key = async (over: object) => {
      box.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true, ...over }));
      await settle();
    };
    return { ...page, write, key, repo: () => (page.q("start-repo") as HTMLSelectElement).value };
  }

  it("leaves the way to the job form in sight where the two buttons are not drawn", async () => {
    const page = await ready();
    const way = page.q("start-job-phone") as HTMLAnchorElement;
    expect(way.getAttribute("href")).toBe("/jobs/new/");
    expect(way.closest(".max-md\\:hidden, [hidden]")).toBeNull();
    page.done();
  });

  it("asks no forge before it is used", async () => {
    const page = await ready();
    expect(stub.asked).not.toContain("/api/v1/repos");
    await page.write("x");
    expect(stub.asked).toContain("/api/v1/repos");
    page.done();
  });

  it("starts in the repository of the newest session or the one the text names, and hands the text over", async () => {
    const page = await ready();
    await page.write("Fix the login test");
    expect(page.repo()).toBe("github/acme/web");
    await page.write("Fix the login test in payments-api");
    expect(page.repo()).toBe("github/acme/payments-api");
    expect(page.q("start-named")).not.toBeNull();
    await page.key({});
    expect(stub.posts, "Enter alone starts nothing").toEqual([]);
    await page.key({ ctrlKey: true });
    expect(stub.posts).toEqual([{ repos: [{ platform: "github", owner: "acme", name: "payments-api" }] }]);
    expect(keptFirst("ses_new")).toMatchObject({ text: "Fix the login test in payments-api", key: expect.stringMatching(/^msg_/) });
    expect(go).toHaveBeenCalledWith("/session/?id=ses_new");
    await page.key({ ctrlKey: true });
    expect(stub.posts, "it is on its way").toHaveLength(1);
    page.done();
  });

  it("starts nothing before it knows the repositories the text may name, unless one is chosen", async () => {
    const page = await ready();
    const letGo = stub.holdRepos();
    await page.write("Fix the login test in payments-api");
    await page.key({ ctrlKey: true });
    expect(stub.posts).toEqual([]);
    expect(page.q("start-go")!.textContent).toContain("Loading repositories");
    letGo();
    await settle();
    await page.key({ ctrlKey: true });
    expect(stub.posts).toMatchObject([{ repos: [{ name: "payments-api" }] }]);
    page.done();
  });

  it("can be tried again after a refusal, and not after an answer that names no session", async () => {
    const page = await ready();
    await page.write("Fix it");
    stub.answerCreate({ status: 429, title: "Too Many", detail: "five sessions run already" }, 429);
    await page.key({ metaKey: true });
    expect(page.text()).toContain("five sessions run already");
    stub.answerCreate({}, 202);
    await page.key({ metaKey: true });
    await page.key({ metaKey: true });
    expect(stub.posts).toHaveLength(2);
    expect(go).not.toHaveBeenCalled();
    page.done();
  });

  it("starts nothing when the text could not be handed over", async () => {
    const page = await ready();
    await page.write("Fix it");
    sessionStorage.clear();
    await page.key({ ctrlKey: true });
    expect(stub.posts).toEqual([]);
    expect(page.text()).toContain("More options");
    page.done();
  });

  it("asks what the user wants to work on", async () => {
    const page = await ready();
    const box = page.q("start-text") as HTMLTextAreaElement;
    expect(box.placeholder).toBe("What do you want to work on?");
    expect(box.getAttribute("aria-label")).toBe("What do you want to work on?");
    page.done();
  });

  it("loads models lazily, shows the account default, and sends the selected model", async () => {
    const page = await open();
    stub.signedIn("u", "anthropic/claude-sonnet-4");
    await settle();
    stub.list([recent]);
    await settle();
    const box = page.q("start-text") as HTMLTextAreaElement;
    box.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
    box.value = "Fix the login test";
    box.dispatchEvent(new Event("input", { bubbles: true }));
    await settle();

    expect(stub.asked).not.toContain("/api/v1/models");
    const trigger = page.q("model-picker-value") as HTMLButtonElement;
    expect(trigger.textContent).toContain("Your default (anthropic/claude-sonnet-4)");

    trigger.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true }));
    trigger.click();
    await settle();
    expect(stub.asked).toContain("/api/v1/models");
    expect(page.q("start-model")!.closest(".overflow-visible")).not.toBeNull();

    const options = [...document.querySelectorAll<HTMLButtonElement>('[data-testid="model-picker-option"]')];
    const opus = options.find((o) => o.textContent?.includes("claude-opus-4"))!;
    opus.click();
    await settle();

    box.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", ctrlKey: true, bubbles: true, cancelable: true }));
    await settle();
    expect(stub.posts).toEqual([
      {
        repos: [{ platform: "github", owner: "acme", name: "web" }],
        model: "anthropic/claude-opus-4",
      },
    ]);
    page.done();
  });
});
