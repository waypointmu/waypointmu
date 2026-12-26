// SPDX-License-Identifier: GPL-3.0-or-later

package widgetset

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type gameHost struct {
	fakeHost
	info map[string]GameInfo
}

func (h *gameHost) Game(w string) GameInfo { return h.info[w] }

func cond(kind string, vals ...string) *Node { return &Node{Kind: kind, Values: vals} }
func not(n *Node) *Node                      { c := *n; c.Not = !c.Not; return &c }
func all(items ...*Node) *Node               { return group("all", items) }
func either(items ...*Node) *Node            { return group("any", items) }
func group(op string, items []*Node) *Node {
	g := &Node{Op: op}
	for _, i := range items {
		g.Items = append(g.Items, *i)
	}
	return g
}

func rulesSet(t *testing.T, d Def) (*Set, *gameHost) {
	t.Helper()
	dir := t.TempDir()
	h := &gameHost{fakeHost: fakeHost{loaded: map[string]bool{}, worlds: []string{"A", "B"}}, info: map[string]GameInfo{}}
	s := New(dir, FrontGUI, h)
	if d.ID == "" {
		d.ID = "w"
	}
	if d.Package == "" && d.Script == "" {
		d.Script = filepath.Join(dir, "js", "w.js") // a script of the player's: no package is needed
		_ = os.MkdirAll(filepath.Dir(d.Script), 0o755)
		_ = os.WriteFile(d.Script, []byte("export function start(){}\n"), 0o644)
	}
	if err := s.Define(d, ""); err != nil {
		t.Fatal(err)
	}
	return s, h
}

func stOf(t *testing.T, s *Set, world, id string) Status {
	t.Helper()
	l, err := s.List(world)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range l {
		if st.ID == id {
			return st
		}
	}
	t.Fatalf("no widget %s", id)
	return Status{}
}

func redefine(t *testing.T, s *Set, when, never *Node) {
	t.Helper()
	d, _ := s.Get("w")
	d.When, d.Never = when, never
	if err := s.Define(d, "w"); err != nil {
		t.Fatal(err)
	}
}

func TestTreeNestingAndOr(t *testing.T) {
	// (family is Diku-style AND the game sends Room.Info) OR (world is typhon)
	s, h := rulesSet(t, Def{When: either(all(cond(RuleGame, "diku"), cond(RuleOOB, "Room.Info")), cond(RuleWorld, "typhon"))})
	h.info["A"] = GameInfo{Type: "circlemud", Family: "diku", Known: true}
	h.info["B"] = GameInfo{Type: "pennmush", Family: "mush", Known: true, WorldID: "typhon"}
	h.info["C"] = GameInfo{Type: "rom", Family: "diku", Known: true}
	if stOf(t, s, "A", "w").Suggested {
		t.Fatal("diku without Room.Info")
	}
	s.Saw("A", "Room.Info")
	if st := stOf(t, s, "A", "w"); !st.Suggested || !strings.Contains(st.Why, "Diku-style") || !strings.Contains(st.Why, "Room.Info") {
		t.Fatalf("%+v", st)
	}
	if !stOf(t, s, "B", "w").Suggested {
		t.Fatal("the exact world is the other option")
	}
	s.Saw("C", "Char.Vitals")
	if stOf(t, s, "C", "w").Suggested {
		t.Fatal("neither option holds")
	}
}

