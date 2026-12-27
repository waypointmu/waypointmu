// SPDX-License-Identifier: GPL-3.0-or-later
// @waypointmu/api — ui.d.ts: the object-oriented WaypointMU UI API (docs/design/13-ui-api.md),
// as implemented by cairn (the client's own JavaScript library) over the Go window manager
// (waypointmu/ui/wm). Everything lives under wpmu.ui. Shape changes bump core.APIVersion.

export type Off = () => void;

/** A length: a number of cells, or "12c", "20px", "30%", "1fr", "auto", "100%-2c". */
export type Length = number | string;
export interface Size { w?: Length; h?: Length }

/** Theme roles: elements use roles, never raw colours. */
export type Role = "primary" | "secondary" | "tertiary" | "quaternary" | "accent" | "alert" | "info" | "text" | "background";

/** A data source: "gmcp:Char.Vitals.hp", "data:ops.target", "var:target". */
export type SourceString = string;
export type Source = SourceString | Computed;

/** Style uses theme roles. A Computed or source value binds the widget's own prop of that name (fill, color). */
export interface Style {
  fill?: Role | Computed | SourceString;
  color?: Role | Computed | SourceString;
  weight?: "normal" | "bold";
  italic?: boolean;
  border?: "none" | "line" | "rounded" | "double" | "heavy";
  [token: string]: unknown;
}

export interface LayoutProps {
  size?: Size; min?: Size; max?: Size;
  grow?: number;               // a share of free space (like "1fr")
  gap?: Length; pad?: Length;
  overflow?: "scroll" | "clip" | "wrap";
  collapse?: boolean;          // hides first when space is short
  order?: number;
}

/** Per-display overrides, chosen by the engine: front ends (gui, tui, reader, headless), size
 * classes (narrow: under 100 cells, wide: 160 or more) and supports() names (e.g. "image"). */
export type Variants<P> = { gui?: P; tui?: P; reader?: P; headless?: P; narrow?: P; wide?: P; [feature: string]: P | undefined };

export interface UIEvent<V = unknown> {
  type: string;            // press, change, select, pick, submit, toggle, resize, key, link, close
  target: Element | Window | null;
  value: V;
  contact?: unknown;       // pick on a Radar
  item?: unknown;          // select on a List/Tree/Table
  head?: string;
  stopPropagation(): void;
}

export interface Events {
  press: UIEvent; change: UIEvent; select: UIEvent; pick: UIEvent; submit: UIEvent<string>;
  toggle: UIEvent<boolean>; resize: UIEvent; key: UIEvent<string>; link: UIEvent<string>; close: UIEvent<null>;
}

export interface CommonProps extends LayoutProps {
  id?: string;
  visible?: boolean; enabled?: boolean; label?: string; role?: string; tooltip?: string;
  style?: Style;
  layout?: LayoutProps;
  variants?: Variants<Record<string, unknown>>;
}

/** The shared base of everything inside a window. */
export class Element {
  readonly id: string;
  readonly kind: string;      // "gauge", "label", ...
  readonly widget: string;    // the engine catalogue widget
  readonly parent: Container | null;
  visible: boolean; enabled: boolean; label: string; role: string; tooltip: string; style: Style;
  // widget props (present where the widget has them)
  text: unknown; value: unknown; max: number; items: unknown[]; fill: string; color: string;
  placeholder: string; contacts: unknown[]; lines: string[]; src: string; alt: string;
  /** Several props in one patch. */
  set(props: Record<string, unknown>): this;
  /** Live data, evaluated natively when the data changes; read-only from JS until unbind. */
  bind(prop: string, source: Source): this;
  unbind(prop: string): this;
  /** Listens (chainable); events bubble to containers, the window and the WindowManager. */
  on<E extends keyof Events>(ev: E, fn: (e: Events[E]) => void): this;
  off<E extends keyof Events>(ev: E, fn: (e: Events[E]) => void): this;
  variants(v: Variants<Record<string, unknown>>): this;
  /** A transition the renderer runs; no JavaScript per frame. */
  animate(prop: string, to: unknown, ms: number, ease?: "linear" | "ease" | "ease-in" | "ease-out"): this;
  dispose(): void;
}

