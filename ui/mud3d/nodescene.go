// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"encoding/json"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
)

// A "mud3d" node that names models by path, or has a list of objects, is a 3D view (SCENE.md): the engine reads the
// models from the package, places everything (Place, in scene.go), and puts the result in the node's "scene" prop for
// a host that draws it itself, and in "picture" for a host that only shows pictures.

// The frame the placement is computed on. The result is in parts of the frame's width from its middle, so a host
// draws it into a box of any shape and the horizontal field stays the same.
const (
	sceneW = 1600
	sceneH = 900
)

const (
	maxSceneProps  = MaxContacts + MaxMarkers
	autoMagFill    = 0.3  // "auto" magnification: the tracked object's part of the width
	singleSpan     = 0.55 // a lone model's size, in parts of the width
	maxSceneBytes  = 4 << 20
	scenePicSuffix = "?az=0&el=0&lod=0"
)

// IsModelPath reports whether a node's "model" names a file; otherwise it is the id load gave.
func IsModelPath(model string) bool {
	switch strings.ToLower(path.Ext(model)) {
	case ".mud3de", ".m3b", ".mud3d":
		return true
	}
	return false
}

// IsScene reports whether a node's props describe a 3D view rather than one loaded ship.
func IsScene(props map[string]any) bool {
	model, _ := props["model"].(string)
	return props["objects"] != nil || IsModelPath(model)
}

type scenePart struct {
	Key    string   `json:"key"`
	Kind   string   `json:"kind"` // model, body, marker or none
	Asset  string   `json:"asset,omitempty"`
	X      float64  `json:"x"` // from the middle, in parts of the width
	Y      float64  `json:"y"`
	S      float64  `json:"s"` // apparent diameter, in parts of the width
	Az     float64  `json:"az"`
	El     float64  `json:"el"`
	Roll   float64  `json:"roll"`
	Depth  float64  `json:"depth"`
	Marker bool     `json:"marker,omitempty"`
	Target bool     `json:"target,omitempty"`
	Label  string   `json:"label,omitempty"`
	Pal    string   `json:"palette,omitempty"`
	Damage []string `json:"damage,omitempty"`
	Error  string   `json:"error,omitempty"`
}

type sceneValue struct {
	V     int         `json:"v"`
	Fov   float64     `json:"fov"` // horizontal, after magnification
	Mag   float64     `json:"mag"`
	Parts []scenePart `json:"parts"` // far first
	Error string      `json:"error,omitempty"`
}

// Scene is the 3D view a node of owner asks for: the value of its "scene" prop and the name of its picture.
func (s *Store) Scene(owner string, props map[string]any) (value map[string]any, picture string) {
	sv, assets := s.layScene(owner, props)
	b, err := json.Marshal(sv)
	if err != nil {
		return nil, ""
	}
	key := contentKey(b)
	s.mu.Lock()
	s.scenes.put(key, key, &drawnScene{sv, assets}, len(b))
	for _, a := range assets {
		s.assets.put(a.key, a.key, a, a.bytes) // in reach of a host while a node shows it
	}
	s.mu.Unlock()
	_ = json.Unmarshal(b, &value)
	return value, key + scenePicSuffix
}

func num(m map[string]any, k string) (float64, bool) {
	v, ok := m[k].(float64)
	if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func round(v float64, places float64) float64 {
	k := math.Pow(10, places)
	if r := math.Round(v*k) / k; r != 0 {
		return r
	}
	return 0 // never -0
}

type namedObject struct {
	key string
	m   map[string]any
}

// objectsOf reads "objects": a list of tables with a key, or a table of them by key.
func objectsOf(v any) ([]namedObject, error) {
	var out []namedObject
	switch t := v.(type) {
	case nil:
	case []any:
		for i, e := range t {
			m, ok := e.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("object %d is not a table", i+1)
			}
			key, _ := m["key"].(string)
			if key == "" {
				key = fmt.Sprintf("#%d", i+1)
			}
			out = append(out, namedObject{key, m})
		}
	case map[string]any:
		for _, k := range sortedKeys(t) {
			if m, ok := t[k].(map[string]any); ok {
				out = append(out, namedObject{k, m})
			}
		}
	default:
		return nil, fmt.Errorf("objects is not a list")
	}
	if len(out) > maxSceneProps {
		return nil, fmt.Errorf("%d objects; the limit is %d", len(out), maxSceneProps)
	}
	return out, nil
}

