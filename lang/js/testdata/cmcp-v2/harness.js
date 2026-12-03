// The cmcp conformance runner for conformance/v2 (cmcp tools/validate_v2.py, ported): it drives
// the cmcp-0.2 extension's model through every vector and raises "conformance" with the totals.
import { Model, negotiate, chooseSurface, effectiveLevel } from "./cmcp-0.2.js";
import { V } from "./vectors.js";

const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
const sorted = (o) => (o && typeof o === "object" && !Array.isArray(o) ? Object.fromEntries(Object.keys(o).sort().map((k) => [k, o[k]])) : o);

export function start() {
  let checks = 0;
  const fails = [];
  const bad = (where, what) => fails.push(where + ": " + what);
  for (const sc of V.handshake.scenarios) {
    checks++;
    const n = negotiate(sc.client_supports, sc.server_serves, sc.answers_prefix);
    if (n.outcome !== sc.expect) bad("handshake/" + sc.name, n.outcome + " != " + sc.expect);
    for (const [k, v] of Object.entries(sc.details)) if (!same(n.details[k] ?? null, v)) bad("handshake/" + sc.name, k);
  }
  for (const fn of ["definitions", "scopes", "contexts"]) {
    for (const sc of V[fn].scenarios) {
      const m = new Model(sc.surfaces);
      sc.steps.forEach((st, i) => {
        checks++;
        const where = `${fn}/${sc.name} step ${i}`;
        let got;
        if (st.defs_ref) got = m.onServerDef(st.defs_ref);
        else if (st.defs) {
          // The document's bytes are its canonical JSON (compact, keys in order).
          const text = JSON.stringify(st.defs.doc);
          got = m.onDefs(text, st.defs.sha256, wpmu.crypto.sha256(text));
        } else if (st.subscribe) got = m.subscribe(st.subscribe);
        else {
          const [pkg, msg] = st.msg;
          got = pkg === "Cobra.Scope" ? m.onScope(msg) : pkg === "Cobra.Context" ? m.onContext(msg) : pkg === "Cobra.Layout" ? m.onLayout(msg) : m.onData(pkg, msg);
        }
        if ("expect" in st && !same(got, st.expect)) bad(where, "actions " + JSON.stringify(got) + " != " + JSON.stringify(st.expect));
        if ("stack" in st && !same(m.stack.map((c) => c.key), st.stack)) bad(where, "stack");
        if ("active" in st && m.screen() !== st.active) bad(where, "active " + m.screen() + " != " + st.active);
        if ("owners" in st && !same(sorted(m.snapshotOwners()), sorted(st.owners))) bad(where, "owners " + JSON.stringify(m.snapshotOwners()));
        if ("refcounts" in st && !same(sorted(m.refcounts()), sorted(st.refcounts))) bad(where, "refcounts " + JSON.stringify(m.refcounts()));
        if ("panes" in st && !same(sorted(m.panes()), sorted(st.panes))) bad(where, "panes " + JSON.stringify(m.panes()));
        if ("text_client" in st && m.textClient !== st.text_client) bad(where, "text_client");
      });
    }
  }
  for (const sc of V.presentation.scenarios) {
    checks++;
    const got = chooseSurface(sc.prefs, sc.surfaces, sc.remembered);
    if (got !== sc.expect) bad("presentation/" + sc.name, got + " != " + sc.expect);
  }
  for (const sc of V.levels.scenarios) {
    checks++;
    const got = effectiveLevel(sc.context_level, sc.client_cap);
    if (got !== sc.expect) bad("levels/" + sc.name, got + " != " + sc.expect);
  }
  wpmu.events.raise("conformance", checks, fails.length, fails.slice(0, 20).join("\n"));
}
