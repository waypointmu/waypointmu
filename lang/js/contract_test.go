// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/abi/abitest"
	"github.com/waypointmu/waypointmu/perm"
)

// The contract scenarios of package abi (abi/testdata/contracts/*.json) whose rig tags start with
// "client": calls that exist only for client-level extensions (Lua has no counterpart). The
// engine is a client-level extension of the client's own, with the hosts of clientRig; the
// scenarios that name both engines run from lang/lua.

type clientContractEngine struct {
	t     *testing.T
	c     *clientRig
	realm *Realm
	seen  int
	out   []string
	vars  map[string]string
	ops   map[string]func(ms int, text string, data map[string]any) error
}

func (e *clientContractEngine) Var(name string) string { return e.vars[name] }
func (e *clientContractEngine) Exec(chunk string) error {
	err := e.realm.Eval(chunk)
	e.c.loop.RunUntilIdle()
	return err
}
func (e *clientContractEngine) Output() []string {
	// the rig logs "level pkg: text"; the scenarios' lines start at the marker
	for ; e.seen < len(e.c.logs); e.seen++ {
		l := e.c.logs[e.seen]
		if i := strings.Index(l, "@"); i >= 0 {
			e.out = append(e.out, l[i:])
		}
	}
	return e.out
}
func (e *clientContractEngine) record(name string, args ...any) {
	b, _ := json.Marshal(args)
	e.out = append(e.out, "@cb "+name+" "+string(b))
}
func (e *clientContractEngine) Host(op string, ms int, text string, data map[string]any) error {
	switch op {
	case "advance":
		e.c.clk.Advance(time.Duration(ms) * time.Millisecond)
		e.c.loop.RunUntilIdle()
	case "settle":
		e.c.loop.RunUntilIdle()
	default:
		f := e.ops[op]
		if f == nil {
			e.t.Fatalf("client rig: unknown host operation %q", op)
		}
		err := f(ms, text, data)
		e.c.loop.RunUntilIdle()
		return err
	}
	return nil
}

// clientRigTags are what a case may ask for, besides "client" (an official extension holding every capability the scenarios need).
var clientRigTags = map[string]func(g *clientContract){}

type clientContract struct {
	t        *testing.T
	c        *clientRig
	e        *clientContractEngine
	official bool
	caps     []perm.Capability
}

var allClientCaps = append(append([]perm.Capability{}, worldCaps...),
	perm.DialogFiles, perm.UIArrangement, perm.UIScreen, perm.Process, perm.UIWorlds, perm.UIClient, perm.UIMenu, perm.GMCPSupports, perm.WorldsRead)

func newClientContract(t *testing.T, c abi.Case) abitest.Engine {
	rg := newClientRig(t)
	e := &clientContractEngine{t: t, c: rg, vars: map[string]string{}, ops: map[string]func(int, string, map[string]any) error{}}
	g := &clientContract{t: t, c: rg, e: e, official: true, caps: allClientCaps}
	for _, tag := range c.Rig {
		if tag == "client" {
			continue
		}
		f := clientRigTags[tag]
		if f == nil {
			t.Fatalf("client rig: unknown tag %q", tag)
		}
		f(g)
	}
	e.realm = rg.extension(g.official, "c/waypointmu/contract", `export function start() {}`, g.caps...)
	return e
}

func TestContractScenariosClient(t *testing.T) {
	abitest.RunAll(t, "js", newClientContract, func(c abi.Case) bool {
		for _, r := range c.Rig {
			if strings.HasPrefix(r, "client") {
				return true
			}
		}
		return false
	})
}