func (s *Store) layScene(owner string, props map[string]any) (sceneValue, []*asset) {
	out := sceneValue{V: 1, Fov: DefaultFovH, Mag: 1, Parts: []scenePart{}}
	var used []*asset
	use := func(name string) (*asset, error) {
		a, err := s.asset(owner, name)
		if err == nil && !slices.Contains(used, a) {
			used = append(used, a)
		}
		return a, err
	}
	if props["objects"] == nil {
		// one model, filling the view, seen as heading and elevation say (as a loaded ship is)
		name, _ := props["model"].(string)
		p := scenePart{Key: "model", Kind: "none", S: singleSpan, Depth: 1}
		a, err := use(name)
		if err != nil {
			p.Error, out.Error = err.Error(), err.Error()
		} else {
			p.Kind, p.Asset = a.kind(), a.key
			az, ok := num(props, "heading")
			if !ok {
				az = a.view[0]
			}
			el, ok := num(props, "elevation")
			if !ok {
				el = a.view[1]
			}
			p.Az, p.El = round(az, 1), round(el, 1)
			p.Pal, _ = props["palette"].(string)
			p.Damage = stringList(props["damage"])
		}
		out.Parts = append(out.Parts, p)
		return out, used
	}

	objs, err := objectsOf(props["objects"])
	if err != nil {
		out.Error = err.Error()
		return out, used
	}
	camera, _ := props["camera"].(map[string]any)
	track, _ := camera["track"].(string)

	scene := NewScene("node", DefaultFovH)
	assets := map[string]*asset{}
	problems := map[string]string{}
	contacts, markers, labels := map[string]any{}, map[string]any{}, map[string]any{}
	target := ""
	for _, o := range objs {
		m := o.m
		if l, _ := m["label"].(string); l != "" {
			labels[o.key] = l
		}
		if t, _ := m["target"].(bool); t {
			target = o.key
		}
		c := map[string]any{}
		for from, to := range map[string]string{"bearing": "bearing", "mark": "mark", "distance": "distance_m", "size": "size_m",
			"heading": "heading", "mark_angle": "mark_angle", "roll": "roll", "facing_bearing": "facing_bearing",
			"palette": "palette", "damage": "damage"} {
			if v, ok := m[from]; ok {
				c[to] = v
			}
		}
		if mk, _ := m["marker"].(bool); mk {
			markers[o.key] = map[string]any{"bearing": c["bearing"], "mark": c["mark"], "distance_m": c["distance_m"]}
			for k, v := range markers[o.key].(map[string]any) {
				if v == nil {
					delete(markers[o.key].(map[string]any), k)
				}
			}
			continue
		}
		if name, _ := m["model"].(string); name != "" {
			a, err := use(name)
			if err != nil {
				problems[o.key] = err.Error()
			} else {
				assets[o.key] = a
				if v, ok := num(c, "size_m"); !ok || v <= 0 {
					c["size_m"] = a.sizeM
				}
			}
		}
		contacts[o.key] = c
	}
	patch := map[string]any{"contacts": contacts, "markers": markers, "labels": labels}
	if target == "" {
		target = track
	}
	if target != "" {
		patch["target"] = target
	}
	if err := scene.Apply(patch); err != nil {
		out.Error = strings.TrimPrefix(err.Error(), "scene: ")
		return out, used
	}
	if err := aim(scene, camera, track, target, props); err != nil {
		out.Error = err.Error()
	}

	items, fov := scene.Snapshot(sceneW, sceneH)
	out.Fov, out.Mag = round(fov, 8), scene.View.Mag
	for _, it := range items {
		// behind the viewer, or no number JSON can carry
		if it.Depth <= 0 || math.IsNaN(it.X) || math.IsNaN(it.Y) {
			continue
		}
		p := scenePart{Key: it.Key, X: round((it.X-sceneW/2)/sceneW, 5), Y: round((it.Y-sceneH/2)/sceneW, 5), Depth: it.Depth,
			Target: it.Target, Label: it.Label, Marker: it.Marker, Kind: "marker", Error: problems[it.Key]}
		p.S = round(min(it.Px/sceneW, 4), 5)
		if c := scene.Contacts[it.Key]; c != nil {
			a := assets[it.Key]
			switch {
			case a == nil:
				p.Kind = "none"
			case !it.Marker:
				p.Kind, p.Asset = a.kind(), a.key
				p.Az, p.El, p.Roll = round(it.ViewAz, 1), round(it.ViewEl, 1), round(it.Roll, 1)
				p.Pal, p.Damage = c.Palette, c.Damage
			}
		}
		// off the picture altogether
		if math.Abs(p.X) > 0.5+p.S || math.Abs(p.Y) > 0.5+p.S {
			continue
		}
		out.Parts = append(out.Parts, p)
	}
	slices.SortStableFunc(out.Parts, func(x, y scenePart) int {
		switch {
		case x.Depth > y.Depth:
			return -1
		case x.Depth < y.Depth:
			return 1
		}
		return 0
	})
	return out, used
}

