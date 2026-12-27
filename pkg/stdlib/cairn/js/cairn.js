// SPDX-License-Identifier: GPL-3.0-or-later
// cairn wpmu: the cairn UI library for wpmu (built from src/ and hosts/cairn.wpmu.js; do not edit).
var __defProp = Object.defineProperty;
var __defNormalProp = (obj, key, value) => key in obj ? __defProp(obj, key, { enumerable: true, configurable: true, writable: true, value }) : obj[key] = value;
var __publicField = (obj, key, value) => __defNormalProp(obj, typeof key !== "symbol" ? key + "" : key, value);

// hosts/cairn.wpmu.js
var host = globalThis.wpmu;
var raw = host.ui._raw;
var ENGINE_UI = /* @__PURE__ */ new Set(["bar", "menu", "arrangement", "target"]);
function markup(g) {
  if (!g || typeof g.parse !== "function") return void 0;
  return {
    parse: (text2) => {
      try {
        return g.parse(text2);
      } catch (e) {
        const msg = String(e && e.message || e);
        const m = /line (\d+), column (\d+): ([\s\S]*)/.exec(msg);
        throw Object.assign(new Error(m ? m[3] : msg), { line: m ? Number(m[1]) : 1, col: m ? Number(m[2]) : 1 });
      }
    }
  };
}
var abi = {
  // version: the ABI version this file implements. The library checks it at load against the
  // version it needs (src/version.ts, `abiVersion`). Bump it when any entry changes shape (docs/abi.md).
  version: 18,
  wm: {
    // op(windowId, op, arg?): window operations (title, surface, dock, float, tab, close, ...).
    op: (...a) => raw.wm.op(...a),
    // info(): the window manager's state: windows, screens, current, console, heads, and
    // reducedMotion (true when the player asks for less motion; the library reads it).
    info: (...a) => raw.wm.info(...a),
    // window(spec, node): create a window; returns its info.
    window: (...a) => raw.wm.window(...a),
    // focus(windowId, head): give a window the focus on a head.
    focus: (...a) => raw.wm.focus(...a),
    // frame(screen, node): set the screen's frame node.
    frame: (...a) => raw.wm.frame(...a),
    // tile(screen, direction, windowIds): arrange windows on a screen.
    tile: (...a) => raw.wm.tile(...a),
    // show(screen, head): show a screen on a head.
    show: (...a) => raw.wm.show(...a),
    // screen(name): create or select a screen.
    screen: (...a) => raw.wm.screen(...a),
    // patch(tree, patches): apply one atomic batch of patches to a tree.
    patch: (...a) => raw.wm.patch(...a),
    // on(handler): subscribe to window-manager events.
    on: (...a) => raw.wm.on(...a),
    // attention(windowId, level): flag a window that needs the user's eye; level "clear" removes it.
    attention: (...a) => raw.wm.attention(...a),
    data: {
      // get(path): read package data.
      get: (...a) => raw.wm.data.get(...a),
      // set(path, value): write package data.
      set: (...a) => raw.wm.data.set(...a)
    },
    theme: {
      // get(name?): a theme by name, or the current one.
      get: (...a) => raw.wm.theme.get(...a),
      // set(name): make a theme current.
      set: (...a) => raw.wm.theme.set(...a),
      // register(spec): add a theme.
      register: (...a) => raw.wm.theme.register(...a),
      // extend(base, name, overrides): a new theme from a base.
      extend: (...a) => raw.wm.theme.extend(...a),
      // state(name): switch the current theme's named state.
      state: (...a) => raw.wm.theme.state(...a)
    }
  },
  // anim: the host's animation, the engine's renderer animation at ui._raw.anim (engine ABI 18).
  // available is false when the host has no such object, and cairn degrades.
  anim: {
    available: typeof raw.anim === "object" && raw.anim !== null,
    // tween(targetId, to, opts): start a tween; returns the host's animation id.
    tween: (...a) => raw.anim.tween(...a),
    // effect(targetId, name, opts): start a standard effect; returns the host's id.
    effect: (...a) => raw.anim.effect(...a),
    // stop(animationId, opts): stop an animation.
    stop: (...a) => raw.anim.stop(...a),
    // pause(animationId) and resume(animationId).
    pause: (...a) => raw.anim.pause(...a),
    resume: (...a) => raw.anim.resume(...a),
    // done(animationId, fn): call fn once the animation finishes or stops.
    done: (...a) => raw.anim.done(...a)
  },
  // el: the host's element entries, by element name (the node's id), not by window id. setState
  // exists only when the host draws element states; its absence is how the library knows to emulate
  // hover (src/element.ts checks `abi.el.setState !== undefined`).
  el: {
    // bind(name, prop, source): bind a property of the element to data.
    bind: (...a) => host.ui.el.bind(...a),
    // set(name, props): set the element's props, including `states` (the overrides of each state).
    set: (...a) => host.ui.el.set(...a),
    // setState(name, state, on): mark a state of the element as holding or not.
    ...typeof host.ui.el?.setState === "function" ? { setState: (...a) => host.ui.el.setState(...a) } : {}
  },
  // art: named groups of an SVG drawing (amendments A4, A5, A7). Optional, like `anim`: available is
  // false when the host has no `ui.art`, and cairn.layout degrades (docs/layout.md, "Host ABI additions").
  art: {
    available: typeof host.ui.art === "object" && host.ui.art !== null,
    // part(name, ref, attrs): set attributes of the group `ref` of the art element `name`.
    part: (...a) => host.ui.art.part(...a),
    // repeat(name, ref, rows): clone the group `ref` once per row and apply each row's attributes.
    repeat: (...a) => host.ui.art.repeat(...a),
    // hit(name, ref, opts, callbackId): make the group `ref` clickable; the host sends a `hit` event.
    hit: (...a) => host.ui.art.hit(...a),
    // effect(name, ref, effect, opts): play a standard effect on a group; returns an id.
    effect: (...a) => host.ui.art.effect(...a),
    // stop(id): stop an effect started with effect.
    stop: (...a) => host.ui.art.stop(...a)
  },
  // strictProps: the engine refuses a whole window for one prop that a widget does not have (cairn-lua's rule:
  // an engine with the canvas query does).
  strictProps: typeof raw.canvas === "function",
  // canvas: whether the client shows a canvas node's layers (pictures at places with click areas); a
  // terminal does not. mudart: the client's compiled-art reader. frame(source, state) takes a .mudart's
  // text or its path in the package and returns {viewBox, layers, hits, boxes, skipped?, fonts?}; info(source)
  // returns {viewBox, ids, tags, states, animations, fonts} (API version 20; a host with it reads compiled art 0.2
  // and runs its animations). Both optional.
  get canvas() {
    return typeof raw.canvas === "function" && raw.canvas() === true;
  },
  // cells: a terminal whose engine draws a drawing's character art (a canvas given the frame's `cells`).
  get cells() {
    return typeof raw.canvas === "function" && raw.canvas() !== true && typeof raw.mudart?.info === "function";
  },
  mudart: raw.mudart ? {
    frame: (...a) => raw.mudart.frame(...a),
    ...typeof raw.mudart.info === "function" ? { info: (...a) => raw.mudart.info(...a) } : {}
  } : void 0,
  // mud3d: the host's own 3D renderer (docs/mud3d.md, "Host ABI"): load(path or text) gives a handle and what the
  // model holds, unload(handle) lets go; a ship is a `mud3d` node. Optional, and in no WaypointMU release yet.
  mud3d: typeof raw.mud3d?.load === "function" && typeof raw.mud3d?.unload === "function" ? {
    load: (...a) => raw.mud3d.load(...a),
    unload: (...a) => raw.mud3d.unload(...a),
    ...typeof raw.mud3d.configure === "function" ? { configure: (...a) => raw.mud3d.configure(...a) } : {}
  } : void 0,
  // read(path): a file of the calling package as text, or null. Optional; used to give compiled art's reader a
  // drawing with effects added to it.
  read: typeof raw.read === "function" ? (...a) => raw.read(...a) : void 0,
  // xml: the host's own XML parser, layer 1 of the layout loader (cairn.xml.parse). Optional: absent when the host
  // has none. The engine's is a global of its own, not a member of wpmu; its error says "line L, column C: why".
  xml: markup(globalThis.xml),
  // html: the same for an HTML fragment (the engine's html.parse); no part of the library reads it yet.
  html: markup(globalThis.html),
  // layout: the host's own layout reader. Optional. parse(xml) returns the compiled layout (an object or JSON
  // text) exactly as the layout compiler would; WaypointMU's engine already reads layout XML (wpmu.ui.load).
  // It lives with the other raw primitives (ui._raw), because the library installs its own `layout` on wpmu.ui.
  layout: typeof raw.layout === "object" && raw.layout !== null && typeof raw.layout.parse === "function" ? { parse: (...a) => raw.layout.parse(...a) } : void 0,
  // expr: which functions the host's native expression language (computed, "=<expr>") has. Optional: absent
  // means the base set of waypointmu/ui/expr.go (min max round floor ceil abs pct str upper lower len). A host
  // that also has fmt, si, has or coalesce lists them, and cairn.layout then emits them for filters (A11).
  expr: Array.isArray(raw.expr?.functions) ? { functions: [...raw.expr.functions] } : void 0,
  workspace: {
    // open(spec, onEvent): open a workspace; returns its tree id.
    open: (...a) => raw.workspace.open(...a),
    // call(tree, operation, ...args): an operation on an open workspace.
    call: (...a) => raw.workspace.call(...a)
  },
  // catalogue(): the event catalogue (widget name to its event names).
  catalogue: (...a) => raw.catalogue(...a),
  // callback(fn): register a callback with the host; returns an id.
  callback: (...a) => raw.callback(...a),
  // timer: the host's timers, from the wpmu global (not the UI raw object). after(ms, fn) and
  // every(ms, fn) return a handle; cancel(handle) stops either.
  timer: {
    after: (...a) => host.timer.after(...a),
    every: (...a) => host.timer.every(...a),
    cancel: (...a) => host.timer.cancel(...a)
  },
  // gmcp.supportReport(pkg, items): report what cairn degraded (GMCP+ 3.3.11). pkg "" is the client
  // as a whole. Without a host report, the call does nothing (the degrade keeps the end state). The report
  // is advisory: the engine refuses it without GMCP or the permission, and that must not stop a window.
  gmcp: {
    supportReport: typeof host.gmcp?.supportReport === "function" ? (...a) => {
      try {
        return host.gmcp.supportReport(...a);
      } catch {
        return void 0;
      }
    } : () => void 0
  },
  // log(level, text): write to the host's log. level is "error", "warn" or "info".
  log: (level, text2) => host.log[level](text2),
  // install(api): publish the library's public API on the host global (wpmu.ui).
  // wpmu.ui already has bar, menu, arrangement and target of its own (the engine's calls that cairn.bar,
  // cairn.menu, cairn.arrangement and cairn.target wrap): those are not replaced, or the wrapper would call itself.
  install: (api2) => {
    for (const k of Object.keys(api2)) if (!ENGINE_UI.has(k)) host.ui[k] = api2[k];
  }
};
var fn = (o, name) => o != null && typeof o[name] === "function";
var pass = (o, names2) => o != null && names2.every((n) => fn(o, n)) ? Object.fromEntries(names2.map((n) => [n, (...a) => o[n](...a)])) : void 0;
var optional = (o, names2) => {
  const have = names2.filter((n) => fn(o, n));
  return have.length ? Object.fromEntries(have.map((n) => [n, (...a) => o[n](...a)])) : void 0;
};
{
  const accepts = ["world", "library", "extension", "doc/client-help", "doc/game-help", "doc/package-help", "doc/how-to", "doc/tutorial"];
  if (host.front === "gui") accepts.push("skin");
  const version2 = typeof host.version === "string" ? host.version : void 0;
  abi.platform = {
    name: host.front === "gui" ? "waypointmu-client" : "waypointmu-engine",
    version: version2,
    accepts,
    capabilities: { "js:quickjs": true, "api:waypointmu": version2 || true, "gmcp-plus": true }
  };
}
abi.fs = pass(host.fs, ["read", "write", "remove"]) && { ...pass(host.fs, ["read", "write", "remove"]), ...optional(host.fs, ["list"]) };
abi.store = pass(host.store?.kv, ["get", "set"]) && { ...pass(host.store.kv, ["get", "set"]), ...optional(host.store.kv, ["delete", "keys"]) };
abi.triggers = pass(host.triggers, ["add", "remove"]) && { ...pass(host.triggers, ["add", "remove"]), ...optional(host.triggers, ["enable"]) };
abi.line = pass(host.line, ["text", "gag"]);
abi.send = typeof host.send === "function" ? (...a) => host.send(...a) : void 0;
abi.session = optional(host.session, ["gameType", "setGameType", "character", "charset", "charsets", "latency", "capture", "feed", "disconnect"]);
abi.sessions = host.sessions != null ? { ...optional(host.sessions, ["get", "reconnect", "capture", "send"]) } : void 0;
abi.gmcp.on = fn(host.gmcp, "on") ? (...a) => host.gmcp.on(...a) : void 0;
abi.gmcp.off = fn(host.events, "off") ? (...a) => host.events.off(...a) : void 0;
abi.gmcp.get = fn(host.gmcp, "get") ? (...a) => host.gmcp.get(...a) : void 0;
abi.gmcp.tree = fn(host.gmcp, "tree") ? (...a) => host.gmcp.tree(...a) : void 0;
abi.gmcp.replayed = fn(host.gmcp, "replayed") ? (...a) => host.gmcp.replayed(...a) : void 0;
abi.gmcp.send = fn(host.gmcp, "send") ? (...a) => host.gmcp.send(...a) : void 0;
abi.gmcp.supports = optional(host.gmcp?.supports, ["add", "remove"]);
abi.msdp = optional(host.msdp, ["on", "off", "get", "send"]);
abi.pkg = fn(host.pkg?.settings, "open") ? { settings: { open: (...a) => host.pkg.settings.open(...a) } } : void 0;
abi.events = optional(host.events, ["on", "off"]);
abi.perm = optional(host.perm, ["has", "request"]);
abi.worlds = host.worlds != null ? {
  ...optional(host.worlds, ["list", "get", "getField", "setField"]),
  fields: optional(host.worlds.fields, ["register", "unregister"])
} : void 0;
abi.world = optional(host.world, ["gplus", "control"]);
abi.screens = optional(host.screen, ["available", "register", "show", "post", "unregister", "open", "message"]);
abi.bar = optional(host.ui?.bar, ["set", "remove", "list"]);
abi.menu = host.ui?.menu?.section != null ? { section: optional(host.ui.menu.section, ["set", "remove"]) } : void 0;
abi.commands = optional(host.ui?.commands, ["set", "remove"]);
abi.chrome = optional(host.ui?.chrome, ["info"]);
abi.arrangement = optional(host.ui?.arrangement, ["get", "set", "legacy", "capabilities"]);
abi.target = typeof host.ui?.target === "function" ? (...a) => host.ui.target(...a) : void 0;
abi.exec = optional(host.exec, ["run", "allowed", "allow", "remove"]);
abi.dialog = host.dialog != null ? optional(host.dialog, ["available", "readFile", "open", "save"]) : void 0;
if (fn(host.dialog, "form")) {
  abi.dialog = abi.dialog || {};
  abi.dialog.form = (...a) => host.dialog.form(...a);
  if (fn(host.dialog.form, "update")) abi.dialog.formUpdate = (...a) => host.dialog.form.update(...a);
  if (fn(host.dialog.form, "close")) abi.dialog.formClose = (...a) => host.dialog.form.close(...a);
}
abi.rawUi = raw;

// src/errors.ts
var CairnError = class extends Error {
  /**
   * @param code A stable code.
   * @param message A message for people.
   * @param reason The reason name from the report vocabulary, if the error has one.
   */
  constructor(code, message, reason = null) {
    super(message);
    /** A stable machine-readable code, such as `"UNKNOWN_EASING"` or `"UNSUPPORTED"`. */
    __publicField(this, "code");
    /**
     * The reason name from GMCP+ section 3.3.11 (Appendix D of the protocol), or null. Set on
     * `ABI_MISMATCH`, whose reason is `abi_mismatch`.
     */
    __publicField(this, "reason");
    this.name = "CairnError";
    this.code = code;
    this.reason = reason;
  }
};
var CairnUnsupported = class extends CairnError {
  /**
   * @param cairnName The cairn name.
   * @param feature The feature set.
   */
  constructor(cairnName, feature) {
    super("UNSUPPORTED", `${cairnName} is not supported on this host (feature ${feature})`);
    /** The cairn name that is not supported, such as `"anim.progress"`. Also the error's `name`. */
    __publicField(this, "cairnName");
    /** The feature set the name belongs to, such as `"animation"` (section 3.2.11). */
    __publicField(this, "feature");
    this.name = cairnName;
    this.cairnName = cairnName;
    this.feature = feature;
  }
};

// src/version.ts
var version = "0.9.11";
var abiVersion = 18;
var requiresEngine = ">=0.1.0-beta9";
if (abi.version !== abiVersion) {
  throw new CairnError("ABI_MISMATCH", `cairn ${version} needs host ABI ${abiVersion}; the host provides ${String(abi.version)}`, "abi_mismatch");
}

// src/ease.ts
var C1 = 1.70158;
var C2 = C1 * 1.525;
var C3 = C1 + 1;
var C4 = 2 * Math.PI / 3;
var C5 = 2 * Math.PI / 4.5;
var outBounce = (t) => {
  const n = 7.5625;
  const d = 2.75;
  if (t < 1 / d) return n * t * t;
  if (t < 2 / d) return n * (t -= 1.5 / d) * t + 0.75;
  if (t < 2.5 / d) return n * (t -= 2.25 / d) * t + 0.9375;
  return n * (t -= 2.625 / d) * t + 0.984375;
};
var IN = {
  Quad: (t) => t * t,
  Cubic: (t) => t * t * t,
  Quart: (t) => t ** 4,
  Quint: (t) => t ** 5,
  Sine: (t) => 1 - Math.cos(t * Math.PI / 2),
  Expo: (t) => t === 0 ? 0 : 2 ** (10 * t - 10),
  Circ: (t) => 1 - Math.sqrt(1 - t * t),
  Back: (t) => C3 * t * t * t - C1 * t * t,
  Elastic: (t) => t === 0 || t === 1 ? t : -(2 ** (10 * t - 10)) * Math.sin((t * 10 - 10.75) * C4),
  Bounce: (t) => 1 - outBounce(1 - t)
};
var OUT = {
  Quad: (t) => 1 - (1 - t) * (1 - t),
  Cubic: (t) => 1 - (1 - t) ** 3,
  Quart: (t) => 1 - (1 - t) ** 4,
  Quint: (t) => 1 - (1 - t) ** 5,
  Sine: (t) => Math.sin(t * Math.PI / 2),
  Expo: (t) => t === 1 ? 1 : 1 - 2 ** (-10 * t),
  Circ: (t) => Math.sqrt(1 - (t - 1) * (t - 1)),
  Back: (t) => 1 + C3 * (t - 1) ** 3 + C1 * (t - 1) * (t - 1),
  Elastic: (t) => t === 0 || t === 1 ? t : 2 ** (-10 * t) * Math.sin((t * 10 - 0.75) * C4) + 1,
  Bounce: outBounce
};
var INOUT = {
  Quad: (t) => t < 0.5 ? 2 * t * t : 1 - (-2 * t + 2) ** 2 / 2,
  Cubic: (t) => t < 0.5 ? 4 * t * t * t : 1 - (-2 * t + 2) ** 3 / 2,
  Quart: (t) => t < 0.5 ? 8 * t ** 4 : 1 - (-2 * t + 2) ** 4 / 2,
  Quint: (t) => t < 0.5 ? 16 * t ** 5 : 1 - (-2 * t + 2) ** 5 / 2,
  Sine: (t) => -(Math.cos(Math.PI * t) - 1) / 2,
  Expo: (t) => t === 0 ? 0 : t === 1 ? 1 : t < 0.5 ? 2 ** (20 * t - 10) / 2 : (2 - 2 ** (-20 * t + 10)) / 2,
  Circ: (t) => t < 0.5 ? (1 - Math.sqrt(1 - (2 * t) ** 2)) / 2 : (Math.sqrt(1 - (-2 * t + 2) ** 2) + 1) / 2,
  Back: (t) => t < 0.5 ? (2 * t) ** 2 * ((C2 + 1) * 2 * t - C2) / 2 : ((2 * t - 2) ** 2 * ((C2 + 1) * (t * 2 - 2) + C2) + 2) / 2,
  Elastic: (t) => t === 0 || t === 1 ? t : t < 0.5 ? -(2 ** (20 * t - 10) * Math.sin((20 * t - 11.125) * C5)) / 2 : 2 ** (-20 * t + 10) * Math.sin((20 * t - 11.125) * C5) / 2 + 1,
  Bounce: (t) => t < 0.5 ? (1 - outBounce(1 - 2 * t)) / 2 : (1 + outBounce(2 * t - 1)) / 2
};
var EASINGS = { linear: (t) => t, smooth: (t) => t * t * (3 - 2 * t) };
for (const family of Object.keys(IN)) {
  EASINGS["in" + family] = IN[family];
  EASINGS["out" + family] = OUT[family];
  EASINGS["inOut" + family] = INOUT[family];
}
var DEFAULT_EASE = "outCubic";
function easeFn(name) {
  if (!name) return EASINGS[DEFAULT_EASE];
  if (Object.prototype.hasOwnProperty.call(EASINGS, name)) return EASINGS[name];
  const steps2 = /^steps\((\d+)\)$/.exec(name);
  if (steps2) {
    const n = Number(steps2[1]);
    if (n < 1 || n > 100) throw new CairnError("UNKNOWN_EASING", `steps(n) needs n from 1 to 100: ${name}`);
    return (t) => Math.min(1, Math.floor(t * n) / n);
  }
  const bez = /^cubic\(([-\d.]+),([-\d.]+),([-\d.]+),([-\d.]+)\)$/.exec(name);
  if (bez) {
    const [x1, y1, x2, y2] = bez.slice(1).map(Number);
    if (![x1, y1, x2, y2].every(Number.isFinite)) throw new CairnError("UNKNOWN_EASING", `cubic() needs four numbers: ${name}`);
    if (x1 < 0 || x1 > 1 || x2 < 0 || x2 > 1) throw new CairnError("UNKNOWN_EASING", `cubic() x values must be 0..1: ${name}`);
    return cubicBezier(x1, y1, x2, y2);
  }
  throw new CairnError("UNKNOWN_EASING", `unknown easing: ${name}`);
}
function cubicBezier(x1, y1, x2, y2) {
  const bx = (s) => 3 * (1 - s) * (1 - s) * s * x1 + 3 * (1 - s) * s * s * x2 + s * s * s;
  const by = (s) => 3 * (1 - s) * (1 - s) * s * y1 + 3 * (1 - s) * s * s * y2 + s * s * s;
  return (t) => {
    if (t <= 0) return 0;
    if (t >= 1) return 1;
    let lo = 0;
    let hi = 1;
    for (let i = 0; i < 40; i++) {
      const mid = (lo + hi) / 2;
      if (bx(mid) < t) lo = mid;
      else hi = mid;
    }
    return by((lo + hi) / 2);
  };
}

// src/report.ts
var sent = /* @__PURE__ */ new Set();
function reportDegraded(kind, name, reason) {
  const key = `${kind} ${name} ${reason}`;
  if (sent.has(key)) return;
  sent.add(key);
  try {
    abi.gmcp.supportReport("", [{ kind, name, reason }]);
  } catch {
  }
}
var noted = /* @__PURE__ */ new Set();
function note(code, subject) {
  const name = `${code} ${subject}`;
  if (noted.has(name)) return;
  noted.add(name);
  abi.log("warn", `cairn.layout: ${name}`);
  reportDegraded("feature", name, "not_implemented");
}

// src/anim.ts
var EFFECTS = ["sweep", "pulse", "blink", "scan", "shimmer", "flicker"];
var ANIMATABLE = ["x", "y", "w", "h", "opacity", "scale", "scaleX", "scaleY", "rotation", "fill", "stroke", "glow"];
var AnimHandle = class {
  /**
   * @param kind The kind of animation.
   */
  constructor(kind) {
    /** True once the animation has finished or been stopped. */
    __publicField(this, "done", false);
    /** The kind of animation: `"tween"`, `"effect"`, `"sequence"` or `"parallel"`. */
    __publicField(this, "kind");
    /** @internal */
    __publicField(this, "_hostId", null);
    /** @internal What stops what is not a host animation. */
    __publicField(this, "_stopper", null);
    /** @internal The host call, held until the handle begins (see `_launch`). */
    __publicField(this, "_start", null);
    /** @internal True while a sequence has not yet reached this handle. */
    __publicField(this, "_held", false);
    /** @internal Jumps a handle that has not begun to its end state. */
    __publicField(this, "_jump", null);
    /** @internal A stopped sequence starts nothing more. */
    __publicField(this, "_halted", false);
    /** @internal A pause requested before the handle began. */
    __publicField(this, "_pausedEarly", false);
    __publicField(this, "_listeners", []);
    this.kind = kind;
  }
  /**
   * Calls `fn` once the animation finishes or stops. If it already has, `fn` is called now.
   *
   * @param fn The listener.
   * @returns This handle, for chaining.
   */
  onDone(fn2) {
    if (this.done) fn2(this);
    else this._listeners.push(fn2);
    return this;
  }
  /**
   * Stops the animation. With `finish`, it jumps to its end state first.
   *
   * @param opts `finish: true` to jump to the end state.
   */
  stop(opts = {}) {
    if (this.done) return;
    if (this._hostId === null && this._start !== null && opts.finish && this._jump) this._jump();
    if (this._stopper && this._start === null) this._stopper(opts);
    if (this._hostId !== null && abi.anim.available) abi.anim.stop(this._hostId, opts);
    this._start = null;
    this._finish();
  }
  /**
   * Pauses a running animation. A host that cannot pause degrades to a no-op.
   */
  pause() {
    if (this.done) return;
    if (this._hostId !== null) {
      if (abi.anim.available) abi.anim.pause(this._hostId);
    } else if (this._start !== null) {
      this._pausedEarly = true;
    }
  }
  /**
   * Resumes a paused animation.
   */
  resume() {
    if (this.done) return;
    if (this._hostId !== null) {
      if (abi.anim.available) abi.anim.resume(this._hostId);
    } else {
      this._pausedEarly = false;
    }
  }
  /**
   * Starts the host call, unless it has started already.
   * @internal
   */
  _begin() {
    const start = this._start;
    if (start === null || this.done) return;
    this._start = null;
    start();
    if (this._pausedEarly && this._hostId !== null && abi.anim.available) abi.anim.pause(this._hostId);
  }
  /**
   * Starts a new handle at the end of the current turn, unless a sequence made in this turn holds
   * it. A sequence holds every handle after its first.
   * @internal
   */
  _launch() {
    queueMicrotask(() => {
      if (!this._held) this._begin();
    });
  }
  /** @internal */
  _finish() {
    if (this.done) return;
    this.done = true;
    const ls = this._listeners;
    this._listeners = [];
    for (const fn2 of ls) fn2(this);
  }
};
function reducedMotion() {
  const info = abi.wm.info();
  return !!info && info.reducedMotion === true;
}
function degradedAnimation() {
  reportDegraded("feature", "animation", "not_implemented");
}
function refused(target2, what) {
  note("EFFECT_DROPPED", `${target2._as || target2.widget || "node"}.${what}`);
}
function hostId(id, h) {
  if (id === void 0 || id === null) {
    h._finish();
    return null;
  }
  abi.anim.done(id, () => h._finish());
  return id;
}
function doneNow(kind) {
  const h = new AnimHandle(kind);
  h._finish();
  return h;
}
function checkMs(ms, what) {
  if (!(ms >= 0 && ms <= 5e3)) throw new CairnError("LIMIT_EXCEEDED", `${what} ms must be 0 to 5000: ${ms}`);
}
function checkTween(to, opts, anySlot = false) {
  for (const k of anySlot ? [] : Object.keys(to || {})) {
    if (!ANIMATABLE.includes(k)) throw new CairnError("UNSUPPORTED_PROPERTY", `${k} is not an animatable property (section 3.2.17)`);
  }
  const ms = opts.ms ?? 200;
  checkMs(ms, "tween");
  const ease2 = opts.ease ?? DEFAULT_EASE;
  easeFn(ease2);
  return { ms, ease: ease2 };
}
function tween(target2, to, opts = {}) {
  const part = target2._artTween ? target2 : null;
  const { ms, ease: ease2 } = checkTween(to, opts, !!part);
  if (part) {
    if (reducedMotion()) {
      target2._tweenFallback(to);
      return doneNow("tween");
    }
    const h2 = new AnimHandle("tween");
    h2._start = () => part._artTween(to, { ms, ease: ease2, delay: opts.delay, loop: opts.loop, yoyo: opts.yoyo }, h2);
    h2._jump = () => target2._tweenFallback(to);
    if (opts.onDone) h2.onDone(opts.onDone);
    h2._launch();
    return h2;
  }
  if (!abi.anim.available) {
    degradedAnimation();
    target2._tweenFallback(to);
    return doneNow("tween");
  }
  if (reducedMotion()) {
    target2._tweenFallback(to);
    return doneNow("tween");
  }
  const h = new AnimHandle("tween");
  h._start = () => {
    let id;
    try {
      id = abi.anim.tween(target2.id, to, { ms, ease: ease2, delay: opts.delay ?? 0, loop: opts.loop ?? 0, yoyo: !!opts.yoyo });
    } catch {
      refused(target2, "tween");
      target2._tweenFallback(to);
      h._finish();
      return;
    }
    h._hostId = hostId(id, h);
  };
  h._jump = () => target2._tweenFallback(to);
  if (opts.onDone) h.onDone(opts.onDone);
  h._launch();
  return h;
}
function effect(target2, name, opts = {}) {
  if (!EFFECTS.includes(name)) throw new CairnError("UNKNOWN_EFFECT", `unknown effect: ${name}`);
  checkMs(opts.ms ?? 0, "effect");
  const part = target2._artEffect ? target2 : null;
  if (part) {
    if (reducedMotion()) return doneNow("effect");
    const h2 = new AnimHandle("effect");
    h2._start = () => part._artEffect(name, opts, h2);
    if (opts.onDone) h2.onDone(opts.onDone);
    h2._launch();
    return h2;
  }
  if (!abi.anim.available) {
    degradedAnimation();
    return doneNow("effect");
  }
  if (reducedMotion()) return doneNow("effect");
  const h = new AnimHandle("effect");
  h._start = () => {
    let id;
    try {
      id = abi.anim.effect(target2.id, name, { period: opts.period ?? 1e3, ms: opts.ms ?? 0 });
    } catch {
      refused(target2, name);
      h._finish();
      return;
    }
    h._hostId = hostId(id, h);
  };
  if (opts.onDone) h.onDone(opts.onDone);
  h._launch();
  return h;
}
function sequence(...steps2) {
  const out = new AnimHandle("sequence");
  for (const h of steps2.slice(1)) if (typeof h !== "function") h._held = true;
  let current;
  out._stopper = (opts) => {
    const running = current;
    current = void 0;
    out._halted = true;
    running?.stop(opts);
  };
  const step = (i) => {
    if (out.done || out._halted) return;
    if (i >= steps2.length) return out._finish();
    const s = steps2[i];
    const h = typeof s === "function" ? s() : s;
    if (!h) return step(i + 1);
    current = h;
    h._held = false;
    h._begin();
    h.onDone(() => step(i + 1));
  };
  step(0);
  return out;
}
function parallel(...steps2) {
  const handles2 = steps2.map((s) => typeof s === "function" ? s() : s).filter(Boolean);
  const out = new AnimHandle("parallel");
  out._stopper = (opts) => handles2.forEach((h) => h.stop(opts));
  let left = handles2.length;
  if (left === 0) out._finish();
  for (const h of handles2) h.onDone(() => {
    if (--left === 0) out._finish();
  });
  return out;
}
function play(art2, id, opts = {}) {
  const h = new AnimHandle("animation");
  if (opts.onDone) h.onDone(opts.onDone);
  h._start = () => art2._run(id, h);
  h._launch();
  return h;
}
function ease(name, t) {
  return easeFn(name)(t);
}
function stop(handle, opts = {}) {
  handle.stop(opts);
}
function pause(handle) {
  handle.pause();
}
function resume(handle) {
  handle.resume();
}
var anim = { tween, effect, play, sequence, parallel, ease, stop, pause, resume, EFFECTS };

// src/core.ts
var pending = /* @__PURE__ */ new Map();
var scheduled = false;
function queue(tree, ...ps) {
  let l = pending.get(tree);
  if (!l) {
    l = [];
    pending.set(tree, l);
  }
  l.push(...ps);
  if (!scheduled) {
    scheduled = true;
    queueMicrotask(flush);
  }
}
var batchDepth = 0;
function batch(fn2) {
  batchDepth++;
  try {
    fn2();
  } finally {
    batchDepth--;
    if (batchDepth === 0) flush();
  }
}
function flush() {
  scheduled = false;
  if (pending.size === 0) return;
  const all = [...pending];
  pending.clear();
  for (const [tree, ps] of all) {
    try {
      abi.wm.patch(tree, ps);
    } catch (e) {
      abi.log("error", "cairn: " + String(e));
    }
  }
}
var uiToApi = { click: "click", pick: "pick", select: "select", change: "change", submit: "submit", toggle: "toggle", resize: "resize", key: "key", link: "link" };
var dispatcherId = null;
function dispatcher() {
  if (dispatcherId === null) dispatcherId = abi.callback(onUIEvent);
  return dispatcherId;
}
var catalogue = null;
function eventsOf(widget2) {
  if (catalogue === null) catalogue = abi.catalogue();
  return catalogue[widget2] || [];
}
var byNode = /* @__PURE__ */ new Map();
var registry = /* @__PURE__ */ new Map();
function onUIEvent(e) {
  const el = byNode.get(e.tree + "|" + e.node) || null;
  const evt = {
    type: uiToApi[e.name] || e.name,
    target: el,
    value: e.value,
    stopPropagation() {
    }
  };
  if (evt.type === "pick") evt.contact = e.value;
  if (evt.type === "select") evt.item = e.value;
  dispatchEvent(el, evt);
}
function dispatchEvent(start, evt) {
  let stopped = false;
  evt.stopPropagation = () => {
    stopped = true;
  };
  let cur = start;
  while (cur && !stopped) {
    cur._emit(evt);
    cur = cur.parent;
  }
  if (!stopped) hooks.wm._emit(evt);
}
var hooks = { label: null, wm: null };

// src/data.ts
var Computed = class {
  constructor(expr, vars = {}) {
    __publicField(this, "expr", expr);
    __publicField(this, "vars", vars);
  }
};
function computed(expr, vars) {
  return new Computed(expr, vars || {});
}
var Verb = class {
  constructor(template, args = {}) {
    __publicField(this, "template", template);
    __publicField(this, "args", args);
  }
};
function verb(template, args) {
  return new Verb(template, args || {});
}
var data = {
  set(path, v) {
    flush();
    abi.wm.data.set(path, v);
  },
  get(path) {
    return abi.wm.data.get(path);
  }
};

// src/fit.ts
function spec(text2) {
  const out = /* @__PURE__ */ new Map();
  for (const word of text2.split(" ").filter(Boolean)) {
    const i = word.indexOf(":");
    let kind = word.slice(i + 1);
    const required = kind.endsWith("*");
    if (required) kind = kind.slice(0, -1);
    out.set(word.slice(0, i), kind.startsWith("=") ? { kind: "s", required, values: kind.slice(1).split("|") } : { kind, required });
  }
  return out;
}
var COMMON = spec("id:s label:s tone:=ok|warn|alert|accent|dim tip:s show_if:s style:o a11y:o live:=off|polite|assertive vars:o scope:o variants:o role:s enabled:b anim:o drawn:o menu:l");
var LIST = "rows:a* columns:l selectable:b sort:a";
var WIDGETS = new Map(Object.entries({
  stack: "",
  grid: "",
  row: "",
  col: "",
  textport: "",
  tabs: "selected:a",
  split: "dir:=row|col ratio:n resizable:b",
  frame: "elbows:l top:l bottom:l nav:l log:b expanded:b current:s",
  label: "text:a runs:l image:a align:=left|center|right hover:o click:b",
  button: "text:a* enabled:b hold_ms:n key:s state:=up|down",
  gauge: "value:a* max:n text:s orientation:=horizontal|vertical|goofy|batty gradient:a fill:a min:n frac:n dir:=ltr|rtl|btt|ttb front:o back:o",
  graph: "value:a* samples:n min:n max:n",
  console: "lines:l wrap:b max:n font:s cmdline:b stamps:b times:l",
  log: "rows:l kinds:a max:n",
  list: LIST,
  table: LIST,
  tree: "nodes:l expanded:a",
  input: "value:a placeholder:s secret:b",
  select: "options:l value:a",
  toggle: "text:a* value:a* look:=switch|check",
  image: "src:a alt:s* fit:s animate:b",
  canvas: "ops:l alt:s viewBox:l layers:l hits:l boxes:a fonts:l cells:l",
  editor: "value:s lang:s grammar:o completions:l diagnostics:l readonly:b wrap:b tabsize:n",
  menubar: "menus:l",
  statusbar: "segments:l",
  elbow: "corner:=tl|tr|bl|br color:s text:a thickness:n",
  band: "segments:l text:a color:s edge:=top|bottom",
  radar: "contacts:a rings:n kind:=dish|square range:n heading:n",
  scene: "layers:l entities:a alt:s size:o",
  map: "rooms:a links:a here:a zoom:n"
}).map(([name, text2]) => [name, spec(text2)]));
var strict = () => Boolean(abi.strictProps);
function noteOf(code, el, what) {
  note(code, `${el._as || el.widget}.${what}`);
}
var propOf = (widget2, prop) => WIDGETS.get(widget2).get(prop) || COMMON.get(prop);
function equivalent(el, prop) {
  const w = WIDGETS.get(el.widget);
  const free = (to) => el._props[to] === void 0 && el._bind[to] === void 0;
  if (prop === "value" && w.has("text") && !w.has("value") && free("text")) return "text";
  if (prop === "title" && free("label")) return "label";
  if ((prop === "items" || prop === "contacts") && w.has("rows")) return "rows";
  if ((prop === "items" || prop === "rows") && w.has("nodes")) return "nodes";
  return void 0;
}
function coerce(p, v) {
  const t = typeof v;
  switch (p.kind) {
    case "a":
      return v;
    case "n":
      if (t === "number") return Number.isFinite(v) ? v : void 0;
      return t === "string" && /^-?\d+(\.\d+)?$/.test(v) ? Number(v) : void 0;
    case "b":
      if (t === "boolean") return v;
      return v === "true" ? true : v === "false" ? false : void 0;
    case "s":
      if (t === "number" || t === "boolean") v = String(v);
      else if (t !== "string") return void 0;
      return p.values && !p.values.includes(v) ? void 0 : v;
  }
  if (t !== "object" || v === null) return void 0;
  return p.kind === "l" && !Array.isArray(v) ? void 0 : v;
}
function fitProp(el, prop, value) {
  if (!WIDGETS.has(el.widget)) return [prop, value];
  const p = propOf(el.widget, prop);
  if (!p) {
    if (value === void 0 || value === null) return void 0;
    if ((prop === "color" || prop === "fill") && typeof value !== "object") {
      el._tint = { ...el._tint, [prop]: value };
      return ["style", { ...el._props.style || {}, [prop]: value }];
    }
    const to = equivalent(el, prop);
    if (to) return fitProp(el, to, value);
    if (prop === "follow" && (value === true || value === "true") && (el.widget === "console" || el.widget === "log")) return void 0;
    noteOf("PROP_DROPPED", el, prop);
    return void 0;
  }
  if (value === void 0 || value === null) return [prop, value];
  let v = coerce(p, value);
  if (v === void 0) {
    noteOf("VALUE_DROPPED", el, prop);
    return void 0;
  }
  if (prop === "style" && el._tint) v = { ...el._tint, ...v };
  return [prop, v];
}
function fitBind(el, prop) {
  if (!WIDGETS.has(el.widget) || propOf(el.widget, prop)) return prop;
  const to = equivalent(el, prop);
  if (to) return to;
  noteOf("BIND_DROPPED", el, prop);
  return void 0;
}
function fitHint(el, key, value) {
  let v = value;
  if (key === "order") v = Number.isFinite(Number(value)) ? Math.floor(Number(value)) : void 0;
  else if (key === "collapse") v = coerce({ kind: "b", required: false }, value);
  else if (typeof value !== "string") v = void 0;
  if (v === void 0) noteOf("VALUE_DROPPED", el, key);
  return v;
}
var ALWAYS = ["change", "show", "hide", "menu"];
function fitNode(el, n, events2) {
  const w = WIDGETS.get(el.widget);
  if (!w) return n;
  for (const [prop, p] of w) {
    if (!p.required || n.props[prop] !== void 0 || n.bind?.[prop]) continue;
    if (prop === "text") n.props[prop] = n.props.label ?? "";
    else if (prop === "value") n.props[prop] = 0;
    else if (prop === "alt") n.props[prop] = "image";
    else n.props[prop] = [];
    noteOf("REQUIRED_FILLED", el, prop);
  }
  for (const ev of Object.keys(n.on).sort()) {
    if (events2.includes(ev) || ALWAYS.includes(ev)) continue;
    delete n.on[ev];
    noteOf("EVENT_DROPPED", el, ev);
  }
  return n;
}