func init() {
	// "client-worlds": the client has a world book (alpha, beta)
	clientRigTags["client-worlds"] = func(g *clientContract) {
		g.c.rs.o.Worlds = &fakeBook{worlds: []WorldRef{{Name: "alpha", ID: "1", Group: "g"}, {Name: "beta", ID: "2"}},
			ext: map[string]map[string]any{"alpha": {}, "beta": {}}}
	}
	// "client-unofficial": the extension is a user's, not the client's own
	clientRigTags["client-unofficial"] = func(g *clientContract) { g.official = false }
	// "client-nocaps": the official extension declared and was allowed nothing
	clientRigTags["client-nocaps"] = func(g *clientContract) { g.caps = nil }
	// "client-dialog": the native panels answer as the scenario says (host operation "panels": open, folder, save, cancel) and tell what they were asked ("asked")
	clientRigTags["client-dialog"] = func(g *clientContract) {
		dir := realTemp(g.t)
		g.e.vars["dir"] = dir
		g.e.ops["writefile"] = func(_ int, text string, d map[string]any) error {
			name, _ := d["path"].(string)
			writeFiles(g.t, dir, map[string]string{name: text})
			return nil
		}
		g.e.ops["readfile"] = func(_ int, _ string, d map[string]any) error {
			name, _ := d["path"].(string)
			b, err := os.ReadFile(filepath.Join(dir, name))
			g.e.record("host:readfile", name, string(b), err == nil)
			return nil
		}
		g.e.ops["panels"] = func(_ int, _ string, d map[string]any) error {
			p := g.c.dialog
			p.open, p.folder, p.save, p.cancel = nil, "", "", false
			if l, ok := d["open"].([]any); ok {
				for _, x := range l {
					p.open = append(p.open, x.(string))
				}
			}
			p.folder, _ = d["folder"].(string)
			p.save, _ = d["save"].(string)
			p.cancel, _ = d["cancel"].(bool)
			return nil
		}
		g.e.ops["asked"] = func(int, string, map[string]any) error {
			g.e.record("host:asked", g.c.dialog.asked)
			return nil
		}
	}
	clientRigTags["client-screens"] = func(g *clientContract) {
		g.e.ops["screens"] = func(int, string, map[string]any) error {
			g.e.record("host:screens", map[string]any{"shown": g.c.screen.shown, "posted": g.c.screen.posted, "withdrawn": g.c.screen.withdrawn, "offered": len(g.c.screen.offered)})
			return nil
		}
	}
	clientRigTags["client-sessions"] = func(g *clientContract) {
		g.e.ops["sessions"] = func(int, string, map[string]any) error {
			g.e.record("host:sessions", map[string]any{"captured": g.c.worlds.captured, "sent": g.c.sends, "reconnect": g.c.worlds.reconnect})
			return nil
		}
	}
}

func init() {
	// "client-exec": the client asks the player (host operation "perm": deny true or false); echo is a program on this machine (variable "echo")
	clientRigTags["client-exec"] = func(g *clientContract) {
		g.e.vars["echo"] = execProgram(g.t, "echo")
		g.e.ops["perm"] = func(_ int, _ string, d map[string]any) error {
			if deny, _ := d["deny"].(bool); deny {
				g.c.answer = perm.DenyAnswer
			} else {
				g.c.answer = perm.AllowOnce
			}
			return nil
		}
		g.caps = append(append([]perm.Capability{}, g.caps...), perm.Process)
	}
	// "client-menu": the app has menus the extension may add sections to
}

func init() {
	clientRigTags["client-sections"] = func(g *clientContract) {
		g.e.ops["sections"] = func(int, string, map[string]any) error {
			var out []map[string]any
			for _, s := range g.c.rs.MenuSections() {
				var items []string
				for _, it := range s.Items {
					items = append(items, it.ID)
				}
				out = append(out, map[string]any{"id": s.ID, "title": s.Title, "items": items, "package": s.Package})
			}
			g.e.record("host:sections", out)
			return nil
		}
		g.e.ops["runsection"] = func(_ int, text string, d map[string]any) error {
			sec, _ := d["section"].(string)
			item, _ := d["item"].(string)
			return g.c.rs.RunMenuSection("c/waypointmu/contract", sec, item)
		}
	}
}
