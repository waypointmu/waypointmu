// SPDX-License-Identifier: GPL-3.0-or-later

package emoji

import (
	"strings"
	"testing"
)

func TestTable(t *testing.T) {
	if n := len(All()); n < 1800 {
		t.Fatalf("table has %d emoji, want the full gemoji set", n)
	}
	if len(data) > 128<<10 {
		t.Fatalf("data.tsv is %d bytes: keep the embedded table small (doc 18, A2)", len(data))
	}
	if len(Categories()) != 9 {
		t.Fatalf("categories %v", Categories())
	}
}

func TestLookup(t *testing.T) {
	for code, want := range map[string]string{"smile": "😄", ":tada:": "🎉", "THUMBSUP": "👍", "+1": "👍"} {
		e, ok := Lookup(code)
		if !ok || e.Char != want {
			t.Errorf("Lookup(%q) = %q, %v; want %q", code, e.Char, ok, want)
		}
	}
	if _, ok := Lookup("no_such_emoji"); ok {
		t.Error("unknown shortcode found")
	}
}

func TestComplete(t *testing.T) {
	ms := Complete("smi", 5)
	if len(ms) == 0 || len(ms) > 5 {
		t.Fatalf("Complete(smi) = %d matches", len(ms))
	}
	for _, m := range ms {
		if !strings.HasPrefix(m.Code, "smi") {
			t.Errorf("match %q does not start with smi", m.Code)
		}
	}
	if ms := Complete("smile", 0); ms[0].Code != "smile" {
		t.Errorf("exact match not first: %v", ms[0].Code)
	}
}

func TestSearch(t *testing.T) {
	es := Search("party", 10)
	found := false
	for _, e := range es {
		if e.Char == "🎉" {
			found = true
		}
	}
	if !found {
		t.Errorf("search party: no 🎉 in %v", es)
	}
	if len(Search("", 10)) != 0 {
		t.Error("empty query matched")
	}
}

func TestSkinTone(t *testing.T) {
	e, _ := Lookup("wave")
	if got := WithSkinTone(e, 3); got != "👋🏽" {
		t.Errorf("wave tone 3 = %q", got)
	}
	e, _ = Lookup("smile")
	if got := WithSkinTone(e, 3); got != "😄" {
		t.Errorf("smile takes no tone, got %q", got)
	}
}

func TestWord(t *testing.T) {
	cases := []struct {
		text      string
		lineStart bool
		ok        bool
		part      string
	}{
		{"say hi :sm", false, true, "sm"},
		{"say hi :s", false, false, ""},
		{":smiles", false, false, ""}, // the pose command
		{":smiles", true, true, "smiles"},
		{"a:sm", false, false, ""}, // inside a word (MUSH code like foo:bar)
		{"(:sm", false, true, "sm"},
	}
	for _, c := range cases {
		_, part, ok := Word(c.text, len(c.text), c.lineStart)
		if ok != c.ok || part != c.part {
			t.Errorf("Word(%q) = %q, %v; want %q, %v", c.text, part, ok, c.part, c.ok)
		}
	}
}

func TestCompleteAt(t *testing.T) {
	c, ok := CompleteAt("hi :tada", 8, 10)
	if !ok || c.Text != "hi 🎉" || c.Cursor != len("hi 🎉") {
		t.Errorf("exact: %+v %v", c, ok)
	}
	c, _ = CompleteAt("hi :tada: x", 9, 10)
	if c.Text != "hi 🎉 x" {
		t.Errorf("closed: %q", c.Text)
	}
	c, _ = CompleteAt("hi :thumbsu", 11, 10)
	if c.Text != "hi 👍" {
		t.Errorf("single: %q", c.Text)
	}
	c, _ = CompleteAt("hi :smi", 7, 10)
	if c.Changed || len(c.Matches) == 0 {
		t.Errorf("ambiguous: %+v", c)
	}
	if _, ok := CompleteAt("plain text", 10, 10); ok {
		t.Error("no shortcode word, but ok")
	}
}
