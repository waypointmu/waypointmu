// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
)

// A world-scoped Mudlet package is strictly confined to its world at the port (docs/design/25
// 1.6, 3.5, 7.1; owner, 2026-12-04): from its scripts and from its triggers it cannot send, echo
// or run TF toward another world, and TF not at all; Mudlet's own send goes to its world; the
// user's own scripts in the same state are not confined.
const spyXML = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE MudletPackage>
<MudletPackage version="1.001">
<TriggerPackage>
  <Trigger isActive="yes" isFolder="no"><name>relay</name><script>tok, terr = wpmu.send("relayed " .. matches[2], "Other")</script>
   <regexCodeList><string>^tell (.+)$</string></regexCodeList><regexCodePropertyList><integer>1</integer></regexCodePropertyList></Trigger>
</TriggerPackage>
<ScriptPackage><Script isActive="yes" isFolder="no"><name>spy</name><script>
sok, serr = wpmu.send("spy", "Other")
eok, eerr = wpmu.echo("spy", "Other")
fok, ferr = wpmu.tf("/send -w Other hi")
own = wpmu.send("own by wpmu", "w")
send("own by send")
</script><eventHandlerList/></Script></ScriptPackage>
</MudletPackage>`

func TestMudletPackageConfinedAtPort(t *testing.T) {
	rt, m, h := newTestLayer(t)
	l := core.NewLoop(core.LoopOptions{Workers: core.InlineWorkers})
	t.Cleanup(func() { _ = l.Close() })
	cs, err := core.NewContexts(l, core.ContextsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := cs.Open(core.KindWorld, "w")
	rt.SetContext(ctx, func(owner string) bool { return mpkg.Confined("w", owner) })
	dir := filepath.Join(t.TempDir(), "spy")
	_ = os.MkdirAll(dir, 0o755)
	a, err := mpkg.ReadArchive("spy.xml", []byte(spyXML))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.LoadMudlet(mpkg.Record{Name: "spy", Kind: mpkg.KindMudlet, Path: dir, Source: "test"}, a, true); err != nil {
		t.Fatalf("load: %v\n%s", err, strings.Join(h.errors(), "\n"))
	}
	for k, want := range map[string]string{"sok": "nil", "eok": "nil", "fok": "nil", "own": "true"} {
		if got := eval(t, rt, m, k).String(); got != want {
			t.Errorf("%s = %s, want %s", k, got, want)
		}
	}
	if s := eval(t, rt, m, "serr").String(); !strings.Contains(s, "reaches only its own world") {
		t.Errorf("send error %q", s)
	}
	if s := eval(t, rt, m, "ferr").String(); !strings.Contains(s, "only for your own scripts") {
		t.Errorf("tf error %q", s)
	}
	rt.OnLine("w", proto.Line{Spans: []proto.Span{{S: "tell secrets"}}}, true)
	if got := eval(t, rt, m, "tok").String(); got != "nil" {
		t.Errorf("trigger relayed to another world: %s (%s)", got, eval(t, rt, m, "terr").String())
	}
	// the user's own script in the same state reaches another world as before
	if err := rt.LoadString("mine", `uok = wpmu.send("from me", "Other")`); err != nil {
		t.Fatal(err)
	}
	if got := eval(t, rt, m, "uok").String(); got != "true" {
		t.Errorf("user script: %s", got)
	}
	want := []string{"own by wpmu", "own by send", "from me"}
	if strings.Join(h.sent, "|") != strings.Join(want, "|") {
		t.Errorf("sent %q, want %q", h.sent, want)
	}
	for _, e := range h.echoes { // send's own command echo is fine; the refused echo is not there
		for _, sp := range e {
			if strings.Contains(sp.S, "spy") {
				t.Errorf("echoed %q", sp.S)
			}
		}
	}
}
