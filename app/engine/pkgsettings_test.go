// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/front/gui"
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

// A form dialog reaches the window as a "form" event and is answered by activations on formTree:
// a change runs the script's onChange (its answer is a "form-update" event), a close ends the call.
func TestFormDialogRoundTrip(t *testing.T) {
	e, r := newEngine(t)
	var got abi.FormResult
	var changed string
	done := false
	_ = e.Do(func() {
		err := e.Forms().Open(abi.FormOpen{Owner: "quickbar", Spec: map[string]any{"title": "T", "id": "f"}, Values: map[string]any{"a": "1"},
			OnChange: func(v map[string]any, field string) map[string]any {
				changed = field + "=" + v["a"].(string)
				return map[string]any{"errors": map[string]any{"a": "bad"}}
			},
			Done: func(res abi.FormResult) { got, done = res, true }})
		if err != nil {
			t.Fatal(err)
		}
		// the same id is already open
		if err := e.Forms().Open(abi.FormOpen{Owner: "quickbar", Spec: map[string]any{"id": "f"}}); !errors.Is(err, abi.ErrFormOpen) {
			t.Errorf("second open: %v", err)
		}
	})
	var id string
	eventually(t, r, "the form event", func() bool {
		for _, d := range r.named("form") {
			m := d.(map[string]any)
			if m["owner"] == "quickbar" {
				id, _ = m["id"].(string)
				return true
			}
		}
		return false
	})
	e.Head().Activate("", gui.Activation{Tree: formTree, Event: "activate", Value: map[string]any{"id": id, "event": "change", "field": "a", "values": map[string]any{"a": "2"}}})
	eventually(t, r, "the update", func() bool { return len(r.named("form-update")) > 0 })
	if changed != "a=2" {
		t.Errorf("onChange got %q", changed)
	}
	e.Head().Activate("", gui.Activation{Tree: formTree, Event: "activate", Value: map[string]any{"id": id, "event": "close", "button": "ok", "values": map[string]any{"a": "3"}}})
	eventually(t, r, "the close", func() bool { _ = e.Do(func() {}); return done })
	if got.Button != "ok" || got.Values["a"] != "3" || got.Cancelled {
		t.Errorf("result %+v", got)
	}
	// a script closing it from outside ends it as cancelled; an unknown id does nothing
	_ = e.Do(func() {
		_ = e.Forms().Open(abi.FormOpen{Owner: "quickbar", Spec: map[string]any{"id": "g"}, Values: map[string]any{}, Done: func(res abi.FormResult) { got = res }})
		_ = e.Forms().Close("quickbar", "g")
	})
	eventually(t, r, "the window told to close it", func() bool { return len(r.named("form-close")) == 1 })
	if !got.Cancelled {
		t.Errorf("closed from outside: %+v", got)
	}
}

// OpenPackageSettings (the remote control's open_dialog) shows a library package's settings form.
func TestOpenPackageSettingsForm(t *testing.T) {
	e, r := newEngine(t)
	specs, err := pkg.ParseSettings(json.RawMessage(`[{"key": "size", "type": "int", "default": 3, "min": 1, "max": 9, "label": "Size"}]`))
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
	if err := e.OpenPackageSettings("nope"); err == nil {
		t.Fatal("an unknown package is refused")
	}
	if err := e.OpenPackageSettings("notes"); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "the form event", func() bool {
		for _, d := range r.named("form") {
			m := d.(map[string]any)
			if sp, _ := m["spec"].(map[string]any); sp["title"] == "notes settings" && m["owner"] == "player" {
				return true
			}
		}
		return false
	})
	if err := e.OpenPackageSettings("notes"); err != nil { // already open: left be
		t.Fatal(err)
	}
	// a TinyFugue macro opens it by name: /wpmu_dialog package-settings <package id>
	e.Exec("", "/set v=$[wpmu_dialog(\"package-settings\", \"notes\")]")
	if e.Var("v") != "1" {
		t.Errorf("wpmu_dialog(package-settings, notes) returned %q", e.Var("v"))
	}
}
