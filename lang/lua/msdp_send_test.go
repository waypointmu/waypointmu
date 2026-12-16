// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/perm"
)

// luaMSDPRec sends GMCP and takes MSDP sends as they come.
type luaMSDPRec struct {
	name  string
	value any
}

func (m *luaMSDPRec) SendGMCP(string, []byte) error { return nil }
func (m *luaMSDPRec) SendMSDP(_ string, name string, value any) error {
	m.name, m.value = name, value
	return nil
}

type luaPlainGMCP struct{}

func (luaPlainGMCP) SendGMCP(string, []byte) error { return nil }

// wpmu.msdp.send in Lua: the same as JavaScript. gmcp:MSDP is needed, the variable reaches the
// game's MSDP sender with its value, and a game that has not negotiated MSDP is told so.
func TestLuaMSDPSend(t *testing.T) {
	h := newFakeHost()
	rec := &luaMSDPRec{}
	r := New(h, Options{Clock: h, GMCP: gmcp.New(gmcp.Options{Sender: rec})})
	g := &stdRig{t: t, h: h, r: r, store: memStore{}, dir: t.TempDir()}
	t.Cleanup(r.Close)
	if err := g.load("demo/msdp", []string{"waypointmu-engine/" + string(perm.GMCP("MSDP"))}, `function start(api)
assert(wpmu.msdp.send("LIST", {"a", 2}))
end`); err != nil {
		t.Fatal(err)
	}
	if rec.name != "LIST" {
		t.Fatalf("the variable did not reach the sender: %q", rec.name)
	}
	if list, ok := rec.value.([]any); !ok || len(list) != 2 {
		t.Fatalf("value: %#v", rec.value)
	}
	err := g.load("demo/nomsdp", nil, `function start(api)
assert(wpmu.msdp.send("LIST", 1))
end`)
	if err == nil || !strings.Contains(err.Error(), "gmcp:MSDP") {
		t.Fatalf("without the permission: %v", err)
	}
	h2 := newFakeHost()
	r2 := New(h2, Options{Clock: h2, GMCP: gmcp.New(gmcp.Options{Sender: luaPlainGMCP{}})})
	g2 := &stdRig{t: t, h: h2, r: r2, store: memStore{}, dir: t.TempDir()}
	t.Cleanup(r2.Close)
	err = g2.load("demo/msdp2", []string{"waypointmu-engine/" + string(perm.GMCP("MSDP"))}, `function start(api)
local ok, why = wpmu.msdp.send("LIST", 1)
assert(ok == nil and why:find("MSDP is not available"))
end`)
	if err != nil {
		t.Fatal(err)
	}
}
