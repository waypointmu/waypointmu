// SPDX-License-Identifier: GPL-3.0-or-later

package window

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/gplus"
)

type quiet struct{}

func (quiet) Subscribe(string, []string)                     {}
func (quiet) Unsubscribe(string, []string)                   {}
func (quiet) Command(string, string, string, map[string]any) {}
func (quiet) Sound(string, gplus.SoundRef)                   {}
func (quiet) Call(_, _, _ string, _ ...any) (any, error)     { return nil, gplus.ErrNoFunction }
func (quiet) Report(string, string, []gplus.Report)          {}
func (quiet) Changed(string)                                 {}

// An unchanged drawing is not composed again, a changed one is, and Forget sends all again.
func TestBuildKeepsPictures(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"gmcp.xml": `<gmcp format="1"><subscribe pkg="Char.Status"/><routes><route kind="room" view="v"/></routes>
		  <views><view name="v"><layout file="v.xml" requires=""/></view></views></gmcp>`,
		"v.xml": `<layout format="1" id="v" version="1"><art src="a.mudart"/><screen id="v">
		  <svg-part ref="band" fill="{@Char.Status:colour}"/><textport/></screen></layout>`,
		"a.mudart": `{"format":1,"viewBox":[0,0,10,10],"layers":[{"id":"band","box":[0,0,10,10],"svg":"<rect width='10' height='10' fill='{{fill}}'/>","slots":{"fill":{"default":"#000"}}}]}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e := gplus.New(gplus.Options{Caps: gplus.Caps{Client: "Test", Surface: gplus.Desktop, Classes: []string{"graphical"},
		Features: gplus.BaseFeatures}, Host: quiet{}})
	w := e.Open("s1", "w", "mud.example.org:4000")
	if err := w.AddPackage(gplus.PackageSpec{ID: "dev/example/a", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	w.SetPlaces([]gnext.Place{{Kind: "room", ID: "1"}})
	w.SetData("Char.Status", map[string]any{"colour": "#111111"})
	var s State
	first := s.Build(w, "s1", false)
	if len(first.Art) != 1 {
		t.Fatalf("%d pictures: %+v", len(first.Art), first.Model)
	}
	var kept *Frame
	for _, p := range s.made {
		kept = p.frame
	}
	again := s.Build(w, "s1", false)
	if len(again.Art) != 0 || len(again.Frames) != 1 || len(s.made) != 1 {
		t.Fatal(len(again.Art), again.Frames)
	}
	for _, p := range s.made {
		if p.frame != kept {
			t.Fatal("composed again")
		}
	}
	w.SetData("Char.Status", map[string]any{"colour": "#222222"})
	if changed := s.Build(w, "s1", false); len(changed.Art) != 1 || len(s.made) != 1 {
		t.Fatal("changed", len(changed.Art), len(s.made))
	}
	s.Forget()
	if all := s.Build(w, "s1", false); len(all.Art) != 1 {
		t.Fatal("after Forget", len(all.Art))
	}
}
