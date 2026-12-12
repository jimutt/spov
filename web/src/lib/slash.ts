/**
 * The composer's skill autocomplete: when a list opens, what it offers,
 * and what a pick writes and remembers. Pure functions, so vitest
 * reaches them; the composer only draws them.
 *
 * @decision(DL-211)
 */
import type { components } from "./api/types";

/** A skill the session's sandbox offers, as the server lists it. */
export type Skill = components["schemas"]["SkillView"];

/** A skill a message attaches, as the API takes it. */
export type SteerSkill = components["schemas"]["SteerSkill"];

/** How many rows the list shows at most. */
export const MaxShown = 8;

/**
 * A command the composer itself runs, offered in the list beside the
 * sandbox's skills.
 *
 * @decision(DL-261)
 */
export interface Command {
  id: string;
  name: string;
  description: string;
}

/** The composer's own commands. @decision(DL-261) */
export const Commands: readonly Command[] = [
  { id: "compact", name: "compact", description: "Summarize older conversation to free context" },
];

/**
 * A row of the list: one of the composer's commands or one of the
 * sandbox's skills, keyed apart so a skill named like a command is still
 * its own row.
 *
 * @decision(DL-261)
 */
export type Option = { kind: "command"; key: string; command: Command } | { kind: "skill"; key: string; skill: Skill };

/**
 * options are the rows a query offers: the commands it starts first, so
 * one is never pushed out of the list, then the skills it matches, then
 * the commands it only appears in, at most MaxShown in all.
 *
 * @decision(DL-261)
 */
export function options(skills: readonly Skill[], query: string): Option[] {
  const q = query.toLowerCase();
  const command = (c: Command): Option => ({ kind: "command", key: `command:${c.id}`, command: c });
  const out: Option[] = Commands.filter((c) => c.id.startsWith(q)).map(command);
  for (const s of matches(skills, query)) out.push({ kind: "skill", key: `skill:${s.id}`, skill: s });
  out.push(...Commands.filter((c) => !c.id.startsWith(q) && c.name.includes(q)).map(command));
  return out.slice(0, MaxShown);
}

/**
 * pickCommand writes `/<id>` as the whole message, with nothing after
 * it, since a command takes no words.
 *
 * @decision(DL-261)
 */
export function pickCommand(command: Command): string {
  return `/${command.id}`;
}

/**
 * slashQuery is what follows the `/` when the message's first token
 * starts with one and the caret is in that token, or null when no list
 * should open. The token must start the message: nothing opens for a
 * `/` elsewhere, or after leading space.
 */
export function slashQuery(text: string, caret: number): string | null {
  if (!text.startsWith("/")) return null;
  const end = tokenEnd(text);
  // A caret past the token (a space typed after it) closes the list.
  if (caret < 1 || caret > end) return null;
  return text.slice(1, end);
}

/** tokenEnd is where the message's first token ends. */
function tokenEnd(text: string): number {
  const m = /\s/.exec(text);
  return m ? m.index : text.length;
}

/**
 * matches are the skills whose id, name or shown name starts with the
 * query, then those whose id or name contains it, case-insensitively, at
 * most MaxShown. The shown name is the one without its repository, so
 * `/lookup` ranks `spov:lookup` with the bare ones.
 */
export function matches(skills: readonly Skill[], query: string): Skill[] {
  const q = query.toLowerCase();
  const starts: Skill[] = [];
  const contains: Skill[] = [];
  for (const s of skills) {
    const id = s.id.toLowerCase();
    const name = s.name.toLowerCase();
    const shown = shownName(s).toLowerCase();
    if (id.startsWith(q) || name.startsWith(q) || shown.startsWith(q)) starts.push(s);
    else if (id.includes(q) || name.includes(q)) contains.push(s);
  }
  return [...starts, ...contains].slice(0, MaxShown);
}

/**
 * labelled says whether the list names each skill's repository: only
 * when its skills come from two repositories or more, so a session with
 * one draws its rows as before.
 *
 * @decision(DL-264)
 */
export function labelled(skills: readonly Skill[]): boolean {
  const repos = new Set<string>();
  for (const s of skills) if (s.repo) repos.add(s.repo);
  return repos.size > 1;
}

/** shownName is a skill's name without a `<repo>:` its repository gave it. */
function shownName(skill: Skill): string {
  const prefix = skill.repo ? `${skill.repo}:` : "";
  return prefix && skill.name.startsWith(prefix) && skill.name.length > prefix.length ? skill.name.slice(prefix.length) : skill.name;
}

/**
 * row is what the list draws for a skill: its name without the
 * repository's prefix, the `/id` only when the name and the repository
 * do not already say it, and the repository when the list is labelled.
 *
 * @decision(DL-264)
 */
export function row(skill: Skill, labels: boolean): { name: string; id: string | null; repo: string | null } {
  const repo = labels && skill.repo ? skill.repo : null;
  const name = repo ? shownName(skill) : skill.name;
  const said = repo ? [name, `${repo}:${name}`] : [name];
  return { name, id: said.includes(skill.id) ? null : skill.id, repo };
}

/** A picked skill and the token it wrote, which must stay as written. */
export interface Picked {
  id: string;
  name: string;
  token: string;
}

/**
 * pick writes `/<id> ` in place of the message's first token and
 * remembers the skill by that token.
 */
export function pick(text: string, skill: Skill): { text: string; picked: Picked } {
  const token = `/${skill.id}`;
  const rest = text.slice(tokenEnd(text));
  // A space after the token, unless the person already wrote one (a
  // line break stays a line break).
  const joined = /^\s/.test(rest) ? rest : ` ${rest}`;
  return { text: token + joined, picked: { id: skill.id, name: skill.name, token } };
}

/**
 * attached is what a send carries for the remembered skill: nothing
 * once the text no longer starts with its token followed by a space or
 * the end, so what is sent always matches what is written. The mention
 * is counted in UTF-16 units, as the server takes it.
 */
export function attached(text: string, picked: Picked | null): { attach: SteerSkill[]; names: { id: string; name: string }[] } {
  const none = { attach: [], names: [] };
  if (!picked || !text.startsWith(picked.token)) return none;
  const after = text.charAt(picked.token.length);
  if (after !== "" && !/\s/.test(after)) return none;
  return { attach: [{ id: picked.id, start: 0, end: picked.token.length }], names: [{ id: picked.id, name: picked.name }] };
}

/**
 * The words the list draws while it has nothing to pick: loading, a
 * failed read, an empty list before the first message, or no match.
 */
export function listNote(state: "loading" | "failed" | "ready", skills: readonly Skill[], query: string, offered = 0): string {
  switch (state) {
    case "loading":
      return "Loading skills…";
    case "failed":
      return "Skills could not be read";
  }
  if (skills.length === 0) return "Skills are listed once the conversation has started";
  // A command the query matches is enough to say nothing. @decision(DL-261)
  if (matches(skills, query).length === 0 && offered === 0) return `No skill named ${query}`;
  return "";
}
