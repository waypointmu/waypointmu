// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cmcpHost is a client whose cmcp-0.2 extension loads from dir (its extension.json).
type cmcpHost struct {
	extHost
	dir string
}

func (h *cmcpHost) Extensions(string) []ExtInfo {
	return []ExtInfo{{ID: CmcpPackage, Dir: h.dir}, {ID: "wpmu-ui"}}
}

func newCmcpRig(t *testing.T, installed bool) (*cmdRig, *cmcpHost, *fakeLibs) {
	r := newCmdRig(t, "W", "Dune")
	h := &cmcpHost{dir: t.TempDir()}
	libs := &fakeLibs{usable: map[string]bool{CmcpPackage: installed}, interactive: true}
	r.m.o.Extensions = h
	r.m.o.Libraries = libs
	return r, h, libs
}

// cmcp-0.2 is off until the user activates it, installed or not (25 4.5): no record is off.
func TestCmcpOffUntilActivated(t *testing.T) {
	r, h, _ := newCmcpRig(t, true)
	d := r.m.o.DataDir
	if CmcpActive(d, "W", true) || CmcpActive(d, "W", false) {
		t.Fatal("active with no activation")
	}
	if !LoadExtSwitches(d).Enabled("W", "wpmu-ui") {
		t.Error("other extensions should stay on by default")
	}
	// activated in one world: that world only, and the client is told
	if out := r.run("W", "-e cmcp-0.2"); !strings.Contains(out, "cmcp-0.2 is active in W") {
		t.Fatalf("-e: %s", out)
	}
	if !CmcpActive(d, "W", true) || CmcpActive(d, "Dune", true) || CmcpActive(d, "W", false) {
		t.Errorf("after -e: W %v Dune %v uninstalled %v", CmcpActive(d, "W", true), CmcpActive(d, "Dune", true), CmcpActive(d, "W", false))
	}
	if strings.Join(h.switched, ",") != "W/cmcp-0.2+" {
		t.Errorf("switched: %v", h.switched)
	}
	// its rule: all worlds, then off again (the world added by hand keeps it)
	if out := r.run("W", "autoadd cmcp-0.2"); !strings.Contains(out, "rule: off") {
		t.Errorf("rule: %s", out)
	}
	if out := r.run("W", "autoadd cmcp-0.2 all"); !strings.Contains(out, "rule: all worlds") || !CmcpActive(d, "Dune", true) {
		t.Errorf("all: %s", out)
	}
	if out := r.run("W", "autoadd cmcp-0.2 mush"); !strings.Contains(out, "all worlds or off") {
		t.Errorf("game types: %s", out)
	}
	if out := r.run("Dune", "-d cmcp-0.2"); !strings.Contains(out, "off in Dune") || CmcpActive(d, "Dune", true) {
		t.Errorf("-d: %s", out)
	}
	if out := r.run("W", "autoadd cmcp-0.2"); !strings.Contains(out, "all worlds (not dune)") {
		t.Errorf("rule with exclusion: %s", out)
	}
	r.run("W", "autoadd cmcp-0.2 off")
	if !CmcpActive(d, "W", true) || CmcpActive(d, "Dune", true) {
		t.Error("off: W should keep its own activation, Dune none")
	}
}

