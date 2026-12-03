// SPDX-License-Identifier: GPL-3.0-or-later
// @waypointmu/api — http.d.ts: wpmu.http (any HTTP method, over the engine's fetch.Gate); lang/js
// api.go, docs/design/03-go-client-api.md ("fetch"). The same call exists in Lua
// (wpmu.http.request(url, opts, callback)). Shape changes bump core.APIVersion (9).

/** Options of a request. */
export interface HTTPRequestOptions {
  /** "GET" by default; any HTTP token ("POST", "PUT", "DELETE", "REPORT") is sent as given. */
  method?: string;
  /** Request headers by name; User-Agent replaces the client's. */
  headers?: Record<string, string>;
  /** The request body, sent as UTF-8. */
  body?: string;
  /** Caps the response body in bytes (default: the client's cap, 16 MiB). */
  maxSize?: number;
}

/** What came back: any status, 404 included, resolves. */
export interface HTTPResponse {
  status: number;
  /** The reason phrase ("Not Found"); "" when the server sent none (HTTP/2). */
  reason: string;
  /** The final address, after redirects. */
  url: string;
  /** status is 2xx. */
  ok: boolean;
  headers: Record<string, string>;
  /** The cookies the client holds for url after the response. */
  cookies: Record<string, string>;
  text: string;
}

/** wpmu.http. The promise rejects when no response arrived: a scheme the world refuses (https
 * only, plain http only where the world allows it), net:<host> not granted (a package asks the
 * player once per host; the player's own scripts need no grant), a network error, the size cap. */
export interface HTTPAPI {
  request(url: string, opts?: HTTPRequestOptions): Promise<HTTPResponse>;
}
