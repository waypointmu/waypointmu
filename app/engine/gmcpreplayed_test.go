// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"
)

// A package that starts after a message arrived (as after a reload) is told the value is old, until
// the game says it again.
func TestStdGMCPReplayed(t *testing.T) {
	const send = `{"name":"send","reason":"answer the test"}`
	for lang, src := range map[string]string{
		"js": `export function start(api) {
  api.send("start replayed " + wpmu.gmcp.replayed("Comm.Channel.Text"));
  wpmu.gmcp.on("Comm.Channel.Text", () => api.send("event replayed " + wpmu.gmcp.replayed("Comm.Channel.Text")));
}`,
		"lua": `function start(api)
  api:send("start replayed " .. tostring(wpmu.gmcp.replayed("Comm.Channel.Text")))
  wpmu.on("gmcp", function() api:send("event replayed " .. tostring(wpmu.gmcp.replayed("Comm.Channel.Text"))) end)
end`,
	} {
		t.Run(lang, func(t *testing.T) {
			s := newScreenEngine(t, false)
			c, heard := heardGame(t, s, "gm")
			say := func() {
				c.Write(append(append([]byte{255, 250, 201}, `Comm.Channel.Text {"text":"hi"}`...), 255, 240))
			}
			say()
			eventually(t, s.r, "the first message", func() bool {
				var ok bool
				_ = s.e.Do(func() { ok = s.e.gm.Seq("gm") > 0 })
				return ok
			})
			installStd(t, s, "gm", "dev/me/chat", lang, send, src)
			eventually(t, s.r, "the start", func() bool { return strings.Contains(heard(), "start replayed true") })
			say()
			eventually(t, s.r, "a live message", func() bool { return strings.Contains(heard(), "event replayed false") })
		})
	}
}
