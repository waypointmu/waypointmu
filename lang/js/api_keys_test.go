// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/keys"
	"github.com/waypointmu/waypointmu/perm"
)

// pressed counts the raises named name on the bus.
func pressed(g *rig, name string) int {
	n := 0
	for _, x := range g.bus.got {
		if x.name == name {
			n++
		}
	}
	return n
}

func TestKeysBindFiresOnceAndEnableUnbindRemove(t *testing.T) {
	reg := keys.NewRegistry(func(f func()) { f() })
	g := newRig(t, func(o *Options) { o.Keys = reg })
	r := g.mustLoad("w", "keyz", `export async function start() {
  const id = wpmu.keys.bind("Ctrl+Shift+F5", () => wpmu.events.raise("pressed"));
  wpmu.events.raise("id", id);
}`)
	g.loop.RunUntilIdle()
	id, ok := g.bus.find("id")
	if !ok || id.args[0] != float64(1) {
		t.Fatalf("bind returned %v (%v)", id.args, g.logs)
	}
	press := func() bool { took := reg.Dispatch("control+shift+f5"); g.loop.RunUntilIdle(); return took }
	if !press() || pressed(g, "pressed") != 1 {
		t.Fatalf("one press fired %d times", pressed(g, "pressed"))
	}
	if err := r.Eval(`wpmu.keys.enable(1, false)`); err != nil {
		t.Fatal(err)
	}
	if press() || pressed(g, "pressed") != 1 {
		t.Fatal("a disabled binding fired or took the key")
	}
	if err := r.Eval(`wpmu.keys.enable(1, true)`); err != nil {
		t.Fatal(err)
	}
	if !press() || pressed(g, "pressed") != 2 {
		t.Fatalf("re-enabled binding fired %d times", pressed(g, "pressed"))
	}
	if err := r.Eval(`wpmu.keys.unbind(1)`); err != nil {
		t.Fatal(err)
	}
	if press() || pressed(g, "pressed") != 2 {
		t.Fatal("an unbound chord still fired")
	}
	// a binding goes when its package's realm closes
	if err := r.Eval(`wpmu.keys.bind("F7", () => wpmu.events.raise("f7"))`); err != nil {
		t.Fatal(err)
	}
	r.Close()
	if reg.Dispatch("F7") {
		t.Fatal("a binding outlived its realm")
	}
}

func TestKeysBindCommandAndErrors(t *testing.T) {
	reg := keys.NewRegistry(func(f func()) { f() })
	var sent []string
	g := newRig(t, func(o *Options) {
		o.Keys = reg
		o.KeyCommand = func(world, owner, text string) error {
			sent = append(sent, world+"|"+owner+"|"+text)
			return nil
		}
	})
	g.mustLoad("w", "keyz", `export async function start() {
  const msg = (f) => { try { f(); return "ok"; } catch (e) { return e.message; } };
  wpmu.events.raise("got", wpmu.keys.bind("F6", "look"), msg(() => wpmu.keys.bind("Hyper+a", () => {})), msg(() => wpmu.keys.bind("F8", "")));
}`)
	g.loop.RunUntilIdle()
	got, ok := g.bus.find("got")
	if !ok {
		t.Fatalf("script did not settle: %v", g.logs)
	}
	if !strings.Contains(got.args[1].(string), "not a") && !strings.Contains(got.args[1].(string), "Hyper") {
		t.Fatalf("a bad chord was accepted: %v", got.args)
	}
	if !reg.Dispatch("F6") || len(sent) != 1 || sent[0] != "w|keyz|look" {
		t.Fatalf("command binding sent %v", sent)
	}
}

func TestKeysNeedTheInputPermission(t *testing.T) {
	reg := keys.NewRegistry(func(f func()) { f() })
	g := newRig(t, func(o *Options) {
		o.Keys = reg
		o.Perm = perm.NewManager(perm.Options{Records: denyNet{}})
	})
	g.mustLoad("w", "keyz", `export async function start() {
  let msg = "bound";
  try { wpmu.keys.bind("F9", () => {}); } catch (e) { msg = e.message; }
  wpmu.events.raise("got", msg);
}`)
	g.loop.RunUntilIdle()
	got, ok := g.bus.find("got")
	if !ok || got.args[0] == "bound" {
		t.Fatalf("a package without the input permission bound a key: %v", got.args)
	}
	if reg.Dispatch("F9") {
		t.Fatal("a refused bind left a binding behind")
	}
}
