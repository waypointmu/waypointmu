// SPDX-License-Identifier: GPL-3.0-or-later

package vfs

import (
	"archive/zip"
	"bytes"
	"errors"
	"testing"
)

func zipOf(t *testing.T, files map[string]string, order []string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, n := range order {
		f, err := w.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(files[n]))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestExtractZip(t *testing.T) {
	d, err := NewDir(t.TempDir(), Options{Create: true})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	files := map[string]string{"a.txt": "a", "sub\\deep/b.txt": "b", "c/": ""}
	if err := d.WriteFile("ok.zip", zipOf(t, files, []string{"a.txt", "sub\\deep/b.txt", "c/"})); err != nil {
		t.Fatal(err)
	}
	if err := d.Mkdir("out"); err != nil {
		t.Fatal(err)
	}
	if err := ExtractZip(d, "ok.zip", d, "out"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"out/a.txt": "a", "out/sub/deep/b.txt": "b"} {
		if got, err := d.ReadFile(name); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", name, got, err, want)
		}
	}
	if st, err := d.Stat("out/c"); err != nil || !st.IsDir() {
		t.Errorf("out/c: %v", err)
	}

	// one escaping entry refuses the whole archive: nothing is written
	bad := map[string]string{"safe.txt": "s", "../escaped.txt": "x"}
	if err := d.WriteFile("bad.zip", zipOf(t, bad, []string{"safe.txt", "../escaped.txt"})); err != nil {
		t.Fatal(err)
	}
	if err := d.Mkdir("out2"); err != nil {
		t.Fatal(err)
	}
	if err := ExtractZip(d, "bad.zip", d, "out2"); !errors.Is(err, ErrEscape) {
		t.Fatalf("escaping archive: %v, want ErrEscape", err)
	}
	if _, err := d.Stat("out2/safe.txt"); err == nil {
		t.Error("part of a refused archive was written")
	}
	if _, err := d.Stat("escaped.txt"); err == nil {
		t.Error("an entry escaped the destination")
	}
	if err := d.WriteFile("notzip.zip", []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := ExtractZip(d, "notzip.zip", d, "out2"); !errors.Is(err, ErrArchive) {
		t.Errorf("not an archive: %v, want ErrArchive", err)
	}
}
