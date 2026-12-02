// SPDX-License-Identifier: GPL-3.0-or-later
// Declarations for the WaypointMU UI API (docs/design/13-ui-api.md). Sketch: types used here but
// not yet declared (Style, LayoutProps, Events, Variants, the *Props types, Theme specs) are filled
// in when lang/js implements the API; the shape is guarded by the APIVersion test.

// @waypointmu/api — ui.d.ts (sketch). Everything lives under wpmu.ui.

export interface WM {                       // one per world, shared by every head
  readonly console: Window;                 // the game text; always present, never removable
  readonly theme: Theme;
  setTheme(t: Theme | string): void;        // "lcars", "plain", or a theme a package registered
  screen(name: string, build?: (s: Screen) => void): Screen;   // create or get
  show(screen: Screen | string): void;      // switch the visible screen (like a space)
  readonly current: Screen;
  window(opts: WindowOptions, ...children: Child[]): Window;  // a window on the current screen
  find<T extends Element = Element>(id: string): T | undefined;
  readonly heads: readonly HeadInfo[];      // displays rendering this world
  on(ev: "head" | "screen" | "theme" | "focus", fn: (e: WMEvent) => void): Off;
  batch(fn: () => void): void;              // explicit batch; every handler is already one
}

export interface Screen {                   // a named arrangement (CMCP "screen", a desktop/space)
  readonly name: string;
  frame: Frame | null;                      // optional chrome around it (LCARS frame, plain border)
  tile(dir: "row" | "column", ...windows: Window[]): this;   // tiling root
  readonly windows: readonly Window[];
  dispose(): void;
}

export type Surface = "tile" | "dock" | "float" | "tab" | "overlay" | "fullscreen" | "window";
export interface WindowOptions {
  id?: string; title?: string; surface?: Surface;       // falls back along tile → dock → screen
  dock?: "left" | "right" | "top" | "bottom"; tabGroup?: string;
  size?: Size; min?: Size; max?: Size; at?: { x: Length; y: Length };  // float position
  resizable?: boolean; closable?: boolean; minimisable?: boolean; snap?: boolean;
  role?: AriaRole; label?: string; variants?: Variants<WindowOptions>;
}
export interface Window extends Container {
  title: string; surface: Surface; z: number;
  minimise(): void; restore(): void; maximise(): void; close(): void;
  focus(): void; raise(): void; dockTo(edge: "left" | "right" | "top" | "bottom"): void;
  float(at?: { x: Length; y: Length }): void; tabWith(other: Window): void;
}

export type Length = number | `${number}c` | `${number}px` | `${number}%` | `${number}fr` | "auto" | string; // "100%-20px"
export interface Size { w?: Length; h?: Length }

export interface Element {                  // the shared base
  readonly id: string; readonly kind: string; readonly parent: Container | null;
  visible: boolean; enabled: boolean; label: string; role: AriaRole; tooltip: string;
  style: Style;                             // theme tokens, never raw CSS
  layout: LayoutProps;                      // size, min, grow, pad, gap, align, overflow
  bind<K extends keyof this & string>(prop: K, source: Source): this;    // live data, evaluated natively
  unbind(prop: string): this;
  on<E extends keyof Events>(ev: E, fn: (e: Events[E]) => void): Off;   // bubbles to parents
  set(props: Partial<this>): this;          // several props in one patch
  variants(v: Variants<Partial<this>>): this;  // per-head adaptations, chosen by the engine
  animate(prop: string, to: unknown, ms: number, ease?: Ease): this;    // runs in the renderer
  dispose(): void;                          // unmount + free; also on package unload
}
export interface Container extends Element {
  readonly children: readonly Element[];
  add(...c: Child[]): this; insert(i: number, c: Child): this; remove(c: Element): this; clear(): this;
}

// composition
export function Stack(props: StackProps, ...c: Child[]): Container;   // dir row|column, gap, align
export function Grid(props: GridProps, ...c: Child[]): Container;     // cols/rows tracks, areas
export function Split(props: SplitProps, a: Child, b: Child): Container; // draggable divider
export function Tabs(props: TabsProps, ...pages: Tab[]): Container;
export function Frame(props: FrameProps, ...c: Child[]): Container;   // themed chrome (LCARS elbows, bars, nav)

// widgets (all extend Element)
export function Console(p?: ConsoleProps): Console;   // scrollback text, echo/cecho-style spans, links
export function Label(p?: LabelProps): Element;       // text or rich spans, wraps
export function Gauge(p?: GaugeProps): Element;       // value/min/max, thresholds, vertical
export function Button(p?: ButtonProps): Element;     // text, verb, pill shape from the theme
export function Input(p?: InputProps): Input;
export function List<T>(p: ListProps<T>): Element;    // virtualised, keyboard selectable
export function Tree<T>(p: TreeProps<T>): Element;
export function Table<T>(p: TableProps<T>): Element;
export function Map(p?: MapProps): Element;           // rooms/areas from the mapper data
export function Radar(p?: RadarProps): Element;       // contacts on rings (dish or square)
export function Image(p: ImageProps): Element;        // sprite/art by package resource id, alt text required
export function Scene(p: SceneProps): Element;        // sprite scene: layers, entities, tweens (gfx)
export function Editor(p?: EditorProps): Editor;      // code/text editing with syntax spans
export function Menubar(p: MenuItem[]): Element; export function Statusbar(p: StatusSegment[]): Element;
export function Elbow(p: ElbowProps): Element; export function Band(p: BandProps): Element; // LCARS shapes

// data and verbs
export type Source = string | Computed;             // "gmcp:Char.Vitals.hp", "data:radar.contacts", "var:target"
export function computed(expr: string): Computed;   // "hp / maxhp * 100", "alert == 'red' ? 'alert' : 'primary'"
export function verb(template: string, args?: Record<string, Source>): Verb;  // "scan {target}"
export const data: { set(path: string, v: unknown): void; get(path: string): unknown };

// themes
export interface Theme {
  readonly name: string; readonly roles: Record<Role, Color>; readonly fonts: Record<"display" | "text" | "mono", Font>;
  readonly shapes: Record<"button" | "bar" | "elbow" | "panel", ShapeStyle>;
  readonly sounds: Record<"press" | "alert" | "chirp" | "deny", SoundRef | null>;
  states: Record<string, Partial<Record<Role, Color>>>;   // "normal", "red", "yellow"
  state: string;                                          // switch: wm.theme.state = "red"
  extend(over: Partial<ThemeSpec>): Theme;
}
export type Role = "primary" | "secondary" | "tertiary" | "quaternary" | "accent" | "alert" | "info" | "text" | "background";
export const themes: { lcars: Theme; plain: Theme; register(t: ThemeSpec): Theme };
