// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/ui"
)

// What one vitals update costs the engine and the wire, three ways: rebuilding the panel (as a
// widget re-rendering its HTML does), setting element properties from a script, and a compiled
// template bound to GMCP. Script run time is not counted, which only flatters the first two.
// go test ./ui/wm -run VitalsUpdateCost -v
func TestVitalsUpdateCost(t *testing.T) {
	// a bare panel, and one with 20 lines of fixed content around the bars (a character sheet)
	for _, static := range []int{0, 20} {
		t.Run(fmt.Sprintf("static=%d", static), func(t *testing.T) { vitalsCost(t, static) })
	}
}

func vitalsCost(t *testing.T, static int) {
	const rounds = 2000
	bars := []string{"hp", "mp", "mv", "xp"}
	tones := []string{"ok", "accent", "warn", "dim"}
	vals := func(i int) map[string]float64 {
		return map[string]float64{"hp": float64(50 + i%50), "mp": float64(20 + i%30), "mv": float64(70 + i%9), "xp": 40}
	}
	type result struct {
		bytes, patches int
		each           time.Duration
	}
	measure := func(trees *ui.Trees, update func(i int)) result {
		var r result
		count := false
		cancel := trees.Subscribe(func(u ui.Update) {
			if count {
				b, _ := json.Marshal(u)
				r.bytes += len(b)
				r.patches += len(u.Patches)
			}
		})
		defer cancel()
		update(0)
		count = true
		for i := 1; i <= 100; i++ {
			update(i)
		}
		count = false
		start := time.Now()
		for i := range rounds {
			update(i)
		}
		return result{r.bytes / 100, r.patches / 100, time.Since(start) / rounds}
	}

	// 1. rebuild and replace
	build := func(i int) *ui.Node {
		root := &ui.Node{ID: "n1", Widget: "col", Layout: ui.Layout{Dir: "col", Gap: "4px"}, Children: []*ui.Node{
			{ID: "n2", Widget: "heading", Props: map[string]ui.Value{"value": "Vitals"}}}}
		for k, name := range bars {
			v := vals(i)[name]
			root.Children = append(root.Children, &ui.Node{ID: ui.NodeID("g" + name), Widget: "gauge", Props: map[string]ui.Value{
				"label": name, "value": v, "max": 100.0, "tone": tones[k], "text": fmt.Sprintf("%v/100", v)}})
		}
		for k := range static {
			root.Children = append(root.Children, &ui.Node{ID: ui.NodeID(fmt.Sprintf("s%d", k)), Widget: "label", Props: map[string]ui.Value{"text": "a fixed line of the sheet"}})
		}
		return root
	}
	trees := ui.NewTrees(ui.Options{})
	id, err := trees.Mount("pkg:v", "w", ui.Surface{Kind: "dock"}, build(0))
	if err != nil {
		t.Fatal(err)
	}
	replace := measure(trees, func(i int) {
		if err := trees.Apply(id, []ui.Patch{{Op: ui.OpReplace, Node: "n1", Sub: build(i)}}); err != nil {
			t.Fatal(err)
		}
	})

	// 2. the element API
	m, etrees, _, _ := newWM(t)
	els := m.Elements()
	mk := func(kind, name, parent string, props map[string]ui.Value) {
		if _, err := els.Create("pkg:v", kind, name, parent, props); err != nil {
			t.Fatal(err)
		}
	}
	mk("window", "win", "", nil)
	mk("vbox", "col", "win", nil)
	mk("label", "title", "col", map[string]ui.Value{"text": "Vitals"})
	for _, name := range bars {
		mk("gauge", "g"+name, "col", map[string]ui.Value{"value": 1.0, "max": 100.0, "text": "1/100"})
	}
	for k := range static {
		mk("label", fmt.Sprintf("s%d", k), "col", map[string]ui.Value{"text": "a fixed line of the sheet"})
	}
	elements := measure(etrees, func(i int) {
		_ = els.Batch(func() error {
			for _, name := range bars {
				v := vals(i)[name]
				if err := els.Set("pkg:v", "g"+name, map[string]ui.Value{"value": v, "text": fmt.Sprintf("%v/100", v)}); err != nil {
					t.Fatal(err)
				}
			}
			return nil
		})
	})

	// 3. compiled template
	src := `<vbox gap="4px"><heading>Vitals</heading>`
	for k, name := range bars {
		src += fmt.Sprintf(`<bar label="%[1]s" value="{gmcp.Char.Vitals.%[1]s}" max="100" tone="%[2]s" text="{value}/{max}"/>`, name, tones[k])
	}
	for range static {
		src += `<label text="a fixed line of the sheet"/>`
	}
	root, err := ui.Compile(src + `</vbox>`)
	if err != nil {
		t.Fatal(err)
	}
	ctrees := ui.NewTrees(ui.Options{})
	if _, err := ctrees.Mount("pkg:v", "w", ui.Surface{Kind: "dock"}, root); err != nil {
		t.Fatal(err)
	}
	compiled := measure(ctrees, func(i int) {
		m := map[string]ui.Value{}
		for k, v := range vals(i) {
			m[k] = v
		}
		if err := ctrees.SetData("engine", "w", "gmcp", map[string]ui.Value{"Char": map[string]ui.Value{"Vitals": m}}); err != nil {
			t.Fatal(err)
		}
	})

	for _, r := range []struct {
		name string
		r    result
	}{{"rebuild and replace", replace}, {"element set", elements}, {"compiled template", compiled}} {
		t.Logf("%-20s %5d bytes %2d patches %8s per update", r.name, r.r.bytes, r.r.patches, r.r.each)
	}
	if compiled.bytes >= elements.bytes || compiled.bytes >= replace.bytes {
		t.Errorf("a compiled template sends more: %+v %+v %+v", replace, elements, compiled)
	}
}
