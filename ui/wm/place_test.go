// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func dockIn(key, owner string, k Kind, edge string, size float64, z int) PanelInput {
	return PanelInput{Key: key, Owner: owner, Kind: k, Proposal: Proposal{Edge: edge, Size: size}, Z: z}
}

func TestResolveSlotsCornersAndTabs(t *testing.T) {
	ps := []PanelInput{
		dockIn("client/devtools", "client", Engine, "right", 40, 1),
		dockIn("user/side", "user", Engine, "right", 30, 2),
		dockIn("user/log", "user", Engine, "bottom", 8, 3),
	}
	r := Resolve(Head{W: 160, H: 40, Front: "tui"}, nil, ps, ResolveOptions{})
	dt, side, log := r.Places["client/devtools"], r.Places["user/side"], r.Places["user/log"]
	if dt.Box != (Rect{120, 0, 40, 20}) || side.Box != (Rect{120, 20, 40, 20}) {
		t.Fatalf("two slots split the right edge, depth the larger proposal: %+v %+v", dt.Box, side.Box)
	}
	if log.Box != (Rect{0, 32, 120, 8}) {
		t.Fatalf("side docks run full height; bottom spans between: %+v", log.Box)
	}
	if r.Centre != (Rect{0, 0, 120, 32}) {
		t.Fatalf("centre: %+v", r.Centre)
	}
	// ends: top and bottom full width
	r = Resolve(Head{W: 160, H: 40, Front: "tui"}, &Profile{Corners: "ends"}, ps, ResolveOptions{})
	if b := r.Places["user/log"].Box; b != (Rect{0, 32, 160, 8}) {
		t.Fatalf("ends: %+v", b)
	}
	// the profile tabs them together; the saved shown tab wins
	prof := &Profile{}
	prof.DockTo("client/devtools", "left", Depth{Cells: 50})
	if !prof.TabWith("user/side", "client/devtools") || !prof.ShowTab("client/devtools") {
		t.Fatal("tab")
	}
	r = Resolve(Head{W: 160, H: 40, Front: "tui"}, prof, ps, ResolveOptions{})
	dt, side = r.Places["client/devtools"], r.Places["user/side"]
	if dt.Hidden || !side.Hidden || side.Reason != "tab" || dt.Edge != "left" || dt.Box.W != 50 || len(dt.Tabs) != 2 {
		t.Fatalf("tab group: %+v %+v", dt, side)
	}
	if !slices.Equal(r.Order, []string{"client/devtools", "user/log"}) {
		t.Fatalf("ring order: %v", r.Order)
	}
}

func TestResolveGameBudgetFloorAndPolicy(t *testing.T) {
	// two game docks on the left and right, each proposing 30%: together 60% > 40%
	ps := []PanelInput{
		dockIn("pkg:a/map", "pkg:a", Game, "right", 36, 1),
		dockIn("pkg:a/chat", "pkg:a", Game, "left", 36, 2),
		dockIn("user/notes", "user", Engine, "left", 10, 3),
	}
	r := Resolve(Head{W: 120, H: 40, Front: "tui"}, nil, ps, ResolveOptions{})
	// left has a user panel too, so it is not a game edge: only the right counts: fits
	if r.Places["pkg:a/map"].Box.W != 36 {
		t.Fatalf("right game dock: %+v", r.Places["pkg:a/map"].Box)
	}
	ps = ps[:2]
	r = Resolve(Head{W: 120, H: 40, Front: "tui"}, nil, ps, ResolveOptions{})
	m, c := r.Places["pkg:a/map"], r.Places["pkg:a/chat"]
	used := 0.0
	for _, p := range []*Place{m, c} {
		if !p.Hidden {
			used += p.Box.W
		}
	}
	if used > 48 {
		t.Fatalf("game budget 40%% of 120 = 48 columns, used %v (%+v %+v)", used, m, c)
	}
	if r.Centre.W < 40 {
		t.Fatalf("game floor: %+v", r.Centre)
	}
	// a game cannot take the cycle; a user panel can
	if m.Cycle || !DefaultCycle(Engine) {
		t.Fatal("game panels skip next/prev by default")
	}
	// policy ask: pending; deny: hidden; once accepted by the user, shown
	pol := func(p Policy) ResolveOptions {
		return ResolveOptions{Policy: func(string) Policy { return p }}
	}
	r = Resolve(Head{W: 120, H: 40, Front: "tui"}, nil, ps, pol(PolicyAsk))
	if p := r.Places["pkg:a/map"]; !p.Hidden || p.State != StatePending {
		t.Fatalf("ask: %+v", p)
	}
	r = Resolve(Head{W: 120, H: 40, Front: "tui"}, nil, ps, pol(PolicyDeny))
	if p := r.Places["pkg:a/map"]; !p.Hidden || p.Reason != "deny" {
		t.Fatalf("deny: %+v", p)
	}
	prof := &Profile{}
	prof.Prefs("pkg:a/map").Accepted = true
	r = Resolve(Head{W: 120, H: 40, Front: "tui"}, prof, ps, pol(PolicyAsk))
	if p := r.Places["pkg:a/map"]; p.Hidden {
		t.Fatalf("accepted: %+v", p)
	}
}

