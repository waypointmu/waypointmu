// SPDX-License-Identifier: GPL-3.0-or-later
// @waypointmu/api — cmcp.d.ts: wpmu.cmcp.*, the engine's CMCP core as a script reads it
// (docs/design/09-cmcp-0.3.md 4.3, api 1 of the CMCP surface; waypointmu/cmcp, lang/js
// api_cmcpcore.go), and a package's own storage (localStorage, wpmu.store; lang/js api_storage.go).
// Every value is a copy: nothing a script does applies a protocol rule. Shape changes bump
// core.APIVersion (5).

/** The protocol state (waypointmu cmcp.View). */
export interface CmcpState {
  /** "0.2" (0.3 later); "" before negotiation. */
  edition: string;
  /** declared | hello_sent | ready | closed ... ; "none" when the world has no CMCP connection. */
  state: string;
  text_client: boolean;
  /** A new generation after a scope reset: presentation state ($ui) starts again. */
  generation: number;
  server?: { server: string; game: string; build?: string };
  /** The render class this client announced: cell | gpu | headless. */
  kind: string;
  alert: string;
  title: string;
  readonly: boolean;
  scopes: Record<string, { title?: string; owner: ScopeOwner | null }>;
  /** The context stack, bottom first. */
  contexts: CmcpContext[];
  /** The active context's key ("" none) and its effective layout. */
  active: string;
  layout: string;
  screen: { id: string; resolved: string; pack_id?: string; fallback: boolean };
  /** The screen menu of the active context. */
  screens: { id: string; title: string; available: boolean; active: boolean }[];
  local_screen: string;
  /** Verbs offered now. */
  commands: string[];
  /** The definition's context types. */
  types: Record<string, Record<string, unknown>>;
  /** The definition's layout packs. */
  layouts: { id: string; version?: string; sha256?: string }[];
  /** Verified layout packs held, by id. */
  packs: string[];
  /** Packages subscribed now. */
  subs: string[];
  ambience: boolean;
  /** The active context's effective level: 1 text, 2 widgets, 3 full. */
  level: number;
  notice?: { id: string; kind: string; text: string; state?: string; done?: number; total?: number };
}

export interface ScopeOwner {
  id: string;
  epoch: number;
  name?: string;
  ai?: boolean;
  [k: string]: unknown;
}

export interface CmcpContext {
  key: string;
  ctx: number;
  type: string;
  scope?: string;
  id?: string;
  name?: string;
  title?: string;
  layout?: string;
  layouts?: string[];
  level?: number;
  commands?: string[];
  data?: unknown;
  readonly?: boolean;
  manned_by?: string;
  theme?: string;
  priority: number;
  active: boolean;
  effective_layout: string;
  ambient_on: boolean;
  surface: string;
}

/** A verb of the catalogue (Cobra.Welcome commands). */
export interface CommandSpec {
  name: string;
  consoles: string[];
  mutating: boolean;
  class?: "action" | "continuous";
  text: string;
  args: Record<string, unknown>;
  rate_per_s?: number;
  [k: string]: unknown;
}

/** wpmu.cmcp.cmd's answer: the game's Cobra.Reply, or err "no_answer" after 10 s. */
export interface CmcpReply {
  ok: boolean;
  cmd: string;
  id?: number;
  err?: string;
  hint?: string;
  hint_cmd?: string;
  result?: Record<string, unknown>;
  echo?: string;
}

export type CmcpEvent = "change" | "data" | "event" | "sound" | "ready" | "bye" | "notice" | "reply" | "echo";

export interface CmcpAPI {
  state(): CmcpState;
  edition(): string;
  /** The definition in force, null when none. */
  definition(): Record<string, unknown> | null;
  /** The command catalogue in the server's order. */
  commands(): CommandSpec[];
  scopes(): CmcpState["scopes"];
  contexts(): CmcpContext[];
  /** A data package's current document (merged, checked); with no argument, every document. */
  data(pkg?: string): unknown;
  /** A verified pack of this connection: its text (JSON for layout and theme packs), null when not held. */
  pack(id: string): { id: string; kind: "layout" | "theme"; text: string } | null;
  /**
   * Events: change (), data (pkgs: string[]), event (Cobra.Event), sound (requests), ready (),
   * bye (why: string, CMCP is not in use), notice (text), reply (CmcpReply), echo (typed form of a
   * command a script sent). Returns a handle for off.
   */
  on(event: CmcpEvent, fn: (...args: any[]) => void): number;
  off(handle: number): void;
  subscribe(pkg: string, opts?: { rate_ms?: number }): void;
  unsubscribe(pkg: string): void;
  /** A catalogue verb: checked (catalogue, args, rate) by the core, then Cobra.Cmd; settles with the reply. */
  cmd(verb: string, args?: Record<string, unknown>, opts?: { text?: string }): Promise<CmcpReply>;
  /** Tells the game the player closed the active context (it decides). */
  close(reason?: string): void;
  /** The player's local screen choice for the active context; "" returns to the game's choice. */
  show(screen: string): void;
}

/** A package's private key/value store in its world (async, JSON values). */
export interface StoreAPI {
  get(key: string): Promise<unknown>;
  set(key: string, value: unknown): Promise<void>;
  delete(key: string): Promise<void>;
  keys(prefix?: string): Promise<string[]>;
  /** The package's own SQLite database in its world (the same file as the key/value store). */
  db: StoreDB;
}

/**
 * SQL on the package's own database (store.DB). Arguments bind to `?` placeholders: a whole
 * number binds as INTEGER, a boolean as 1 or 0, an object or array as its JSON text. A failure
 * rejects with SQLite's own message ("no such table: x"). The store's safety rules hold: no ATTACH
 * of a file, no extension loading (03-go-client-api.md, store).
 */
export interface StoreDB {
  /** The rows, each an object keyed by column name (BLOBs as strings). */
  query(sql: string, ...args: unknown[]): Promise<Record<string, unknown>[]>;
  /** Runs a statement: the rows it changed and the last rowid inserted. */
  exec(sql: string, ...args: unknown[]): Promise<{ changes: number; lastId: number }>;
}

declare global {
  /**
   * The standard Storage interface, private to the package in its world: strings only, synchronous,
   * kept across reconnects and restarts. Over the quota (5 MiB by default) setItem throws a
   * QuotaExceededError. There is no sessionStorage: package memory covers a connection.
   */
  const localStorage: {
    getItem(key: string): string | null;
    setItem(key: string, value: string): void;
    removeItem(key: string): void;
    clear(): void;
    key(index: number): string | null;
    readonly length: number;
  };
}
