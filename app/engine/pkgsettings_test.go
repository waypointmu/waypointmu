// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// Package settings (25 phase H): the Settings section's view with secrets masked, setting as typed,
// reset, and a /package settings line that sets a secret kept out of the history.
func TestPackageSettings(t *testing.T) {
	e, _ := newEngine(t)
	specs, err := pkg.ParseSettings(json.RawMessage(`[
	  {"key": "size", "type": "int", "default": 3, "min": 1, "max": 9, "label": "Size"},
	  {"key": "token", "type": "string", "secret": true}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	_ = e.Do(func() {
		_, err = e.pkgManager().Library().Add(mpkg.NewCopy{ID: "notes", Kind: mpkg.KindWPK, Scope: mpkg.ScopeGlobal,
			Version: mpkg.LibVersion{Version: "1", SHA256: "ab", Settings: specs},
			Fill: func(d string) error {
				_ = os.MkdirAll(d, 0o755)
				return os.WriteFile(filepath.Join(d, "init.js"), []byte("x"), 0o644)
			}})
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err := e.PackageSettings("", "notes")
	if err != nil || len(v.Fields) != 2 || v.Fields[0].Value != int64(3) || v.Fields[0].IsSet {
		t.Fatalf("view %+v %v", v, err)
	}
	if v, err = e.SetPackageSetting("", "notes", "size", "12"); err == nil {
		t.Fatal("12 is out of range")
	}
	if v, err = e.SetPackageSetting("", "notes", "token", "hunter2"); err != nil || !v.Fields[1].IsSet || v.Fields[1].Value != nil {
		t.Fatalf("secret %+v %v", v.Fields, err)
	}
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), "hunter2") {
		t.Fatalf("a secret reached the window: %s", b)
	}
	if v, err = e.ResetPackageSettings("", "notes", nil); err != nil || v.Fields[1].IsSet {
		t.Fatalf("reset %+v %v", v, err)
	}
	for text, want := range map[string]bool{
		"/package settings notes -g token hunter2": true,
		"/pkg settings notes token=x size=2":       true,
		"/package settings notes size 4":           false,
		"/package settings notes token":            false,
		"/package settings notes reset token":      false,
	} {
		if got := e.SetsSecretSetting("", text); got != want {
			t.Errorf("%q: secret %v, want %v", text, got, want)
		}
	}
}

// wpmu.pkg.settings.open reaches the window as a "dialog" event for the Package Manager, naming the
// package and the Settings section.
func TestOpenPackageSettingsEvent(t *testing.T) {
	e, r := newEngine(t)
	if err := e.OpenPackageSettings(""); err == nil {
		t.Fatal("an empty id is refused")
	}
	if err := e.OpenPackageSettings("quickbar"); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "the dialog event", func() bool {
		for _, d := range r.named("dialog") {
			m, _ := d.(map[string]any)
			if m["name"] == "packages" && m["args"] == "quickbar" && m["section"] == "settings" {
				return true
			}
		}
		return false
	})
}
