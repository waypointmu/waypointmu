package boot

import (
	"testing"

	"github.com/waypointmu/waypointmu/pkg"
)

type liveHost struct{ Host }

func (liveHost) UsedNow(id string) bool { return id == "help" }

func TestUpdatedNote(t *testing.T) {
	up := func(ids ...string) (out []pkg.Missing) {
		for _, id := range ids {
			out = append(out, pkg.Missing{Need: pkg.Need{ID: id}})
		}
		return out
	}
	const later, now = "% The new versions are used from the next start.", "% The new versions are in use now."
	live, plain := &Boot{h: liveHost{}}, &Boot{}
	for name, got := range map[string][2]string{
		"help":            {live.updatedNote(up("help")), now},
		"help and tf-lib": {live.updatedNote(up("help", "tf-lib")), later},
		"a host without":  {plain.updatedNote(up("help")), later},
	} {
		if got[0] != got[1] {
			t.Errorf("%s: %q, want %q", name, got[0], got[1])
		}
	}
}
