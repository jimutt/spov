// The settings pages and the navigation between them. Each page is a
// static page of its own; this list is the navigation's order.
//
// @decision(DL-219)

export type SettingsGroup = "Account" | "Sandboxes" | "Organisation";

export type SettingsPage = {
  id: string;
  href: string;
  label: string;
  group: SettingsGroup;
};

export const SETTINGS_PAGES: readonly SettingsPage[] = [
  { id: "defaults", href: "/settings/", label: "Defaults", group: "Account" },
  { id: "identity", href: "/settings/identity/", label: "Git identity", group: "Account" },
  { id: "tokens", href: "/settings/tokens/", label: "Access tokens", group: "Account" },
  { id: "credentials", href: "/settings/credentials/", label: "Credentials", group: "Sandboxes" },
  { id: "routed", href: "/settings/routed/", label: "Routed credentials", group: "Sandboxes" },
  { id: "templates", href: "/settings/templates/", label: "Templates", group: "Sandboxes" },
  { id: "organisation", href: "/settings/organisation/", label: "GitHub App", group: "Organisation" },
  { id: "people", href: "/settings/people/", label: "People", group: "Organisation" },
  { id: "service-accounts", href: "/settings/service-accounts/", label: "Service accounts", group: "Organisation" },
];

type Caller = { admin: boolean; local?: boolean } | undefined;

/**
 * mayOrganise says whether the caller gets the organisation's pages: an
 * admin, on a server that has an organisation. Unknown until /me
 * answers, which is no.
 */
export function mayOrganise(me: Caller): boolean {
  return !!me && me.admin && !me.local;
}

/** The navigation's groups for the caller, in order, none empty. */
export function settingsGroups(me: Caller): { group: SettingsGroup; pages: SettingsPage[] }[] {
  const groups: SettingsGroup[] = ["Account", "Sandboxes"];
  if (mayOrganise(me)) groups.push("Organisation");
  return groups.map((group) => ({ group, pages: SETTINGS_PAGES.filter((p) => p.group === group) }));
}
