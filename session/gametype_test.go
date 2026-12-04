// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/net/proto/mssp"
)

// evenniaMSSP is the MSSP subnegotiation body of the local Evennia test game (127.0.0.1:4101),
// recorded 2026-12-04 (the first variables; the rest are zeros and Nones).
const evenniaMSSP = "\x01NAME\x02CMCP Testgame\x01PLAYERS\x020\x01PORT\x024000\x01CODEBASE\x02Evennia\x01FAMILY\x02Evennia\x01ANSI\x021\x01GMCP\x021\x01UTF-8\x021"

// evenniaBanner is the same game's welcome screen (ANSI removed): it does not name Evennia.
var evenniaBanner = []string{
	"==============================================================",
	" Welcome to CMCP Testgame - a cooperative starship-crew MUD",
	" New here?   create <name> <password>   (you are logged in at once)",
	" Returning?  connect <name> <password>",
}

// cobraBanner is a local CobraMUSH's welcome screen (127.0.0.1:4201, recorded 2026-12-04): it
// offers no MSSP; the first line names the server. cobraVersion is its answer to the probe.
var cobraBanner = []string{
	" CobraMUSH + Frontier Space",
	"=======================================================================",
	"  Login Commands:",
	"    connect guest",
}

const cobraVersion = "WPMU-GT1:CobraMUSH v1.0-ALPHA [modernizations/lattice]"

func TestGameTypeFromRecordedCobraMUSH(t *testing.T) {
	d := NewDetector("", "")
	for _, l := range cobraBanner {
		d.Line(l)
	}
	if g := d.Result(); g.Type != "cobramush" || g.Source != GameSourceBanner || g.Family != "mush" {
		t.Fatalf("banner: %+v", g)
	}
	p := NewDetector("", "")
	p.Probe()
	if ch, gag := p.Line(cobraVersion); !ch || !gag || p.Result().Type != "cobramush" || p.Result().Confidence != confProbe {
		t.Fatalf("probe: %+v", p.Result())
	}
}

func TestGameTypeFromRecordedMSSP(t *testing.T) {
	d := NewDetector("", "")
	for _, l := range evenniaBanner {
		d.Line(l)
	}
	if d.Known() {
		t.Fatalf("banner alone detected %+v", d.Result())
	}
	for _, kv := range mssp.Parse([]byte(evenniaMSSP)) {
		d.MSSP(kv[0], kv[1])
	}
	g := d.Result()
	if g.Type != "evennia" || g.Family != "evennia" || g.Source != GameSourceMSSP || g.Confidence != confCodebase {
		t.Fatalf("got %+v", g)
	}
	if d.ProbeDue() {
		t.Fatal("probe due after MSSP CODEBASE")
	}
}

func TestGameTypeMSSPKinds(t *testing.T) {
	for _, c := range []struct{ name, value, want string }{
		{"CODEBASE", "PennMUSH 1.8.8p0", "pennmush"},
		{"CODEBASE", "CobraMUSH v1.0.0", "cobramush"},
		{"CODEBASE", "TinyMUX 2.13.0.4", "tinymux"},
		{"CODEBASE", "RhostMUSH 3.9.5p1", "rhostmush"},
		{"CODEBASE", "TinyMUSH 3.3", "tinymush"},
		{"CODEBASE", "tbaMUD 2023", "circlemud"},
		{"CODEBASE", "ROM 2.4b6", "rom"},
		{"CODEBASE", "SmaugFUSS 1.9", ""}, // \bsmaug\b needs the word
		{"CODEBASE", "SMAUG 1.8", "smaug"},
		{"CODEBASE", "FluffOS v2019", "lpmud"},
		{"CODEBASE", "LambdaMOO 1.8.1", "lambdamoo"},
		{"CODEBASE", "ToastStunt 2.7", "lambdamoo"},
		{"CODEBASE", "Fuzzball 6.0", "muck"},
		{"CODEBASE", "CoffeeMUD v5.10", "coffeemud"},
		{"CODEBASE", "Evennia 4.5.0", "evennia"},
		{"FAMILY", "DikuMUD", "diku"},
		{"FAMILY", "LPMud", "lpmud"},
		{"FAMILY", "TinyMUD", "mush"},
		{"FAMILY", "MOO", "lambdamoo"},
		{"FAMILY", "Custom", ""},
		{"NAME", "The PennMUSH Community Server", "pennmush"},
	} {
		d := NewDetector("", "")
		d.MSSP(c.name, c.value)
		if got := d.Result().Type; got != c.want {
			t.Errorf("MSSP %s=%q: got %q, want %q", c.name, c.value, got, c.want)
		}
	}
}

