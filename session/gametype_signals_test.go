// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"testing"

	"github.com/waypointmu/waypointmu/net/proto/mssp"
)

// The samples are what the reference servers send: pennmush src/bsd.c (MSSP: CODEBASE "PennMUSH
// 1.8.8p0", FAMILY "TinyMUD") and src/funmisc.c (version()), tinymux src/telnet.cpp (MSSP CODEBASE
// and FAMILY "TinyMUX") and src/version.cpp, rhostmush src/version.c and its connect.txt.

const (
	pennMSSP   = "\x01NAME\x02Some Penn\x01PLAYERS\x023\x01UPTIME\x021700000000\x01PORT\x024201\x01PUEBLO\x020\x01CODEBASE\x02PennMUSH 1.8.8p0\x01FAMILY\x02TinyMUD"
	muxMSSP    = "\x01NAME\x02Some MUX\x01PLAYERS\x021\x01UPTIME\x02100\x01PORT\x024201\x01CODEBASE\x02TinyMUX\x01FAMILY\x02TinyMUX\x01CRAWL DELAY\x020"
	pennReply  = "WPMU-GT1:PennMUSH version 1.8.8 patchlevel 0 [11/14/2023]"
	muxReply   = "WPMU-GT1:MUX 2.13.0.8 for Unix [12/1/2024]"
	rhostReply = "WPMU-GT1:RhostMUSH 4.0.0-BETA [12/25/2023] #1234"
)

func feedMSSP(d *Detector, raw string) {
	for _, kv := range mssp.Parse([]byte(raw)) {
		d.MSSP(kv[0], kv[1])
	}
}

func TestGameTypeRealMSSP(t *testing.T) {
	for _, c := range []struct{ raw, want string }{{pennMSSP, "pennmush"}, {muxMSSP, "tinymux"}} {
		d := NewDetector("", "")
		feedMSSP(d, c.raw)
		g := d.Result()
		if g.Type != c.want || g.Family != "mush" || g.Source != GameSourceMSSP {
			t.Errorf("%s: got %+v", c.want, g)
		}
		if d.ProbeDue() {
			t.Errorf("%s: probe due after MSSP", c.want)
		}
	}
}

// PennMUSH's FAMILY is "TinyMUD": the series, never a replacement for the server named by CODEBASE,
// whichever variable comes first.
func TestGameTypeFamilyNeverReplacesCodebase(t *testing.T) {
	d := NewDetector("", "")
	d.MSSP("FAMILY", "TinyMUD")
	if g := d.Result(); g.Type != "mush" {
		t.Fatalf("family alone: %+v", g)
	}
	d.MSSP("CODEBASE", "PennMUSH 1.8.8p0")
	d.MSSP("FAMILY", "TinyMUD")
	if g := d.Result(); g.Type != "pennmush" {
		t.Fatalf("got %+v", g)
	}
}

func TestGameTypeMSSPFamilyNames(t *testing.T) {
	for fam, want := range map[string]string{"TinyMUX": "tinymux", "TinyMUSH": "tinymush", "PennMUSH": "pennmush",
		"CobraMUSH": "cobramush", "RhostMUSH": "rhostmush", "TinyMUD": "mush", "MUSH": "mush", "DikuMUD": "diku"} {
		d := NewDetector("", "")
		d.MSSP("FAMILY", fam)
		if g := d.Result(); g.Type != want {
			t.Errorf("FAMILY=%s: got %q want %q", fam, g.Type, want)
		}
	}
}

func TestGameTypeMSSPCodebaseWords(t *testing.T) {
	for cb, want := range map[string]string{"MUX": "tinymux", "MUX 2.13.0.8": "tinymux", "TinyMUX": "tinymux", "Rhost": "rhostmush",
		"RhostMUSH 4.0.0": "rhostmush", "Penn": "pennmush", "TinyMUSH 3.3": "tinymush", "CobraMUSH 1.0": "cobramush", "Whatever": ""} {
		d := NewDetector("", "")
		d.MSSP("CODEBASE", cb)
		if g := d.Result(); g.Type != want {
			t.Errorf("CODEBASE=%s: got %q want %q", cb, g.Type, want)
		}
	}
}