// src/element.ts
var LIFECYCLE_EVENTS = ["change", "show", "hide"];
var STATES = ["hover", "down", "focus", "selected"];
function len(v) {
  if (v === void 0 || v === null) return void 0;
  return typeof v === "number" ? `${v}c` : String(v);
}
var seq = 0;
function nextSeq() {
  return ++seq;
}
var Element = class {
  constructor(kind, widget2, props = {}, map = {}) {
    /**
     * The node's identifier. Unique within its tree.
     */
    __publicField(this, "id");
    /**
     * The element kind the host draws, such as `label` or `gauge`.
     */
    __publicField(this, "kind");
    /**
     * The catalogue widget the kind renders as.
     */
    __publicField(this, "widget");
    /**
     * The container this node is in, or null at the top.
     */
    __publicField(this, "parent", null);
    __publicField(this, "_tree", null);
    __publicField(this, "_props", {});
    __publicField(this, "_layout", {});
    __publicField(this, "_bind", {});
    __publicField(this, "_scope", {});
    __publicField(this, "_on", {});
    __publicField(this, "_handlers", /* @__PURE__ */ new Map());
    __publicField(this, "_map");
    /** @internal The layout's name for the widget, for reports. */
    __publicField(this, "_as");
    /** @internal Colours kept in the style, for a widget without a prop for them. */
    __publicField(this, "_tint");
    /** @internal The overrides for each state, by name (see `state`). */
    __publicField(this, "_states", {});
    __publicField(this, "_hovered", false);
    __publicField(this, "_saved", {});
    __publicField(this, "_hoverWired", false);
    this.kind = kind;
    this.widget = widget2;
    this._map = map;
    this.id = props.id !== void 0 ? String(props.id) : `_${kind}${++seq}`;
    registry.set(this.id, this);
    for (const k of strict() ? Object.keys(props).sort() : Object.keys(props)) {
      if (k !== "id") this._apply(k, props[k]);
    }
  }
  // --- property plumbing ---
  /** Maps an API property to node changes; returns patches when mounted. */
  _apply(k, v) {
    const ps = [];
    const id = this.id;
    const setProp = (prop, value) => {
      if (value instanceof Computed) return bindProp(prop, value);
      if (strict()) {
        const f = fitProp(this, prop, value);
        if (!f) return;
        [prop, value] = f;
      }
      if (value === void 0) delete this._props[prop];
      else this._props[prop] = value;
      ps.push({ op: "set_prop", node: id, prop, value: value === void 0 ? null : value });
    };
    const bindProp = (prop, src) => {
      if (strict()) {
        const to = fitBind(this, prop);
        if (to === void 0) return;
        prop = to;
      }
      let path;
      if (src instanceof Computed) {
        path = "=" + src.expr;
        if (Object.keys(src.vars).length) {
          Object.assign(this._scope, src.vars);
          this._props.scope = { ...this._scope };
          ps.push({ op: "set_prop", node: id, prop: "scope", value: this._props.scope });
        }
      } else {
        path = src;
      }
      this._bind[prop] = path;
      ps.push({ op: "bind", node: id, prop, value: path });
    };
    const setLayout = () => ps.push({ op: "set_layout", node: id, layout: { ...this._layout } });
    if (strict() && (k === "variants" || k === "layout") && v !== void 0 && v !== null && typeof v !== "object") {
      noteOf("VALUE_DROPPED", this, k);
      return ps;
    }
    switch (k) {
      case "visible":
        this._layout.hidden = !v;
        setLayout();
        break;
      case "layout":
        for (const lk of Object.keys(v || {})) {
          if (lk === "dir" || lk === "x" || lk === "y" || lk === "w" || lk === "h") {
            this._layout[lk] = len(v[lk]);
            setLayout();
          } else this._apply(lk, v[lk]).forEach((p) => ps.push(p));
        }
        break;
      case "size":
        if (v?.w !== void 0) this._layout.w = len(v.w);
        if (v?.h !== void 0) this._layout.h = len(v.h);
        setLayout();
        break;
      // A number is the widget's own prop (a gauge's range); a table is the layout bounds.
      case "min":
        if (typeof v !== "object" || v === null) {
          setProp(this._map[k] || k, v);
          break;
        }
        if (v?.w !== void 0) this._layout.min_w = len(v.w);
        if (v?.h !== void 0) this._layout.min_h = len(v.h);
        setLayout();
        break;
      case "max":
        if (typeof v !== "object" || v === null) {
          setProp(this._map[k] || k, v);
          break;
        }
        if (v?.w !== void 0) this._layout.max_w = len(v.w);
        if (v?.h !== void 0) this._layout.max_h = len(v.h);
        setLayout();
        break;
      case "grow":
        this._layout.weight = Number(v);
        setLayout();
        break;
      case "gap":
      case "pad":
        this._layout[k] = len(v);
        setLayout();
        break;
      case "anchor":
        this._layout.anchor = String(v);
        setLayout();
        break;
      case "overflow":
      case "collapse":
      case "order":
        if (strict()) v = fitHint(this, k, v);
        if (strict() && v === void 0) break;
        this._layout[k] = v;
        setLayout();
        break;
      case "tooltip":
        setProp("tip", v);
        break;
      case "style": {
        const style = {};
        for (const sk of Object.keys(v || {})) {
          const sv = v[sk];
          if (sv instanceof Computed || typeof sv === "string" && /^(gmcp|data|var):/.test(sv)) {
            bindProp(sk === "fill" || sk === "color" ? sk : "style_" + sk, sv);
          } else {
            style[sk] = sv;
          }
        }
        setProp("style", style);
        break;
      }
      case "variants": {
        const out = {};
        for (const vk of Object.keys(v || {})) {
          const o = {};
          for (const pk of Object.keys(v[vk] || {})) o[this._map[pk] || pk] = v[vk][pk];
          out[vk] = o;
        }
        setProp("variants", out);
        break;
      }
      case "verb":
        if (v instanceof Verb) this._setVerb(v);
        else setProp("verb", v);
        break;
      default:
        setProp(this._map[k] || k, v);
    }
    return ps;
  }
  _setVerb(v) {
    const ev = this.widget === "list" || this.widget === "tree" || this.widget === "table" ? "select" : "click";
    const args = {};
    for (const k of Object.keys(v.args)) args[k] = v.args[k];
    this._on[ev] = { command: v.template, args };
    if (this._tree) this._replace();
  }
  /** Replaces this node (after a change to its actions). */
  _replace() {
    if (this._tree) queue(this._tree, { op: "replace", node: this.id, sub: this._node() });
  }
  _get(k) {
    if (k === "visible") return !this._layout.hidden;
    if (k === "tooltip") return this._props.tip;
    return this._props[this._map[k] || k];
  }
  _set(k, v) {
    const ps = this._apply(k, v);
    if (this._tree && ps.length) queue(this._tree, ...ps);
  }
  /** Sets several properties in one patch. (Typed `any` so a slider, joystick and lights can set a value.) */
  set(props, ..._more) {
    for (const k of Object.keys(props)) this._set(k, props[k]);
    return this;
  }
  /** Binds a property to live data ("gmcp:Char.Vitals.hp", "data:ops.target", "var:x")
   * or a computed value; it is evaluated natively whenever the data changes. */
  bind(prop, source) {
    let uiProp = prop === "items" ? this._map.items || "rows" : this._map[prop] || prop;
    if (strict()) {
      const to = fitBind(this, uiProp);
      if (to === void 0) return this;
      uiProp = to;
    }
    let path;
    const ps = [];
    if (source instanceof Computed) {
      path = "=" + source.expr;
      if (Object.keys(source.vars).length) {
        Object.assign(this._scope, source.vars);
        this._props.scope = { ...this._scope };
        ps.push({ op: "set_prop", node: this.id, prop: "scope", value: this._props.scope });
      }
    } else {
      path = source;
    }
    this._bind[uiProp] = path;
    ps.push({ op: "bind", node: this.id, prop: uiProp, value: path });
    if (this._tree) queue(this._tree, ...ps);
    return this;
  }
  /**
   * Removes a binding from a property.
   * @param prop The property name.
   * @returns This node.
   */
  unbind(prop) {
    const uiProp = this._map[prop] || prop;
    delete this._bind[uiProp];
    if (this._tree) queue(this._tree, { op: "bind", node: this.id, prop: uiProp, value: "" });
    return this;
  }
  /** Listens to an event (chainable); events bubble from the element through its containers to the
   * window and the WindowManager. off(ev, fn) removes the listener. */
  on(ev, fn2) {
    let l = this._handlers.get(ev);
    if (!l) {
      l = [];
      this._handlers.set(ev, l);
    }
    l.push(fn2);
    return this;
  }
  /**
   * Removes an event listener.
   * @param ev The event name.
   * @param fn The listener to remove.
   * @returns This node.
   */
  off(ev, fn2) {
    const l = this._handlers.get(ev);
    const i = l ? l.indexOf(fn2) : -1;
    if (i >= 0) l.splice(i, 1);
    return this;
  }
  _emit(e) {
    for (const fn2 of this._handlers.get(e.type) || []) fn2(e);
    if (e.type === "click") for (const fn2 of this._handlers.get("press") || []) fn2(e);
  }
  /**
   * Sets the property overrides for one state of this element (GMCP+ section 3.2.17). On a host that
   * draws states (`abi.el.setState` is present), the host applies them. Otherwise hover is emulated: the
   * overrides are applied on hover and the previous values are restored on leave, through the same
   * setter as `el.<prop>`. `down`, `focus` and `selected` have no effect without host support.
   *
   * @param name One of `hover`, `down`, `focus`, `selected`.
   * @param props The property values the state sets, by name.
   * @returns This node.
   * @throws {CairnError} `UNKNOWN_STATE` for another name.
   *
   * @example
   * btn.state("hover", { style: { fill: "accent" } });
   */
  state(name, props) {
    if (!STATES.includes(name)) throw new CairnError("UNKNOWN_STATE", `unknown state: ${name}`);
    this._states[name] = { ...this._states[name] || {}, ...props };
    if (abi.el.setState !== void 0) {
      if (this._tree) this._sendStates();
    } else if (name === "hover") {
      if (!this._hoverWired) {
        this._hoverWired = true;
        this.on("hover", (e) => {
          if (e.target === this) this._hover(true);
        });
        this.on("leave", (e) => {
          if (e.target === this) this._hover(false);
        });
      }
      if (this._tree) this._replace();
    }
    return this;
  }
  /** Applies the hover overrides, or restores the values they replaced. @internal */
  _hover(on) {
    const over = this._states.hover || {};
    if (on && !this._hovered) {
      this._hovered = true;
      this._saved = {};
      for (const k of Object.keys(over)) this._saved[k] = this._get(k);
      for (const k of Object.keys(over)) this._set(k, over[k]);
    } else if (!on && this._hovered) {
      this._hovered = false;
      for (const k of Object.keys(this._saved)) this._set(k, this._saved[k]);
      this._saved = {};
    }
  }
  /**
   * Sends the element's `states` map (the overrides of each state, by name) to the host, by the
   * element's name. Sent in a microtask, after the patches that create the node are flushed.
   * @internal
   */
  _sendStates() {
    const id = this.id;
    const states = { ...this._states };
    queueMicrotask(() => abi.el.set(id, { states }));
  }
  /** Per-display adaptations: { tui: {...}, reader: {...}, narrow: {...}, gui: {...} }, chosen by the engine. */
  variants(v) {
    this._set("variants", v);
    return this;
  }
  /**
   * Animates properties of this node from their current values to the given ones (GMCP+
   * section 3.2.17). The renderer steps it; no script runs per frame.
   *
   * The legacy form `animate(prop, value, ms, ease)` is kept for one cairn version.
   *
   * @param to The property values to reach, by name.
   * @param opts Timing and easing (see {@link TweenOptions}).
   * @returns The handle.
   * @throws {CairnError} `UNKNOWN_EASING` or `LIMIT_EXCEEDED`.
   *
   * @example
   * el.animate({ opacity: 0 }, { ms: 300, ease: "outCubic" });
   */
  animate(...args) {
    if (typeof args[0] === "string") {
      const [prop, value, ms, ease2] = args;
      return tween(this, { [prop]: value }, { ms: Number(ms ?? 200), ease: ease2 && ease2 !== "ease" ? ease2 : void 0 });
    }
    return tween(this, args[0], args[1] ?? {});
  }
  /**
   * Plays a standard effect on this node (GMCP+ section 3.2.17).
   *
   * @param name One of the six standard effects.
   * @param opts The period, the total time and a done listener.
   * @returns The handle.
   * @throws {CairnError} `UNKNOWN_EFFECT`.
   *
   * @example
   * el.effect("pulse", { period: 1000 });
   */
  effect(name, opts = {}) {
    return effect(this, name, opts);
  }
  /**
   * Sets properties at once. Called by the animation module when the host cannot animate, so
   * the node shows its end state.
   *
   * @param props The property values, by name.
   * @internal
   */
  _tweenFallback(props) {
    for (const k of Object.keys(props)) this._set(this._map[k] || k, props[k]);
  }
  /** Unmounts and frees the element. */
  dispose() {
    if (this.parent) this.parent.remove(this);
    this._unmount();
    registry.delete(this.id);
  }
  _node() {
    const on = {};
    for (const ev of eventsOf(this.widget)) on[ev] = { callback: dispatcher() };
    for (const ev of LIFECYCLE_EVENTS) on[ev] = { callback: dispatcher() };
    for (const ev of Object.keys(this._on)) on[ev] = { ...on[ev] || {}, ...this._on[ev] };
    if (abi.el.setState === void 0 && this._states.hover) {
      on.hover = { callback: dispatcher() };
      on.leave = { callback: dispatcher() };
    }
    const n = { id: this.id, widget: this.widget, props: { ...this._props }, on };
    if (Object.keys(this._bind).length) n.bind = { ...this._bind };
    if (Object.keys(this._layout).length) n.layout = { ...this._layout };
    return strict() ? fitNode(this, n, eventsOf(this.widget)) : n;
  }
  _mount(tree) {
    this._tree = tree;
    byNode.set(tree + "|" + this.id, this);
    if (abi.el.setState !== void 0 && Object.keys(this._states).length) this._sendStates();
  }
  _unmount() {
    if (this._tree) byNode.delete(this._tree + "|" + this.id);
    this._tree = null;
  }
};
function accessors(cls, names2) {
  for (const n of names2) {
    Object.defineProperty(cls.prototype, n, {
      get() {
        return this._get(n);
      },
      set(v) {
        this._set(n, v);
      },
      configurable: true
    });
  }
}
accessors(Element, ["visible", "enabled", "label", "role", "tooltip", "style"]);
function toElement(c) {
  if (!c) return null;
  if (typeof c === "string") return hooks.label({ text: c });
  return c;
}
var Container = class _Container extends Element {
  constructor() {
    super(...arguments);
    /**
     * The child nodes, in order.
     */
    __publicField(this, "children", []);
  }
  /**
   * Adds children at the end.
   * @param cs The children.
   * @returns This container.
   */
  add(...cs) {
    for (const c of cs) this.insert(-1, c);
    return this;
  }
  /**
   * Inserts a child at a position.
   * @param index The position; -1 for the end.
   * @param c The child.
   * @returns This container.
   */
  insert(i, c) {
    const el = toElement(c);
    if (!el) return this;
    el.parent = this;
    if (i < 0 || i >= this.children.length) this.children.push(el);
    else this.children.splice(i, 0, el);
    if (this._tree) {
      queue(this._tree, { op: "insert", node: this.id, sub: el._node(), index: i });
      el._mount(this._tree);
    }
    return this;
  }
  /**
   * Removes a child.
   * @param c The child.
   * @returns This container.
   */
  remove(c) {
    const i = this.children.indexOf(c);
    if (i < 0) return this;
    this.children.splice(i, 1);
    c.parent = null;
    if (this._tree) queue(this._tree, { op: "remove", node: c.id });
    c._unmount();
    return this;
  }
  /**
   * Removes every child.
   * @returns This container.
   */
  clear() {
    for (const c of [...this.children]) this.remove(c);
    return this;
  }
  _node() {
    const n = super._node();
    n.children = this.children.map((c) => c._node());
    return n;
  }
  _mount(tree) {
    super._mount(tree);
    for (const c of this.children) c._mount(tree);
  }
  _unmount() {
    for (const c of this.children) c._unmount();
    super._unmount();
  }
  /** Finds an element of this package by id, below this container. */
  find(id) {
    for (const c of this.children) {
      if (c.id === id) return c;
      if (c instanceof _Container) {
        const f = c.find(id);
        if (f) return f;
      }
    }
    return void 0;
  }
};

// src/window.ts
function specOf(o) {
  const size = (s) => s ? { w: len(s.w), h: len(s.h) } : void 0;
  const spec2 = { ...o, size: size(o.size), min: size(o.min), max: size(o.max) };
  if (o.at) spec2.at = { x: len(o.at.x), y: len(o.at.y) };
  if (o.variants) {
    spec2.variants = {};
    for (const k of Object.keys(o.variants)) spec2.variants[k] = specOf(o.variants[k]);
  }
  return spec2;
}
var Window = class extends Container {
  constructor(opts, existing) {
    const key = existing ? existing.id : opts.id || `w${nextSeq()}`;
    super("window", "stack", { id: `root:${key}` });
    /**
     * The window's id in the window manager.
     */
    __publicField(this, "windowId");
    __publicField(this, "_opts");
    registry.delete(this.id);
    this._layout.dir = "col";
    this._opts = { ...opts };
    this.windowId = existing ? existing.id : opts.id || "";
    if (existing) this._mount(existing.tree);
  }
  _open() {
    flush();
    const r = abi.wm.window(specOf(this._opts), this._node());
    this.windowId = r.id;
    this._mount(r.tree);
    windows.set(this.windowId, this);
    return this;
  }
  _info() {
    return abi.wm.info().windows.find((w) => w.id === this.windowId) || {};
  }
  /**
   * The window's title.
   */
  get title() {
    return this._info().title;
  }
  /**
   * Sets the window's title.
   * @param t The title.
   */
  set title(t) {
    this._opts.title = t;
    abi.wm.op(this.windowId, "title", t);
  }
  /**
   * The window's surface (tile, dock, float, tab, overlay, fullscreen or window).
   */
  get surface() {
    return this._info().surface;
  }
  /**
   * Sets the window's surface.
   * @param s The surface: tile, dock, float, tab, overlay, fullscreen or window.
   */
  set surface(s) {
    this._opts.surface = s;
    abi.wm.op(this.windowId, "surface", s);
  }
  /**
   * The window's stacking order.
   */
  get z() {
    return this._info().z;
  }
  /**
   * Minimises the window.
   * @returns This window.
   */
  minimise() {
    abi.wm.op(this.windowId, "minimise");
  }
  /**
   * Restores a minimised or maximised window.
   * @returns This window.
   */
  restore() {
    abi.wm.op(this.windowId, "restore");
  }
  /**
   * Maximises the window.
   * @returns This window.
   */
  maximise() {
    abi.wm.op(this.windowId, "maximise");
  }
  /**
   * Raises the window above the others.
   * @returns This window.
   */
  raise() {
    abi.wm.op(this.windowId, "raise");
  }
  /**
   * Gives the window the focus on a head.
   * @param head The head, optional.
   * @returns This window.
   */
  focus(head) {
    abi.wm.focus(this.windowId, head || "");
  }
  /**
   * Docks the window to an edge of its screen.
   * @param edge `left`, `right`, `top` or `bottom`.
   * @param size A size `{w, h}` to set as well (see `resize`).
   * @returns This window.
   */
  dockTo(edge, size) {
    Object.assign(this._opts, { surface: "dock", dock: edge });
    abi.wm.op(this.windowId, "dock", edge);
    if (size) this.resize(size);
  }
  /**
   * Floats the window at a position.
   * @param at The position: `{x, y}`, or null to float where it is.
   * @returns This window.
   */
  float(at) {
    this._opts.surface = "float";
    if (at) this._opts.at = at;
    abi.wm.op(this.windowId, "float", at ? { x: len(at.x), y: len(at.y) } : null);
  }
  /**
   * Sets the window's size. A side left out stays. For a docked window the host takes it as a proposal: a depth the
   * player set wins. Where the window is now (surface, dock, tab group) is kept.
   * @param size `{ w: "26%", h: "40%" }`.
   * @returns This window.
   */
  resize(size) {
    const now = this._info();
    const spec2 = now.spec || {};
    const o = this._opts;
    o.surface = spec2.surface ?? now.surface ?? o.surface;
    o.dock = spec2.dock || now.dock || o.dock;
    o.tabGroup = spec2.tabGroup || o.tabGroup;
    const old = o.size ?? {};
    o.size = { w: size.w ?? old.w, h: size.h ?? old.h };
    abi.wm.op(this.windowId, "spec", specOf(this._opts));
    return this;
  }
  /**
   * Puts the window in a tab group with another window.
   * @param other The other window.
   * @returns This window.
   */
  tabWith(other) {
    abi.wm.op(this.windowId, "tab", other.windowId);
  }
  /**
   * Closes the window.
   */
  close() {
    flush();
    abi.wm.op(this.windowId, "close");
  }
  /** Window variants change its surface, dock or size per display. */
  variants(v) {
    this._opts.variants = v;
    abi.wm.op(this.windowId, "spec", specOf(this._opts));
    return this;
  }
  _closed() {
    windows.delete(this.windowId);
    this._unmount();
    this._emit({ type: "close", target: this, value: null, stopPropagation() {
    } });
  }
};
var windows = /* @__PURE__ */ new Map();

// src/screen.ts
var Screen = class {
  constructor(name) {
    __publicField(this, "name", name);
    __publicField(this, "_frame", null);
  }
  /**
   * The screen's frame: themed chrome around its panels, or null.
   */
  get frame() {
    return this._frame;
  }
  /**
   * Sets the screen's frame.
   * @param f The frame, or null to remove it.
   */
  set frame(f) {
    flush();
    if (this._frame) this._frame._unmount();
    this._frame = f;
    const tree = abi.wm.frame(this.name, f ? f._node() : null);
    if (f && tree) {
      f._mount(tree);
      f._set("current", hooks.wm.current.name);
    }
  }
  /** Sets the tiling root: windows in a row or a column (the console may be one of them). */
  tile(dir, ...ws) {
    flush();
    abi.wm.tile(this.name, dir === "row" ? "row" : "column", ws.map((w) => w.windowId));
    return this;
  }
  /**
   * The windows on this screen, in order.
   */
  get windows() {
    return abi.wm.info().windows.filter((w) => w.screen === this.name && windows.has(w.id)).map((w) => windows.get(w.id));
  }
  /**
   * Clears the screen's frame. The windows on the screen are not closed: close each with its
   * `Window.close()`.
   */
  dispose() {
    this.frame = null;
  }
};

// src/theme.ts
var Theme = class _Theme {
  constructor(name) {
    __publicField(this, "name", name);
  }
  _get() {
    return abi.wm.theme.get(this.name);
  }
  /**
   * The theme's colour roles, such as `p` and `bg`.
   */
  get roles() {
    return this._get().roles;
  }
  /**
   * The theme's fonts, by role.
   */
  get fonts() {
    return this._get().fonts;
  }
  /**
   * The theme's named shapes.
   */
  get shapes() {
    return this._get().shapes;
  }
  /**
   * The theme's sound cues, by event.
   */
  get sounds() {
    return this._get().sounds;
  }
  /**
   * The theme's named states, such as `normal` and `red`.
   */
  get states() {
    return this._get().states;
  }
  /** The world's theme state; setting it swaps the palette everywhere at once (red alert). */
  get state() {
    return abi.wm.theme.get().state;
  }
  /**
   * Sets the world's theme state, which swaps the palette everywhere at once.
   *
   * @param s The state name, such as `red`.
   */
  set state(s) {
    flush();
    abi.wm.theme.state(s);
  }
  /** A new theme with parts of this one replaced. */
  extend(over) {
    const name = over.name || this.name + "-" + nextSeq();
    return new _Theme(abi.wm.theme.extend(this.name, name, over));
  }
};
var themes = {
  lcars: new Theme("lcars"),
  plain: new Theme("plain"),
  register(t) {
    return new Theme(abi.wm.theme.register(t));
  }
};

// src/wm.ts
var screens = /* @__PURE__ */ new Map();
var WindowManager = class {
  constructor() {
    __publicField(this, "_handlers", /* @__PURE__ */ new Map());
    __publicField(this, "_subscribed", false);
    __publicField(this, "_console", null);
  }
  /** The game text: always present, never removable. */
  get console() {
    if (!this._console) {
      const c = abi.wm.info().console;
      this._console = new Window({ id: c.id }, c);
      windows.set(c.id, this._console);
    }
    return this._console;
  }
  /**
   * The current theme.
   */
  get theme() {
    return new Theme(abi.wm.theme.get().current);
  }
  /**
   * Makes a theme current.
   * @param t The theme, or its name.
   */
  setTheme(t) {
    flush();
    abi.wm.theme.set(typeof t === "string" ? t : t.name);
  }
  /** Creates or returns a screen; build runs once, when it is created. */
  screen(name, build) {
    let s = screens.get(name);
    if (!s) {
      abi.wm.screen(name);
      s = new Screen(name);
      screens.set(name, s);
      if (build) build(s);
    }
    return s;
  }
  /** Switches the visible screen (for one display, or all). */
  show(s, head) {
    flush();
    const name = typeof s === "string" ? s : s.name;
    abi.wm.show(name, head || "");
    for (const sc of screens.values()) if (sc.frame) sc.frame._set("current", name);
  }
  /**
   * The current screen.
   */
  get current() {
    const name = abi.wm.info().current;
    return screens.get(name) || new Screen(name);
  }
  /** Opens a window on the current screen. */
  window(opts, ...children) {
    const w = new Window(opts);
    w.add(...children);
    return w._open();
  }
  /** Finds an element or window of this package by id. */
  find(id) {
    if (id === "console") return this.console;
    return windows.get(id) || registry.get(id);
  }
  /**
   * The display heads, each with its size.
   */
  get heads() {
    return abi.wm.info().heads || [];
  }
  /** WM events (screen, focus, theme, head) and element events that bubbled up. */
  on(ev, fn2) {
    this._subscribe();
    let l = this._handlers.get(ev);
    if (!l) {
      l = [];
      this._handlers.set(ev, l);
    }
    l.push(fn2);
    return () => {
      const i = l.indexOf(fn2);
      if (i >= 0) l.splice(i, 1);
    };
  }
  _subscribe() {
    if (this._subscribed) return;
    this._subscribed = true;
    abi.wm.on((e) => this._wmEvent(e));
  }
  _wmEvent(e) {
    if (e.kind === "window" && e.detail === "close") {
      const w = windows.get(e.window);
      if (w) w._closed();
    }
    this._emit({ type: e.kind, target: null, value: e, head: e.head, stopPropagation() {
    } });
  }
  _emit(e) {
    for (const fn2 of this._handlers.get(e.type) || []) fn2(e);
  }
  /** Runs fn and sends its changes as one batch now (every handler already is one). */
  batch(fn2) {
    batch(fn2);
  }
};
var wm = new WindowManager();
wm._subscribe();
hooks.wm = wm;

// src/containers.ts
function Stack(props = {}, ...c) {
  const { dir, ...rest } = props;
  const s = new Container("stack", "stack", rest);
  s._apply("layout", {});
  s._layout.dir = dir === "row" ? "row" : "col";
  return s.add(...c);
}
function Grid(props = {}, ...c) {
  const { cols, ...rest } = props;
  const g = new Container("grid", "grid", rest);
  const n = typeof cols === "number" ? cols : String(cols || "").trim().split(/\s+/).filter(Boolean).length || 2;
  g._layout.dir = "grid";
  g._layout.cols = Math.floor(n);
  return g.add(...c);
}
function Split(props, a, b) {
  const s = new Container("split", "split", { ...props, dir: props.dir === "column" ? "col" : props.dir || "row" });
  return s.add(a, b);
}
function Canvas(props = {}, ...c) {
  const canvas = new Container("canvas", "canvas", props);
  canvas.add(...c);
  return canvas;
}
function Tabs(props = {}, ...pages) {
  return new Container("tabs", "tabs", props).add(...pages);
}
function Frame(props = {}, ...c) {
  const f = new Container("frame", "frame", props);
  f.on("select", (e) => {
    if (typeof e.value === "string") wm.show(e.value);
  });
  return f.add(...c);
}

// src/widgets.ts
function frameProps(p) {
  const out = {};
  for (const k of ["id", "layout", "visible"]) if (p[k] !== void 0) out[k] = p[k];
  return out;
}
var ConsoleElement = class extends Element {
  constructor() {
    super(...arguments);
    __publicField(this, "_lines", []);
  }
  /** Appends a line (spans and links are kept by the renderer). */
  append(line2) {
    this._lines.push(String(line2));
    const max = Number(this._props.max || 1e3);
    if (this._lines.length > max) this._lines = this._lines.slice(-max);
    this._set("lines", [...this._lines]);
    return this;
  }
  /**
   * Removes every line.
   * @returns This console.
   */
  clear() {
    this._lines = [];
    this._set("lines", []);
    return this;
  }
};
function Console(p = {}) {
  return new ConsoleElement("console", "console", p, { scrollback: "max" });
}
function Label(p = {}) {
  return new Element("label", "label", p);
}
function Gauge(p = {}) {
  const { vertical, orientation, label, ...rest } = p;
  if (label !== void 0 && rest.text === void 0) rest.text = label;
  const orient = orientation ?? (vertical ? "vertical" : void 0);
  if (orient !== void 0 && orient !== "horizontal" && orient !== "vertical") {
    throw new CairnError("UNKNOWN_ORIENTATION", `a gauge's orientation is horizontal or vertical: ${String(orient)}`);
  }
  return new Element("gauge", "gauge", { value: 0, ...rest, ...label !== void 0 ? { label } : {}, ...orient !== void 0 ? { orientation: orient } : {} });
}
function Button(p = {}) {
  const { role, ...rest } = p;
  const b = new Element("button", "button", rest);
  if (role) b._apply("style", { ...rest.style || {}, fill: role });
  return b;
}
function Input(p = {}) {
  return new Element("input", "input", p);
}
function Select(p = {}) {
  return new Element("select", "select", p);
}
function Checkbox(p = {}) {
  const { role, ...rest } = p;
  const c = new Element("checkbox", "toggle", { text: "", value: false, look: "check", ...rest });
  if (role) c._apply("style", { ...rest.style || {}, fill: role });
  return c;
}
function rows(items, item) {
  if (!Array.isArray(items)) return items;
  return items.map((it) => typeof item === "function" ? { text: String(item(it)), value: it } : it);
}
function List(p = {}) {
  const { items, item, verbFor, title, ...rest } = p;
  const l = new Element("list", "list", { rows: rows(items || [], item), ...rest }, { items: "rows" });
  if (typeof item === "string") l._apply("columns", [item]);
  if (title) l._apply("label", title);
  if (typeof verbFor === "function") throw new Error("List verbFor is a template like 'look {id}': it runs natively, not as JavaScript");
  if (verbFor) l._setVerb(new Verb(String(verbFor)));
  return l;
}
function Tree(p = {}) {
  const { items, item, ...rest } = p;
  return new Element("tree", "tree", { nodes: rows(items || [], item), ...rest }, { items: "nodes" });
}
function Table(p = {}) {
  const { items, ...rest } = p;
  return new Element("table", "table", { rows: items || [], ...rest }, { items: "rows" });
}
function Map_(p = {}) {
  return new Element("map", "map", p);
}
function Radar(p = {}) {
  return new Element("radar", "radar", p);
}
function Image(p) {
  if (!p || !p.alt) throw new Error("Image needs alt text");
  return new Element("image", "image", p);
}
function Scene(p) {
  return new Element("scene", "scene", { alt: "", ...p });
}
function Editor(p = {}) {
  return new Element("editor", "editor", p, { language: "lang" });
}
function Menubar(menus) {
  return new Element("menubar", "menubar", { menus });
}
function Statusbar(segments) {
  return new Element("statusbar", "statusbar", { segments });
}
function Elbow(p = {}) {
  return new Element("elbow", "elbow", p);
}
function Band(p = {}) {
  return new Element("band", "band", p);
}
accessors(Element, ["text", "value", "max", "items", "fill", "color", "placeholder", "contacts", "lines", "src", "alt"]);
hooks.label = Label;
function Bar(p = {}) {
  return Gauge({ min: 0, max: 100, ...p, orientation: "horizontal" });
}
var ToggleElement = class extends Element {
  /**
   * @param p Props: `text`, `value` (a boolean), `role` and the rest of {@link Button}'s props.
   */
  constructor(p = {}) {
    const { text: text2, value, role, ...rest } = p;
    super("button", "button", { text: text2 ?? "", ...abi.strictProps ? {} : { toggle: true }, state: value ? "down" : "up", ...rest });
    __publicField(this, "_ownChange", false);
    if (role) this._apply("style", { ...rest.style || {}, fill: role });
    this.on("click", (e) => {
      this._ownChange = true;
      try {
        dispatchEvent(this, { type: "change", target: this, value: e.value === "down", stopPropagation() {
        } });
      } finally {
        this._ownChange = false;
      }
    });
  }
  /**
   * Delivers an event to this toggle's listeners. A `change` from the host is stopped here: the toggle
   * emits its own change from its click, so a package hears one change per click.
   * @internal
   */
  _emit(e) {
    if (e.type === "change" && !this._ownChange) {
      e.stopPropagation();
      return;
    }
    super._emit(e);
  }
  /** The toggle's value: true when it is down. Setting it sets the host button's `state`. */
  get value() {
    return this._get("state") === "down";
  }
  /**
   * Sets the toggle's value.
   *
   * @param v True to press it down.
   */
  set value(v) {
    this._set("state", v ? "down" : "up");
  }
  /**
   * Binds the value to data or a computed value. It binds the host button's `state` ("down" for
   * true, "up" for false), through a native expression, so the host evaluates it.
   *
   * @param prop `value`, or any other property as {@link Element.bind} takes it.
   * @param source The data source, or a computed value.
   * @returns This toggle.
   */
  bind(prop, source) {
    if (prop !== "value") return super.bind(prop, source);
    const mapped = source instanceof Computed ? new Computed(`(${source.expr}) ? "down" : "up"`, source.vars) : new Computed('v ? "down" : "up"', { v: source });
    return super.bind("state", mapped);
  }
  /**
   * Removes the binding of `value` (or of another property, as {@link Element.unbind}).
   *
   * @param prop The property name.
   * @returns This toggle.
   */
  unbind(prop) {
    return super.unbind(prop === "value" ? "state" : prop);
  }
};
function Toggle(p = {}) {
  return new ToggleElement(p);
}
function Log(p = {}) {
  const { rows: rows2, ...rest } = p;
  return Console(rows2 !== void 0 && rest.lines === void 0 ? { ...rest, lines: rows2 } : rest);
}
var TextportElement = class extends ConsoleElement {
  /**
   * @param p Props, as {@link Console}. `visible: false` is refused.
   * @throws {CairnError} `TEXTPORT_ALWAYS_VISIBLE` when `visible` is false.
   */
  constructor(p = {}) {
    if (p.visible === false) throw new CairnError("TEXTPORT_ALWAYS_VISIBLE", "a package cannot hide the textport (GMCP+ section 3.2.13)");
    super("console", "console", { id: "textport", ...p }, { scrollback: "max" });
  }
  /** Whether the textport is shown. It is always shown; setting it false throws. */
  get visible() {
    return this._get("visible");
  }
  /**
   * Sets whether the textport is shown. Only true is accepted.
   *
   * @param v Must be true.
   * @throws {CairnError} `TEXTPORT_ALWAYS_VISIBLE` when false.
   */
  set visible(v) {
    if (!v) throw new CairnError("TEXTPORT_ALWAYS_VISIBLE", "a package cannot hide the textport (GMCP+ section 3.2.13)");
    this._set("visible", v);
  }
};
function Textport(p = {}) {
  return new TextportElement(p);
}
var GraphElement = class extends Element {
  /**
   * @param p Props: `value` (a list of samples, a sample, or a bound source), `samples` (the number
   * of samples kept, default 60), `min` and `max`.
   */
  constructor(p = {}) {
    const props = { value: [], samples: Number(p.samples ?? 60) };
    if (p.min !== void 0) props.min = Number(p.min);
    if (p.max !== void 0) props.max = Number(p.max);
    super("graph", "graph", props);
    __publicField(this, "_samples", []);
    __publicField(this, "_max");
    this._max = Number(p.samples ?? 60);
    if (p.value instanceof Computed || typeof p.value === "string" && /^(gmcp|data|var):/.test(p.value)) this.bind("value", p.value);
    else if (Array.isArray(p.value)) this.set(p.value);
    else if (p.value !== void 0) this.push(p.value);
  }
  /**
   * Appends a sample and drops the oldest when the graph is full.
   *
   * @param value The sample.
   * @returns This graph.
   */
  push(value) {
    this._samples.push(Number(value));
    if (this._samples.length > this._max) this._samples = this._samples.slice(-this._max);
    this._set("value", [...this._samples]);
    return this;
  }
  /**
   * Replaces the samples.
   *
   * @param samples The samples, oldest first.
   * @returns This graph.
   */
  set(samples) {
    this._samples = samples.map(Number).slice(-this._max);
    this._set("value", [...this._samples]);
    return this;
  }
};
function Graph(p = {}) {
  return new GraphElement(p);
}
var SliderElement = class extends Container {
  /**
   * @param p Props: `value`, `min` (default 0), `max` (default 100), `step` (default 1),
   * `onChange`.
   */
  constructor(p = {}) {
    super("hbox", "row", frameProps(p));
    __publicField(this, "_value");
    __publicField(this, "_label");
    __publicField(this, "_min");
    __publicField(this, "_max");
    __publicField(this, "_step");
    __publicField(this, "_changes", []);
    this._min = Number(p.min ?? 0);
    this._max = Number(p.max ?? 100);
    this._step = Number(p.step ?? 1);
    this._value = Math.min(this._max, Math.max(this._min, Number(p.value ?? this._min)));
    if (p.onChange) this._changes.push(p.onChange);
    const minus = Button({ text: "\u2212" });
    this._label = Label({ text: String(this._value) });
    const plus = Button({ text: "+" });
    minus.on("click", () => this.set(this._value - this._step));
    plus.on("click", () => this.set(this._value + this._step));
    this.add(minus, this._label, plus);
  }
  /** The current value. */
  get value() {
    return this._value;
  }
  /**
   * Sets the value, clamped to the range, and tells the listeners if it changed.
   *
   * @param v The new value.
   * @returns This slider.
   */
  set(v) {
    const next = Math.min(this._max, Math.max(this._min, Number(v)));
    if (next === this._value) return this;
    this._value = next;
    this._label._set("text", String(next));
    for (const fn2 of this._changes) fn2(next);
    dispatchEvent(this, { type: "change", target: this, value: next, stopPropagation() {
    } });
    return this;
  }
  /**
   * Binds the value. A bound `value` drives the label's text, formatted with the step's decimals
   * (the label is the slider's readout). Setting the value by `set` still updates the label, and
   * the buttons count from the last value set, not the bound one.
   *
   * @param prop `value`, or any other property as {@link Element.bind} takes it.
   * @param source The data source, or a computed value.
   * @returns This slider.
   */
  bind(prop, source) {
    if (prop !== "value") return super.bind(prop, source);
    const dp = Math.min(3, (String(this._step).split(".")[1] || "").length);
    this._label.bind("text", source instanceof Computed ? new Computed(`fmt(${source.expr}, ${dp})`, source.vars) : new Computed(`fmt(v, ${dp})`, { v: source }));
    return this;
  }
  /**
   * Calls `fn` with the new value whenever it changes.
   *
   * @param fn The listener.
   * @returns This slider.
   */
  onChange(fn2) {
    this._changes.push(fn2);
    return this;
  }
};
function Slider(p = {}) {
  return new SliderElement(p);
}
var JoystickElement = class extends Element {
  /**
   * @param p Props, such as `label`.
   */
  constructor(p = {}) {
    super("label", "label", frameProps(p));
    __publicField(this, "_x", 0);
    __publicField(this, "_y", 0);
    reportDegraded("widget", "joystick", "unsupported_widget");
    if (p.label) this._set("tip", String(p.label));
    this._draw();
  }
  /** The horizontal reading, from -100 to 100. */
  get x() {
    return this._x;
  }
  /** The vertical reading, from -100 to 100. */
  get y() {
    return this._y;
  }
  /**
   * Sets both readings.
   *
   * @param x The horizontal reading, -100 to 100.
   * @param y The vertical reading, -100 to 100.
   * @returns This joystick.
   */
  set(x, y) {
    this._x = Math.max(-100, Math.min(100, Math.round(x)));
    this._y = Math.max(-100, Math.min(100, Math.round(y)));
    this._draw();
    return this;
  }
  _draw() {
    this._set("text", `X ${String(this._x).padStart(4)}  Y ${String(this._y).padStart(4)}`);
  }
};
function Joystick(p = {}) {
  return new JoystickElement(p);
}
var LightsElement = class extends Element {
  /**
   * @param p Props: `names`, the lights to start with, all off.
   */
  constructor(p = {}) {
    super("label", "label", frameProps(p));
    __publicField(this, "_lights", /* @__PURE__ */ new Map());
    reportDegraded("widget", "lights", "unsupported_widget");
    for (const n of p.names || []) this._lights.set(n, false);
    this._draw();
  }
  /**
   * Turns a light on or off, adding it if it is new.
   *
   * @param name The light's name.
   * @param on Whether it is on.
   * @returns This panel.
   */
  set(name, on) {
    this._lights.set(name, !!on);
    this._draw();
    return this;
  }
  /**
   * Whether a light is on.
   *
   * @param name The light's name.
   * @returns True if the light is on.
   */
  get(name) {
    return this._lights.get(name) === true;
  }
  _draw() {
    this._set("text", [...this._lights].map(([n, on]) => `${on ? "\u25CF" : "\u25CB"} ${n}`).join("   "));
  }
};
function Lights(p = {}) {
  return new LightsElement(p);
}
function Viewscreen(p = {}) {
  const { contacts, ...rest } = p;
  reportDegraded("widget", "viewscreen", "unsupported_widget");
  return Table({ items: contacts || [], columns: ["id", "name", "bearing", "range"], ...rest });
}

