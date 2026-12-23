// SPDX-License-Identifier: GPL-3.0-or-later

package slotspec

import (
	"encoding/json"
	"strings"
	"testing"
)

func parseItems(t *testing.T, items string) (*Parsed, error) {
	t.Helper()
	return Parse(Env{Official: true}, "pkg", "w", Target{Slot: InputAbove}, "bar", json.RawMessage(`{"items":`+items+`}`), nil)
}

func TestItemLookFields(t *testing.T) {
	p, err := parseItems(t, `[
 {"id":"look","label":"Look","icon":"eye","group":"commands","role":"secondary","hue":"accent","run":{"$cb":1}},
 {"id":"d1","kind":"divider","group":"commands"},
 {"id":"n","label":"N","role":"ghost","hue":"tertiary","active":true,"fold":true,"run":{"$cb":2}},
 {"id":"sp","kind":"spacer"},
 {"id":"lock","label":"Gate","role":"primary","hue":"warn","disabled":true,"run":{"$cb":3}},
 {"id":"set","label":"Settings","menu":true,"role":"ghost","run":{"$cb":4}}]`)
	if err != nil {
		t.Fatal(err)
	}
	it := p.View.Items
	if len(it) != 6 || it[1].Kind != "divider" || it[1].Label != "" || it[3].Kind != "spacer" {
		t.Fatalf("items %+v", it)
	}
	if it[0].Group != "commands" || it[0].Role != "secondary" || it[0].Hue != "accent" || !it[2].Active || !it[2].Fold || it[4].Hue != "warn" || !it[5].Menu {
		t.Fatalf("look fields lost: %+v", it)
	}
	if _, has := p.Cbs["d1"]; has || p.Cbs["n"] != 2 {
		t.Fatalf("callbacks %v", p.Cbs)
	}
}

func TestItemLookRefusals(t *testing.T) {
	for name, items := range map[string]string{
		"kind":  `[{"id":"a","label":"A","kind":"menu","run":{"$cb":1}}]`,
		"role":  `[{"id":"a","label":"A","role":"loud","run":{"$cb":1}}]`,
		"hue":   `[{"id":"a","label":"A","hue":"pink","run":{"$cb":1}}]`,
		"group": `[{"id":"a","label":"A","group":"has space","run":{"$cb":1}}]`,
		"dup":   `[{"id":"a","kind":"divider"},{"id":"a","kind":"divider"}]`,
		"badid": `[{"id":"Admin's Nexus","label":"A","run":{"$cb":1}}]`,
		"norun": `[{"id":"a","label":"A"}]`,
		"divid": `[{"id":"a b","kind":"divider"}]`,
	} {
		if _, err := parseItems(t, items); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestItemLimit(t *testing.T) {
	var b []string
	for i := 0; i < MaxBarItems; i++ {
		b = append(b, `{"id":"d`+strings.Repeat("x", i%5)+string(rune('a'+i/5))+`","kind":"divider"}`)
	}
	if _, err := parseItems(t, "["+strings.Join(b, ",")+"]"); err != nil {
		t.Fatalf("%d items refused: %v", MaxBarItems, err)
	}
	b = append(b, `{"id":"over","kind":"divider"}`)
	if _, err := parseItems(t, "["+strings.Join(b, ",")+"]"); err == nil {
		t.Fatal("over the limit accepted")
	}
}

func TestEntryLook(t *testing.T) {
	p, err := Parse(Env{Official: true}, "pkg", "w", Target{Slot: InputAbove}, "bar", json.RawMessage(`{"variant":"pills","caption":"Cobranet","fill":true,"wrap":true,"items":[]}`), nil)
	if err != nil || p.View.Variant != "pills" || p.View.Caption != "Cobranet" || !p.View.Fill || !p.View.Wrap {
		t.Fatalf("%v %+v", err, p)
	}
	for _, bad := range []string{`{"variant":"square","items":[]}`, `{"caption":"` + strings.Repeat("x", 200) + `","items":[]}`} {
		if _, err := Parse(Env{Official: true}, "pkg", "w", Target{Slot: InputAbove}, "bar", json.RawMessage(bad), nil); err == nil {
			t.Errorf("%.30s accepted", bad)
		}
	}
}

func TestEntryDensityAndHeight(t *testing.T) {
	p, err := Parse(Env{Official: true}, "pkg", "w", Target{Slot: InputAbove}, "bar", json.RawMessage(`{"density":"compact","items":[]}`), nil)
	if err != nil || p.View.Density != "compact" || p.View.Height != 0 {
		t.Fatalf("%v %+v", err, p)
	}
	p, err = Parse(Env{Official: true}, "pkg", "w", Target{Slot: InputAbove}, "bar", json.RawMessage(`{"density":"touch","height":28,"items":[]}`), nil)
	if err != nil || p.View.Height != 28 {
		t.Fatalf("%v %+v", err, p)
	}
	for _, bad := range []string{`{"density":"huge","items":[]}`, `{"height":21,"items":[]}`, `{"height":61,"items":[]}`, `{"height":30.5,"items":[]}`, `{"height":"30","items":[]}`} {
		if _, err := Parse(Env{Official: true}, "pkg", "w", Target{Slot: InputAbove}, "bar", json.RawMessage(bad), nil); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}
