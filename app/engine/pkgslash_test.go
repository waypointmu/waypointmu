// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"
)

// A package that declares waypointmu-engine/command:mapper answers /mapper as typed, in either
// language, with a line of its own in the world's output, and nothing goes to the game.
func TestStdSlashCommand(t *testing.T) {
	const declared = `{"name":"waypointmu-engine/command:mapper","reason":"the /mapper command"}`
	for lang, src := range map[string]string{
		"js":  `export function start(api) { api.on("command", "/mapper", (rest) => wpmu.echo("mapped [" + rest + "]")); }`,
		"lua": `function start(api) api:on("command", "/mapper", function(rest) wpmu.echo("mapped [" .. rest .. "]") end) end`,
	} {
		t.Run(lang, func(t *testing.T) {
			s := newScreenEngine(t, false)
			_, heard := heardGame(t, s, "gm")
			installStd(t, s, "gm", "dev/me/mapper", lang, declared, src)
			eventually(t, s.r, "the package's answer", func() bool {
				s.e.PlayerSend("gm", "/mapper find the inn")
				return strings.Contains(s.r.dump(), "mapped [find the inn]")
			})
			if strings.Contains(heard(), "mapper") {
				t.Fatalf("the command reached the game: %q", heard())
			}
		})
	}
}