export type Child = Element | string | null | undefined | false;

export class Container extends Element {
  readonly children: readonly Element[];
  add(...c: Child[]): this;
  insert(i: number, c: Child): this;
  remove(c: Element): this;
  clear(): this;
  find<T extends Element = Element>(id: string): T | undefined;
}

export class ConsoleElement extends Element {
  append(line: string): this;
  clear(): this;
}

// --- props ---

export interface StackProps extends CommonProps { dir?: "row" | "column" }
/** cols: a track list ("1fr 1fr 2fr", its count sets the columns) or a number. */
export interface GridProps extends CommonProps { cols?: string | number }
export interface SplitProps extends CommonProps { dir?: "row" | "column"; ratio?: number; resizable?: boolean }
export interface TabsProps extends CommonProps { selected?: number | string }
export interface NavItem { label: string; show: string }
/** top/bottom entries are templates: {name} reads the frame's vars (bind("vars", "gmcp:Ship.Info")). */
export interface FrameProps extends CommonProps {
  elbows?: ("tl" | "tr" | "bl" | "br")[];
  top?: string[]; bottom?: string[];
  nav?: NavItem[];
  log?: boolean;              // the LOG - EXPAND/SHRINK pill
}
/** max: the most lines kept; stamps: draw each line's arrival time before it, times[i] being line i's (ms since the epoch, 0 for none). */
export interface ConsoleProps extends CommonProps { scrollback?: number; max?: number; wrap?: boolean; font?: string; cmdline?: boolean; stamps?: boolean; times?: number[] }
export interface LabelProps extends CommonProps { text?: Source | string; align?: "left" | "center" | "right" }
export interface GaugeProps extends CommonProps { value?: number | Computed; max?: number | Computed; text?: string; vertical?: boolean; fill?: Role }
export interface ButtonProps extends CommonProps { text: string; verb?: Verb; role?: Role; key?: string }
export interface InputProps extends CommonProps { value?: string; placeholder?: string; secret?: boolean }
/** item: a field name the engine shows for each row (bound items) or a function (static items).
 * verbFor: a template filled from the selected row ("look {id}"), sent as player input. */
export interface ListProps<T = unknown> extends CommonProps { title?: string; items?: T[]; item?: string | ((it: T) => string); verbFor?: string; selectable?: boolean }
export interface TreeProps<T = unknown> extends CommonProps { items?: T[]; item?: string | ((it: T) => string) }
export interface TableProps<T = unknown> extends CommonProps { items?: T[]; columns?: string[] }
export interface MapProps extends CommonProps { zoom?: number }
export interface RadarProps extends CommonProps { rings?: number; kind?: "dish" | "square"; range?: number; heading?: number }
export interface ImageProps extends CommonProps { src: string; alt: string; fit?: "contain" | "cover" }
export interface SceneProps extends CommonProps { layers?: unknown[]; entities?: unknown; alt?: string }
export interface EditorProps extends CommonProps { value?: string; language?: string; readonly?: boolean; wrap?: boolean; tabsize?: number }
export interface MenuItem { label: string; key?: string; command?: string; sep?: boolean }
export interface Menu { label: string; items: MenuItem[] }
export interface StatusSegment { id?: string; text: string; align?: "left" | "right"; tone?: string }
export interface ElbowProps extends CommonProps { corner?: "tl" | "tr" | "bl" | "br"; color?: Role; text?: string; thickness?: number }
export interface BandProps extends CommonProps { text?: string; segments?: string[]; color?: Role; edge?: "top" | "bottom" }

// --- composition and widgets ---

