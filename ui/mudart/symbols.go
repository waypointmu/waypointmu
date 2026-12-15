// SPDX-License-Identifier: GPL-3.0-or-later

package mudart

import (
	"fmt"
	"slices"
	"strings"
)

// Symbol is one named part of a drawing on its own, for a front end that draws it many times.
// Every colour slot of the part is a placeholder colour in SVG, so the front end can put the
// colour of a room or of the theme in its place without asking for the drawing again.
type Symbol struct {
	W      float64                 `json:"w"`
	H      float64                 `json:"h"`
	SVG    string                  `json:"svg"`
	Colors map[string]SymbolColour `json:"colors,omitempty"` // slot name
}

// SymbolColour is a colour slot: the placeholder written in the SVG and the slot's own colour.
type SymbolColour struct {
	Key     string `json:"key"`
	Default string `json:"default"`
}

// MaxSymbols is how many symbols one drawing gives.
const MaxSymbols = 256

// Symbols returns the drawing's parts that have an id and SVG, by id. A part's clip is the
// symbol's box; one without a clip has the part's own box, so a part of a sheet is that part
// alone.
func (d *Doc) Symbols() (map[string]Symbol, error) {
	parts := map[string]any{}
	colours := map[string]map[string]SymbolColour{}
	for _, l := range d.layers {
		if l.id == "" || !l.hasSVG || len(parts) >= MaxSymbols {
			continue
		}
		set := map[string]any{"visible": true}
		var names []string
		for name, v := range l.slots {
			if s, ok := v.(string); ok {
				if _, ok := rgba(s); ok {
					names = append(names, name)
				}
			}
		}
		slices.Sort(names)
		for i, name := range names {
			if i > 255 {
				break
			}
			key := fmt.Sprintf("#fd01%02x", i)
			set[name] = key
			if colours[l.id] == nil {
				colours[l.id] = map[string]SymbolColour{}
			}
			colours[l.id][name] = SymbolColour{Key: key, Default: str(l.slots[name])}
		}
		parts[l.id] = set
	}
	f, err := d.Frame(State{Parts: parts})
	if err != nil {
		return nil, err
	}
	out := map[string]Symbol{}
	for _, l := range f.Layers {
		if _, ok := parts[l.Key]; ok && l.SVG != "" {
			sym := Symbol{W: l.W, H: l.H, SVG: l.SVG, Colors: colours[l.Key]}
			if part := d.byID[l.Key]; part != nil && part.clip == nil && len(part.box) == 4 && part.box[2] > 0 && part.box[3] > 0 {
				view := func(r []float64) string {
					return `viewBox="` + text(r[0]) + " " + text(r[1]) + " " + text(r[2]) + " " + text(r[3]) + `"`
				}
				sym.SVG = strings.Replace(sym.SVG, view(d.viewBox), view(part.box), 1)
				sym.W, sym.H = part.box[2], part.box[3]
			}
			out[l.Key] = sym
		}
	}
	return out, nil
}
