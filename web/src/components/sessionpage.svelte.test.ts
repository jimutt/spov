import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";

// What has to outlive a moment in which the page cannot draw its session.
// The page's behaviour as a whole is in sessiondetail.svelte.test.ts.
Element.prototype.scrollTo ??= () => {};
const server = vi.hoisted(() => {
  const state = { fails: false, log: undefined as ReadableStreamDefaultController<Uint8Array> | undefined };
  const at = "2026-09-16T10:00:00Z";
  const job = {
    id: "j1", session_id: "ses_1", kind: "report", goal: "g", state: "running", attempt: 1, created_at: at, updated_at: at,
    deliverables: [{ kind: "report", status: "verified", path: "f.md", title: "Findings" }],
  };
  const json = (b: unknown, status = 200) =>
    new Response(JSON.stringify(b), { status, headers: { "content-type": "application/json" } });
  globalThis.fetch = (async (input: RequestInfo | URL) => {
    const req = input instanceof Request ? input : new Request(String(input));
    const { pathname } = new URL(req.url);
    if (req.method === "DELETE") return json({ title: "no", detail: "cancel was refused" }, 409);
    if (pathname.endsWith("/log")) {
      return new Response(new ReadableStream({ start: (c) => void (state.log = c) }), { headers: { "content-type": "text/event-stream" } });
    }
    if (pathname.endsWith("/messages")) return json({ conversations: [], warnings: [] });
    if (pathname.endsWith("/file")) return new Response("# Body of it");
    if (pathname === "/api/v1/jobs") return json({ jobs: [job] });
    if (pathname === "/api/v1/sessions/ses_1") {
      if (state.fails) return json({ title: "bad gateway" }, 502);
      return json({ id: "ses_1", name: "live", state: "running", repos: [], job: { id: "j1", kind: "report", state: "running" }, created_at: at, updated_at: at });
    }
    return new Response(null, { status: 404 });
  }) as typeof fetch;
  return state;
});
import SessionDetail from "./SessionDetail.svelte";

async function settle(): Promise<void> {
  for (let i = 0; i < 8; i++) await new Promise((r) => setTimeout(r, 1));
  flushSync();
}

// @decision(DL-315)
describe("a session that cannot be read for a moment", () => {
  let target: HTMLElement;
  let app: ReturnType<typeof mount>;
  let pos = 0;
  beforeEach(async () => {
    server.fails = false;
    history.replaceState({}, "", "/session/?id=ses_1");
    target = document.createElement("div");
    document.body.append(target);
    app = mount(SessionDetail, { target });
    await settle();
  });
  afterEach(() => {
    unmount(app);
    target.remove();
    sessionStorage.clear();
  });
  const press = async (label: string) => {
    [...target.querySelectorAll("button")].find((b) => b.textContent?.trim() === label)!.click();
    await settle();
  };
  // A rename in the log reads the session again.
  const readAgain = async () => {
    const frame = { name: "session.renamed", source: "opencode", text: "t", title: "t", at: "2026-09-16T11:00:00Z", pos: ++pos };
    server.log!.enqueue(new TextEncoder().encode(`event: log\ndata: ${JSON.stringify(frame)}\n\n`));
    await settle();
  };
  const report = () => target.querySelector('[role="dialog"][aria-label^="The report"]')?.textContent;

  it("still has the report that was open", async () => {
    await press("Read");
    expect(report()).toContain("Body of it");
    server.fails = true;
    await readAgain();
    expect(report(), "nothing is drawn over a page with no session").toBeUndefined();
    server.fails = false;
    await readAgain();
    expect(report()).toContain("Findings");
    expect(report()).toContain("Body of it");
  });

  it("still says why a job could not be cancelled", async () => {
    await press("Cancel job");
    await new Promise((r) => setTimeout(r, 600));
    server.fails = true;
    await press("Yes, cancel");
    expect(target.textContent).not.toContain("cancel was refused");
    server.fails = false;
    await readAgain();
    expect(target.textContent).toContain("cancel was refused");
  });

  it("shows no report of one user to the next", async () => {
    await press("Read");
    window.dispatchEvent(new Event("spov:other-user"));
    await settle();
    expect(report()).toBeUndefined();
  });
});
