// SPDX-License-Identifier: GPL-3.0-or-later

package js

// webAPIsPrelude adds URL, URLSearchParams, TextEncoder, TextDecoder, atob and btoa to the
// realm. They are pure JavaScript: no host calls, no eval, no Function constructor, no network
// and no file access. Each global is defined only when the name is not already present, and
// nothing else is added to the global object. See WEBAPIS_SECURITY.md for the review.
//
// The code uses no regular expressions and no backtracking; every loop is bounded by the input
// length, and inputs over 8 MiB (MAX_BYTES) are refused.
const webAPIsPrelude = `
(() => {
"use strict";
const MAX_BYTES = 8 * 1024 * 1024;
const HEX = "0123456789ABCDEF";
const invalidURL = () => new TypeError("Invalid URL");
const illegal = () => new TypeError("Illegal invocation");
const unsupported = (what) => new TypeError(what + " cannot be set in this implementation");
const domError = (name, msg) => { const e = new Error(msg); e.name = name; return e; };
const inList = (c, list) => list.indexOf(String.fromCharCode(c)) >= 0;

// UTF-8

const isHigh = (c) => c >= 0xD800 && c <= 0xDBFF;
const isLow = (c) => c >= 0xDC00 && c <= 0xDFFF;

function utf8Encode(str) {
  if (str.length > MAX_BYTES) throw new RangeError("input is larger than 8 MiB");
  let n = 0;
  for (let i = 0; i < str.length; i++) {
    const c = str.charCodeAt(i);
    if (c < 0x80) n += 1;
    else if (c < 0x800) n += 2;
    else if (isHigh(c) && i + 1 < str.length && isLow(str.charCodeAt(i + 1))) { n += 4; i++; }
    else n += 3;
  }
  if (n > MAX_BYTES) throw new RangeError("encoded output is larger than 8 MiB");
  const out = new Uint8Array(n);
  let o = 0;
  for (let i = 0; i < str.length; i++) {
    let c = str.charCodeAt(i);
    if (isHigh(c) && i + 1 < str.length && isLow(str.charCodeAt(i + 1))) {
      c = 0x10000 + ((c - 0xD800) << 10) + (str.charCodeAt(i + 1) - 0xDC00);
      i++;
    } else if (c >= 0xD800 && c <= 0xDFFF) {
      c = 0xFFFD; // a lone surrogate becomes U+FFFD, as in USVString
    }
    if (c < 0x80) out[o++] = c;
    else if (c < 0x800) { out[o++] = 0xC0 | (c >> 6); out[o++] = 0x80 | (c & 63); }
    else if (c < 0x10000) { out[o++] = 0xE0 | (c >> 12); out[o++] = 0x80 | ((c >> 6) & 63); out[o++] = 0x80 | (c & 63); }
    else { out[o++] = 0xF0 | (c >> 18); out[o++] = 0x80 | ((c >> 12) & 63); out[o++] = 0x80 | ((c >> 6) & 63); out[o++] = 0x80 | (c & 63); }
  }
  return out;
}

// utf8Decode follows the WHATWG decoder: each maximal invalid subpart becomes one U+FFFD.
function utf8Decode(b, fatal, ignoreBOM) {
  const parts = [];
  let units = [];
  let bad = false;
  const emit = (cp) => {
    if (cp >= 0x10000) { cp -= 0x10000; units.push(0xD800 + (cp >> 10), 0xDC00 + (cp & 0x3FF)); }
    else units.push(cp);
    if (units.length >= 4096) { parts.push(String.fromCharCode.apply(null, units)); units = []; }
  };
  const replace = () => { bad = true; emit(0xFFFD); };
  const n = b.length;
  let i = 0;
  while (i < n) {
    const c = b[i];
    if (c < 0x80) { emit(c); i++; continue; }
    let len, min = 0x80, max = 0xBF, cp;
    if (c >= 0xC2 && c <= 0xDF) { len = 2; cp = c & 0x1F; }
    else if (c >= 0xE0 && c <= 0xEF) { len = 3; cp = c & 0x0F; if (c === 0xE0) min = 0xA0; if (c === 0xED) max = 0x9F; }
    else if (c >= 0xF0 && c <= 0xF4) { len = 4; cp = c & 0x07; if (c === 0xF0) min = 0x90; if (c === 0xF4) max = 0x8F; }
    else { replace(); i++; continue; }
    let k = 1;
    for (; k < len; k++) {
      if (i + k >= n) { replace(); i = n; break; }
      const d = b[i + k];
      if (d < min || d > max) { replace(); i += k; break; }
      min = 0x80; max = 0xBF;
      cp = (cp << 6) | (d & 0x3F);
    }
    if (k === len) { emit(cp); i += len; }
  }
  if (units.length > 0) parts.push(String.fromCharCode.apply(null, units));
  if (fatal && bad) throw new TypeError("The encoded data was not valid for encoding utf-8");
  let s = parts.join("");
  if (!ignoreBOM && s.charCodeAt(0) === 0xFEFF) s = s.slice(1);
  return s;
}

// Percent-encoding

const pctByte = (b) => "%" + HEX[b >> 4] + HEX[b & 15];

// pct encodes every code point that keep rejects (keep takes an ASCII code) as UTF-8 %XX.
function pct(str, keep) {
  let out = "";
  for (const ch of str) {
    const c = ch.codePointAt(0);
    if (c < 0x80 && keep(c)) { out += ch; continue; }
    const bytes = utf8Encode(c >= 0xD800 && c <= 0xDFFF ? "\uFFFD" : ch);
    for (let i = 0; i < bytes.length; i++) out += pctByte(bytes[i]);
  }
  return out;
}

const PATH_BAD = "\"<>\u0060{}";
const pathKeep = (c) => c > 0x20 && c < 0x7F && !inList(c, PATH_BAD);
const userKeep = (c) => pathKeep(c) && !inList(c, "/:;=@[\\]^|");
const queryKeep = (c) => c > 0x20 && c < 0x7F && !inList(c, "\"#<>");
const specialQueryKeep = (c) => queryKeep(c) && c !== 0x27;
const fragKeep = (c) => c > 0x20 && c < 0x7F && !inList(c, "\"<>\u0060");

// URL parsing

const SPECIAL = new Map([["http", 80], ["https", 443], ["ws", 80], ["wss", 443], ["ftp", 21]]);

// schemeOf returns the lowercase scheme of s, or "" when s has none.
function schemeOf(s) {
  const colon = s.indexOf(":");
  if (colon <= 0) return "";
  for (let i = 0; i < colon; i++) {
    const c = s.charCodeAt(i);
    const alpha = (c >= 97 && c <= 122) || (c >= 65 && c <= 90);
    const other = (c >= 48 && c <= 57) || c === 43 || c === 45 || c === 46;
    if (i === 0 ? !alpha : !(alpha || other)) return "";
  }
  return s.slice(0, colon).toLowerCase();
}

// clean strips leading and trailing C0 controls and spaces, then tabs and line breaks.
function clean(input) {
  const s = String(input);
  if (s.length > MAX_BYTES) throw invalidURL();
  let a = 0, z = s.length;
  while (a < z && s.charCodeAt(a) <= 0x20) a++;
  while (z > a && s.charCodeAt(z - 1) <= 0x20) z--;
  return s.slice(a, z).split("\t").join("").split("\n").join("").split("\r").join("");
}

// normalizePath removes dot segments from p, which starts with "/".
function normalizePath(p) {
  const segs = p.split("/");
  segs.shift();
  const out = [];
  for (let i = 0; i < segs.length; i++) {
    const seg = segs[i].toLowerCase();
    const last = i === segs.length - 1;
    if (seg === "." || seg === "%2e") { if (last) out.push(""); }
    else if (seg === ".." || seg === ".%2e" || seg === "%2e." || seg === "%2e%2e") { out.pop(); if (last) out.push(""); }
    else out.push(pct(segs[i], pathKeep));
  }
  return "/" + out.join("/");
}

const isDigit = (c) => c >= 48 && c <= 57;

// parseAuthority fills in userinfo, host and port from rest (the text after "//") and sets the path.
function parseAuthority(rec, rest) {
  const special = SPECIAL.has(rec.scheme);
  let end = rest.indexOf("/");
  if (end < 0) end = rest.length;
  const auth = rest.slice(0, end);
  const at = auth.lastIndexOf("@");
  const hostport = auth.slice(at + 1);
  if (at >= 0) {
    const userinfo = auth.slice(0, at);
    const colon = userinfo.indexOf(":");
    rec.username = pct(colon >= 0 ? userinfo.slice(0, colon) : userinfo, userKeep);
    rec.password = colon >= 0 ? pct(userinfo.slice(colon + 1), userKeep) : "";
  }
  let host, portText = "";
  if (hostport.startsWith("[")) {
    const close = hostport.indexOf("]");
    if (close < 0) throw invalidURL();
    host = hostport.slice(0, close + 1);
    const after = hostport.slice(close + 1);
    if (after !== "") {
      if (after[0] !== ":") throw invalidURL();
      portText = after.slice(1);
    }
    for (const ch of host.slice(1, -1)) if (!"0123456789abcdefABCDEF:.".includes(ch)) throw invalidURL();
  } else {
    const colon = hostport.indexOf(":");
    host = colon >= 0 ? hostport.slice(0, colon) : hostport;
    if (colon >= 0) portText = hostport.slice(colon + 1);
    for (let i = 0; i < host.length; i++) {
      const c = host.charCodeAt(i);
      if (c <= 0x20 || c >= 0x7F || "#/<>?@[\\]^|%".includes(host[i])) throw invalidURL();
    }
  }
  if (host === "" && special) throw invalidURL();
  if (portText !== "") {
    let n = 0;
    for (let i = 0; i < portText.length; i++) {
      const c = portText.charCodeAt(i);
      if (!isDigit(c)) throw invalidURL();
      n = n * 10 + (c - 48);
      if (n > 65535) throw invalidURL();
    }
    rec.port = SPECIAL.get(rec.scheme) === n ? "" : String(n);
  }
  rec.host = host.toLowerCase();
  const p = rest.slice(end);
  rec.path = p === "" ? (special ? "/" : "") : normalizePath(p);
}

// parseURL turns input into a URL record, resolved against base (a record or null).
function parseURL(input, base) {
  let s = clean(input);
  let fragment = null, query = null;
  const h = s.indexOf("#");
  if (h >= 0) { fragment = pct(s.slice(h + 1), fragKeep); s = s.slice(0, h); }
  const q = s.indexOf("?");
  if (q >= 0) { query = s.slice(q + 1); s = s.slice(0, q); }
  const scheme = schemeOf(s);
  const rec = { scheme: "", username: "", password: "", host: null, port: "", path: "", query: null, fragment, sp: null };
  if (scheme) {
    if (scheme === "file") throw new TypeError("file: URLs are not supported");
    rec.scheme = scheme;
    s = s.slice(scheme.length + 1);
  } else {
    if (!base) throw invalidURL();
    rec.scheme = base.scheme;
  }
  const special = SPECIAL.has(rec.scheme);
  if (special) s = s.split("\\").join("/");
  if (s.startsWith("//")) {
    parseAuthority(rec, s.slice(2));
  } else if (scheme && !special) {
    rec.path = pct(s, pathKeep); // opaque path, as in mailto:
  } else {
    if (!base || base.scheme !== rec.scheme || base.host === null) throw invalidURL();
    rec.username = base.username; rec.password = base.password; rec.host = base.host; rec.port = base.port;
    if (s === "") {
      rec.path = base.path;
      if (query === null) rec.query = base.query;
    } else if (s[0] === "/") {
      rec.path = normalizePath(s);
    } else {
      const dir = base.path.slice(0, base.path.lastIndexOf("/") + 1) || "/";
      rec.path = normalizePath(dir + s);
    }
  }
  if (query !== null) rec.query = pct(query, special ? specialQueryKeep : queryKeep);
  return rec;
}

function serialize(rec) {
  let out = rec.scheme + ":";
  if (rec.host !== null) {
    out += "//";
    if (rec.username || rec.password) out += rec.username + (rec.password ? ":" + rec.password : "") + "@";
    out += rec.host + (rec.port ? ":" + rec.port : "");
  }
  out += rec.path;
  if (rec.query !== null) out += "?" + rec.query;
  if (rec.fragment !== null) out += "#" + rec.fragment;
  return out;
}

// application/x-www-form-urlencoded

const isFormSafe = (b) => (b >= 48 && b <= 57) || (b >= 65 && b <= 90) || (b >= 97 && b <= 122) || inList(b, "*-._");

function formEncode(s) {
  const bytes = utf8Encode(s);
  let out = "";
  for (let i = 0; i < bytes.length; i++) {
    const b = bytes[i];
    if (b === 0x20) out += "+";
    else if (isFormSafe(b)) out += String.fromCharCode(b);
    else out += pctByte(b);
  }
  return out;
}

const isHex = (c) => isDigit(c) || (c >= 65 && c <= 70) || (c >= 97 && c <= 102);

// pctBytes turns the text of a query component into bytes: %XX becomes one byte, other text is UTF-8.
function pctBytes(s) {
  const out = [];
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if (c === 0x25 && i + 2 < s.length && isHex(s.charCodeAt(i + 1)) && isHex(s.charCodeAt(i + 2))) {
      out.push(parseInt(s.slice(i + 1, i + 3), 16));
      i += 2;
    } else {
      let ch = s[i];
      if (isHigh(c) && i + 1 < s.length && isLow(s.charCodeAt(i + 1))) { ch += s[i + 1]; i++; }
      const bytes = utf8Encode(ch);
      for (let j = 0; j < bytes.length; j++) out.push(bytes[j]);
    }
    if (out.length > MAX_BYTES) throw new RangeError("input is larger than 8 MiB");
  }
  return Uint8Array.from(out);
}

const formDecode = (s) => utf8Decode(pctBytes(s.split("+").join(" ")), false, true);

function parseQuery(s) {
  const list = [];
  if (s.startsWith("?")) s = s.slice(1);
  for (const part of s.split("&")) {
    if (part === "") continue;
    const eq = part.indexOf("=");
    list.push([formDecode(eq >= 0 ? part.slice(0, eq) : part), formDecode(eq >= 0 ? part.slice(eq + 1) : "")]);
  }
  return list;
}

const formSerialize = (list) => list.map((p) => formEncode(p[0]) + "=" + formEncode(p[1])).join("&");

// URLSearchParams

const SP = new WeakMap();
const spState = (o) => { const s = SP.get(o); if (!s) throw illegal(); return s; };
// spChanged writes the list back to the URL that owns it (if any), as the spec's update steps do.
function spChanged(s) {
  if (s.owner) { const q = formSerialize(s.list); s.owner.query = q === "" ? null : q; }
}

class URLSearchParams {
  constructor(init = undefined) {
    let list = [];
    if (init !== undefined && init !== null && typeof init === "object") {
      if (typeof init[Symbol.iterator] === "function") {
        for (const pair of init) {
          const p = Array.from(pair);
          if (p.length !== 2) throw new TypeError("URLSearchParams pairs must have two items");
          list.push([String(p[0]), String(p[1])]);
        }
      } else {
        for (const k of Object.keys(init)) list.push([k, String(init[k])]);
      }
    } else if (init !== undefined) {
      list = parseQuery(String(init));
    }
    SP.set(this, { list, owner: null });
  }
  append(name, value) {
    if (arguments.length < 2) throw new TypeError("append needs a name and a value");
    const s = spState(this);
    s.list.push([String(name), String(value)]);
    spChanged(s);
  }
  delete(name, value = undefined) {
    const s = spState(this), n = String(name);
    if (value !== undefined) { const v = String(value); s.list = s.list.filter((p) => !(p[0] === n && p[1] === v)); }
    else s.list = s.list.filter((p) => p[0] !== n);
    spChanged(s);
  }
  get(name) {
    const n = String(name);
    const p = spState(this).list.find((x) => x[0] === n);
    return p ? p[1] : null;
  }
  getAll(name) {
    const n = String(name);
    return spState(this).list.filter((x) => x[0] === n).map((x) => x[1]);
  }
  has(name, value = undefined) {
    const n = String(name), v = value === undefined ? undefined : String(value);
    return spState(this).list.some((x) => x[0] === n && (v === undefined || x[1] === v));
  }
  set(name, value) {
    if (arguments.length < 2) throw new TypeError("set needs a name and a value");
    const s = spState(this), n = String(name), v = String(value);
    const first = s.list.findIndex((x) => x[0] === n);
    if (first < 0) s.list.push([n, v]);
    else {
      s.list[first] = [n, v];
      s.list = s.list.filter((x, i) => i === first || x[0] !== n);
    }
    spChanged(s);
  }
  sort() {
    const s = spState(this);
    s.list.sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));
    spChanged(s);
  }
  toString() { return formSerialize(spState(this).list); }
  forEach(callback, thisArg = undefined) {
    if (typeof callback !== "function") throw new TypeError("forEach needs a function");
    for (const [n, v] of spState(this).list.slice()) callback.call(thisArg, v, n, this);
  }
  keys() { return spState(this).list.map((x) => x[0])[Symbol.iterator](); }
  values() { return spState(this).list.map((x) => x[1])[Symbol.iterator](); }
  entries() { return spState(this).list.map((x) => [x[0], x[1]])[Symbol.iterator](); }
  [Symbol.iterator]() { return this.entries(); }
}

// URL

const URL_STATE = new WeakMap();
const urlState = (o) => { const r = URL_STATE.get(o); if (!r) throw illegal(); return r; };

// setRecord replaces a URL's fields with those of a freshly parsed record and resyncs searchParams.
function setRecord(rec, next) {
  Object.assign(rec, next, { sp: rec.sp });
  SP.get(rec.sp).list = parseQuery(rec.query || "");
}

class URL {
  constructor(url, base = undefined) {
    if (arguments.length === 0) throw new TypeError("URL needs at least 1 argument");
    let baseRec = null;
    if (base !== undefined) baseRec = URL_STATE.get(base) || parseURL(String(base), null);
    const rec = parseURL(String(url), baseRec);
    rec.sp = new URLSearchParams(rec.query || "");
    SP.get(rec.sp).owner = rec;
    URL_STATE.set(this, rec);
  }
  // Reading a URL: the instance has no own enumerable properties, so JSON.stringify(url) is "{}",
  // and there is no toJSON. Pass url.href (or String(url)) where a string is wanted.
  get href() { return serialize(urlState(this)); }
  set href(v) { setRecord(urlState(this), parseURL(String(v), null)); }
  toString() { return this.href; }
  get origin() {
    const r = urlState(this);
    return SPECIAL.has(r.scheme) ? r.scheme + "://" + r.host + (r.port ? ":" + r.port : "") : "null";
  }
  get protocol() { return urlState(this).scheme + ":"; }
  set protocol(v) { throw unsupported("protocol"); }
  get username() { return urlState(this).username; }
  set username(v) { throw unsupported("username"); }
  get password() { return urlState(this).password; }
  set password(v) { throw unsupported("password"); }
  get host() { const r = urlState(this); return (r.host || "") + (r.port ? ":" + r.port : ""); }
  set host(v) { throw unsupported("host"); }
  get hostname() { return urlState(this).host || ""; }
  set hostname(v) { throw unsupported("hostname"); }
  get port() { return urlState(this).port; }
  set port(v) { throw unsupported("port"); }
  get pathname() { return urlState(this).path; }
  set pathname(v) {
    const r = urlState(this);
    let p = clean(v).split("?").join("%3F").split("#").join("%23");
    if (r.host === null) { r.path = pct(p, pathKeep); return; }
    if (!p.startsWith("/")) p = "/" + p;
    r.path = normalizePath(p);
  }
  get search() { const q = urlState(this).query; return q ? "?" + q : ""; }
  set search(v) {
    const r = urlState(this);
    let s = String(v);
    if (s.startsWith("?")) s = s.slice(1);
    r.query = s === "" ? null : pct(s, SPECIAL.has(r.scheme) ? specialQueryKeep : queryKeep);
    SP.get(r.sp).list = parseQuery(r.query || "");
  }
  get searchParams() { return urlState(this).sp; }
  get hash() { const f = urlState(this).fragment; return f ? "#" + f : ""; }
  set hash(v) {
    let s = String(v);
    if (s.startsWith("#")) s = s.slice(1);
    urlState(this).fragment = s === "" ? null : pct(s, fragKeep);
  }
}

// TextEncoder and TextDecoder (UTF-8 only)

class TextEncoder {
  get encoding() { return "utf-8"; }
  encode(input = "") { return utf8Encode(String(input)); }
}

const DEC = new WeakMap();

class TextDecoder {
  constructor(label = "utf-8", options = undefined) {
    const l = String(label).trim().toLowerCase();
    if (l !== "utf-8" && l !== "utf8" && l !== "unicode-1-1-utf-8") throw new RangeError("unsupported encoding: " + String(label));
    const o = options === undefined || options === null ? {} : Object(options);
    DEC.set(this, { fatal: Boolean(o.fatal), ignoreBOM: Boolean(o.ignoreBOM) });
  }
  get encoding() { return "utf-8"; }
  get fatal() { return decState(this).fatal; }
  get ignoreBOM() { return decState(this).ignoreBOM; }
  decode(input = undefined, options = undefined) {
    const st = decState(this);
    if (options && options.stream) throw new RangeError("stream: true is not supported");
    return utf8Decode(bytesOf(input), st.fatal, st.ignoreBOM);
  }
}
const decState = (o) => { const s = DEC.get(o); if (!s) throw illegal(); return s; };

// bytesOf views an ArrayBuffer or an ArrayBuffer view as bytes, without copying.
function bytesOf(input) {
  let b;
  if (input === undefined) return new Uint8Array(0);
  if (input instanceof ArrayBuffer) b = new Uint8Array(input);
  else if (ArrayBuffer.isView(input)) b = new Uint8Array(input.buffer, input.byteOffset, input.byteLength);
  else throw new TypeError("input must be an ArrayBuffer or an ArrayBuffer view");
  if (b.length > MAX_BYTES) throw new RangeError("input is larger than 8 MiB");
  return b;
}

// atob and btoa (forgiving base64, RFC 4648 standard alphabet)

const B64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
const B64_VALUE = new Int16Array(128).fill(-1);
for (let i = 0; i < 64; i++) B64_VALUE[B64.charCodeAt(i)] = i;

function toBinary(bytes) {
  let out = "";
  for (let i = 0; i < bytes.length; i += 4096) out += String.fromCharCode.apply(null, bytes.subarray(i, i + 4096));
  return out;
}

function btoa(data) {
  const s = String(data);
  if (s.length > MAX_BYTES) throw new RangeError("input is larger than 8 MiB");
  const bytes = new Uint8Array(s.length);
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if (c > 0xFF) throw domError("InvalidCharacterError", "btoa: the string contains a character outside Latin-1");
    bytes[i] = c;
  }
  const parts = [];
  for (let i = 0; i < bytes.length; i += 3) {
    const b0 = bytes[i], b1 = i + 1 < bytes.length ? bytes[i + 1] : 0, b2 = i + 2 < bytes.length ? bytes[i + 2] : 0;
    const n = (b0 << 16) | (b1 << 8) | b2;
    parts.push(B64[(n >> 18) & 63], B64[(n >> 12) & 63],
      i + 1 < bytes.length ? B64[(n >> 6) & 63] : "=",
      i + 2 < bytes.length ? B64[n & 63] : "=");
  }
  return parts.join("");
}

function atob(data) {
  let t = String(data);
  if (t.length > MAX_BYTES) throw new RangeError("input is larger than 8 MiB");
  t = t.split("\t").join("").split("\n").join("").split("\f").join("").split("\r").join("").split(" ").join("");
  if (t.length % 4 === 0) {
    if (t.endsWith("==")) t = t.slice(0, -2);
    else if (t.endsWith("=")) t = t.slice(0, -1);
  }
  if (t.length % 4 === 1) throw domError("InvalidCharacterError", "atob: the string is not valid base64");
  for (let i = 0; i < t.length; i++) {
    const c = t.charCodeAt(i);
    if (c >= 128 || B64_VALUE[c] < 0) throw domError("InvalidCharacterError", "atob: the string is not valid base64");
  }
  const bytes = new Uint8Array(Math.floor((t.length * 3) / 4));
  let o = 0;
  for (let i = 0; i < t.length; i += 4) {
    const v0 = B64_VALUE[t.charCodeAt(i)];
    const v1 = i + 1 < t.length ? B64_VALUE[t.charCodeAt(i + 1)] : 0;
    const v2 = i + 2 < t.length ? B64_VALUE[t.charCodeAt(i + 2)] : 0;
    const v3 = i + 3 < t.length ? B64_VALUE[t.charCodeAt(i + 3)] : 0;
    const n = (v0 << 18) | (v1 << 12) | (v2 << 6) | v3;
    bytes[o++] = (n >> 16) & 255;
    if (i + 2 < t.length) bytes[o++] = (n >> 8) & 255;
    if (i + 3 < t.length) bytes[o++] = n & 255;
  }
  return toBinary(bytes.subarray(0, o));
}

// Install the six globals. A name already present is left alone.
for (const [name, value] of [["URL", URL], ["URLSearchParams", URLSearchParams], ["TextEncoder", TextEncoder],
  ["TextDecoder", TextDecoder], ["atob", atob], ["btoa", btoa]]) {
  if (!(name in globalThis)) Object.defineProperty(globalThis, name, { value, writable: true, configurable: true, enumerable: false });
}
})();
`