func TestResolveMaxDocksAndHardFloor(t *testing.T) {
	var ps []PanelInput
	for i, e := range []string{"left", "right", "top", "bottom", "right"} {
		ps = append(ps, dockIn("ext:x/"+string(rune('a'+i)), "ext:x", Extension, e, 5, i))
	}
	r := Resolve(Head{W: 200, H: 60, Front: "tui"}, nil, ps, ResolveOptions{})
	if p := r.Places["ext:x/e"]; p.Edge != "bottom" || len(p.Tabs) != 2 || !r.Places["ext:x/d"].Hidden {
		t.Fatalf("the fifth dock of one package joins its last slot: %+v", p)
	}
	// a user's huge docks still leave the world 20 x 3
	big := []PanelInput{dockIn("user/a", "user", Engine, "left", 90, 1), dockIn("user/b", "user", Engine, "right", 90, 2)}
	r = Resolve(Head{W: 120, H: 40, Front: "tui"}, nil, big, ResolveOptions{})
	if r.Centre.W < 20 {
		t.Fatalf("hard floor: %+v", r.Centre)
	}
}

func TestResolveSmallHeads(t *testing.T) {
	ps := []PanelInput{
		dockIn("user/a", "user", Engine, "right", 20, 1),
		dockIn("user/b", "user", Engine, "right", 20, 2),
		dockIn("user/c", "user", Engine, "top", 5, 3),
	}
	r := Resolve(Head{W: 90, H: 30, Front: "tui"}, nil, ps, ResolveOptions{})
	if r.Mode != ModeOneSide || len(r.Places["user/b"].Tabs) != 2 {
		t.Fatalf("72-99 columns: one slot per side: %s %+v", r.Mode, r.Places["user/b"])
	}
	r = Resolve(Head{W: 90, H: 18, Front: "tui"}, nil, ps, ResolveOptions{})
	if p := r.Places["user/c"]; p.Edge != "right" {
		t.Fatalf("< 20 rows: top joins the side slot: %+v", p)
	}
	r = Resolve(Head{W: 60, H: 30, Front: "tui"}, nil, ps, ResolveOptions{Focused: "user/a"})
	if r.Mode != ModeDrawer || !r.Places["user/a"].Drawer || r.Places["user/a"].Box != (Rect{0, 0, 60, 30}) {
		t.Fatalf("drawer: %+v", r.Places["user/a"])
	}
	if p := r.Places["user/b"]; !p.Hidden || p.Reason != "drawer" || !slices.Contains(r.Order, "user/b") {
		t.Fatalf("other drawers stay in the ring: %+v %v", p, r.Order)
	}
	if r.Centre != (Rect{0, 0, 60, 30}) {
		t.Fatal("drawers cover; they do not split")
	}
	r = Resolve(Head{W: 30, H: 30, Front: "tui"}, nil, ps, ResolveOptions{})
	if r.Mode != ModeWorldOnly || !r.Places["user/a"].Hidden {
		t.Fatalf("world only: %+v", r)
	}
}

