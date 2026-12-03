// SPDX-License-Identifier: GPL-3.0-or-later
// @waypointmu/api — input.d.ts: wpmu.input (the world's input line in the front end,
// head.InputLine) and wpmu.settings (the world's settings, world.ScriptSettings); lang/js
// api_input.go, docs/design/03-go-client-api.md. The same calls exist in Lua (wpmu.input,
// wpmu.settings; there a refused call answers nil and why instead of throwing). Shape changes bump
// core.APIVersion (8).

/** The world's input line: the bar the player types commands into. Every call throws "no input
 * line in this client" when the client has none (headless). */
export interface InputAPI {
  /** The text in the input line; "" while the game asks for hidden input (a password). */
  get(): string;
  /** Replaces the text (while hidden input is asked for, it goes into what is typed unseen). */
  set(text: string): true;
  /** Adds text at the end. */
  append(text: string): true;
  /** Empties the input line. */
  clear(): true;
  /** Selects all of the text. */
  select(): true;
  /** Adds a word Tab completion offers besides the front end's own. */
  suggest(word: string): true;
  unsuggest(word: string): true;
  clearSuggestions(): true;
  /** Adds a word Tab completion never offers. */
  block(word: string): true;
  unblock(word: string): true;
  clearBlocks(): true;
  /** Both lists, sorted. */
  completions(): { suggest: string[]; block: string[] };
}

/** The world's settings: its /worldset values, then the client's preference kecho (a TF
 * variable; no other TF variable is readable). A script reads every one; it changes only its
 * own, named "scriptvar_..." (kept with the world's settings), and the preference kecho. Values are printable text without %, $ or \,
 * at most 4096 bytes; a refused change throws. Every call throws "settings are not available in
 * this client" when the client has none. */
export interface SettingsAPI {
  /** The value, or undefined when the setting is not set. */
  get(name: string): string | undefined;
  /** true, or throws. A boolean is stored as "on" / "off". */
  set(name: string, value: string | number | boolean): true;
  /** Removes a scriptvar_ value. */
  unset(name: string): true;
  /** The world's /worldset values by name. */
  list(): Record<string, string>;
}
