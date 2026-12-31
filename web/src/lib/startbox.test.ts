import { describe, expect, it } from "vitest";
import type { Session } from "./format";
import type { PlatformTier, Repo } from "./jobform";
import { namedIn, offered } from "./startbox";

const repo = (full: string, over: object = {}) => {
  const [owner, name] = full.split("/");
  return { platform: "github", owner, name, private: false, archived: false, via: ["user"], ...over } as unknown as Repo;
};
const session = (day: number, ...repos: Repo[]) => ({ created_at: `2026-12-${10 + day}T00:00:00Z`, repos }) as unknown as Session;
const names = (rs: { owner: string; name: string }[]) => rs.map((r) => `${r.owner}/${r.name}`);

// @decision(DL-314)
describe("the repositories the start box offers", () => {
  it("are the newest sessions' first, then the rest", () => {
    const got = offered([session(1, repo("a/old")), session(3, repo("a/new"), repo("a/old"))], [repo("a/old"), repo("b/other"), repo("a/new")]);
    expect(names(got.recent)).toEqual(["a/new", "a/old"]);
    expect(names(got.others)).toEqual(["b/other"]);
  });
  it("leave out what a launch from the browser cannot use, and what no forge has", () => {
    const platforms = [{ platform: "github", tier: "user" }] as PlatformTier[];
    const org = repo("a/org", { via: ["org"] });
    const got = offered([session(1, org, repo("me/local", { platform: "" }))], [org, repo("a/gone", { archived: true }), repo("a/ok")], platforms);
    expect(names(got.recent)).toEqual([]);
    expect(names(got.others)).toEqual(["a/ok"]);
  });
});

describe("the repository a text names", () => {
  const repos = [repo("acme/api"), repo("acme/payments-api"), repo("acme/web-tools"), repo("acme/web")];
  const named = (text: string) => namedIn(text, repos)?.name;
  it("is a whole name, the longest there is", () => {
    expect(named("Fix the login in Payments-API.")).toBe("payments-api");
    expect(named("look at web-tools, not web")).toBe("web-tools");
    expect(named("the cobweb-tools thing")).toBeUndefined();
  });
  it("is no plain word or part of a path, unless it stands where a repository is named", () => {
    expect(named("the web is slow")).toBeUndefined();
    expect(named("see src/web/x.ts and web-tools/readme")).toBeUndefined();
    expect(named("make it faster in web")).toBe("web");
    expect(named("the web repo is slow")).toBe("web");
    expect(named("acme/api is slow")).toBe("api");
  });
  it("is the one named in full before any other, and none when two share the name", () => {
    expect(named("in acme/web, as payments-api does")).toBe("web");
    const two = [repo("acme/api-server"), repo("sam/api-server")];
    expect(namedIn("fix sam/api-server", two)?.owner).toBe("sam");
    expect(namedIn("fix api-server", two)).toBeUndefined();
  });
});