// src/services.ts
var abi2 = abi;
function unsupported(name, feature) {
  throw new CairnUnsupported(name, feature);
}
function need(group, name, feature) {
  if (group === void 0 || group === null) return unsupported(name, feature);
  return group;
}
function isFunction(fn2) {
  if (typeof fn2 !== "function") throw new CairnError("BAD_ARGUMENT", "a function is expected");
}
function text(v) {
  try {
    return String(v);
  } catch {
    return `(unprintable ${typeof v})`;
  }
}
function log(level, text2) {
  const l = level === "warning" ? "warn" : level;
  abi2.log(l === "error" || l === "warn" ? l : "info", String(text2));
}
function run(what, fn2, ...args) {
  try {
    return fn2(...args);
  } catch (e) {
    log("error", `${what}: ${text(e)}`);
    return void 0;
  }
}
var timer = {
  /**
   * Runs fn once, after ms.
   *
   * @returns A handle for `cancel`.
   * @example
   * const h = cairn.timer.after(500, () => cairn.log("info", "half a second"));
   */
  after(ms, fn2) {
    return abi2.timer.after(ms, fn2);
  },
  /** Runs fn every ms until cancelled. @returns A handle for `cancel`. */
  every(ms, fn2) {
    return abi2.timer.every(ms, fn2);
  },
  /** Stops a timer made by `after` or `every`. */
  cancel(handle) {
    abi2.timer.cancel(handle);
  }
};
function abilities() {
  const code = abi2.code;
  return {
    files: abi2.fs?.write !== void 0,
    timers: abi2.timer !== void 0,
    lines: abi2.triggers !== void 0,
    prompt: abi2.triggers !== void 0,
    input: abi2.triggers !== void 0,
    connection: abi2.events?.on !== void 0,
    send: abi2.send !== void 0,
    feed: abi2.session?.feed !== void 0,
    commands: abi2.triggers !== void 0,
    overlay: abi2.overlay !== void 0,
    drop: abi2.drop !== void 0,
    load: code !== void 0 && code.load !== void 0,
    contain: code !== void 0 && code.load !== void 0 && code.contain === true,
    store: abi2.store !== void 0,
    triggers: abi2.triggers !== void 0,
    gmcp: abi2.gmcp?.on !== void 0,
    msdp: abi2.msdp?.on !== void 0,
    events: abi2.events?.on !== void 0,
    session: abi2.session !== void 0,
    perm: abi2.perm !== void 0,
    worlds: abi2.worlds?.list !== void 0,
    screens: abi2.screens?.register !== void 0,
    bar: abi2.bar?.set !== void 0,
    menu: abi2.menu?.section?.set !== void 0,
    chromeCommands: abi2.commands?.set !== void 0,
    chrome: abi2.chrome?.info !== void 0,
    arrangement: abi2.arrangement?.get !== void 0,
    exec: abi2.exec?.run !== void 0,
    dialog: abi2.dialog !== void 0,
    target: abi2.target !== void 0
  };
}
function capabilities() {
  const out = { ...abi2.platform?.capabilities ?? {} };
  if (abilities().contain) out.sandbox = true;
  return out;
}
function languages() {
  const out = [];
  if (abilities().load) out.push("js");
  for (const form of Object.keys(abi2.native ?? {})) out.push(form);
  return out.sort();
}
var drops = [];
var dropHost;
var client = {
  /**
   * What the client is: `name` (such as `"waypointmu-client"`, or `"unknown"`), `version`, `maxBytes`, `accepts`
   * and `capabilities`, `abilities` (booleans: files, timers, lines, prompt, input, connection, send, feed,
   * commands, overlay, drop, load, contain), `languages` (the code forms it runs from a script) and `core`.
   */
  info() {
    const p = abi2.platform ?? {};
    return {
      name: p.name ?? "unknown",
      version: p.version,
      maxBytes: p.maxBytes,
      abilities: abilities(),
      accepts: [...p.accepts ?? []],
      capabilities: capabilities(),
      languages: languages(),
      core: { ...p.core ?? {} }
    };
  },
  /**
   * Whether the client has an ability (a key of `info().abilities`). An unknown name is false.
   *
   * @example
   * if (!cairn.client.can("contain")) log("code runs with full access");
   */
  can(ability) {
    return abilities()[ability] === true;
  },
  /** Whether the client runs code of a form a script can hand it (see `cairn.native`). */
  runs(form) {
    return languages().includes(form);
  },
  /**
   * Listens for a client event. The only one is `"drop"`: files dropped on the client, `fn(paths)`.
   * @returns A handle for `off`.
   * @throws UNKNOWN_EVENT, or UNSUPPORTED when the client cannot report dropped files.
   */
  on(event, fn2) {
    if (event !== "drop") throw new CairnError("UNKNOWN_EVENT", `no client event ${text(event)}`);
    isFunction(fn2);
    const drop2 = need(abi2.drop, "client.on drop", "drop");
    if (dropHost === void 0) {
      dropHost = drop2.listen((paths) => {
        for (const entry2 of [...drops]) run("drop handler", entry2.fn, [...paths]);
      });
    }
    const entry = { fn: fn2 };
    drops.push(entry);
    return entry;
  },
  /** Stops a listener from `client.on`. @returns false when it was not listening. */
  off(handle) {
    const i = drops.indexOf(handle);
    if (i < 0) return false;
    drops.splice(i, 1);
    if (drops.length === 0) {
      abi2.drop.unlisten(dropHost);
      dropHost = void 0;
    }
    return true;
  },
  /**
   * Whether this client has a use for a kind of content. The host declares a list of `"kind"`, `"kind/role"` or
   * `"*"`; a `"kind"` entry takes all its roles. It says what is useful here, and grants nothing.
   */
  accepts(kind, role) {
    for (const a of abi2.platform?.accepts ?? []) {
      if (a === "*" || a === kind || role !== void 0 && a === `${kind}/${role}`) return true;
    }
    return false;
  },
  /** Something the client can do, named `"family:name"` or by one word. @returns its version, true, or undefined. */
  capability(name) {
    return capabilities()[name];
  }
};
var fs = {
  /** The folder this package keeps files in, as the host names it; UNSUPPORTED when the host does not say. */
  dataDir() {
    const f = need(abi2.fs, "fs.dataDir", "files");
    if (typeof f.dataDir !== "function") return unsupported("fs.dataDir", "files");
    return f.dataDir();
  },
  /** Reads a whole file. @returns Its text. @throws UNSUPPORTED on a client without files. */
  read(path) {
    return Promise.resolve(need(abi2.fs, "fs.read", "files").read(path));
  },
  /** Writes a whole file, creating its folders. */
  write(path, data3) {
    return Promise.resolve(need(abi2.fs, "fs.write", "files").write(path, data3));
  },
  /** Removes a file. Removing what is not there is not an error. */
  remove(path) {
    return Promise.resolve(need(abi2.fs, "fs.remove", "files").remove(path));
  },
  /** Lists the files under a path of the package's folder. */
  list(path) {
    const f = need(abi2.fs, "fs.list", "files");
    if (typeof f.list !== "function") return unsupported("fs.list", "files");
    return Promise.resolve(f.list(path));
  }
};
var store = {
  /** Reads a key. @returns The value, or null/undefined when there is none. */
  get(key) {
    return Promise.resolve(need(abi2.store, "store.get", "storage").get(key));
  },
  /** Writes a key. */
  set(key, value) {
    return Promise.resolve(need(abi2.store, "store.set", "storage").set(key, value));
  },
  /** Deletes a key. */
  delete(key) {
    const s = need(abi2.store, "store.delete", "storage");
    if (typeof s.delete !== "function") return unsupported("store.delete", "storage");
    return Promise.resolve(s.delete(key));
  },
  /** Lists keys, optionally by prefix. */
  keys(prefix) {
    const s = need(abi2.store, "store.keys", "storage");
    if (typeof s.keys !== "function") return unsupported("store.keys", "storage");
    return Promise.resolve(s.keys(prefix));
  }
};
function explicit(spec2) {
  if (!spec2 || typeof spec2.pattern !== "string") return spec2;
  const style = spec2.style || "regex";
  if (style !== "regex" && style !== "substr" && style !== "exact" && style !== "begin") return spec2;
  let pattern = spec2.pattern;
  if (style !== "regex") {
    pattern = pattern.replace(/[\\^$.|?*+()[\]{}]/g, "\\$&");
    if (style !== "substr") pattern = "^" + pattern;
    if (style === "exact") pattern += "$";
  }
  return { ...spec2, pattern, style: "regex" };
}
var triggers = {
  /** Adds a trigger or alias. @returns A handle for `remove` and `enable`. */
  add(spec2) {
    return need(abi2.triggers, "triggers.add", "triggers").add(explicit(spec2));
  },
  /** Removes a trigger. */
  remove(handle) {
    need(abi2.triggers, "triggers.remove", "triggers").remove(handle);
  },
  /** Turns a trigger on or off. */
  enable(handle, on) {
    const t = need(abi2.triggers, "triggers.enable", "triggers");
    if (typeof t.enable !== "function") return unsupported("triggers.enable", "triggers");
    t.enable(handle, on);
  }
};
var line = {
  /** The text of the line, with its colour codes. */
  text() {
    return need(abi2.line, "line.text", "lines").text();
  },
  /** Keeps the line out of the main text. */
  gag() {
    need(abi2.line, "line.gag", "lines").gag();
  }
};
var GAME_EVENTS = /* @__PURE__ */ new Set(["line", "prompt", "input", "connect", "disconnect"]);
var EVENT_NAME = { connect: "world.connected", disconnect: "world.disconnected" };
var gameSubs = {};
var gameHost = {};
var inputFalseWarned = false;
function dispatchGame(event, t) {
  const list = [...gameSubs[event] ?? []];
  let current = t;
  for (const e of list) {
    if (e.removed) continue;
    const r = run(`${event} handler`, e.fn, current);
    if (event === "input") {
      if (r === false && !inputFalseWarned) {
        inputFalseWarned = true;
        log("warn", "cairn.game.on input: returning false cannot drop a line on this host; the line is left as it is");
      }
      if (typeof r === "string") current = r;
    }
  }
  return event === "input" && current !== t ? current : void 0;
}
var game = {
  /**
   * Listens for a game event: `"line"`, `"prompt"`, `"input"`, `"connect"` or `"disconnect"`.
   * @returns A handle for `off`.
   * @throws UNKNOWN_EVENT, or UNSUPPORTED when the client has no such event.
   * @example
   * cairn.game.on("line", (text) => { if (text.includes("orc")) cairn.log("info", "orc"); });
   */
  on(event, fn2) {
    if (!GAME_EVENTS.has(event)) throw new CairnError("UNKNOWN_EVENT", `no game event ${text(event)}`);
    isFunction(fn2);
    const bus = event === "connect" || event === "disconnect";
    if (bus ? abi2.events?.on === void 0 : abi2.triggers === void 0) return unsupported(`game.on ${event}`, "game");
    if (gameHost[event] === void 0) {
      if (bus) {
        gameHost[event] = abi2.events.on(EVENT_NAME[event], () => {
          dispatchGame(event, "");
        });
      } else {
        const kind = event === "input" ? "alias" : event;
        gameHost[event] = abi2.triggers.add({
          pattern: "^",
          style: "regex",
          kind,
          fn: (ev) => dispatchGame(event, ev.line)
        });
      }
    }
    const entry = { event, fn: fn2 };
    (gameSubs[event] ?? (gameSubs[event] = [])).push(entry);
    return entry;
  },
  /** Stops a listener from `on`. @returns false when it was already stopped. */
  off(handle) {
    if (!handle || handle.removed) return false;
    const list = gameSubs[handle.event];
    const i = list ? list.indexOf(handle) : -1;
    if (i < 0) return false;
    list.splice(i, 1);
    handle.removed = true;
    if (list.length === 0) {
      const bus = handle.event === "connect" || handle.event === "disconnect";
      if (bus) abi2.events?.off?.(gameHost[handle.event]);
      else abi2.triggers.remove(gameHost[handle.event]);
      delete gameHost[handle.event];
      delete gameSubs[handle.event];
    }
    return true;
  },
  /** Sends a command to the game. @throws UNSUPPORTED */
  send(command2) {
    need(abi2.send, "game.send", "game")(text(command2));
  },
  /** Treats a line as if the game had sent it, for testing. @throws UNSUPPORTED */
  feed(lineText) {
    const s = need(abi2.session, "game.feed", "game");
    if (typeof s.feed !== "function") return unsupported("game.feed", "game");
    s.feed(text(lineText) + "\r\n");
  }
};
var command = {
  /**
   * Adds a command. The player types the name, optionally followed by more text.
   * @param name Letters, digits, `-` and `_`, starting with a letter.
   * @param fn Called as `fn(rest)`; `rest` is `""` when nothing followed the name.
   * @returns A handle for `remove`.
   * @throws BAD_ARGUMENT, NAME_TAKEN or UNSUPPORTED.
   * @example
   * cairn.command.add("hello", (rest) => cairn.log("info", "hello " + rest));
   */
  add(name, fn2) {
    if (typeof name !== "string" || !/^[A-Za-z][A-Za-z0-9_-]*$/.test(name)) {
      throw new CairnError("BAD_ARGUMENT", "a command name is letters, digits, - and _");
    }
    isFunction(fn2);
    if (abi2.triggers === void 0) return unsupported("command.add", "commands");
    if (commands.has(name)) throw new CairnError("NAME_TAKEN", `the command ${name} is already in use`);
    const host3 = abi2.triggers.add({
      pattern: `^${name}(?:\\s+(.*))?$`,
      style: "regex",
      kind: "alias",
      fn: (ev) => {
        run(`command ${name}`, fn2, ev.groups?.[1] ?? "");
      }
    });
    const handle = { name, host: host3 };
    commands.set(name, handle);
    return handle;
  },
  /** Removes a command. @returns false when it was already removed. */
  remove(handle) {
    if (!handle || commands.get(handle.name) !== handle) return false;
    commands.delete(handle.name);
    abi2.triggers.remove(handle.host);
    return true;
  }
};
var commands = /* @__PURE__ */ new Map();
var session = {
  /** The world's game type: `{ type, family, name, source, confidence, detected }` as the host gives it. */
  gameType() {
    return need(abi2.session, "session.gameType", "session").gameType();
  },
  /** Changes the world's game type (not for packages: the host may refuse). */
  setGameType(type) {
    need(abi2.session, "session.setGameType", "session").setGameType(type);
  },
  /** The character name of the session, or undefined. */
  character() {
    return need(abi2.session, "session.character", "session").character();
  },
  /** The session's character set. */
  charset() {
    return need(abi2.session, "session.charset", "session").charset();
  },
  /** The measured round-trip time. */
  latency() {
    return need(abi2.session, "session.latency", "session").latency();
  },
  /**
   * Sends commands quietly and returns the game's reply lines (`wpmu.session.capture`).
   * @param cmds One command or a list.
   * @param opts The host's options (`quiet`, `color`, `timeout` ...).
   */
  capture(cmds, opts) {
    return Promise.resolve(need(abi2.session, "session.capture", "session").capture(cmds, opts));
  }
};
var sessions = {
  /** One world's session: `{ capture, send, reconnect, character ... }` as the host gives it. */
  get(world) {
    return need(abi2.sessions, "sessions.get", "session").get(world);
  },
  /** Reconnects a world with a login. */
  reconnect(world, opts) {
    return Promise.resolve(need(abi2.sessions, "sessions.reconnect", "session").reconnect(world, opts));
  }
};
var gmcp = {
  /** Listens to a GMCP message name. @returns A handle for `off`. */
  on(name, fn2) {
    return need(abi2.gmcp.on, "gmcp.on", "gmcp")(name, fn2);
  },
  /** Stops a listener. */
  off(handle) {
    need(abi2.gmcp.off, "gmcp.off", "gmcp")(handle);
  },
  /** The current value at a path such as `"Char.Vitals"`, or undefined. */
  get(path) {
    return need(abi2.gmcp.get, "gmcp.get", "gmcp")(path);
  },
  /** The whole GMCP tree of the session. */
  tree() {
    return need(abi2.gmcp.tree, "gmcp.tree", "gmcp")();
  },
  /** Whether the value under `name` arrived before this package started. */
  replayed(name) {
    return need(abi2.gmcp.replayed, "gmcp.replayed", "gmcp")(name);
  },
  /**
   * Sends a GMCP message to the game: `send("Comm.Channel.List")` or `send("Comm.Channel.Redirect", { channel: "x" })`.
   * The package declares the permission `gmcp:<name>` (the same name, e.g. `gmcp:Comm.Channel.List`); a call without it is refused.
   * @param name The GMCP package/message name.
   * @param value Optional JSON data.
   */
  send(name, value) {
    need(abi2.gmcp.send, "gmcp.send", "gmcp")(name, value);
  },
  supports: {
    /** Adds an entry to the client's Core.Supports (needs the `gmcp:supports` permission). */
    add(entry) {
      need(abi2.gmcp.supports, "gmcp.supports.add", "gmcp").add(entry);
    },
    /** Removes this package's entry. */
    remove(entry) {
      need(abi2.gmcp.supports, "gmcp.supports.remove", "gmcp").remove(entry);
    }
  }
};
var msdp = {
  /** Calls `fn(name, value)` for every variable the game reports. @returns A handle for `off`. */
  on(fn2) {
    return need(abi2.msdp, "msdp.on", "msdp").on(fn2);
  },
  /** Ends a listener made by `on`. */
  off(handle) {
    need(abi2.msdp, "msdp.off", "msdp").off(handle);
  },
  /** The latest value of a variable, or with no name an object of all of them. */
  get(name) {
    return need(abi2.msdp, "msdp.get", "msdp").get(name);
  },
  /** Sends one variable to the game. */
  send(name, value) {
    need(abi2.msdp, "msdp.send", "msdp").send(name, value);
  }
};
var pkg = {
  settings: {
    /** Pops up the settings dialog of a package (default: this package). Another package's needs the client-level permission `ui:client`. */
    open(packageId) {
      return need(abi2.pkg?.settings, "pkg.settings.open", "pkg").open(packageId);
    }
  }
};
var events = {
  /** Listens to an event. @returns A handle for `off`. */
  on(name, fn2) {
    return need(abi2.events, "events.on", "events").on(name, fn2);
  },
  /** Stops a listener. */
  off(handle) {
    need(abi2.events, "events.off", "events").off?.(handle);
  }
};
var perm = {
  /** Whether a capability is allowed now. False when the host cannot say (it has no `has`); `request` then asks. */
  has(capability) {
    const p = need(abi2.perm, "perm.has", "permissions");
    return typeof p.has === "function" && p.has(capability) === true;
  },
  /** Asks the player for a capability, with the reason shown. @returns true when allowed. */
  request(capability, why2) {
    return Promise.resolve(need(abi2.perm, "perm.request", "permissions").request(capability, why2)).then((r) => r === true);
  }
};
var worlds = {
  /** Every world: `[{ name, id, group, connected, ... }]`. */
  list() {
    return need(abi2.worlds, "worlds.list", "worlds").list();
  },
  /** One world by name, or null. */
  get(name) {
    return need(abi2.worlds, "worlds.get", "worlds").get(name);
  },
  /** A field of a world (see `fields.register`). */
  getField(world, id) {
    return need(abi2.worlds, "worlds.getField", "worlds").getField(world, id);
  },
  /** Sets a field of a world (null clears it). */
  setField(world, id, value) {
    need(abi2.worlds, "worlds.setField", "worlds").setField(world, id, value);
  },
  fields: {
    /** Adds a field to the world editor. */
    register(field) {
      need(abi2.worlds?.fields, "worlds.fields.register", "worlds").register(field);
    },
    /** Removes a field. */
    unregister(id) {
      need(abi2.worlds?.fields, "worlds.fields.unregister", "worlds").unregister(id);
    }
  },
  /** What GMCP+ presents in a world now: `{ active, layout, views }`. */
  gplus(world) {
    return need(abi2.world, "worlds.gplus", "worlds").gplus(world);
  }
};
var screens2 = {
  /** Whether this client can show pages. */
  available() {
    return abi2.screens?.available ? abi2.screens.available() === true : false;
  },
  /** Registers a page: `{ id, title, ... }`. */
  register(spec2) {
    need(abi2.screens, "screens.register", "screens").register(spec2);
  },
  /** Shows a page in a world. */
  show(id, world) {
    return Promise.resolve(need(abi2.screens, "screens.show", "screens").show(id, world));
  },
  /** Sends data to a page. */
  post(id, data3, world) {
    need(abi2.screens, "screens.post", "screens").post(id, data3, world);
  },
  /** Removes a page. */
  unregister(id) {
    need(abi2.screens, "screens.unregister", "screens").unregister(id);
  }
};
var bar = {
  /** Sets the bar with an id: `{ title, order, items }`. */
  set(id, spec2, opts) {
    need(abi2.bar, "bar.set", "bar").set(id, spec2, opts);
  },
  /** Removes it. @returns false when there was none. */
  remove(id, opts) {
    return need(abi2.bar, "bar.remove", "bar").remove(id, opts);
  }
};
var menu = {
  section: {
    /** Replaces the whole section; an empty one is not shown. */
    set(section) {
      need(abi2.menu?.section, "menu.section.set", "menu").set(section);
    },
    /** Removes one of this package's sections (also done when the package stops). @returns false when there was none. */
    remove(id) {
      return need(abi2.menu?.section, "menu.section.remove", "menu").remove(id);
    }
  }
};
var chrome = {
  info() {
    return need(abi2.chrome, "chrome.info", "chrome").info();
  },
  commands: {
    /** Replaces the set with this id. */
    set(spec2) {
      need(abi2.commands, "chrome.commands.set", "chromeCommands").set(spec2);
    },
    /** Removes a set. @returns false when there was none. */
    remove(id) {
      return need(abi2.commands, "chrome.commands.remove", "chromeCommands").remove(id);
    }
  }
};
var arrangement = {
  /** The world's arrangement as a JSON-able object. */
  get(opts) {
    return need(abi2.arrangement, "arrangement.get", "arrangement").get(opts);
  },
  /** Replaces it. */
  set(a, opts) {
    need(abi2.arrangement, "arrangement.set", "arrangement").set(a, opts);
  },
  /** Arrangements older builds left under other names, for a one-time import. */
  legacy(opts) {
    return need(abi2.arrangement, "arrangement.legacy", "arrangement").legacy(opts);
  },
  /** What this client can do with an arrangement. */
  capabilities() {
    return need(abi2.arrangement, "arrangement.capabilities", "arrangement").capabilities();
  }
};
var exec = {
  /** Runs a program the player allowed: `{ path, args, ... }`. */
  run(spec2) {
    return Promise.resolve(need(abi2.exec, "exec.run", "exec").run(spec2));
  }
};
var dialog = {
  /** Whether the panels exist in this client (and are allowed). */
  available() {
    return abi2.dialog?.available ? abi2.dialog.available() === true : false;
  },
  /** Reads a file the player chose. */
  readFile(path) {
    return Promise.resolve(need(abi2.dialog?.readFile ? abi2.dialog : void 0, "dialog.readFile", "dialog").readFile(path));
  },
  /**
   * Shows a form dialog (labelled with this package) and answers `{button, values, cancelled}` when it closes.
   * `spec`: `{id?, title, description?, fields: [{id, kind: text|password|number|textarea|check|choice|list|color|label|separator|button, label, hint, help, value, options, min, max, pattern, required, disabled}], buttons: [{id, label, default?, cancel?, keepOpen?}], values?, onChange?(values, fieldId)}`;
   * `onChange` runs while the dialog is open and may return `{values, errors, fields, message}`.
   */
  form(spec2) {
    return Promise.resolve(need(abi2.dialog?.form ? abi2.dialog : void 0, "dialog.form", "dialog").form(spec2));
  },
  /** Updates an open form (named by its `spec.id`): `{values, errors, fields, message}`. */
  updateForm(id, patch) {
    need(abi2.dialog?.formUpdate ? abi2.dialog : void 0, "dialog.updateForm", "dialog").formUpdate(id, patch);
  },
  /** Closes an open form (named by its `spec.id`); its `form` call answers as cancelled. */
  closeForm(id) {
    need(abi2.dialog?.formClose ? abi2.dialog : void 0, "dialog.closeForm", "dialog").formClose(id);
  },
  /** The host's own dialog object, for `open` and `save` (their options are the host's). */
  raw() {
    return need(abi2.dialog, "dialog.raw", "dialog");
  }
};
function raw2() {
  return need(abi2.rawUi, "raw", "raw");
}
function target(address) {
  return need(abi2.target, "target", "target")(address);
}
var native = {
  /** Hands a package file to the client's installer. @returns The name the client knows it by. */
  install(form, path) {
    return nativeOf("install", form).install(path);
  },
  /** Whether a package is installed in the client. */
  has(form, name) {
    return nativeOf("has", form).has(name) === true;
  },
  /** Takes a package out of the client. */
  remove(form, name) {
    nativeOf("remove", form).remove(name);
  }
};
function nativeOf(name, form) {
  const n = abi2.native?.[form];
  if (!n) return unsupported(`native.${name} ${text(form)}`, "native");
  return n;
}
var overlaySeq = 0;
function overlay(spec2) {
  if (typeof spec2 !== "object" || spec2 === null) throw new CairnError("BAD_ARGUMENT", "overlay needs x, y, w and h");
  const [x, y, w, h] = [Number(spec2.x), Number(spec2.y), Number(spec2.w), Number(spec2.h)];
  if (![x, y, w, h].every((n) => Number.isFinite(n))) throw new CairnError("BAD_ARGUMENT", "overlay needs x, y, w and h");
  const label = spec2.label !== void 0 ? text(spec2.label) : void 0;
  const native2 = abi2.overlay;
  let panel;
  if (native2) {
    const host3 = native2.open({ x, y, w, h, align: spec2.align === "center" ? "center" : void 0, labelled: label !== void 0 || void 0 });
    let open = true;
    panel = {
      text: (s) => {
        if (open) native2.text(host3, text(s));
      },
      close: () => {
        if (!open) return false;
        open = false;
        native2.close(host3);
        return true;
      }
    };
  } else {
    reportDegraded("feature", "overlay panels (a floating window instead)", "not_implemented");
    overlaySeq += 1;
    const lbl = Label({ text: "" });
    const win = wm.window({ id: `cairn_overlay_${overlaySeq}`, title: "", surface: "float", at: { x: Math.floor(x / 8), y: Math.floor(y / 16) }, size: { w: Math.ceil(w / 8), h: Math.ceil(h / 16) } }, lbl);
    let open = true;
    panel = {
      text: (s) => {
        if (open) lbl.text = text(s);
      },
      close: () => {
        if (!open) return false;
        open = false;
        win.close();
        return true;
      }
    };
  }
  if (label !== void 0) {
    const plain = panel.text;
    panel.text = (v) => plain(`[${label}]
${text(v)}`);
  }
  if (spec2.text !== void 0) panel.text(spec2.text);
  else if (label !== void 0) panel.text("");
  return panel;
}
var MIN_TIMER = 50;
var Scope = class {
  /** @param options See `scope`. */
  constructor(options = {}) {
    /** The name used in messages. */
    __publicField(this, "name");
    /** Whether code is restricted. Always false: a JavaScript host cannot contain code. */
    __publicField(this, "contained", false);
    __publicField(this, "_alive", true);
    __publicField(this, "_made", /* @__PURE__ */ new Map());
    __publicField(this, "_seq", 0);
    __publicField(this, "_log");
    __publicField(this, "_onError");
    __publicField(this, "_allow");
    if (options.contain !== false) throw new CairnUnsupported("scope with contain", "contain");
    this.name = String(options.name ?? "script");
    this._allow = { ...options.allow ?? {} };
    this._log = options.log ?? log;
    this._onError = options.onError;
  }
  _need() {
    if (!this._alive) throw new CairnError("STOPPED", `${this.name} is stopped`);
  }
  _record(undo) {
    this._seq += 1;
    this._made.set(this._seq, undo);
    return this._seq;
  }
  /** Wraps a callback so it does nothing after `release`, and its errors are logged instead of raised. */
  guard(fn2, what = "callback") {
    isFunction(fn2);
    const failures = [];
    let off = false;
    return (...a) => {
      if (off || !this._alive) return void 0;
      try {
        return fn2(...a);
      } catch (e) {
        this._log("error", `${this.name}: ${what}: ${text(e)}`);
        try {
          this._onError?.(what, text(e));
        } catch {
        }
        const now = Date.now();
        failures.push(now);
        if (failures.length >= 3 && now - failures[failures.length - 3] <= 1e4) {
          off = true;
          this._log("error", `${this.name}: ${what} failed three times and is turned off`);
        }
        return void 0;
      }
    };
  }
  /** Listens for a game event (`cairn.game.on`). @returns A handle for `off`. */
  on(event, fn2) {
    this._need();
    const guarded = this.guard(fn2, event);
    const listener = game.on(event, (t) => guarded(t));
    return this._record(() => {
      game.off(listener);
    });
  }
  _timer(kind, ms, fn2) {
    this._need();
    if (typeof ms !== "number" || !(ms >= MIN_TIMER)) throw new CairnError("BAD_ARGUMENT", `a timer is at least ${MIN_TIMER} ms`);
    const guarded = this.guard(fn2, "timer");
    let id = 0;
    const handle = timer[kind](ms, () => {
      if (kind === "after") this._made.delete(id);
      guarded();
    });
    id = this._record(() => {
      timer.cancel(handle);
    });
    return id;
  }
  /** Calls `fn()` once after `ms` milliseconds, at least 50. @returns A handle for `off`. */
  after(ms, fn2) {
    return this._timer("after", ms, fn2);
  }
  /** Calls `fn()` every `ms` milliseconds, at least 50. @returns A handle for `off`. */
  every(ms, fn2) {
    return this._timer("every", ms, fn2);
  }
  /** Sends a command to the game. */
  send(commandText) {
    this._need();
    game.send(commandText);
  }
  /** Adds a typed command (`cairn.command.add`). @returns A handle for `off`. */
  command(name, fn2) {
    this._need();
    const guarded = this.guard(fn2, `command ${name}`);
    const handle = command.add(name, (rest) => {
      guarded(rest);
    });
    return this._record(() => {
      command.remove(handle);
    });
  }
  /** Shows a panel (`cairn.overlay`), released with the scope. @returns The panel. */
  overlay(spec2) {
    this._need();
    const panel = overlay(spec2);
    const id = this._record(() => {
      panel.close();
    });
    return { text: (s) => {
      if (this._alive) panel.text(s);
    }, close: () => this.off(id) };
  }
  /** `scope:library("cairn")`: uncontained code gets the whole library. */
  library(name) {
    if (name !== "cairn") return void 0;
    this._need();
    return globalThis.wpmu?.ui;
  }
  /** Runs source text: a JavaScript host cannot give code an environment of its own. @throws UNSUPPORTED */
  load() {
    return unsupported("scope.load", "load");
  }
  /** Takes charge of something with a `destroy` or `release` method; `release` and `off` then call it. @returns The thing. */
  own(thing) {
    this._need();
    const undo = thing && (thing.destroy ?? thing.release);
    if (typeof undo !== "function") throw new CairnError("BAD_ARGUMENT", "pass something with destroy or release");
    this._record(() => {
      undo.call(thing);
    });
    return thing;
  }
  /** Removes one thing this scope made. @returns false when it is not this scope's, or is already gone. */
  off(handle) {
    const undo = this._made.get(handle);
    if (!undo) return false;
    this._made.delete(handle);
    try {
      undo();
    } catch {
    }
    return true;
  }
  /** Stops the scope: removes everything it made. Safe to call twice. @returns How many things were removed. */
  release() {
    this._alive = false;
    let n = 0;
    for (const id of [...this._made.keys()].sort((a, b) => b - a)) {
      const undo = this._made.get(id);
      if (!undo) continue;
      this._made.delete(id);
      try {
        undo();
      } catch (e) {
        this._log("error", `${this.name}: ${text(e)}`);
      }
      n += 1;
    }
    return n;
  }
};
function scope(options) {
  return new Scope(options);
}