func TestAnyOfValuesAndNot(t *testing.T) {
	s, h := rulesSet(t, Def{When: cond(RuleGame, "diku", "lp", "moo")})
	h.info["A"] = GameInfo{Type: "lpmud", Family: "lp", Known: true}
	h.info["B"] = GameInfo{Type: "cobramush", Family: "mush", Known: true}
	if !stOf(t, s, "A", "w").Suggested || stOf(t, s, "B", "w").Suggested {
		t.Fatal("any of the values")
	}
	redefine(t, s, not(cond(RuleGame, "mush")), nil)
	if !stOf(t, s, "A", "w").Suggested || stOf(t, s, "B", "w").Suggested {
		t.Fatal("NOT mush")
	}
	h.info["U"] = GameInfo{} // type not settled: NOT mush cannot be judged
	if stOf(t, s, "U", "w").Suggested {
		t.Fatal("an unknown game is not 'not a mush'")
	}
	redefine(t, s, all(cond(RuleGame, "tiny.mush"), not(cond(RuleOOB, "Room.Info"))), nil)
	h.info["A"] = GameInfo{TFType: "tiny.mush"}
	if !stOf(t, s, "A", "w").Suggested {
		t.Fatal("a TinyFugue type needs no game type; the game has not sent Room.Info")
	}
	s.Saw("A", "Room.Info")
	if stOf(t, s, "A", "w").Suggested {
		t.Fatal("it sent Room.Info now")
	}
}

func TestNeverWinsExceptAnExactWorld(t *testing.T) {
	s, h := rulesSet(t, Def{When: cond(RuleOOB, "Room.Info"), Never: cond(RuleGame, "mush")})
	h.info["A"] = GameInfo{Type: "cobramush", Family: "mush", Known: true, WorldID: "typhon"}
	s.Saw("A", "Room.Info")
	if st := stOf(t, s, "A", "w"); st.Suggested || !strings.Contains(st.Held, "MUSH-type") {
		t.Fatalf("never wins: %+v", st)
	}
	redefine(t, s, either(cond(RuleOOB, "Room.Info"), cond(RuleWorld, "typhon")), cond(RuleGame, "mush"))
	if !stOf(t, s, "A", "w").Suggested {
		t.Fatal("an exact world the player named beats never")
	}
	redefine(t, s, either(cond(RuleOOB, "Room.Info"), not(cond(RuleWorld, "other"))), cond(RuleGame, "mush"))
	if stOf(t, s, "A", "w").Suggested {
		t.Fatal("NOT another world is no exact-world win")
	}
	h.info["A"] = GameInfo{Known: false, WorldID: "x"}
	redefine(t, s, cond(RuleOOB, "Room.Info"), cond(RuleGame, "mush"))
	if st := stOf(t, s, "A", "w"); st.Suggested || !strings.Contains(st.Held, "waiting") {
		t.Fatalf("waits until the type is known: %+v", st)
	}
}

func TestOOBNeedsNoGameKnowledge(t *testing.T) {
	s, _ := rulesSet(t, Def{When: cond(RuleOOB, "Room.Info")})
	if stOf(t, s, "A", "w").Suggested {
		t.Fatal("nothing seen")
	}
	if got := ownDefs(s.Saw("A", "Room.Info.More")); len(got) != 1 {
		t.Fatalf("a prefix matches: %v", got)
	}
}

func TestTextAndShortCircuit(t *testing.T) {
	// text only counts where the rest of its branch can be true
	s, h := rulesSet(t, Def{When: either(all(cond(RuleGame, "diku"), cond(RuleText, "you are hungry")), &Node{Kind: RuleText, Values: []string{`^HP: \d+`}, Regex: true})})
	h.info["A"] = GameInfo{Type: "pennmush", Family: "mush", Known: true}
	s.Text("A", "Boy, you are hungry now")
	if len(s.textHit["A"]) != 0 || stOf(t, s, "A", "w").Suggested {
		t.Fatalf("the text under a diku branch was run in a mush game: %v", s.textHit)
	}
	if got := s.Text("A", "HP: 12"); len(ownDefs(got)) != 1 {
		t.Fatalf("the other branch: %v", got)
	}
	h.info["B"] = GameInfo{Type: "rom", Family: "diku", Known: true}
	if got := s.Text("B", "you are HUNGRY"); len(ownDefs(got)) != 1 {
		t.Fatal(got)
	}
	if st := stOf(t, s, "B", "w"); !strings.Contains(st.Why, "Diku-style") || !strings.Contains(st.Why, "matched") {
		t.Fatalf("%+v", st)
	}
	if got := s.Text("B", "you are hungry"); len(got) != 0 {
		t.Fatal("suggested twice")
	}
}

