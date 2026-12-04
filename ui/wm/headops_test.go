// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"path/filepath"
	"testing"
	"time"
)

// twoHeads is a world with a map and a chat panel shown on two displays at once: a large GUI
// ("7") and an 80x24 terminal ("8").
func twoHeads(t *testing.T) *WM {
	t.Helper()
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "7", Front: "gui", W: 200, H: 60})
	w.AttachHead(HeadInfo{ID: "8", Front: "tui", W: 80, H: 24})
	if _, err := w.OpenWindow(game, WindowSpec{ID: "map", Title: "Map", Surface: Dock, Dock: "right", Size: Size{W: "30c"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.OpenWindow(game, WindowSpec{ID: "chat", Title: "Chat", Surface: Dock, Dock: "bottom", Size: Size{H: "6c"}}, nil); err != nil {
		t.Fatal(err)
	}
	return w
}

// Test (4): each display keeps its own layout, and it persists per display per world under the
// display's identity (head:<device>), so the same device gets it back on its next attach.
func TestHeadLayoutsDifferAndPersistPerDisplay(t *testing.T) {
	w := twoHeads(t)
	if err := w.HeadOp("7", OpPlace, "map", "dock", "left"); err != nil {
		t.Fatal(err)
	}
	if err := w.HeadOp("8", OpPlace, "chat", "hide", ""); err != nil {
		t.Fatal(err)
	}
	a7, _ := w.Arrange("7")
	a8, _ := w.Arrange("8")
	if p := box(a7, "map"); p.Spec.Dock != "left" || p.Box.X != 0 {
		t.Fatalf("GUI: map moved left: %+v", p)
	}
	if p := box(a8, "map"); p.Spec.Dock != "right" {
		t.Fatalf("terminal: map stays where the game put it: %+v", p)
	}
	if p := box(a8, "chat"); !p.Hidden {
		t.Fatalf("terminal: chat hidden by its user: %+v", p)
	}
	if p := box(a7, "chat"); p.Hidden {
		t.Fatalf("GUI: chat still shown: %+v", p)
	}
	views := map[string]PanelView{}
	for _, v := range w.PanelViews("8") {
		views[v.Window] = v
	}
	if views["chat"].State != string(StateHidden) || !views["chat"].HiddenByUser || views["map"].Number != 2 {
		t.Fatalf("terminal's panel list: %+v", views)
	}

	// persisted per display: the GUI is device "dev-gui", the terminal "dev-tui"
	path := filepath.Join(t.TempDir(), LayoutsDir, "world.json")
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	if err := SaveProfile(path, "world", DefaultProfile, HeadFront("dev-gui"), w.Profile("7"), nil, now); err != nil {
		t.Fatal(err)
	}
	if err := SaveProfile(path, "world", DefaultProfile, HeadFront("dev-tui"), w.Profile("8"), nil, now); err != nil {
		t.Fatal(err)
	}
	// a new run: the GUI attaches again on another connection id and finds its layout
	w2 := twoHeads(t)
	w2.AttachHead(HeadInfo{ID: "12", Front: "gui", W: 200, H: 60})
	w2.SetProfile("12", LoadProfile(path, DefaultProfile, HeadFront("dev-gui")))
	a, _ := w2.Arrange("12")
	if p := box(a, "map"); p.Spec.Dock != "left" {
		t.Fatalf("the GUI's layout came back: %+v", p)
	}
	if p := box(a, "chat"); p.Hidden {
		t.Fatalf("the terminal's hide is not the GUI's: %+v", p)
	}
	// the file holds both displays and still validates for export and import
	b, err := ExportLayouts(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateLayouts(b); err != nil {
		t.Fatalf("a layouts file with displays does not validate: %v", err)
	}
	if ValidFront("head:../x") || ValidFront("other") || !ValidFront(HeadFront("a b")) {
		t.Fatal("ValidFront")
	}
}

// Test (5): focus and the ^X keys act on the display's own ring: one head's next or goto moves
// only its focus, attention clears for the head that looked, and the badges are per head.
func TestHeadFocusAndWindowKeysPerDisplay(t *testing.T) {
	w := twoHeads(t)
	// game panels are skipped by next and prev unless the user says otherwise (19 §2.2): the GUI's
	// user turns cycling on for the map, on that display only
	if err := w.HeadOp("7", OpPlace, "map", "cycle", "on"); err != nil {
		t.Fatal(err)
	}
	op, arg, ok := WindowKey("^Xn")
	if !ok || op != "next" {
		t.Fatalf("^Xn: %s %s %v", op, arg, ok)
	}
	if err := w.HeadOp("7", OpNav, "", op, arg); err != nil {
		t.Fatal(err)
	}
	if f := w.HeadFocus("7"); f == WorldKey {
		t.Fatal("^Xn on the GUI did not move its focus")
	}
	if f := w.HeadFocus("8"); f != WorldKey {
		t.Fatalf("the terminal's focus moved too: %s", f)
	}
	// ^X 3 on the terminal: its third place
	op, arg, _ = WindowKey("^X3")
	if err := w.HeadOp("8", OpNav, "", op, arg); err != nil {
		t.Fatal(err)
	}
	ring := w.HeadRing("8")
	if len(ring) != 3 || w.HeadFocus("8") != ring[2].Key {
		t.Fatalf("terminal ^X3: focus %s ring %+v", w.HeadFocus("8"), ring)
	}
	// ^X x: back to the world, on that head only
	op, _, _ = WindowKey("^Xx")
	w.HeadOp("8", OpNav, "", op, "")
	if w.HeadFocus("8") != WorldKey || w.HeadFocus("7") == WorldKey {
		t.Fatalf("^Xx: 8=%s 7=%s", w.HeadFocus("8"), w.HeadFocus("7"))
	}
	// a click focus from the GUI, and an unknown window
	if err := w.HeadOp("7", OpFocus, "chat", "", ""); err != nil || w.HeadFocus("7") != "chat" {
		t.Fatalf("focus chat: %v %s", err, w.HeadFocus("7"))
	}
	if err := w.HeadOp("7", OpFocus, "nope", "", ""); err == nil {
		t.Fatal("focus on a missing window")
	}
	if err := w.HeadOp("99", OpFocus, "chat", "", ""); err != ErrNoHead {
		t.Fatalf("unknown head: %v", err)
	}
	// attention shows in every head's list; ^X a goes there
	w.attn.Raise(PanelKeyFor(game, "map"), string(game), AttnRequest, "Map wants to show")
	var seen bool
	for _, v := range w.PanelViews("8") {
		seen = seen || v.Window == "map" && v.Attention == AttnRequest && v.AttentionText != ""
	}
	if !seen {
		t.Fatalf("attention missing from the terminal's list: %+v", w.PanelViews("8"))
	}
	op, _, _ = WindowKey("^Xa")
	if err := w.HeadOp("8", OpNav, "", op, ""); err != nil || w.HeadFocus("8") != "map" {
		t.Fatalf("^Xa: %v %s", err, w.HeadFocus("8"))
	}
	if _, _, ok := WindowKey("^Xk"); ok {
		t.Fatal("^Xk is not a window key")
	}
	if _, _, ok := WindowKey("a"); ok {
		t.Fatal("a plain key is not a window key")
	}
}