func TestGameTypeFromBanners(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{"PennMUSH 1.8.8 patchlevel 0 [2024-01-01]", "pennmush"},
		{"This game runs CobraMUSH.", "cobramush"},
		{"MUX 2.13 build #1", "tinymux"},
		{"Welcome to RhostMUSH!", "rhostmush"},
		{"Powered by Tiny MUSE version 1.8", "tinymuse"},
		{"Based on CircleMUD 3.0, created by Jeremy Elson", "circlemud"},
		{"ROM (c) 1993 Russ Taylor", "rom"},
		{"Star Wars Reality 2.0", "smaug"},
		{"By what name do you wish to be known?", "diku"},
		{"Dworkin's Generic Driver", "lpmud"},
		{"LambdaCore database", "lambdamoo"},
		{"An Evennia game", "evennia"},
		{"Running Fuzzball 6", "muck"},
		{"ColdC driver", "coldmud"},
		{"CoffeeMud v5.9", "coffeemud"},
		{"An Iron Realms Entertainment game", "ironrealms"},
	} {
		d := NewDetector("", "")
		changed, gag := d.Line(c.line)
		g := d.Result()
		if !changed || gag || g.Type != c.want || g.Source != GameSourceBanner {
			t.Errorf("%q: got %+v changed=%v gag=%v, want %s", c.line, g, changed, gag, c.want)
		}
	}
}

func TestGameTypeBannerWindow(t *testing.T) {
	d := NewDetector("", "")
	for range BannerLines {
		d.Line("nothing here")
	}
	if ch, _ := d.Line("PennMUSH"); ch || d.Known() {
		t.Fatal("banner detection ran past the window")
	}
}

func TestGameTypeCobraServerGMCP(t *testing.T) {
	d := NewDetector("", "")
	if d.GMCP("Cobra.Welcome", `{"server":"CobraMUSH"}`) {
		t.Fatal("only Cobra.Server names the server")
	}
	raw := `{"proto":[2],"server":"CobraMUSH","game":"Typhon Accords","def":{"id":"cobramush","version":"2.1.0"}}`
	if !d.GMCP("Cobra.Server", raw) {
		t.Fatal("Cobra.Server not read")
	}
	if g := d.Result(); g.Type != "cobramush" || g.Family != "mush" || g.Source != GameSourceGMCP {
		t.Fatalf("got %+v", g)
	}
	// an Evennia CMCP game says so
	e := NewDetector("", "")
	e.GMCP("Cobra.Server", `{"proto":[2],"server":"Evennia"}`)
	if e.Result().Type != "evennia" {
		t.Fatalf("got %+v", e.Result())
	}
}

func TestGameTypeOverrideWins(t *testing.T) {
	d := NewDetector("cobramush", "")
	d.MSSP("CODEBASE", "PennMUSH 1.8.8p0")
	g := d.Result()
	if g.Type != "cobramush" || g.Source != GameSourceWorld || g.Confidence != 1 || g.Detected != "pennmush" || g.DetectedSource != GameSourceMSSP {
		t.Fatalf("got %+v", g)
	}
	if d.ProbeDue() {
		t.Fatal("probe with an override")
	}
	if ch, err := d.SetOverride("evennia", GameSourceUser); !ch || err != nil {
		t.Fatal(ch, err)
	}
	if g := d.Result(); g.Type != "evennia" || g.Source != GameSourceUser {
		t.Fatalf("got %+v", g)
	}
	if ch, err := d.SetOverride("auto", GameSourceUser); !ch || err != nil {
		t.Fatal(ch, err)
	}
	if g := d.Result(); g.Type != "pennmush" || g.Source != GameSourceMSSP {
		t.Fatalf("auto: got %+v", g)
	}
	if _, err := d.SetOverride("tinyfugue", GameSourceUser); err == nil || !strings.Contains(err.Error(), "cobramush") {
		t.Fatalf("unknown type: %v", err)
	}
	o := NewDetector("other", "")
	if g := o.Result(); g.Type != "other" || g.Family != "" || g.Name != "Something else" {
		t.Fatalf("other: %+v", g)
	}
	if a := NewDetector("auto", ""); a.Known() {
		t.Fatal("auto is not an override")
	}
}

