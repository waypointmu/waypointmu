// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestArrangementRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.json")
	now := time.Now()
	in := `{"edges":{"right":{"depth":{"frac":0.3},"slots":[{"fr":1,"tabs":["a","b"],"shown":"b"}]}},"widgets":{"regions":["left"]}}`
	if err := SetArrangement(nil, path, "w", "", "gui", []byte(in), now); err != nil {
		t.Fatal(err)
	}
	out, err := ReadArrangement(nil, path, "", "gui")
	if err != nil || !strings.Contains(string(out), `"tabs":["a","b"]`) || !strings.Contains(string(out), `"regions"`) {
		t.Fatalf("%s %v", out, err)
	}
	if other, _ := ReadArrangement(nil, path, "", "tui"); strings.Contains(string(other), "tabs") {
		t.Fatalf("the other front's changed: %s", other)
	}
	for _, bad := range []string{`null`, `3`, `{"edges":{"middle":{}}}`} {
		if SetArrangement(nil, path, "w", "", "gui", []byte(bad), now) == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if err := SetArrangement(nil, path, "w", "", "gui", []byte(`{}`), now); err != nil {
		t.Fatal(err)
	}
	if out, _ := ReadArrangement(nil, path, "", "gui"); string(out) != "{}" {
		t.Fatalf("not emptied: %s", out)
	}
}

// The input bar's mode and floating box are profile fields: they round-trip through the arrangement
// on a front end that has them, a bad value is refused, the box is clamped on screen, and an
// arrangement saved before they existed loads unchanged.
func TestArrangementInputBarRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.json")
	now := time.Now()
	old := `{"edges":{"right":{"slots":[{"fr":1,"tabs":["a"],"shown":"a"}]}}}`
	if err := SetArrangement(nil, path, "w", "", "gui", []byte(old), now); err != nil {
		t.Fatal(err)
	}
	out, _ := ReadArrangement(nil, path, "", "gui")
	if strings.Contains(string(out), `"input`) {
		t.Fatalf("an old arrangement gained an input field: %s", out)
	}
	for _, v := range []string{"full", "between", "float"} {
		in := `{"input":"` + v + `","inputBox":{"x":0.2,"y":0.5,"w":0.5,"h":0.2}}`
		if err := SetArrangement(nil, path, "w", "", "gui", []byte(in), now); err != nil {
			t.Fatal(err)
		}
		out, _ := ReadArrangement(nil, path, "", "gui")
		if !strings.Contains(string(out), `"input":"`+v+`"`) || !strings.Contains(string(out), `"inputBox":{"x":0.2,"y":0.5,"w":0.5,"h":0.2}`) {
			t.Fatalf("%s lost: %s", v, out)
		}
	}
	// a box off screen is brought back inside
	if err := SetArrangement(nil, path, "w", "", "gui", []byte(`{"input":"float","inputBox":{"x":4,"y":-2,"w":0.5,"h":0.2}}`), now); err != nil {
		t.Fatal(err)
	}
	out, _ = ReadArrangement(nil, path, "", "gui")
	if !strings.Contains(string(out), `"inputBox":{"x":0.5,"y":0,"w":0.5,"h":0.2}`) {
		t.Fatalf("not clamped: %s", out)
	}
	for _, bad := range []string{`{"input":"sideways"}`, `{"input":"float","inputBox":{"x":0,"y":0,"w":0,"h":0.2}}`} {
		if SetArrangement(nil, path, "w", "", "gui", []byte(bad), now) == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if c := (&Profile{Input: "float", InputBox: &FracBox{1, 2, 3, 4}}).Clone(); c.Input != "float" || *c.InputBox != (FracBox{1, 2, 3, 4}) {
		t.Error("Clone dropped the input fields")
	}
}

// A front end without the input bar modes (the terminal, mobile): scripts get a clear not-available
// error, get omits the fields, and a layout saved by the GUI keeps them across that front's saves.
func TestInputBarModesNotAvailableOnOtherFronts(t *testing.T) {
	if !CapsOf("gui").InputBarModes || CapsOf("tui").InputBarModes || CapsOf("head:phone").InputBarModes {
		t.Fatal("only the gui has the input bar modes")
	}
	path := filepath.Join(t.TempDir(), "w.json")
	now := time.Now()
	if err := SetArrangement(nil, path, "w", "", "gui", []byte(`{"input":"float","inputBox":{"x":0.2,"y":0.5,"w":0.5,"h":0.2}}`), now); err != nil {
		t.Fatal(err)
	}
	// a saved layout carrying the fields loads on the other front too (the file is shared)
	doc := `{"version":` + strconv.Itoa(LayoutsVersion) + `,"profiles":{"auto":{"tui":{"input":"float","inputBox":{"x":0.1,"y":0.1,"w":0.5,"h":0.2}}}}}`
	if _, err := ValidateLayouts([]byte(doc)); err != nil {
		t.Fatalf("a layout with the fields must load anywhere: %v", err)
	}
	if err := SaveProfile(path, "w", DefaultProfile, "tui", &Profile{Input: "float", InputBox: &FracBox{0.1, 0.1, 0.5, 0.2}}, nil, now); err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{`{"input":"float"}`, `{"inputBox":{"x":0,"y":0,"w":0.5,"h":0.2}}`} {
		err := SetArrangement(nil, path, "w", "", "tui", []byte(in), now)
		if !errors.Is(err, ErrNotAvailable) {
			t.Errorf("%s on tui: %v, want not available", in, err)
		}
	}
	if err := SetArrangement(nil, path, "w", "", "tui", []byte(`{"edges":{"left":{"slots":[{"fr":1,"tabs":["x"]}]}}}`), now); err != nil {
		t.Fatal(err)
	}
	tui, _ := ReadArrangement(nil, path, "", "tui")
	if strings.Contains(string(tui), `"input`) {
		t.Fatalf("get shows the field on a front without it: %s", tui)
	}
	if kept := LoadProfile(path, DefaultProfile, "tui"); kept == nil || kept.Input != "float" || kept.InputBox == nil {
		t.Fatalf("the saved field was dropped by a front end without it: %+v", kept)
	}
}
