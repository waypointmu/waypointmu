// SPDX-License-Identifier: GPL-3.0-or-later
// @waypointmu/api — items.d.ts: wpmu.items, the world's persistent item tree (pkg/itemtree): the
// player's own triggers, aliases, timers, keys, buttons and scripts and the ones each package
// brought, in trees of groups. The same tree Lua's wpmu.items and Mudlet's permanent items
// (permAlias, findItems, ancestors, ...) use. A package's realm makes items owned by the package
// ("pkg:<id>") and may change or remove only its own. Calls throw when the world has no tree.

export type ItemKind = "trigger" | "timer" | "alias" | "button" | "script" | "key";

export type PatternType = "substring" | "regex" | "begin" | "exact" | "lua" | "spacer" | "colour" | "prompt";

export interface Pattern { type: PatternType; text: string }

export interface ItemSpec {
  name: string;
  /** The id of the group (of the same kind) to put it in; omitted: the top of the tree. */
  parent?: number;
  script?: string;
  command?: string;
  /** Default true. */
  active?: boolean;
  folder?: boolean;
  /** Triggers: a plain string is a substring pattern. */
  patterns?: Array<Pattern | string>;
  /** Aliases. */
  regex?: string;
  /** Timers, in seconds. */
  interval?: number;
  /** Keys: Qt key code and modifier flags (as Mudlet's mudlet.key / mudlet.keymodifier). */
  key?: number;
  mods?: number;
}

export interface ItemInfo {
  id: number;
  kind: ItemKind;
  name: string;
  /** "profile" (the player's) or "pkg:<id>". */
  owner: string;
  active: boolean;
  folder: boolean;
  parent?: number;
  script: string;
  command: string;
  patterns?: Pattern[];
  regex?: string;
  interval?: number;
  key?: number;
  mods?: number;
  children: number[];
}

export interface Items {
  /** Adds an item; answers its id. */
  add(kind: ItemKind, spec: ItemSpec): number;
  get(kind: ItemKind, id: number): ItemInfo;
  /** Ids of the items whose name is (exact, default) or holds name, in id order. */
  find(kind: ItemKind, name: string, opts?: { exact?: boolean; caseSensitive?: boolean }): number[];
  /** The groups above it, nearest first. */
  ancestors(kind: ItemKind, id: number): ItemInfo[];
  /** Switches it (default on); a group switched off holds back what is below it. */
  enable(kind: ItemKind, id: number, on?: boolean): true;
  /** Removes it with everything below it. */
  remove(kind: ItemKind, id: number): true;
}

/** wpmu.items */
export declare const items: Items;
