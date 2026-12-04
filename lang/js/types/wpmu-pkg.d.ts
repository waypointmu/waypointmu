// SPDX-License-Identifier: GPL-3.0-or-later
// @waypointmu/api — pkg.d.ts: wpmu.pkg.settings, the package's own settings (lang/js
// api_pkgsettings.go; docs/design/25-package-scope-activation.md 5.1, phase H; APIVersion 15).
// The manifest's "settings" list declares them; the user sets them per world (a world package)
// or once for the client (a client-wide package; its perWorld settings per world) with
// /package settings or the Package Manager's Settings section. Lua has the same calls.

/** A setting's value: bool, int and number are numbers or booleans; string, choice, colour ("#rrggbb") strings. */
export type SettingValue = boolean | number | string;

/** One declared setting, as wpmu.pkg.settings.schema() lists it. */
export interface SettingSpec {
  key: string;
  type: "bool" | "int" | "number" | "string" | "choice" | "colour";
  default: SettingValue;
  label: string;
  help: string;
  choices?: string[];
  min?: number;
  max?: number;
  /** Never shown to the user in lists, never sent to other computers; the package reads it. */
  secret: boolean;
  /** A client-wide package's setting kept per world. */
  perWorld: boolean;
}

export interface PkgSettings {
  /** wpmu.pkg.settings(): every value in force (defaults filled in), secrets included. */
  (): Record<string, SettingValue>;
  get(key: string): SettingValue;
  /** Checked against the schema (type, choices, min/max); throws when refused. Returns the value stored. */
  set(key: string, value: SettingValue): SettingValue;
  /** Back to the default; no key: every one. */
  reset(key?: string): void;
  schema(): SettingSpec[];
  /** Called after each change, by the user or the package itself. Returns a handle for off. */
  on(fn: (key: string, value: SettingValue) => void): number;
  off(handle: number): boolean;
}

export declare const pkg: { settings: PkgSettings };