func TestResolveFloatsAndGameFloatInTerminal(t *testing.T) {
	ps := []PanelInput{
		{Key: "pkg:g/radar", Owner: "pkg:g", Kind: Game, Proposal: Proposal{Surface: Float, Float: &Rect{2, 2, 20, 10}}, Z: 1},
		{Key: "user/pad", Owner: "user", Kind: Engine, Proposal: Proposal{Surface: Float}, Z: 2},
	}
	r := Resolve(Head{W: 120, H: 40, Front: "tui"}, nil, ps, ResolveOptions{})
	if p := r.Places["pkg:g/radar"]; p.Float || p.Edge != "left" {
		t.Fatalf("a game float becomes a dock in a terminal, on its nearest side: %+v", p)
	}
	if p := r.Places["user/pad"]; !p.Float || p.Box != (Rect{30, 10, 60, 20}) {
		t.Fatalf("the user's float stays, centred 50%%: %+v", p)
	}
	r = Resolve(Head{W: 120, H: 40, Front: "gui"}, nil, ps, ResolveOptions{})
	if p := r.Places["pkg:g/radar"]; !p.Float {
		t.Fatalf("the GUI floats it: %+v", p)
	}
}

func TestRingStepBadgesTowardAndAttention(t *testing.T) {
	ring := []RingPlace{
		{Key: WorldKey, Cycle: true, Box: Rect{0, 0, 80, 30}},
		{Key: "pkg:g/map", Cycle: false, Box: Rect{80, 0, 40, 15}},
		{Key: "client/devtools", Cycle: true, Box: Rect{80, 15, 40, 15}},
	}
	if Step(ring, WorldKey, 1) != "client/devtools" || Step(ring, "client/devtools", 1) != WorldKey {
		t.Fatal("next skips cycle=false")
	}
	if k, _ := ByBadge(ring, "2"); k != "pkg:g/map" {
		t.Fatal("numbers count every member")
	}
	if Badge(9) != "a" || Badge(0) != "1" {
		t.Fatal("badges")
	}
	if k, _ := Toward(ring, WorldKey, "right"); k != "pkg:g/map" {
		t.Fatalf("toward right: %s", k)
	}
	if k, _ := Toward(ring, "pkg:g/map", "down"); k != "client/devtools" {
		t.Fatalf("toward down: %s", k)
	}
	if k, _ := Toward(ring, "client/devtools", "left"); k != WorldKey {
		t.Fatalf("toward left: %s", k)
	}

	now := time.Unix(1000, 0)
	a := NewAttention(func() time.Time { return now })
	a.Raise("p/chat", "pkg:p", AttnActivity, "")
	a.Raise("p/chat", "pkg:p", AttnActivity, "")
	now = now.Add(time.Second)
	if !a.Raise("p/map", "pkg:p", AttnRequest, "Map wants to show") || a.Raise("p/map", "pkg:p", AttnRequest, "") {
		t.Fatal("one request per panel per 2 s")
	}
	if s, _ := a.Oldest(); s.Key != "p/map" {
		t.Fatalf("requests come before activity: %+v", s)
	}
	if s, _ := a.Get("p/chat"); s.Count != 2 {
		t.Fatalf("activity counts: %+v", s)
	}
	a.Raise("p/x", "pkg:p", AttnUrgent, "")
	now = now.Add(3 * time.Second)
	if a.Raise("p/y", "pkg:p", AttnUrgent, "") {
		t.Fatal("one urgent per package per 10 s")
	}
	a.Clear("p/map")
	if s, _ := a.Oldest(); s.Key != "p/x" {
		t.Fatalf("after clear: %+v", s)
	}
}

