// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package tf

import (
	"io"
	"testing"

	"github.com/waypointmu/waypointmu/vfs"
)

func TestFSAdapter(t *testing.T) {
	m := vfs.NewMem(vfs.Options{})
	fs := FSAdapter(m)

	w, err := fs.OpenFile("worlds.tf", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("/addworld demo demo test 127.0.0.1 4201\n")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	f, err := fs.Open("worlds.tf")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "/addworld demo demo test 127.0.0.1 4201\n" {
		t.Fatalf("read back: %q", b)
	}

	st, err := fs.Stat("worlds.tf")
	if err != nil || st.IsDir() || st.Size() != int64(len(b)) {
		t.Fatalf("stat: %v %v %d", st, err, st.Size())
	}

	// append mode
	w2, err := fs.OpenFile("worlds.tf", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w2.Write([]byte("/addworld other\n")); err != nil {
		t.Fatal(err)
	}
	if err := w2.Close(); err != nil {
		t.Fatal(err)
	}
	if b, _ := m.ReadFile("worlds.tf"); string(b) != "/addworld demo demo test 127.0.0.1 4201\n/addworld other\n" {
		t.Fatalf("append: %q", b)
	}
}