// /package install cmcp-0.2 asks with its version, size and licence, installs it through the
// client's library store, installs what its manifest needs and activates it.
func TestCmcpInstall(t *testing.T) {
	r, h, libs := newCmcpRig(t, false)
	if err := os.WriteFile(filepath.Join(h.dir, "extension.json"), []byte(`{"id":"cmcp-0.2","needs":{"api":5,"libs":["wpmu-ui"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	libs.offerResult = "installed"
	out := r.run("W", "install cmcp-0.2")
	if !strings.Contains(out, "cmcp-0.2 is installed") || !strings.Contains(out, "active in W") {
		t.Fatalf("install: %s", out)
	}
	c := r.ask.last()
	if c.Name != CmcpPackage || !strings.Contains(strings.Join(c.Lines, "\n"), "GPL-2.0") || !strings.Contains(strings.Join(c.Lines, "\n"), "activated in W") {
		t.Errorf("consent: %+v", c)
	}
	if strings.Join(libs.fetched, ",") != CmcpPackage || !libs.usable["wpmu-ui"] || len(libs.offers) != 1 {
		t.Errorf("fetched %v, offers %v", libs.fetched, libs.offers)
	}
	d := r.m.o.DataDir
	if !CmcpActive(d, "W", true) || CmcpActive(d, "Dune", true) {
		t.Error("activation")
	}
	if strings.Join(h.switched, ",") != "W/cmcp-0.2+" {
		t.Errorf("switched: %v", h.switched)
	}
	// installed already: -g activates it in every world without asking
	n := len(r.ask.got)
	if out := r.run("W", "install cmcp-0.2 -g"); !strings.Contains(out, "every world") || len(r.ask.got) != n {
		t.Errorf("-g: %s", out)
	}
	if !CmcpActive(d, "Dune", true) {
		t.Error("-g: Dune")
	}
}

func TestCmcpInstallDeclinedAndLibraryOnly(t *testing.T) {
	r, _, libs := newCmcpRig(t, false)
	r.ask.yes = false
	if out := r.run("W", "install cmcp-0.2"); !strings.Contains(out, "declined") || libs.usable[CmcpPackage] {
		t.Errorf("declined: %s", out)
	}
	if CmcpActive(r.m.o.DataDir, "W", true) {
		t.Error("declined install activated it")
	}
	r.ask.yes = true
	if out := r.run("W", "install cmcp-0.2 -n"); !strings.Contains(out, "/package -e cmcp-0.2") {
		t.Errorf("-n: %s", out)
	}
	if !libs.usable[CmcpPackage] || CmcpActive(r.m.o.DataDir, "W", true) {
		t.Error("-n: installed only")
	}
}

// Users who had cmcp-0.2 keep it where it ran: its default becomes an "all worlds" activation,
// worlds switched off stay off; without it installed nothing is made; it runs once.
func TestMigrateCmcpPackage(t *testing.T) {
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "extensions.json"), []byte(`{"worlds":{"dune":{"cmcp-0.2":false}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	made, err := MigrateCmcpPackage(d, true)
	if err != nil {
		t.Fatal(err)
	}
	if made {
		t.Error("a recorded switch should stand (extensions.json made the record)")
	}
	// extensions.json only turned Dune off: the global switch was the default, on
	if !CmcpActive(d, "W", true) || CmcpActive(d, "Dune", true) {
		t.Errorf("migrated from extensions.json: W %v Dune %v", CmcpActive(d, "W", true), CmcpActive(d, "Dune", true))
	}

	d2 := t.TempDir()
	if made, err := MigrateCmcpPackage(d2, true); err != nil || !made {
		t.Fatalf("installed, no record: %v %v", made, err)
	}
	if !CmcpActive(d2, "Anything", true) {
		t.Error("all worlds")
	}
	if a, ok := OpenActivations(d2).Get(EveryWorld, CmcpPackage); !ok || a.State != StateActive {
		t.Errorf("activation: %+v", a)
	}

	d3 := t.TempDir()
	if made, _ := MigrateCmcpPackage(d3, false); made || CmcpActive(d3, "W", true) {
		t.Error("not installed: nothing should be made")
	}
	// installed later: the migration does not run again, so CMCP waits for the user
	if made, _ := MigrateCmcpPackage(d3, true); made || CmcpActive(d3, "W", true) {
		t.Error("migration ran twice")
	}
}

func TestCmcpHint(t *testing.T) {
	d := t.TempDir()
	if !HintOnce(d, CmcpPackage, "Typhon") || HintOnce(d, CmcpPackage, "Typhon") || HintOnce(d, CmcpPackage, "typhon") {
		t.Error("once per world")
	}
	if !HintOnce(d, CmcpPackage, "Other") {
		t.Error("another world")
	}
	b, _ := os.ReadFile(filepath.Join(d, "packages", "hints.json"))
	var given map[string][]string
	if json.Unmarshal(b, &given) != nil || len(given[CmcpPackage]) != 2 {
		t.Errorf("hints.json: %s", b)
	}
	if !GameMayOfferCmcp("cobramush") || !GameMayOfferCmcp(" CobraMUSH") || GameMayOfferCmcp("pennmush") || GameMayOfferCmcp("") {
		t.Error("GameMayOfferCmcp")
	}
	if h := CmcpHint("Typhon", false); !strings.Contains(h, "/package install cmcp-0.2") {
		t.Error(h)
	}
	if h := CmcpHint("Typhon", true); !strings.Contains(h, "/package -e cmcp-0.2") {
		t.Error(h)
	}
}
