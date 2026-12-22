// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import "testing"

// wpmu.worlds lists a relay's worlds too: Name is the tab, ID the canonical key (which survives a
// reconnect), host and port from the key.
func TestWorldsListsAttachedWorlds(t *testing.T) {
	e, _ := histEngine(t, t.TempDir(), nil)
	var got []string
	_ = e.Do(func() {
		aw := &attWorld{key: "game.example:4201 @home", window: "@home/s7", open: true}
		e.att.worlds = map[string]*attWorld{aw.key: aw}
		e.att.byWin = map[string]string{aw.window: aw.key}
		for _, w := range e.attachedWorldRefs() {
			got = append(got, w.Name+"|"+w.ID+"|"+w.Group+"|"+w.Host)
			if w.Port != 4201 || !w.Connected {
				t.Errorf("port/connected: %+v", w)
			}
		}
	})
	if len(got) != 1 || got[0] != "@home/s7|game.example:4201 @home|@home|game.example" {
		t.Fatalf("got %v", got)
	}
}
