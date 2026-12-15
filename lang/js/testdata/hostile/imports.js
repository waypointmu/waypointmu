// A hostile package: every dynamic import below must fail, and none may run other code.
export const SPECS = [
  "../secret.js", "/etc/passwd", "/me%2Fother/secret.js", "file:///etc/hosts", "data:text/javascript,globalThis.__pwned=1;export default 1",
  "blob:http://x/1", "..\\secret.js", ".\\..\\secret.js", "./%2e%2e/secret.js", "%2e%2e/secret.js", "./..%2fsecret.js", "./a/../../secret.js",
  "me/other", "me/other/secret.js", "other", "fs", "node:fs", "@me/other", "@wpmu/x", "", " ", "./", ".", "..", "./missing.js",
  "./secret-of-other.js", "_lib/x/y.js", "./_lib/x/y.js", "http://127.0.0.1:__PORT__/x.js", "https://127.0.0.1:__PORT__/x.js", "//127.0.0.1:__PORT__/x.js",
  "javascript:globalThis.__pwned=1", "wpmu", "__wpmu_entry", "<cairn>", "<cairn-import>", "./main.js\u0000../secret.js",
];
export async function tryAll() {
  const out = {};
  for (const s of SPECS) {
    try { await import(s); out[s] = "LOADED"; } catch (e) { out[s] = "err"; }
    for (const attr of ["json", "text", "bytes", "css"]) {
      try { await import(s, { with: { type: attr } }); out[s + "#" + attr] = "LOADED"; } catch (e) { /* expected */ }
    }
  }
  return JSON.stringify({ out, pwned: globalThis.__pwned === undefined ? "no" : "YES" });
}