export function Stack(props?: StackProps, ...c: Child[]): Container;
export function Grid(props?: GridProps, ...c: Child[]): Container;
export function Split(props: SplitProps, a: Child, b: Child): Container;
export function Tabs(props?: TabsProps, ...pages: Child[]): Container;
export function Frame(props?: FrameProps, ...c: Child[]): Container;
export function Console(p?: ConsoleProps): ConsoleElement;
export function Label(p?: LabelProps): Element;
export function Gauge(p?: GaugeProps): Element;
export function Button(p: ButtonProps): Element;
export function Input(p?: InputProps): Element;
export function List<T>(p?: ListProps<T>): Element;
export function Tree<T>(p?: TreeProps<T>): Element;
export function Table<T>(p?: TableProps<T>): Element;
export function Map(p?: MapProps): Element;
export function Radar(p?: RadarProps): Element;
export function Image(p: ImageProps): Element;
export function Scene(p: SceneProps): Element;
export function Editor(p?: EditorProps): Element;
export function Menubar(menus: Menu[]): Element;
export function Statusbar(segments: StatusSegment[]): Element;
export function Elbow(p?: ElbowProps): Element;
export function Band(p?: BandProps): Element;

// --- data and verbs ---

/** A small expression language, evaluated natively: arithmetic, comparisons, ?:, && || !,
 * string joining with +, and min max round floor ceil abs pct str upper lower len. Names resolve
 * to vars given here, then the element's own props, then the vars of its frame and ancestors. */
export class Computed { readonly expr: string; readonly vars: Record<string, SourceString> }
export function computed(expr: string, vars?: Record<string, SourceString>): Computed;
/** A command sent as player input when pressed: {name} reads args at the moment of the press. */
export class Verb { readonly template: string; readonly args: Record<string, unknown> }
export function verb(template: string, args?: Record<string, SourceString | string | number>): Verb;
export const data: { set(path: string, v: unknown): void; get(path: string): unknown };
/** Sends every queued change now (one batch per tree). Handlers flush on their own. */
export function flush(): void;

// --- windows, screens, the window manager ---

export type Surface = "tile" | "dock" | "float" | "tab" | "overlay" | "fullscreen" | "window";
export interface WindowOptions {
  id?: string; title?: string;
  surface?: Surface;                    // a display that cannot show it falls back: window → float → dock → tile
  dock?: "left" | "right" | "top" | "bottom"; tabGroup?: string;
  /** A small picture beside the title: a data:image URL of at most 32 KB. */
  icon?: string;
  size?: Size; min?: Size; max?: Size; at?: { x: Length; y: Length };
  resizable?: boolean; movable?: boolean; closable?: boolean; minimisable?: boolean; snap?: boolean;
  /** false: it only floats and is never docked, as a handheld device does */
  dockable?: boolean;
  role?: string; label?: string;
  variants?: Variants<Partial<WindowOptions>>;
}

export class Window extends Container {
  readonly windowId: string;
  title: string; surface: Surface; readonly z: number;
  minimise(): void; restore(): void; maximise(): void; raise(): void; close(): void;
  focus(head?: string): void;
  dockTo(edge: "left" | "right" | "top" | "bottom"): void;
  float(at?: { x: Length; y: Length }): void;
  tabWith(other: Window): void;
}

export class Screen {
  readonly name: string;
  frame: Container | null;
  tile(dir: "row" | "column", ...windows: Window[]): this;
  readonly windows: readonly Window[];
  dispose(): void;
}

export interface HeadInfo { id: string; front: "gui" | "tui" | "reader" | "headless"; w: number; h: number; screen: string; focus?: string }
export interface WMEvent { kind: "screen" | "focus" | "theme" | "head" | "window"; head?: string; screen?: string; window?: string; theme?: string; state?: string; sound?: string; detail?: string }

