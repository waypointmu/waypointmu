// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSignVerifyRoundTrip(t *testing.T) {
	d := t.TempDir()
	key, file := filepath.Join(d, "k"), filepath.Join(d, "manifest.json")
	if err := run("keygen", []string{"-id", "t", "-out", key}); err != nil {
		t.Fatal(err)
	}
	k, err := loadKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pub := pubOf(k)
	os.WriteFile(file, []byte(`{"schema":1}`), 0o644)
	if err := run("sign", []string{"-key", key, "-id", "t", file}); err != nil {
		t.Fatal(err)
	}
	if err := verify(pub, file); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(file, []byte(`{"schema":2}`), 0o644)
	if err := verify(pub, file); err == nil || !strings.Contains(err.Error(), "does not verify") {
		t.Fatalf("tampered file verified: %v", err)
	}
}

func TestPack(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "a.tf"), []byte("a"), 0o644)
	out := filepath.Join(t.TempDir(), "x.wpk")
	if err := run("pack", []string{"-id", "tf-lib", "-version", "5.0.8", "-kind", "library", "-out", out, d}); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(out); err != nil || st.Size() == 0 {
		t.Fatal(err)
	}
}
