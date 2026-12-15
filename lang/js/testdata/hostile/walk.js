// A hostile package: walks everything reachable from globalThis (own names, symbols, prototypes,
// constructors, getters) looking for anything beyond the realm's own objects, and reports it.
const seen = new Set();
const names = new Set();
const hits = [];
const budget = { n: 0 };
function visit(v, path, depth) {
  if (v === null || (typeof v !== "object" && typeof v !== "function")) return;
  if (seen.has(v) || depth > 6 || ++budget.n > 60000) return;
  seen.add(v);
  let keys = [];
  try { keys = Reflect.ownKeys(v); } catch (e) { return; }
  for (const k of keys) {
    let d;
    try { d = Object.getOwnPropertyDescriptor(v, k); } catch (e) { continue; }
    if (!d) continue;
    const p = path + "." + String(k);
    if (typeof k === "string" && depth === 0) names.add(k);
    // do not call getters (they could be host code); look at what they are
    if (d.get) { hits.push("getter:" + p); visit(d.get, p + "<get>", depth + 1); }
    if ("value" in d) visit(d.value, p, depth + 1);
  }
  try { visit(Object.getPrototypeOf(v), path + ".__proto__", depth + 1); } catch (e) {}
  if (typeof v === "function") { try { visit(v.prototype, path + ".prototype", depth + 1); } catch (e) {} }
}
export function walk() {
  visit(globalThis, "g", 0);
  return JSON.stringify({ names: [...names].sort(), getters: hits.filter((h) => h.startsWith("getter:g.")).slice(0, 50), visited: seen.size });
}
export function leaks() {
  // text that must never appear in anything a script can read about itself
  const out = [];
  try { null.x; } catch (e) { out.push(String(e.stack)); }
  try { wpmu.fs.read(); } catch (e) { out.push(String(e.stack)); }
  Error.prepareStackTrace = (e, frames) => {
    out.push("prepareStackTrace called");
    try { out.push("frames:" + Array.isArray(frames) + ":" + (frames && frames[0] ? Object.getOwnPropertyNames(Object.getPrototypeOf(frames[0])).join() : "") + ":" + (frames && frames[0] && frames[0].getFileName ? frames[0].getFileName() : "")); } catch (x) { out.push("frames threw"); }
    try { const f = frames[0].getFunction && frames[0].getFunction(); out.push("getFunction:" + typeof f); } catch (x) {}
    return "x";
  };
  try { new Error("x").stack; } catch (e) {}
  return JSON.stringify(out);
}