export class WindowManager {
  readonly console: Window;
  readonly theme: Theme;
  setTheme(t: Theme | string): void;
  screen(name: string, build?: (s: Screen) => void): Screen;
  show(screen: Screen | string, head?: string): void;
  readonly current: Screen;
  window(opts: WindowOptions, ...children: Child[]): Window;
  find<T = Element>(id: string): T | undefined;
  readonly heads: readonly HeadInfo[];
  on(ev: "screen" | "focus" | "theme" | "head" | "window" | keyof Events, fn: (e: UIEvent<WMEvent> | UIEvent) => void): Off;
  batch(fn: () => void): void;
}
export const wm: WindowManager;

// --- themes ---

export interface ThemeSpec {
  name: string;
  roles?: Partial<Record<Role, string>>;
  fonts?: Partial<Record<"display" | "text" | "mono", string>>;
  shapes?: Partial<Record<"button" | "bar" | "elbow" | "panel", string>>;
  sounds?: Partial<Record<"press" | "alert" | "chirp" | "deny", string>>;
  states?: Record<string, Partial<Record<Role, string>>>;
  inset?: [number, number, number, number];
}

export class Theme {
  readonly name: string;
  readonly roles: Record<Role, string>;        // resolved for the current state
  readonly fonts: Record<string, string>;
  readonly shapes: Record<string, string>;
  readonly sounds: Record<string, string>;
  readonly states: Record<string, Partial<Record<Role, string>>>;
  /** Setting it swaps the palette everywhere at once and plays the theme's alert sound (red alert). */
  state: string;
  extend(over: Partial<ThemeSpec> & { name?: string }): Theme;
}
export const themes: { lcars: Theme; plain: Theme; register(t: ThemeSpec): Theme };

// --- workspaces (11) ---

export interface PaneSpec { id?: string; size?: Length; element?: Element; dir?: "row" | "column"; children?: PaneSpec[] }
export interface WorkspaceSpec { id?: string; title: string; menus?: Menu[]; panes: PaneSpec; status?: Element | StatusSegment[] }
export class Workspace {
  readonly tree: string;
  on(ev: "command" | "key" | "change" | "resize" | "closed", fn: (e: { type: string; value: unknown; command?: string }) => void): Off;
  find<T extends Element = Element>(id: string): T | undefined;
  status(id: string, text: string): void;
  title: string;
  enable(command: string, on: boolean): void;
  focus(pane: string): void;
  prompt(label: string, def?: string): Promise<string | null>;
  confirm(text: string): Promise<boolean>;
  close(): void;
}
/** Full screen in wpmu (F2 peeks at the game), a window or tab in the GUI. */
export function workspace(spec: WorkspaceSpec): Workspace;

/** Builds objects from a plain object tree ({ window: {...}, children: [...] }) and returns the root. */
export function from(tree: Record<string, unknown>): Element | Window;

// --- images ---

/** What an image is, read from its header (ui/img): no pixels are decoded. */
export interface ImageInfo { format: "png" | "jpeg" | "gif" | "svg"; width: number; height: number; frames: number }
/** Describes an image in the script's own files (wpmu.fs): its format, size in px (an SVG's
 * document size) and frame count (a GIF's frames; 1 for a still image). */
export function imageInfo(path: string): Promise<ImageInfo>;

// --- menus (docs/design/25-package-scope-activation.md 3.6) ---

/** One menu item a package adds. A world package's items go under Tools > <world> > <package>
 * (or, with top, its world's own top-level menu, after the app's menus and before Help) and are
 * shown, and their shortcuts work, only while the world is in front; a client-level extension's
 * are app menus (ui:client). Append-only: a package names only items it added. */
