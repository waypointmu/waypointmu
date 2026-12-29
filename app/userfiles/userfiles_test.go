// SPDX-License-Identifier: GPL-3.0-or-later

package userfiles

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

func area(t *testing.T) Area {
	t.Helper()
	d := t.TempDir()
	a := Area{User: filepath.Join(d, "user"), System: filepath.Join(d, "system"), Staging: filepath.Join(d, "tmp")}
	for _, p := range []string{a.User, a.System, a.Staging} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

func put(t *testing.T, root, name, body string) {
	t.Helper()
	if err := writeFile(filepath.Join(root, name), []byte(body)); err != nil {
		t.Fatal(err)
	}
}

func unzip(t *testing.T, file string) map[string]string {
	t.Helper()
	z, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	out := map[string]string{}
	for _, f := range z.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		r.Close()
		out[f.Name] = string(b)
	}
	return out
}

func staged(t *testing.T, a Area, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for n, body := range files {
		w, _ := z.Create(n)
		w.Write([]byte(body))
	}
	z.Close()
	put(t, a.Staging, "in.zip", buf.String())
	return filepath.Join(a.Staging, "in.zip")
}

const worlds = `/test addworld("Trek", "tiny", "example.org", "4201", "Bob", "hunter2", "", "")
/addworld -T diku Old Ann swordfish old.example.org 4000
`

