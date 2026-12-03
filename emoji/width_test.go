// SPDX-License-Identifier: GPL-3.0-or-later

package emoji

import "testing"

func TestWidth(t *testing.T) {
	for s, want := range map[string]int{
		"a":     1,
		"😀":     2, // emoji presentation by default
		"🫠":     2, // a newer one, still presentation
		"☺":     1, // text presentation by default
		"☺️":    2, // VS16 asks for emoji presentation
		"☻":     1, // not in the table at all: an ordinary symbol
		"⚠":     1,
		"⚠️":    2,
		"❤︎":    1, // VS15 asks for text
		"👋🏽":    2, // a skin tone
		"🇫🇷":    2, // a flag: two regional indicators
		"😶‍🌫️":  2, // a ZWJ sequence is one cell
		"1️⃣":   2, // a keycap
		"漢":     2,
		"é":    1, // a combining mark adds nothing
		"hi 😀!": 6,
	} {
		if got := Width(s); got != want {
			t.Errorf("Width(%q) = %d, want %d", s, got, want)
		}
	}
	if !IsPresentation('😀') || IsPresentation('☺') || !IsTextDefault('☺') {
		t.Error("presentation sets")
	}
}

func TestGridSafe(t *testing.T) {
	get := func(code string) Emoji { e, _ := Lookup(code); return e }
	for code, want := range map[string]bool{
		"grinning":       true,
		"relaxed":        false, // ☺️ needs VS16
		"warning":        false,
		"fr":             false, // a flag
		"face_in_clouds": false, // a ZWJ sequence
		"melting_face":   false, // Unicode 14.0, past the default
	} {
		if got := GridSafe(get(code), DefaultMaxVersion); got != want {
			t.Errorf("GridSafe(%s) = %v", code, got)
		}
	}
	if !GridSafe(get("melting_face"), "15.1") {
		t.Error("a higher cap admits newer emoji")
	}
}

func TestTokenShortcodeSuggest(t *testing.T) {
	if _, p, ok := Token("say :gri", 8, "/"); !ok || p != "gri" {
		t.Errorf("token: %q %v", p, ok)
	}
	for _, s := range []string{":gri", "/echo :gri", "x:gri"} {
		if _, _, ok := Token(s, len(s), "/"); ok {
			t.Errorf("Token(%q) matched", s)
		}
	}
	if st, e, ok := ShortcodeAt("say :grinning:", 14, "/"); !ok || e != "😀" || st != 4 {
		t.Errorf("shortcode: %d %q %v", st, e, ok)
	}
	for _, s := range []string{":grinning:", "/echo :grinning:", "say :nosuch:", "say x:grinning:"} {
		if _, _, ok := ShortcodeAt(s, len(s), "/"); ok {
			t.Errorf("ShortcodeAt(%q) matched", s)
		}
	}
	ms := Suggest("smi", []string{"😼"}, 8)
	if len(ms) == 0 || len(ms) > 8 {
		t.Fatalf("suggest %d", len(ms))
	}
	if ms[0].Emoji.Char != "😼" {
		t.Errorf("a recent emoji did not rank first: %s", ms[0].Emoji.Char)
	}
	if ms := Suggest("smile", []string{"😼"}, 8); ms[0].Code != "smile" {
		t.Errorf("exact match not first: %s", ms[0].Code)
	}
}