// aim sets the scene's view from the node's camera, with CameraFor and AutoMag.
func aim(scene *Scene, camera map[string]any, track, target string, props map[string]any) error {
	v := SceneView{Mag: 1}
	v.Bearing, _ = num(camera, "bearing")
	v.Mark, _ = num(camera, "mark")
	v.Roll, _ = num(camera, "roll")
	if fov, ok := num(camera, "fov"); ok {
		if fov < 1 || fov > 179 {
			return fmt.Errorf("camera fov %v outside 1..179", fov)
		}
		v.FovH = fov
	}
	// where the tracked object (or, for a camera mode that needs one, the target) is
	var at CamContact
	var distance float64
	have := false
	name := track
	if name == "" {
		name = target
	}
	if c := scene.Contacts[name]; c != nil {
		at, distance, have = CamContact{Bearing: c.Bearing, Mark: c.Mark, SizeM: c.SizeM}, c.DistanceM, true
	} else if m := scene.Markers[name]; m != nil {
		at, distance, have = CamContact{Bearing: m.Bearing, Mark: m.Mark}, m.DistanceM, true
	}
	if s, _ := camera["mode"].(string); s != "" && s != string(CamFree) {
		mode, err := ParseCameraMode(s)
		if err != nil {
			return err
		}
		own := map[string]any{}
		if o, ok := camera["own"].(map[string]any); ok {
			own = o
		}
		var o CamOwn
		o.Bearing, _ = num(own, "bearing")
		o.Mark, _ = num(own, "mark")
		o.Roll, _ = num(own, "roll")
		if mode == CamTrack || mode == CamFollow {
			if !have {
				return fmt.Errorf("camera mode %s needs track = <an object's key>", s)
			}
		}
		if cv, ok := CameraFor(mode, o, at); ok {
			v.Bearing, v.Mark, v.Roll = cv.Bearing, cv.Mark, cv.Roll
		}
	} else if track != "" && have {
		v.Bearing, v.Mark = at.Bearing, at.Mark
	}
	switch m := camera["mag"].(type) {
	case float64:
		v.Mag = math.Max(1, math.Min(m, MagSteps[len(MagSteps)-1]))
	case string:
		if m != "auto" {
			return fmt.Errorf(`camera mag is a number or "auto"`)
		}
		if have {
			// the magnification in use is kept while it is near enough
			var current float64
			if old, ok := props["scene"].(map[string]any); ok {
				current, _ = num(old, "mag")
			}
			v.Mag = math.Max(1, AutoMag(at.SizeM, distance, autoMagFill, nil, current))
		}
	}
	scene.View = v
	return nil
}

func stringList(v any) []string {
	var out []string
	l, _ := v.([]any)
	for _, e := range l {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
