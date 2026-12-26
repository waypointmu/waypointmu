// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"
)

// A quick connect (no saved world): a theme offer and a package layout reach that tab, and a kept
// arrangement is said, not silently left.
func TestPackageThemeAndLayoutOnAnUnsavedSession(t *testing.T) {
	g := newFakeGame(t)
	e, r := newEngine(t)
	info, err := e.Connect(WorldSpec{Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("Welcome to the test game.") })

	e.Head().SendLine(info.ID, `/lua local id = wpmu.theme.register({id="n", name="N", kind="dark", base="dark"}) wpmu.theme.offer(id, function() end)`)
	eventually(t, r, "theme offer", func() bool { return len(r.named("theme-offer")) == 1 })
	if got := r.named("theme-offer")[0].(map[string]any)["session"]; got != info.ID {
		t.Errorf("offered to %q, the tab is %q", got, info.ID)
	}

	set := `/lua wpmu.ui.arrangement.set({widgets={input="text", root={kind="split", dir="col", sizes={0.8,0.2}, kids={{kind="text"},{kind="region", id="below", tabs={"win:x"}}}}}}, {default=true})`
	e.Head().SendLine(info.ID, set)
	eventually(t, r, "applied", func() bool {
		got, err := e.WidgetLayout(info.ID)
		return err == nil && strings.Contains(got, `"below"`)
	})

	mine := `{"v":1,"mode":"free","root":{"kind":"text"},"input":"full"}`
	if err := e.SetWidgetLayout(info.ID, mine); err != nil {
		t.Fatal(err)
	}
	e.Head().SendLine(info.ID, set)
	e.Head().SendLine(info.ID, set)
	eventually(t, r, "told the arrangement was kept", func() bool { return r.has("yours was kept") })
	notices := 0
	for _, v := range r.named("package-layout") {
		if m := v.(map[string]any); m["notice"] == true && m["session"] == info.ID {
			notices++
		}
	}
	if notices != 1 {
		t.Errorf("%d notices", notices)
	}
}
