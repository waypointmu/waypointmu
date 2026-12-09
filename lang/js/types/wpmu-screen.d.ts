// wpmu.screen: a package's own web page inside the client (docs/adr/0006). Only packages signed as
// waypointmu/* and folders linked in developer mode may use it, and only the desktop client shows one.

export interface ScreenSpec {
  /** a short lower-case word, e.g. "object-editor" */
  id: string;
  title: string;
  /** an HTML file of the package: one self-contained document (inline script and style) */
  page: string;
  /** the slash command that opens it, without the slash */
  command?: string;
  /** game families it is for ("mush", ...); none: every game */
  families?: string[];
  /** the player asked for it: the command (with what was typed after it), a menu item or a key */
  open(arg: string, world?: string): void;
  /** JSON from the page; it arrives only where the player allows ui:screen */
  message(data: unknown, world?: string): void;
}

export interface WpmuScreen {
  /** false in a client that cannot show screens, and for packages that may not */
  available(): boolean;
  register(spec: ScreenSpec): void;
  /** bring it to the front; the first use asks the player for ui:screen */
  show(id: string, world?: string): Promise<void>;
  post(id: string, data: unknown, world?: string): void;
  unregister(id: string): void;
}
// A client-level extension (one realm for the whole client) offers a screen that belongs to no world: its
// callbacks get the world as second argument and show/post name the world they are for.
