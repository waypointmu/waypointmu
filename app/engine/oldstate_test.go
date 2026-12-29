// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	gnet "github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/telnet"
)

func TestFoldState(t *testing.T) {
	var l []oldMessage
	for _, m := range [][2]string{
		{"Room.Players", `[{"name":"a"}]`},
		{"Room.AddPlayer", `{"name":"gone"}`}, // the next list supersedes it
		{"Char.Status", `{"level":1,"class":"x"}`},
		{"Room.Players", `[{"name":"b"}]`},
		{"Char.Items.List", `{"location":"inv","items":[]}`},
		{"Char.Items.List", `{"location":"room","items":[]}`},
		{"Char.Items.Add", `{"location":"inv","item":{"id":"1"}}`},
		{"Comm.Channel.Text", `{"text":"not state"}`},
		{"Char.Status", `{"level":2}`},
		{"Room.RemovePlayer", `"b"`},
	} {
		l = foldState(l, m[0], m[1])
	}
	var got []string
	for _, m := range l {
		got = append(got, m.name+" "+m.raw)
	}
	want := []string{
		`Room.Players [{"name":"b"}]`,
		`Char.Items.List {"location":"inv","items":[]}`,
		`Char.Items.List {"location":"room","items":[]}`,
		`Char.Items.Add {"location":"inv","item":{"id":"1"}}`,
		`Char.Status {"class":"x","level":2}`,
		`Room.RemovePlayer "b"`,
	}
	if a, b := strings.Join(got, "\n"), strings.Join(want, "\n"); a != b {
		t.Fatalf("got\n%s\nwant\n%s", a, b)
	}
}

// Changes to a list follow its snapshot; a package that starts after the replay is still given the
// batch, once; an old GNext welcome is not taken for this connection's; and what a listener of a
// bare gap sends does not go out.
func TestReplayLateAndChanges(t *testing.T) {
	s := newScreenEngine(t, false)
	_, heard := heardGame(t, s, "hb")
	on := func(ev gnet.Event) { _ = s.e.Do(func() { s.e.onNet(s.e.order[0], ev) }) }
	gm := func(name, raw string) { on(telnet.Message{Proto: "gmcp", Name: name, Raw: raw}) }
	installStd(t, s, "hb", "dev/me/early", "js", `{"name":"send","reason":"x"}`, `export function start(api) {
wpmu.history.on((h) => { wpmu.echo("early " + h.gmcp.length + " gap=" + h.gap); api.send("LEAK"); });
for (const n of ["Char.Items.List", "Char.Items.Add", "Char.Items.Remove"]) wpmu.gmcp.on(n, (x, d) => wpmu.echo("items " + x.slice(5) + " " + JSON.stringify(d)));
}`)

	on(gnet.Mark{Gap: true})
	eventually(t, s.r, "the bare gap", func() bool { return s.r.has("early 0 gap=true") })

	on(gnet.Mark{Replay: true})
	gm("Char.Items.List", `{"location":"inv","items":[1]}`)
	gm("Char.Items.Add", `{"location":"inv","item":2}`)
	gm("Char.Items.Remove", `{"location":"inv","item":1}`)
	welcome, _ := json.Marshal(map[string]any{"server": "g", "features": []any{}})
	gm("GNext.Core.Welcome", string(welcome))
	on(gnet.Mark{})
	eventually(t, s.r, "the changes", func() bool { return s.r.has("items Char.Items.Remove") })
	out := s.r.dump()
	a, b, c := strings.Index(out, "items Char.Items.List"), strings.Index(out, "items Char.Items.Add"), strings.Index(out, "items Char.Items.Remove")
	if a < 0 || b < a || c < b {
		t.Fatalf("list, add, remove in that order:\n%s", out)
	}
	if h := s.e.histBatch; len(h) != 0 {
		t.Fatalf("batch left: %v", h)
	}

	installStd(t, s, "hb", "dev/me/slow", "lua", `{"name":"send","reason":"x"}`, `wpmu.history.on(function(h) wpmu.echo("slow " .. #h.gmcp) send("LEAK") end)`)
	eventually(t, s.r, "the late package", func() bool { return s.r.has("slow 4") || s.r.has("slow 3") })
	time.Sleep(100 * time.Millisecond)
	out = s.r.dump()
	if n := strings.Count(out, "early 3") + strings.Count(out, "early 4"); n != 1 {
		t.Fatalf("the first package had the batch %d times:\n%s", n, out)
	}
	if strings.Contains(heard(), "LEAK") {
		t.Fatalf("sent from a replay: %q", heard())
	}
	_ = s.e.Do(func() {
		if s.e.plus.gn != nil {
			if _, ok := s.e.plus.gn.Welcome(s.e.order[0].id()); ok {
				t.Error("an old welcome was taken")
			}
		}
	})
}
