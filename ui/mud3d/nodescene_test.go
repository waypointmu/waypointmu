// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
)

const testShip = `{"mud3de":1,"name":"ship","title":"Ship","faction":"accord","size_m":300,"view":[35,28],
"parts":[["loft","body","hull","hull",{"sections":[[-10,1,1,0,0],[0,4,2,0,0],[10,1,1,0,0]]}]]}`

const testWorld = `{"mud3de":1,"kind":"planet","name":"w","title":"World","size_m":4000000,"planet":{}}`

func sceneStore(t *testing.T, files map[string]string) *Store {
	t.Helper()
	s := NewStore()
	s.NewHolder("pkg:a").Files(func(name string) ([]byte, error) {
		if b, ok := files[name]; ok {
			return []byte(b), nil
		}
		return nil, os.ErrNotExist
	})
	return s
}

func layOut(t *testing.T, s *Store, owner, props string) (sceneValue, string) {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal([]byte(props), &p); err != nil {
		t.Fatal(err)
	}
	v, name := s.Scene(owner, p)
	b, _ := json.Marshal(v)
	var out sceneValue
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out, name
}

func partOf(t *testing.T, v sceneValue, key string) scenePart {
	t.Helper()
	for _, p := range v.Parts {
		if p.Key == key {
			return p
		}
	}
	t.Fatalf("no part %q in %+v", key, v)
	return scenePart{}
}

func TestNodeSceneListPlacesAndServes(t *testing.T) {
	s := sceneStore(t, map[string]string{"m/ship.mud3de": testShip, "w.mud3de": testWorld})
	v, picture := layOut(t, s, "pkg:a", `{"camera":{"fov":90},"objects":[
		{"key":"s","model":"m/ship.mud3de","bearing":0,"distance":600,"heading":0,"label":"S","target":true},
		{"key":"w","model":"w.mud3de","bearing":20,"distance":20000000},
		{"key":"m","marker":true,"bearing":-10,"distance":5000},
		{"key":"gone","model":"../secret.mud3de","bearing":-20,"distance":900,"size":100},
		{"key":"behind","model":"m/ship.mud3de","bearing":180,"distance":600}]}`)
	ship := partOf(t, v, "s")
	// 300 m at 600 m with a 90 degree field is a quarter of the width; seen from astern
	if ship.Kind != "model" || math.Abs(ship.S-0.25) > 1e-4 || ship.X != 0 || math.Abs(math.Abs(ship.Az)-180) > 0.1 || !ship.Target || ship.Label != "S" {
		t.Errorf("ship %+v", ship)
	}
	if w := partOf(t, v, "w"); w.Kind != "body" || !(w.X < 0) {
		t.Errorf("a world on the port bow is a body, left of the middle: %+v", w)
	}
	if m := partOf(t, v, "m"); m.Kind != "marker" || !(m.X > 0) {
		t.Errorf("marker %+v", m)
	}
	if g := partOf(t, v, "gone"); g.Kind != "none" || g.Error == "" || g.Asset != "" {
		t.Errorf("a path outside the package: %+v", g)
	}
	if len(v.Parts) != 4 || v.Parts[0].Depth < v.Parts[len(v.Parts)-1].Depth {
		t.Errorf("behind is left out and far is first: %+v", v.Parts)
	}
	png, err := s.Request(picture + "&w=320")
	if err != nil || !strings.HasPrefix(string(png), "\x89PNG") {
		t.Fatalf("picture: %v", err)
	}
	for _, name := range []string{"a/" + ship.Asset + "/mesh?lod=1", "a/" + ship.Asset + "/tables?lod=1", "a/" + partOf(t, v, "w").Asset + "/body"} {
		b, err := s.Request(name)
		if err != nil || !json.Valid(b) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := s.Request("a/0123/mesh"); !errors.Is(err, ErrGone) {
		t.Errorf("unknown asset: %v", err)
	}
	// another package has no files of this one
	other, _ := layOut(t, s, "pkg:b", `{"model":"m/ship.mud3de"}`)
	if other.Parts[0].Kind != "none" || other.Error == "" {
		t.Errorf("another owner: %+v", other)
	}
}

func TestNodeSceneCamera(t *testing.T) {
	s := sceneStore(t, map[string]string{"s.mud3de": testShip})
	v, _ := layOut(t, s, "pkg:a", `{"camera":{"track":"far","mag":"auto"},"objects":[{"key":"far","model":"s.mud3de","bearing":120,"mark":10,"distance":300000}]}`)
	p := partOf(t, v, "far")
	if v.Mag != 1000 || p.Kind != "model" || p.X != 0 || p.Y != 0 || !p.Target {
		t.Errorf("tracked and magnified: mag %v %+v", v.Mag, p)
	}
	v, _ = layOut(t, s, "pkg:a", `{"camera":{"mode":"aft","own":{"bearing":0}},"objects":[{"key":"b","model":"s.mud3de","bearing":180,"distance":600}]}`)
	if p := partOf(t, v, "b"); p.X != 0 {
		t.Errorf("aft: %+v", p)
	}
	v, _ = layOut(t, s, "pkg:a", `{"camera":{"mag":"much"},"objects":[]}`)
	if v.Error == "" {
		t.Error("a bad camera is not reported")
	}
}
