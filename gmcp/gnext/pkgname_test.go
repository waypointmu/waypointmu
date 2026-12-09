package gnext

import "testing"

// SPEC.2 section 2.1.2 (ADR 0008): TitleCase, with GNext as the one exception, first segment only.
func TestPackageNames(t *testing.T) {
	for name, want := range map[string]bool{
		"Char.Vitals": true, "GNext": true, "GNext.Sound": true, "Trekbb.Event.Newpost": true,
		"TrekBB.Event": false, "Space.GNext": false, "Gnext.Core": true, "GNextra": false, "char.vitals": false,
	} {
		if got := validPkg(name); got != want {
			t.Errorf("validPkg(%q) = %v, want %v", name, got, want)
		}
	}
}