// src/from.ts
var factories = {
  stack: Stack,
  grid: Grid,
  tabs: Tabs,
  frame: Frame,
  console: Console,
  label: Label,
  gauge: Gauge,
  button: Button,
  input: Input,
  list: List,
  tree: Tree,
  table: Table,
  map: Map_,
  radar: Radar,
  image: Image,
  scene: Scene,
  editor: Editor,
  elbow: Elbow,
  band: Band
};
function from(spec2) {
  const kids = (spec2.children || []).map((c) => from(c));
  if (spec2.window) return wm.window(spec2.window, ...kids);
  const kind = Object.keys(spec2).find((k) => factories[k]);
  if (!kind) throw new Error("wpmu.ui.from: unknown element " + JSON.stringify(Object.keys(spec2)));
  const el = factories[kind](spec2[kind] || {}, ...kids);
  for (const prop of Object.keys(spec2.bind || {})) el.bind(prop, spec2.bind[prop]);
  return el;
}

// src/mudart.ts
var clone = (v) => v === void 0 ? v : JSON.parse(JSON.stringify(v));
function nativeArt() {
  return Boolean(abi.art?.available);
}
function canDraw() {
  return Boolean((abi.canvas || abi.cells) && abi.mudart);
}
function showable(doc) {
  return Boolean(abi.canvas || doc.info?.cells?.length);
}
function readArt(source) {
  const host3 = abi.mudart;
  if (host3.info) return { source, info: host3.info(source) || {} };
  host3.frame(source, {});
  return { source };
}
function compiledArt(src, read) {
  if (nativeArt() || !canDraw() || typeof src !== "string") return void 0;
  const path = src.replace(/\.svg$/, ".mudart");
  if (!path.endsWith(".mudart")) return void 0;
  try {
    const doc = readArt(read ? read(path) : path);
    return showable(doc) ? doc : void 0;
  } catch (e) {
    abi.log("error", `cairn: ${path}: ${String(e?.message ?? e)}`);
    return void 0;
  }
}
var steps = (levels) => [
  ...levels.flatMap((v, i) => [[i / levels.length, v], [(i + 1) / levels.length, v]]),
  [1, 1]
];
var EFFECT_KEYS = {
  pulse: [[0, 1], [0.5, 0.2], [1, 1]],
  shimmer: [[0, 1], [0.5, 0.5], [1, 1]],
  sweep: [[0, 0.2], [1, 1]],
  blink: [[0, 1], [0.5, 1], [0.5, 0.2], [1, 0.2], [1, 1]],
  scan: steps([0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9]),
  flicker: steps([1, 0.4, 0.9, 0.3, 0.8, 1, 0.5, 0.9, 0.4, 1, 0.6, 0.8, 0.3, 0.9, 0.7, 1])
};
var MAX_DEFINED = 64;
var MAX_DEFINED_KEYS = 256;
var MAX_LOOPS = 50;
function sample(keys, ms) {
  const t = ms % keys[keys.length - 1][0];
  for (let i = keys.length - 2; i >= 0; i--) {
    const [a, b] = [keys[i], keys[i + 1]];
    if (t >= a[0]) return a[1] + (b[1] - a[1]) * (b[0] > a[0] ? (t - a[0]) / (b[0] - a[0]) : 1);
  }
  return keys[0][1];
}
function withEffects(source, effects) {
  const added = [...effects].map(([id, e]) => JSON.stringify({ id, target: e.target, slot: "opacity", repeat: true, keys: e.keys })).join(",");
  const m = /"animations"\s*:\s*\[/.exec(source);
  if (m) {
    const at = m.index + m[0].length;
    const rest = source.slice(at);
    return source.slice(0, at) + added + (/^\s*\]/.test(rest) ? "" : ",") + rest;
  }
  return source.replace(/\}\s*$/, () => `,"animations":[${added}]}`);
}
var TICK = 100;
var ArtElement = class extends Container {
  // animation id to the handles that finish with it
  /**
   * @param props `src` (the drawing's path in the package), `alt`, `read` (reads the file, instead of the host)
   *   and layout hints.
   */
  constructor(props = {}) {
    const { src, doc: given2, read, ...rest } = props;
    const native2 = nativeArt();
    const doc = !native2 && canDraw() ? given2 ? showable(given2) ? given2 : void 0 : compiledArt(src, read) : void 0;
    if (!native2 && !doc && abi.strictProps) delete rest.alt;
    super("art", native2 ? "art" : doc ? "canvas" : "stack", native2 && src !== void 0 ? { ...rest, src } : rest);
    /** True when the host draws the art itself. */
    __publicField(this, "native");
    /** True when a compiled drawing is shown on the host's canvas. */
    __publicField(this, "compiled");
    __publicField(this, "_doc");
    __publicField(this, "_parts", {});
    __publicField(this, "_rows", {});
    __publicField(this, "_hits", /* @__PURE__ */ new Map());
    __publicField(this, "_deferred", []);
    __publicField(this, "_pendingParts", /* @__PURE__ */ new Set());
    __publicField(this, "_dirty", false);
    __publicField(this, "_artStates", []);
    __publicField(this, "_playing", []);
    __publicField(this, "_runs", 0);
    __publicField(this, "_fonts", false);
    __publicField(this, "_stopped", /* @__PURE__ */ new Set());
    // animations that start with the drawing and were stopped
    __publicField(this, "_playOn", /* @__PURE__ */ new Map());
    // click area to the animations a click on it starts
    __publicField(this, "_effects", /* @__PURE__ */ new Map());
    __publicField(this, "_text");
    // the drawing's text, when it can be had: then the host runs the effects
    __publicField(this, "_read");
    __publicField(this, "_clock", null);
    __publicField(this, "_wasMounted", false);
    __publicField(this, "_own", /* @__PURE__ */ new Map());
    // animations the script defined, kept until `undefine`
    __publicField(this, "_tweens", /* @__PURE__ */ new Map());
    // the tween of each moving slot, by its id
    __publicField(this, "_made", /* @__PURE__ */ new Map());
    // the keys of those tweens
    __publicField(this, "_waiting", /* @__PURE__ */ new Map());
    this.native = native2;
    this.compiled = doc !== void 0;
    this._doc = doc;
    this._read = read || abi.read;
    if (!native2 && !doc) this._layout.dir = "col";
    if (doc) this._draw();
    this.on("hit", (e) => {
      const v = e.value || {};
      for (const id of this._playOn.get(`${v.ref}\0${v.key}`) || []) this.play(id);
      const h = this._hits.get(v.ref);
      if (h) h.handler(e);
    });
  }
  /** Works out the picture and hands it to the canvas. */
  _draw() {
    const doc = this._doc;
    const hits = {};
    for (const [ref, h] of this._hits) hits[ref] = { value: h.opts.value, name: h.opts.name };
    const state = { parts: this._parts, rows: this._rows, hits };
    if (doc.info) {
      const stopped = [...this._stopped].map((id) => ({ id, stop: true }));
      Object.assign(state, { states: this._artStates, animations: [...this._playing, ...stopped] });
    }
    let source = doc.source;
    if (this._effects.size && this._text !== void 0) source = withEffects(this._text, this._effects);
    else if (this._effects.size) {
      const parts = { ...this._parts };
      for (const e of this._effects.values()) parts[e.target] = { ...parts[e.target], opacity: Math.round(sample(e.keys, e.at) * 1e3) / 1e3 };
      state.parts = parts;
    }
    const made = [...this._own.values(), ...this._made.values()];
    if (made.length) state.define = made.map((a) => ({ id: a.id, target: a.target, slot: a.slot, keys: a.keys, ease: a.ease, repeat: !!(a.loop || a.repeat), start: a.start }));
    let frame;
    try {
      frame = abi.mudart.frame(source, state);
    } catch (e) {
      abi.log("error", `cairn: ${String(e?.message ?? e)}`);
      return;
    }
    if (!frame) return;
    for (const what of frame.skipped || []) reportDegraded("feature", `art ${what}`, "not_implemented");
    this._playOn = /* @__PURE__ */ new Map();
    for (const h of frame.hits || []) if (h.play) this._playOn.set(`${h.ref}\0${h.key}`, h.play);
    if (!abi.canvas) {
      this.set({ viewBox: frame.viewBox, boxes: frame.boxes, cells: frame.cells || [] });
      return;
    }
    const fonts = !this._fonts && frame.fonts?.length ? { fonts: frame.fonts } : {};
    if (frame.fonts?.length) this._fonts = true;
    this.set({ ...fonts, viewBox: frame.viewBox, layers: frame.layers, hits: frame.hits, boxes: frame.boxes });
  }
  /** Draws a compiled drawing again, once per turn, however many changes were made in it. */
  _redraw() {
    if (this._dirty) return;
    this._dirty = true;
    queueMicrotask(() => {
      this._dirty = false;
      this._draw();
    });
  }
  /** Runs a host art call once the element is mounted, in the microtask after the patches that mount it. */
  _art(fn2) {
    if (!this.native) return;
    if (this._tree) queueMicrotask(fn2);
    else this._deferred.push(fn2);
  }
  _mount(tree) {
    super._mount(tree);
    if (!this._wasMounted && this.compiled) {
      const onLoad = (this._doc.info?.animations || []).filter((a) => a.start === "load" && !this._stopped.has(a.id));
      for (const id of onLoad.map((a) => a.id).sort()) this.play(id);
    }
    this._wasMounted = true;
    const refs = [...this._pendingParts];
    this._pendingParts.clear();
    const todo = this._deferred.splice(0);
    if (refs.length || todo.length) {
      queueMicrotask(() => {
        for (const ref of refs) abi.art.part(this.id, ref, clone(this._parts[ref]));
        todo.forEach((f) => f());
      });
    }
  }
  /**
   * Sets attributes of the named group `ref`: `fill`, `stroke`, `opacity`, `text`, `x`, `y`, `rotate`, `scale`,
   * `visible`, `width`, `height`; on a compiled drawing also any slot it has, and `ref` may be `tag:<name>` for
   * every layer with that tag. The call is remembered, so a part set before the element is mounted is applied
   * at mount.
   *
   * @param ref The group's id in the drawing.
   * @param attrs The attributes to set.
   * @returns This element.
   * @degrades Kept and reported once; nothing is drawn.
   */
  part(ref, attrs) {
    this._parts[ref] = { ...this._parts[ref] || {}, ...attrs };
    if (this.compiled) this._redraw();
    else if (!this.native) reportDegraded("feature", "art", "not_implemented");
    else if (this._tree) queueMicrotask(() => abi.art.part(this.id, ref, clone(attrs)));
    else this._pendingParts.add(ref);
    return this;
  }
  /** The attributes set on a group so far (what `part` remembered). */
  parts(ref) {
    return ref === void 0 ? clone(this._parts) : clone(this._parts[ref]);
  }
  /**
   * Repeats the group `ref` once per row (the group is the template; it is not drawn itself). Each row
   * carries its key, its value, the attributes of its clone (`self`), attributes of groups inside the clone
   * (`parts`), and whether a click on it raises a `hit` event.
   *
   * @param ref The template group's id.
   * @param rows `[{key, value, self, parts: [{ref, attrs}], clickable}]`.
   * @returns This element.
   * @degrades Reported once; nothing is drawn.
   */
  repeat(ref, rows2) {
    if (this.compiled) {
      this._rows[ref] = clone(rows2);
      this._redraw();
    } else if (!this.native) reportDegraded("feature", "art", "not_implemented");
    else {
      const copy = clone(rows2);
      this._art(() => abi.art.repeat(this.id, ref, copy));
    }
    return this;
  }
  /** The same as `repeat`, under the name cairn-lua uses. */
  repeatGroup(ref, rows2) {
    return this.repeat(ref, rows2);
  }
  /**
   * Makes the group `ref` a clickable region with hover feedback and keyboard operation. The handler gets
   * the `hit` event: `value` is `{ref, key, value, x, y}` with the click's position in the drawing's units.
   * A second call for the same `ref` replaces the first. A compiled drawing shows no hover feedback.
   *
   * @param ref The group's id.
   * @param opts `hoverFill`, `downScale`, `name` (the accessible name), `key` (the keyboard letter), `value`
   *   (the key the hit raises).
   * @param handler Called on a hit.
   * @returns A function that removes the region.
   * @degrades The handler is kept, `fire` can run it, and `hit` is reported once as not implemented.
   */
  hit(ref, opts = {}, handler = () => void 0) {
    this._hits.set(ref, { opts, handler });
    if (this.compiled) this._redraw();
    else if (!this.native) reportDegraded("feature", "hit", "not_implemented");
    else this._art(() => abi.art.hit(this.id, ref, { ...opts }, dispatcher()));
    return () => {
      this._hits.delete(ref);
      if (this.compiled) this._redraw();
    };
  }
  /**
   * Runs a hit region's handler as if it was clicked: the way a script (or a keyboard fallback on a host
   * without art) operates a region.
   *
   * @param ref The group's id.
   * @param extra Extra fields of the event value, such as `x` and `y`.
   */
  fire(ref, extra = {}) {
    const h = this._hits.get(ref);
    if (!h) return;
    const value = { ref, key: h.opts.value ?? ref, ...extra };
    const evt = { type: "hit", target: this, value, stopPropagation() {
    } };
    h.handler(evt);
  }
  /** An effect on a part of a compiled drawing: an animation of its opacity. */
  _effect(ref, name, opts) {
    const none = () => void 0;
    if (!EFFECTS.includes(name)) {
      note("EFFECT_UNKNOWN", String(name));
      return none;
    }
    const info = this._doc.info;
    const names2 = ref.startsWith("tag:") ? info?.tags : info?.ids;
    if (!names2?.includes(ref.replace(/^tag:/, ""))) {
      note("EFFECT_NO_TARGET", ref);
      return none;
    }
    const period = Number(opts.period) > 0 ? Number(opts.period) : 1e3;
    const id = `cairn-fx:${ref}:${name}`;
    if (this._text === void 0) {
      const source = this._doc.source;
      try {
        const text2 = /^\s*\{/.test(source) ? source : this._read?.(source);
        if (typeof text2 === "string") this._text = text2;
      } catch {
      }
    }
    this._effects.set(id, { target: ref, keys: EFFECT_KEYS[name].map(([t, v]) => [t * period, v]), at: 0 });
    if (this._text !== void 0) {
      this._playing = [...this._playing.filter((p) => p.id !== id), { id, play: ++this._runs }];
    } else if (reducedMotion()) {
      this._effects.delete(id);
      return none;
    } else if (this._clock === null) {
      try {
        this._clock = abi.timer.every(TICK, () => this._tick());
      } catch {
        this._effects.delete(id);
        note("EFFECT_DROPPED", `art.${name}`);
        return none;
      }
    }
    this._redraw();
    return () => {
      this.stop(id);
    };
  }
  _tick() {
    if (this._wasMounted && !this._tree) return this._stopClock();
    for (const e of this._effects.values()) e.at += TICK;
    this._draw();
  }
  _stopClock() {
    if (this._clock !== null) abi.timer.cancel(this._clock);
    this._clock = null;
  }
  /** Removes the drawing, and stops its effects. */
  dispose() {
    this._stopClock();
    this._waiting.clear();
    this._tweens.clear();
    super.dispose();
  }
  /**
   * Plays a standard effect on the group `ref` (`pulse`, `blink`, ...). Named `groupEffect` because `effect`
   * plays an effect on the element itself.
   *
   * @param ref The group's id.
   * @param name One of the six standard effects.
   * @param opts `period` in milliseconds.
   * @returns A function that stops the effect.
   * On a compiled drawing the effect is an animation of the part's opacity.
   * @degrades Reported once on a host that draws no art; nothing plays.
   */
  groupEffect(ref, name, opts = {}) {
    if (this.compiled) return this._effect(ref, name, opts);
    if (!this.native) {
      reportDegraded("feature", "art", "not_implemented");
      return () => void 0;
    }
    let id = null;
    let stopped = false;
    this._art(() => {
      if (!stopped) id = abi.art.effect(this.id, ref, name, { ...opts });
    });
    return () => {
      stopped = true;
      if (id !== null) abi.art.stop(id);
    };
  }
  /**
   * Sets one of a compiled drawing's own states: all its changes at once, over what `part` set, in the order
   * states were set.
   *
   * @param name The state.
   * @param on False clears it instead.
   * @returns This element.
   * @degrades Reported once on a drawing that is not compiled art the host can describe.
   */
  setState(name, on = true) {
    const info = this._doc?.info;
    if (!info) {
      reportDegraded("feature", "art states", "not_implemented");
      return this;
    }
    const i = this._artStates.indexOf(name);
    if (on === false) {
      if (i < 0) return this;
      this._artStates.splice(i, 1);
    } else {
      if (i >= 0) return this;
      if (!info.states?.includes(name)) abi.log("warn", `cairn: the drawing has no state ${name}`);
      this._artStates.push(name);
    }
    this._redraw();
    return this;
  }
  /** Clears a state. */
  clearState(name) {
    return this.setState(name, false);
  }
  /** The states that are set, in the order they were set. */
  states() {
    return [...this._artStates];
  }
  /**
   * Runs one of a compiled drawing's own animations from its start; the host runs it. One that does not repeat
   * stays on its last key until `stop`.
   *
   * @param id The animation.
   * @returns A function that stops it.
   * @degrades Reported once where the host cannot animate.
   */
  play(id) {
    const stop2 = () => {
      this.stop(id);
    };
    const info = this._doc?.info;
    if (!info) {
      reportDegraded("feature", "art animation", "not_implemented");
      return stop2;
    }
    if (!this._own.has(id) && !this._made.has(id) && !info.animations?.some((a) => a.id === id)) {
      abi.log("warn", `cairn: the drawing has no animation ${id}`);
      return stop2;
    }
    this._stopped.delete(id);
    this._playing = [...this._playing.filter((p) => p.id !== id), { id, play: ++this._runs }];
    this._redraw();
    return stop2;
  }
  /**
   * Stops an animation, or with no `id` all of them; what it moved goes back to what it was.
   * @param id The animation.
   * @returns This element.
   */
  stop(id) {
    let changed = false;
    for (const a of this._doc?.info?.animations || []) {
      if (a.start === "load" && (id === void 0 || id === a.id) && !this._stopped.has(a.id)) {
        this._stopped.add(a.id);
        changed = true;
      }
    }
    for (const name of [...this._effects.keys()]) {
      if (id === void 0 || id === name) {
        this._effects.delete(name);
        changed = true;
      }
    }
    if (!this._effects.size) this._stopClock();
    const left = id === void 0 ? [] : this._playing.filter((p) => p.id !== id);
    if (left.length !== this._playing.length) {
      this._playing = left;
      changed = true;
    }
    for (const name of [...this._made.keys()]) {
      if (id === void 0 || id === name) {
        this._made.delete(name);
        this._tweens.delete(name);
        changed = true;
      }
    }
    if (changed) this._redraw();
    for (const name of [...this._waiting.keys()]) {
      if (id === void 0 || id === name) {
        const handles2 = this._waiting.get(name);
        this._waiting.delete(name);
        for (const h of handles2) h._finish();
      }
    }
    return this;
  }
  /**
   * Makes an animation of the drawing, in the form a compiled file declares them. `play`, `run` and `stop` take
   * its id; one with the id of a declared animation takes its place. At most 64 per drawing, with the tweens
   * and effects running, and 256 keys each.
   *
   * @param spec The animation.
   * @returns Its id.
   * @throws {CairnError} `BAD_ART` for what is not one, `LIMIT_EXCEEDED` beyond the limits.
   * @degrades Reported once where the host takes no definitions.
   * @example a.define({ id: "spin", target: "tag:fan", slot: "rotate", keys: [[0, 0], [800, 360]], loop: true });
   */
  define(spec2) {
    const bad2 = (why2) => {
      throw new CairnError("BAD_ART", `animation: ${why2}`);
    };
    if (!spec2 || typeof spec2.id !== "string" || !spec2.id) bad2("it needs an id");
    if (typeof spec2.target !== "string" || typeof spec2.slot !== "string" || !/^[A-Za-z_][A-Za-z0-9_.-]*$/.test(spec2.slot)) bad2("it needs a target and a slot");
    if (!Array.isArray(spec2.keys) || !spec2.keys.length) bad2("it needs keys");
    if (spec2.keys.length > MAX_DEFINED_KEYS) throw new CairnError("LIMIT_EXCEEDED", "more than 256 keys");
    let last = 0;
    const keys = spec2.keys.map((k, i) => {
      const t = Array.isArray(k) ? k[0] : NaN;
      const v = Array.isArray(k) ? k[1] : null;
      if (!(typeof t === "number" && t >= last && t <= 36e5) || !(v === void 0 || ["number", "string", "boolean"].includes(typeof v))) bad2(`key ${i} is not [milliseconds, value] in time order`);
      last = t;
      return v === void 0 ? [t] : [t, v];
    });
    if (spec2.ease !== void 0) easeFn(spec2.ease);
    if (!this._takes()) {
      reportDegraded("feature", "art animation", "not_implemented");
      return spec2.id;
    }
    if (!this._own.has(spec2.id)) this._room();
    this._own.set(spec2.id, { id: spec2.id, target: spec2.target, slot: spec2.slot, keys, ease: spec2.ease, loop: !!(spec2.loop || spec2.repeat), start: spec2.start });
    if (spec2.start === "load") this.play(spec2.id);
    else this._redraw();
    return spec2.id;
  }
  /** Removes an animation made with `define`. */
  undefine(id) {
    if (this._own.has(id)) {
      this.stop(id);
      this._own.delete(id);
      this._redraw();
    }
    return this;
  }
  _takes() {
    return this.compiled && this._doc?.info?.define === true;
  }
  _room() {
    if (this._own.size + this._made.size + this._effects.size >= MAX_DEFINED) throw new CairnError("LIMIT_EXCEEDED", "more than 64 animations on one drawing");
  }
  /** Plays `id` and finishes `h` when it has played through (a repeating one: when stopped). @internal */
  _run(id, h) {
    const own = this._own.get(id);
    const declared = this._doc?.info?.animations?.find((a) => a.id === id);
    this.play(id);
    if (!own && !declared) return h._finish();
    const list = this._waiting.get(id) || [];
    list.push(h);
    this._waiting.set(id, list);
    h._stopper = () => {
      this.stop(id);
    };
    if (own ? own.loop : declared.repeat) return;
    const ms = own ? own.keys[own.keys.length - 1][0] : declared.duration || 0;
    abi.timer.after(ms, () => {
      const waiting = this._waiting.get(id);
      const i = waiting ? waiting.indexOf(h) : -1;
      if (i >= 0) {
        waiting.splice(i, 1);
        h._finish();
      }
    });
  }
  /** Runs an animation and says when it is over: `play` as a handle, for `sequence` and `parallel`. */
  run(id, opts = {}) {
    return play(this, id, opts);
  }
  /**
   * A part of the drawing (a group's id, or `tag:<name>`) as something to animate: it takes `animate` and
   * `effect` as an element does, and `cairn.anim.tween` and `cairn.anim.effect`.
   *
   * @example a.target("needle").animate({ rotate: 90 }, { ms: 600, ease: "outBack" });
   */
  target(ref) {
    const art2 = this;
    const t = {
      ref,
      id: `${art2.id}/${ref}`,
      animate: (to, opts = {}) => tween(t, to, opts),
      effect: (name, opts = {}) => effect(t, name, opts),
      _artTween: (to, opts, h) => art2._tween(ref, to, opts, h),
      _artEffect: (name, opts, h) => {
        const stop2 = art2.groupEffect(ref, name, opts);
        h._stopper = () => stop2();
        if (!art2.compiled && !art2.native) return h._finish();
        if (opts.ms) abi.timer.after(opts.ms, () => h.stop());
      },
      _tweenFallback: (to) => {
        art2.part(ref, to);
      }
    };
    return t;
  }
  /**
   * A tween of a part: each slot an animation from where it is to its new value, run by the host. One timer ends
   * it and leaves the part there.
   * @internal
   */
  _tween(ref, to, opts, h) {
    const ms = opts.ms ?? 200;
    const delay = Math.max(0, Math.min(6e4, Number(opts.delay) || 0));
    const loop = Math.floor(Number(opts.loop) || 0);
    if (loop > MAX_LOOPS) throw new CairnError("LIMIT_EXCEEDED", "tween loop is at most 50, or -1 for ever");
    if (!this._takes()) {
      if (this.compiled) reportDegraded("feature", "art animation", "not_implemented");
      this.part(ref, to);
      return h._finish();
    }
    const info = this._doc.info;
    if (!(ref.startsWith("tag:") ? info.tags?.includes(ref.slice(4)) : info.ids?.includes(ref))) {
      note("EFFECT_NO_TARGET", ref);
      return h._finish();
    }
    const slots = Object.keys(to).sort();
    let left = slots.length;
    const waiter = () => {
      if (--left === 0) h._finish();
    };
    const mine = [];
    let total = 0;
    for (const slot2 of slots) {
      const id = `cairn-tween:${ref}:${slot2}`;
      const old = this._tweens.get(id);
      if (old) {
        if (old.to !== void 0) this.part(old.ref, { [old.slot]: old.to });
        this.stop(id);
      }
      this._room();
      const keys = [[0]];
      let t = delay;
      if (t > 0) keys.push([t]);
      const passes = loop < 0 ? opts.yoyo ? 2 : 1 : loop + 1;
      let there = false;
      for (let pass2 = 1; pass2 <= passes; pass2++) {
        const back = !!opts.yoyo && pass2 % 2 === 0;
        if (pass2 > 1 && !opts.yoyo) keys.push([t]);
        t += ms;
        keys.push(back ? [t] : [t, to[slot2]]);
        there = !back;
      }
      total = t;
      this._made.set(id, { id, target: ref, slot: slot2, keys, ease: opts.ease, loop: loop < 0 });
      this._tweens.set(id, { ref, slot: slot2, to: there ? to[slot2] : void 0, waiter });
      this._waiting.set(id, [{ _finish: waiter }]);
      mine.push(id);
      this.play(id);
    }
    const running = (id) => this._tweens.get(id)?.waiter === waiter;
    h._stopper = (s) => {
      if (s?.finish) this.part(ref, to);
      for (const id of mine) if (running(id)) this.stop(id);
    };
    if (loop >= 0) {
      abi.timer.after(total, () => {
        for (const id of mine) {
          if (!running(id)) continue;
          const tw = this._tweens.get(id);
          if (tw.to !== void 0) this.part(tw.ref, { [tw.slot]: tw.to });
          this.stop(id);
        }
      });
    }
  }
  /** Adds the drawing to a container. */
  show(target2) {
    target2.add(this);
    return this;
  }
  /** With a child, removes that child; with none, removes the drawing itself. */
  remove(child) {
    if (child === void 0) {
      this.dispose();
      return this;
    }
    return super.remove(child);
  }
};
function load(source, opts = {}) {
  const { read, ...props } = opts;
  let text2 = typeof source === "string" ? source : JSON.stringify(source);
  const isPath = !/^\s*\{/.test(text2);
  if (isPath && nativeArt()) return new ArtElement({ ...props, src: text2 });
  if (!abi.mudart) {
    reportDegraded("feature", "art", "not_implemented");
    return new ArtElement(props);
  }
  let doc;
  try {
    if (isPath && read) text2 = read(text2);
    doc = readArt(text2);
  } catch (e) {
    throw new CairnError("BAD_ART", String(e?.message ?? e));
  }
  return new ArtElement({ ...props, doc });
}
function show(source, target2, opts = {}) {
  return (source instanceof ArtElement ? source : load(source, opts)).show(target2);
}
var mudart = { load, show };

// src/xml.ts
var MAX_XML_CHARS = 2 * 1024 * 1024;
var MAX_XML_DEPTH = 64;
var XmlError = class extends CairnError {
  /**
   * @param msg What is wrong.
   * @param line The line.
   * @param col The column.
   */
  constructor(msg, line2, col) {
    super("BAD_XML", `xml: line ${line2}, column ${col}: ${msg}`);
    /** The line, from 1. */
    __publicField(this, "line");
    /** The column in UTF-8 bytes, from 1. */
    __publicField(this, "col");
    this.line = line2;
    this.col = col;
  }
};
function utf8Bytes(text2, a, b) {
  let n = 0;
  for (let i = a; i < b; i++) {
    const c = text2.charCodeAt(i);
    if (c < 128) n += 1;
    else if (c < 2048) n += 2;
    else if (c >= 55296 && c <= 56319 && i + 1 < b) {
      n += 4;
      i++;
    } else n += 3;
  }
  return n;
}
function fail(text2, pos, msg) {
  const end = Math.min(pos, text2.length);
  let line2 = 1;
  let ls = text2.charCodeAt(0) === 65279 ? 1 : 0;
  for (let i = text2.indexOf("\n"); i !== -1 && i < end; i = text2.indexOf("\n", i + 1)) {
    line2++;
    ls = i + 1;
  }
  throw new XmlError(msg, line2, utf8Bytes(text2, ls, end) + 1);
}
var NAME_START = new Uint8Array(128);
var NAME_CHAR = new Uint8Array(128);
for (let c = 65; c <= 90; c++) NAME_START[c] = NAME_START[c + 32] = 1;
NAME_START[95] = NAME_START[58] = 1;
for (let c = 0; c < 128; c++) NAME_CHAR[c] = NAME_START[c];
for (let c = 48; c <= 57; c++) NAME_CHAR[c] = 1;
NAME_CHAR[45] = NAME_CHAR[46] = 1;
var isSpace = (c) => c === 32 || c === 9 || c === 10 || c === 13;
function decode(text2, raw3, pos) {
  let out = "";
  let from2 = 0;
  for (let i = raw3.indexOf("&"); i !== -1; i = raw3.indexOf("&", from2)) {
    out += raw3.slice(from2, i);
    const semi = raw3.indexOf(";", i + 1);
    if (semi === -1) fail(text2, pos + i, "an entity has no ';'");
    const name = raw3.slice(i + 1, semi);
    if (name === "lt") out += "<";
    else if (name === "gt") out += ">";
    else if (name === "amp") out += "&";
    else if (name === "quot") out += '"';
    else if (name === "apos") out += "'";
    else if (name.charCodeAt(0) === 35) {
      const hex = name.charCodeAt(1) === 120;
      const digits = hex ? name.slice(2) : name.slice(1);
      let code = 0;
      let ok = digits.length > 0 && digits.length <= 8;
      for (let k = 0; ok && k < digits.length; k++) {
        const d = digits.charCodeAt(k);
        let v = -1;
        if (d >= 48 && d <= 57) v = d - 48;
        else if (hex && d >= 97 && d <= 102) v = d - 87;
        else if (hex && d >= 65 && d <= 70) v = d - 55;
        if (v < 0) ok = false;
        else code = code * (hex ? 16 : 10) + v;
      }
      if (!ok || code === 0 || code > 1114111 || code >= 55296 && code <= 57343) fail(text2, pos + i, "a character reference is not valid");
      out += String.fromCodePoint(code);
    } else fail(text2, pos + i, `unknown entity &${name};`);
    from2 = semi + 1;
  }
  out += from2 === 0 ? raw3 : raw3.slice(from2);
  return norm(out);
}
function norm(s) {
  return s.indexOf("\r") === -1 ? s : s.split("\r\n").join("\n").split("\r").join("\n");
}
var XmlScanner = class {
  // index of the next "\n" at or after tp; -1: none
  /** @param text The XML text. */
  constructor(text2) {
    __publicField(this, "text", text2);
    __publicField(this, "i", 0);
    __publicField(this, "stack", []);
    __publicField(this, "root", null);
    __publicField(this, "count", 0);
    // the line/column tracker: how far it has counted, the current line, and the bytes since the line began
    __publicField(this, "tp", 0);
    __publicField(this, "tline", 1);
    __publicField(this, "tcol", 0);
    __publicField(this, "nl", -2);
    if (text2.length > MAX_XML_CHARS) fail(text2, 0, `the XML is longer than ${MAX_XML_CHARS} characters`);
    if (text2.charCodeAt(0) === 65279) this.i = this.tp = 1;
  }
  /** True when the whole text has been read. */
  get done() {
    return this.root !== null && this.stack.length === 0 && this.i >= this.text.length;
  }
  /** The root element, once `done`. */
  result() {
    if (!this.done || !this.root) fail(this.text, this.i, "the XML has not been read to its end");
    return this.root;
  }
  /** Moves the tracker to p (never backwards) and returns the 1-based column in UTF-8 bytes; `tline` is the line. */
  track(p) {
    const t = this.text;
    if (this.nl === -2) this.nl = t.indexOf("\n");
    while (this.nl !== -1 && this.nl < p) {
      this.tline++;
      this.tp = this.nl + 1;
      this.tcol = 0;
      this.nl = t.indexOf("\n", this.tp);
    }
    if (p > this.tp) {
      this.tcol += utf8Bytes(t, this.tp, p);
      this.tp = p;
    }
    return this.tcol + 1;
  }
  name() {
    const t = this.text;
    const start = this.i;
    let i = start;
    const c0 = t.charCodeAt(i);
    if (!(c0 > 127 || NAME_START[c0] === 1)) fail(t, i, "a name was expected");
    i++;
    for (; ; ) {
      const c = t.charCodeAt(i);
      if (c > 127 || NAME_CHAR[c] === 1) i++;
      else break;
    }
    this.i = i;
    return t.slice(start, i);
  }
  skipSpace() {
    const t = this.text;
    let i = this.i;
    while (isSpace(t.charCodeAt(i))) i++;
    this.i = i;
  }
  addText(s) {
    const el = this.stack[this.stack.length - 1];
    const last = el.children[el.children.length - 1];
    if (last && "text" in last && !("name" in last)) last.text += s;
    else el.children.push({ text: s });
    el.text += s;
  }
  /** Reads until `budgetMs` has passed (0: no limit) or the text ends. Returns true when finished. */
  run(budgetMs = 0) {
    const t = this.text;
    const n = t.length;
    const deadline = budgetMs > 0 ? Date.now() + budgetMs : 0;
    while (this.i < n) {
      if (deadline && (++this.count & 127) === 0 && Date.now() > deadline) return false;
      const lt = t.indexOf("<", this.i);
      if (lt === -1) {
        if (this.stack.length) fail(t, n, `the element <${this.stack[this.stack.length - 1].name}> is not closed`);
        if (this.root === null) fail(t, n, "there is no root element");
        for (let k = this.i; k < n; k++) if (!isSpace(t.charCodeAt(k))) fail(t, k, "text after the root element");
        this.i = n;
        break;
      }
      if (lt > this.i) {
        const seg = t.slice(this.i, lt);
        if (this.stack.length === 0) {
          for (let k = 0; k < seg.length; k++) if (!isSpace(seg.charCodeAt(k))) fail(t, this.i + k, this.root ? "text after the root element" : "text before the root element");
        } else this.addText(seg.indexOf("&") !== -1 ? decode(t, seg, this.i) : norm(seg));
        this.i = lt;
      }
      const c1 = t.charCodeAt(lt + 1);
      if (c1 === 33) {
        if (t.startsWith("<!--", lt)) {
          const end = t.indexOf("-->", lt + 4);
          if (end === -1) fail(t, lt, "a comment is not closed");
          this.i = end + 3;
        } else if (t.startsWith("<![CDATA[", lt)) {
          if (this.stack.length === 0) fail(t, lt, "CDATA outside the root element");
          const end = t.indexOf("]]>", lt + 9);
          if (end === -1) fail(t, lt, "a CDATA section is not closed");
          this.addText(norm(t.slice(lt + 9, end)));
          this.i = end + 3;
        } else fail(t, lt, "a DTD or other <! declaration is not allowed");
      } else if (c1 === 63) {
        const end = t.indexOf("?>", lt + 2);
        if (end === -1) fail(t, lt, "a processing instruction is not closed");
        this.i = end + 2;
      } else if (c1 === 47) {
        this.i = lt + 2;
        const nm = this.name();
        this.skipSpace();
        if (t.charCodeAt(this.i) !== 62) fail(t, this.i, "'>' was expected");
        this.i++;
        const open = this.stack.pop();
        if (!open) fail(t, lt, "an end tag has no start tag");
        if (open.name !== nm) fail(t, lt, `the end tag </${nm}> does not match <${open.name}>`);
      } else {
        if (this.stack.length === 0 && this.root !== null) fail(t, lt, "more than one root element");
        if (this.stack.length >= MAX_XML_DEPTH) fail(t, lt, `elements are nested deeper than ${MAX_XML_DEPTH}`);
        const col = this.track(lt);
        const line2 = this.tline;
        this.i = lt + 1;
        const el = { name: this.name(), attrs: {}, attrOrder: [], children: [], text: "", line: line2, col };
        let selfClosed = false;
        for (; ; ) {
          const before = this.i;
          this.skipSpace();
          const c = t.charCodeAt(this.i);
          if (c === 62) {
            this.i++;
            break;
          }
          if (c === 47) {
            if (t.charCodeAt(this.i + 1) !== 62) fail(t, this.i, "'>' was expected after '/'");
            this.i += 2;
            selfClosed = true;
            break;
          }
          if (this.i === before) fail(t, this.i, "a space was expected between attributes");
          if (this.i >= n) fail(t, n, "a start tag is not closed");
          const apos = this.i;
          const aname = this.name();
          if (aname === "__proto__") fail(t, apos, "the attribute name __proto__ is reserved");
          if (Object.prototype.hasOwnProperty.call(el.attrs, aname)) fail(t, apos, `the attribute ${aname} is repeated`);
          this.skipSpace();
          if (t.charCodeAt(this.i) !== 61) fail(t, this.i, `'=' was expected after the attribute ${aname}`);
          this.i++;
          this.skipSpace();
          const q = t.charCodeAt(this.i);
          if (q !== 34 && q !== 39) fail(t, this.i, `the value of ${aname} must be in quotes`);
          const end = t.indexOf(q === 34 ? '"' : "'", this.i + 1);
          if (end === -1) fail(t, this.i, `the value of ${aname} is not closed`);
          const rawv = t.slice(this.i + 1, end);
          const bad2 = rawv.indexOf("<");
          if (bad2 !== -1) fail(t, this.i + 1 + bad2, "'<' is not allowed in an attribute value");
          el.attrs[aname] = rawv.indexOf("&") === -1 ? norm(rawv) : decode(t, rawv, this.i + 1);
          el.attrOrder.push(aname);
          this.i = end + 1;
        }
        if (this.stack.length) this.stack[this.stack.length - 1].children.push(el);
        else this.root = el;
        if (!selfClosed) this.stack.push(el);
      }
    }
    if (this.i >= n && this.stack.length) fail(t, n, `the element <${this.stack[this.stack.length - 1].name}> is not closed`);
    if (this.i >= n && this.root === null) fail(t, n, "there is no root element");
    return true;
  }
};
function parseScript(text2) {
  const s = new XmlScanner(text2);
  s.run(0);
  return s.result();
}
function parse(text2) {
  if (abi.xml) {
    let r;
    try {
      r = abi.xml.parse(text2);
    } catch (e) {
      throw new XmlError(String(e && e.message ? e.message : e), e && e.line || 1, e && e.col || 1);
    }
    if (r && typeof r.name === "string" && r.attrs && Array.isArray(r.children)) return r;
    throw new XmlError("the host's XML parser returned an unknown shape", 1, 1);
  }
  return parseScript(text2);
}
var xml = { parse, parseScript, XmlError, MAX_XML_CHARS, MAX_XML_DEPTH };

// src/layoutxml.ts
function local(name) {
  const c = name.indexOf(":");
  if (c === -1 || c === 0 || c === name.length - 1 || name.indexOf(":", c + 1) !== -1) return name;
  return name.slice(c + 1);
}
function view(d) {
  const el = { name: local(d.name), attrs: [], children: [] };
  for (const k of d.attrOrder) el.attrs.push([local(k), d.attrs[k]]);
  for (const c of d.children) if (c.name !== void 0) el.children.push(view(c));
  return el;
}
function fnv1a(text2) {
  let h = 2166136261;
  const mix = (b) => {
    h = (h ^ b) >>> 0;
    h = (h * 16777619 & 4294967295) >>> 0 === 0 ? 0 : h + (h << 1) + (h << 4) + (h << 7) + (h << 8) + (h << 24) >>> 0;
  };
  for (let i = 0; i < text2.length; i++) {
    let c = text2.charCodeAt(i);
    if (c >= 55296 && c <= 56319 && i + 1 < text2.length) {
      const d = text2.charCodeAt(i + 1);
      if (d >= 56320 && d <= 57343) {
        c = 65536 + (c - 55296 << 10) + (d - 56320);
        i++;
      }
    }
    if (c < 128) mix(c);
    else if (c < 2048) {
      mix(192 | c >> 6);
      mix(128 | c & 63);
    } else if (c < 65536) {
      mix(224 | c >> 12);
      mix(128 | c >> 6 & 63);
      mix(128 | c & 63);
    } else {
      mix(240 | c >> 18);
      mix(128 | c >> 12 & 63);
      mix(128 | c >> 6 & 63);
      mix(128 | c & 63);
    }
  }
  return ("00000000" + h.toString(16)).slice(-8);
}
var isIdStart = (c) => c >= 65 && c <= 90 || c >= 97 && c <= 122 || c === 95 || c === 36;
var isIdChar = (c) => isIdStart(c) || c >= 48 && c <= 57;
var isWord = (c) => c >= 65 && c <= 90 || c >= 97 && c <= 122 || c === 95 || c >= 48 && c <= 57;
function trim(s) {
  return s.trim();
}
var FILTER_DEC = /^%\.[0-6]f$/;
var FILTER_SI = /^si:[A-Za-z/]{1,8}$/;
function validFilter(f) {
  if (f.startsWith("map:")) return f.slice(4).split(",").every((p) => /^[^=|{}]*=[^=|{}]*$/.test(p));
  return f === "upper" || f === "lower" || f === "%d" || FILTER_DEC.test(f) || FILTER_SI.test(f) || f.startsWith("default:");
}
function parseTemplate(s) {
  const segs = [];
  while (s.length > 0) {
    const i = s.indexOf("{@");
    if (i < 0) {
      segs.push({ lit: s });
      break;
    }
    const j = s.slice(i).indexOf("}");
    if (j < 0) {
      segs.push({ lit: s });
      break;
    }
    if (i > 0) segs.push({ lit: s.slice(0, i) });
    const body = s.slice(i + 2, i + j);
    s = s.slice(i + j + 1);
    const parts = body.split("|");
    const colon = parts[0].indexOf(":");
    const pkg2 = colon < 0 ? "" : parts[0].slice(0, colon);
    if (colon < 0 || pkg2 === "") {
      segs.push({ lit: "{@" + body + "}" });
      continue;
    }
    const filters = [];
    for (const f of parts.slice(1)) {
      if (!validFilter(f)) return null;
      filters.push(f);
    }
    segs.push({ pkg: pkg2, path: parts[0].slice(colon + 1), filters });
  }
  return segs;
}
var bindOf = (g) => {
  const v = { bind: { pkg: g.pkg, path: g.path } };
  if (g.filters.length) v.filters = g.filters;
  return v;
};
function parseValue(s) {
  const t = trim(s);
  const n = t.length;
  if (n >= 4 && t.charCodeAt(0) === 123 && t.charCodeAt(n - 1) === 125) {
    const inner = t.slice(1, n - 1);
    if (inner.charCodeAt(0) === 64) {
      const colon = inner.indexOf(":");
      if (colon > 1 && inner.indexOf("}") === -1 && inner.indexOf("|") === -1) return { bind: { pkg: inner.slice(1, colon), path: inner.slice(colon + 1) } };
    } else if (inner.startsWith("fn:")) {
      const id = inner.slice(3);
      let ok = id.length > 0 && isIdStart(id.charCodeAt(0));
      for (let k = 1; ok && k < id.length; k++) if (!isIdChar(id.charCodeAt(k))) ok = false;
      if (ok) return { fn: id };
    }
  }
  if (t.indexOf("{@") >= 0) {
    const segs = parseTemplate(t);
    if (segs) {
      if (segs.length === 1 && "pkg" in segs[0]) return bindOf(segs[0]);
      return { tpl: segs.map((g) => "pkg" in g ? bindOf(g) : g.lit) };
    }
  }
  if (n >= 4 && t.charCodeAt(0) === 123 && t.charCodeAt(n - 1) === 125) {
    const inner = t.slice(1, n - 1);
    if (inner.startsWith("$event.")) {
      const path = inner.slice(7);
      let ok = path.length > 0;
      for (let k = 0; ok && k < path.length; k++) {
        const c = path.charCodeAt(k);
        if (!isWord(c) && c !== 46) ok = false;
      }
      if (ok) return { event: path };
    }
  }
  if (n > 1 && t.charCodeAt(0) === 64) {
    if (t.startsWith("@color.")) return { token: t.slice(1) };
    let plain = true;
    for (let k = 0; k < n; k++) {
      const c = t.charCodeAt(k);
      if (c === 32 || c === 123 || c === 125 || c === 58) {
        plain = false;
        break;
      }
    }
    if (plain) return { token: t.slice(1) };
  }
  return s;
}
function parseDefValue(s) {
  const t = trim(s);
  const n = t.length;
  if (n > 7 && t.charCodeAt(0) === 123 && t.charCodeAt(n - 1) === 125) {
    const inner = t.slice(1, n - 1);
    const kind = inner.startsWith("@prop:") ? "prop" : inner.startsWith("@row:") ? "row" : "";
    if (kind && inner.indexOf("}") === -1 && inner.indexOf("{") === -1) {
      const [field, ...filters] = inner.slice(kind.length + 2).split("|");
      if (!filters.every(validFilter)) return s;
      const out = { [kind]: field };
      if (filters.length) out.filters = filters;
      if (field !== "") return out;
    }
  }
  const v = parseValue(s);
  const own = (x) => !!x && typeof x === "object" && !!x.bind && (x.bind.pkg === "row" || x.bind.pkg === "prop");
  if (typeof v === "object" && (own(v) || (v.tpl || []).some(own))) return s;
  return v;
}
function actionValue(s) {
  const p = parseValue(s);
  const row = (x) => !!x && typeof x === "object" && !!x.bind && x.bind.pkg === "row";
  if (typeof p === "object" && (row(p) || (p.tpl || []).some(row))) return s;
  return p;
}
function isValueObject(v) {
  return v !== null && typeof v === "object" && !Array.isArray(v);
}
function walkArgs(v) {
  if (typeof v === "string") {
    const p = actionValue(v);
    return typeof p === "string" ? v : p;
  }
  if (Array.isArray(v)) return v.map(walkArgs);
  if (isValueObject(v)) {
    const out = {};
    for (const k of Object.keys(v)) out[k] = walkArgs(v[k]);
    return out;
  }
  return v;
}
function compileArgs(raw3) {
  const t = trim(raw3);
  if (t === "") return void 0;
  const whole = actionValue(t);
  if (typeof whole !== "string" && (whole.fn !== void 0 || whole.bind && !whole.filters)) return whole;
  let j;
  try {
    j = JSON.parse(t);
  } catch {
    return { error: "args are not valid JSON", raw: t };
  }
  return walkArgs(j);
}
function attr(e, name) {
  for (const a of e.attrs) if (a[0] === name) return a[1];
  return "";
}
function intAttr(e, name) {
  const v = attr(e, name);
  if (v === "") return 0;
  let i = 0;
  if (v.charCodeAt(0) === 43 || v.charCodeAt(0) === 45) i = 1;
  if (i >= v.length) return 0;
  for (let k = i; k < v.length; k++) {
    const c = v.charCodeAt(k);
    if (c < 48 || c > 57) return 0;
  }
  const n = Number(v);
  return Number.isSafeInteger(n) ? n : 0;
}
function fields(s) {
  const out = [];
  let cur = "";
  for (const ch of s) {
    const c = ch.codePointAt(0);
    const sp = c >= 9 && c <= 13 || c === 32 || c === 133 || c === 160 || c === 5760 || c >= 8192 && c <= 8202 || c === 8232 || c === 8233 || c === 8239 || c === 8287 || c === 12288;
    if (sp) {
      if (cur !== "") out.push(cur);
      cur = "";
    } else cur += ch;
  }
  if (cur !== "") out.push(cur);
  return out;
}
function val(s) {
  return s === "" ? void 0 : parseValue(s);
}
function action(e) {
  const a = { event: attr(e, "event") };
  const cmd = attr(e, "cmd");
  if (cmd !== "") a.cmd = cmd;
  const args = compileArgs(attr(e, "args"));
  if (args !== void 0) a.args = args;
  const set = attr(e, "set");
  if (set !== "") a.set = set;
  const to = attr(e, "to");
  if (to !== "") a.to = actionValue(to);
  const show2 = attr(e, "show");
  if (show2 !== "") a.show = actionValue(show2);
  const emit = attr(e, "emit");
  if (emit !== "") a.emit = emit;
  const sound = attr(e, "sound");
  if (sound !== "") a.sound = sound;
  return a;
}
var has = (e, name) => e.attrs.some((a) => a[0] === name);
var plainNumber = (s) => /^-?\d+$/.test(s) || /^-?\d*\.\d+$/.test(s) ? Number(s) : s;
function propList(s) {
  const out = {};
  for (const item of s.split(",")) {
    const c = item.indexOf(":");
    const k = c < 0 ? "" : item.slice(0, c).trim();
    if (k !== "") out[k] = plainNumber(item.slice(c + 1).trim());
  }
  return Object.keys(out).length ? out : void 0;
}
function condition(a, into) {
  const when = val(attr(a, "when"));
  if (when !== void 0) into.when = when;
  const whenIn = fields(attr(a, "when-in"));
  if (whenIn.length) into.whenIn = whenIn;
  return into;
}
function hit(e) {
  const h = { ref: attr(e, "ref") };
  const value = attr(e, "value");
  if (value !== "") h.value = value;
  const key = attr(e, "key");
  if (key !== "") h.key = key;
  const hover = val(attr(e, "hover-fill"));
  if (hover !== void 0) h.hoverFill = hover;
  const down = attr(e, "down-scale");
  if (down !== "") h.downScale = down;
  const name = attr(e, "accessible-name");
  if (name !== "") h.name = name;
  const on = [];
  for (const ch of e.children) if (ch.name === "on") on.push(action(ch));
  if (on.length) h.on = on;
  return h;
}
var STATE_OWN = /* @__PURE__ */ new Set(["ref", "on", "ms", "ease", "delay", "xmlns"]);
var COLLECT = {
  hit: ["hits", hit],
  "svg-part": ["parts", (n) => {
    const p = { ref: attr(n, "ref") };
    const fill = val(attr(n, "fill"));
    if (fill !== void 0) p.fill = fill;
    const stroke = val(attr(n, "stroke"));
    if (stroke !== void 0) p.stroke = stroke;
    return p;
  }],
  animate: ["animate", (a) => {
    const an = condition(a, { ref: attr(a, "ref"), effect: attr(a, "effect") });
    const period = intAttr(a, "period");
    if (period !== 0) an.period = period;
    const on = attr(a, "on");
    if (on !== "") an.on = on;
    const dur = intAttr(a, "for");
    if (dur !== 0) an.for = dur;
    return an;
  }],
  transition: ["transitions", (e) => {
    const t = { ref: attr(e, "ref") };
    for (const k of ["id", "after", "on", "ease"]) if (attr(e, k) !== "") t[k] = attr(e, k);
    const to = propList(attr(e, "to"));
    if (to) t.to = to;
    const from2 = propList(attr(e, "from"));
    if (from2) t.from = from2;
    for (const k of ["ms", "delay", "loop"]) if (has(e, k)) t[k] = intAttr(e, k);
    if (has(e, "yoyo")) t.yoyo = attr(e, "yoyo") === "true" || attr(e, "yoyo") === "1";
    if (attr(e, "on-finish") !== "") t.onFinish = attr(e, "on-finish");
    return t;
  }],
  state: ["states", (e) => {
    const t = { ref: attr(e, "ref"), on: attr(e, "on"), set: {} };
    for (const a of e.attrs) if (!STATE_OWN.has(a[0])) t.set[a[0]] = plainNumber(a[1]);
    if (attr(e, "ease") !== "") t.ease = attr(e, "ease");
    for (const k of ["ms", "delay"]) if (has(e, k)) t[k] = intAttr(e, k);
    return t;
  }],
  "art-state": ["artStates", (e) => condition(e, { name: attr(e, "name") })],
  play: ["plays", (e) => condition(e, { animation: attr(e, "animation") })]
};
var COLLECTED = ["parts", "hits", "animate", "transitions", "states", "artStates", "plays"];
var SKIP = /* @__PURE__ */ new Set(["on", "tokens", "token", "panels", "panel", "art", "column"]);
var newLists = () => Object.fromEntries(COLLECTED.map((k) => [k, []]));
var isCollected = (name) => Object.prototype.hasOwnProperty.call(COLLECT, name);
function collect(e, lists) {
  if (!isCollected(e.name)) return false;
  const [list, make2] = COLLECT[e.name];
  lists[list].push(make2(e));
  return true;
}
function node(e, lists) {
  if (collect(e, lists)) return null;
  if (SKIP.has(e.name)) {
    if (e.name === "art") for (const ch of e.children) collect(ch, lists);
    return null;
  }
  const c = { w: e.name };
  const id = attr(e, "id");
  if (id !== "") c.id = id;
  const anchor = attr(e, "anchor");
  if (anchor !== "") c.anchor = anchor;
  const raw3 = {};
  let nraw = 0;
  for (const a of e.attrs) {
    if (a[0] === "id" || a[0] === "anchor" || a[0] === "xmlns") continue;
    if (!(a[0] in raw3)) nraw++;
    raw3[a[0]] = a[1];
  }
  if (nraw > 0) {
    const props = {};
    for (const k of Object.keys(raw3)) props[k] = parseValue(raw3[k]);
    c.props = props;
  }
  const cols = [];
  const on = [];
  const kids = [];
  for (const ch of e.children) {
    if (ch.name === "column") cols.push({ key: attr(ch, "key"), title: attr(ch, "title") });
    else if (ch.name === "on") on.push(action(ch));
    else {
      const k = node(ch, lists);
      if (k) kids.push(k);
    }
  }
  if (cols.length) c.columns = cols;
  if (on.length) c.on = on;
  if (kids.length) c.children = kids;
  return c;
}
function compileLayoutXML(root, source = "", fnv = "") {
  if (root.name !== "layout") throw new CairnError("BAD_LAYOUT", `${source || "layout"}: root is not <layout>`);
  const out = { format: 1, kind: "layout", id: attr(root, "id"), version: attr(root, "version"), source };
  if (fnv !== "") out.sourceFnv = fnv;
  let art2 = "";
  let tokens = null;
  let palettes = null;
  const lists = newLists();
  const screens3 = [];
  for (const c of root.children) {
    if (c.name === "art") {
      art2 = attr(c, "src");
      for (const ch of c.children) collect(ch, lists);
    } else if (c.name === "palettes") {
      const sets = {};
      const edge = /* @__PURE__ */ new Set();
      for (const ps of c.children) {
        if (ps.name !== "palette") continue;
        const set = {};
        for (const t of ps.children) {
          if (t.name !== "token") continue;
          set[attr(t, "name")] = attr(t, "value");
          if (attr(t, "edge") === "true") edge.add(attr(t, "name"));
        }
        sets[attr(ps, "for")] = set;
      }
      const by = parseValue(attr(c, "by"));
      palettes = { by: typeof by !== "string" && by.bind ? by.bind : null, default: attr(c, "default"), sets };
      if (edge.size) palettes.edge = [...edge].sort();
    } else if (c.name === "tokens") {
      if (!tokens) tokens = {};
      for (const t of c.children) if (t.name === "token") tokens[attr(t, "name")] = attr(t, "value");
    } else if (c.name === "screen") {
      const s = { id: attr(c, "id") };
      const title = attr(c, "title");
      if (title !== "") s.title = title;
      if (attr(c, "textport") === "none") s.textport = "none";
      const rootNodes = [];
      for (const n of c.children) {
        const k = node(n, lists);
        if (k) rootNodes.push(k);
      }
      s.root = rootNodes;
      screens3.push(s);
    } else collect(c, lists);
  }
  if (art2 !== "") out.art = art2;
  if (tokens && Object.keys(tokens).length) out.tokens = tokens;
  if (palettes) out.palettes = palettes;
  for (const k of COLLECTED) if (lists[k].length) out[k] = lists[k];
  out.screens = screens3;
  return out;
}
function parseXML(text2, opts = {}) {
  return fromDOM(parse(text2), opts.source || "", fnv1a(text2));
}
function fromDOM(dom, source = "", fnv = "") {
  return compileLayoutXML(view(dom), source, fnv);
}
function parseXMLChunked(text2, budgetMs = 10, opts = {}) {
  const reader = new XmlScanner(text2);
  let compiled = null;
  const handle = {
    get done() {
      return compiled !== null;
    },
    step(ms) {
      if (compiled) return true;
      if (reader.run(ms || budgetMs)) compiled = fromDOM(reader.result(), opts.source || "", fnv1a(text2));
      return compiled !== null;
    },
    result() {
      if (!compiled) throw new CairnError("BAD_LAYOUT", "the parse has not finished");
      return compiled;
    }
  };
  return handle;
}
function defPart(e) {
  const attrs = {};
  let ref = "";
  for (const a of e.attrs) {
    if (a[0] === "ref") ref = a[1];
    else attrs[a[0]] = parseDefValue(a[1]);
  }
  const p = { attrs };
  if (ref !== "") p.ref = ref;
  return p;
}
function parseWidgetDefsXML(text2, opts = {}) {
  const root = view(parse(text2));
  if (root.name !== "widget-defs") throw new CairnError("BAD_LAYOUT", "root is not <widget-defs>");
  const byId = /* @__PURE__ */ new Map();
  for (const d of root.children) {
    if (d.name !== "widget-def") continue;
    const def = { id: attr(d, "id") };
    const fb = attr(d, "fallback");
    if (fb !== "") def.fallback = fb;
    let artSrc = "";
    for (const c of d.children) if (c.name === "art") {
      artSrc = attr(c, "src");
      break;
    }
    def.art = artSrc;
    const props = [];
    const parts = [];
    const hits = [];
    const repeats = [];
    for (const c of d.children) {
      if (c.name === "prop") {
        const p = { name: attr(c, "name") };
        const dv = attr(c, "default");
        if (dv !== "") p.default = dv;
        props.push(p);
      } else if (c.name === "part") parts.push(defPart(c));
      else if (c.name === "hit") hits.push(hit(c));
      else if (c.name === "repeat") {
        const r = { ref: attr(c, "ref"), rows: parseDefValue(attr(c, "rows")) };
        for (const [from2, to] of [["step-x", "stepX"], ["step-y", "stepY"]]) {
          const n = Number(attr(c, from2));
          if (attr(c, from2) !== "" && Number.isFinite(n)) r[to] = n;
        }
        const rp = [];
        const on = [];
        for (const rc of c.children) {
          if (rc.name === "part") rp.push(defPart(rc));
          else if (rc.name === "on") on.push(action(rc));
        }
        if (rp.length) r.parts = rp;
        if (on.length) r.on = on;
        repeats.push(r);
      }
    }
    if (props.length) def.props = props;
    if (parts.length) def.parts = parts;
    if (repeats.length) def.repeats = repeats;
    if (hits.length) def.hits = hits;
    byId.set(def.id, def);
  }
  const ids = [...byId.keys()].sort();
  return { format: 1, kind: "widget-defs", source: opts.source || "", defs: ids.map((id) => byId.get(id)) };
}
function parseCatalogueXML(text2, opts = {}) {
  const root = view(parse(text2));
  if (root.name !== "widgets") throw new CairnError("BAD_LAYOUT", "root is not <widgets>");
  const widgets = [];
  const only = (e) => {
    for (const c of e.children) {
      const n = node(c, newLists());
      if (n) return n;
    }
    return null;
  };
  for (const w of root.children) {
    if (w.name !== "widget") continue;
    const out = { id: attr(w, "id"), name: attr(w, "name") };
    if (attr(w, "group") !== "") out.group = attr(w, "group");
    if (has(w, "default")) out.default = attr(w, "default") === "true" || attr(w, "default") === "1";
    const places = fields(attr(w, "places"));
    if (places.length) out.places = places;
    if (attr(w, "zone") !== "") out.zone = attr(w, "zone");
    const styles = [];
    for (const st of w.children) {
      if (st.name !== "style") continue;
      const n = only(st);
      const one = { id: attr(st, "id"), root: [n] };
      if (attr(st, "name") !== "") one.name = attr(st, "name");
      const requires = fields(attr(st, "requires"));
      if (requires.length) one.requires = requires;
      if (n) styles.push(one);
    }
    if (!styles.length) {
      const n = only(w);
      if (n) styles.push({ id: "default", root: [n] });
    }
    out.styles = styles;
    if (styles.length) widgets.push(out);
  }
  return { format: 1, kind: "widget-catalogue", source: opts.source || "", widgets };
}
function parseGmcpXML(text2, opts = {}) {
  const root = view(parse(text2));
  if (root.name !== "gmcp") throw new CairnError("BAD_LAYOUT", "root is not <gmcp>");
  const file = (path) => opts.compiledNames ? path.replace(/\.xml$/, ".json") : path;
  const out = { format: 1, kind: "gmcp" };
  const subscribe = [];
  const listen = [];
  const views = [];
  const panels = [];
  const routes = [];
  for (const c of root.children) {
    if (c.name === "subscribe") subscribe.push(attr(c, "pkg"));
    else if (c.name === "listen") listen.push(attr(c, "name"));
    else if (c.name === "look") {
      out.look = { id: attr(c, "id") };
      if (attr(c, "title") !== "") out.look.title = attr(c, "title");
    } else if (c.name === "widgets") out.widgets = file(attr(c, "file"));
    else if (c.name === "widget-defs") out.widgetDefs = file(attr(c, "file"));
    else if (c.name === "panels") {
      for (const p of c.children) if (p.name === "panel") panels.push({ id: attr(p, "id"), title: attr(p, "title"), bind: attr(p, "bind") });
    } else if (c.name === "routes") {
      for (const r of c.children) {
        if (r.name !== "route") continue;
        const one = { kind: attr(r, "kind"), view: attr(r, "view") };
        if (attr(r, "id") !== "") one.id = attr(r, "id");
        if (attr(r, "region") !== "") one.region = attr(r, "region");
        if (has(r, "priority")) one.priority = intAttr(r, "priority");
        routes.push(one);
      }
    } else if (c.name === "views") {
      for (const v of c.children) {
        if (v.name !== "view") continue;
        const one = { name: attr(v, "name"), layouts: [] };
        const reads = fields(attr(v, "reads"));
        if (reads.length) one.reads = reads;
        for (const l of v.children) {
          if (l.name !== "layout") continue;
          const alt = { requires: fields(attr(l, "requires")) };
          if (attr(l, "file") !== "") alt.file = file(attr(l, "file"));
          else {
            alt.layout = compileLayoutXML({ name: "layout", attrs: l.attrs, children: l.children });
            delete alt.layout.source;
          }
          for (const k of ["kind", "audience", "for"]) if (attr(l, k) !== "") alt[k] = attr(l, k);
          one.layouts.push(alt);
        }
        views.push(one);
      }
    }
  }
  if (subscribe.length) out.subscribe = subscribe;
  if (listen.length) out.listen = listen;
  if (views.length) out.views = views;
  if (panels.length) out.panels = panels;
  if (routes.length) out.routes = routes;
  return out;
}

// src/template.ts
var BASE_FUNCTIONS = ["min", "max", "round", "floor", "ceil", "abs", "pct", "str", "upper", "lower", "len"];
var isTemplate = (v) => v !== null && typeof v === "object" && (Array.isArray(v.tpl) || v.bind !== void 0 && Array.isArray(v.filters) && v.filters.length > 0);
var sortedJSON = (v) => {
  if (Array.isArray(v)) return "[" + v.map(sortedJSON).join(",") + "]";
  if (v && typeof v === "object") return "{" + Object.keys(v).sort().map((k) => JSON.stringify(k) + ":" + sortedJSON(v[k])).join(",") + "}";
  return JSON.stringify(v);
};
function valueText(v) {
  if (v === void 0 || v === null) return "";
  if (typeof v === "string") return v;
  if (typeof v === "number") {
    if (Number.isInteger(v) && Math.abs(v) < 1e21) return String(v);
    const s = String(v);
    if (/e/.test(s)) return Math.abs(v) < 1 ? v.toFixed(20).replace(/0+$/, "") : BigInt(Math.round(v)).toString();
    return s;
  }
  if (typeof v === "boolean") return v ? "true" : "false";
  if (Array.isArray(v)) return v.map(valueText).join(", ");
  if (typeof v === "object") return sortedJSON(v);
  return String(v);
}
var FLOAT = /^[+-]?(\d+\.?\d*([eE][+-]?\d+)?|\.\d+([eE][+-]?\d+)?)$/;
function parseFloat64(s) {
  if (!FLOAT.test(s)) return null;
  const x = Number(s);
  return Number.isFinite(x) ? x : null;
}
function fixed(x, n) {
  const a = Math.abs(x);
  const t = a * Math.pow(2, n + 1);
  if (Number.isInteger(t) && t % 2 === 1 && t < 9007199254740992) {
    let q = (BigInt(t) * 5n ** BigInt(n) - 1n) / 2n;
    if (q % 2n === 1n) q += 1n;
    let s = q.toString();
    if (n > 0) {
      s = s.padStart(n + 1, "0");
      s = s.slice(0, s.length - n) + "." + s.slice(s.length - n);
    }
    return (x < 0 ? "-" : "") + s;
  }
  return x.toFixed(n);
}
function siFormat(x, unit2) {
  const prefixes = ["", "k", "M", "G", "T", "P"];
  let i = 0;
  const neg = x < 0;
  x = Math.abs(x);
  while (i < prefixes.length - 1 && Number(fixed(x, 1)) >= 1e3) {
    x /= 1e3;
    i++;
  }
  let s = fixed(x, 1);
  if (s.endsWith(".0")) s = s.slice(0, -2);
  if (neg) s = "-" + s;
  return s + " " + prefixes[i] + unit2;
}
function applyFilter(f, v, present) {
  if (f === "upper") return v.toUpperCase();
  if (f === "lower") return v.toLowerCase();
  if (f.startsWith("map:")) {
    let other = "";
    for (const pair of f.slice(4).split(",")) {
      const c = pair.indexOf("=");
      if (c < 0) continue;
      if (pair.slice(0, c) === v) return pair.slice(c + 1);
      if (pair.slice(0, c) === "*") other = pair.slice(c + 1);
    }
    return other;
  }
  if (f === "%d") {
    const x = parseFloat64(v);
    return x === null ? v : String(Math.sign(x) * Math.round(Math.abs(x)) || 0);
  }
  if (f.startsWith("%.")) {
    const x = parseFloat64(v);
    return x === null ? v : fixed(x, Number(f.slice(2, -1)));
  }
  if (f.startsWith("si:")) {
    const x = parseFloat64(v);
    return x === null ? v : siFormat(x, f.slice(3));
  }
  if (f.startsWith("default:")) return !present || v === "" ? f.slice(8) : v;
  return v;
}
function filtered(raw3, filters = []) {
  const present = raw3 !== void 0 && raw3 !== null;
  let s = present ? valueText(raw3) : "";
  for (const f of filters) s = applyFilter(f, s, present);
  return s;
}
function render(v, read) {
  const one = (b) => {
    const raw3 = read(b.bind.pkg, b.bind.path);
    const present = raw3 !== void 0;
    let s = present ? valueText(raw3) : "";
    for (const f of b.filters || []) s = applyFilter(f, s, present);
    return s;
  };
  if (v.tpl) return v.tpl.map((p) => typeof p === "string" ? p : one(p)).join("");
  return one(v);
}
var quote = (s) => "'" + s.replace(/\\/g, "\\\\").replace(/'/g, "\\'") + "'";
function nativeExpr(v, funcs, source) {
  const has2 = (f) => funcs.indexOf(f) >= 0;
  const vars = {};
  const names2 = /* @__PURE__ */ new Map();
  const nameOf = (pkg2, path) => {
    const src = source(pkg2, path);
    let n = names2.get(src);
    if (!n) {
      n = "v" + (names2.size + 1);
      names2.set(src, n);
      vars[n] = src;
    }
    return n;
  };
  const operand = (b) => {
    let e = nameOf(b.bind.pkg, b.bind.path);
    for (const f of b.filters || []) {
      if (f === "upper" || f === "lower") {
        if (!has2(f)) return null;
        e = `${f}(${e})`;
      } else if (f === "%d") {
        if (has2("fmt")) e = `fmt(${e}, 0)`;
        else if (has2("str") && has2("round")) e = `str(round(${e}))`;
        else return null;
      } else if (f.startsWith("%.")) {
        if (!has2("fmt")) return null;
        e = `fmt(${e}, ${Number(f.slice(2, -1))})`;
      } else if (f.startsWith("si:")) {
        if (!has2("si")) return null;
        e = `si(${e}, ${quote(f.slice(3))})`;
      } else if (f.startsWith("default:")) {
        e = `(${e} == null || ${e} == '' ? ${quote(f.slice(8))} : ${e})`;
      } else return null;
    }
    return e;
  };
  if (!v.tpl) {
    const e = operand(v);
    return e === null ? null : { expr: e, vars };
  }
  const terms = [];
  let lit = "";
  const flush2 = () => {
    if (lit !== "") terms.push(quote(lit));
    lit = "";
  };
  for (const p of v.tpl) {
    if (typeof p === "string") {
      lit += p;
      continue;
    }
    flush2();
    const e = operand(p);
    if (e === null) return null;
    terms.push(e);
  }
  flush2();
  if (terms.length === 0) return { expr: "''", vars };
  if (terms[0][0] !== "'") terms.unshift("''");
  return { expr: terms.join(" + "), vars };
}

// src/layout.ts
var isObj = (v) => v !== null && typeof v === "object" && !Array.isArray(v);
var isBound = (v) => isObj(v);
var clone2 = (v) => v === void 0 ? v : JSON.parse(JSON.stringify(v));
function lookup(doc, path) {
  if (path === "" || path === void 0) return doc;
  let cur = doc;
  for (const part of String(path).split(".")) {
    if (cur === null || cur === void 0) return void 0;
    if (Array.isArray(cur)) {
      const i = Number(part);
      if (!Number.isInteger(i)) return void 0;
      cur = cur[i];
    } else if (isObj(cur)) cur = cur[part];
    else return void 0;
  }
  return cur;
}
function assign(doc, path, v) {
  const parts = String(path).split(".");
  let cur = doc;
  for (let i = 0; i < parts.length - 1; i++) {
    if (!isObj(cur[parts[i]])) cur[parts[i]] = {};
    cur = cur[parts[i]];
  }
  cur[parts[parts.length - 1]] = v;
}
var truthy = (v) => v === true || typeof v === "number" && v !== 0 || typeof v === "string" && v !== "" && v !== "false" && v !== "0";
function rowList(v) {
  if (Array.isArray(v)) {
    return v.map((r, i) => ({ key: isObj(r) && typeof r.name === "string" && r.name !== "" ? r.name : String(i), value: r }));
  }
  if (isObj(v)) {
    const keys = Object.keys(v).sort((a, b) => {
      const x = Number(a);
      const y = Number(b);
      if (!Number.isNaN(x) && !Number.isNaN(y)) return x - y;
      return a < b ? -1 : a > b ? 1 : 0;
    });
    return keys.map((k) => ({ key: k, value: v[k] }));
  }
  return [];
}
var localDocs = {};
var live = /* @__PURE__ */ new Set();
var refreshQueued = false;
function scheduleRefreshAll() {
  if (refreshQueued) return;
  refreshQueued = true;
  queueMicrotask(() => {
    refreshQueued = false;
    for (const l of [...live]) l.refresh();
  });
}
function publish(pkg2, doc) {
  const copy = clone2(doc);
  localDocs[pkg2] = copy;
  data.set(pkg2, copy);
  for (const l of live) l._local.add(pkg2);
  scheduleRefreshAll();
}
var ui = {
  /**
   * Sets a value of the `UI` package and republishes it.
   * @param path A dotted path, such as `cid` or `tab.command`.
   * @param value The value.
   */
  set(path, value) {
    const doc = isObj(localDocs.UI) ? localDocs.UI : {};
    assign(doc, path, value);
    publish("UI", doc);
  },
  /**
   * Reads a value of the `UI` package.
   * @param path A dotted path.
   * @returns The value, or undefined.
   */
  get(path) {
    return lookup(localDocs.UI, path);
  },
  /** Clears the UI state. */
  reset() {
    publish("UI", {});
  }
};
var Palette = class {
  /**
   * @param spec The compiled `palettes` entry.
   * @param tokens The layout's static tokens.
   */
  constructor(spec2, tokens = {}) {
    __publicField(this, "spec", spec2);
    __publicField(this, "tokens", tokens);
    __publicField(this, "_key");
    __publicField(this, "_regs", []);
    /** The player's `alert_recolour`: `full` applies the whole palette, `edge` only the edge tokens, `off` none. */
    __publicField(this, "recolour", "full");
    this._key = spec2.default;
  }
  /** The name of the palette in force. */
  get key() {
    return this._key;
  }
  /** The palettes' names. */
  keys() {
    return Object.keys(this.spec.sets);
  }
  /**
   * Chooses a palette by name; an unknown name chooses the default.
   * @param key The palette name, such as `red`.
   * @returns True if the colours changed.
   */
  use(key) {
    const next = this.spec.sets[key] ? key : this.spec.default;
    if (next === this._key) return false;
    this._key = next;
    return true;
  }
  /** Every token with its colour now. */
  resolved() {
    const out = { ...this.tokens, ...this.spec.sets[this.spec.default] || {} };
    const set = this.spec.sets[this._key] || {};
    if (this.recolour === "full") Object.assign(out, set);
    else if (this.recolour === "edge") {
      for (const t of this.spec.edge || []) if (t in set) out[t] = set[t];
    }
    return out;
  }
  /**
   * The colour of one token now.
   * @param name A token name, such as `color.accent`.
   * @returns The colour, or undefined.
   */
  token(name) {
    return this.resolved()[name];
  }
  /**
   * Registers something that follows a token: `apply` is called now and whenever the colour changes.
   * @param token The token name.
   * @param apply Called with the colour.
   */
  follow(token, apply) {
    this._regs.push({ token, apply });
    const v = this.token(token);
    if (v !== void 0) apply(v);
  }
  /** Re-applies every registration; called after the palette or the mode changes. @internal */
  _apply() {
    const r = this.resolved();
    for (const reg2 of this._regs) if (r[reg2.token] !== void 0) reg2.apply(r[reg2.token]);
  }
};
function palette(spec2, tokens = {}) {
  return new Palette(spec2, tokens);
}
var PART_ATTRS = [
  "fill",
  "stroke",
  "opacity",
  "text",
  "x",
  "y",
  "rotate",
  "scale",
  "scaleX",
  "scaleY",
  "skewX",
  "skewY",
  "visible",
  "width",
  "height"
];
function art(props = {}) {
  return new ArtElement(props);
}
function hit2(a, ref, opts = {}, handler = () => void 0) {
  return a.hit(ref, opts, handler);
}
var Slot = class extends Container {
  /**
   * @param props `region` and layout hints.
   */
  constructor(props = {}) {
    const { region, ...rest } = props;
    super("slot", "stack", rest);
    /** The region this slot shows (`main` unless the layout says otherwise). */
    __publicField(this, "region");
    __publicField(this, "_filled", null);
    this.region = region ? String(region) : "main";
    this._layout.dir = "col";
  }
  /** The layout drawn in the slot now, or null. */
  get content() {
    return this._filled;
  }
  /**
   * Draws a layout inside the slot, replacing what was there.
   * @param l The layout, or null to empty the slot.
   * @returns This slot.
   */
  fill(l) {
    this.clear();
    this._filled = l;
    if (l) this.add(l.root);
    return this;
  }
};
function slot(props = {}) {
  return new Slot(props);
}
var defs = /* @__PURE__ */ new Map();
function defineWidget(def) {
  if (!def || typeof def.id !== "string" || def.id === "") throw new CairnError("BAD_WIDGET_DEF", "a widget definition needs an id");
  defs.set(def.id, def);
}
function widgetDefs() {
  return [...defs.keys()];
}
var NUMBER_PROPS = /* @__PURE__ */ new Set(["gap", "pad", "size", "weight", "min", "max", "step", "samples", "value", "cols", "range", "scale", "period"]);
var BOOL_PROPS = /* @__PURE__ */ new Set(["selectable", "enabled", "readonly", "vertical", "follow", "wrap", "visible"]);
var MAKERS = {
  vbox: (p, k) => Stack({ ...p, dir: "col" }, ...k),
  hbox: (p, k) => Stack({ ...p, dir: "row" }, ...k),
  stack: (p, k) => Stack(p, ...k),
  grid: (p, k) => Grid(p, ...k),
  tabs: (p, k) => Tabs(p, ...k),
  frame: (p, k) => Frame(p, ...k),
  slot: (p) => slot(p),
  label: (p) => Label(p),
  button: (p) => Button(p),
  bar: (p) => Bar(p),
  gauge: (p) => Gauge(p),
  graph: (p) => Graph(p),
  table: (p) => Table(p),
  list: (p) => List(p),
  log: (p) => Log(p),
  slider: (p) => Slider(p),
  toggle: (p) => Toggle(p),
  joystick: (p) => Joystick(p),
  lights: (p) => Lights(p),
  radar: (p) => Radar(p),
  viewscreen: (p) => Viewscreen(p),
  textport: (p) => Textport(p),
  console: (p) => Console(p),
  input: (p) => Input(p),
  select: (p) => Select(p),
  checkbox: (p) => Checkbox(p),
  tree: (p) => Tree(p),
  editor: (p) => Editor(p),
  elbow: (p) => Elbow(p),
  band: (p) => Band(p),
  image: (p) => Image({ alt: p.id || "image", ...p }),
  scene: (p) => Scene(p)
};
function coerce2(prop, v) {
  if (NUMBER_PROPS.has(prop) && /^-?\d+(\.\d+)?$/.test(v)) return Number(v);
  if (BOOL_PROPS.has(prop) && (v === "true" || v === "false")) return v === "true";
  return v;
}
var names = (s) => new Set(s.split(" ").filter(Boolean));
var LABEL = "text runs image align hover click";
var GAUGE = "value max text orientation vertical gradient fill";
var ROWS = "rows items columns selectable sort";
var CONSOLE = "lines wrap max font follow scrollback rows kinds";
var TAKES = {
  label: names(LABEL),
  button: names("text enabled hold_ms key state"),
  gauge: names(GAUGE),
  bar: names(GAUGE + " min"),
  list: names(ROWS),
  table: names(ROWS),
  tree: names("nodes items expanded"),
  input: names("value placeholder secret"),
  select: names("options value"),
  checkbox: names("text value enabled look"),
  console: names(CONSOLE),
  log: names(CONSOLE),
  textport: names(CONSOLE),
  editor: names("value lang language readonly wrap tabsize"),
  image: names("src alt fit animate"),
  vbox: names(""),
  hbox: names(""),
  stack: names(""),
  grid: names(""),
  tabs: names("selected"),
  graph: names("samples min max"),
  slider: names("value min max step"),
  toggle: names("text value enabled"),
  joystick: names(""),
  lights: names("names")
};
var BINDABLE = {
  graph: names("value"),
  joystick: names(LABEL),
  lights: names(LABEL),
  slider: names("value"),
  toggle: names("text value enabled")
};
var ANY = names("label tone tip live a11y visible");
var KEPT = names("id layout role");
var COMPOSITE = names("graph slider joystick lights toggle");
var CONTAINERS = names("vbox hbox stack grid tabs frame");
function standIn(n, def, w, props, binds, follows) {
  const raw3 = n.props || {};
  const defaults = /* @__PURE__ */ new Set();
  for (const p of def?.props || []) {
    if (p.default !== void 0 && raw3[p.name] === void 0) {
      defaults.add(p.name);
      props[p.name] = coerce2(p.name, String(p.default));
    }
  }
  if ((w === "label" || w === "button") && raw3.text === void 0) {
    let from2;
    if (raw3.value !== void 0) from2 = "value";
    else if (raw3.label !== void 0) from2 = "label";
    else if (!defaults.has("text")) from2 = defaults.has("value") ? "value" : defaults.has("label") ? "label" : void 0;
    if (from2) {
      if (props[from2] !== void 0) props.text = props[from2];
      if (from2 === "value") delete props.value;
      for (const list of [binds, follows]) {
        for (let i = list.length - 1; i >= 0; i--) {
          if (list[i][0] !== from2) continue;
          if (from2 === "value") list[i] = ["text", list[i][1]];
          else list.push(["text", list[i][1]]);
        }
      }
    }
  }
  const takes = TAKES[w];
  if (!takes || !abi.strictProps) return [binds, follows];
  const gone = /* @__PURE__ */ new Set();
  for (const k of Object.keys(props).sort()) {
    if (KEPT.has(k) || ANY.has(k) || takes.has(k)) continue;
    delete props[k];
    if (!defaults.has(k)) gone.add(k);
  }
  const bindable = BINDABLE[w] || takes;
  const fit = (list) => list.filter(([k]) => {
    if (ANY.has(k) || bindable.has(k)) return true;
    gone.add(k);
    return false;
  });
  const kept = [fit(binds), fit(follows)];
  for (const k of [...gone].sort()) note("PROP_DROPPED", `${n.w}.${k}`);
  return kept;
}
function defaultSend(verb2, args) {
  const g = globalThis.gnext;
  if (g && typeof g.send === "function") g.send(verb2, args);
  else abi.log("warn", `cairn.layout: no sender for command ${verb2}`);
}
var Layout = class _Layout {
  /** @internal Use `layout.load`. */
  constructor(spec2, opts) {
    /** The layout's id. */
    __publicField(this, "id");
    /** The root element; add it to a window or a slot with `mount`. */
    __publicField(this, "root");
    /** The packages the layout reads. */
    __publicField(this, "reads");
    /** Where the compiled layout came from: the host's parser, a compiled file, or script parsing of the XML. */
    __publicField(this, "source", "compiled");
    /** @internal */
    __publicField(this, "_local", /* @__PURE__ */ new Set());
    __publicField(this, "_spec");
    __publicField(this, "_opts");
    __publicField(this, "_byId", /* @__PURE__ */ new Map());
    __publicField(this, "_fnNodes", /* @__PURE__ */ new Set());
    __publicField(this, "_fnLast", /* @__PURE__ */ new Map());
    __publicField(this, "_tplNodes", /* @__PURE__ */ new Map());
    __publicField(this, "_ids", /* @__PURE__ */ new Set());
    __publicField(this, "_palette", null);
    __publicField(this, "_artEl", null);
    __publicField(this, "_instances", []);
    __publicField(this, "_shows", []);
    __publicField(this, "_artDocs", /* @__PURE__ */ new Map());
    __publicField(this, "_anims", /* @__PURE__ */ new Map());
    __publicField(this, "_slots", []);
    __publicField(this, "_parent", null);
    __publicField(this, "_artOn", /* @__PURE__ */ new Map());
    __publicField(this, "_children", /* @__PURE__ */ new Map());
    __publicField(this, "_shown", null);
    __publicField(this, "_hitTokens", []);
    __publicField(this, "_partTokens", []);
    __publicField(this, "_partsLast", /* @__PURE__ */ new Map());
    __publicField(this, "_mounted", false);
    __publicField(this, "_dead", false);
    __publicField(this, "_paletteApplied", false);
    if (!spec2 || spec2.kind !== "layout" || !Array.isArray(spec2.screens)) {
      throw new CairnError("BAD_LAYOUT", "cairn.layout.load needs a compiled layout");
    }
    this._spec = spec2;
    this._opts = opts;
    this.id = spec2.id || `layout${nextSeq()}`;
    if (!spec2.id) note("LAYOUT_NO_ID", "layout");
    for (const p of spec2.local || []) this._local.add(p);
    this._local.add("UI");
    this._local.add("Nav");
    for (const p of Object.keys(localDocs)) this._local.add(p);
    const reads = /* @__PURE__ */ new Set();
    scan(spec2, reads);
    this.reads = [...reads];
    if (spec2.palettes) {
      this._palette = new Palette(spec2.palettes, spec2.tokens || {});
      if (opts.recolour) this._palette.recolour = opts.recolour;
    }
    const screen = spec2.screens[0] || { id: "", root: [] };
    if (!spec2.screens[0]) note("LAYOUT_NO_SCREEN", this.id);
    screen.root = screen.root || [];
    const rootId = this.id;
    this._ids.add(rootId);
    if (spec2.art) {
      const a = new ArtElement({ id: rootId, src: spec2.art, alt: this.id, read: opts.read });
      this._artEl = a;
      this.root = a;
      for (let i = 0; i < screen.root.length; i++) {
        const el = this._build(screen.root[i], String(i), "col", true);
        if (el) a.add(el);
      }
    } else {
      const root = Stack({ id: rootId, dir: "col" });
      this.root = root;
      for (let i = 0; i < screen.root.length; i++) {
        const el = this._build(screen.root[i], String(i), "col", false);
        if (el) root.add(el);
      }
    }
    this._byId.set(rootId, this.root);
    if (abi.strictProps) {
      const tones = {};
      for (const name of ["color.accent", "color.ok", "color.warn", "color.alert"]) {
        const v = spec2.tokens?.[name];
        if (typeof v === "string") tones[name] = v;
      }
      if (Object.keys(tones).length) this.root.set({ style: tones });
    }
    this._wireArt();
    live.add(this);
    this.refresh();
  }
  // --- reading values ---
  /** The document of a package: local ones from this module, the rest from the host. */
  _doc(pkg2) {
    if (this._local.has(pkg2) || pkg2 in localDocs) return localDocs[pkg2];
    if (this._opts.data) return this._opts.data(pkg2);
    const g = globalThis.gnext;
    try {
      return g && typeof g.data === "function" ? g.data(pkg2) : void 0;
    } catch {
      return void 0;
    }
  }
  /**
   * The snapshot a function receives: `data[pkg]` is the current document of any package, local or wire. The
   * packages the layout names are listed up front; any other package is read when the function asks for it.
   */
  snapshot() {
    const known = {};
    for (const p of this.reads) known[p] = this._doc(p);
    for (const p of Object.keys(localDocs)) known[p] = localDocs[p];
    for (const p of this._opts.reads || []) known[p] = this._doc(p);
    return new Proxy(known, { get: (t, k) => typeof k === "string" ? k in t ? t[k] : this._doc(k) : void 0 });
  }
  /**
   * Resolves a compiled value now.
   * @param v The value.
   * @param ctx `{event, prop, row, key, index}`; the event of an action, or a widget part's context.
   * @returns The value.
   */
  resolve(v, ctx = {}) {
    if (!isBound(v)) return v;
    if (isTemplate(v)) return render(v, (pkg2, path) => lookup(this._doc(pkg2), path));
    if (v.bind) return lookup(this._doc(v.bind.pkg), v.bind.path);
    if (v.fn !== void 0) {
      const fn2 = this._opts.fns?.[v.fn];
      if (!fn2) return void 0;
      return fn2(this.snapshot(), ctx.event !== void 0 ? ctx.event : ctx);
    }
    if (v.token !== void 0) return this._palette?.token(v.token);
    if (v.event !== void 0) return lookup(ctx.event, v.event);
    let raw3;
    if (v.prop !== void 0) raw3 = lookup(ctx.prop, v.prop);
    else if (v.row !== void 0) raw3 = v.row === "$key" ? ctx.key : lookup(ctx.row, v.row);
    if (v.filters && (v.prop !== void 0 || v.row !== void 0)) return filtered(raw3, v.filters);
    return raw3;
  }
  _resolveArgs(args, event) {
    if (isBound(args) && (args.fn !== void 0 || args.bind || args.tpl || args.event !== void 0 || args.token !== void 0)) return this.resolve(args, { event });
    if (Array.isArray(args)) return args.map((a) => this._resolveArgs(a, event));
    if (isObj(args)) {
      const out = {};
      for (const k of Object.keys(args)) out[k] = this._resolveArgs(args[k], event);
      return out;
    }
    return args;
  }
  // --- building ---
  /** The id of a node: its own id inside this layout, or its path. */
  _nid(n, path) {
    return `${this.id}:${n.id !== void 0 && n.id !== "" ? n.id : path}`;
  }
  _build(n, path, parentDir, onArt) {
    let id = this._nid(n, path);
    if (this._ids.has(id)) {
      note("DUPLICATE_ID", id);
      id = `${id}~${path}`;
    }
    this._ids.add(id);
    let props = { id };
    const layout2 = {};
    let binds = [];
    let follows = [];
    const raw3 = n.props || {};
    let fallback = [];
    for (const k of Object.keys(raw3)) {
      const v = raw3[k];
      if (k === "fallback") {
        if (typeof v === "string") fallback = v.split(/\s+/).filter(Boolean);
        continue;
      }
      if (isBound(v)) {
        if (v.bind || v.tpl || v.fn !== void 0) binds.push([k, v]);
        else if (v.token !== void 0) follows.push([k, v.token]);
        continue;
      }
      if (k === "options" && typeof v === "object") {
        props.options = v;
        continue;
      }
      const val2 = coerce2(k, String(v));
      switch (k) {
        case "weight":
          layout2.grow = val2;
          break;
        case "size":
          layout2.size = parentDir === "row" ? { w: unit(val2) } : { h: unit(val2) };
          break;
        case "gap":
        case "pad":
          layout2[k] = unit(val2);
          break;
        case "style":
          props.role = val2;
          break;
        case "show-if":
          binds.push(["visible", val2]);
          break;
        default:
          props[k] = val2;
      }
    }
    if (typeof raw3["show-if"] === "string") {
      const idx = binds.findIndex(([k]) => k === "visible");
      if (idx >= 0) binds.splice(idx, 1);
      if (!truthy(raw3["show-if"])) props.visible = false;
    }
    if (isBound(raw3["show-if"])) {
      const v = raw3["show-if"];
      if (v.bind || v.tpl || v.fn !== void 0) binds.push(["visible", v]);
    }
    let shows;
    if (abi.strictProps) {
      if (isBound(raw3["show-if"])) {
        shows = raw3["show-if"];
        binds = binds.filter(([k]) => k !== "show-if" && k !== "visible");
      }
      for (const list of [binds, follows]) for (const b of list) if (b[0] === "style") b[0] = "role";
    }
    if (n.anchor) layout2.anchor = n.anchor;
    if (Object.keys(layout2).length) props.layout = layout2;
    if (n.columns) props.columns = n.columns.map((c) => ({ ...c }));
    const dir = n.w === "hbox" ? "row" : "col";
    const def = defs.get(n.w);
    let el = null;
    let kids = [];
    let doc;
    if (def && !nativeArt()) {
      if (!this._artDocs.has(def.art)) this._artDocs.set(def.art, compiledArt(def.art, this._opts.read));
      doc = this._artDocs.get(def.art);
    }
    let art2 = null;
    let own = id;
    if (def && (nativeArt() || doc)) {
      art2 = this._buildDefInstance(def, n, { id, ...props.layout ? { layout: props.layout } : {}, ...props.visible === false ? { visible: false } : {} }, doc);
    }
    const both = art2 !== null && doc !== void 0 && !abi.canvas;
    if (art2 && !both) {
      el = art2;
      for (let i = binds.length - 1; i >= 0; i--) if (binds[i][0] !== "visible") binds.splice(i, 1);
      follows.length = 0;
    } else {
      if (both) {
        own = `${id}:fallback`;
        props.id = own;
        delete props.layout;
      }
      const names2 = def ? fallbackNames(def.fallback) : [n.w, ...fallback];
      if (def && !both) reportDegraded("widget", def.id, "unsupported_widget");
      let w = names2.find((x) => MAKERS[x]);
      const children = n.children || [];
      const box = !w && Boolean(abi.strictProps) && children.length > 0;
      if (box) {
        reportDegraded("widget", n.w, "unsupported_widget");
        w = "vbox";
        props = { id, ...props.layout ? { layout: props.layout } : {}, ...props.visible === false ? { visible: false } : {} };
        binds = [];
        follows = [];
      }
      if (abi.strictProps && children.length > 0 && !(w && CONTAINERS.has(w))) note("CHILDREN_DROPPED", n.w);
      if (!w) {
        reportDegraded("widget", n.w, "unsupported_widget");
        const lp = { id: own };
        for (const p of def?.props || []) if ((p.name === "text" || p.name === "label") && p.default !== void 0) lp.text ?? (lp.text = p.default);
        if (typeof raw3.label === "string") lp.text = raw3.label;
        else if (typeof raw3.text === "string") lp.text = raw3.text;
        [binds, follows] = standIn(n, void 0, "label", lp, binds, follows);
        lp.text ?? (lp.text = n.w);
        el = MAKERS.label(lp, []);
      } else {
        if (w !== n.w && !def && !box) reportDegraded("widget", n.w, "unsupported_widget");
        if (CONTAINERS.has(w)) {
          const d = w === "hbox" ? "row" : "col";
          kids = (n.children || []).map((c, i) => this._build(c, `${path}.${i}`, d, onArt)).filter(Boolean);
        }
        if (!box && (def || w !== n.w || abi.strictProps && COMPOSITE.has(w))) [binds, follows] = standIn(n, def, w, props, binds, follows);
        el = this._make(n, w, props, kids, binds);
        if (w === "slot") this._slots.push(el);
      }
    }
    if (both) {
      if (el) {
        if (abi.strictProps) el._as = n.w;
        for (const [k, v] of binds) if (k !== "visible") this._bindProp(el, own, k, v);
        for (const [k, t] of follows) this._followToken(el, k, t);
        art2.add(el);
        binds = binds.filter(([k]) => k === "visible");
        follows = [];
      }
      el = art2;
    }
    if (!el) return null;
    if (abi.strictProps) el._as = n.w;
    if (shows !== void 0) this._shows.push({ el, when: shows });
    this._byId.set(id, el);
    for (const [k, v] of binds) this._bindProp(el, id, k, v);
    for (const [k, t] of follows) this._followToken(el, k, t);
    if (n.on && n.on.length) this._wireActions(el, n.on);
    return el;
  }
  /**
   * Makes the widget `w` for node `n`. On a strict host what cairn itself would refuse is left out, and a widget
   * that still cannot be made is a label.
   */
  _make(n, w, props, kids, binds) {
    if (!abi.strictProps) {
      try {
        return MAKERS[w](props, kids);
      } catch (e) {
        note("NODE_FAILED", n.w);
        abi.log("error", `cairn.layout: ${n.w}: ${String(e?.message ?? e)}`);
        return Label({ id: props.id, layout: props.layout, text: n.w });
      }
    }
    if ((w === "gauge" || w === "bar") && props.orientation !== void 0 && props.orientation !== "horizontal" && props.orientation !== "vertical") {
      note("VALUE_DROPPED", `${n.w}.orientation`);
      delete props.orientation;
    }
    if ((w === "log" || w === "console") && (props.rows !== void 0 || binds.some(([k]) => k === "rows"))) {
      const el = new Element("log", "log", { id: props.id });
      el._as = n.w;
      const { id: _id, ...rest } = props;
      return el.set(rest);
    }
    try {
      return MAKERS[w](props, kids);
    } catch (e) {
      note("NODE_FAILED", n.w);
      abi.log("error", `cairn.layout: ${n.w}: ${String(e?.message ?? e)}`);
      return Label({ id: props.id, layout: props.layout, text: n.w });
    }
  }
  _bindProp(el, id, prop, v) {
    if (!isBound(v)) return;
    if (isTemplate(v)) {
      this._bindTemplate(el, id, prop, v);
    } else if (v.bind) {
      el.bind(prop, this._source(v.bind.pkg, v.bind.path));
    } else if (v.fn !== void 0) {
      this._fnNodes.add(v.fn);
      el.bind(prop, `data:${fnPath(this.id, v.fn)}`);
    }
  }
  /**
   * A filtered binding or a template (amendment A11). Native when the host's expression language has what it
   * needs: one `computed` expression over the bound sources, evaluated by the host with no script. Otherwise it
   * degrades: the value is computed in script on every refresh, like a `{fn}`, and reported once.
   */
  _bindTemplate(el, id, prop, v) {
    const native2 = nativeExpr(v, abi.expr ? abi.expr.functions : BASE_FUNCTIONS, (pkg2, path) => this._source(pkg2, path));
    if (native2) {
      el.bind(prop, new Computed(native2.expr, native2.vars));
      return;
    }
    const mapped = (v.tpl || [v]).some((p) => typeof p === "object" && (p.filters || []).some((f) => f.startsWith("map:")));
    if (!mapped) reportDegraded("feature", "template", "not_implemented");
    const name = `_t${this._tplNodes.size}`;
    this._tplNodes.set(name, v);
    el.bind(prop, `data:${fnPath(this.id, name)}`);
    void id;
  }
  _source(pkg2, path) {
    const local2 = this._local.has(pkg2) || pkg2 in localDocs;
    return `${local2 ? "data" : "gmcp"}:${pkg2}${path ? "." + path : ""}`;
  }
  _followToken(el, prop, token) {
    if (!this._palette) return;
    this._palette.follow(token, (value) => el.set({ [prop]: value }));
  }
  // --- art: parts, hits and animations ---
  _wireArt() {
    const a = this._artEl;
    const spec2 = this._spec;
    if (!a) {
      if (spec2.parts?.length || spec2.hits?.length || spec2.animate?.length) {
        reportDegraded("feature", "art", "not_implemented");
      }
      this._wireAnimations(null);
      return;
    }
    for (const p of spec2.parts || []) {
      for (const attr2 of ["fill", "stroke"]) {
        const v = p[attr2];
        if (v === void 0) continue;
        if (isBound(v) && v.token !== void 0) this._partTokens.push({ ref: p.ref, attr: attr2, token: v.token });
        else if (isBound(v)) this._partTokens.push({ ref: p.ref, attr: attr2, token: "" }), this._partsLast.delete(p.ref);
        else a.part(p.ref, { [attr2]: v });
      }
    }
    for (const h of spec2.hits || []) {
      this._hitTokens.push({ ref: h.ref, hit: h });
      this._registerHit(a, h);
    }
    this._wireAnimations(a);
  }
  _registerHit(a, h) {
    const opts = {};
    const hover = isBound(h.hoverFill) ? this.resolve(h.hoverFill) : h.hoverFill;
    if (hover !== void 0) opts.hoverFill = hover;
    if (h.downScale !== void 0) opts.downScale = h.downScale;
    if (h.name !== void 0) opts.name = h.name;
    if (h.key !== void 0) opts.key = h.key;
    if (h.value !== void 0) opts.value = h.value;
    a.hit(h.ref, opts, (e) => {
      const v = e.value || {};
      const ev = { key: v.key ?? h.value ?? h.ref, id: h.ref, value: v.value, x: v.x, y: v.y };
      this._runActions(h.on || [], ev, null);
    });
  }
  _wireAnimations(a) {
    for (const an of this._spec.animate || []) {
      const key = `${an.ref}|${an.effect}`;
      const nodeId = `${this.id}:${an.ref}`;
      this._anims.set(key, { when: an.when, on: an.on, whenIn: an.whenIn, effect: an.effect, period: an.period, target: this._byId.has(nodeId) ? nodeId : "", stop: null });
    }
    void a;
  }
  // --- widget definitions ---
  _buildDefInstance(def, n, props, doc) {
    const { src: _s, ...rest } = props;
    void _s;
    const el = new ArtElement({ ...rest, src: def.art, alt: def.id, doc });
    const inst = new DefInstance(this, def, n, el);
    this._instances.push(inst);
    for (const h of def.hits || []) {
      const opts = { hoverFill: isBound(h.hoverFill) ? this.resolve(h.hoverFill) : h.hoverFill, downScale: h.downScale, key: h.key, name: h.name, value: h.value };
      for (const k of Object.keys(opts)) if (opts[k] === void 0) delete opts[k];
      el.hit(h.ref, opts, (e) => {
        const v = e.value || {};
        const ev = { key: v.key ?? h.value ?? h.ref, id: h.ref, value: v.value, x: v.x, y: v.y };
        for (const a of h.on || []) {
          if (a.emit) this._emitOn(el, a.emit, ev);
          else this._runActions([a], ev, el);
        }
      });
    }
    return el;
  }
  /** Raises an event on an element, as the host would; its actions and listeners run. @internal */
  _emitOn(el, name, ev) {
    const evt = { type: name, target: el, value: ev.value, key: ev.key, item: ev.value, x: ev.x, y: ev.y, stopPropagation() {
    } };
    dispatchEvent(el, evt);
  }
  // --- actions (3.2.6, amendments A2 and A3) ---
  _wireActions(el, actions) {
    const byEvent = /* @__PURE__ */ new Map();
    for (const a of actions) {
      const l = byEvent.get(a.event) || [];
      l.push(a);
      byEvent.set(a.event, l);
    }
    for (const [event, list] of byEvent) {
      el.on(event, (e) => {
        if (e.target !== el && e.key === void 0 && event !== "click") return;
        this._runActions(list, eventOf(e, el), el);
      });
    }
  }
  _runActions(list, ev, use) {
    for (const a of list) {
      if (a.emit !== void 0) {
        if (use) this._emitOn(use, a.emit, ev);
        continue;
      }
      if (a.sound !== void 0) {
        if (this._opts.sound) this._opts.sound(a.sound);
        else reportDegraded("feature", "sound", "not_implemented");
        continue;
      }
      if (a.show !== void 0) {
        this.show(String(this.resolve(a.show, { event: ev })));
        continue;
      }
      if (a.set !== void 0) {
        const path = a.set.includes(":") ? a.set.slice(a.set.indexOf(":") + 1) : a.set.replace(/^ui\./, "");
        ui.set(path, this.resolve(a.to, { event: ev }));
        continue;
      }
      if (a.cmd !== void 0) {
        const args = a.args === void 0 ? {} : this._resolveArgs(a.args, ev);
        (this._opts.send || defaultSend)(a.cmd, args);
      }
    }
  }
  /**
   * Runs an element's event programmatically: the same path a host event takes. For scripts, tests, and a
   * keyboard fallback on a host without hit regions.
   *
   * @param node The node's id as written in the layout (`hull`), or its path (`0.1`).
   * @param name The event name.
   * @param payload `{key, value, x, y}`.
   */
  event(node2, name, payload = {}) {
    const el = this._byId.get(`${this.id}:${node2}`) || this._byId.get(node2);
    if (!el) return;
    this._emitOn(el, name, { ...payload, id: el.id });
  }
  /**
   * Finds an element of the layout by the id written in the layout.
   * @param id The node id.
   * @returns The element, or undefined.
   */
  element(id) {
    return this._byId.get(`${this.id}:${id}`) || this._byId.get(id);
  }
  // --- the recompute ---
  /**
   * Recomputes everything that depends on data: the palette, colours that follow tokens, the values of
   * `{fn}` bindings, package-drawn widgets and effects. It runs once per call; script data changes should call it
   * once per turn (`watch` does). Values are written only when they changed.
   *
   * @returns This layout.
   */
  refresh() {
    if (this._dead) return this;
    const snap = this.snapshot();
    const pal = this._palette;
    if (pal) {
      const by = this._spec.palettes?.by;
      const key = by ? lookup(this._doc(by.pkg), by.path) : void 0;
      const changed = pal.use(key === void 0 || key === null ? pal.spec.default : String(key));
      if (changed || !this._paletteApplied) {
        this._paletteApplied = true;
        pal._apply();
        this._applyPartTokens();
        if (this._opts.themeState && abi.wm.theme.state) {
          try {
            abi.wm.theme.state(pal.key);
          } catch {
            note("THEME_STATE_DROPPED", pal.key);
          }
        }
        const a = this._artEl;
        if (a) {
          for (const h of this._hitTokens) if (isBound(h.hit.hoverFill)) this._registerHit(a, h.hit);
        }
      }
    }
    for (const name of this._fnNodes) {
      const fn2 = this._opts.fns?.[name];
      if (!fn2) continue;
      let v;
      try {
        v = fn2(snap);
      } catch (e) {
        abi.log("error", `cairn.layout: ${name}: ${String(e)}`);
        continue;
      }
      const j = JSON.stringify(v === void 0 ? null : v);
      if (this._fnLast.get(name) !== j) {
        this._fnLast.set(name, j);
        data.set(fnPath(this.id, name), v === void 0 ? null : v);
      }
    }
    for (const [name, tv] of this._tplNodes) {
      let text2 = render(tv, (pkg2, path) => lookup(this._doc(pkg2), path));
      if (text2.startsWith("@color.") && this._palette) text2 = String(this._palette.token(text2.slice(1)) ?? text2);
      if (this._fnLast.get(name) !== text2) {
        this._fnLast.set(name, text2);
        data.set(fnPath(this.id, name), text2);
      }
    }
    for (const sh of this._shows) {
      const on = truthy(this.resolve(sh.when));
      if (sh.last === on) continue;
      sh.last = on;
      sh.el.set({ visible: on });
    }
    for (const inst of this._instances) inst.update();
    this._runAnimations();
    this._runArt();
    for (const c of this._children.values()) c.refresh();
    return this;
  }
  _applyPartTokens() {
    const a = this._artEl;
    if (!a || !this._palette) return;
    for (const pt of this._partTokens) {
      if (pt.token === "") continue;
      const value = this._palette.token(pt.token);
      if (value === void 0) continue;
      const k = `${pt.ref}|${pt.attr}`;
      if (this._partsLast.get(k) === value) continue;
      this._partsLast.set(k, value);
      a.part(pt.ref, { [pt.attr]: value });
    }
  }
  _runAnimations() {
    const a = this._artEl;
    for (const [key, an] of this._anims) {
      const on = an.when === void 0 ? an.on === void 0 : holds(this.resolve(an.when), an.whenIn);
      const waits = !!an.target && abi.anim.available && !this._byId.get(an.target)._tree;
      if (on && an.stop === null && !waits) {
        const ref = key.split("|")[0];
        if (!EFFECTS.includes(an.effect)) {
          note("EFFECT_UNKNOWN", String(an.effect));
          an.stop = () => void 0;
        } else if (an.target) {
          const el = this._byId.get(an.target);
          const h = el.effect(an.effect, { period: an.period });
          an.stop = () => h.stop?.();
        } else if (a) {
          an.stop = a.groupEffect(ref, an.effect, { period: an.period });
        } else {
          note("EFFECT_NO_TARGET", ref);
          an.stop = () => void 0;
        }
      } else if (!on && an.stop !== null) {
        an.stop();
        an.stop = null;
      }
    }
  }
  /**
   * Subscribes the layout to a script's data events: every package the layout reads, and every local one,
   * refreshes it. Returns a function that removes the subscriptions.
   *
   * @param g The script's `gnext` object (`gnext.on("data", pkg, fn)`, `gnext.off`).
   * @returns Stops watching.
   */
  watch(g) {
    const handles2 = [];
    let queued = false;
    const kick = () => {
      if (queued) return;
      queued = true;
      queueMicrotask(() => {
        queued = false;
        this.refresh();
      });
    };
    const all = /* @__PURE__ */ new Set([...this.reads, ...this._opts.reads || []]);
    for (const p of all) {
      if (this._local.has(p)) continue;
      try {
        handles2.push(g.on("data", p, kick));
      } catch {
      }
    }
    return () => handles2.forEach((h) => g.off && g.off(h));
  }
  // <art-state> and <play> (A13): the drawing's own state is set, and its animation runs, while the condition holds.
  _runArt() {
    const spec2 = this._spec;
    const a = this._artEl;
    if (!spec2.artStates && !spec2.plays) return;
    if (!a || !a.compiled) {
      reportDegraded("feature", "art states", "not_implemented");
      return;
    }
    const turn = (key, on, set) => {
      if (on === (this._artOn.get(key) || false)) return;
      this._artOn.set(key, on);
      set(on);
    };
    for (const st of spec2.artStates || []) turn("s" + st.name, holds(this.resolve(st.when), st.whenIn), (on) => a.setState(st.name, on));
    for (const p of spec2.plays || []) turn("p" + p.animation, holds(this.resolve(p.when), p.whenIn), (on) => on ? a.play(p.animation) : a.stop(p.animation));
  }
  /**
   * Transitions on `show` run when the layout is mounted. Other triggers and `<state>` are not run: the node
   * keeps the look it has, and each is reported once (3.2.17, a client that does not claim `animation`).
   */
  _runTransitions() {
    const spec2 = this._spec;
    const a = this._artEl;
    if (spec2.states) reportDegraded("feature", "state", "not_implemented");
    for (const t of spec2.transitions || []) {
      const el = this._byId.get(`${this.id}:${t.ref}`);
      let ok = (t.on || "show").split("|").includes("show") && !!(el || a && a.compiled);
      if (ok) {
        const slot2 = (k) => el ? k : TWEEN_SLOT[k] || k;
        const to = {};
        const from2 = {};
        for (const [k, v] of Object.entries(t.to || {})) to[slot2(k)] = v;
        for (const [k, v] of Object.entries(t.from || {})) {
          from2[slot2(k)] = v;
          if (to[slot2(k)] === void 0 && !el && RESTING[slot2(k)] !== void 0) to[slot2(k)] = RESTING[slot2(k)];
        }
        const opts = { ms: t.ms ?? 200, ease: t.ease || "outCubic", delay: t.delay || 0, loop: t.loop || 0, yoyo: t.yoyo };
        try {
          if (Object.keys(from2).length) el ? el.set(from2) : a.part(t.ref, from2);
          if (Object.keys(to).length) el ? el.animate(to, opts) : a.target(t.ref).animate(to, opts);
        } catch {
          ok = false;
        }
      }
      if (!ok) reportDegraded("feature", `transition ${t.on || "show"}`, "not_implemented");
    }
  }
  // --- views and slots (A6) ---
  /**
   * Shows another view (3.2.6): in the region of this layout's slot when it has one (`main` if one of its slots
   * is for `main`, else its first slot's region); else, for a layout drawn in a slot, in that slot's region;
   * else `onShow` alone is told, and the host of the layout replaces what it shows. The view is a layout of
   * `opts.views`; it is loaded once and kept. `Nav:views` is republished with the view marked active.
   *
   * @param view The view's name.
   * @returns This layout.
   */
  show(view3) {
    if (!this._slots.length && this._parent) {
      this._parent.show(view3);
      return this;
    }
    const entry = this._opts.views?.[view3];
    this._shown = view3;
    if (entry && this._slots.length) {
      const region = this._slots.some((s) => s.region === "main") ? "main" : this._slots[0].region;
      let child = this._children.get(view3);
      if (!child) {
        const spec2 = "layout" in entry && entry.layout ? entry.layout : entry;
        const fns = "layout" in entry && entry.layout ? entry.fns : void 0;
        child = new _Layout(spec2, { ...this._opts, fns: fns || this._opts.fns, _inSlot: true });
        child._parent = this;
        this._children.set(view3, child);
      }
      for (const s of this._slots) if (s.region === region) s.fill(child);
      child.refresh();
      child._runTransitions();
    }
    if (this._opts.views) {
      const title = (name) => {
        const e = this._opts.views[name];
        return e && (e.layout || e).screens?.[0]?.title || name.charAt(0).toUpperCase() + name.slice(1);
      };
      const nav = { views: Object.keys(this._opts.views).map((name) => ({ name, title: title(name), active: name === view3 })) };
      if (view3 in this._opts.views) nav.active = { name: view3, title: title(view3) };
      publish("Nav", nav);
    }
    if (this._opts.onShow) this._opts.onShow(view3);
    return this;
  }
  /** The view shown in the slot now, or null. */
  get shown() {
    return this._shown;
  }
  /**
   * The name of the palette in force, or null if the layout has none.
   * @returns The palette's name.
   */
  palette() {
    return this._palette ? this._palette.key : null;
  }
  /** The layout's palette object, or null. */
  get palettes() {
    return this._palette;
  }
  /**
   * Adds the layout's root to a container (a window or a slot).
   * @param target The container.
   * @returns This layout.
   *
   * A layout whose screen says `textport="none"` that is not in a slot is mounted all the same and
   * `TEXTPORT_NONE` is reported: a screen is never refused, and the client supplies the player's text pane.
   */
  mount(target2) {
    if (this._spec.screens[0]?.textport === "none" && !this._opts._inSlot && !(target2 instanceof Slot)) note("TEXTPORT_NONE", this.id);
    target2.add(this.root);
    this._mounted = true;
    flush();
    this._runAnimations();
    this._runTransitions();
    return this;
  }
  /**
   * Removes the layout's root from its container.
   * @returns This layout.
   */
  unmount() {
    if (this.root.parent) this.root.parent.remove(this.root);
    this._mounted = false;
    return this;
  }
  /** Stops effects, removes the root and forgets the layout. */
  destroy() {
    this._dead = true;
    for (const an of this._anims.values()) if (an.stop) an.stop();
    for (const c of this._children.values()) c.destroy();
    this.root.dispose();
    live.delete(this);
  }
};
var DefInstance = class {
  constructor(layout2, def, node2, el) {
    __publicField(this, "layout", layout2);
    __publicField(this, "def", def);
    __publicField(this, "node", node2);
    __publicField(this, "el", el);
    __publicField(this, "_last", /* @__PURE__ */ new Map());
    __publicField(this, "_wired", /* @__PURE__ */ new Set());
  }
  _props() {
    const out = {};
    for (const p of this.def.props || []) out[p.name] = p.default;
    const raw3 = this.node.props || {};
    for (const k of Object.keys(raw3)) out[k] = this.layout.resolve(raw3[k]);
    return out;
  }
  _attrs(m, ctx) {
    const out = {};
    for (const k of Object.keys(m)) {
      let v = this.layout.resolve(m[k], ctx);
      if (typeof v === "string" && v.startsWith("@")) v = this.layout.resolve({ token: v.slice(1) }) ?? v;
      if (v !== void 0 && v !== null) out[k] = v;
    }
    return out;
  }
  update() {
    const prop = this._props();
    for (const p of this.def.parts || []) {
      const attrs = this._attrs(p.attrs, { prop, ref: p.ref });
      const k = `part|${p.ref}`;
      const j = JSON.stringify(attrs);
      if (this._last.get(k) !== j) {
        this._last.set(k, j);
        this.el.part(p.ref, attrs);
      }
    }
    for (const rep of this.def.repeats || []) {
      const rows2 = rowList(this.layout.resolve(rep.rows, { prop }));
      const out = rows2.map((r, i) => {
        const ctx = { prop, row: r.value, key: r.key, index: i };
        const row = { key: r.key, value: r.value, clickable: (rep.on || []).length > 0 };
        const parts = [];
        for (const p of rep.parts || []) {
          const attrs = this._attrs(p.attrs, { ...ctx, ref: p.ref || "" });
          if (p.ref) parts.push({ ref: p.ref, attrs });
          else row.self = { ...row.self || {}, ...attrs };
        }
        if (parts.length) row.parts = parts;
        if (rep.stepX || rep.stepY) {
          const at = { ...row.self || {} };
          if (rep.stepX) at.x = (Number(at.x) || 0) + i * rep.stepX;
          if (rep.stepY) at.y = (Number(at.y) || 0) + i * rep.stepY;
          row.self = at;
        }
        return row;
      });
      const k = `rep|${rep.ref}`;
      const j = JSON.stringify(out);
      if (this._last.get(k) !== j) {
        this._last.set(k, j);
        this.el.repeat(rep.ref, out);
        this._wireRowHits(rep);
      }
    }
  }
  _wireRowHits(rep) {
    if (this._wired.has(rep.ref) || !(rep.on && rep.on.length)) return;
    this._wired.add(rep.ref);
    this.el.on("hit", (e) => {
      const v = e.value || {};
      if (v.repeat !== rep.ref) return;
      const ev = { key: v.key, id: this.node.id, value: v.value, x: v.x, y: v.y };
      for (const a of rep.on || []) {
        if (a.emit) this.layout._emitOn(this.el, a.emit, ev);
      }
    });
  }
};
function holds(value, whenIn) {
  if (whenIn && whenIn.length) {
    if (value === void 0 || value === null) return false;
    const text2 = valueText(value).toLowerCase();
    return whenIn.some((w) => w.toLowerCase() === text2);
  }
  if (value === true || value === "true") return true;
  const n = typeof value === "number" || typeof value === "string" && value.trim() !== "" ? Number(value) : 0;
  return Number.isFinite(n) && n !== 0;
}
var TWEEN_SLOT = { rotation: "rotate", w: "width", h: "height" };
var RESTING = { x: 0, y: 0, rotate: 0, scale: 1, scaleX: 1, scaleY: 1, opacity: 1 };
function unit(n) {
  return typeof n === "number" ? `${n}u` : String(n);
}
function fnPath(layoutId2, name) {
  return `_fn.${layoutId2}.${name}`;
}
function fallbackNames(f) {
  if (!f) return ["label"];
  return Array.isArray(f) ? f : String(f).split(/\s+/).filter(Boolean);
}
function eventOf(e, el) {
  const item = e.item !== void 0 ? e.item : void 0;
  let key = e.key;
  if (key === void 0) {
    if (isObj(item)) key = item.key ?? item.id ?? item.name;
    else if (item !== void 0) key = item;
    else if (typeof e.value === "string" || typeof e.value === "number") key = e.value;
  }
  return { key, value: e.value !== void 0 ? e.value : item, id: el ? el.id : void 0, x: e.x, y: e.y };
}
function scan(v, out) {
  if (Array.isArray(v)) {
    v.forEach((x) => scan(x, out));
  } else if (isObj(v)) {
    if (isObj(v.bind) && typeof v.bind.pkg === "string") out.add(v.bind.pkg);
    if (isObj(v.by) && typeof v.by.pkg === "string") out.add(v.by.pkg);
    for (const k of Object.keys(v)) scan(v[k], out);
  }
}
function renderTemplate(v, read) {
  return render(v, read);
}
function templateExpr(v, funcs = BASE_FUNCTIONS, source = (pkg2, path) => `gmcp:${pkg2}${path ? "." + path : ""}`) {
  return nativeExpr(v, funcs, source);
}
function load2(compiled, opts = {}) {
  return new Layout(compiled, opts);
}
function loadSource(src, opts = {}) {
  const compiled = typeof src.compiled === "string" ? JSON.parse(src.compiled) : src.compiled;
  const xml2 = src.xml;
  if (xml2 === void 0 && compiled === void 0) throw new CairnError("BAD_LAYOUT", "loadSource needs xml, compiled, or both");
  let spec2;
  let how;
  const native2 = abi.layout && typeof abi.layout.parse === "function" ? abi.layout : null;
  if (compiled !== void 0) {
    spec2 = compiled;
    how = "compiled";
  } else if (native2) {
    const r = native2.parse(xml2);
    spec2 = typeof r === "string" ? JSON.parse(r) : r;
    how = "native";
  } else {
    spec2 = parseXML(xml2);
    how = "parsed";
  }
  const l = new Layout(spec2, opts);
  l.source = how;
  return l;
}
function viewBoxOf(svg3) {
  const head = /<svg[^>]*>/.exec(svg3)?.[0] ?? "";
  const box = /viewBox\s*=\s*["']([^"']+)/.exec(head)?.[1];
  if (box) {
    const v = (box.match(/[-\d.eE]+/g) ?? []).map(Number);
    if (v.length === 4 && v[2] > 0 && v[3] > 0) return v;
  }
  const w = Number(/\swidth\s*=\s*["'](\d+)/.exec(head)?.[1]);
  const h = Number(/\sheight\s*=\s*["'](\d+)/.exec(head)?.[1]);
  return [0, 0, w || 100, h || 100];
}
var SvgElement = class extends Element {
  /** Shows other SVG text in place of the old. @param svg A whole SVG document. @returns This element. */
  update(svg3) {
    svg3 = String(svg3);
    if (this.widget !== "canvas") return this;
    const box = viewBoxOf(svg3);
    batch(() => {
      this._set("viewBox", box);
      this._set("layers", [{ key: "svg", svg: svg3, x: box[0], y: box[1], w: box[2], h: box[3] }]);
    });
    return this;
  }
};
function svg(props) {
  const p = typeof props === "string" ? { svg: props } : { ...props ?? {} };
  const { svg: source, ...rest } = p;
  if (!abi.canvas) {
    reportDegraded("widget", "svg", "unsupported_widget");
    rest.text = rest.alt ?? "[picture]";
    return new SvgElement("label", "label", rest);
  }
  const el = new SvgElement("svg", "canvas", rest);
  if (source) el.update(source);
  return el;
}
function defineWidgets(src) {
  let doc = src;
  if (typeof src === "string") doc = src.trimStart().startsWith("{") ? JSON.parse(src) : parseWidgetDefsXML(src);
  const ids = [];
  for (const d of doc.defs || []) {
    defineWidget(d);
    ids.push(d.id);
  }
  return ids;
}
var layout = {
  load: load2,
  loadSource,
  parseXML,
  parseXMLChunked,
  fromDOM,
  parseWidgetDefsXML,
  parseCatalogueXML,
  parseGmcpXML,
  fnv1a,
  publish,
  ui,
  palette,
  art,
  hit: hit2,
  slot,
  defineWidget,
  defineWidgets,
  widgetDefs,
  Palette,
  Layout,
  ArtElement,
  Slot,
  svg,
  SvgElement,
  PART_ATTRS,
  rowList,
  lookup,
  renderTemplate,
  templateExpr
};

// src/widget.ts
var SAFE = /^[A-Za-z0-9_-]+$/;
var safeId = (id) => String(id).replace(/[^A-Za-z0-9_-]/g, "_");
var layoutId = (id) => "cw-" + safeId(id);
var dataName = (id) => "CW_" + safeId(id);
var windowId = (id) => "widget." + safeId(id);
var esc = (s) => String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;").replace(/'/g, "&apos;");
var bad = (m) => new CairnError("BAD_OPTION", m);
function roleOf(kind, s) {
  const r = s.role === void 0 || s.role === "" ? "chat" : String(s.role);
  if (!/^[a-z][a-z0-9-]*$/.test(r)) throw bad(`role "${r}" is not a style role name (lower-case letters, digits, -)`);
  return r;
}
var PART_KINDS = ["log", "text", "bars", "list", "buttons", "stats", "card", "form"];
var FORM_KINDS = ["log", "text", "list", "stats", "card", "form"];
var LETTER = /^[A-Za-z][A-Za-z0-9_-]*$/;
var HEX = /^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$/;
var isHex = (v) => typeof v === "string" && HEX.test(v);
var given = (v) => v !== void 0 && v !== null;
function checkId(what, id, seen, letter = false) {
  if (typeof id !== "string" || !(letter ? LETTER : SAFE).test(id)) throw bad(`${what} id "${id}" must be ${letter ? "a letter then " : ""}letters, digits, _ or -`);
  if (seen.has(id)) throw bad(`${what} id "${id}" is used twice`);
  seen.add(id);
}
function checkColour(v) {
  if (!given(v) || v === "" || isHex(v)) return;
  if (typeof v !== "string" || !/^[a-z][a-z0-9 -]*$/.test(v)) throw bad(`colour "${v}" must be the name of a style role such as "mana" or "danger", or a hex colour such as "#a03030"`);
}
var roleAttr = (colour) => !colour || isHex(colour) ? "" : ` style="${esc(colour)}"`;
var barList = (s) => s.bars ? s.bars : s.bar ? [{ ...s.bar, id: s.bar.id ?? "bar" }] : [];
function columnsOf(s) {
  const n = s.columns;
  if (!given(n)) return 3;
  if (typeof n !== "number" || !Number.isInteger(n) || n < 1 || n > 12) throw bad("columns is a whole number from 1 to 12");
  return n;
}
function formFields(f) {
  if (!f || typeof f !== "object" || !Array.isArray(f.fields) || f.fields.length === 0) throw bad("a form needs fields");
  return f.fields;
}
function bodyXml(kind, s, P, lines) {
  const title = P.title;
  const add = (l) => lines.push(l);
  const eid = (x) => P.id + x;
  const bound = (path) => `{@${P.dn}:${P.data}${path}}`;
  const gauges = (bars, seen) => {
    add(`      <vbox id="${eid("bars")}" gap="4px" style="meters">`);
    for (const b of bars) {
      checkId("bar", b.id, seen);
      checkColour(b.colour);
      if (given(b.min) && typeof b.min !== "number") throw bad("bar min is a number");
      const min = given(b.min) ? ` min="${b.min}"` : "";
      add(`        <gauge id="${eid("bar-" + b.id)}" text="${esc(b.label ?? b.id)}"${roleAttr(b.colour)}${min} value="${bound(`bars.${b.id}.value`)}" max="${bound(`bars.${b.id}.max`)}"/>`);
    }
    add("      </vbox>");
  };
  const statGrid = (stats2, seen) => {
    add(`      <grid id="${eid("stats")}" cols="${columnsOf(s)}" gap="4px" style="stats">`);
    for (const st of stats2) {
      checkId("stat", st.id, seen, true);
      checkColour(st.colour);
      add(`        <vbox id="${eid("stat-" + st.id)}" gap="0px">`);
      add(`          <label id="${eid(`stat-${st.id}-label`)}" text="${esc(st.label ?? st.id)}"/>`);
      add(`          <label id="${eid(`stat-${st.id}-value`)}"${roleAttr(st.colour)} text="${bound(`stats.${st.id}`)}"/>`);
      add("        </vbox>");
    }
    add("      </grid>");
  };
  if (given(s.form) || kind === "form") {
    if (!FORM_KINDS.includes(kind)) throw bad(`a ${kind} widget takes no form`);
    const f = kind === "form" ? s : s.form;
    const fields2 = formFields(f);
    const box = fields2.length === 1 ? "hbox" : "vbox";
    add(`      <${box} id="${eid("form")}" gap="4px" style="actions">`);
    const seen = /* @__PURE__ */ new Set();
    for (const fl of fields2) {
      checkId("field", fl.id, seen, true);
      const label = fl.label ? ` label="${esc(fl.label)}"` : "";
      const hint = fl.placeholder ? ` placeholder="${esc(fl.placeholder)}"` : "";
      const secret = fl.secret ? ' secret="true"' : "";
      add(`        <input id="${eid("field-" + fl.id)}" weight="1"${label}${hint}${secret}/>`);
    }
    if (f.button !== false) add(`        <button id="${eid("submit")}" text="${esc(f.button ?? "Send")}"/>`);
    add(`      </${box}>`);
  }
  if (kind === "log") add(`      <log id="${eid("lines")}" weight="1" style="messages" label="${esc(title)}" rows="${bound("rows")}"/>`);
  else if (kind === "text") add(`      <label id="${eid("text")}" weight="1" label="${esc(title)}" text="${bound("text")}"/>`);
  else if (kind === "bars") gauges(s.bars ?? [], /* @__PURE__ */ new Set());
  else if (kind === "list") {
    const cols = s.columns ?? [];
    if (cols.length === 0) add(`      <list id="${eid("rows")}" weight="1" label="${esc(title)}" rows="${bound("rows")}"/>`);
    else {
      add(`      <table id="${eid("rows")}" weight="1" style="members" label="${esc(title)}" rows="${bound("rows")}" selectable="true">`);
      for (const c of cols) {
        if (typeof c.key !== "string" || !SAFE.test(c.key)) throw bad(`column key "${c.key}" must be letters, digits, _ or -`);
        add(`        <column key="${c.key}" title="${esc(c.title ?? c.key)}"/>`);
      }
      add("      </table>");
    }
  } else if (kind === "buttons") {
    const box = P.dock === "top" || P.dock === "bottom" || P.dock === "float" || P.dock === void 0 || P.dock === "" ? "hbox" : "vbox";
    add(`      <${box} id="${eid("items")}" gap="4px" style="actions">`);
    (s.items ?? []).forEach((it, i) => {
      if (typeof it.label !== "string" || it.label === "") throw bad(`button ${i + 1} needs a label`);
      const tip = it.tip ? ` tip="${esc(it.tip)}"` : "";
      add(`        <button id="${eid("item-" + (i + 1))}" text="${esc(it.label)}"${tip}/>`);
    });
    add(`      </${box}>`);
  } else if (kind === "stats") {
    if (!Array.isArray(s.stats) || s.stats.length === 0) throw bad("stats needs stats = { {id, label, value} }");
    statGrid(s.stats, /* @__PURE__ */ new Set());
  } else if (kind === "card") {
    add(`      <hbox id="${eid("head")}" gap="8px">`);
    if (given(s.picture)) {
      const alt = s.alt ?? s.name ?? title;
      add(`        <image id="${eid("picture")}" size="${esc(s.pictureSize ?? "64px")}" fit="contain" alt="${esc(alt)}" src="${bound("picture")}"/>`);
    }
    add(`        <vbox id="${eid("who")}" weight="1" gap="2px">`);
    add(`          <label id="${eid("name")}" style="strong" text="${bound("name")}"/>`);
    add(`          <label id="${eid("subtitle")}" style="dim" text="${bound("subtitle")}"/>`);
    add("        </vbox>");
    add("      </hbox>");
    const seen = /* @__PURE__ */ new Set(["name", "subtitle", "picture"]);
    const bars = barList(s);
    if (bars.length) gauges(bars, seen);
    if (s.stats && s.stats.length) statGrid(s.stats, seen);
  }
}
function tabList(s) {
  if (!Array.isArray(s.tabs) || s.tabs.length === 0) throw bad("tabs needs tabs = { {id, title, kind, ...} }");
  const seen = /* @__PURE__ */ new Set();
  for (const t of s.tabs) {
    if (!t || typeof t !== "object") throw bad("a tab is a table {id, title, kind, ...}");
    checkId("tab", t.id, seen, true);
    if (!PART_KINDS.includes(t.kind ?? "log")) throw bad(`tab kind "${t.kind}" is not one of ${PART_KINDS.join(", ")}`);
  }
  return s.tabs;
}
function widgetXml(kind, s) {
  const lid = layoutId(s.id);
  const dn = dataName(s.id);
  const title = s.title === void 0 || s.title === "" ? s.id : s.title;
  const r = roleOf(kind, s);
  const lines = [`    <vbox id="body" weight="1" gap="6px" style="widget ${r}" label="${esc(title)}">`];
  if (kind === "tabs") {
    lines.push('      <tabs id="tabs" weight="1">');
    for (const t of tabList(s)) {
      const tt = t.title === void 0 || t.title === "" ? t.id : t.title;
      lines.push(`      <vbox id="tab-${t.id}" gap="6px" label="${esc(tt)}">`);
      bodyXml(t.kind ?? "log", t, { dn, data: `tabs.${t.id}.`, id: `${t.id}.`, title: tt, dock: "float" }, lines);
      lines.push("      </vbox>");
    }
    lines.push("      </tabs>");
  } else bodyXml(kind, s, { dn, data: "", id: "", title, dock: s.dock }, lines);
  lines.push("    </vbox>");
  return `<?xml version="1.0" encoding="UTF-8"?>
<layout xmlns="http://waypointmu.net/gmcp-plus/1" format="1" id="${lid}" version="1.0.0">
  <screen id="${lid}" title="${esc(title)}">
${lines.join("\n")}
  </screen>
</layout>
`;
}
function barDocs(list) {
  const bars = {};
  for (const b of list) bars[b.id] = { value: typeof b.value === "number" ? b.value : 0, max: typeof b.max === "number" ? b.max : 100 };
  return bars;
}
function statDocs(list) {
  const stats2 = {};
  for (const st of list) stats2[st.id] = st.value ?? "";
  return stats2;
}
function widgetDoc(kind, s) {
  if (kind === "log" || kind === "list") return { rows: [] };
  if (kind === "text") return { text: s.text ?? "" };
  if (kind === "bars") {
    const bars = {};
    for (const b of s.bars ?? []) bars[b.id] = { value: 0, max: typeof b.max === "number" ? b.max : 100 };
    return { bars };
  }
  if (kind === "stats") return { stats: statDocs(s.stats ?? []) };
  if (kind === "card") {
    const d = { name: s.name ?? "", subtitle: s.subtitle ?? "" };
    if (given(s.picture)) d.picture = s.picture;
    const bars = barList(s);
    if (bars.length) d.bars = barDocs(bars);
    if (s.stats && s.stats.length) d.stats = statDocs(s.stats);
    return d;
  }
  if (kind === "tabs") {
    const tabs = {};
    for (const t of s.tabs ?? []) {
      const d = widgetDoc(t.kind ?? "log", t);
      if (Object.keys(d).length) tabs[t.id] = d;
    }
    return { tabs };
  }
  return {};
}
var templates = { widgetXml, widgetDoc, layoutId, dataName, windowId };
var registrar = null;
function registerUserWidget(info) {
  let fn2 = null;
  const mine = registrar ? registrar(info) : void 0;
  const h = {
    onToggle(f) {
      fn2 = f;
      if (mine && mine.onToggle) mine.onToggle(f);
    },
    update(i) {
      if (mine && mine.update) mine.update(i);
    },
    remove() {
      if (mine && mine.remove) mine.remove();
    },
    toggle(on, world) {
      if (fn2) fn2(on, world);
    }
  };
  return h;
}
function setRegistrar(fn2) {
  registrar = fn2;
}
function stable(v) {
  if (v === null || typeof v !== "object") return JSON.stringify(v);
  if (Array.isArray(v)) return "[" + v.map(stable).join(",") + "]";
  return "{" + Object.keys(v).filter((k) => v[k] !== void 0).sort().map((k) => JSON.stringify(k) + ":" + stable(v[k])).join(",") + "}";
}
function header(info) {
  const rules = info.rules ?? {};
  const region = info.region !== void 0 ? info.region : info.dock === "float" ? "" : info.dock ?? "";
  const h = { name: info.name ?? info.title ?? "", icon: info.icon ?? "", region };
  if (rules.when) h.when = rules.when;
  if (rules.never) h.never = rules.never;
  for (const k of Object.keys(h)) if (h[k] === "") delete h[k];
  return "// @widget " + stable(h);
}
var DOCKS = ["left", "right", "top", "bottom", "float"];
var EVENTS = ["click", "close", "show", "hide", "submit", "tab"];
var depth = 0;
var reg = /* @__PURE__ */ new Map();
var changeListeners = [];
function emitChange(type, w, reason) {
  const e = { type, id: w.id, world: w._world, info: w.info() };
  if (reason) e.reason = reason;
  for (const fn2 of [...changeListeners]) {
    try {
      fn2(e);
    } catch (err) {
      log("error", `cairn.widget.onChange: ${String(err?.message ?? err)}`);
    }
  }
}
function clock() {
  const d = /* @__PURE__ */ new Date();
  return String(d.getHours()).padStart(2, "0") + ":" + String(d.getMinutes()).padStart(2, "0");
}
function normRows(rows2) {
  return (rows2 ?? []).map((r) => {
    if (r === null || typeof r !== "object") return { text: String(r) };
    return r.text !== void 0 ? r : { ...r, text: String(r.name ?? "") };
  });
}
var COLOURS_KEY = "cairn.widget.colours";
var COLOUR_COMMAND = "widgetcolours";
var coloursOn = true;
var coloursSet = false;
var coloursReady = false;
var STYLE_KEYS = ["background", "text", "accent", "border", "caption", "smallCaps"];
var why = (e) => String(e?.message ?? e);
function checkStyle(st) {
  if (!given(st)) return;
  if (typeof st !== "object") throw bad("style is a table {background, text, accent, border, caption, smallCaps}");
  for (const k of Object.keys(st).sort()) {
    if (!STYLE_KEYS.includes(k)) throw bad(`style has no "${k}"`);
    if (k !== "smallCaps" && !isHex(st[k])) throw bad(`style.${k} must be a hex colour such as "#a03030"`);
  }
}
function hasHex(o) {
  const st = o.style;
  if (st && (st.background || st.text || st.accent || st.border || st.caption)) return true;
  return [barList(o), o.stats ?? [], o.tabs ?? []].some((list) => list.some((x) => isHex(x.colour) || x.kind !== void 0 && hasHex(x)));
}
function restyle() {
  for (const w of reg.values()) w._redraw();
}
function applyColours(on) {
  if (on === coloursOn) return;
  coloursOn = on;
  restyle();
}
function colours(on) {
  if (on !== void 0) {
    coloursSet = true;
    const warn = (e) => log("warn", `cairn.widget: store: ${why(e)}`);
    try {
      Promise.resolve(store.set(COLOURS_KEY, on ? "on" : "off")).catch(warn);
    } catch (e) {
      warn(e);
    }
    applyColours(!!on);
  }
  return coloursOn;
}
function readyColours() {
  if (coloursReady) return;
  coloursReady = true;
  const warn = (e) => log("warn", `cairn.widget: store: ${why(e)}`);
  try {
    Promise.resolve(store.get(COLOURS_KEY)).then((v) => {
      if (!coloursSet && v === "off") applyColours(false);
    }, warn);
  } catch (e) {
    warn(e);
  }
  try {
    command.add(COLOUR_COMMAND, (rest) => {
      const word = (/^\s*(\S*)/.exec(rest ?? "")?.[1] ?? "").toLowerCase();
      if (word === "on") colours(true);
      else if (word === "off") colours(false);
      else colours(!coloursOn);
    });
  } catch (e) {
    log("warn", `cairn.widget: no ${COLOUR_COMMAND} command: ${why(e)}`);
  }
}
var Widget = class _Widget {
  /** @internal Use `cairn.widget.<kind>`. */
  constructor(kind, o) {
    /** The id. */
    __publicField(this, "id");
    /** `log`, `text`, `bars`, `list`, `buttons` or `layout`. */
    __publicField(this, "kind");
    /** @internal */
    __publicField(this, "_world");
    __publicField(this, "_o");
    __publicField(this, "_xml");
    __publicField(this, "_doc");
    __publicField(this, "_title");
    __publicField(this, "_desc");
    __publicField(this, "_icon");
    __publicField(this, "_rules");
    __publicField(this, "_settings");
    __publicField(this, "_handlers", {});
    __publicField(this, "_offs", []);
    __publicField(this, "_win", null);
    __publicField(this, "_layout", null);
    __publicField(this, "_on", false);
    __publicField(this, "_closed", false);
    __publicField(this, "_rebind", false);
    __publicField(this, "_handle", null);
    __publicField(this, "_warned", false);
    __publicField(this, "_bindings", {});
    __publicField(this, "_form", {});
    __publicField(this, "_parts", /* @__PURE__ */ new Map());
    __publicField(this, "_sel");
    /** @internal Set on a tab only: the widget it belongs to. */
    __publicField(this, "_parent");
    __publicField(this, "_coloured", false);
    if (o === null || typeof o !== "object") throw bad(`cairn.widget.${kind} takes an options table`);
    if (typeof o.id !== "string" || o.id === "") throw bad(`cairn.widget.${kind}: id is required`);
    if (o.dock !== void 0 && !DOCKS.includes(o.dock)) throw bad(`dock "${o.dock}" is not one of ${DOCKS.join(", ")}`);
    if (o.gag && !(typeof o.match !== "undefined")) throw bad("gag needs match");
    checkStyle(o.style);
    this.id = o.id;
    this.kind = kind;
    this._o = o;
    this._world = o.world ?? "";
    this._title = o.title ?? o.id;
    this._desc = o.description ?? "";
    this._icon = o.icon ?? "";
    this._rules = o.rules ?? {};
    this._settings = o.settings ?? [];
    if (kind === "layout") {
      if (typeof o.xml !== "string" && o.compiled === void 0) throw bad("cairn.widget.fromLayout: xml is required");
      this._xml = o.xml ?? "";
      this._doc = {};
      for (const k of Object.keys(o.bindings ?? {})) this._bindings[k] = o.bindings[k];
    } else {
      this._xml = widgetXml(kind, { ...o, title: this._title });
      this._doc = widgetDoc(kind, o);
    }
    if (kind === "tabs") {
      for (const t of o.tabs) {
        if (t.gag) throw bad("gag is not for a tab");
        const doc = this._doc.tabs[t.id] ?? {};
        const part = Object.assign(Object.create(_Widget.prototype), { id: t.id, kind: t.kind ?? "log", _o: t, _doc: doc, _parent: this, _form: {}, _warned: false, _closed: false });
        part._push = () => this._push();
        part._save = () => this._save();
        this._parts.set(t.id, part);
      }
      if (given(o.selected) && !this._parts.has(o.selected)) throw bad(`no tab "${o.selected}"`);
      this._sel = o.selected ?? o.tabs[0].id;
    }
    for (const p of kind === "tabs" ? [...this._parts.values()] : [this]) {
      const f = formOf(p);
      if (f && typeof f === "object") for (const fl of f.fields ?? []) p._form[fl.id] = String(fl.value ?? "");
    }
    this._coloured = kind !== "layout" && hasHex(o);
    if (o.timer !== void 0 && typeof o.tick !== "function") throw bad("timer needs tick = function");
    if (o.gag && !client.can("triggers")) throw new CairnError("UNSUPPORTED", "gag needs cairn.triggers, which this host does not have (cairn-lua: not supported)");
  }
  /** @internal Starts the widget: registers it, listens to its sources and opens it unless `show` is false. */
  _start() {
    const key = this._world + "/" + this.id;
    const old = reg.get(key);
    if (old) old._end("replaced");
    reg.set(key, this);
    this._handle = registerUserWidget(this.info());
    this._handle.onToggle((on) => {
      if (on) this.show();
      else this.hide();
    });
    this._rebind = depth === 0;
    if (this._coloured) readyColours();
    this._wire();
    emitChange("add", this);
    if (this._o.show !== false) this.show();
  }
  // -- sources ------------------------------------------------------------------------------
  _cb(fn2) {
    return (...a) => {
      if (this._closed) return;
      depth++;
      try {
        this._bindNow();
        fn2(...a);
      } finally {
        depth--;
      }
    };
  }
  // A window made outside any callback has no world (cairn-lua, WaypointMU 0.1): at the first callback it is made again, bound.
  _bindNow() {
    if (!this._rebind) return;
    this._rebind = false;
    if (this._win) {
      this._shut(false);
      this._open();
    }
  }
  // The game lines and GMCP messages of the widget, or of one of its tabs (`part`).
  _wireSources(part) {
    const o = part._o;
    if (o.match !== void 0) {
      const test = matcher(o.match);
      const feed = (text2) => {
        const r = test(text2);
        if (r === void 0) return;
        if (part.kind === "log") part.add(r);
        else if (part.kind === "text") part.set(typeof r === "string" ? r : r.text);
      };
      if (o.gag) {
        const h = triggers.add({ pattern: "^", style: "regex", kind: "line", fn: this._cb((ev) => {
          const t = ev.line;
          if (test(t) !== void 0) {
            feed(t);
            line.gag();
          }
        }) });
        this._offs.push(() => triggers.remove(h));
      } else {
        const h = game.on("line", this._cb((t) => feed(t)));
        this._offs.push(() => game.off(h));
      }
    }
    if (o.gmcp !== void 0) {
      const name = typeof o.gmcp === "string" ? o.gmcp : o.gmcp.name;
      const h = gmcp.on(name, this._cb((v) => part._fromGmcp(v)));
      this._offs.push(() => gmcp.off(h));
    }
  }
  _wire() {
    const o = this._o;
    this._wireSources(this);
    for (const part of this._parts.values()) this._wireSources(part);
    if (o.timer !== void 0) {
      const h = timer.every(Number(o.timer), this._cb(() => o.tick(this)));
      this._offs.push(() => timer.cancel(h));
    }
    if (o.store !== void 0) {
      Promise.resolve(store.get(o.store)).then((v) => {
        if (!this._closed && v !== void 0 && v !== null) this._restore(v);
      }, (e) => log("warn", `cairn.widget ${this.id}: store: ${String(e?.message ?? e)}`));
    }
  }
  _fromGmcp(v) {
    const o = this._o;
    const fmt = typeof o.gmcp === "object" ? o.gmcp.format : o.format;
    if (typeof fmt === "function") {
      const r = fmt(v, this);
      if (r === void 0 || r === null) return;
      if (this.kind === "log") (Array.isArray(r) ? r : [r]).forEach((x) => this.add(x));
      else if (this.kind === "text") this.set(String(r));
      else if (this.kind === "list") this.rows(r);
      else if (this.kind === "bars" || this.kind === "stats" || this.kind === "card") this.set(r);
      return;
    }
    if (this.kind === "log" && (typeof v === "string" || typeof v === "number")) this.add(String(v));
    else if (this.kind === "log" && Array.isArray(v)) v.forEach((x) => this.add(String(x)));
    else if (this.kind === "text" && (typeof v === "string" || typeof v === "number")) this.set(String(v));
    else if (this.kind === "list" && Array.isArray(v)) this.rows(v);
    else if (this.kind === "bars" && v && typeof v === "object") {
      for (const b of o.bars ?? []) {
        if (typeof b.value !== "string") continue;
        const max = typeof b.max === "string" ? v[b.max] : b.max;
        if (typeof v[b.value] === "number") this.set(b.id, v[b.value], typeof max === "number" ? max : void 0);
      }
    } else if ((this.kind === "stats" || this.kind === "card") && v && typeof v === "object") {
      const patch = {};
      const bars = {};
      const stats2 = {};
      if (this.kind === "card") {
        for (const k of ["name", "subtitle", "picture"]) {
          const field = o.fields?.[k];
          if (field && given(v[field])) patch[k] = v[field];
        }
        for (const b of barList(o)) {
          if (typeof b.value === "string" && typeof v[b.value] === "number") {
            const max = typeof b.max === "string" ? v[b.max] : b.max;
            bars[b.id] = { value: v[b.value], max: typeof max === "number" ? max : void 0 };
          }
        }
      }
      for (const st of o.stats ?? []) {
        const x = v[st.field ?? st.id];
        if (given(x)) stats2[st.id] = x;
      }
      const any = (t) => Object.keys(t).length > 0;
      if (this.kind === "stats") {
        if (any(stats2)) this.set(stats2);
      } else {
        if (any(bars)) patch.bars = bars;
        if (any(stats2)) patch.stats = stats2;
        if (any(patch)) this.set(patch);
      }
    } else if (!this._warned) {
      this._warned = true;
      log("warn", `cairn.widget ${this.id}: gmcp ${String(typeof o.gmcp === "string" ? o.gmcp : o.gmcp.name)} sent a value this widget cannot show; give it a format function`);
    }
  }
  _restore(v) {
    if (this.kind === "log" && Array.isArray(v)) this._setLines(v);
    else if (this.kind === "text") this.set(String(v));
    else if (this.kind === "list" && Array.isArray(v)) this.rows(v);
    else if ((this.kind === "bars" || this.kind === "stats" || this.kind === "card") && typeof v === "object") this.set(v);
    else if (this.kind === "tabs" && v && typeof v === "object") {
      for (const part of this._parts.values()) if (given(v[part.id])) part._restore(v[part.id]);
    }
  }
  _save() {
    const key = this._o.store;
    if (key === void 0 || this._closed) return;
    let v;
    if (this.kind === "tabs") {
      v = {};
      for (const part of this._parts.values()) v[part.id] = content(part);
    } else {
      v = content(this);
      if (v === void 0) return;
    }
    Promise.resolve(store.set(key, v)).catch((e) => log("warn", `cairn.widget ${this.id}: store: ${String(e?.message ?? e)}`));
  }
  // -- content ------------------------------------------------------------------------------
  _push() {
    if (this._layout && this.kind !== "layout") publish(dataName(this.id), this._doc);
  }
  _setLines(lines) {
    this._doc.rows = [];
    for (const l of lines) this._addRow(l);
    this._push();
  }
  _addRow(line2) {
    const o = this._o;
    const r = typeof line2 === "object" && line2 !== null ? line2 : { text: String(line2) };
    const row = { time: r.time ?? (o.time ? typeof o.time === "function" ? String(o.time()) : clock() : ""), before: r.before ?? "", who: r.who ?? "", text: String(r.text ?? "") };
    this._doc.rows.push(row);
    const max = o.max ?? 200;
    if (this._doc.rows.length > max) this._doc.rows.splice(0, this._doc.rows.length - max);
  }
  /** Log: adds a line (a string, or `{text, who, before, time}`). @param line The line. @returns This widget. */
  add(line2) {
    if (this.kind !== "log") throw bad(`add is for log widgets, not ${this.kind}`);
    this._addRow(line2);
    this._push();
    this._save();
    return this;
  }
  /** Log: removes every line. @returns This widget. */
  clear() {
    if (this.kind === "log") this._setLines([]);
    else if (this.kind === "list") this.rows([]);
    else if (this.kind === "text") this.set("");
    this._save();
    return this;
  }
  /**
   * Sets what the widget shows. Text: `set(text)`. Bars: `set(id, value, max?)` or `set({id: {value, max}})`.
   * Log: `set(lines)` replaces the lines. List: `set(rows)` is `rows(rows)`. From a layout: `set(name, doc)` republishes the
   * local data package `name`.
   * @returns This widget.
   */
  set(...args) {
    const [a, b, c] = args;
    if (this.kind === "text") this._doc.text = String(a ?? "");
    else if (this.kind === "bars") {
      const put = (id, value, max) => {
        const cur = this._doc.bars[id];
        if (!cur) throw bad(`no bar "${id}" in widget ${this.id}`);
        cur.value = Number(value);
        if (max !== void 0) cur.max = Number(max);
      };
      if (typeof a === "string") put(a, b, c);
      else if (a && typeof a === "object") for (const id of Object.keys(a)) put(id, a[id].value, a[id].max);
    } else if (this.kind === "stats") {
      if (typeof a === "string") this._putStat(a, b);
      else if (a && typeof a === "object") for (const id of Object.keys(a).sort()) this._putStat(id, a[id]);
    } else if (this.kind === "card") {
      if (typeof a === "string") this._putCard(a, b, c);
      else if (a && typeof a === "object") {
        for (const k of ["name", "subtitle", "picture"]) if (given(a[k])) this._putCard(k, a[k]);
        for (const id of Object.keys(a.bars ?? {}).sort()) this._putCard(id, a.bars[id].value, a.bars[id].max);
        for (const id of Object.keys(a.stats ?? {}).sort()) this._putCard(id, a.stats[id]);
      }
    } else if (this.kind === "form") return this.fill(typeof a === "string" ? { [a]: b } : a);
    else if (this.kind === "tabs") throw bad('a tabs widget is set tab by tab: w:tab("id"):set(...)');
    else if (this.kind === "log") {
      this._setLines(Array.isArray(a) ? a : []);
      this._save();
      return this;
    } else if (this.kind === "list") return this.rows(a);
    else if (this.kind === "layout") {
      publish(String(a), b);
      this._bindings[String(a)] = b;
      return this;
    } else throw bad(`set is not for ${this.kind} widgets`);
    this._push();
    this._save();
    return this;
  }
  _putBar(id, value, max) {
    const cur = this._doc.bars?.[id];
    if (!cur) throw bad(`no bar "${id}" in widget ${this.id}`);
    cur.value = Number(value);
    if (given(max)) cur.max = Number(max);
  }
  _putStat(id, value) {
    if (this._doc.stats?.[id] === void 0) throw bad(`no stat "${id}" in widget ${this.id}`);
    this._doc.stats[id] = value ?? "";
  }
  _putCard(key, value, max) {
    if (key === "name" || key === "subtitle") this._doc[key] = String(value ?? "");
    else if (key === "picture") {
      if (!given(this._o.picture)) throw bad('this card has no picture: give picture = "" when you make it');
      this._doc.picture = String(value ?? "");
      if (/^https?:/.test(this._doc.picture)) log("warn", `cairn.widget ${this.id}: the client does not load web pictures; give a data:image/ URL`);
    } else if (this._doc.bars?.[key]) this._putBar(key, value, max);
    else if (this._doc.stats?.[key] !== void 0) this._putStat(key, value);
    else throw bad(`no field, bar or stat "${key}" in widget ${this.id}`);
  }
  /** List: replaces the rows (strings, or tables with `text` and any other fields). @param rows The rows. @returns This widget. */
  rows(rows2) {
    if (this.kind !== "list") throw bad(`rows is for list widgets, not ${this.kind}`);
    this._doc.rows = normRows(rows2);
    this._push();
    this._save();
    return this;
  }
  // -- forms and tabs -----------------------------------------------------------------------
  /** A form (a form widget, or the `form` of a widget): the values of its fields as the player last left them. @returns Field id to text. */
  values() {
    if (!formOf(this)) throw bad(`${this.id} has no form`);
    return { ...this._form };
  }
  /** Puts text into fields of the form. @param values Field id to text. @returns This widget. */
  fill(values) {
    if (!formOf(this)) throw bad(`${this.id} has no form`);
    const top = this._parent ?? this;
    for (const id of Object.keys(values ?? {}).sort()) {
      if (this._form[id] === void 0) throw bad(`no field "${id}" in ${this.id}`);
      this._form[id] = String(values[id]);
      const el = top._layout?.root.find(`${layoutId(top.id)}:${this._parent ? this.id + "." : ""}field-${id}`);
      if (el) el.set({ value: this._form[id] });
    }
    return this;
  }
  /**
   * Tabs: the content of one tab, with the methods of its kind (`add`, `clear`, `set`, `rows`, `values`, `fill`).
   * @param id The tab's id.
   * @returns The tab.
   */
  tab(id) {
    const p = this._parts.get(id);
    if (!p) throw bad(`no tab "${id}" in widget ${this.id}`);
    return p;
  }
  /** Tabs: shows a tab. @param id The tab's id. @returns This widget. */
  select(id) {
    this.tab(id);
    this._sel = id;
    const el = this._layout?.root.find(`${layoutId(this.id)}:tabs`);
    if (el) el.set({ selected: `${layoutId(this.id)}:tab-${id}` });
    return this;
  }
  /** The id of the tab shown, for a tabs widget. @returns The id, or undefined. */
  selected() {
    return this._sel;
  }
  _submit(part) {
    const f = formOf(part);
    const values = { ...part._form };
    let send;
    if (typeof f.send === "string") {
      send = f.send.replace(/\{([A-Za-z0-9_-]+)\}/g, (_m, k) => (values[k] ?? "").replace(/[\x00-\x1f\x7f]+/g, " ")).trim() || void 0;
    }
    const e = { values };
    if (part._parent) e.tab = part.id;
    this._emitSend("submit", e, send);
  }
  // -- window -------------------------------------------------------------------------------
  /**
   * Sets the window's size, now and each time it is opened. For a docked window it is a proposal: the player's own dock
   * depth wins.
   * @param size `{ w: "26%", h: "40%" }`; a side left out stays.
   * @returns This widget.
   */
  setSize(size) {
    if (!size || typeof size !== "object" || !given(size.w) && !given(size.h)) throw bad("a size is {w, h} as lengths");
    const old = this._o.size ?? this._defaultSize();
    this._o = { ...this._o, size: { w: size.w ?? old.w, h: size.h ?? old.h } };
    if (this._win) this._win.resize(this._o.size);
    if (!this._closed) {
      this._handle?.update(this.info());
      emitChange("info", this);
    }
    return this;
  }
  /** Moves the window: to a dock edge, or `"float"`. It leaves its tab group. @param dock The dock. @returns This widget. */
  setDock(dock) {
    if (!DOCKS.includes(dock)) throw bad(`dock "${dock}" is not one of ${DOCKS.join(", ")}`);
    const stacked = this._o.stack !== void 0 || this._o.tab !== void 0;
    this._o = { ...this._o, dock, stack: void 0, tab: void 0 };
    if (this._win) {
      if (stacked) {
        this._shut(false);
        this._open();
      } else if (dock === "float") this._win.float();
      else this._win.dockTo(dock);
    }
    if (!this._closed) {
      this._handle?.update(this.info());
      emitChange("info", this);
    }
    return this;
  }
  /**
   * Puts this widget's window in the same spot as another widget's: the client draws them as one stack with tabs.
   * It takes the other's dock. The `stack` option does the same from the start.
   * @param other The other widget, or its id.
   * @returns This widget.
   */
  stackWith(other) {
    const o = typeof other === "object" ? other : reg.get(this._world + "/" + other);
    if (!o || o === this || o._closed || this._closed) throw bad(`no widget "${typeof other === "object" ? other.id : other}" to stack with`);
    let group = o._o.stack ?? o._o.tab;
    if (group === void 0 || group === "") {
      group = "tabs:" + windowId(o.id);
      o._o = { ...o._o, stack: group };
    }
    this._o = { ...this._o, stack: group, tab: void 0, dock: o._o.dock };
    if (this._win && o._win) this._win.tabWith(o._win);
    this._handle?.update(this.info());
    emitChange("info", this);
    return this;
  }
  /** Takes this widget out of its stack; it keeps its dock. @returns This widget. */
  unstack() {
    if (this._o.stack === void 0 && this._o.tab === void 0) return this;
    return this.setDock(this._o.dock ?? "right");
  }
  _defaultSize() {
    return this._o.dock === "float" ? { w: "30%", h: "30%" } : { w: "26%", h: "30%" };
  }
  /** @internal Reopens a coloured widget after the colour setting changed. */
  _redraw() {
    if (!this._win || !this._coloured) return;
    this._shut(false);
    this._open();
  }
  _winSpec() {
    const o = this._o;
    const dock = o.dock ?? "right";
    const size = o.size ?? this._defaultSize();
    const spec2 = { id: windowId(this.id), title: this._title, role: o.role ?? this.kind, label: this._title, size };
    const group = o.stack ?? o.tab;
    if (group !== void 0 && group !== "") {
      spec2.tabGroup = String(group);
      if (dock === "float") spec2.surface = "tab";
      else {
        spec2.surface = "dock";
        spec2.dock = dock;
      }
    } else if (dock === "float") spec2.surface = "float";
    else {
      spec2.surface = "dock";
      spec2.dock = dock;
    }
    return spec2;
  }
  _build() {
    if (this.kind === "layout") {
      for (const k of Object.keys(this._bindings)) publish(k, this._bindings[k]);
      return loadSource({ xml: this._xml || void 0, compiled: this._o.compiled }, this._o.layoutOptions ?? {});
    }
    publish(dataName(this.id), this._doc);
    const l = loadSource({ xml: this._xml });
    this._wireElements(l);
    this._decorate(l);
    return l;
  }
  _wireBody(l, part) {
    const top = !!part._parent;
    const prefix = `${layoutId(this.id)}:${top ? part.id + "." : ""}`;
    const o = part._o;
    const find = (x) => l.root.find(prefix + x);
    const tagged = (e) => {
      if (top) e.tab = part.id;
      return e;
    };
    const f = formOf(part);
    if (f) {
      for (const fl of f.fields) {
        const el = find("field-" + fl.id);
        if (!el) continue;
        const keep = (e) => {
          if (typeof e.value === "string") part._form[fl.id] = e.value;
        };
        el.on("change", keep);
        el.on("submit", (e) => {
          keep(e);
          this._submit(part);
          if (f.keep) el.set({ value: part._form[fl.id] });
        });
      }
      const b = find("submit");
      if (b) b.on("click", () => this._submit(part));
    }
    if (part.kind === "buttons") {
      (o.items ?? []).forEach((it, i) => {
        const el = find(`item-${i + 1}`);
        if (el) el.on("click", () => this._emitSend("click", tagged({ id: it.id ?? String(i + 1), index: i + 1, label: it.label, send: it.send }), it.send));
      });
    } else if (part.kind === "list") {
      const el = find("rows");
      if (el) el.on("select", (e) => {
        const v = e && e.value;
        const idx = typeof v === "number" ? v : void 0;
        const row = v && typeof v === "object" ? v : idx !== void 0 ? part._doc.rows[idx - 1] ?? part._doc.rows[idx] : void 0;
        const tpl = o.send;
        this._emitSend("click", tagged({ index: idx, row }), typeof tpl === "string" && row ? tpl.replace(/\{(\w+)\}/g, (_m, k) => String(row[k] ?? "")) : void 0);
      });
    }
  }
  _wireElements(l) {
    if (this.kind !== "tabs") {
      this._wireBody(l, this);
      return;
    }
    const parts = [...this._parts.values()];
    for (const part of parts) this._wireBody(l, part);
    const el = l.root.find(`${layoutId(this.id)}:tabs`);
    if (el) el.on("select", (e) => {
      const v = e && e.value;
      const part = v && typeof v === "object" ? parts[Number(v.index)] : void 0;
      if (!part) return;
      this._sel = part.id;
      this._emitSend("tab", { id: part.id, index: v.index + 1, label: v.label });
    });
  }
  // The text templates, form values, selected tab and colours: what the XML does not carry.
  _decorate(l) {
    const lid = layoutId(this.id) + ":";
    const theme = this._o.style ?? {};
    const colour = coloursOn;
    const styled = (node2, style) => {
      if (Object.keys(style).length === 0) return;
      const el = l.root.find(lid + node2);
      if (el) el.set({ style });
    };
    if (colour) {
      const body = {};
      if (theme.background) body["color.bg"] = theme.background;
      if (theme.text) body["color.text"] = theme.text;
      if (theme.accent) body["color.accent"] = theme.accent;
      if (theme.caption) body["color.dim"] = theme.caption;
      if (theme.border) {
        body["color.border"] = theme.border;
        body.border = { w: 1, style: "solid", color: theme.border };
      }
      styled("body", body);
    }
    const caption = (node2) => {
      const style = {};
      if (colour && theme.caption) style.color = theme.caption;
      if (theme.smallCaps) style.css = { "font-variant": "small-caps" };
      styled(node2, style);
    };
    for (const part of this.kind === "tabs" ? [...this._parts.values()] : [this]) {
      const prefix = part._parent ? part.id + "." : "";
      const o = part._o;
      const bars = part.kind === "bars" ? o.bars ?? [] : part.kind === "card" ? barList(o) : [];
      for (const b of bars) {
        const el = l.root.find(lid + prefix + "bar-" + b.id);
        if (el && b.text) el.set({ text: b.text });
        const style = {};
        if (colour && isHex(b.colour)) style.fill = b.colour;
        if (theme.smallCaps) style.css = { "font-variant": "small-caps" };
        styled(prefix + "bar-" + b.id, style);
      }
      if (part.kind === "stats" || part.kind === "card") {
        for (const st of o.stats ?? []) {
          caption(`${prefix}stat-${st.id}-label`);
          if (colour && isHex(st.colour)) styled(`${prefix}stat-${st.id}-value`, { color: st.colour });
        }
      }
      if (part.kind === "card") caption(prefix + "subtitle");
      const f = formOf(part);
      if (f) {
        for (const fl of f.fields) {
          const el = l.root.find(lid + prefix + "field-" + fl.id);
          if (el && part._form[fl.id] !== "") el.set({ value: part._form[fl.id] });
        }
      }
    }
    if (this.kind === "tabs") {
      const el = l.root.find(lid + "tabs");
      if (el) el.set({ selected: `${lid}tab-${this._sel}` });
    }
  }
  // Sends the command (if any) and tells the listeners of `ev`.
  _emitSend(ev, e, send) {
    depth++;
    try {
      if (send) {
        try {
          game.send(send);
        } catch (err) {
          log("warn", `cairn.widget ${this.id}: not sent: ${String(err?.message ?? err)}`);
        }
      }
      this._fire(ev, e);
    } finally {
      depth--;
    }
  }
  _open() {
    let mine = null;
    try {
      let l = this._build();
      try {
        mine = wm.window(this._winSpec(), l.root);
      } catch (e) {
        if (!/taken/.test(String(e?.message ?? e))) throw e;
        try {
          l.dispose?.();
        } catch {
        }
        try {
          abi.wm.op(windowId(this.id), "close");
        } catch {
        }
        l = this._build();
        mine = wm.window(this._winSpec(), l.root);
      }
      this._layout = l;
    } catch (e) {
      log("error", `cairn.widget ${this.id}: cannot open its window: ${String(e?.message ?? e)}`);
      return;
    }
    this._win = mine;
    this._on = true;
    mine.on("close", () => {
      if (this._win !== mine) return;
      this._win = null;
      try {
        this._layout?.dispose?.();
      } catch {
      }
      this._layout = null;
      this._on = false;
      this._fire("close", { reason: "user" });
      if (!this._closed) {
        this._handle?.update(this.info());
        emitChange("hide", this);
      }
    });
  }
  _shut(notify) {
    const w = this._win;
    this._win = null;
    if (w) {
      try {
        w.close();
      } catch {
      }
    }
    try {
      this._layout?.dispose?.();
    } catch {
    }
    this._layout = null;
    this._on = false;
    if (notify) {
      this._handle?.update(this.info());
      emitChange("hide", this);
    }
  }
  /** Opens the window if it is closed. @returns This widget. */
  show() {
    if (this._closed || this._win) return this;
    this._open();
    if (this._win) {
      this._handle?.update(this.info());
      this._fire("show", {});
      emitChange("show", this);
    }
    return this;
  }
  /** Closes the window and keeps the widget: its sources go on feeding it, `show` opens it again. @returns This widget. */
  hide() {
    if (this._closed || !this._win) return this;
    this._shut(true);
    this._fire("hide", {});
    return this;
  }
  /** Removes the widget: its window and every listener it made. @returns Nothing. */
  close() {
    this._end("closed");
  }
  /** @internal */
  _end(reason) {
    if (this._closed) return;
    this._shut(false);
    this._closed = true;
    for (const off of this._offs.splice(0)) {
      try {
        off();
      } catch {
      }
    }
    const key = this._world + "/" + this.id;
    if (reg.get(key) === this) reg.delete(key);
    if (reason !== "replaced") this._fire("close", { reason });
    this._handlers = {};
    this._handle?.remove();
    emitChange("remove", this, reason);
  }
  /**
   * Listens to an event: `click` (a button, or a list row), `close` (`{reason}`: `user`, `closed`), `show` or `hide`.
   * @param ev The event.
   * @param fn The listener.
   * @returns This widget.
   * @throws UNKNOWN_EVENT
   */
  on(ev, fn2) {
    var _a;
    if (!EVENTS.includes(ev)) throw new CairnError("UNKNOWN_EVENT", `no widget event ${String(ev)}`);
    if (typeof fn2 !== "function") throw bad("on needs a function");
    ((_a = this._handlers)[ev] ?? (_a[ev] = [])).push(fn2);
    return this;
  }
  _fire(ev, e) {
    for (const fn2 of [...this._handlers[ev] ?? []]) {
      try {
        fn2(e);
      } catch (err) {
        log("error", `cairn.widget ${this.id} ${ev}: ${String(err?.message ?? err)}`);
      }
    }
  }
  /** The loaded layout while the window is open (its elements by id), else null. @returns The layout. */
  layout() {
    return this._layout;
  }
  /** The window while it is open, else null. @returns The window. */
  window() {
    return this._win;
  }
  /** What the widget manager is told about this widget. @returns A new WidgetInfo. */
  info() {
    const o = this._o;
    const dock = o.dock ?? "right";
    const rules = {};
    if (this._rules.when) rules.when = this._rules.when;
    if (this._rules.never) rules.never = this._rules.never;
    const i = {
      id: this.id,
      name: this._title,
      title: this._title,
      description: this._desc,
      icon: this._icon,
      kind: this.kind,
      owner: "script",
      package: "",
      source: "script",
      world: this._world,
      region: dock === "float" ? "" : dock,
      dock,
      size: o.size ?? this._defaultSize(),
      version: o.version ?? "",
      createdBy: "you",
      builtIn: false,
      installed: true,
      on: this._on,
      onAll: false,
      rules
    };
    const group = o.stack ?? o.tab;
    if (group !== void 0 && group !== "") i.stack = String(group);
    if (this._settings.length) i.settings = [...this._settings];
    return i;
  }
  /**
   * Changes what the manager shows: `title` (or `name`), `description`, `icon`, `rules`, `settings`, `version`.
   * @param patch The fields to change.
   * @returns This widget.
   */
  setInfo(patch) {
    for (const k of Object.keys(patch ?? {})) {
      if (k === "title" || k === "name") {
        this._title = String(patch[k]);
        if (this._win) {
          try {
            this._win.title = this._title;
          } catch {
          }
        }
      } else if (k === "description") this._desc = String(patch[k]);
      else if (k === "icon") this._icon = String(patch[k]);
      else if (k === "rules") this._rules = patch[k] ?? {};
      else if (k === "settings") this._settings = patch[k] ?? [];
      else if (k === "version") this._o = { ...this._o, version: String(patch[k]) };
      else throw bad(`setInfo cannot change ${k}`);
    }
    if (!this._closed) {
      this._handle?.update(this.info());
      emitChange("info", this);
    }
    return this;
  }
};
function formOf(p) {
  return p.kind === "form" ? p._o : p._o.form;
}
function content(p) {
  if (p.kind === "log" || p.kind === "list") return p._doc.rows;
  if (p.kind === "text") return p._doc.text;
  if (p.kind === "bars") return p._doc.bars;
  if (p.kind === "stats") return p._doc.stats;
  if (p.kind === "card") return p._doc;
  return void 0;
}
function matcher(m) {
  if (typeof m === "function") return (t) => {
    const r = m(t);
    return r === true ? t : r === false || r === void 0 || r === null ? void 0 : r;
  };
  if (Array.isArray(m)) {
    const words = m.map((w) => String(w).toLowerCase());
    return (t) => {
      const l = t.toLowerCase();
      return words.some((w) => l.includes(w)) ? t : void 0;
    };
  }
  const re = m instanceof RegExp ? new RegExp(m.source, m.flags.replace("g", "")) : typeof m === "string" ? new RegExp(m) : null;
  if (!re) throw bad("match is words (an array), a pattern, or a function");
  return (t) => re.test(t) ? t : void 0;
}
function make(kind) {
  return (o) => {
    const w = new Widget(kind, o);
    w._start();
    return w;
  };
}
var makeList = make("list");
var widget = {
  /** A scrolling list of lines; `match` catches game lines. @param o `{id, title, dock, max, match, ...}`. @returns The widget. */
  log: make("log"),
  /** One block of text; `w.set(text)`. @param o `{id, title, dock, text, ...}`. @returns The widget. */
  text: make("text"),
  /** Gauges; `w.set("hp", 420, 500)`. @param o `{id, title, dock, bars: [{id, label, max, colour}], ...}`. @returns The widget. */
  bars: make("bars"),
  /**
   * With options: rows, with optional columns and a click action (`{id, title, dock, columns, send, ...}`), a widget.
   * With no argument: the widgets this script made, as WidgetInfo (the same as `all`).
   * @param o The options, or nothing.
   * @returns The widget, or the list of WidgetInfo.
   */
  list(o) {
    return o === void 0 ? widget.all() : makeList(o);
  },
  /** A row of buttons that send a command. @param o `{id, title, dock, items: [{label, send, tip}], ...}`. @returns The widget. */
  buttons: make("buttons"),
  /** The declarative route: layout XML (or a compiled layout) with `{@Name:path}` bindings, under the same lifecycle. @param o `{id, xml, bindings, title, dock, ...}`. @returns The widget. */
  fromLayout: make("layout"),
  /** A grid of labelled values; `w.set("str", 18)`. @param o `{id, stats: [{id, label, value, colour, field}], columns, ...}`. @returns The widget. */
  stats: make("stats"),
  /** A picture, a name, a subtitle, bars and stats. @param o `{id, picture, name, subtitle, bar, bars, stats, columns, ...}`. @returns The widget. */
  card: make("card"),
  /** Tabbed panels; `w.tab("chat").add("hi")`. @param o `{id, tabs: [{id, title, kind, ...}], selected, ...}`. @returns The widget. */
  tabs: make("tabs"),
  /** Input fields with a button. @param o `{id, fields: [{id, label, placeholder, value}], button, send, keep, ...}`. @returns The widget. */
  form: make("form"),
  /**
   * Whether the colours a script gave its widgets are used (default true). With an argument it sets that, keeps the
   * choice in the package's store and redraws the widgets. Theme roles and small caps are not affected.
   * @param on The new setting.
   * @returns The setting.
   */
  colours,
  /** The widgets this script made, as WidgetInfo. @returns A list of WidgetInfo. */
  all() {
    return [...reg.values()].map((w) => w.info());
  },
  /** The widget with this id. @param id The id. @param world The world, `""` for the script's own. @returns The widget, or undefined. */
  get(id, world = "") {
    return reg.get(world + "/" + id);
  },
  /**
   * Listens to widgets being added, removed or changed: `fn({type, id, world, info, reason?})`, `type` being `add`,
   * `remove`, `info`, `show` or `hide`.
   * @param fn The listener.
   * @returns A function that stops it.
   */
  onChange(fn2) {
    changeListeners.push(fn2);
    return () => {
      const i = changeListeners.indexOf(fn2);
      if (i >= 0) changeListeners.splice(i, 1);
    };
  },
  /** The `// @widget {json}` header line for a widget's info. @param info A WidgetInfo or options. @returns The line. */
  header,
  /** Fills the registration hook (the engine does). @param fn The registrar, or null. */
  setRegistrar,
  /** @internal The templates, for the tests. */
  _templates: templates,
  /** The registration hook itself. @param info A WidgetInfo. @returns The handle. */
  registerUserWidget
};

// src/workspace.ts
var Workspace = class {
  constructor(tree) {
    __publicField(this, "tree", tree);
    __publicField(this, "_handlers", /* @__PURE__ */ new Map());
    /**
     * The elements of the workspace's panes.
     */
    __publicField(this, "elements", []);
  }
  /**
   * Subscribes to the workspace's events.
   * @param ev The event name.
   * @param fn The listener.
   * @returns A function that removes the listener.
   */
  on(ev, fn2) {
    let l = this._handlers.get(ev);
    if (!l) {
      l = [];
      this._handlers.set(ev, l);
    }
    l.push(fn2);
    return () => {
      const i = l.indexOf(fn2);
      if (i >= 0) l.splice(i, 1);
    };
  }
  _event(e) {
    const type = e.name.replace(/^workspace\./, "");
    const evt = { type, value: e.value, command: type === "command" ? e.value : void 0 };
    for (const fn2 of this._handlers.get(type) || []) fn2(evt);
  }
  find(id) {
    return registry.get(id);
  }
  /**
   * Sets the status line text for a segment.
   * @param id The segment id.
   * @param text The text.
   */
  status(id, text2) {
    abi.workspace.call(this.tree, "status", id, text2);
  }
  /**
   * Sets the workspace's title.
   * @param t The title.
   */
  set title(t) {
    abi.workspace.call(this.tree, "title", t);
  }
  /**
   * Enables or disables a menu command.
   * @param command The command.
   * @param on Whether it is enabled.
   */
  enable(command2, on) {
    abi.workspace.call(this.tree, "enable", command2, on);
  }
  /**
   * Gives a pane the focus.
   * @param pane The pane's id.
   */
  focus(pane) {
    abi.workspace.call(this.tree, "focus", pane);
  }
  /**
   * Closes the workspace.
   */
  close() {
    abi.workspace.call(this.tree, "close");
  }
  /**
   * Asks the player for a line of text.
   * @param label The question.
   * @param def The default answer.
   * @returns The answer, or null if the player cancelled.
   */
  prompt(label, def = "") {
    flush();
    return new Promise((resolve2) => {
      const r = abi.workspace.call(this.tree, "prompt", label, def, (v, ok) => resolve2(ok ? v : null));
      if (r === void 0 || r === null) resolve2(null);
    });
  }
  /**
   * Asks the player to confirm.
   * @param text The question.
   * @returns True if the player confirmed.
   */
  confirm(text2) {
    flush();
    return new Promise((resolve2) => {
      const r = abi.workspace.call(this.tree, "confirm", text2, (ok) => resolve2(ok));
      if (r === void 0 || r === null) resolve2(false);
    });
  }
};
function paneOf(p, els) {
  if (p.element) {
    els.push(p.element);
    return { id: p.id, node: p.element._node() };
  }
  return {
    id: p.id || "",
    dir: p.dir === "column" ? "col" : p.dir || "row",
    sizes: (p.children || []).map((c) => len(c.size) || "1fr"),
    children: (p.children || []).map((c) => paneOf(c, els))
  };
}
function workspace(spec2) {
  flush();
  const els = [];
  const keymap = {};
  const menus = (spec2.menus || []).map((m) => ({
    label: m.label,
    items: (m.items || []).map((it) => {
      if (it.key && it.command) keymap[it.key] = it.command;
      return { label: it.label, cmd: it.command || "", key: it.key || "", sep: !!it.sep };
    })
  }));
  let status = [];
  if (spec2.status instanceof Element) status = spec2.status._props.segments || [];
  else if (Array.isArray(spec2.status)) status = spec2.status;
  status = status.map((s) => ({ id: s.id || "", text: s.text || "" }));
  let ws = null;
  const tree = abi.workspace.open({ id: spec2.id || "", title: spec2.title, menus, panes: paneOf(spec2.panes, els), status, keymap }, (e) => ws && ws._event(e));
  ws = new Workspace(tree);
  ws.elements.push(...els);
  for (const el of els) el._mount(tree);
  return ws;
}

// src/mud3d.ts
var host2 = abi;
var entries = /* @__PURE__ */ new Map();
var mounted = /* @__PURE__ */ new Set();
var handles = /* @__PURE__ */ new Set();
function badModel(why2) {
  throw new CairnError("BAD_MODEL", why2);
}
function need2(name) {
  if (!host2.mud3d) throw new CairnUnsupported(name, "mud3d");
}
function resolve(source) {
  if (source instanceof Model && source._entry) return source._entry;
  if (typeof source !== "string") badModel("a model is a path, a file's text or a mud3d.model");
  return entries.get(source) ?? { source, refs: 0, info: null };
}
function acquire(entry) {
  let shared = entries.get(entry.source);
  if (!shared) {
    let info;
    try {
      info = host2.mud3d.load(entry.source);
    } catch (e) {
      badModel(String(e.message ?? e));
    }
    if (!info || info.id === void 0 || info.id === null) badModel("the host did not load the model");
    entry.info = info;
    shared = entry;
    entries.set(entry.source, entry);
  }
  shared.refs++;
  return shared;
}
function drop(entry) {
  entry.refs--;
  if (entry.refs > 0) return;
  entries.delete(entry.source);
  if (entry.info) {
    try {
      host2.mud3d.unload(entry.info.id);
    } catch {
    }
    entry.info = null;
  }
}
function finite(v, or) {
  const n = typeof v === "number" ? v : typeof v === "string" && v.trim() !== "" ? Number(v) : NaN;
  return n === n && n <= 1e9 && n >= -1e9 ? n : or;
}
var isName = (v) => typeof v === "string" && v.length <= 64 && /^[A-Za-z0-9_.-]+$/.test(v);
function zones(v) {
  const out = [];
  if (Array.isArray(v)) {
    for (const z of v) if (isName(z) && !out.includes(z) && out.length < 64) out.push(z);
  }
  return out.length ? out.sort() : void 0;
}
var OWN = ["model", "heading", "elevation", "size", "palette", "damage", "lod", "step", "ring", "depth", "x", "y"];
var CHANGES = ["heading", "elevation", "size", "palette", "damage", "lod", "step", "ring", "depth"];
var near = (v) => Math.max(-1e3, Math.min(1e3, finite(v, 0)));
var View = class extends Element {
  constructor(spec2, stage2 = null) {
    need2("mud3d.view");
    const entry = resolve(spec2.model);
    const rest = {};
    for (const k of Object.keys(spec2)) if (!OWN.includes(k)) rest[k] = spec2[k];
    rest.alt = rest.alt ?? entry.info?.title ?? "3D model";
    super("mud3d", "mud3d", rest);
    /** @internal */
    __publicField(this, "_entry");
    /** @internal */
    __publicField(this, "_stage");
    /** @internal */
    __publicField(this, "_ask");
    /** @internal */
    __publicField(this, "_x");
    /** @internal */
    __publicField(this, "_y");
    /** @internal */
    __publicField(this, "_across");
    /** @internal */
    __publicField(this, "_depth");
    /** @internal */
    __publicField(this, "_held");
    /** @internal */
    __publicField(this, "_dead");
    this._entry = entry;
    this._stage = stage2;
    this._ask = {};
    for (const k of CHANGES) this._ask[k] = spec2[k];
    this._depth = near(spec2.depth);
    this._held = false;
    this._dead = false;
    if (stage2) {
      this._x = finite(spec2.x, 0);
      this._y = finite(spec2.y, 0);
      this._across = Math.max(0, finite(spec2.size, stage2._box[2] / 8));
      this._set("anchor", this.id);
    }
  }
  // Sends one prop of the node, only when it changes.
  _put(prop, value) {
    const old = this._props[prop];
    if (Array.isArray(value) && Array.isArray(old) && value.join(",") === old.join(",")) return;
    if (old !== value) this._set(prop, value);
  }
  /** @internal The host rounds the view and picks the level of detail; cairn passes on what was asked. */
  _refresh() {
    if (!this._held) return;
    const look = this._ask;
    const size = this._stage ? this._across * this._stage._pixels / this._stage._box[2] : finite(look.size, 320);
    const lod = finite(look.lod, null);
    const step = finite(look.step, null);
    this._put("model", this._entry.info.id);
    this._put("heading", finite(look.heading, void 0));
    this._put("elevation", finite(look.elevation, void 0));
    this._put("pixels", size);
    this._put("palette", isName(look.palette) ? look.palette : void 0);
    this._put("damage", zones(look.damage));
    this._put("lod", lod === null ? void 0 : Math.max(0, Math.min(3, Math.floor(lod))));
    this._put("step", step === null ? void 0 : Math.max(1, Math.min(45, Math.floor(step))));
  }
  /** Changes how the ship looks. On a stage `size` is in the stage's units. */
  update(changes) {
    for (const k of CHANGES) {
      let v = changes[k];
      if (v === void 0) continue;
      if (v === false) v = void 0;
      if (k === "size" && this._stage) {
        this._across = Math.max(0, finite(v, this._across));
        this._stage._place();
      } else if (k === "depth") {
        const depth2 = near(v);
        if (depth2 !== this._depth) {
          this._depth = depth2;
          this._stage?._place();
        }
      } else {
        this._ask[k] = v;
      }
    }
    this._refresh();
    return this;
  }
  /** Turns the ship: `heading` 0 is seen from ahead, 90 from starboard; `elevation` 90 from above. */
  turn(heading, elevation) {
    return this.update({ heading, elevation });
  }
  /** Moves a ship on its stage to (`x`, `y`), its centre. Nothing is drawn again. */
  move(x, y) {
    if (!this._stage) throw new CairnError("BAD_ARGUMENT", "only a ship on a stage can be moved");
    this._x = finite(x, this._x);
    this._y = finite(y, this._y);
    this._stage._place();
    return this;
  }
  /** Sets the ship's width: on a stage in its units, else in screen pixels. */
  resize(size) {
    return this.update({ size });
  }
  /** Says how near a ship on a stage is; a higher one is painted over a lower one. Nothing is drawn again. */
  depth(depth2) {
    return this.update({ depth: depth2 });
  }
  /** cairn-lua keeps pictures all round ready for this ship; a host's renderer is not told. */
  ring(on) {
    return this.update({ ring: !!on });
  }
  /** Removes the ship and lets go of its model. */
  destroy() {
    this._dead = true;
    this.dispose();
  }
  /** @internal */
  _hold() {
    if (this._held || this._dead) return;
    try {
      this._entry = acquire(this._entry);
    } catch (e) {
      abi.log("error", "cairn.mud3d: " + String(e.message));
      return;
    }
    this._held = true;
    mounted.add(this);
    this._refresh();
  }
  _mount(tree) {
    super._mount(tree);
    registry.set(this.id, this);
    this._hold();
  }
  _unmount() {
    super._unmount();
    registry.delete(this.id);
    if (!this._held) return;
    this._held = false;
    delete this._props.model;
    mounted.delete(this);
    drop(this._entry);
  }
};
var Stage = class extends Container {
  constructor(spec2 = {}) {
    const { width: w, height: h, pixels, backdrop, ...rest } = spec2;
    const width = Math.max(1, finite(w, 1e3));
    const height = Math.max(1, finite(h, 750));
    need2("mud3d.stage");
    super("mud3dstage", "canvas", rest);
    /** @internal */
    __publicField(this, "_box");
    /** @internal */
    __publicField(this, "_ratio");
    /** @internal */
    __publicField(this, "_pixels");
    /** @internal */
    __publicField(this, "_placing");
    /** @internal */
    __publicField(this, "_size");
    /** @internal */
    __publicField(this, "_backdrop");
    this._box = [0, 0, width, height];
    this._ratio = height / width;
    this._pixels = Math.max(1, finite(pixels, width));
    this._placing = false;
    this._set("viewBox", [0, 0, width, height]);
    this._set("boxes", {});
    this._size = [width, height];
    this._backdrop = null;
    if (backdrop) this.backdrop(backdrop);
  }
  _paintBackdrop() {
    const b = this._backdrop;
    if (!b) {
      if (this._props.layers) this._set("layers", []);
      return;
    }
    const r = b.fixed ? this._box : [finite(b.x, 0), finite(b.y, 0), finite(b.w, this._size[0]), finite(b.h, this._size[1])];
    const picture = typeof b.svg === "string" ? { svg: b.svg } : { png: b.png };
    this._set("layers", [{ key: "backdrop", x: r[0], y: r[1], w: r[2], h: r[3], ...picture }]);
  }
  /** A picture behind the ships; nothing removes it. No ship is drawn again. */
  backdrop(spec2) {
    if (spec2 && typeof spec2.svg !== "string" && typeof spec2.png !== "string") {
      throw new CairnError("BAD_ARGUMENT", "a backdrop has svg or png");
    }
    this._backdrop = spec2 ? { ...spec2 } : null;
    this._paintBackdrop();
    return this;
  }
  /** @internal Sends the ships' places, once for all the changes of a turn. */
  _place() {
    if (this._placing) return;
    this._placing = true;
    queueMicrotask(() => {
      this._placing = false;
      const boxes = {};
      for (const v of this.children) {
        if (v instanceof View && v._stage === this) {
          const w = v._across;
          const h = w * 0.75;
          boxes[v.id] = [v._x - w / 2, v._y - h / 2, w, h];
          if (v._depth !== 0) boxes[v.id].push(v._depth);
        }
      }
      this._set("boxes", boxes);
    });
  }
  /** Puts a ship on the stage: `x` and `y` (its centre) and `size` (its width) in the stage's units. */
  add(...what) {
    const spec2 = what[0];
    if (spec2 instanceof Element || typeof spec2 === "string") return super.add(...what);
    const view3 = new View(spec2, this);
    super.add(view3);
    this._place();
    return view3;
  }
  /** Takes a ship off the stage. */
  remove(view3) {
    super.remove(view3);
    this._place();
    return this;
  }
  /** Shows another part of the stage. A change of `width` is a zoom, which changes the ships' size on screen. */
  look(x, y, width) {
    const box = this._box;
    const w = Math.max(1e-3, finite(width, box[2]));
    const zoomed = w !== box[2];
    this._box = [finite(x, box[0]), finite(y, box[1]), w, w * this._ratio];
    this._set("viewBox", [...this._box]);
    if (this._backdrop?.fixed) this._paintBackdrop();
    if (zoomed) {
      for (const v of this.children) if (v instanceof View && v._stage === this) v._refresh();
    }
    return this;
  }
  /** Moves what is shown. No ship is drawn or placed again. */
  pan(dx, dy) {
    return this.look(this._box[0] + finite(dx, 0), this._box[1] + finite(dy, 0));
  }
  /** Says how wide the stage now is on screen, in pixels. */
  screen(pixels) {
    this._pixels = Math.max(1, finite(pixels, this._pixels));
    for (const v of this.children) if (v instanceof View && v._stage === this) v._refresh();
    return this;
  }
  /** Removes the stage and every ship on it. */
  destroy() {
    for (const v of [...this.children]) if (v instanceof View) v.destroy();
    this.dispose();
  }
  _mount(tree) {
    registry.set(this.id, this);
    super._mount(tree);
  }
  _unmount() {
    super._unmount();
    registry.delete(this.id);
  }
};
var Model = class {
  constructor(entry) {
    /** @internal */
    __publicField(this, "_entry");
    /** The content's hash, as the host gave it. */
    __publicField(this, "hash");
    this._entry = entry;
    this.hash = entry.info.hash;
  }
  /** What the model holds, as the host read it. */
  info() {
    const i = this._entry?.info;
    if (!i) badModel("the model was released");
    return {
      name: i.name,
      title: i.title,
      zones: [...i.zones ?? []],
      palettes: [...i.palettes ?? []],
      faces: i.faces,
      vertices: i.vertices,
      view: { ...i.view ?? { heading: 35, elevation: 28 } }
    };
  }
  /** Calls `fn` with `info()`. The host reads models itself, so it is at once. */
  ready(fn2) {
    fn2(this.info());
    return this;
  }
  /** Lets go. Safe to call twice. */
  release() {
    const entry = this._entry;
    if (!entry) return;
    this._entry = null;
    handles.delete(this);
    drop(entry);
  }
};
function available() {
  return !!host2.mud3d;
}
function view2(spec2) {
  return new View(spec2);
}
function stage(spec2 = {}) {
  return new Stage(spec2);
}
function model(source) {
  need2("mud3d.model");
  const handle = new Model(acquire(resolve(source)));
  handles.add(handle);
  return handle;
}
var Preload = class {
  constructor() {
    /** The models, in the order asked for; undefined where one was refused. */
    __publicField(this, "handles", []);
    /** Why those were refused. */
    __publicField(this, "errors", []);
    /** How many are still to be read: none, as the host loads at once. */
    __publicField(this, "pending", 0);
  }
  /** Lets go of every model. Safe to call twice. */
  release() {
    handles.delete(this);
    for (const h of this.handles.splice(0)) h?.release();
  }
};
function preload(sources, opts = {}) {
  need2("mud3d.preload");
  const group = new Preload();
  for (const source of Array.isArray(sources) ? sources : [sources]) {
    try {
      group.handles.push(model(source));
    } catch (e) {
      group.handles.push(void 0);
      group.errors.push(String(e.message ?? e));
    }
  }
  handles.add(group);
  opts.done?.(group.handles, group.errors);
  return group;
}
function limit(bytes) {
  host2.mud3d?.configure?.({ limit: finite(bytes, 0) });
}
function configure(opts) {
  host2.mud3d?.configure?.({ ...opts });
}
function stats() {
  return { models: entries.size, views: mounted.size };
}
function release() {
  for (const v of [...mounted]) v.destroy();
  for (const h of [...handles]) h.release();
}
var mud3d = { available, view: view2, stage, model, preload, limit, configure, stats, release, View, Stage, Model, Preload };

// src/index.ts
var features = {};
var svg2 = layout.svg;
var api = {
  version,
  abi: abiVersion,
  reducedMotion,
  Bar,
  Toggle,
  Log,
  Textport,
  Graph,
  Slider,
  Joystick,
  Lights,
  Viewscreen,
  anim,
  CairnError,
  CairnUnsupported,
  features,
  layout,
  svg: svg2,
  mudart,
  mud3d,
  xml,
  wm,
  widget,
  Stack,
  Grid,
  Split,
  Tabs,
  Frame,
  Canvas,
  Console,
  Label,
  Gauge,
  Button,
  Input,
  Select,
  Checkbox,
  List,
  Tree,
  Table,
  Map: Map_,
  Radar,
  Image,
  Scene,
  Editor,
  Menubar,
  Statusbar,
  Elbow,
  Band,
  computed,
  verb,
  data,
  themes,
  workspace,
  from,
  batch,
  flush,
  log,
  timer,
  Scope,
  arrangement,
  bar,
  chrome,
  client,
  command,
  dialog,
  events,
  exec,
  fs,
  game,
  gmcp,
  line,
  menu,
  msdp,
  native,
  overlay,
  perm,
  pkg,
  raw: raw2,
  scope,
  screens: screens2,
  session,
  sessions,
  store,
  target,
  triggers,
  worlds,
  Element,
  Container,
  Window,
  Screen,
  Theme,
  WindowManager
};
abi.install(api);
export {
  AnimHandle,
  Band,
  Bar,
  Button,
  CairnError,
  CairnUnsupported,
  Canvas,
  Checkbox,
  Computed,
  Console,
  ConsoleElement,
  Container,
  EASINGS,
  EFFECTS,
  Editor,
  Elbow,
  Element,
  Frame,
  Gauge,
  Graph,
  Grid,
  Image,
  Input,
  Joystick,
  Label,
  Lights,
  List,
  Log,
  Map_,
  Menubar,
  Radar,
  Scene,
  Scope,
  Screen,
  Select,
  Slider,
  Split,
  Stack,
  Statusbar,
  Table,
  Tabs,
  Textport,
  Theme,
  Toggle,
  Tree,
  Verb,
  Viewscreen,
  Widget,
  Window,
  WindowManager,
  Workspace,
  abiVersion,
  anim,
  arrangement,
  bar,
  batch,
  chrome,
  client,
  command,
  computed,
  data,
  dialog,
  ease,
  effect,
  events,
  exec,
  features,
  flush,
  from,
  fs,
  game,
  gmcp,
  layout,
  line,
  log,
  menu,
  msdp,
  mud3d,
  mudart,
  native,
  overlay,
  parallel,
  perm,
  pkg,
  raw2 as raw,
  reducedMotion,
  requiresEngine,
  scope,
  screens2 as screens,
  sequence,
  session,
  sessions,
  store,
  svg2 as svg,
  target,
  themes,
  timer,
  triggers,
  tween,
  verb,
  version,
  widget,
  wm,
  workspace,
  worlds,
  xml
};
