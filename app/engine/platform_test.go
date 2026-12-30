// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"testing"

	"github.com/waypointmu/waypointmu/tfe"
)

// SEAM-APP-77: what the application declares, as scripts see it.
func TestPlatformDeclared(t *testing.T) {
	for _, c := range []struct{ variant, keyboard string }{{"", "1"}, {"mobile", "0"}} {
		e := &Engine{o: Options{Variant: c.variant}}
		p := e.platform()
		in := newPlatformInterp(p)
		// scripts written for the earlier wpmu_ names read the same values
		for _, prefix := range []string{"gtf_", "wpmu_"} {
			for name, want := range map[string]string{"own_editor": "1", "keyboard": c.keyboard, "has_charset_menu": "1"} {
				if got := in.Var(prefix + name); got != want {
					t.Errorf("%q: %s%s = %q, want %q", c.variant, prefix, name, got, want)
				}
			}
		}
		if got := in.Var("wpmu_dialogs"); got != "" {
			t.Errorf("%q: wpmu_dialogs = %q", c.variant, got)
		}
	}
}

type platformTestHost struct{}

func (platformTestHost) Echo(string)              {}
func (platformTestHost) Send(string, string) bool { return false }

func newPlatformInterp(p tfe.Platform) *tfe.Interp {
	return tfe.New(platformTestHost{}, tfe.WithPlatform(p))
}
