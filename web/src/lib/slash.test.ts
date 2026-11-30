import { describe, expect, it } from "vitest";
import { MaxShown, attached, listNote, matches, pick, slashQuery, type Skill } from "./slash";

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
