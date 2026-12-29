package userfiles

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEditAndSave(t *testing.T) {
	d := t.TempDir()
	a := Area{User: d, System: t.TempDir(), Staging: t.TempDir()}
	p := filepath.Join(d, ".mobile.wpmurc")
	if err := os.WriteFile(p, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := a.Editable("home/.mobile.wpmurc")
	if err != nil || got.Text != "one\n" {
		t.Fatal(got, err)
	}
	if ok, err := a.Save("home/.mobile.wpmurc", "one\n", "two\n"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, _ := a.Save("home/.mobile.wpmurc", "one\n", "three\n"); ok {
		t.Fatal("saved over a change")
	}
	if b, _ := os.ReadFile(p); string(b) != "two\n" {
		t.Fatalf("%q", b)
	}
	for _, bad := range []string{"config/worlds.tf", "home/../x", "home/none"} {
		if _, err := a.Editable(bad); err == nil {
			t.Fatal("editable:", bad)
		}
	}
}
