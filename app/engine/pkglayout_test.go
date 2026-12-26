// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/ui/pkglayout"
)

const pkgLayout = `{"widgets":{"input":"text","root":{"kind":"split","dir":"row","sizes":[0.2,0.6,0.2],"kids":[
 {"kind":"region","id":"left","name":"Left","tabs":["win:map"]},
 {"kind":"split","dir":"col","sizes":[0.8,0.2],"kids":[{"kind":"text"},
  {"kind":"split","dir":"row","sizes":[1,1],"kids":[
   {"kind":"region","id":"below-left","tabs":["win:vitals"]},{"kind":"region","id":"below-right","tabs":{}}]}]},
 {"kind":"region","id":"right-top","tabs":["win:quest","win:campaign"],"active":"win:quest"}]}},
 "edges":{"left":{}}}`

// A package's layout is a default: the player's arrangement stays, and removal undoes the layout.
func TestPackageLayoutIsOnlyADefault(t *testing.T) {
	e, _ := newEngine(t)
	_ = e.Do(func() {
		if ok, err := e.packageLayout("w", "user", []byte(pkgLayout)); err != nil || !ok {
			t.Fatal(ok, err)
		}
		got := e.widgetsOf("w")
		for _, want := range []string{`"below-left"`, `"win:campaign"`, `"input"`} {
			if !strings.Contains(got, want) {
				t.Errorf("%s not in %s", want, got)
			}
		}
	})
	// the player moves something
	mine := `{"v":1,"mode":"free","root":{"kind":"text"},"input":"full"}`
	if err := e.SetWidgetLayout("w", mine); err != nil {
		t.Fatal(err)
	}
	_ = e.Do(func() {
		if ok, err := e.packageLayout("w", "user", []byte(pkgLayout)); err != nil || ok {
			t.Fatal("the player's arrangement was overridden", ok, err)
		}
		if !sameLayout([]byte(e.widgetsOf("w")), []byte(mine)) {
			t.Error("changed", e.widgetsOf("w"))
		}
		e.layoutMessage(map[string]any{"event": "use", "session": "w"})
		if !strings.Contains(e.widgetsOf("w"), "below-left") {
			t.Error("the player asked for the package's layout")
		}

		// a world arranged before the package came keeps it
		if ok, err := e.packageLayout("removed", "pkg:gone", []byte(pkgLayout)); err != nil || !ok {
			t.Fatal(ok, err)
		}
		e.checkPackageLayout("removed") // not installed: as when it was removed
		if got := e.widgetsOf("removed"); got != "" {
			t.Error("not restored", got)
		}
	})
}

func TestPackageLayoutLeavesTheText(t *testing.T) {
	for name, bad := range map[string]string{
		"no text":  `{"widgets":{"root":{"kind":"region","id":"a","tabs":[]}}}`,
		"squeezed": `{"widgets":{"root":{"kind":"split","dir":"row","sizes":[9,1],"kids":[{"kind":"region","id":"a","tabs":[]},{"kind":"text"}]}}}`,
		"float":    `{"widgets":{"input":"float","root":{"kind":"text"}}}`,
		"nothing":  `{}`,
	} {
		if _, err := pkglayout.Clean([]byte(bad)); err == nil {
			t.Error(name, "was accepted")
		}
	}
}