func TestNamesStayInside(t *testing.T) {
	a := area(t)
	put(t, a.System, "identity.json", "x")
	put(t, a.System, "client-history/w.ndjson", "x")
	put(t, a.User, "notes.txt", "hello")
	for _, p := range []string{"..", "home/../system", "/etc/passwd", "home//x", "other/x", `home\x`, "config/identity.json", "config/client-history"} {
		if _, err := a.Read(p); err == nil {
			t.Errorf("%q was read", p)
		}
		if _, err := a.List(p); err == nil {
			t.Errorf("%q was listed", p)
		}
	}
	if err := os.Symlink(a.System, filepath.Join(a.User, "way")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Read("home/way/identity.json"); err == nil {
		t.Error("a link was followed")
	}
	l, err := a.List("config")
	if err != nil || len(l) != 0 {
		t.Errorf("config shows %v %v", l, err)
	}
}

func TestNoSecretLeaves(t *testing.T) {
	a := area(t)
	put(t, a.System, "worlds.tf", worlds)
	put(t, a.System, "client.json", `{"settings":{"apiToken":"abc123","theme":"night"},"worlds":{"Trek":{"login":{"template":"connect Bob hunter2","hasPassword":true}}}}`)
	put(t, a.System, "client-grants.json", "grants")
	put(t, a.System, "js-storage/w/p/files/map.json", `{"rooms":1}`)
	put(t, a.System, "js-storage/w/p/kv.db", "private")
	put(t, a.User, "start.tf", "/def x = y\nconnect Bob hunter2\n")
	put(t, a.User, "my-token.txt", "abc123")
	put(t, a.User, "server.pem", "abc123")
	got, err := a.Export(nil, now)
	if err != nil {
		t.Fatal(err)
	}
	all := unzip(t, got.File)
	for n, body := range all {
		for _, s := range []string{"hunter2", "swordfish", "abc123"} {
			if strings.Contains(body, s) {
				t.Errorf("%s holds %s", n, s)
			}
		}
	}
	for _, n := range []string{"config/worlds.tf", "config/client.json", "config/js-storage/w/p/files/map.json", "home/start.tf"} {
		if _, ok := all[n]; !ok {
			t.Errorf("%s is missing: %v", n, got)
		}
	}
	if len(all) != 5 {
		t.Errorf("unexpected entries %v", all)
	}
	if !slices.Contains(got.Skipped, "home/server.pem") || !strings.Contains(all["config/client.json"], `"hasPassword": true`) {
		t.Errorf("%v %s", got.Skipped, all["config/client.json"])
	}
	if v, _ := a.Read("config/worlds.tf"); strings.Contains(v.Text, "hunter2") || !v.Redacted {
		t.Errorf("shown: %+v", v)
	}
	// importing our own export changes nothing and blanks nothing
	in := filepath.Join(a.Staging, "again.zip")
	b, _ := os.ReadFile(got.File)
	os.WriteFile(in, b, 0o600)
	p, err := a.Import(in, now)
	if err != nil || len(p.Replace)+len(p.Add) != 0 || p.Restart {
		t.Errorf("%+v %v", p, err)
	}
}

func TestImportRefusesTraversal(t *testing.T) {
	a := area(t)
	for _, bad := range []string{"../out.txt", "home/../../out.txt", "/abs.txt", `home\..\out.txt`} {
		in := staged(t, a, map[string]string{"ok.txt": "fine", bad: "x"})
		if _, err := a.Import(in, now); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	if _, err := os.Stat(filepath.Join(a.User, "ok.txt")); err == nil {
		t.Error("part of a bad archive was imported")
	}
	outside := filepath.Join(a.System, "client.json")
	put(t, a.System, "client.json", "{}")
	if _, err := a.Check(outside); err == nil {
		t.Error("a file outside staging was read")
	}
}

func TestImportBacksUpAndWaits(t *testing.T) {
	a := area(t)
	put(t, a.User, "a.txt", "old")
	put(t, a.System, "worlds.tf", "old worlds\n")
	in := staged(t, a, map[string]string{manifestName: `{"v":1}`, "home/a.txt": "new", "home/b.txt": "b",
		"config/worlds.tf": "new worlds\n", "config/identity.json": "evil"})
	plan, err := a.Check(in)
	if err != nil || len(plan.Replace) != 2 || len(plan.Add) != 1 || len(plan.Skipped) != 1 || !plan.Restart {
		t.Fatalf("%+v %v", plan, err)
	}
	done, err := a.Import(in, now)
	if err != nil || done.Backup == "" {
		t.Fatal(done, err)
	}
	read := func(root, n string) string { b, _ := os.ReadFile(filepath.Join(root, n)); return string(b) }
	if read(a.User, "a.txt") != "new" || read(a.System, "worlds.tf") != "old worlds\n" {
		t.Fatal("config must wait for the next start")
	}
	if err := ApplyPending(a.System); err != nil {
		t.Fatal(err)
	}
	if read(a.System, "worlds.tf") != "new worlds\n" {
		t.Fatal("pending config was not applied")
	}
	if _, err := a.Restore(done.Backup, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := ApplyPending(a.System); err != nil {
		t.Fatal(err)
	}
	if read(a.User, "a.txt") != "old" || read(a.System, "worlds.tf") != "old worlds\n" {
		t.Fatal("restore did not put the files back")
	}
}

func TestSyncCalls(t *testing.T) {
	a := area(t)
	put(t, a.User, "n.txt", "one")
	put(t, a.User, "s.tf", "connect Bob hunter2\n")
	list, err := a.Scan()
	if err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}
	if list[1].Problem != "secret" || list[1].SHA256 != "" {
		t.Errorf("%+v", list[1])
	}
	if _, err := a.SyncRead("s.tf"); err == nil {
		t.Error("a password was read for upload")
	}
	if ok, _ := a.Swap("n.txt", sum([]byte("other")), []byte("two")); ok {
		t.Error("swapped a changed file")
	}
	if ok, err := a.Swap("n.txt", sum([]byte("one")), []byte("two")); !ok || err != nil {
		t.Error(ok, err)
	}
	if ok, _ := a.Swap("n.txt", "", []byte("three")); ok {
		t.Error("overwrote a file expected to be absent")
	}
	if _, err := a.Swap("../x", "", []byte("x")); err == nil {
		t.Error("traversal")
	}
	if ok, err := a.Swap("n.txt", sum([]byte("two")), nil); !ok || err != nil {
		t.Error(ok, err)
	}
}
