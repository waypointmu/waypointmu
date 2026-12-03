// SPDX-License-Identifier: GPL-3.0-or-later
// @waypointmu/api — session.d.ts: wpmu.session.*, the world's game session as a script reaches it
// (docs/design/03-go-client-api.md, session: charset and offline feed; lang/js api_session.go).
// Shape changes bump core.APIVersion (8).

/** Options of wpmu.session.feed. */
export interface FeedOptions {
  /** Turn "<T_IAC>"-style names into the bytes they name ("<<" is "<", ">>" is ">"). */
  codes?: boolean;
}

/** wpmu.session: the script's world's game session. Every call throws "no session" in a client without one. */
export interface SessionAPI {
  /** The charset the game's text is decoded in and typed text encoded in ("UTF-8", "ISO-8859-1", "CP437", "BIG5" ...). */
  charset(): string;
  /** Change it now, and for the next connection; throws for a name the client does not know. */
  setCharset(name: string): void;
  /** Every charset a session can use, "ASCII" first. */
  charsets(): string[];
  /** Close the world's connection (nothing when it is not connected). */
  disconnect(): void;
  /**
   * Parse data as if the game had sent it: telnet, charset, lines, triggers. Only while the world
   * is not connected (throws otherwise). A string is fed as its UTF-8 bytes; an array of numbers
   * as those bytes.
   */
  feed(data: string | number[], opts?: FeedOptions): void;
  /** The world's login character, or undefined when none is set. */
  character(): string | undefined;
  /** Seconds the game took to answer the last timed send; 0 before any measurement. */
  latency(): number;
}
