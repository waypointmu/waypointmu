//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/perm"
)

// msdpRecorder sends GMCP and takes MSDP sends as they come.
type msdpRecorder struct {
	name  string
	value any
}

func (m *msdpRecorder) SendGMCP(string, []byte) error { return nil }
func (m *msdpRecorder) SendMSDP(_ string, name string, value any) error {
	m.name, m.value = name, value
	return nil
}

// plainGMCP sends GMCP only.
type plainGMCP struct{}

func (plainGMCP) SendGMCP(string, []byte) error { return nil }

// wpmu.msdp.send(name, value): with gmcp:MSDP the variable reaches the game's MSDP sender with its
// JSON value; without the permission it is refused; without MSDP negotiated it says so.
func TestJSMSDPSend(t *testing.T) {
	c := &clientRig{}
	c.pm = perm.NewManager(perm.Options{Asker: askerOf(func(q perm.Question, done func(perm.Answer)) { done(perm.DenyAnswer) })})
	rec := &msdpRecorder{}
	gm := gmcp.New(gmcp.Options{Sender: rec})
	c.rig = newRig(t, func(o *Options) {
		o.Perm, o.GMCP = c.pm, gm
		o.Storage = NewStores(t.TempDir()).Open
	})
	load := func(id string, caps ...perm.Capability) *Realm {
		p := perm.Principal{Kind: perm.WorldPkg, ID: id, World: "alpha"}
		c.pm.SetManifest(p, caps)
		for _, k := range caps {
			if err := c.pm.Grant(p, k, true); err != nil {
				t.Fatal(err)
			}
		}
		var realm *Realm
		c.rs.World("alpha").Load(p, Package{Files: map[string]string{"main.js": "export function start() {}"}, Entry: "main.js"}, func(r *Realm, err error) {
			if err != nil {
				t.Fatal(err)
			}
			realm = r
		})
		c.loop.RunUntilIdle()
		return realm
	}
	// a world package has gmcp:* in its own world without asking, so the refusal is an extension's
	ext := c.extension(false, "plainext", "export function start() {}")
	if got := c.run(ext, `wpmu.msdp.send("LIST", "x")`); !strings.HasPrefix(got, "error") || rec.name != "" {
		t.Fatalf("an extension without gmcp:MSDP: %s (sent %q)", got, rec.name)
	}
	r := load("msdp", perm.GMCP("MSDP"))
	if got := c.run(r, `wpmu.msdp.send("LIST", ["a", 2])`); got != "null" {
		t.Fatalf("send: %s", got)
	}
	if rec.name != "LIST" {
		t.Fatalf("the variable did not reach the sender: %q", rec.name)
	}
	if list, ok := rec.value.([]any); !ok || len(list) != 2 || list[1] != float64(2) {
		t.Fatalf("value: %#v", rec.value)
	}
	if got := c.run(r, `wpmu.msdp.send("HEALTH")`); got != "null" || rec.value != nil {
		t.Fatalf("a name alone: %s value %#v", got, rec.value)
	}
	// a game that has not negotiated MSDP: the client has no MSDP sender for it
	c.rig = newRig(t, func(o *Options) {
		o.Perm, o.GMCP = c.pm, gmcp.New(gmcp.Options{Sender: plainGMCP{}})
		o.Storage = NewStores(t.TempDir()).Open
	})
	r2 := load("msdp2", perm.GMCP("MSDP"))
	if got := c.run(r2, `wpmu.msdp.send("LIST", 1)`); !strings.Contains(got, "MSDP is not available") {
		t.Fatalf("not negotiated: %s", got)
	}
}
