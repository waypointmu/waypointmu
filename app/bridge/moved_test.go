// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An update on iOS moves the app's container: a package linked before it still runs after it.
func TestALinkedPackageFollowsAMovedContainer(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("WPMU_HOME", root)
	wd, _ := os.Getwd()
	t.Chdir(wd)
	apps := filepath.Join(root, "Containers", "Data", "Application")
	before := filepath.Join(apps, "11111111-2222-3333-4444-555555555555")
	after := filepath.Join(apps, "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE")
	k := &keychain{m: map[string]string{}}
	start := func(dir string) *Bridge {
		b, err := StartWith(Options{DataDir: filepath.Join(dir, "Library"), UserDir: filepath.Join(dir, "Documents"), Version: "test"}, k, &heard{})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := start(before)
	defer func() { b.Close() }()

	const id = "c/waypointmu/moved"
	pkg := filepath.Join(before, "Documents", "pkg")
	if err := os.MkdirAll(pkg, 0o700); err != nil {
		t.Fatal(err)
	}
	for n, s := range map[string]string{"mudpackage.json": `{"format":1,"id":"` + id + `","kind":"extension","version":"1.0.0","title":"t","scope":"global",
"targets":[{"platform":"waypointmu-client","versions":"*","sandbox":"enforced"}],"permissions":[{"name":"waypointmu-engine/ui:worlds","reason":"worlds"}],
"entries":[{"lang":"js","file":"main.js","priority":1}]}`, "main.js": `
export async function start() {
  if (!(await wpmu.perm.request("ui:worlds", "hear worlds"))) return;
  wpmu.worlds.fields.register({ id: "seen", label: "Seen", type: "text" });
}`} {
		if err := os.WriteFile(filepath.Join(pkg, n), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	say := func(l string) { call(t, b, "inputTyped", map[string]any{"session": "", "text": l}) }
	consent := func() {
		eventually(t, "a package question", func() bool { return len(b.svc.Engine().PendingPackageConsents()) > 0 })
		if err := b.svc.Engine().AnswerPackageConsent(b.svc.Engine().PendingPackageConsents()[0].ID, true); err != nil {
			t.Fatal(err)
		}
	}
	registered := func() bool {
		for _, q := range b.svc.Engine().PendingPermissions() {
			call(t, b, "answerPermission", map[string]any{"id": q.ID, "answer": "always"})
		}
		return strings.Contains(string(call(t, b, "worldFields", map[string]any{"world": ""})), id+".seen")
	}
	say("/package developer on")
	consent()
	say("/package link " + pkg)
	consent()
	say("/package -g -e " + id)
	eventually(t, "the package to run", registered)

	b.Close()
	t.Chdir(wd)
	if err := os.Rename(before, after); err != nil {
		t.Fatal(err)
	}
	b = start(after)
	eventually(t, "the package to run after the move", registered)
	left := ""
	_ = filepath.WalkDir(filepath.Join(after, "Library"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if data, err := os.ReadFile(p); err == nil && strings.Contains(string(data), "11111111-2222") && !strings.Contains(p, "history") {
				left += " " + p
			}
		}
		return nil
	})
	if left != "" {
		t.Errorf("files that still name the old folder:%s", left)
	}
}
