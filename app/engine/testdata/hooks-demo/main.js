// A test fixture only: a global extension using the arrangement, world and quick hooks. It keeps
// one arrangement per name in its own memory and applies the one a world's field names.
export async function start() {
  // a linked folder is asked, as any extension that is not shipped in the client
  if (!(await wpmu.perm.request("ui:worlds", "world fields and events")) || !(await wpmu.perm.request("ui:arrangement", "arrangements"))) return;
  const kept = { night: { edges: { left: { depth: {}, slots: [{ fr: 1, tabs: ["pkg:x/map"], shown: "pkg:x/map" }] } } } };
  if (await wpmu.perm.request("ui:client", "menu items and Quick access entries")) {
    wpmu.ui.menu.add({ path: "Demo/Apply night", tooltip: "apply night", onClick: () => wpmu.events.raise("demo.clicked", "night") });
  }
  wpmu.worlds.fields.register({ id: "choice", label: "Choice", type: "select", help: "Applied when the world connects",
    options: () => ["", ...Object.keys(kept)] });
  wpmu.events.on("world.connected", (e) => {
    const want = wpmu.worlds.getField(e.name, "choice");
    if (want && kept[want]) wpmu.ui.arrangement.set(kept[want], { world: e.name });
    wpmu.events.raise("demo.connected", e.name, want);
  });
}
