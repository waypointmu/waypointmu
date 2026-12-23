// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import "testing"

// wpmu.worlds lists a relay's worlds too: id is the canonical world id (it survives a reconnect), name
// the world's own name, the tab is only the transport.
func TestWorldsListsAttachedWorlds(t *testing.T) {
	e, _ := histEngine(t, t.TempDir(), nil)
	var got []string
	_ = e.Do(func() {
		aw := &attWorld{key: "game.example:4201 @home", relay: "home", window: "@home/s7", open: true}
		aw.info.Name, aw.info.Host, aw.info.Port = "Trek", "game.example", 4201
		e.att.worlds = map[string]*attWorld{aw.key: aw}
		e.att.byWin = map[string]string{aw.window: aw.key}
		for _, w := range (jsWorlds{e}).Worlds() {
			got = append(got, w.Name+"|"+w.Label+"|"+w.Transport+"|"+w.Group+"|"+w.Host+"|"+w.Kind)
			if w.Port != 4201 || !w.Connected || len(w.ID) < 3 || w.ID[:2] != "r_" || w.Game != "game.example:4201" && w.Game != "" {
				t.Errorf("port/connected/id: %+v", w)
			}
		}
	})
	if len(got) != 1 || got[0] != "Trek|home/Trek|@home/s7|@home|game.example|attached" {
		t.Fatalf("got %v", got)
	}
}