func TestTextRateCapAndPrefilter(t *testing.T) {
	s, _ := rulesSet(t, Def{When: &Node{Kind: RuleText, Values: []string{`needle(\d+)`}, Regex: true}})
	now := time.Unix(1000, 0)
	s.now = func() time.Time { return now }
	for i := 0; i < maxTextPerSec; i++ {
		s.Text("A", "plain line")
	}
	if got := s.Text("A", "needle42"); len(got) != 0 {
		t.Fatal("past the per-second cap the line is not looked at")
	}
	now = now.Add(1100 * time.Millisecond)
	if got := s.Text("A", "needle42"); len(ownDefs(got)) != 1 {
		t.Fatal("the next second looks again")
	}
	if r := s.textRules(now); len(r) == 0 || r[0].sub != "needle" {
		t.Fatalf("the literal prefix is the prefilter: %+v", r)
	}
}

func TestTreeValidationAndCaps(t *testing.T) {
	deep := cond(RuleOOB, "x")
	for i := 0; i < MaxDepth; i++ {
		deep = all(deep)
	}
	wide := &Node{Op: "any"}
	for i := 0; i <= MaxNodes; i++ {
		wide.Items = append(wide.Items, *cond(RuleOOB, "m"+strings.Repeat("x", i%5)))
	}
	manyVals := cond(RuleOOB)
	for i := 0; i < MaxValues+1; i++ {
		manyVals.Values = append(manyVals.Values, "v"+strings.Repeat("x", i))
	}
	bad := map[string]*Node{
		"too deep":       deep,
		"too many parts": wide,
		"too many vals":  manyVals,
		"text under not": all(cond(RuleGame, "mush"), not(all(cond(RuleText, "x")))),
		"negated text":   not(cond(RuleText, "x")),
		"bad regex":      {Kind: RuleText, Values: []string{"("}, Regex: true},
		"complicated":    {Kind: RuleText, Values: []string{"(a{30}){30}"}, Regex: true},
		"long text":      cond(RuleText, strings.Repeat("a", MaxPattern+1)),
		"bad kind":       cond("nope", "x"),
		"oob space":      cond(RuleOOB, "a b"),
		"bad type":       cond(RuleGame, "Not Valid!"),
		"bad op":         {Op: "xor", Items: []Node{*cond(RuleOOB, "x")}},
		"empty cond":     cond(RuleOOB, " "),
	}
	for name, n := range bad {
		if _, err := CleanTree(n); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	got, err := CleanTree(&Node{Op: "any", Items: []Node{*cond(RuleGame, " TINY.MUSH "), {Op: "all"}}})
	if err != nil || len(got.Items) != 1 || got.Items[0].Values[0] != "tiny.mush" {
		t.Fatal(got, err)
	}
	if n, err := CleanTree(&Node{Op: "all"}); n != nil || err != nil {
		t.Fatal("an empty tree is no tree", n, err)
	}
}

// Old shapes are read as trees: flat rules and Suggest are OR-ed, Families and NotIn are a
// never-condition. The flat Suggest mirror is still written for old clients.
func TestOldShapesConvert(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"hp", "fl"} {
		_ = os.MkdirAll(filepath.Join(dir, "js"), 0o755)
		_ = os.WriteFile(filepath.Join(dir, "js", n+".js"), []byte("x"), 0o644)
	}
	js := filepath.ToSlash(filepath.Join(dir, "js"))
	old := `{"schema":1,"widgets":[
	 {"id":"hp","script":"` + js + `/hp.js","suggest":["Char.Vitals"],"families":["diku"]},
	 {"id":"fl","script":"` + js + `/fl.js","rules":[{"kind":"game","value":"cobramush"},{"kind":"text","value":"hi","regex":false},{"kind":"world","value":"w-1","label":"Dune"}],"notIn":["tiny.mud"]}],
	 "on":{"*":["objects"]}}`
	if err := os.WriteFile(filepath.Join(dir, "widgets.json"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &gameHost{fakeHost: fakeHost{loaded: map[string]bool{}}, info: map[string]GameInfo{}}
	s := New(dir, FrontGUI, h)
	d, ok := s.Get("hp")
	if !ok || d.When == nil || !d.When.IsCond() || d.When.Values[0] != "Char.Vitals" || d.Never == nil || slices.Contains(d.Never.Values, "diku") || !slices.Contains(d.Never.Values, "mush") {
		t.Fatalf("%+v %+v", d.When, d.Never)
	}
	f, _ := s.Get("fl")
	if f.When.Op != "any" || len(f.When.Items) != 3 || f.When.Items[2].Labels[0] != "Dune" || f.Never.Values[0] != "tiny.mud" {
		t.Fatalf("%+v %+v", f.When, f.Never)
	}
	if _, ok := s.Get("objects"); ok {
		t.Fatal("the Object Editor is no widget")
	}
	// saving writes the new shape and the flat mirror
	f.When = either(cond(RuleOOB, "Room.Info"), cond(RuleGame, "mush"))
	if err := s.Define(f, "fl"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(s.Path())
	if !strings.Contains(string(b), `"suggest": [`) || !strings.Contains(string(b), `"when"`) || strings.Contains(string(b), `"notIn"`) || strings.Contains(string(b), `"rules"`) {
		t.Fatalf("%s", b)
	}
}

// The first-party descriptors: a MUSH that sends the data is still not shown the Map or Vitals; a
// Diku game is, with no GMCP at all; Chat waits for channels.
func TestFirstPartyDescriptorDefaults(t *testing.T) {
	e := newWidgetEnv(t, []string{"A", "M", "D", "X"}, map[string]GameInfo{
		"M": {Type: "cobramush", Family: "mush", Known: true},
		"D": {Type: "circlemud", Family: "diku", Known: true},
		"X": {},
	})
	e.installFirstParty()
	s := e.Set
	s.Saw("M", "Room.Info")
	s.Saw("M", "Char.Vitals")
	s.Saw("M", "Comm.Channel")
	for _, id := range []string{"map", "vitals"} {
		if st := stOf(t, s, "M", id); st.Auto || st.Held == "" {
			t.Fatalf("a MUSH sending data is held back: %+v", st)
		}
		if st := stOf(t, s, "D", id); !st.Auto || !strings.Contains(st.Why, "Diku-style") {
			t.Fatalf("a Diku game is shown %s without any GMCP: %+v", id, st)
		}
	}
	if !stOf(t, s, "M", "chat").Auto || stOf(t, s, "D", "chat").Auto {
		t.Fatal("chat follows Comm.Channel only")
	}
	s.Saw("X", "Room.Info")
	if st := stOf(t, s, "X", "map"); st.Auto || !strings.Contains(st.Held, "waiting") {
		t.Fatalf("until the game type is known: %+v", st)
	}
}

// Each front end has its own file; the old shared one is the starting content, never changed.
func TestFrontEndFilesAndMigration(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "widgets.json")
	_ = os.MkdirAll(filepath.Join(dir, "js"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "js", "hp.js"), []byte("export function start(){}\n"), 0o644)
	old := `{"schema":1,"widgets":[{"id":"hp","name":"Health","script":` + jsonString(filepath.Join(dir, "js", "hp.js")) + `}]}`
	if err := os.WriteFile(legacy, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &gameHost{fakeHost: fakeHost{loaded: map[string]bool{}, worlds: nil}, info: map[string]GameInfo{}}
	gui, tui := New(dir, FrontGUI, h), New(dir, FrontTUI, h)
	if _, ok := gui.Get("hp"); !ok {
		t.Fatal("the old file is the starting content")
	}
	if _, err := os.Stat(gui.Path()); err == nil {
		t.Fatal("reading wrote the new file")
	}
	d, _ := gui.Get("hp")
	d.Name = "GUI health"
	if err := gui.Define(d, "hp"); err != nil {
		t.Fatal(err)
	}
	if filepath.Base(gui.Path()) != "widgets.gui.json" || filepath.Base(tui.Path()) != "widgets.tui.json" {
		t.Fatal(gui.Path(), tui.Path())
	}
	if b, _ := os.ReadFile(legacy); string(b) != old {
		t.Fatalf("the old file was changed: %s", b)
	}
	if d, _ := tui.Get("hp"); d.Name != "Health" {
		t.Fatalf("the tui sees the gui's change: %+v", d)
	}
	if d, _ := gui.Get("hp"); d.Name != "GUI health" {
		t.Fatalf("%+v", d)
	}
	if _, err := os.Stat(tui.Path()); err == nil {
		t.Fatal("the tui wrote without saving")
	}
	if New(dir, "bogus", h).Front() != FrontGUI {
		t.Fatal("front end")
	}
}

// Nothing is known of a package that is not installed: no widget, no suggestion. Once it is installed
// its descriptor is the widget; editing it is an override that Apply defaults removes; removing the
// package takes the widget away and installing it again brings the override and the switches back.
func TestDescriptorWidgetsOverrideAndReset(t *testing.T) {
	e := newWidgetEnv(t, []string{"A", "B"}, map[string]GameInfo{"A": {Type: "circlemud", Family: "diku", Known: true}, "B": {Type: "circlemud", Family: "diku", Known: true}})
	s := e.Set
	if l, err := s.List("A"); err != nil || len(l) != 0 {
		t.Fatalf("nothing installed, nothing listed: %v %v", l, err)
	}
	s.Saw("A", "Room.Info")
	if l, _ := s.List("A"); len(l) != 0 {
		t.Fatalf("a suggestion for what is not installed: %v", l)
	}
	if _, err := s.On("A", "map", false); err == nil {
		t.Fatal("no such widget")
	}
	e.installFirstParty()
	chat := stOf(t, s, "A", "chat")
	if !chat.BuiltIn || chat.Missing != "" || chat.Package != "c/waypointmu/waypoint-chat" || chat.Region != "bottom" {
		t.Fatalf("%+v", chat)
	}
	m := stOf(t, s, "B", "map")
	if !m.Enabled || !m.Auto || !strings.Contains(m.Why, "Diku-style") {
		t.Fatalf("a diku game shows the map by itself: %+v", m)
	}
	if _, ok := s.Get("objects"); ok {
		t.Fatal("objects")
	}
	// edit every field
	d, _ := s.Get("map")
	d.Name, d.Icon, d.Region = "My map", "M", "left"
	d.When = cond(RuleText, "exits:")
	d.Never = nil
	if err := s.Define(d, "map"); err != nil {
		t.Fatal(err)
	}
	got := stOf(t, s, "A", "map")
	if !got.BuiltIn || !got.Overridden || got.Name != "My map" || got.Region != "left" || got.When == nil || !got.When.IsCond() {
		t.Fatalf("%+v", got)
	}
	for _, f := range []string{"name", "icon", "region", "when", "never"} {
		if !slices.Contains(got.Mine, f) {
			t.Errorf("%s not marked as the player's: %v", f, got.Mine)
		}
	}
	if got.Defaults == nil || got.Defaults.Name != "Map" || got.Defaults.Source != "manifest" {
		t.Fatalf("%+v", got.Defaults)
	}
	if v := stOf(t, s, "A", "vitals"); v.Name != "Vitals" || v.Overridden {
		t.Fatalf("%+v", v)
	}
	// the package goes: the widget does, even with an override saved
	var rerr error
	e.m.UninstallEverywhere("c/waypointmu/waypoint-mapper", false, func(_ string, er error) { rerr = er })
	if rerr != nil {
		t.Fatal(rerr)
	}
	if l, _ := s.List("A"); slices.ContainsFunc(l, func(x Status) bool { return x.ID == "map" }) {
		t.Fatal("a removed package's widget is still listed")
	}
	e.install("c/waypointmu/waypoint-mapper", descMap)
	if got = stOf(t, s, "A", "map"); got.Name != "My map" || !got.Overridden {
		t.Fatalf("the override comes back with the package: %+v", got)
	}
	if err := s.ApplyDefaults("map"); err != nil {
		t.Fatal(err)
	}
	got = stOf(t, s, "A", "map")
	if got.Overridden || got.Name != "Map" || !got.BuiltIn || len(got.Mine) != 0 {
		t.Fatalf("%+v", got)
	}
	b, _ := os.ReadFile(s.Path())
	if strings.Contains(string(b), `"id": "map"`) {
		t.Fatalf("the override is gone from the file: %s", b)
	}
	// saving a package's widget unchanged is no override either
	d, _ = s.Get("chat")
	if err := s.Define(d, "chat"); err != nil {
		t.Fatal(err)
	}
	if stOf(t, s, "A", "chat").Overridden {
		t.Fatal("an unchanged widget is not an override")
	}
}

// A saved choice or definition for an id the client once listed itself (chat, map, vitals, room) is
// kept while its package is not installed, and applies again as soon as it is.
func TestOldCatalogueChoicesApplyWhenInstalled(t *testing.T) {
	e := newWidgetEnv(t, []string{"A"}, nil)
	old := `{"schema":1,"widgets":[{"id":"chat","name":"My chat","package":"c/waypointmu/waypoint-chat","region":"top","overridden":true}],"on":{"A":["map"]},"off":{"A":["vitals"]}}`
	if err := os.WriteFile(e.Set.Path(), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if l, err := e.Set.List("A"); err != nil || len(l) != 0 {
		t.Fatalf("not installed, not listed: %v %v", l, err)
	}
	e.installFirstParty()
	if st := stOf(t, e.Set, "A", "chat"); st.Name != "My chat" || st.Region != "top" || !st.BuiltIn {
		t.Fatalf("%+v", st)
	}
	b, _ := os.ReadFile(e.Set.Path())
	if !strings.Contains(string(b), `"vitals"`) {
		t.Fatalf("the choices stayed in the file: %s", b)
	}
}

func TestAuthorHeaderLayersAndRefresh(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "js", "party.js")
	_ = os.MkdirAll(filepath.Dir(script), 0o755)
	write := func(hdr string) {
		if err := os.WriteFile(script, []byte(hdr+"\nexport function start(){}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`// @widget {"name":"Party","icon":"P","region":"left","rules":[{"kind":"text","value":"party:"}]}`)
	h := &gameHost{fakeHost: fakeHost{loaded: map[string]bool{}, worlds: []string{"A"}}, info: map[string]GameInfo{}}
	s := New(dir, FrontGUI, h)
	if err := s.Define(Def{ID: "party", Script: script}, ""); err != nil {
		t.Fatal(err)
	}
	st := stOf(t, s, "A", "party")
	if st.Defaults == nil || st.Defaults.Source != "header" || st.Defaults.Name != "Party" {
		t.Fatalf("%+v", st.Defaults)
	}
	d, _ := s.Get("party")
	d.Name, d.Icon, d.Region, d.Rules = "Party", "P", "left", []Rule{{Kind: RuleText, Value: "party:"}}
	if err := s.Define(d, "party"); err != nil {
		t.Fatal(err)
	}
	if st = stOf(t, s, "A", "party"); len(st.Mine) != 0 || st.Name != "Party" {
		t.Fatalf("all as the author has it: %+v", st)
	}
	// the player renames it; the author changes name and icon
	d.Name = "My party"
	_ = s.Define(d, "party")
	write(`// @widget {"name":"Group","icon":"G","region":"left","rules":[{"kind":"text","value":"party:"}]}`)
	if err := s.RefreshAuthors(); err != nil {
		t.Fatal(err)
	}
	st = stOf(t, s, "A", "party")
	if st.Name != "My party" || st.Icon != "G" {
		t.Fatalf("the override stays, the rest follows the author: %+v", st)
	}
	if !slices.Equal(st.AuthorChanged, []string{"name"}) {
		t.Fatalf("author defaults changed under an override: %v", st.AuthorChanged)
	}
	if err := s.KeepMine("party"); err != nil {
		t.Fatal(err)
	}
	if st = stOf(t, s, "A", "party"); len(st.AuthorChanged) != 0 {
		t.Fatal("dismissed")
	}
	if err := s.ApplyDefaults("party"); err != nil {
		t.Fatal(err)
	}
	st = stOf(t, s, "A", "party")
	if st.Name != "Group" || len(st.Mine) != 0 || st.Script != script {
		t.Fatalf("author's again, still loading its script: %+v", st)
	}
}

// Room & Inventory's descriptor: a window on the right, suggested for any of Room.Info, Room.Players or
// Char.Items (also sub-messages) in any family, a MUSH included.
func TestRoomWidgetDescriptor(t *testing.T) {
	info := map[string]GameInfo{"M": {Type: "cobramush", Family: "mush", Known: true}, "D": {Type: "circlemud", Family: "diku", Known: true}}
	e := newWidgetEnv(t, []string{"M", "D"}, info)
	e.install("c/waypointmu/waypoint-room", descRoom)
	r := stOf(t, e.Set, "M", "room")
	if !r.BuiltIn || r.Name != "Room & Inventory" || r.Package != "c/waypointmu/waypoint-room" || r.Region != "right" || r.Never != nil || r.Missing != "" {
		t.Fatalf("%+v", r)
	}
	if r.Suggested || r.Enabled && r.Source == "rule" {
		t.Fatalf("suggested before the game sent anything: %+v", r)
	}
	for _, msg := range []string{"Room.Info", "Room.Players", "Char.Items.List"} {
		for _, w := range []string{"M", "D"} {
			e := newWidgetEnv(t, []string{"M", "D"}, info)
			e.install("c/waypointmu/waypoint-room", descRoom)
			e.Set.Saw(w, msg)
			if st := stOf(t, e.Set, w, "room"); !st.Auto || st.Source != "rule" {
				t.Errorf("%s in %s did not show the room widget: %+v", msg, w, st)
			}
		}
	}
	e.Set.Saw("M", "Char.Vitals")
	if st := stOf(t, e.Set, "M", "room"); st.Auto {
		t.Errorf("Char.Vitals showed it: %+v", st)
	}
}

// A widget that is on only by default is held back, visibly, where its "never" rule says so; the
// player's own choice wins either way; an unknown game or another family keeps the default on.
func TestDefaultOnHeldByNever(t *testing.T) {
	e := newWidgetEnv(t, []string{"A", "M", "D", "X"}, map[string]GameInfo{
		"M": {Type: "cobramush", Family: "mush", Known: true},
		"D": {Type: "circlemud", Family: "diku", Known: true},
		"X": {},
	})
	e.installFirstParty()
	s := e.Set
	for _, p := range firstParty {
		if p.id == "map" {
			if err := e.m.SetPackageDefault(p.pkg, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	m := stOf(t, s, "M", "map")
	if m.Enabled || m.Source != "held" || m.Held == "" || !strings.HasPrefix(m.Label, "Off: held back, it suits other kinds of game (") {
		t.Fatalf("held: %+v", m)
	}
	if st := stOf(t, s, "A", "map"); !st.Enabled || st.Source != "you" || st.Held != "" {
		t.Fatalf("A installed it: %+v", st) // its own choice, whatever the game
	}
	for _, w := range []string{"D", "X"} {
		if st := stOf(t, s, w, "map"); !st.Enabled || st.Source != "default" || st.Held != "" {
			t.Fatalf("%s: %+v", w, st)
		}
	}
	// held by default: Reconcile must not start it, and stops what the default started
	pk := m.Package
	s.Reconcile("M")
	if e.m.PackageRunning("M", pk) {
		t.Fatal("reconcile started a held widget")
	}
	// explicit on
	if _, err := s.On("M", "map", false); err != nil {
		t.Fatal(err)
	}
	if st := stOf(t, s, "M", "map"); !st.Enabled || st.Source != "you" || st.Held != "" {
		t.Fatalf("explicit on: %+v", st)
	}
	// explicit off
	if _, err := s.Off("M", "map", false); err != nil {
		t.Fatal(err)
	}
	if st := stOf(t, s, "M", "map"); st.Enabled || st.Source != "off" {
		t.Fatalf("explicit off: %+v", st)
	}
}
