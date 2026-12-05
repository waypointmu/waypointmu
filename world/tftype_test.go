// SPDX-License-Identifier: GPL-3.0-or-later

package world

import "testing"

func TestDefaultTFType(t *testing.T) {
	for gt, want := range map[string]string{"pennmush": "tiny.mush", "mush": "tiny.mush", "muck": "tiny.muck", "lambdamoo": "tiny",
		"lpmud": "lp", "circlemud": "diku", "diku": "diku", "evennia": "", "auto": "", "": "", "other": ""} {
		if got := DefaultTFType(gt); got != want {
			t.Errorf("%q: %q, want %q", gt, got, want)
		}
	}
	if x, ok := TFTypeInfo("TELNET"); !ok || x.Type != "telnet" || x.Summary == "" {
		t.Fatal("telnet")
	}
	if _, ok := TFTypeInfo("tiny.mush.custom"); ok {
		t.Fatal("a custom type is listed")
	}
}
