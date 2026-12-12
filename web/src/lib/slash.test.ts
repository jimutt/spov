import { describe, expect, it } from "vitest";
import { MaxShown, attached, labelled, listNote, matches, pick, row, slashQuery, type Skill } from "./slash";

/** @decision(DL-211) */
describe("the skill autocomplete", () => {
  const skills: Skill[] = [
    { id: "opencode", name: "OpenCode", description: "About OpenCode" },
    { id: "review", name: "review", description: "Review a diff" },
    { id: "pre-review", name: "pre-review" },
  ];

  it("opens only for a slash that starts the message, while the caret is in its token", () => {
    expect(slashQuery("/", 1)).toBe("");
    expect(slashQuery("/rev", 4)).toBe("rev");
    expect(slashQuery("/rev the diff", 2)).toBe("rev");
    expect(slashQuery("/rev ", 5)).toBeNull();
    expect(slashQuery("/rev the diff", 9)).toBeNull();
    expect(slashQuery(" /rev", 5)).toBeNull();
    expect(slashQuery("see /rev", 8)).toBeNull();
    expect(slashQuery("/rev", 0)).toBeNull();
  });

  it("offers ids and names that start with the query before those that contain it", () => {
    expect(matches(skills, "rev").map((s) => s.id)).toEqual(["review", "pre-review"]);
    expect(matches(skills, "OPEN").map((s) => s.id)).toEqual(["opencode"]);
    expect(matches(skills, "").length).toBe(3);
    const many = Array.from({ length: 20 }, (_, i) => ({ id: `s${i}`, name: `s${i}` }));
    expect(matches(many, "s")).toHaveLength(MaxShown);
  });

  it("writes /id in place of the token and remembers it only while it stays as written", () => {
    const { text, picked } = pick("/rev the diff", skills[1]);
    expect(text).toBe("/review the diff");
    const sends = (t: string, p: typeof picked | null) => attached(t, p).attach;
    expect(sends(text, picked)).toEqual([{ id: "review", start: 0, end: 7 }]);
    expect(attached(text, picked).names).toEqual([{ id: "review", name: "review" }]);
    expect(sends("/review", picked)).toEqual([{ id: "review", start: 0, end: 7 }]);
    expect(sends("/reviews the diff", picked)).toEqual([]);
    expect(sends("/revie the diff", picked)).toEqual([]);
    expect(sends(" /review the diff", picked)).toEqual([]);
    expect(sends("/review the diff", null)).toEqual([]);
    expect(pick("/", skills[0]).text).toBe("/opencode ");
    expect(pick("/rev\nline two", skills[1]).text).toBe("/review\nline two");
  });

  it("counts the mention in UTF-16 units, as the server takes it", () => {
    const { text, picked } = pick("/", { id: "réview😀", name: "r" });
    expect(attached(text, picked).attach[0].end).toBe("/réview😀".length);
  });

  it("says why there is nothing to pick", () => {
    expect(listNote("loading", [], "")).toBe("Loading skills…");
    expect(listNote("failed", [], "")).toBe("Skills could not be read");
    expect(listNote("ready", [], "")).toBe("Skills are listed once the conversation has started");
    expect(listNote("ready", skills, "zzz")).toBe("No skill named zzz");
    expect(listNote("ready", skills, "rev")).toBe("");
  });
});

/** @decision(DL-264) */
describe("a skill's repository in the list", () => {
  const multi: Skill[] = [
    { id: "opencode", name: "OpenCode" },
    { id: "lookup", name: "lookup", repo: "dld-kit" },
    { id: "spov:lookup", name: "spov:lookup", repo: "spov" },
    { id: "spov:deploy", name: "spov:Deploy", repo: "spov" },
  ];

  it("labels the rows only when the skills come from two repositories or more", () => {
    expect(labelled(multi)).toBe(true);
    expect(labelled([{ id: "a", name: "a", repo: "spov" }, { id: "b", name: "b", repo: "spov" }, { id: "opencode", name: "OpenCode" }])).toBe(false);
    expect(labelled([])).toBe(false);
  });

  it("draws the name without its repository's prefix and the id only when they do not say it", () => {
    expect(row(multi[0], true)).toEqual({ name: "OpenCode", id: "opencode", repo: null });
    expect(row(multi[1], true)).toEqual({ name: "lookup", id: null, repo: "dld-kit" });
    expect(row(multi[2], true)).toEqual({ name: "lookup", id: null, repo: "spov" });
    expect(row(multi[3], true)).toEqual({ name: "Deploy", id: "spov:deploy", repo: "spov" });
  });

  it("draws an unlabelled list as before", () => {
    expect(row(multi[2], false)).toEqual({ name: "spov:lookup", id: null, repo: null });
    expect(row(multi[3], false)).toEqual({ name: "spov:Deploy", id: "spov:deploy", repo: null });
  });

  it("ranks a prefixed skill with the bare ones by its shown name", () => {
    expect(matches(multi, "look").map((s) => s.id)).toEqual(["lookup", "spov:lookup"]);
    expect(matches(multi, "spov:").map((s) => s.id)).toEqual(["spov:lookup", "spov:deploy"]);
  });
});

/** @decision(DL-261) */
describe("the composer's own commands", () => {
  it("offers /compact ahead of skills, keyed apart from a skill of the same name", async () => {
    const { options, pickCommand, Commands } = await import("./slash");
    const skills: Skill[] = [{ id: "compact", name: "compact" }, { id: "review", name: "review" }];
    expect(options(skills, "comp").map((o) => o.key)).toEqual(["command:compact", "skill:compact"]);
    expect(options(skills, "rev").map((o) => o.key)).toEqual(["skill:review"]);
    expect(options([], "").map((o) => o.key)).toEqual(["command:compact"]);
    const many = Array.from({ length: 20 }, (_, i) => ({ id: `s${i}`, name: `s${i}` }));
    expect(options(many, "")).toHaveLength(MaxShown);
    expect(options(many, "")[0].key).toBe("command:compact");
    expect(pickCommand(Commands[0])).toBe("/compact");
    // A command the query only appears in comes after the skills it starts.
    const pac: Skill[] = [{ id: "pack", name: "pack" }];
    expect(options(pac, "pac").map((o) => o.key)).toEqual(["skill:pack", "command:compact"]);
  });

  it("says nothing of a missing skill when a command matches", () => {
    expect(listNote("ready", [{ id: "review", name: "review" }], "comp", 1)).toBe("");
    expect(listNote("ready", [{ id: "review", name: "review" }], "zzz", 0)).toBe("No skill named zzz");
  });
});
