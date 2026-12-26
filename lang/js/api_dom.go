// SPDX-License-Identifier: GPL-3.0-or-later

package js

import "github.com/waypointmu/waypointmu/abi"

// api_dom.go: the objects of the global "dom" (abi/dom.go, ui/dom). The tree is Go's; a node here
// is its document and number. Listeners are the script's own functions and stay here; the
// compiled tree names one dispatcher per script.

func init() {
	jsAdapters["dom.create"] = plainAdapter
	jsAdapters["dom._call"] = plainAdapter
}

// plainAdapter binds an adapter entry's handler as a plain call; the prelude builds on it.
func plainAdapter(e *abi.Entry) error {
	e2 := *e
	e2.Tier = abi.Auto
	return jsBinder{}.Bind(&e2)
}

const domPrelude = `{
const dom = globalThis.dom, rawCreate = dom.create, rawCall = dom._call;
const docs = new Map();
let dispatcher;
const camel = (p) => typeof p === "string" && !(p in Object.prototype) && p !== "then" && p !== "toJSON";
const callbackId = () => {
  if (dispatcher === undefined) {
    try { dispatcher = wpmu.ui._raw.callback((e) => { const a = e && e.args; const d = a && docs.get(a.doc); if (d) d._dispatch(a.node, e.name, e.value); }); }
    catch (_) { return ""; }
  }
  return dispatcher;
};
const report = (e) => wpmu.log.error("dom listener: " + (e && e.stack ? e.stack : String(e)));

class Target {
  constructor(doc, id) { Object.defineProperties(this, { _doc: { value: doc, configurable: true }, _id: { value: id }, _on: { value: new Map() } }); }
  _call(op, ...args) { return this._doc._op(this._id, op, args); }
  addEventListener(type, fn, options) {
    if (typeof fn !== "function") return;
    type = String(type);
    const list = this._on.get(type) || [];
    if (list.some((l) => l.fn === fn)) return;
    list.push({ fn, once: !!(options && options.once) });
    this._on.set(type, list);
    this._listening(type);
  }
  removeEventListener(type, fn) {
    type = String(type);
    const list = (this._on.get(type) || []).filter((l) => l.fn !== fn);
    if (list.length) this._on.set(type, list); else this._on.delete(type);
    this._listening(type);
  }
  _listening(type) { this._call("listen", type, this._on.has(type) || typeof this["_h_" + type] === "function"); }
  _fire(event) {
    Object.defineProperty(event, "currentTarget", { value: this, configurable: true });
    const list = [...(this._on.get(event.type) || [])];
    const own = this["_h_" + event.type];
    if (own) list.push({ fn: own });
    for (const l of list) {
      if (l.once) this.removeEventListener(event.type, l.fn);
      try { if (l.fn.call(this, event) === false) event.preventDefault(); } catch (e) { report(e); }
      if (event._now) break;
    }
  }
}
for (const type of ["click", "change", "input", "submit"]) {
  Object.defineProperty(Target.prototype, "on" + type, {
    get() { return this["_h_" + type] || null; },
    set(fn) { Object.defineProperty(this, "_h_" + type, { value: typeof fn === "function" ? fn : null, writable: true, configurable: true }); this._listening(type); },
  });
}

class Node extends Target {
  get ownerDocument() { return this._doc; }
  get classList() {
    const n = this, list = () => n._call("classes");
    return {
      add: (...c) => { n._call("classAdd", ...c.map(String)); }, remove: (...c) => { n._call("classRemove", ...c.map(String)); },
      toggle: (c, on) => n._call("classToggle", String(c), on === undefined ? null : !!on), contains: (c) => n._call("classContains", String(c)),
      replace: (a, b) => n._call("classReplace", String(a), String(b)), item: (i) => list()[i] ?? null,
      get length() { return list().length; }, get value() { return n.className; }, toString: () => n.className,
      forEach: (fn) => list().forEach(fn), [Symbol.iterator]: () => list()[Symbol.iterator](),
    };
  }
  get style() {
    const n = this;
    const own = {
      setProperty: (k, v) => { n._call("styleSet", String(k), v === null || v === undefined ? "" : String(v)); },
      getPropertyValue: (k) => n._call("styleGet", String(k)),
      removeProperty: (k) => { const was = n._call("styleGet", String(k)); n._call("styleSet", String(k), ""); return was; },
    };
    return new Proxy(own, {
      get: (s, p) => p === "cssText" ? n._call("getAttribute", "style") || "" : p in s ? s[p] : camel(p) ? n._call("styleGet", p) : undefined,
      set: (s, p, v) => { if (p === "cssText") n._call("setAttribute", "style", String(v)); else s.setProperty(p, v); return true; },
    });
  }
  set style(v) { this._call("setAttribute", "style", String(v)); }
  get dataset() {
    const n = this;
    return new Proxy({}, {
      get: (_, p) => camel(p) ? n._call("dataGet", p) ?? undefined : undefined,
      set: (_, p, v) => { n._call("dataSet", p, String(v)); return true; },
      has: (_, p) => camel(p) && n._call("dataGet", p) !== null,
      deleteProperty: (_, p) => { n._call("dataDelete", p); return true; },
      ownKeys: () => Object.keys(n._call("dataset") || {}),
      getOwnPropertyDescriptor: (_, p) => { const v = n._call("dataGet", p); return v === null ? undefined : { value: v, enumerable: true, configurable: true, writable: true }; },
    });
  }
  getAttribute(k) { return this._call("getAttribute", String(k)); }
  setAttribute(k, v) { this._call("setAttribute", String(k), String(v)); }
  getBoundingClientRect() { throw new Error("getBoundingClientRect: a dom document is not laid out or measured"); }
  focus() {}
  blur() {}
  click() { this._doc._dispatch(this._id, "click"); }
  dispatchEvent(event) {
    const e = this._doc._event(String(event && event.type), this, event && event.detail);
    this._doc._bubble(this._id, e);
    return !e.defaultPrevented;
  }
}
for (const p of ["nodeType", "nodeName", "tagName", "localName", "childElementCount", "isConnected", "outerHTML", "scrollHeight",
  "parentNode", "parentElement", "childNodes", "children", "firstChild", "lastChild", "firstElementChild", "lastElementChild",
  "nextSibling", "previousSibling", "nextElementSibling", "previousElementSibling"]) {
  Object.defineProperty(Node.prototype, p, { get() { return this._call("get", p); } });
}
for (const p of ["id", "className", "title", "name", "type", "src", "href", "alt", "placeholder", "htmlFor", "role", "checked",
  "disabled", "hidden", "selected", "data", "nodeValue", "textContent", "innerText", "innerHTML", "value", "scrollTop"]) {
  Object.defineProperty(Node.prototype, p, {
    get() { return this._call("get", p); },
    set(v) { this._call("set", p, v === undefined || v === null ? "" : typeof v === "object" ? String(v) : v); },
  });
}
for (const m of ["hasAttribute", "removeAttribute", "toggleAttribute", "getAttributeNames", "querySelector", "querySelectorAll",
  "getElementsByClassName", "getElementsByTagName", "matches", "closest", "contains", "appendChild", "insertBefore", "removeChild",
  "replaceChild", "remove", "append", "prepend", "replaceChildren", "before", "after", "replaceWith", "insertAdjacentHTML",
  "insertAdjacentElement", "insertAdjacentText", "cloneNode", "scrollIntoView"]) {
  Object.defineProperty(Node.prototype, m, { value(...args) {
    if (m === "scrollIntoView") args = [];
    return this._call(m, ...args);
  }, writable: true, configurable: true });
}

class Document extends Target {
  constructor(id) { super(null, 0); Object.defineProperties(this, { _n: { value: id }, _nodes: { value: new Map() } }); Object.defineProperty(this, "_doc", { value: this }); }
  _node(id) { let n = this._nodes.get(id); if (!n) { n = new Node(this, id); this._nodes.set(id, n); } return n; }
  _op(node, op, args) {
    for (let i = 0; i < args.length; i++) {
      const a = args[i];
      if (a instanceof Node) { if (a._doc !== this) throw new Error("the node belongs to another document"); args[i] = { $n: a._id }; }
      else if (a !== null && typeof a === "object") args[i] = String(a);
      else if (a === undefined) args[i] = null;
    }
    const r = rawCall(this._n, node, op, args);
    if (r.f) for (const id of r.f) this._nodes.delete(id);
    if (r.n !== undefined) return this._node(r.n);
    if (r.l !== undefined) return r.l.map((id) => this._node(id));
    return r.v === undefined ? null : r.v;
  }
  get body() { return this._call("get", "body"); }
  get head() { return this._call("get", "head"); }
  get documentElement() { return this._call("get", "documentElement"); }
  get nodeType() { return 9; }
  compile() { return this._call("compile", callbackId()); }
  changes() { return this._call("changes"); }
  unsupported() { return this._call("unsupported"); }
  close() { this._call("close"); this._nodes.clear(); this._on.clear(); docs.delete(this._n); }
  getComputedStyle(el) {
    return new Proxy({ getPropertyValue: (k) => el._call("computed", String(k)) || "" }, {
      get: (s, p) => p in s ? s[p] : camel(p) ? el._call("computed", p) || "" : undefined,
    });
  }
  _event(type, target, detail) {
    return { type, target, detail, defaultPrevented: false, _stop: false, _now: false,
      preventDefault() { this.defaultPrevented = true; }, stopPropagation() { this._stop = true; },
      stopImmediatePropagation() { this._stop = true; this._now = true; } };
  }
  _bubble(id, event) {
    const path = id === 0 ? [] : this._op(id, "path", []);
    for (const n of path) { n._fire(event); if (event._stop) return; }
    this._fire(event);
  }
  _dispatch(id, name, value) {
    let node;
    try { node = this._node(id); if (value !== undefined && value !== null && name === "change") node._call("input", value); node._call("get", "nodeType"); }
    catch (_) { return; }
    const send = (type, target) => { const e = this._event(type, target); this._bubble(target._id, e); return !e.defaultPrevented; };
    if (name === "click") {
      if (send("click", node)) { const form = node._call("form", "submit"); if (form) send("submit", form); }
    } else if (name === "change") {
      if (node.type === "checkbox" || node.type === "radio") send("click", node);
      send("input", node); send("change", node);
    } else if (name === "submit") {
      const e = this._event("keydown", node); e.key = "Enter"; this._bubble(id, e);
      const form = node._call("form", ""); if (form && !e.defaultPrevented) send("submit", form);
    }
  }
}
for (const m of ["createElement", "createTextNode", "createDocumentFragment", "getElementById", "querySelector", "querySelectorAll",
  "getElementsByClassName", "getElementsByTagName", "contains"]) {
  Object.defineProperty(Document.prototype, m, { value(...args) { return this._call(m, ...args); } });
}
dom.create = (markup, options) => { const id = rawCreate(markup, options); const d = new Document(id); docs.set(id, d); return d; };
}
`
