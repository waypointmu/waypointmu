// SPDX-License-Identifier: GPL-3.0-or-later

package js

// stdNamesPrelude adds the browser/worker names that map onto wpmu.* primitives: self, DOMException,
// Event, CustomEvent, EventTarget, AbortController, AbortSignal, crypto (getRandomValues,
// randomUUID, subtle.digest), Blob, File, FormData, navigator, reportError, and the missing console
// methods. It is installed at the end of prelude() (after console and the timers are defined), inside
// the prelude's scope, so it reaches `wpmu`. Each global is defined only when the name is absent;
// Blob, File, FormData and navigator are lazy getters that build the class on first use. No eval,
// no Function constructor, no regular expressions, every loop bounded; see WEBAPIS_SECURITY.md.
const stdNamesPrelude = `
(() => {
"use strict";
const G = globalThis;
const has = (n) => n in G;
const hide = (o, k, v) => Object.defineProperty(o, k, { value: v, writable: true, configurable: true, enumerable: false });
const lazy = (name, make) => {
  if (has(name)) return;
  Object.defineProperty(G, name, {
    configurable: true, enumerable: false,
    get() { const v = make(); hide(G, name, v); return v; },
    set(v) { hide(G, name, v); },
  });
};
const def = (name, v) => { if (!has(name)) hide(G, name, v); };

def("self", G);

// DOMException
const CODES = { IndexSizeError: 1, HierarchyRequestError: 3, WrongDocumentError: 4, InvalidCharacterError: 5, NoModificationAllowedError: 7, NotFoundError: 8, NotSupportedError: 9, InUseAttributeError: 10, InvalidStateError: 11, SyntaxError: 12, InvalidModificationError: 13, NamespaceError: 14, InvalidAccessError: 15, TypeMismatchError: 17, SecurityError: 18, NetworkError: 19, AbortError: 20, URLMismatchError: 21, QuotaExceededError: 22, TimeoutError: 23, InvalidNodeTypeError: 24, DataCloneError: 25 };
if (!has("DOMException")) {
  class DOMException extends Error {
    constructor(message, name) {
      super(message === undefined ? "" : String(message));
      const n = name === undefined ? "Error" : String(name);
      hide(this, "name", n);
      hide(this, "code", Object.prototype.hasOwnProperty.call(CODES, n) ? CODES[n] : 0);
    }
  }
  hide(G, "DOMException", DOMException);
}
const DOMEx = G.DOMException;
const dom = (msg, name) => new DOMEx(msg, name);

// structuredClone throws DOMException DataCloneError
if (typeof G.structuredClone === "function") {
  const sc = G.structuredClone;
  hide(G, "structuredClone", function structuredClone(v) {
    try { return sc(v); } catch (e) {
      if (e && e.name === "DataCloneError" && !(e instanceof DOMEx)) throw dom(e.message, "DataCloneError");
      throw e;
    }
  });
}

hide(G, "reportError", function reportError(e) {
  let s; try { s = e && e.stack ? String(e.stack) : String(e); } catch (_) { s = "error"; }
  wpmu.log.error("Uncaught " + s);
});
const report = G.reportError;

// setTimeout/setInterval pass extra arguments
for (const nm of ["setTimeout", "setInterval"]) {
  const orig = G[nm];
  if (typeof orig === "function") hide(G, nm, function (fn, ms, ...rest) { return orig(rest.length > 0 && typeof fn === "function" ? () => fn(...rest) : fn, ms); });
}

// console extras
{
  const c = G.console, counts = new Map(), timers = new Map();
  const add = (k, f) => { if (typeof c[k] !== "function") hide(c, k, f); };
  add("debug", (...a) => c.info(...a));
  add("assert", (cond, ...a) => { if (!cond) c.error("Assertion failed" + (a.length ? ":" : ""), ...a); });
  add("count", (label) => { const l = label === undefined ? "default" : String(label); const n = (counts.get(l) || 0) + 1; if (counts.size < 256 || counts.has(l)) counts.set(l, n); c.info(l + ": " + n); });
  add("countReset", (label) => { counts.delete(label === undefined ? "default" : String(label)); });
  add("time", (label) => { const l = label === undefined ? "default" : String(label); if (timers.size < 256) timers.set(l, G.performance.now()); });
  const lap = (label, end, a) => { const l = label === undefined ? "default" : String(label); if (!timers.has(l)) return; c.info(l + ": " + (G.performance.now() - timers.get(l)).toFixed(3) + "ms", ...a); if (end) timers.delete(l); };
  add("timeEnd", (label) => lap(label, true, []));
  add("timeLog", (label, ...a) => lap(label, false, a));
  add("trace", (...a) => { let s = ""; try { s = String(new Error().stack || ""); } catch (_) {} c.info("Trace:", ...a, s); });
}

// Event, CustomEvent, EventTarget
const ES = new WeakMap(); // event -> dispatch state
const needArg = (n, w) => { if (n < 1) throw new TypeError("Failed to construct '" + w + "': 1 argument required"); };
if (!has("Event")) {
  class Event {
    constructor(type, init) {
      needArg(arguments.length, "Event");
      const i = init == null ? {} : Object(init);
      ES.set(this, { type: String(type), bubbles: !!i.bubbles, cancelable: !!i.cancelable, composed: !!i.composed, canceled: false, stop: false, target: null, current: null, phase: 0, passive: false, time: G.performance.now() });
    }
    get type() { return ES.get(this).type; }
    get target() { return ES.get(this).target; }
    get srcElement() { return ES.get(this).target; }
    get currentTarget() { return ES.get(this).current; }
    get eventPhase() { return ES.get(this).phase; }
    get bubbles() { return ES.get(this).bubbles; }
    get cancelable() { return ES.get(this).cancelable; }
    get composed() { return ES.get(this).composed; }
    get defaultPrevented() { return ES.get(this).canceled; }
    get isTrusted() { return false; }
    get timeStamp() { return ES.get(this).time; }
    composedPath() { const s = ES.get(this); return s.phase ? [s.current] : []; }
    preventDefault() { const s = ES.get(this); if (s.cancelable && !s.passive) s.canceled = true; }
    stopPropagation() {}
    stopImmediatePropagation() { ES.get(this).stop = true; }
  }
  for (const [k, v] of [["NONE", 0], ["CAPTURING_PHASE", 1], ["AT_TARGET", 2], ["BUBBLING_PHASE", 3]]) Object.defineProperty(Event, k, { value: v, enumerable: true });
  Object.defineProperty(Event.prototype, Symbol.toStringTag, { value: "Event", configurable: true });
  hide(G, "Event", Event);
}
if (!has("CustomEvent")) {
  class CustomEvent extends G.Event {
    #detail;
    constructor(type, init) { super(...arguments); this.#detail = init != null && init.detail !== undefined ? init.detail : null; }
    get detail() { return this.#detail; }
  }
  hide(G, "CustomEvent", CustomEvent);
}
const LS = new WeakMap(); // target -> Map(type -> listener records)
if (!has("EventTarget")) {
  const isEvent = (e) => e !== null && typeof e === "object" && ES.has(e);
  class EventTarget {
    constructor() {}
    addEventListener(type, cb, opts) {
      needArg(arguments.length < 2 ? 0 : 1, "addEventListener");
      if (cb == null) return;
      const o = typeof opts === "boolean" ? { capture: opts } : (opts == null ? {} : Object(opts));
      const signal = o.signal;
      if (signal !== undefined && signal !== null && !(signal instanceof G.AbortSignal)) throw new TypeError("signal is not an AbortSignal");
      if (signal && signal.aborted) return;
      let m = LS.get(this); if (!m) { m = new Map(); LS.set(this, m); }
      const t = String(type); let l = m.get(t); if (!l) { l = []; m.set(t, l); }
      const capture = !!o.capture;
      for (let i = 0; i < l.length; i++) if (l[i].cb === cb && l[i].capture === capture) return; // de-dup
      if (l.length >= 4096) throw dom("too many listeners for " + t, "QuotaExceededError");
      const rec = { cb, capture, once: !!o.once, passive: !!o.passive, removed: false };
      l.push(rec);
      if (signal) signal.addEventListener("abort", () => this.removeEventListener(t, cb, { capture }), { once: true });
    }
    removeEventListener(type, cb, opts) {
      const m = LS.get(this); const l = m && m.get(String(type)); if (!l || cb == null) return;
      const capture = typeof opts === "boolean" ? opts : !!(opts != null && Object(opts).capture);
      for (let i = 0; i < l.length; i++) if (l[i].cb === cb && l[i].capture === capture) { l[i].removed = true; l.splice(i, 1); return; }
    }
    dispatchEvent(ev) {
      if (!isEvent(ev)) throw new TypeError("dispatchEvent: argument is not an Event");
      const s = ES.get(ev);
      if (s.phase) throw dom("The event is already being dispatched.", "InvalidStateError");
      s.target = this; s.current = this; s.phase = 2; s.stop = false;
      const m = LS.get(this); const l = m && m.get(s.type);
      if (l) {
        const snap = l.slice();
        for (const pass of [true, false]) { // at the target the capturing listeners run first
          for (let i = 0; i < snap.length && !s.stop; i++) {
            const r = snap[i];
            if (r.removed || r.capture !== pass) continue;
            if (r.once) this.removeEventListener(s.type, r.cb, { capture: r.capture });
            s.passive = r.passive;
            try {
              if (typeof r.cb === "function") r.cb.call(this, ev);
              else if (r.cb && typeof r.cb.handleEvent === "function") r.cb.handleEvent(ev);
            } catch (e) { report(e); }
            s.passive = false;
          }
        }
      }
      s.phase = 0; s.current = null;
      return !s.canceled;
    }
  }
  Object.defineProperty(EventTarget.prototype, Symbol.toStringTag, { value: "EventTarget", configurable: true });
  hide(G, "EventTarget", EventTarget);
}

// AbortController, AbortSignal
const SG = new WeakMap();
let minting = false;
if (!has("AbortSignal") && !has("AbortController")) {
  class AbortSignal extends G.EventTarget {
    constructor() {
      if (!minting) throw new TypeError("Illegal constructor");
      super(); SG.set(this, { aborted: false, reason: undefined, on: null, wrap: null });
    }
    get aborted() { return SG.get(this).aborted; }
    get reason() { return SG.get(this).reason; }
    get onabort() { return SG.get(this).on; }
    set onabort(f) {
      const s = SG.get(this); s.on = typeof f === "function" ? f : null;
      if (s.on && !s.wrap) { s.wrap = (e) => { if (s.on) s.on.call(this, e); }; this.addEventListener("abort", s.wrap); }
    }
    throwIfAborted() { const s = SG.get(this); if (s.aborted) throw s.reason; }
    static abort(reason) { const sig = mint(); fire(sig, reason); return sig; }
    static timeout(ms) {
      const n = Number(ms);
      if (!(n >= 0) || n > 4294967295) throw new TypeError("AbortSignal.timeout: invalid duration");
      const sig = mint();
      wpmu.timer.after(n, () => fire(sig, dom("The operation timed out.", "TimeoutError")));
      return sig;
    }
    static any(signals) {
      const list = Array.from(signals);
      if (list.length > 1024) throw new RangeError("AbortSignal.any: too many signals");
      for (const x of list) if (!(x instanceof AbortSignal)) throw new TypeError("AbortSignal.any: not an AbortSignal");
      const sig = mint();
      for (const x of list) if (x.aborted) { fire(sig, x.reason); return sig; }
      const offs = [];
      for (const x of list) {
        const h = () => { for (const o of offs) o(); fire(sig, x.reason); };
        x.addEventListener("abort", h, { once: true });
        offs.push(() => x.removeEventListener("abort", h));
      }
      return sig;
    }
  }
  Object.defineProperty(AbortSignal.prototype, Symbol.toStringTag, { value: "AbortSignal", configurable: true });
  const mint = () => { minting = true; try { return new AbortSignal(); } finally { minting = false; } };
  const fire = (sig, reason) => {
    const s = SG.get(sig); if (s.aborted) return;
    s.aborted = true; s.reason = reason === undefined ? dom("signal is aborted without reason", "AbortError") : reason;
    sig.dispatchEvent(new G.Event("abort"));
  };
  class AbortController {
    #sig = mint();
    get signal() { return this.#sig; }
    abort(reason) { fire(this.#sig, reason); }
  }
  Object.defineProperty(AbortController.prototype, Symbol.toStringTag, { value: "AbortController", configurable: true });
  hide(G, "AbortSignal", AbortSignal); hide(G, "AbortController", AbortController);
}

// byte helpers
const MAX_BLOB = 16 * 1024 * 1024, MAX_LIVE = 32 * 1024 * 1024;
const toB64 = (u8) => {
  let s = "";
  for (let i = 0; i < u8.length; i += 8192) s += String.fromCharCode.apply(null, u8.subarray(i, i + 8192));
  return G.btoa(s);
};
const fromB64 = (b64) => { const s = G.atob(b64); const u = new Uint8Array(s.length); for (let i = 0; i < s.length; i++) u[i] = s.charCodeAt(i); return u; };
const viewBytes = (v) => v instanceof ArrayBuffer ? new Uint8Array(v) : new Uint8Array(v.buffer, v.byteOffset, v.byteLength);
const isBuf = (v) => v instanceof ArrayBuffer || ArrayBuffer.isView(v);

// crypto: getRandomValues, randomUUID, subtle.digest only
if (!has("crypto")) {
  const INT = ["Int8Array", "Uint8Array", "Uint8ClampedArray", "Int16Array", "Uint16Array", "Int32Array", "Uint32Array", "BigInt64Array", "BigUint64Array"];
  const isIntArray = (v) => { for (const n of INT) if (typeof G[n] === "function" && v instanceof G[n]) return true; return false; };
  const ALGO = { "SHA-1": "SHA-1", "SHA-256": "SHA-256", "SHA-384": "SHA-384", "SHA-512": "SHA-512" };
  const crypto = {
    getRandomValues(ta) {
      if (!isIntArray(ta)) throw dom("The data argument must be an integer-type TypedArray", "TypeMismatchError");
      if (ta.byteLength > 65536) throw dom("The ArrayBufferView's byte length (" + ta.byteLength + ") exceeds the number of bytes of entropy available via this API (65536)", "QuotaExceededError");
      if (ta.byteLength > 0) viewBytes(ta).set(fromB64(wpmu.crypto.random(ta.byteLength)));
      return ta;
    },
    randomUUID() {
      const b = fromB64(wpmu.crypto.random(16)); b[6] = (b[6] & 15) | 64; b[8] = (b[8] & 63) | 128;
      const h = "0123456789abcdef"; let s = "";
      for (let i = 0; i < 16; i++) { if (i === 4 || i === 6 || i === 8 || i === 10) s += "-"; s += h[b[i] >> 4] + h[b[i] & 15]; }
      return s;
    },
    subtle: Object.freeze({
      digest(algorithm, data) {
        return new Promise((resolve) => {
          const nm = typeof algorithm === "string" ? algorithm : (algorithm && typeof algorithm === "object" ? algorithm.name : undefined);
          const a = typeof nm === "string" ? ALGO[nm.toUpperCase()] : undefined;
          if (!isBuf(data)) throw new TypeError("digest: data must be an ArrayBuffer or a view");
          if (!a) throw dom("Unrecognized algorithm name", "NotSupportedError");
          const u = viewBytes(data);
          if (u.length > 16 * 1024 * 1024) throw dom("digest input is larger than 16 MiB", "QuotaExceededError");
          resolve(wpmu.crypto.digest(a, toB64(u)).then((r) => fromB64(r).buffer));
        });
      },
    }),
  };
  Object.defineProperty(crypto, Symbol.toStringTag, { value: "Crypto", configurable: true });
  hide(G, "crypto", Object.freeze(crypto));
}

// Blob, File, FormData: in memory
let live = 0;
const registry = typeof G.FinalizationRegistry === "function" ? new G.FinalizationRegistry((n) => { live -= n; }) : null;
const BL = new WeakMap(); // blob -> { bytes, type }
const account = (blob, n) => {
  if (n > MAX_BLOB) throw dom("Blob larger than 16 MiB", "QuotaExceededError");
  if (live + n > MAX_LIVE) throw dom("too many bytes held in Blobs (32 MiB)", "QuotaExceededError");
  if (registry) { live += n; registry.register(blob, n); }
};
const utf8 = (s) => new G.TextEncoder().encode(s);
const mkBlobs = () => {
  const typeOf = (t) => { const s = t === undefined ? "" : String(t); for (let i = 0; i < s.length; i++) { const c = s.charCodeAt(i); if (c < 0x20 || c > 0x7e) return ""; } return s.toLowerCase(); };
  const bytesOf = (b) => BL.get(b).bytes;
  const make = (self, bytes, type) => { account(self, bytes.length); BL.set(self, { bytes, type }); };
  class Blob {
    constructor(parts, options) {
      let list = [];
      if (parts !== undefined) {
        if (parts === null || typeof parts !== "object" || typeof parts[Symbol.iterator] !== "function") throw new TypeError("Blob parts must be an iterable");
        list = Array.from(parts);
      }
      let n = 0; const chunks = [];
      for (const p of list) {
        const u = p instanceof Blob ? bytesOf(p) : isBuf(p) ? viewBytes(p) : utf8(String(p));
        n += u.length; if (n > MAX_BLOB) throw dom("Blob larger than 16 MiB", "QuotaExceededError");
        chunks.push(u);
      }
      const bytes = new Uint8Array(n); let o = 0;
      for (const u of chunks) { bytes.set(u, o); o += u.length; }
      make(this, bytes, typeOf(options == null ? undefined : options.type));
    }
    get size() { return BL.get(this).bytes.length; }
    get type() { return BL.get(this).type; }
    slice(start, end, type) {
      const b = bytesOf(this), n = b.length;
      const rel = (v, d) => { if (v === undefined) return d; v = Math.trunc(Number(v)) || 0; return v < 0 ? Math.max(n + v, 0) : Math.min(v, n); };
      const s = rel(start, 0), e = rel(end, n);
      const out = Object.create(Blob.prototype); make(out, b.slice(s, Math.max(s, e)), typeOf(type));
      return out;
    }
    text() { return new Promise((res) => { res(new G.TextDecoder().decode(bytesOf(this))); }); }
    arrayBuffer() { return new Promise((res) => { res(bytesOf(this).slice().buffer); }); }
    bytes() { return new Promise((res) => { res(bytesOf(this).slice()); }); }
  }
  Object.defineProperty(Blob.prototype, Symbol.toStringTag, { value: "Blob", configurable: true });
  class File extends Blob {
    #name; #mod;
    constructor(bits, name, options) {
      if (arguments.length < 2) throw new TypeError("File constructor requires 2 arguments");
      super(bits, options);
      this.#name = String(name);
      this.#mod = options != null && options.lastModified !== undefined ? Math.trunc(Number(options.lastModified)) || 0 : Date.now();
    }
    get name() { return this.#name; }
    get lastModified() { return this.#mod; }
    get webkitRelativePath() { return ""; }
  }
  Object.defineProperty(File.prototype, Symbol.toStringTag, { value: "File", configurable: true });
  const FD = new WeakMap();
  const entry = (name, value, filename, arity) => {
    name = String(name);
    if (value instanceof Blob) {
      if (!(value instanceof File) || arity > 2) value = new File([value], arity > 2 ? String(filename) : (value instanceof File ? value.name : "blob"), { type: value.type, lastModified: value instanceof File ? value.lastModified : undefined });
    } else if (arity > 2) throw new TypeError("FormData: the filename argument needs a Blob value");
    else value = String(value);
    return [name, value];
  };
  class FormData {
    constructor(form) { if (form !== undefined) throw new TypeError("FormData: HTML forms are not supported"); FD.set(this, []); }
    append(name, value, filename) { const l = FD.get(this); if (l.length >= 65536) throw dom("too many FormData entries", "QuotaExceededError"); l.push(entry(name, value, filename, arguments.length)); }
    set(name, value, filename) {
      const l = FD.get(this), e = entry(name, value, filename, arguments.length); let at = -1;
      for (let i = 0; i < l.length; i++) if (l[i][0] === e[0]) { if (at < 0) { at = i; l[i] = e; } else { l.splice(i, 1); i--; } }
      if (at < 0) l.push(e);
    }
    get(name) { name = String(name); for (const e of FD.get(this)) if (e[0] === name) return e[1]; return null; }
    getAll(name) { name = String(name); return FD.get(this).filter((e) => e[0] === name).map((e) => e[1]); }
    has(name) { name = String(name); return FD.get(this).some((e) => e[0] === name); }
    delete(name) { name = String(name); const l = FD.get(this); for (let i = l.length - 1; i >= 0; i--) if (l[i][0] === name) l.splice(i, 1); }
    forEach(cb, thisArg) { if (typeof cb !== "function") throw new TypeError("FormData.forEach: callback is not a function"); for (const e of FD.get(this).slice()) cb.call(thisArg, e[1], e[0], this); }
    *entries() { for (const e of FD.get(this).slice()) yield [e[0], e[1]]; }
    *keys() { for (const e of FD.get(this).slice()) yield e[0]; }
    *values() { for (const e of FD.get(this).slice()) yield e[1]; }
    [Symbol.iterator]() { return this.entries(); }
  }
  Object.defineProperty(FormData.prototype, Symbol.toStringTag, { value: "FormData", configurable: true });
  return { Blob, File, FormData, FD, bytesOf };
};
let blobs = null;
const B = () => blobs || (blobs = mkBlobs());
lazy("Blob", () => B().Blob);
lazy("File", () => B().File);
lazy("FormData", () => B().FormData);

// request bodies: http.request {body} also takes URLSearchParams, FormData, Blob and buffers;
// they travel as bodyBase64 (binary safe) with a default content-type.
const concat = (parts) => { let n = 0; for (const p of parts) n += p.length; if (n > MAX_BLOB) throw dom("request body larger than 16 MiB", "QuotaExceededError"); const o = new Uint8Array(n); let k = 0; for (const p of parts) { o.set(p, k); k += p.length; } return o; };
const multipart = (fd) => {
  const r = fromB64(wpmu.crypto.random(12)); let boundary = "----WaypointMUFormBoundary";
  for (const x of r) boundary += "0123456789abcdef"[x >> 4];
  const esc = (s) => s.split("\r").join("%0D").split("\n").join("%0A").split('"').join("%22");
  const parts = [];
  for (const [name, v] of fd.entries()) {
    if (typeof v === "string") parts.push(utf8("--" + boundary + '\r\nContent-Disposition: form-data; name="' + esc(name) + '"\r\n\r\n'), utf8(v.split("\r\n").join("\n").split("\n").join("\r\n")), utf8("\r\n"));
    else parts.push(utf8("--" + boundary + '\r\nContent-Disposition: form-data; name="' + esc(name) + '"; filename="' + esc(v.name) + '"\r\nContent-Type: ' + (v.type || "application/octet-stream") + "\r\n\r\n"), B().bytesOf(v), utf8("\r\n"));
  }
  parts.push(utf8("--" + boundary + "--\r\n"));
  return { bytes: concat(parts), type: "multipart/form-data; boundary=" + boundary };
};
const bodyOf = (body) => {
  if (typeof body === "string") return null;
  if (G.URLSearchParams && body instanceof G.URLSearchParams) return { bytes: utf8(body.toString()), type: "application/x-www-form-urlencoded;charset=UTF-8" };
  if (isBuf(body)) return { bytes: viewBytes(body).slice(), type: "" };
  if (typeof body === "object" && body !== null) {
    const b = blobs && blobs.Blob, f = blobs && blobs.FormData;
    if (f && body instanceof f) return multipart(body);
    if (b && body instanceof b) return { bytes: blobs.bytesOf(body), type: body.type };
  }
  return null;
};
const signalled = (orig, withBody) => (url, opts) => {
  if (opts === undefined || opts === null || typeof opts !== "object") return orig(url, opts);
  const sig = opts.signal;
  let o = opts;
  if ("signal" in opts || (withBody && opts.body !== undefined && typeof opts.body !== "string")) {
    o = Object.assign({}, opts); delete o.signal;
    if (withBody) {
      const c = bodyOf(opts.body);
      if (c) {
        delete o.body; o.bodyBase64 = toB64(c.bytes);
        if (c.type) { const h = Object.assign({}, o.headers); let set = false; for (const k of Object.keys(h)) if (k.toLowerCase() === "content-type") set = true; if (!set) h["Content-Type"] = c.type; o.headers = h; }
      }
    }
  }
  if (sig === undefined || sig === null) return orig(url, o);
  if (!(sig instanceof G.AbortSignal)) return Promise.reject(new TypeError("signal is not an AbortSignal"));
  if (sig.aborted) return Promise.reject(sig.reason);
  return new Promise((resolve, reject) => {
    const onabort = () => reject(sig.reason);
    sig.addEventListener("abort", onabort, { once: true });
    orig(url, o).then((v) => { sig.removeEventListener("abort", onabort); resolve(v); }, (e) => { sig.removeEventListener("abort", onabort); reject(e); });
  });
};
if (wpmu.fetch) wpmu.fetch = signalled(wpmu.fetch, false);
if (wpmu.http && wpmu.http.request) wpmu.http.request = signalled(wpmu.http.request, true);

// fetch(url, init): a thin alias over wpmu.http.request, lazily built. The answer is a minimal
// Response-like object (the body is the text the host returned, so binary bodies are not byte-exact).
lazy("fetch", () => {
  class Response {
    #r; #used = false;
    constructor(r) { this.#r = r; this.status = r.status; this.statusText = r.reason || ""; this.ok = !!r.ok; this.url = r.url || ""; this.redirected = false; this.type = "basic";
      const h = r.headers || {}, low = {}; for (const k of Object.keys(h)) low[k.toLowerCase()] = h[k];
      this.headers = Object.freeze({ get: (n) => { n = String(n).toLowerCase(); return Object.prototype.hasOwnProperty.call(low, n) ? low[n] : null; }, has: (n) => Object.prototype.hasOwnProperty.call(low, String(n).toLowerCase()), forEach: (cb) => { for (const k of Object.keys(h)) cb(h[k], k); }, entries: () => Object.keys(h).map((k) => [k, h[k]])[Symbol.iterator]() }); }
    get bodyUsed() { return this.#used; }
    #take() { if (this.#used) throw new TypeError("body already read"); this.#used = true; return this.#r.text || ""; }
    text() { return new Promise((res) => res(this.#take())); }
    json() { return new Promise((res) => res(JSON.parse(this.#take()))); }
    arrayBuffer() { return new Promise((res) => res(utf8(this.#take()).buffer)); }
    blob() { return new Promise((res) => { const t = this.headers.get("content-type"); res(new G.Blob([this.#take()], { type: t || "" })); }); }
    clone() { throw new TypeError("Response.clone is not supported"); }
  }
  return function fetch(input, init) {
    return new Promise((resolve, reject) => {
      const i = init == null ? {} : init, o = {};
      if (i.method !== undefined) o.method = String(i.method);
      if (i.headers !== undefined) { const h = {}; if (typeof i.headers.forEach === "function" && !Array.isArray(i.headers)) i.headers.forEach((v, k) => { h[k] = String(v); }); else if (Array.isArray(i.headers)) for (const p of i.headers) h[p[0]] = String(p[1]); else for (const k of Object.keys(i.headers)) h[k] = String(i.headers[k]); o.headers = h; }
      if (i.body !== undefined && i.body !== null) o.body = i.body;
      if (i.signal !== undefined) o.signal = i.signal;
      const url = typeof input === "string" ? input : (input && typeof input.href === "string" ? input.href : String(input));
      wpmu.http.request(url, o).then((r) => resolve(new Response(r)), reject);
    });
  };
});

// navigator
lazy("navigator", () => {
  const i = wpmu.navigator.info() || {};
  const ua = "WaypointMU" + (i.version ? "/" + i.version : "") + (i.front ? " (" + i.front + ")" : "");
  const lang = i.language || "en-US";
  const nav = { userAgent: ua, language: lang, languages: Object.freeze([lang]), onLine: true, hardwareConcurrency: 1, platform: i.platform || "" };
  Object.defineProperty(nav, Symbol.toStringTag, { value: "Navigator", configurable: true });
  return Object.freeze(nav);
});
})();
`
