// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"

	gnet "github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/telnet"
)

// What a relay replays reaches a package as one batch; its listeners hear none of it, and the
// state as it stands afterwards once.
func TestHistoryBatch(t *testing.T) {
	for _, lang := range []string{"js", "lua"} {
		t.Run(lang, func(t *testing.T) {
			s := newScreenEngine(t, false)
			conn, _ := heardGame(t, s, "hb")
			src := map[string]string{
				"js": `wpmu.gmcp.on("Comm.Channel.Text", (n, d) => wpmu.echo("live chat " + d.text));
wpmu.gmcp.on("Room.Info", (n, d) => wpmu.echo("room " + d.name));
wpmu.history.on((h) => wpmu.echo("batch lines=" + h.lines.map(l => l.text).join("/") + " gmcp=" + h.gmcp.map(m => m.data.text).join("/") + " gap=" + h.gap),
  {lines: true, gmcp: ["comm.channel"]});`,
				"lua": `wpmu.gmcp.on("Comm.Channel.Text", function(n, d) wpmu.echo("live chat " .. d.text) end)
wpmu.gmcp.on("Room.Info", function(n, d) wpmu.echo("room " .. d.name) end)
wpmu.history.on(function(h)
  local l, g = {}, {}
  for _, x in ipairs(h.lines) do l[#l+1] = x.text end
  for _, x in ipairs(h.gmcp) do g[#g+1] = x.data.text end
  wpmu.echo("batch lines=" .. table.concat(l, "/") .. " gmcp=" .. table.concat(g, "/") .. " gap=" .. tostring(h.gap))
end, {lines = true, gmcp = {"comm.channel"}})`,
			}[lang]
			installStd(t, s, "hb", "dev/me/hist", lang, `{"name":"lines","reason":"x"}`, src)

			on := func(ev gnet.Event) { _ = s.e.Do(func() { s.e.onNet(s.e.order[0], ev) }) }
			gm := func(name, raw string) {
				on(telnet.Message{Proto: "gmcp", Name: name, Raw: raw})
			}
			on(gnet.Mark{Replay: true, Gap: true})
			on(telnet.Text{Data: []byte("one\r\ntwo\r\n")})
			gm("Comm.Channel.Text", `{"text":"old1"}`)
			gm("Room.Info", `{"name":"Attic"}`)
			gm("Comm.Channel.Text", `{"text":"old2"}`)
			gm("Room.Info", `{"name":"Cellar"}`)
			on(gnet.Mark{})
			eventually(t, s.r, "the batch", func() bool { return s.r.has("batch lines=one/two gmcp=old1/old2 gap=true") })
			eventually(t, s.r, "the room as it stands", func() bool { return s.r.has("room Cellar") })
			conn.Write([]byte{255, 250, 201})
			conn.Write([]byte(`Comm.Channel.Text {"text":"new"}`))
			conn.Write([]byte{255, 240})
			eventually(t, s.r, "a live message", func() bool { return s.r.has("live chat new") })
			if out := s.r.dump(); strings.Contains(out, "live chat old") || strings.Contains(out, "room Attic") {
				t.Fatalf("a replayed message was an event:\n%s", out)
			}
		})
	}
}