func TestGameTypeRealVersionReplies(t *testing.T) {
	for _, c := range []struct{ reply, want string }{{pennReply, "pennmush"}, {muxReply, "tinymux"}, {rhostReply, "rhostmush"},
		{"WPMU-GT1:TinyMUSH 3.3.0.1 patchlevel 1", "tinymush"}, {"WPMU-GT1:CobraMUSH v1.0-ALPHA [modernizations/lattice]", "cobramush"}} {
		d := NewDetector("", "")
		if !d.ProbeDue() {
			t.Fatal("no probe due")
		}
		d.Probe()
		if ch, gag := d.Line(c.reply); !ch || !gag {
			t.Fatalf("%s: changed=%v gag=%v", c.want, ch, gag)
		}
		if g := d.Result(); g.Type != c.want || g.Family != "mush" || g.Source != GameSourceProbe {
			t.Errorf("%s: got %+v", c.want, g)
		}
	}
}

func TestGameTypeRealBanners(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{"Welcome to TinyMUX", "tinymux"},
		{"                           Welcome to RhostMUSH", "rhostmush"},
		{"PennMUSH version 1.8.8 patchlevel 0 [11/14/2023]", "pennmush"},
		{"This game runs on TinyMUSH 3.3 patchlevel 1.", "tinymush"},
		{"CobraMUSH v1.0-ALPHA, based on PennMUSH 1.8.8", "cobramush"}, // derived from PennMUSH: Cobra, not Penn
		{"MUX 2.13.0.8 for Unix [12/1/2024]", "tinymux"},
	} {
		d := NewDetector("", "")
		d.Line(c.line)
		if g := d.Result(); g.Type != c.want || g.Source != GameSourceBanner {
			t.Errorf("%q: got %+v want %s", c.line, g, c.want)
		}
	}
}

func TestGameTypeGMCPWelcome(t *testing.T) {
	d := NewDetector("", "")
	if d.GMCP("GNext.Core.Welcome", `{"edition":1,"server":{"name":"CobraMUSH","version":"1.0.0-alpha"},"limits":{}}`) != true {
		t.Fatal("no change")
	}
	g := d.Result()
	if g.Type != "cobramush" || g.Family != "mush" || g.Source != GameSourceGMCP || g.Confidence != confGMCP {
		t.Fatalf("got %+v", g)
	}
	if d.ProbeDue() {
		t.Fatal("probe due after GMCP")
	}
	// a different package, bad JSON, no server: nothing
	e := NewDetector("", "")
	for _, c := range [][2]string{{"Core.Hello", `{"server":{"name":"CobraMUSH"}}`}, {"GNext.Core.Welcome", `{bad`}, {"GNext.Core.Welcome", `{"edition":1}`}} {
		if e.GMCP(c[0], c[1]) {
			t.Errorf("%v changed", c)
		}
	}
	// an override still wins
	o := NewDetector("pennmush", "")
	o.GMCP("GNext.Core.Welcome", `{"server":{"name":"CobraMUSH"}}`)
	if g := o.Result(); g.Type != "pennmush" || g.Source != GameSourceWorld || g.Detected != "cobramush" {
		t.Fatalf("override: %+v", g)
	}
}

// The order of precedence: the world's own setting, then MSSP CODEBASE, then GMCP, then the banner.
func TestGameTypeSignalOrder(t *testing.T) {
	d := NewDetector("", "")
	d.Line("Welcome to TinyMUX") // banner 0.7
	d.GMCP("GNext.Core.Welcome", `{"server":{"name":"CobraMUSH"}}`)
	if g := d.Result(); g.Type != "cobramush" {
		t.Fatalf("gmcp over banner (other family member): %+v", g)
	}
	d.MSSP("CODEBASE", "PennMUSH 1.8.8p0")
	if g := d.Result(); g.Type != "pennmush" || g.Source != GameSourceMSSP {
		t.Fatalf("mssp over gmcp: %+v", g)
	}
	d.SetOverride("tinymush", GameSourceWorld)
	if g := d.Result(); g.Type != "tinymush" || g.Source != GameSourceWorld {
		t.Fatalf("world setting over all: %+v", g)
	}
}
