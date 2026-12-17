// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/waypointmu/ledger"
)

// fakeCairn is a development copy of cairn-tf ($WPMU_SCRIPTLIBS/cairn-tf) whose GUI entry point
// records that it ran, asks one question, and finishes the start-up when it is answered.
func fakeCairn(t *testing.T) string {
	t.Helper()
	dev := t.TempDir()
	d := filepath.Join(dev, "cairn-tf")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(d, "stdlib.wpmu.tf"), []byte("/set cairn_common=1\n"), 0o644)
	os.WriteFile(filepath.Join(d, "stdlib.wpmu-gui.tf"), []byte(`/eval /load -q %{wpmu_cairn}/stdlib.wpmu.tf
/eval /set cairn_entry=%{wpmu_front}
/def -i answered = /set got=%1%; /wpmu_boot worlds%; /wpmu_boot startup%; /wpmu_boot done
/wpask -canswered -dy -tStart Go on?
`), 0o644)
	return dev
}

// The client loads cairn-tf's GUI entry point; a /wpask from it is a dialog; start-up finishes
// (boot-done) once it is answered.
func TestBootRunsCairnGUIEntry(t *testing.T) {
	t.Setenv("TFLIBDIR", "")
	t.Setenv("WPMU_SCRIPTLIBS", fakeCairn(t))
	home := t.TempDir()
	r := &recorder{}
	e, err := New(Options{Emit: r, Version: "test", Home: home, DataDir: filepath.Join(home, ".wpmu"), NoRC: true})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	defer e.Close()
	eventually(t, r, "question", func() bool { return len(r.named("wp-ask")) == 1 })
	if len(r.named("boot-done")) != 0 {
		t.Fatal("start-up finished before the question was answered")
	}
	qs := e.PendingQuestions()
	if len(qs) != 1 || qs[0].Title != "Start" {
		t.Fatalf("questions %+v", qs)
	}
	if err := e.AnswerQuestion(qs[0].ID, true); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "boot-done", func() bool { return len(r.named("boot-done")) == 1 })
	var common, entry, got string
	_ = e.Do(func() { common, entry, got = e.in.Var("cairn_common"), e.in.Var("cairn_entry"), e.in.Var("got") })
	if common != "1" || entry != "gui" || got != "y" {
		t.Fatalf("common %q entry %q got %q", common, entry, got)
	}
	if e.AnswerQuestion(qs[0].ID, false) == nil {
		t.Fatal("a question answered twice")
	}
}

// Safe mode loads no library, not even cairn-tf, and says how to repair.
func TestBootSafeMode(t *testing.T) {
	t.Setenv("TFLIBDIR", "")
	t.Setenv("WPMU_SCRIPTLIBS", fakeCairn(t))
	home := t.TempDir()
	r := &recorder{}
	opts := Options{Emit: r, Version: "test", Home: home, DataDir: filepath.Join(home, ".wpmu"), NoRC: true}
	opts.Mode.Safe = true
	e, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	defer e.Close()
	eventually(t, r, "repair hint", func() bool { return r.has("/lib status") })
	var entry string
	_ = e.Do(func() { entry = e.in.Var("cairn_entry") })
	if entry != "" || e.BootMode() != "safe" || len(r.named("wp-ask")) != 0 {
		t.Fatalf("entry %q mode %q", entry, e.BootMode())
	}
	if _, ok := e.scriptLib("demo-ext"); ok {
		t.Fatal("a library is used in safe mode")
	}
}

// Preferences writes the decisions both clients share, and reads them back.
func TestLibDecisionsFromPreferences(t *testing.T) {
	t.Setenv("TFLIBDIR", "")
	t.Setenv("WPMU_SCRIPTLIBS", "")
	home := t.TempDir()
	data := filepath.Join(home, ".wpmu")
	r := &recorder{}
	e, err := New(Options{Emit: r, Version: "test", Home: home, DataDir: data, NoRC: true})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	defer e.Close()
	if err := e.SetLibDecision("mudlet-lua", "declined"); err != nil {
		t.Fatal(err)
	}
	if err := e.SetLibAutoUpdate("tf-lib", "off"); err != nil {
		t.Fatal(err)
	}
	if err := e.SetLibDecision("mudlet-lua", "maybe"); err == nil {
		t.Fatal("an unknown decision was accepted")
	}
	l := ledger.Open(data)
	if l.Lib("mudlet-lua").Decision != "declined" || l.Lib("tf-lib").AutoUpdate != "off" {
		t.Fatalf("ledger %+v %+v", l.Lib("mudlet-lua"), l.Lib("tf-lib"))
	}
	for _, le := range e.Libraries() {
		if le.ID == "mudlet-lua" && le.Decision != "declined" || le.ID == "tf-lib" && le.AutoUpdate != "off" {
			t.Fatalf("entry %+v", le)
		}
	}
}
