// SPDX-License-Identifier: GPL-3.0-or-later
// @waypointmu/api — session.d.ts: wpmu.session.*, the world's game session as a script reaches it
// (docs/design/03-go-client-api.md, session: charset and offline feed; lang/js api_session.go).
// Shape changes bump core.APIVersion (13).

/** Options of wpmu.session.feed. */
export interface FeedOptions {
  /** Turn "<T_IAC>"-style names into the bytes they name ("<<" is "<", ">>" is ">"). */
  codes?: boolean;
}

/** The connection's game type (wpmu.session.gameType()). */
export interface GameTypeInfo {
  /** "pennmush", "cobramush", "tinymux", "evennia", "circlemud", "lambdamoo", ... "other"; "" until known. */
  type: string;
  /** "mush" for the MU* family (the Object Editor and mushcode tools); "" when unknown or other. */
  family: string;
  /** The kind's name for menus ("CobraMUSH"). */
  name: string;
  /** world or user (an override), mssp, gmcp, probe, banner or hint (detection). */
  source: string;
  /** 0..1; 1 for an override. */
  confidence: number;
  /** What decided it ("MSSP CODEBASE=PennMUSH 1.8.8p0"). */
  signal: string;
  /** What detection found, also while an override is in force. */
  detected: string;
  detectedSource: string;
  detectedConfidence: number;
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
  /** The game type: the world's or player's choice, else what detection found. */
  gameType(): GameTypeInfo;
  /** Choose the game type for this connection; "" or "auto" lets detection decide again. */
  setGameType(type: string): void;
  /** Seconds the game took to answer the last timed send; 0 before any measurement. */
  latency(): number;
  /**
   * A quiet read: send the commands bracketed by SQUATCAP-<token>-BEGIN/END marker lines and
   * resolve with the plain text of the game lines between the markers. Those lines are not shown,
   * not run through triggers and not kept in history. Captures on one session run one at a time,
   * in order. Needs session:capture (implicit for a world package in its own world). Rejects on
   * timeout, a closed session, or a command with a newline or control character.
   */
  capture(cmds: string | string[], opts: CaptureOptions & { color: true }): Promise<StyledText[][]>;
  capture(cmds: string | string[], opts?: CaptureOptions): Promise<string[]>;
}

/** One run of a captured line with its style; fg and bg are a palette index or "#rrggbb". */
export interface StyledText {
  s: string;
  fg?: number | string;
  bg?: number | string;
  b?: boolean;
  dim?: boolean;
  i?: boolean;
  u?: boolean;
  st?: boolean;
  blink?: boolean;
  rev?: boolean;
}

/** Options of wpmu.session.capture. */
export interface CaptureOptions {
  /** Milliseconds to wait for the END marker once the capture has started (default 10000). */
  timeout?: number;
  /** A regular expression (Go syntax): only matching lines are captured; others display as usual. */
  accept?: string;
  /** A regular expression (Go syntax): matching lines are not captured and display as usual. */
  reject?: string;
  /** Resolve with the lines' styled runs instead of their plain text. */
  color?: boolean;
  /** Also show the captured lines (debugging). Marker lines are never shown. */
  visible?: boolean;
  /** The marker command template, "%s" standing for the token (default "think %s"). */
  marker?: string;
}
