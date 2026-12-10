// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// wpmu.ui._raw.mud3d.scene_*: the 3D viewscreen's scene state (ui/mud3d scene.go, SCENE.md). scene_open makes a scene,
// scene_set merges a patch (refused whole if any part is wrong), scene_place says where contacts fall on a picture,
// scene_close frees it. scene_support tells a pack what the host can do, so it can pick baked art without opening a
// scene. No window changes.

import (
	"encoding/json"
	"fmt"

	"github.com/waypointmu/waypointmu/ui/mud3d"
)

func rawSceneOpen(_ RawHost, a rawArgs) (any, error) {
	return mud3d.Scenes.Open(a.num(0)), nil
}

// rawSceneSet(id, patch).
func rawSceneSet(_ RawHost, a rawArgs) (any, error) {
	var patch map[string]any
	if len(a) < 2 {
		return nil, fmt.Errorf("scene: scene_set needs an id and a patch")
	}
	if err := json.Unmarshal(a[1], &patch); err != nil {
		return nil, fmt.Errorf("scene: the patch is not a table")
	}
	return nil, mud3d.Scenes.Set(a.str(0), patch)
}

// rawScenePlace(id, w, h): the placements, as tables.
func rawScenePlace(_ RawHost, a rawArgs) (any, error) {
	ps, err := mud3d.Scenes.Place(a.str(0), int(a.num(1)), int(a.num(2)))
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(ps))
	for _, p := range ps {
		row := map[string]any{"key": p.Key, "x": p.X, "y": p.Y, "depth": p.Depth, "marker": p.Marker, "target": p.Target}
		if p.Px < 1e308 {
			row["px"] = p.Px
		}
		if p.Label != "" {
			row["label"] = p.Label
		}
		if p.Heading == p.Heading { // not NaN
			row["heading"] = p.Heading
			row["mark_angle"] = p.MarkAngle
		}
		out = append(out, row)
	}
	return out, nil
}

func rawSceneClose(_ RawHost, a rawArgs) (any, error) {
	mud3d.Scenes.Close(a.str(0))
	return nil, nil
}

// rawSceneSupport: what the host draws. Scenes are state now; the picture path (ZScene, or the WebGL stage behind the
// host) says so when it is wired.
func rawSceneSupport(_ RawHost, _ rawArgs) (any, error) {
	return map[string]any{"state": true, "pictures": false, "backends": []string{}}, nil
}
