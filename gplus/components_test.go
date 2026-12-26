// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"slices"
	"strings"
	"testing"
)

// Components, if/each and flex in a layout that requires them (docs/design/41 section 9); the
// same view's floor layout is what a client without the features gets.
func componentFixture() map[string]string {
	return map[string]string{
		"gmcp.xml": `<gmcp><subscribe>Char.Vitals 1</subscribe><views><view name="ops" reads="Char.Vitals Char.Items">
		  <layout file="layouts/rich.layout.xml" requires="components flex"/>
		  <layout file="layouts/plain.layout.xml" requires=""/></view></views>
		  <routes><route kind="console" id="ops" view="ops"/></routes></gmcp>`,
		"layouts/rich.layout.xml": `<layout format="1" id="rich" version="1"><screen id="rich" textport="none">
		  <component name="Vital" props="name,value,max=100,tone=ok"><bar label="{name}" value="{value}" max="{max}" tone="{tone}"/></component>
		  <component name="Card" props="title"><vbox title="{title}"><insert/><insert name="foot"><label text="no foot"/></insert></vbox></component>
		  <vbox id="root" justify="center">
		    <Vital id="hp" name="HP" value="{@Char.Vitals:hp}" grow="2"/>
		    <Vital id="mp" name="MP" value="{gmcp.Char.Vitals.mp}" tone="accent"/>
		    <if test="{gmcp.Char.Vitals.hp &lt; 20}"><label id="low" text="Low health" tone="alert"/></if>
		    <else><label id="fine" text="HP {gmcp.Char.Vitals.hp} of {@Char.Vitals:hp}"/></else>
		    <each id="items" in="{@Char.Items:list}" as="it" dir="row" wrap="true" gap="4">
		      <button id="use" text="{it.name} x{it.n}"><on event="click" cmd="item.use" args='{"id":"{it.id}"}'/><on event="click" send="look"/></button>
		    </each>
		    <Card title="Bag of {gmcp.Char.Vitals.who}"><label id="body" text="{{literal}}"/></Card>
		    <label id="evil" text="{gmcp.Char.Vitals.who}"/>
		  </vbox></screen></layout>`,
		"layouts/plain.layout.xml": `<layout format="1" id="plain" version="1"><screen id="plain" textport="none">
		  <label id="old" text="{braces} {@Char.Vitals:hp}" grow="1"/></screen></layout>`,
	}
}

func TestLayoutComponents(t *testing.T) {
	caps := guiCaps
	caps.Features = append([]string{FlexFeature}, caps.Features...)
	_, w, h := newWorld(t, caps, "", componentFixture())
	w.SetPlaces(aboard)
	items := func(list ...any) map[string]any { return map[string]any{"list": list} }
	ale := map[string]any{"id": "a1", "name": "ale", "n": 2.0}
	bread := map[string]any{"id": "b2", "name": "bread", "n": 1.0}
	w.SetData("Char.Vitals", map[string]any{"hp": 80.0, "mp": 30.0, "who": "@color.ok {@Char.Vitals:hp}"})
	w.SetData("Char.Items", items(ale, bread))
	all := nodes(w.Model())

	hp, mp := all["main/hp"], all["main/mp"]
	if hp == nil || hp.Widget != "bar" || hp.Props["value"] != 80.0 || hp.Props["max"] != 100.0 || hp.Props["label"] != "HP" || hp.Props["grow"] != 2.0 {
		t.Fatalf("hp %+v (reports %v)", hp, h.reports)
	}
	if mp.Props["value"] != 30.0 || mp.Props["tone"] != "accent" || all["main/root"].Props["justify"] != "center" {
		t.Fatalf("mp %+v", mp)
	}
	if all["main/low"] != nil || all["main/fine"].Props["text"] != "HP 80 of 80" {
		t.Fatalf("if/else %+v", all["main/fine"])
	}
	row := all["main/items"]
	if row.Widget != "hbox" || row.Props["wrap"] != true || len(row.Children) != 2 || row.Children[0].ID != "main/use.a1" ||
		row.Children[1].Props["text"] != "bread x1" {
		t.Fatalf("each %+v", row)
	}
	// data is shown, never read again as a binding or a token
	if got := all["main/evil"].Props["text"]; got != "@color.ok {@Char.Vitals:hp}" {
		t.Fatalf("data was read again: %q", got)
	}
	var texts []string
	walk(all["main/root"].Children, func(n *Node) {
		if n.Widget == "label" || n.Props["title"] != nil {
			texts = append(texts, Text(n.Props["text"])+Text(n.Props["title"]))
		}
	})
	if !slices.Contains(texts, "{literal}") || !slices.Contains(texts, "no foot") || !strings.HasPrefix(texts[1], "Bag of @color.ok") {
		t.Fatalf("card %q", texts)
	}

	w.SetData("Char.Vitals", map[string]any{"hp": 5.0, "mp": 30.0})
	w.SetData("Char.Items", items(bread))
	all = nodes(w.Model())
	if all["main/low"] == nil || all["main/fine"] != nil || len(all["main/items"].Children) != 1 || all["main/use.b2"] == nil {
		t.Fatalf("after change %+v", all["main/items"])
	}
	if slices.ContainsFunc(h.reports, func(r string) bool { return !strings.Contains(r, "TEXTPORT_NONE") }) {
		t.Fatal("reported", h.reports)
	}
	if err := w.Activate(Event{Target: "main/use.b2", Event: "click"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(h.cmds, "|"); !strings.Contains(got, "item.use") || !strings.Contains(got, "b2") {
		t.Fatalf("command %q", got)
	}
}

// Without the features the same package shows its other layout, read as it always was.
func TestLayoutWithoutComponents(t *testing.T) {
	caps := guiCaps
	caps.Features = []string{"layout"}
	_, w, _ := newWorld(t, caps, "", componentFixture())
	w.SetPlaces(aboard)
	w.SetData("Char.Vitals", map[string]any{"hp": 80.0})
	old := nodes(w.Model())["main/old"]
	if old == nil || old.Props["text"] != "{braces} 80" || old.Props["grow"] != nil {
		t.Fatalf("%+v", old)
	}
}
