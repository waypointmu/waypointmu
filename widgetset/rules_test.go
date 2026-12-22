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

func rulesSet(t *testing.T, d Def) (*Set, *gameHost) {
	t.Helper()
	dir := t.TempDir()
	h := &gameHost{fakeHost: fakeHost{loaded: map[string]bool{}, worlds: []string{"A", "B"}}, info: map[string]GameInfo{}}
	s := New(dir, FrontGUI, h)
	if d.ID == "" {
		d.ID = "w"
	}
	if d.Package == "" && d.Script == "" {
		d.Package = "waypointmu/waypoint-chat" // not installed: still a definition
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

func TestRuleGameKindFamilyAndTFType(t *testing.T) {
	s, h := rulesSet(t, Def{Rules: []Rule{{Kind: RuleGame, Value: "cobramush"}}})
	h.info["A"] = GameInfo{Type: "cobramush", Family: "mush", Known: true}
	h.info["B"] = GameInfo{Type: "pennmush", Family: "mush", Known: true}
	if !stOf(t, s, "A", "w").Suggested || stOf(t, s, "B", "w").Suggested {
		t.Fatal("a kind names that kind only")
	}
	d, _ := s.Get("w")
	d.Rules = []Rule{{Kind: RuleGame, Value: "mush"}}
	if err := s.Define(d, "w"); err != nil {
		t.Fatal(err)
	}
	if !stOf(t, s, "B", "w").Suggested {
		t.Fatal("a family names every game of it")
	}
	d.Rules = []Rule{{Kind: RuleGame, Value: "tiny.mush"}}
	if err := s.Define(d, "w"); err != nil {
		t.Fatal(err)
	}
	h.info["A"] = GameInfo{TFType: "tiny.mush"}
	h.info["B"] = GameInfo{TFType: "tiny.mud"}
	if !stOf(t, s, "A", "w").Suggested || stOf(t, s, "B", "w").Suggested {
		t.Fatal("a TinyFugue world type names worlds of that type, with no game type settled")
	}
	d.Rules = []Rule{{Kind: RuleGame, Value: "tiny"}}
	_ = s.Define(d, "w")
	if !stOf(t, s, "B", "w").Suggested {
		t.Fatal("tiny covers tiny.mud")
	}
}

func TestRuleExactWorldSurvivesRename(t *testing.T) {
	s, h := rulesSet(t, Def{Rules: []Rule{{Kind: RuleWorld, Value: "w-123", Label: "Old name"}}})
	h.info["Old name"] = GameInfo{WorldID: "w-123"}
	h.info["New name"] = GameInfo{WorldID: "w-123"}
	h.info["Other"] = GameInfo{WorldID: "w-999"}
	if !stOf(t, s, "Old name", "w").Suggested || !stOf(t, s, "New name", "w").Suggested || stOf(t, s, "Other", "w").Suggested {
		t.Fatal("the rule follows the id")
	}
}

func TestRuleOOBNeedsNoGameKnowledge(t *testing.T) {
	s, _ := rulesSet(t, Def{Rules: []Rule{{Kind: RuleOOB, Value: "Room.Info"}}})
	if stOf(t, s, "A", "w").Suggested {
		t.Fatal("nothing seen")
	}
	if got := ownDefs(s.Saw("A", "Room.Info")); len(got) != 1 {
		t.Fatalf("%v", got)
	}
	if st := stOf(t, s, "A", "w"); !st.Suggested || !strings.Contains(st.Why, "Room.Info") {
		t.Fatalf("%+v", st)
	}
}

func TestSpecificityBeatsHoldBack(t *testing.T) {
	d := Def{Rules: []Rule{{Kind: RuleOOB, Value: "Room.Info"}}, NotIn: []string{"mush"}}
	s, h := rulesSet(t, d)
	h.info["A"] = GameInfo{Type: "cobramush", Family: "mush", Known: true, WorldID: "x"}
	s.Saw("A", "Room.Info")
	if st := stOf(t, s, "A", "w"); st.Suggested || !strings.Contains(st.Held, "MUSH") {
		t.Fatalf("an OOB rule is held back by its family: %+v", st)
	}
	d, _ = s.Get("w")
	d.Rules = append(d.Rules, Rule{Kind: RuleGame, Value: "cobramush"})
	_ = s.Define(d, "w")
	if !stOf(t, s, "A", "w").Suggested {
		t.Fatal("a kind is more specific than the family hold-back")
	}
	d.Rules = []Rule{{Kind: RuleGame, Value: "mush"}}
	_ = s.Define(d, "w")
	if stOf(t, s, "A", "w").Suggested {
		t.Fatal("the same specificity: the hold-back wins")
	}
	d.NotIn = []string{"cobramush"}
	d.Rules = []Rule{{Kind: RuleWorld, Value: "x"}}
	_ = s.Define(d, "w")
	if !stOf(t, s, "A", "w").Suggested {
		t.Fatal("an exact world beats any hold-back")
	}
	h.info["A"] = GameInfo{Known: false}
	d.NotIn, d.Rules = []string{"mush"}, []Rule{{Kind: RuleOOB, Value: "Room.Info"}}
	_ = s.Define(d, "w")
	if st := stOf(t, s, "A", "w"); st.Suggested || !strings.Contains(st.Held, "waiting") {
		t.Fatalf("waits until the type is known: %+v", st)
	}
}

func TestTextRule(t *testing.T) {
	s, _ := rulesSet(t, Def{Rules: []Rule{{Kind: RuleText, Value: "you are hungry"}, {Kind: RuleText, Value: `^HP: \d+/\d+`, Regex: true}}})
	if got := s.Text("A", "nothing here"); len(got) != 0 {
		t.Fatal(got)
	}
	if got := s.Text("A", "Boy, YOU ARE HUNGRY now."); len(ownDefs(got)) != 1 {
		t.Fatalf("%v", got)
	}
	if st := stOf(t, s, "A", "w"); !st.Suggested || !strings.Contains(st.Why, "matched") {
		t.Fatalf("%+v", st)
	}
	if stOf(t, s, "B", "w").Suggested {
		t.Fatal("per world")
	}
	if got := s.Text("B", "HP: 10/20"); len(ownDefs(got)) != 1 {
		t.Fatal("regex")
	}
	if got := s.Text("A", "you are hungry"); len(got) != 0 {
		t.Fatal("suggested twice")
	}
}

func TestTextRuleRateCapAndPrefilter(t *testing.T) {
	s, _ := rulesSet(t, Def{Rules: []Rule{{Kind: RuleText, Value: `needle(\d+)`, Regex: true}}})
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
	rules := s.textRules(now)
	if len(rules) == 0 || rules[0].sub != "needle" {
		t.Fatalf("the literal prefix is the prefilter: %+v", rules)
	}
}

func TestRuleValidation(t *testing.T) {
	bad := []Rule{
		{Kind: "nope", Value: "x"},
		{Kind: RuleText, Value: "(", Regex: true},
		{Kind: RuleText, Value: strings.Repeat("a", MaxPattern+1)},
		{Kind: RuleText, Value: strings.Repeat("(a{30}){30}", 1), Regex: true},
		{Kind: RuleOOB, Value: "has space"},
		{Kind: RuleGame, Value: "Not A Type!"},
		{Kind: RuleWorld, Value: ""},
	}
	for _, r := range bad {
		if _, err := CleanRules([]Rule{r}); err == nil {
			t.Errorf("accepted %+v", r)
		}
	}
	var many []Rule
	for i := 0; i < MaxRules+1; i++ {
		many = append(many, Rule{Kind: RuleText, Value: strings.Repeat("x", i+1)})
	}
	if _, err := CleanRules(many); err == nil {
		t.Error("too many rules")
	}
	if got, err := CleanRules([]Rule{{Kind: RuleGame, Value: " TINY.MUSH "}}); err != nil || got[0].Value != "tiny.mush" {
		t.Fatal(got, err)
	}
}

// Old files: Suggest and Families keep working, and are shown as rules and a hold-back list.
func TestOldFileStillWorks(t *testing.T) {
	dir := t.TempDir()
	old := `{"schema":1,"widgets":[{"id":"hp","script":"/x/hp.js","suggest":["Char.Vitals"],"families":["diku"]}],"on":{"*":["objects"]}}`
	if err := os.WriteFile(filepath.Join(dir, "widgets.json"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &gameHost{fakeHost: fakeHost{loaded: map[string]bool{}}, info: map[string]GameInfo{}}
	s := New(dir, FrontGUI, h)
	d, ok := s.Get("hp")
	if !ok || len(d.Rules) != 1 || d.Rules[0] != (Rule{Kind: RuleOOB, Value: "Char.Vitals"}) || !slices.Contains(d.NotIn, "mush") || slices.Contains(d.NotIn, "diku") {
		t.Fatalf("%+v", d)
	}
	if _, ok := s.Get("objects"); ok {
		t.Fatal("the Object Editor is no widget")
	}
	if _, err := s.List("A"); err != nil {
		t.Fatal(err)
	}
}

// Each front end has its own file; the old shared one is the starting content, never changed.
func TestFrontEndFilesAndMigration(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "widgets.json")
	old := `{"schema":1,"widgets":[{"id":"hp","name":"Health","package":"waypointmu/waypoint-chat"}]}`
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

// A built-in is listed with its package missing, labelled online, with the name to install it by;
// a suggestion for it offers the install; editing is an override that Apply defaults removes.
func TestCatalogueOverrideAndReset(t *testing.T) {
	dir := t.TempDir()
	h := &gameHost{fakeHost: fakeHost{loaded: map[string]bool{}, worlds: []string{"A"}}, info: map[string]GameInfo{"A": {Type: "circlemud", Family: "diku", Known: true}}}
	s := New(dir, FrontGUI, h)
	chat := stOf(t, s, "A", "chat")
	if !chat.BuiltIn || !chat.Online || chat.Install != "waypointmu/waypoint-chat" || chat.Missing == "" {
		t.Fatalf("%+v", chat)
	}
	m := stOf(t, s, "A", "map")
	if !m.Suggested || m.Install != "waypointmu/waypoint-mapper" || !strings.Contains(m.Why, "diku") {
		t.Fatalf("a diku game is offered the map, to install, with no OOB: %+v", m)
	}
	if _, err := s.On("A", "map", false); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("nothing is installed for the player: %v", err)
	}
	if _, ok := s.Get("objects"); ok {
		t.Fatal("objects")
	}
	// edit every field of a built-in
	d, _ := s.Get("map")
	d.Name, d.Icon, d.Region = "My map", "M", "left"
	d.Rules = []Rule{{Kind: RuleText, Value: "exits:"}}
	d.NotIn = nil
	if err := s.Define(d, "map"); err != nil {
		t.Fatal(err)
	}
	got := stOf(t, s, "A", "map")
	if !got.BuiltIn || !got.Overridden || got.Name != "My map" || got.Region != "left" || len(got.Rules) != 1 {
		t.Fatalf("%+v", got)
	}
	for _, f := range []string{"name", "icon", "region", "rules", "notIn"} {
		if !slices.Contains(got.Mine, f) {
			t.Errorf("%s not marked as the player's: %v", f, got.Mine)
		}
	}
	if got.Defaults == nil || got.Defaults.Name != "Map" || got.Defaults.Source != "builtin" {
		t.Fatalf("%+v", got.Defaults)
	}
	// the other widgets are untouched
	if v := stOf(t, s, "A", "vitals"); v.Name != "Vitals" || v.Overridden {
		t.Fatalf("%+v", v)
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
	// saving a built-in unchanged is no override either
	d, _ = s.Get("chat")
	if err := s.Define(d, "chat"); err != nil {
		t.Fatal(err)
	}
	if stOf(t, s, "A", "chat").Overridden {
		t.Fatal("an unchanged built-in is not an override")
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
