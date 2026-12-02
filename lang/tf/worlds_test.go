// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/gtfparser"
	"github.com/itsnotyoutoday/waypointmu/world"
)

func newInterp(t *testing.T) *gtfparser.Interp {
	t.Helper()
	h := NewHost(&fake{})
	in := gtfparser.New(h, gtfparser.WithoutEnvironment())
	h.Attach(in)
	return in
}

// The Book drives gtfparser's own world database, and a world file written by /saveworld loads
// back through TF's loader into another interpreter.
func TestWorldBackendRoundTrip(t *testing.T) {
	in := newInterp(t)
	b := world.NewBook(world.Options{Backend: WorldBackend(in)})
	if _, err := b.Put(world.World{Name: "Nexus", Type: "tiny.mush", Host: "nexus.example.org", Port: 1701, TLS: true, Character: "Kirk", Layout: "lcars"}); err != nil {
		t.Fatal(err)
	}
	if w, ok := in.World("nexus"); !ok || w.Host != "nexus.example.org" || w.Port != "1701" || !w.SSL || w.Character != "Kirk" {
		t.Fatalf("gtfparser has %+v %v", w, ok)
	}
	in.Exec(`/test addworld("Moo", "lp.mush", "moo.example.com", "7777")`) // what /addworld does (a stdlib macro)
	b.Sync()
	if m, ok := b.Get("Moo"); !ok || m.Port != 7777 || m.Type != "lp.mush" {
		t.Fatalf("Sync %+v %v", m, ok)
	}
	path := filepath.Join(t.TempDir(), "worlds.tf")
	if err := b.SaveTF(path); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(path)
	if strings.Contains(string(text), "lcars") {
		t.Fatalf("an extra field leaked into the stock TF file:\n%s", text)
	}
	c := world.NewBook(world.Options{Backend: WorldBackend(newInterp(t))})
	if err := c.LoadTF(path); err != nil {
		t.Fatal(err)
	}
	n, ok := c.Get("Nexus")
	if !ok || n.Host != "nexus.example.org" || n.Port != 1701 || !n.TLS || n.Type != "tiny.mush" {
		t.Fatalf("reloaded %+v %v\n%s", n, ok, text)
	}
	if len(c.List()) != 2 {
		t.Fatalf("%d worlds", len(c.List()))
	}
}
