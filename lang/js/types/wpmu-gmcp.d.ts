// SPDX-License-Identifier: GPL-3.0-or-later
// @waypointmu/api — gmcp.d.ts: wpmu.gmcp.supportReport (lang/js api_ui.go; gmcp/support.go). It sends
// GNext.Support.Report (GMCP+ package spec 3.3.11): the client says what it cannot draw or run. The
// kinds and reasons are the ones that section lists.

/** The kinds of item a report may name (spec 3.3.11). */
export type SupportKind = "widget" | "frame" | "event" | "library" | "package" | "feature";

/** The reasons a report may give (spec 3.3.11). */
export type SupportReason =
  | "unsupported_widget" | "unsupported_frame_type" | "unsupported_content" | "missing_library"
  | "missing_feature" | "abi_mismatch" | "not_implemented" | "denied" | "script_error";

/** One unsupported item. lang is for a library ("lua" or "js"). */
export interface SupportItem {
  kind: SupportKind;
  name: string;
  reason: SupportReason;
  lang?: string;
}

/** Sends GNext.Support.Report with the items. pkg is the package they belong to; "" is the client as a
 * whole (the package field is then left out). Items the spec does not allow are refused (throws). */
export declare function supportReport(pkg: string, items: SupportItem[]): void;

export declare const gmcp: { supportReport: typeof supportReport };
