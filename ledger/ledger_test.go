// SPDX-License-Identifier: GPL-3.0-or-later

package ledger

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestMissingAndCorrupt(t *testing.T) {
	d := t.TempDir()
	l := Open(d)
	if l.Exists() || l.Lib("tf-lib").Decision != "" || len(l.Vars(TUI)) != 0 {
		t.Fatal("a missing file should read as empty")
	}
	os.WriteFile(filepath.Join(d, FileName), []byte("{not json"), 0o644)
	l = Open(d)
	if !l.Corrupt() || l.Lib("tf-lib").Decision != "" {
		t.Fatal("a corrupt file should read as empty")
	}
	if err := l.SetLib("tf-lib", func(x *Lib) { x.Decision = Declined }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d, FileName+".bad")); err != nil {
		t.Fatal("the corrupt file should be kept as state.json.bad")
	}
	if Open(d).Lib("tf-lib").Decision != Declined {
		t.Fatal("decision not written")
	}
}

func TestVarsFlattenFrontWins(t *testing.T) {
	d := t.TempDir()
	l := Open(d)
	must(t, l.SetLib("tf-lib", func(x *Lib) { x.Decision, x.AutoUpdate, x.LastCheck = Installed, UpdateOn, 1764756000 }))
	must(t, l.Set(Shared, []string{"note"}, "shared"))
	must(t, l.Set(TUI, []string{"note"}, "tui"))
	must(t, l.Set(TUI, []string{"update", "lastCheck"}, int64(5)))
	must(t, l.Set(GUI, []string{"only"}, "gui"))
	got := map[string]Var{}
	for _, v := range Open(d).Vars(TUI) {
		got[v.Name] = v
	}
	for name, want := range map[string]string{
		"wpstate_lib_tf_lib_decision":   "installed",
		"wpstate_lib_tf_lib_autoupdate": "on",
		"wpstate_lib_tf_lib_lastcheck":  "1764756000",
		"wpstate_note":                  "tui",
		"wpstate_update_lastcheck":      "5",
	} {
		if got[name].Value != want {
			t.Errorf("%s = %q, want %q", name, got[name].Value, want)
		}
	}
	if got["wpstate_note"].Section != TUI {
		t.Error("the front section should win a clash")
	}
	if _, ok := got["wpstate_only"]; ok {
		t.Error("the other front's section leaked")
	}
}

func TestChangedSeesOtherWriter(t *testing.T) {
	d := t.TempDir()
	a, b := Open(d), Open(d)
	must(t, a.SetLib("cairn-tf", func(x *Lib) { x.Decision = Installed }))
	time.Sleep(10 * time.Millisecond)
	if !b.Changed() || b.Lib("cairn-tf").Decision != Installed {
		t.Fatal("b should see a's write")
	}
	if b.Changed() {
		t.Fatal("no change should be reported twice")
	}
}

func TestConcurrentWritersKeepEveryKey(t *testing.T) {
	d := t.TempDir()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			l := Open(d)
			for j := 0; j < 10; j++ {
				if err := l.Set(TUI, []string{"k", string(rune('a' + i)), string(rune('a' + j))}, int64(j)); err != nil {
					t.Error(err)
				}
			}
		}(i)
	}
	wg.Wait()
	l := Open(d)
	for i := 0; i < 8; i++ {
		for j := 0; j < 10; j++ {
			if _, ok := l.Get(TUI, "k", string(rune('a'+i)), string(rune('a'+j))); !ok {
				t.Fatalf("lost write %d/%d", i, j)
			}
		}
	}
}

func TestStaleLock(t *testing.T) {
	d := t.TempDir()
	old := LockStale
	LockStale = 50 * time.Millisecond
	defer func() { LockStale = old }()
	lp := filepath.Join(d, FileName+".lock")
	os.WriteFile(lp, []byte("1\n"), 0o644)
	past := time.Now().Add(-time.Second)
	os.Chtimes(lp, past, past)
	must(t, Open(d).Set(GUI, []string{"x"}, "y"))
}

func TestUnknownLibFieldsKept(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, FileName), []byte(`{"version":1,"shared":{"lib":{"tf-lib":{"decision":"ask","future":"keep"}}}}`), 0o644)
	l := Open(d)
	must(t, l.SetLib("tf-lib", func(x *Lib) { x.Decision = Declined }))
	if Open(d).String(Shared, "lib", "tf-lib", "future") != "keep" {
		t.Fatal("a field this client does not know was dropped")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
