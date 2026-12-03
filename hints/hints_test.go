// SPDX-License-Identifier: GPL-3.0-or-later

package hints

import (
	"strings"
	"testing"
	"time"
)

func TestChoosingAndAuto(t *testing.T) {
	s := New(State{}, nil)
	s.SetActive("world")
	if _, ok := s.Bar(1); ok {
		t.Fatal("auto: no bar with only the world open")
	}
	if h, ok := s.Bar(2); !ok || h.ID != "windows:world" {
		t.Fatalf("auto with a panel open: %+v", h)
	}
	s.SetActive("world", "prefix:^X")
	if h, _ := s.Bar(1); h.ID != "windows:prefix" {
		t.Fatalf("a mode beats the world: %+v", h)
	}
	s.SetActive("world", "session:disconnected", "prefix:^X")
	if h, _ := s.Bar(1); h.ID != "session:disconnected" {
		t.Fatalf("priority first: %+v", h)
	}
	s.SetCategory("session", false)
	if h, _ := s.Bar(1); h.ID != "windows:prefix" {
		t.Fatalf("a category off: %+v", h)
	}
	s.SetMode(ModeOff)
	if _, ok := s.Bar(5); ok {
		t.Fatal("off")
	}
	s.SetMode(ModeOn)
	s.SetActive("world")
	if _, ok := s.Bar(1); !ok {
		t.Fatal("on always shows the best hint")
	}
}

func TestOnceHintsCountDismissReset(t *testing.T) {
	var saved State
	s := New(State{}, nil)
	s.Save = func(st State) { saved = st }
	for i := 0; i < OnceShows; i++ {
		s.SetActive("firstuse:devtools")
		if h, ok := s.Bar(2); !ok || h.ID != "firstuse:devtools" {
			t.Fatalf("showing %d: %+v", i, h)
		}
		s.SetActive("world")
		s.Bar(2) // another hint in between: the next showing counts again
	}
	s.SetActive("firstuse:devtools")
	if h, ok := s.Bar(2); ok && h.ID == "firstuse:devtools" {
		t.Fatal("shown three times: done")
	}
	if saved.Shown["firstuse:devtools"] != OnceShows {
		t.Fatalf("saved: %+v", saved)
	}
	s.Reset("")
	s.SetActive("firstuse:devtools")
	if !s.Dismiss("") || !strings.Contains(strings.Join(saved.Dismissed, ","), "firstuse:devtools") {
		t.Fatal("dismiss the one showing now")
	}
	s.Reset("firstuse")
	s.Used("devtools")
	if len(saved.Dismissed) != 1 {
		t.Fatalf("using the feature dismisses it: %+v", saved)
	}
}

func TestOwnersRulesAndLimits(t *testing.T) {
	now := time.Unix(100, 0)
	s := New(State{}, func() time.Time { return now })
	if err := s.Show(Hint{ID: "a", Owner: "pkg:nexus", Context: "world", Text: "x"}); err == nil {
		t.Fatal("a game's hints show only on its own panels")
	}
	if err := s.Show(Hint{ID: "a", Owner: "pkg:nexus", Context: "panel:pkg:nexus/radar", Text: "{Space} pause", Priority: 99}); err != nil {
		t.Fatal(err)
	}
	s.SetActive("panel:pkg:nexus/radar", "world")
	if h, _ := s.Current(); h.ID == "a" {
		t.Fatal("never while the world has focus")
	}
	s.SetActive("panel:pkg:nexus/radar")
	if h, _ := s.Current(); h.ID != "a" || h.Priority != OtherPrioCap || h.Category != "pkg:nexus" {
		t.Fatalf("capped, own category: %+v", h)
	}
	if err := s.Show(Hint{ID: "u", Owner: "user", Text: "mine", Priority: 99}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		s.Show(Hint{ID: "r", Owner: "ext:chat", Context: "world", Text: "x"})
	}
	if err := s.Show(Hint{ID: "r", Owner: "ext:chat", Context: "world", Text: "x"}); err == nil {
		t.Fatal("5 changes a second")
	}
	if s.Show(Hint{ID: "l", Owner: "user", Text: strings.Repeat("x", 121)}) == nil {
		t.Fatal("text limit")
	}
	if s.Show(Hint{ID: "c", Owner: "user", Text: "\x1b[31mred"}) == nil {
		t.Fatal("no colours")
	}
	found := false
	for _, c := range s.List() {
		if c.Name == "pkg:nexus" && c.Hints == 1 {
			found = true
		}
	}
	if !found {
		t.Fatal("list shows owner categories")
	}
}

func TestFitAndSpans(t *testing.T) {
	h := Hint{Text: "{^X n}/{p} switch · {^X /} numbers · {^X w} arrange", Short: "{^Xn} next · {^X/} num"}
	if Fit(h, 200) != h.Text || Fit(h, 30) != h.Short {
		t.Fatalf("%q %q", Fit(h, 200), Fit(h, 30))
	}
	if got := Plain(Fit(h, 12)); len([]rune(got)) > 12 || !strings.HasSuffix(got, "…") {
		t.Fatalf("cut: %q", got)
	}
	sp := Spans("a {b} c")
	if len(sp) != 3 || !sp[1].Key || sp[1].Text != "b" {
		t.Fatalf("%+v", sp)
	}
}
