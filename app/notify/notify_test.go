// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package notify

import (
	"path/filepath"
	"testing"
)

func TestMatch(t *testing.T) {
	r := Defaults()
	r.Words = []string{"storm"}
	for line, want := range map[string]string{
		"Ann pages: hello":                                  "page",
		"Ann pages, \"hello\" to you.":                      "page",
		"From afar, Ann waves.":                             "page",
		"You sense that Ann is looking for you in the Inn.": "page",
		"Bob nods at Disc.":                                 "name",
		"A storm breaks.":                                   "word",
		"You paged Ann with 'hi Disc'.":                     "",
		"Disc says, \"hi\"":                                 "",
		"Discovery is slow.":                                "",
		"Long distance to Ann: Disc waves.":                 "",
	} {
		h, ok := r.Match(line, []string{"Disc"})
		if h.Kind != want || ok != (want != "") {
			t.Errorf("%q: %q, want %q", line, h.Kind, want)
		}
	}
	p := filepath.Join(t.TempDir(), "n.json")
	if err := Save(p, r); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(p); err != nil || len(got.Words) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}
