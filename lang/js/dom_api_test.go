// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

// The global dom: a page is built with the browser's names, mounted, clicked and patched.
func TestDomDocument(t *testing.T) {
	u := newUIRig(t)
	u.mustLoad("a", "v", `export function start() {
		const doc = dom.create('<style>.hp{color:red}</style><div class="hp" id="hp" data-ship-name="Kite">100</div>' +
			'<ul id="list"></ul><div id="box"><span data-cmd="go" class="b">Go</span></div>' +
			'<input id="in" value="a"><select id="sel"><option>x</option><option>y</option></select>');
		const hp = doc.getElementById("hp");
		const check = (ok, what) => { if (!ok) throw new Error(what); };
		check(hp === doc.querySelector(".hp"), "identity");
		check(hp.dataset.shipName === "Kite" && "shipName" in hp.dataset && Object.keys(hp.dataset).join() === "shipName", "dataset");
		check(doc.getComputedStyle(hp).color === "red", "computed");
		hp.style.backgroundColor = "#000";
		check(hp.style.backgroundColor === "#000" && hp.getAttribute("style") === "background-color: #000", "style");
		check(hp.classList.contains("hp") && hp.classList.length === 1, "classes");
		let order = [];
		doc.getElementById("box").addEventListener("click", (e) => {
			const t = e.target.closest("[data-cmd]");
			order.push("box:" + t.dataset.cmd);
			const li = doc.createElement("li");
			li.textContent = "did " + t.textContent;
			doc.getElementById("list").append(li);
			wpmu.ui._raw.patch(tree, doc.changes());
		});
		doc.addEventListener("click", () => order.push("doc"));
		const input = doc.getElementById("in");
		input.addEventListener("change", (e) => wpmu.events.raise("x", e.target.value));
		input.addEventListener("keydown", (e) => { if (e.key === "Enter") doc.getElementById("hp").textContent = input.value + "!" + order.join(","); wpmu.ui._raw.patch(tree, doc.changes()); });
		doc.getElementById("sel").onchange = (e) => { hp.title = e.target.value; wpmu.ui._raw.patch(tree, doc.changes()); };
		const tree = wpmu.ui._raw.mount({ kind: "panel" }, doc.compile());
		check(dom.unsupported().limitations.length > 0, "limitations");
	}`)
	span, tree := u.findText("a", "Go")
	if span == nil || span.On["click"].Callback == "" {
		t.Fatalf("no clickable span: %+v", span)
	}
	emit := func(n *ui.Node, ev string, v ui.Value) {
		t.Helper()
		if err := u.trees.Emit(tree, n.ID, ev, v); err != nil {
			t.Fatal(err)
		}
		u.loop.RunUntilIdle()
	}
	emit(span, "click", nil)
	if li, _ := u.findText("a", "• did Go"); li == nil {
		t.Fatal("the list was not patched")
	}
	in, _ := u.findNode("a", "in")
	emit(in, "change", "typed")
	emit(in, "submit", "typed")
	if hp, _ := u.findText("a", "typed!box:go,doc"); hp == nil {
		t.Fatal("the input's value or the event order did not reach the script")
	}
	sel, _ := u.findNode("a", "sel")
	emit(sel, "change", "y")
	if hp, _ := u.findNode("a", "hp"); hp.Props["tip"] != "y" {
		t.Fatalf("select %+v", hp)
	}
}

// findText returns the first node of the world's trees showing text, and its tree.
func (u *uiRig) findText(world, text string) (*ui.Node, string) {
	for _, tr := range u.trees.Snapshot("s-" + world).Trees {
		var hit *ui.Node
		var walk func(n *ui.Node)
		walk = func(n *ui.Node) {
			if n.Props["text"] == text && hit == nil {
				hit = n
			}
			for _, c := range n.Children {
				walk(c)
			}
		}
		walk(tr.Root)
		if hit != nil {
			return hit, tr.ID
		}
	}
	return nil, ""
}
