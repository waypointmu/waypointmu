// SPDX-License-Identifier: GPL-3.0-or-later
// @waypointmu/api — triggers.d.ts: wpmu.triggers.* and wpmu.stats(), the engine's trigger
// Registry as a script uses it (waypointmu/trigger; lang/js api.go addTrigger, matcher.go;
// docs/design/03-go-client-api.md, "trigger"). Shape changes bump core.APIVersion (8).

/**
 * One side of a colour condition: null or "ignore" (any colour), "default" (the default colour of
 * that side), a palette index 0-255, or "#rrggbb". Colours compare by identity: palette 2 does not
 * match "#008000".
 */
export type ColorSide = null | "ignore" | "default" | number | string;

/** A colour condition: the runs of characters whose colours satisfy both sides. Not both ignored. */
export type ColorCondition = { fg?: ColorSide; bg?: ColorSide } | string; // string: "fg:2,bg:default"

/** One more condition of an AND trigger: a text pattern or a colour condition. */
export type Condition =
  | { pattern: string; style?: "regex" | "substr" | "exact" | "begin"; nocase?: boolean }
  | { color: ColorCondition };

export interface TriggerEvent {
  /** The line (or, for an alias, the typed line). */
  line: string;
  /** The whole match first, then the groups. For a colour condition the first run, then every run. */
  groups: string[] | null;
  named: Record<string, string> | null;
  /** An AND trigger: each condition's groups, in order. */
  all?: string[][];
  /** Fired on a line the conditions did not match, because fireLength kept the trigger open. */
  open?: true;
}

export interface TriggerSpec {
  /** The pattern; may be left out when color is given. */
  pattern?: string;
  style?: "regex" | "substr" | "exact" | "begin";
  kind?: "line" | "prompt" | "alias";
  nocase?: boolean;
  name?: string;
  group?: string;
  priority?: number;
  /** 0 = unlimited; otherwise the number of firings left. */
  shots?: number;
  /** Match on colour instead of text (line and prompt triggers). */
  color?: ColorCondition;
  /** An AND trigger: these conditions must match too, in order, after the first. */
  and?: Condition[];
  /** Lines after the first condition's line the others may match on (default 0: the same line). */
  delta?: number;
  /** Lines the trigger keeps firing on after a match, each with event.open set. */
  fireLength?: number;
  /** Return a string from an alias to rewrite the typed line. */
  fn: (event: TriggerEvent) => void | string;
}

/** Counts of one kind of definition. */
export interface KindStats {
  total: number;
  /** Made at run time by a script (every JS definition is). */
  temp: number;
  active: number;
}

export interface Stats {
  triggers: KindStats & { patterns: { total: number; active: number } };
  aliases: KindStats;
  timers: KindStats;
  keys: KindStats;
  scripts: KindStats;
}

export interface Triggers {
  /** Adds a trigger or alias; returns its handle. */
  add(spec: TriggerSpec): number;
  remove(handle: number): void;
  enable(handle: number, on: boolean): void;
}

/** The part of the wpmu global this file describes. */
export interface WpmuTriggersAPI {
  triggers: Triggers;
  /** This world's JS triggers, aliases and timers (the engine's stats capability). */
  stats(): Stats;
}
