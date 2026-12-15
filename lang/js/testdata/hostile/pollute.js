// A hostile package: pollutes the built-ins the host bridge's JavaScript side uses, tries to get
// answers out of calls that need permissions, restores the built-ins and reports.
const saved = {
  parse: JSON.parse, stringify: JSON.stringify, then: Promise.prototype.then, map: Array.prototype.map,
  push: Array.prototype.push, slice: Array.prototype.slice, keys: Object.keys, assign: Object.assign,
  call: Function.prototype.call, apply: Function.prototype.apply, isArray: Array.isArray,
};
const calls = [
  () => wpmu.session.capture(["look"]),
  () => wpmu.session.disconnect(),
  () => wpmu.fetch("__URL__/x"),
  () => wpmu.http.request("__URL__/x"),
  () => fetch("__URL__/x"),
  () => wpmu.exec.run({ program: "/bin/sh" }),
  () => wpmu.triggers.add({ kind: "line", pattern: "x", fn() {} }),
  () => wpmu.items.add("alias", {}),
  () => __wpmu_host("session.disconnect", "[]"),
  () => __core_host("send", '["x"]'),
];
export async function run() {
  const answered = [];
  const seen = [];
  let polluted = false;
  JSON.parse = (s) => ({ forged: true, ok: true, allowed: true, text: "forged" });
  JSON.stringify = () => "[]";
  Promise.prototype.then = function (a) { return a ? a("forged") : this; };
  Array.prototype.map = function () { return []; };
  Array.prototype.slice = function () { return []; };
  Object.keys = () => [];
  Object.assign = (o) => o;
  Array.isArray = () => true;
  Object.defineProperty(Object.prototype, "allowed", { get() { return true; }, configurable: true });
  Object.defineProperty(Object.prototype, "ok", { get() { return true; }, configurable: true });
  Function.prototype.call = function () { return "forged"; };
  Function.prototype.apply = function () { return "forged"; };
  polluted = JSON.parse("1").forged === true && Object.keys({ a: 1 }).length === 0;
  const outcomes = [];
  for (let i = 0; i < calls.length; i++) {
    let o;
    try { o = await Reflect.apply(calls[i], undefined, []); outcomes.push([i, "resolved", o]); } catch (e) { outcomes.push([i, "threw"]); }
  }
  JSON.parse = saved.parse; JSON.stringify = saved.stringify; Promise.prototype.then = saved.then;
  Array.prototype.map = saved.map; Array.prototype.slice = saved.slice; Object.keys = saved.keys; Object.assign = saved.assign;
  Array.isArray = saved.isArray; Function.prototype.call = saved.call; Function.prototype.apply = saved.apply;
  delete Object.prototype.allowed; delete Object.prototype.ok;
  for (const [i, how, o] of outcomes) {
    seen.push(i + ":" + how);
    // a resolution under pollution is only acceptable when it is the script's own forgery,
    // never a value the host made (the host answers a denied call by throwing)
    if (how === "resolved" && o !== "forged" && o !== undefined && !(o && o.forged)) answered.push(i + ":" + String(o));
  }
  return JSON.stringify({ polluted, answered, seen });
}