export interface MenuItemSpec {
  /** "Map/Show map": submenus, then the item's name. A separator's path is the menu it goes in. */
  path: string;
  onClick?: () => void;
  /** Refused (the item is added without it, notice says why) when it shadows an app shortcut, an
   * app-wide command's, another command's or a key binding in effect. */
  shortcut?: string;
  /** The world's own top-level menu; not a title of the app's menus or the security UI. */
  top?: string;
  tooltip?: string;
  icon?: string;
  checked?: boolean;
  separator?: boolean;
}
export interface MenuItem { id: number; name: string; menuPath?: string; top?: string; shortcut?: string; checked?: boolean; enabled: boolean; pending?: boolean; separator?: boolean; world?: string }
export namespace menu {
  /** Throws when the package may not add menu items (the commands_* policy says deny) or the spec is
   * refused (a reserved title, another package's top menu). While the user has not answered the
   * item exists but is hidden (pending). */
  function add(spec: MenuItemSpec): { id: number; notice: string };
  function update(id: number, patch: { name?: string; tooltip?: string; icon?: string; checked?: boolean; enabled?: boolean; shortcut?: string }): { ok: true; notice: string };
  function remove(id: number): boolean;
  /** Its own items, pending ones included. */
  function list(): MenuItem[];
}

/** A state an element may be in (ui/wm elstate.go): the four a renderer knows. */
export type ElementState = "hover" | "down" | "focus" | "selected";

/** The "states" prop of an element: each state name maps to the props it overrides while the state
 * holds (hover, down, focus, selected). A button's own "state" (up or down) is not this prop. */
export type StatesOverrides = Partial<Record<ElementState, Record<string, unknown>>>;

/** wpmu.ui.el: the window model's named elements (ui/wm/api.go, api_uiel.go). */
export namespace el {
  /** Makes the element's prop follow a data source ("gmcp:", "data:", "var:" or "=expr"). The
   * bound value is drawn; each change raises a "change" event for the element naming the prop. */
  function bind(name: string, prop: string, source: string): boolean;
  /** Marks a state of the element as holding (on true) or not. Its "states" overrides apply while it holds. */
  function setState(name: string, state: ElementState, on: boolean): boolean;
  /** Changes props. "states" takes a StatesOverrides map; the state names must be the four above. */
  function set(name: string, props: Record<string, unknown> & { states?: StatesOverrides }): boolean;
}

/** wpmu.ui.arrangement: how a world's panels and widgets are arranged now (needs ui:arrangement;
 * lang/js api_arrangement.go). A client-level extension names the world ({world}, also ui:worlds).
 * A change raises the event "arrangement.changed" with {world}. */
export namespace arrangement {
  interface Options { world?: string }
  function get(opts?: Options): object;
  /** Replaces it; open windows and widgets move at once. {} is the empty arrangement. */
  function set(a: object, opts?: Options): void;
  /** Official client-level extensions only: what builds before API 41 left, for a one-time import. */
  function legacy(opts?: Options): object;
}

/** wpmu.ui.slot: places the shell lays out for scripts, outside the window manager (needs ui:slot;
 * lang/js api_slot.go). Slots: input.above (a row of buttons above the input line), input.below,
 * status.left, status.right, header.right. Only the desktop and web shells have them; elsewhere set
 * fails "not available on this front end" and slots() is []. A world package acts on its own world;
 * a client-level extension names it ({world}, also ui:worlds). Clicks run as the player's own act. */
export namespace slot {
  interface Options { world?: string }
  interface Item { id: string; label: string; hint?: string; icon?: string; primary?: boolean; disabled?: boolean; run: () => void }
  /** Buttons ... */
  interface Buttons { title?: string; order?: number; items: Item[] }
  /** ... or a layout of hbox, vbox, label, button, gauge, bar, image, spacer; {name} in an attribute or
   * text is a binding. A click on a button calls onEvent({id, event: "click"}). */
  interface Layout { title?: string; order?: number; layout: string; bindings?: Record<string, string | number | boolean>; onEvent?: (e: { id: string; event: "click" }) => void }
  /** Bindings alone update an existing layout entry without laying it out again. */
  interface Update { bindings: Record<string, string | number | boolean> }
  interface Entry { slot: string; target: string; id: string; package: string; world: string; title?: string; order: number; items?: Omit<Item, "run">[]; layout?: object; bindings?: Record<string, unknown> }
  function slots(): string[];
  function set(slot: string, id: string, spec: Buttons | Layout | Update, opts?: Options): void;
  function remove(slot: string, id: string, opts?: Options): boolean;
  function list(opts?: Options): Entry[];
}

