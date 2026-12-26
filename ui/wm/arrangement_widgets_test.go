// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A saved layout is the arrangement as read: a package's windows, their stacks, the front tabs and
// what is closed come back exactly (what FavLayouts saves and loads).
func TestArrangementKeepsWidgetStacks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.json")
	const in = `{"widgets":{"v":1,"mode":"snap","root":{"kind":"split","dir":"row","sizes":[0.5,0.5],"kids":[{"kind":"text"},{"kind":"region","id":"r","name":"R","tabs":["win:mf-game-quest","win:waypoint-chat"],"active":"win:waypoint-chat"}]},"floats":{},"closed":["win:map"],"collapsed":["win:mf-game-quest"],"input":"full"}}`
	if err := SetArrangement(nil, path, "w", "desktop", "gui", []byte(in), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	out, err := ReadArrangement(nil, path, "desktop", "gui")
	if err != nil {
		t.Fatal(err)
	}
	var got, want struct{ Widgets any }
	if json.Unmarshal(out, &got) != nil || json.Unmarshal([]byte(in), &want) != nil {
		t.Fatal(string(out))
	}
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(want)
	if string(a) != string(b) || !strings.Contains(string(a), "mf-game-quest") {
		t.Fatal(string(a))
	}
}
