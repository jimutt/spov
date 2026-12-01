import { describe, expect, it } from "vitest";
import { SETTINGS_PAGES, mayOrganise, settingsGroups } from "./settingsnav";

/**
 * The settings navigation: every page in one group, the organisation's
 * only for an admin of a server that has one.
 *
 * @decision(DL-219)
 */
describe("the settings navigation", () => {
  const ids = (me: Parameters<typeof settingsGroups>[0]) =>
    settingsGroups(me).map(({ group, pages }) => [group, pages.map((p) => p.id)]);

  it("gives a member the account's and the sandboxes' pages", () => {
    expect(ids({ admin: false })).toEqual([
      ["Account", ["defaults", "identity", "tokens"]],
      ["Sandboxes", ["credentials", "routed", "templates"]],
    ]);
  });

  it("adds the organisation's pages for an admin, never before /me answers or on a local server", () => {
    expect(ids({ admin: true }).map(([g]) => g)).toEqual(["Account", "Sandboxes", "Organisation"]);
    expect(ids({ admin: true })[2][1]).toEqual(["organisation", "people", "service-accounts"]);
    expect(mayOrganise(undefined)).toBe(false);
    expect(mayOrganise({ admin: true, local: true })).toBe(false);
    expect(ids({ admin: true, local: true }).map(([g]) => g)).toEqual(["Account", "Sandboxes"]);
  });

  it("addresses each page under /settings/, once", () => {
    const hrefs = SETTINGS_PAGES.map((p) => p.href);
    expect(new Set(hrefs).size).toBe(hrefs.length);
    for (const h of hrefs) expect(h).toMatch(/^\/settings\/([a-z-]+\/)?$/);
    expect(SETTINGS_PAGES[0].href).toBe("/settings/");
  });
});
