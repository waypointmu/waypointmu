// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/pkg"
)

func needIDs(ns []pkg.Need) string {
	var ids []string
	for _, n := range ns {
		ids = append(ids, n.ID)
	}
	return strings.Join(ids, " ")
}

// tf-lib, cairn-tf and the help are offered at start; mudlet-lua is on demand.
func TestStartNeedsAreTFLibCairnAndHelp(t *testing.T) {
	t.Setenv("WPMU_HELP", "")
	if got := needIDs(startNeeds()); got != "tf-lib cairn-tf help" {
		t.Fatalf("start needs %q", got)
	}
	data := t.TempDir()
	t.Setenv("TFLIBDIR", "")
	t.Setenv("WPMU_SCRIPTLIBS", t.TempDir())
	var onDemand []pkg.Need
	for _, n := range libNeeds {
		if n.OnDemand {
			onDemand = append(onDemand, n)
		}
	}
	if got := needIDs(onDemand); got != "mudlet-lua" {
		t.Fatalf("on-demand needs %q", got)
	}
	e := &Engine{data: data}
	if got := needIDs(e.missingNeeds()); got != "tf-lib cairn-tf help" {
		t.Fatalf("the Libraries dialog offers %q", got)
	}
}

// startOnlyCairn is a $WPMU_SCRIPTLIBS with only cairn-tf, whose GUI entry point does what the real
// one does at start: offer lib_missing(), then finish.
func startOnlyCairn(t *testing.T) string {
	t.Helper()
	dev := t.TempDir()
	d := filepath.Join(dev, "cairn-tf")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(d, "stdlib.wpmu.tf"), []byte(""), 0o644)
	if err := os.MkdirAll(filepath.Join(dev, "help"), 0o755); err != nil { // the help package, a start library too
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dev, "help", helpProbe), []byte(""), 0o644)
	os.WriteFile(filepath.Join(d, "stdlib.wpmu-gui.tf"), []byte(`/eval /load -q %{wpmu_cairn}/stdlib.wpmu.tf
/def -i libs_done = /set offered=%*%; /wpmu_boot worlds%; /wpmu_boot startup%; /wpmu_boot done
/let _miss=$[lib_missing()]%; /set miss_at_start=%{_miss}%; /if ( _miss !~ "" ) /lib offer -clibs_done %{_miss}%; /else /libs_done%; /endif
`), 0o644)
	return dev
}

// The owner's case: tf-lib, cairn-tf and the help in place, mudlet-lua missing: the
// start-up asks nothing.
func TestStartAsksNothingForOnDemandLibraries(t *testing.T) {
	tf := t.TempDir()
	os.WriteFile(filepath.Join(tf, "stdlib.tf"), []byte(""), 0o644)
	t.Setenv("TFLIBDIR", tf)
	t.Setenv("WPMU_SCRIPTLIBS", startOnlyCairn(t))
	home := t.TempDir()
	r := &recorder{}
	e, err := New(Options{Emit: r, Version: "test", Home: home, DataDir: filepath.Join(home, ".wpmu"), NoRC: true})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	defer e.Close()
	eventually(t, r, "boot-done", func() bool { return len(r.named("boot-done")) == 1 })
	var miss, needs string
	_ = e.Do(func() { miss, needs = e.in.Var("miss_at_start"), e.in.Exec("/test lib_needs()").String() })
	if miss != "" || len(r.named("wp-ask")) != 0 || len(e.PendingQuestions()) != 0 {
		t.Fatalf("asked at start: lib_missing() %q, questions %v", miss, e.PendingQuestions())
	}
	// the boot manages every library (/lib list, /lib install, decisions); the on-demand ones are
	// pkg.Need.OnDemand, so lib_missing() above leaves them out
	if needs != "tf-lib cairn-tf mudlet-lua help" {
		t.Fatalf("lib_needs() %q", needs)
	}
	_ = e.Do(func() { e.in.Exec("/lib list") })
	eventually(t, r, "/lib list", func() bool { return r.has("offered when first needed") })
	if st := e.LibraryStatus(); len(st.Missing) != 0 || len(st.Absent) != 0 {
		t.Fatalf("the Libraries dialog offers %+v", st)
	}
}

func TestFetchLibsUsage(t *testing.T) {
	t.Setenv("TFLIBDIR", "")
	home := t.TempDir()
	r := &recorder{}
	e, err := New(Options{Emit: r, Version: "test", Home: home, DataDir: filepath.Join(home, ".wpmu"), NoRC: true})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	defer e.Close()
	_ = e.Do(func() { e.cmdFetchLibs("no-such-library") })
	eventually(t, r, "usage", func() bool { return r.has("/fetch_libs [--all | <library>...]") })
}