func TestProfilesFilePerFrontExportImport(t *testing.T) {
	dir := t.TempDir()
	path := LayoutPath(dir, "my game")
	if filepath.Base(path) != "my_game.json" {
		t.Fatal(path)
	}
	tuiP := &Profile{}
	tuiP.DockTo("client/devtools", "right", Depth{Frac: 0.45, Cells: 54})
	guiP := &Profile{}
	guiP.FloatAt("client/devtools", Rect{0.1, 0.1, 0.5, 0.5}, Rect{})
	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	if err := SaveProfile(path, "my game", DefaultProfile, "tui", tuiP, []string{"client/devtools"}, day); err != nil {
		t.Fatal(err)
	}
	if err := SaveProfile(path, "my game", DefaultProfile, "gui", guiP, nil, day); err != nil {
		t.Fatal(err)
	}
	got := LoadProfile(path, DefaultProfile, "tui")
	if e, _, _, _, ok := got.Where("client/devtools"); !ok || e != "right" || got.Panels["client/devtools"].LastSeen != "2026-12-03" {
		t.Fatalf("tui kept after the gui write: %+v", got)
	}
	if _, _, _, fl, _ := LoadProfile(path, DefaultProfile, "gui").Where("client/devtools"); !fl {
		t.Fatal("gui section")
	}
	// stale keys go after 90 days
	old := &Profile{}
	old.DockTo("pkg:gone/x", "left", Depth{})
	old.Prefs("pkg:gone/x").LastSeen = "2026-01-01"
	SaveProfile(path, "my game", "combat", "tui", old, nil, day)
	if _, _, _, _, ok := LoadProfile(path, "combat", "tui").Where("pkg:gone/x"); ok {
		t.Fatal("a key unseen for 90 days is dropped")
	}
	if n := ProfileNames(path); !slices.Equal(n, []string{"default", "combat"}) {
		t.Fatalf("names: %v", n)
	}
	b, err := ExportLayouts(path, "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := ValidateLayouts(b)
	if err != nil {
		t.Fatal(err)
	}
	other := LayoutPath(dir, "other")
	if err := ImportLayouts(other, "other", f); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, ok := LoadProfile(other, DefaultProfile, "tui").Where("client/devtools"); !ok {
		t.Fatal("import")
	}
	if _, err := ValidateLayouts([]byte(`{"version":1,"profiles":{"x":{"tui":{"edges":{"middle":{}}}}}}`)); err == nil {
		t.Fatal("an unknown edge must be refused")
	}
	if _, err := ValidateLayouts([]byte(`{"version":9,"profiles":{}}`)); err == nil {
		t.Fatal("version")
	}
	if DeleteProfile(path, "my game", DefaultProfile) == nil || DeleteProfile(path, "my game", "combat") != nil {
		t.Fatal("delete")
	}
	if _, err := os.Stat(path + ".lock"); err == nil {
		t.Fatal("the lock is released")
	}
}

func TestWMUserPlacePinsAndGameCannotMoveOrShow(t *testing.T) {
	w, _, _, evs := newWM(t)
	w.AttachHead(HeadInfo{ID: "tui", Front: "tui", W: 120, H: 40})
	w.OpenWindow(game, WindowSpec{ID: "map", Title: "Map", Surface: Dock, Dock: "right", Size: Size{W: "30c"}}, nil)
	if err := w.UserPlace("tui", "map", "dock", "left"); err != nil {
		t.Fatal(err)
	}
	// the game's later geometry only changes its proposal
	w.Op(game, "map", "dock", "bottom")
	a, _ := w.Arrange("tui")
	if p := box(a, "map"); p.Spec.Dock != "left" || p.Box.X != 0 {
		t.Fatalf("pinned: the user's place wins: %+v", p)
	}
	if err := w.UserPlace("tui", "map", "depth", 24.0); err != nil {
		t.Fatal(err)
	}
	a, _ = w.Arrange("tui")
	if box(a, "map").Box.W != 24 {
		t.Fatalf("depth: %+v", box(a, "map"))
	}
	if err := w.UserPlace("tui", "pkg:fs/map", "hide", nil); err != nil {
		t.Fatal(err)
	}
	a, _ = w.Arrange("tui")
	if p := box(a, "map"); !p.Hidden || p.Reason != "user" {
		t.Fatalf("hidden by the user: %+v", p)
	}
	if err := w.Op(game, "map", "show", nil); err != ErrUserHidden {
		t.Fatalf("a game cannot show what the user hid: %v", err)
	}
	if err := w.RequestShow(game, "map"); err != nil {
		t.Fatal(err)
	}
	if s, ok := w.Attention().Oldest(); !ok || s.Level != AttnRequest || s.Text != "Map wants to show" {
		t.Fatalf("requestShow raises attention: %+v", s)
	}
	ps := w.Panels("engine", "tui")
	var mp PanelInfo
	for _, p := range ps {
		if p.ID == "map" {
			mp = p
		}
	}
	if !mp.HiddenByUser || !mp.Pinned || mp.State != StateHidden || mp.Attention != AttnRequest || mp.Cycle {
		t.Fatalf("panel info: %+v", mp)
	}
	w.UserPlace("tui", "map", "show", nil)
	w.UserPlace("tui", "map", "reset", nil)
	a, _ = w.Arrange("tui")
	if p := box(a, "map"); p.Hidden || p.Spec.Dock != "bottom" {
		t.Fatalf("reset: back to the (latest) proposal: %+v", p)
	}
	var sawUser bool
	for _, e := range *evs {
		if e.Kind == "panel" && e.ByUser && e.Detail == "hide" {
			sawUser = true
		}
	}
	if !sawUser {
		t.Fatal("panel.hide with byUser")
	}
}

// A side edge takes room only for the slots that hold a panel, and the input bar spans the full width
// unless a panel is in the bottom slot of a side edge.
func TestEmptySlotsCollapseAndInputSpan(t *testing.T) {
	head := Head{W: 160, H: 40, Front: "tui"}
	// one panel on the right: its slot is the whole edge, the left and top take nothing
	r := Resolve(head, nil, []PanelInput{dockIn("user/chat", "user", Engine, "right", 40, 1)}, ResolveOptions{})
	if b := r.Places["user/chat"].Box; b != (Rect{120, 0, 40, 40}) {
		t.Fatalf("a lone right slot is the edge: %+v", b)
	}
	if r.Centre != (Rect{0, 0, 120, 40}) || r.Depths["left"] != 0 || r.Depths["top"] != 0 {
		t.Fatalf("empty edges take no room: %+v %v", r.Centre, r.Depths)
	}
	if !r.InputFull(nil) {
		t.Fatal("one right slot is its top: the input bar spans the full width")
	}
	// a second panel in the right edge is the bottom slot: the bar narrows
	two := Resolve(head, nil, []PanelInput{dockIn("user/chat", "user", Engine, "right", 40, 1), dockIn("user/map", "user", Engine, "right", 40, 2)}, ResolveOptions{})
	if two.InputFull(nil) {
		t.Fatal("a panel in the bottom side slot narrows the bar")
	}
	if !two.InputFull(&Profile{Input: InputFull}) || (&Resolved{}).InputFull(&Profile{Input: InputBetween}) {
		t.Fatal("the profile's choice wins over auto")
	}
	// a panel in the bottom edge is not a side slot
	bottom := Resolve(head, nil, []PanelInput{dockIn("user/log", "user", Engine, "bottom", 8, 1)}, ResolveOptions{})
	if !bottom.InputFull(nil) {
		t.Fatal("the bottom edge is not a side slot")
	}
}
