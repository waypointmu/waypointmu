// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// rawmapview.go: ui._raw.mapview, the calls on a mapview widget (ui/mapview.go). Each is one or a
// few patches of the node, so JavaScript and Lua have the same calls with the same checks as
// ui._raw.wm.patch.

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/waypointmu/waypointmu/ui"
)

func init() {
	node := []string{"tree", "node"}
	rawOps["mapview.load"] = mapviewOp(append(node, "scene"), rawMapLoad)
	rawOps["mapview.patch"] = mapviewOp(append(node, "changes"), rawMapPatch)
	rawOps["mapview.view"] = mapviewOp(append(node, "view"), rawMapView)
	rawOps["mapview.markers"] = mapviewOp(append(node, "markers"), rawMapMarkers)
	rawOps["mapview.highlight"] = mapviewOp(append(node, "ids", "options"), rawMapHighlight)
}

func mapviewOp(params []string, fn func(h RawHost, a rawArgs) ([]ui.Patch, error)) rawOp {
	return withWM(false, params, func(h RawHost, m *WM, a rawArgs) (any, error) {
		if a.str(0) == "" || a.str(1) == "" {
			return nil, errors.New("mapview: the window's tree and the mapview's node id come first")
		}
		ps, err := fn(h, a)
		if err != nil || len(ps) == 0 {
			return nil, err
		}
		for i := range ps {
			ps[i].Node = ui.NodeID(a.str(1))
		}
		return nil, m.Patch(h.Owner(), a.str(0), ps)
	})
}

var mapSceneLists = []string{"rooms", "links", "labels"}

// rawMapLoad replaces the whole scene: a list the scene does not name becomes empty.
func rawMapLoad(h RawHost, a rawArgs) ([]ui.Patch, error) {
	scene, ok := a.any(2).(map[string]any)
	if !ok {
		return nil, errors.New("mapview.load(tree, node, scene): scene is {cell, rooms, links, labels}")
	}
	var ps []ui.Patch
	for _, k := range mapSceneLists {
		v := scene[k]
		if m, ok := v.(map[string]any); v == nil || (ok && len(m) == 0) {
			v = []any{}
		}
		ps = append(ps, ui.Patch{Op: ui.OpSetProp, Prop: k, Value: v})
	}
	if c, ok := scene["cell"]; ok {
		ps = append(ps, ui.Patch{Op: ui.OpSetProp, Prop: "cell", Value: c})
	}
	if s, ok := scene["symbols"].(string); ok {
		ps = append(ps, ui.Patch{Op: ui.OpSetProp, Prop: "symbols", Value: s}, mapArtPatch(h, s))
	}
	return ps, nil
}

// rawMapPatch changes entries by id: {rooms = {set = [...], remove = [...]}, links = ..., ...}.
func rawMapPatch(_ RawHost, a rawArgs) ([]ui.Patch, error) {
	changes, ok := a.any(2).(map[string]any)
	if !ok {
		return nil, errors.New("mapview.patch(tree, node, changes): changes is {rooms = {set, remove}, ...}")
	}
	var ps []ui.Patch
	for k := range changes {
		if k != "rooms" && k != "links" && k != "labels" && k != "markers" {
			return nil, fmt.Errorf("mapview.patch: %q is not rooms, links, labels or markers", k)
		}
	}
	for _, k := range []string{"rooms", "links", "labels", "markers"} {
		if v, ok := changes[k]; ok {
			ps = append(ps, ui.Patch{Op: ui.OpMergeProp, Prop: k, Value: v})
		}
	}
	return ps, nil
}

var mapViewSeq atomic.Int64

// rawMapView moves the view. Each call is applied, also one equal to the last: the user may have
// panned away since.
func rawMapView(_ RawHost, a rawArgs) ([]ui.Patch, error) {
	v, ok := a.any(2).(map[string]any)
	if !ok {
		return nil, errors.New("mapview.view(tree, node, view): view is {x, y, z, zoom, follow}")
	}
	v["seq"] = float64(mapViewSeq.Add(1))
	return []ui.Patch{{Op: ui.OpSetProp, Prop: "view", Value: v}}, nil
}

func rawMapMarkers(_ RawHost, a rawArgs) ([]ui.Patch, error) {
	v := a.any(2)
	if m, ok := v.(map[string]any); v == nil || (ok && len(m) == 0) {
		v = []any{}
	}
	return []ui.Patch{{Op: ui.OpSetProp, Prop: "markers", Value: v}}, nil
}

func rawMapHighlight(_ RawHost, a rawArgs) ([]ui.Patch, error) {
	ids := a.any(2)
	if m, ok := ids.(map[string]any); ids == nil || (ok && len(m) == 0) {
		ids = []any{}
	}
	if _, ok := ids.([]any); !ok {
		return nil, errors.New("mapview.highlight(tree, node, ids, options): ids is a list of room ids")
	}
	v := map[string]any{"ids": ids}
	if o, ok := a.any(3).(map[string]any); ok {
		for _, k := range []string{"symbol", "color"} {
			if s, ok := o[k].(string); ok {
				v[k] = s
			}
		}
	}
	return []ui.Patch{{Op: ui.OpSetProp, Prop: "highlight", Value: v}}, nil
}

// mapArtPatch sets a mapview's art prop: the symbols of the package's drawing at path, or none.
// A drawing that cannot be read leaves the plain drawing.
func mapArtPatch(h RawHost, path string) ui.Patch {
	p := ui.Patch{Op: ui.OpSetProp, Prop: "art"}
	if art := mapArt(h, path); art != nil {
		p.Value = art
	}
	return p
}

func mapArt(h RawHost, path string) ui.Value {
	if path == "" {
		return nil
	}
	src, _ := json.Marshal(path)
	d, err := rawArtDoc(h, rawArgs{src})
	if err != nil {
		return nil
	}
	syms, err := d.Symbols()
	if err != nil || len(syms) == 0 {
		return nil
	}
	b, _ := json.Marshal(syms)
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

// mapNode gives a mapview node about to be shown its art, whatever the script put there.
func mapNode(h RawHost, n *ui.Node) {
	delete(n.Props, "art")
	mapTiles(h, n)
	if path, _ := n.Props["symbols"].(string); path != "" {
		if art := mapArt(h, path); art != nil {
			n.Props["art"] = art
		}
	}
}