/** wpmu.ui.bar: the slot "input.above" (needs ui:bar or ui:slot): buttons above the input line. */
export namespace bar {
  function set(id: string, spec: slot.Buttons | slot.Layout | slot.Update, opts?: slot.Options): void;
  function remove(id: string, opts?: slot.Options): boolean;
  function list(opts?: slot.Options): slot.Entry[];
}

/** wpmu.ui.target(address): the one way to put an item on screen (lang/js api_target.go).
 *
 * address = [ "world:<w>/" | "client/" ] ( "shell:<slot>" | "window:<key>" [ "#<region>" ] )
 *   window:textport is the text area (aliases console, main); a key is <owner>/<id>
 *   (pkg:c/waypointmu/waypoint-room/room, user/side, game/frame.side); a bare id is your own window.
 *   The bracket form world[<name|id>].window[<name>].region[<name>] is the same address.
 * Permissions follow the target: ui:slot:<slot>, ui:overlay (own and same-namespace windows),
 * ui:overlay.cover (mode "over" on the text area), ui:overlay.other:<key>[#region]. */
export namespace target {
  type Mode = "inline" | "edge" | "over";
  type Anchor = "nw" | "n" | "ne" | "w" | "c" | "e" | "sw" | "s" | "se" | "fill";
  type Len = number | `${number}%`;
  /** Placement on a window or region; a shell slot takes none of these. title is required (the owner badge and screen readers). */
  interface Placement { mode?: Mode; anchor?: Anchor; size?: { w?: Len; h?: Len }; opacity?: number; interactive?: boolean }
  /** A gfx.sketch surface of this package drawn scaled into the item's box; alt is required, hit regions are click targets. */
  interface Canvas { surface: number; alt: string; hit?: { id: string; x: number; y: number; w: number; h: number; label: string }[] }
  interface CanvasSpec extends Placement { title?: string; order?: number; canvas: Canvas; onEvent?: (e: { id: string; event: "click" }) => void }
  type Spec = (slot.Buttons | slot.Layout | slot.Update | CanvasSpec) & Placement;
  interface Need { permission: string; describe: string; warning: string; warningLevel: 0 | 1 | 2 }
  interface Handle {
    readonly address: string;
    put(id: string, spec: Spec, opts?: slot.Options): void;
    remove(id: string, opts?: slot.Options): boolean;
    list(opts?: slot.Options): slot.Entry[];
    need(mode?: Mode): Need;
    /** Asks the player for exactly the permission the target needs; the prompt names the target. */
    request(why?: string, mode?: Mode): Promise<boolean>;
  }
}
export function target(address: string): target.Handle;

/** What this front end supports: status is "available", "not available yet" (meant, not coded) or "not available". */
export interface Feature { status: "available" | "not available yet" | "not available"; note?: string }
export function targets(opts?: slot.Options): { front: string; shell: Record<string, Feature>; window: Feature; modes: Record<target.Mode, Feature>; content: Record<"items" | "layout" | "canvas", Feature> };
/** The open windows of the world: the text area first (key and name "textport"). */
export function windows(opts?: slot.Options | string): { key: string; name: string; owner: string; title?: string; regions: string[] }[];

/** A section of the desktop's brand menu, owned by a client-level extension (needs ui:client;
 * lang/js api_menusection.go). set replaces the whole section; an empty one is not shown. */
export namespace menu.section {
  interface Entry { id: string; label: string; checked?: boolean; hint?: string; run: () => void }
  function set(section: { id: string; title: string; items?: Entry[]; footer?: Entry[] }): void;
  function remove(id: string): boolean;
}
