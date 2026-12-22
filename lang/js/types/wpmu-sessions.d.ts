// SPDX-License-Identifier: GPL-3.0-or-later
// @waypointmu/api — wpmu.sessions and wpmu.exec: what only the client's own client-level extensions
// have (docs/design/28-client-level-packages.md; lang/js api_sessions.go, api_exec.go). Any other
// package gets a permission error from every call.

export interface ReconnectLogin {
  user: string;
  password: string;
  /** one line; "{user}" and "{password}" are filled in. Default "connect {user} {password}". */
  template?: string;
}

export interface WorldSession {
  readonly world: string;
  capture(cmds: string | string[], opts?: unknown): Promise<string[]>;
  send(text: string): void;
  reconnect(opts: { login: ReconnectLogin }): Promise<void>;
}

/** Needs worlds:session (official only) and session:capture / session:send / session:reconnect. */
export interface WpmuSessions {
  capture(world: string, cmds: string | string[], opts?: unknown): Promise<string[]>;
  /** one line, no line breaks */
  send(world: string, text: string): void;
  /**
   * Close the world's connection, connect it again without its saved login, wait for the login
   * screen, send the login line, resolve when the game has answered. The password is never
   * logged, echoed, kept in history or put in an error.
   */
  reconnect(world: string, opts: { login: ReconnectLogin }): Promise<void>;
  get(world: string): WorldSession;
}

export interface ExecSpec {
  /** absolute, clean path of a program the player allowed; `program` is the same */
  path?: string;
  program?: string;
  args?: string[];
  stdin?: string;
  /** default 30000, at most 120000 */
  timeoutMs?: number;
}
export interface ExecResult {
  exitCode: number;
  /** same as exitCode */
  code: number;
  stdout: string;
  stderr: string;
  timedOut: boolean;
  truncated: boolean;
}

/** Needs process (declared), a client-level official realm, and the program on the player's list. */
export interface WpmuExec {
  allowed(): string[];
  /** put the player's question; also wpmu.perm.request("exec:<path>", why) */
  allow(path: string, why: string): Promise<boolean>;
  run(spec: ExecSpec): Promise<ExecResult>;
  remove(path: string): void;
}

/** wpmu.worlds: the player's worlds and the fields an extension keeps on them (lang/js
 * api_worlds.go). Needs ui:worlds, which only the client's own extensions can hold. Each change
 * also needs no other permission. Events "world.opened" and "world.connected" ({name}) reach the
 * same extensions through wpmu.events.on. */
export namespace worlds {
  interface World { name: string; id: string; group: string; connected: boolean }
  interface FieldOption { value: string; label?: string }
  interface Field {
    /** lower-case letters, digits, - and _ (up to 32); the value is stored as ext.<package id>.<id> */
    id: string;
    label: string;
    type: "select" | "text" | "toggle";
    /** select: strings or {value, label}, or a function returning them (asked each time the dialog opens) */
    options?: (string | FieldOption)[] | (() => (string | FieldOption)[]);
    help?: string;
  }
  function list(): World[];
  function get(name: string): World | null;
  function getField(world: string, id: string): string | boolean | null;
  function setField(world: string, id: string, value: string | boolean | null): void;
  namespace fields {
    function register(field: Field): void;
    function unregister(id: string): void;
  }
}

/** wpmu.world.gplus: what GMCP+ presents in a world now (lang/js api_worldgplus.go). A world package
 * calls it with no argument; a client-level extension names the world and needs ui:worlds. */
export namespace world {
  type Role = "vitals" | "room" | "map" | "inventory" | "chat" | "group" | "status" | "other";
  interface GPlus { active: boolean; layout: string | null; views: { id: string; role: Role }[] }
  function gplus(world?: string): GPlus;
}

/** wpmu.widgets: the player's widgets (lang/js api_widgets.go). Needs ui:widgets. A world package
 * acts on its own world; a client-level extension names the world (also ui:worlds) and alone may
 * change rules. Rules only suggest: nothing is switched on or installed for the player. A widget
 * is suggested when its "when" tree holds and its "never" tree does not; a positive exact-world
 * condition in "when" wins over "never". */
export namespace widgets {
  /** A condition: values are any-of. oob: message names (prefixes); game: kinds, families or TinyFugue
   * world types; world: world ids; text: text on ordinary lines (regex: values are patterns). */
  interface Condition { kind: "oob" | "game" | "world" | "text"; values: string[]; not?: boolean; regex?: boolean; labels?: string[] }
  /** A group: all (AND) or any (OR) of its items, optionally negated; up to 6 levels and 64 parts. */
  interface Group { op: "all" | "any"; not?: boolean; items: Node[] }
  type Node = Group | Condition;
  interface Rules { when: Node | null; never: Node | null }
  interface Widget { id: string; name: string; package?: string; builtIn: boolean; installed: boolean; on: boolean; onAll: boolean; rules: string }
  function list(opts?: { world?: string }): Widget[];
  function set(world: string, id: string, on: boolean): void;
  namespace rules {
    function get(id: string): Rules;
    function set(id: string, rules: Partial<Rules>): void;
  }
}
