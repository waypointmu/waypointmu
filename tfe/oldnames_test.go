// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package tfe

import "testing"

type oldNamesHost struct{}

func (oldNamesHost) Echo(string)              {}
func (oldNamesHost) Send(string, string) bool { return false }

// Scripts written for the earlier wpmu_ names go on working.
func TestOldNames(t *testing.T) {
	in := New(oldNamesHost{}, WithPlatform(Platform{Kind: "web", OS: "js"}))
	if got := in.Var("wpmu_platform"); got != "web" {
		t.Errorf("wpmu_platform = %q", got)
	}
	if got := in.Var("wpmu_dialogs"); got != "" {
		t.Errorf("wpmu_dialogs = %q, want it unset until the application lists its windows", got)
	}
	if err := in.EnableHookEvents("GTF_BOOT_DONE"); err != nil {
		t.Fatal(err)
	}
	in.Exec(`/def -hWPMU_BOOT_DONE ready = /set ready=1`)
	in.FireHookArgs("GTF_BOOT_DONE")
	if got := in.Var("ready"); got != "1" {
		t.Errorf("a WPMU_BOOT_DONE hook did not run: ready = %q", got)
	}
}