func TestGameTypeConfidence(t *testing.T) {
	d := NewDetector("", "tiny.mush")
	if g := d.Result(); g.Type != "mush" || g.Source != GameSourceHint {
		t.Fatalf("hint: %+v", g)
	}
	if !d.ProbeDue() {
		t.Fatal("a hint should still probe")
	}
	d.Line("Welcome! This is TinyMUSH 3.2") // banner beats the hint
	if g := d.Result(); g.Type != "tinymush" || g.Source != GameSourceBanner {
		t.Fatalf("banner: %+v", g)
	}
	d.MSSP("FAMILY", "TinyMUD") // generic never replaces specific
	if d.Result().Type != "tinymush" {
		t.Fatal("family replaced the kind")
	}
	d.MSSP("CODEBASE", "PennMUSH 1.8.8p0") // stronger
	if g := d.Result(); g.Type != "pennmush" || g.Source != GameSourceMSSP {
		t.Fatalf("codebase: %+v", g)
	}
	d.Line("RhostMUSH") // weaker than CODEBASE: ignored
	if d.Result().Type != "pennmush" {
		t.Fatal("a weaker banner replaced CODEBASE")
	}
	f := NewDetector("", "")
	f.MSSP("FAMILY", "DikuMUD")
	f.MSSP("NAME", "a SMAUG game") // more specific in the family, even if less confident
	if f.Result().Type != "smaug" {
		t.Fatalf("got %+v", f.Result())
	}
}

func TestGameTypeProbe(t *testing.T) {
	d := NewDetector("", "")
	if !d.ProbeDue() {
		t.Fatal("not due")
	}
	cmd := d.Probe()
	if !strings.HasPrefix(cmd, "think WPMU-GT1:") || !strings.HasSuffix(cmd, "[version()]") {
		t.Fatal(cmd)
	}
	if d.ProbeDue() {
		t.Fatal("due while pending")
	}
	if ch, gag := d.Line("You see nothing special."); ch || gag {
		t.Fatal("ordinary line hidden")
	}
	ch, gag := d.Line("WPMU-GT1:CobraMUSH v1.0.0 [7/1/2026]")
	if !ch || !gag || d.Result().Type != "cobramush" || d.Result().Source != GameSourceProbe {
		t.Fatalf("got %+v ch=%v gag=%v", d.Result(), ch, gag)
	}

	// a MU* whose version() we do not know
	m := NewDetector("", "")
	m.Probe()
	m.Line("WPMU-GT1:SomeMUSH 0.1")
	if g := m.Result(); g.Type != "mush" || g.Confidence != confProbeMU {
		t.Fatalf("got %+v", g)
	}
	if !m.ProbeDue() { // generic: may ask again
		t.Fatal("generic mush should allow another probe")
	}

	// not a MU*: the unknown-command answer is hidden, nothing is known
	n := NewDetector("", "")
	n.Probe()
	if _, gag := n.Line("Huh?!  (Type \"help\" for help.)"); !gag {
		t.Fatal("huh not hidden")
	}
	if n.Known() {
		t.Fatal("huh detected something")
	}
	for range ProbeMaxTries {
		n.ProbeExpired()
		if n.ProbeDue() {
			n.Probe()
		}
	}
	if n.ProbeDue() {
		t.Fatal("probes not limited")
	}
}

func TestGameTypeHelpers(t *testing.T) {
	if len(GameKinds) != 19 {
		t.Fatalf("%d kinds", len(GameKinds))
	}
	for _, k := range GameKinds {
		if !ValidGameType(k.Type) || GameTypeName(k.Type) != k.Name {
			t.Fatal(k.Type)
		}
	}
	mush := 0
	for _, k := range GameKinds {
		if k.Family == "mush" {
			mush++
		}
	}
	if mush != 7 {
		t.Fatalf("%d MU* kinds", mush)
	}
	if ParseVersionReply(nil) != "" || ParseVersionReply([]string{"RhostMUSH 3.9"}) != "rhostmush" || ParseVersionReply([]string{"CircleMUD"}) != "mush" {
		t.Fatal("ParseVersionReply")
	}
	if !IsConnectLine("connect Bob secret") || !IsConnectLine("co Bob") || IsConnectLine("connection") {
		t.Fatal("IsConnectLine")
	}
}
