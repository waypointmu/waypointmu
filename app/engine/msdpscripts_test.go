// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"
)

// What a game reports over MSDP reaches wpmu.msdp.on and wpmu.msdp.get, in either language.
func TestStdMSDP(t *testing.T) {
	const send = `{"name":"send","reason":"answer the test"}`
	for lang, src := range map[string]string{
		"js": `export function start(api) {
  api.send("ready");
  wpmu.msdp.on((name, value) => { if (name === "HEALTH") api.send("heard " + name + " " + value + " " + wpmu.msdp.get().HEALTH + " " + wpmu.msdp.get("HEALTH")); });
}`,
		"lua": `function start(api)
  api:send("ready")
  wpmu.msdp.on(function(name, value)
    if name == "HEALTH" then api:send("heard " .. name .. " " .. value .. " " .. wpmu.msdp.get().HEALTH .. " " .. wpmu.msdp.get("HEALTH")) end
  end)
end`,
	} {
		t.Run(lang, func(t *testing.T) {
			s := newScreenEngine(t, false)
			c, heard := heardGame(t, s, "ms")
			c.Write([]byte{255, 251, 69}) // IAC WILL MSDP
			installStd(t, s, "ms", "dev/me/msdp", lang, send, src)
			eventually(t, s.r, "the package to start", func() bool { return strings.Contains(heard(), "ready") })
			c.Write(append(append([]byte{255, 250, 69, 1}, "HEALTH\x0242"...), 255, 240))
			eventually(t, s.r, "the MSDP variable", func() bool { return strings.Contains(heard(), "heard HEALTH 42 42 42") })
		})
	}
}
