// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"slices"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

// ADR 0011: GNext is the whole standard. A relayed display lists GNext (and integrity when it has
// it), never the parts, and names the parts it lacks.
func TestRelayCapsAnnounceTheWholeStandardAndNameWhatIsLacking(t *testing.T) {
	c := RelayCaps(guiCaps, gnext.Options{Integrity: true, MaxBody: 1000})
	if !slices.Equal(c.Features, []string{"GNext 1", "GNext.Integrity 1"}) {
		t.Fatalf("features %q", c.Features)
	}
	// layouts and packages are built in; windows and upload are not; sound only when the client says so
	if want := []string{"GNext.Package.Upload", "GNext.Frame", "GNext.Sound"}; !slices.Equal(c.Unsupported, want) {
		t.Fatalf("unsupported %q, want %q", c.Unsupported, want)
	}
	c = RelayCaps(guiCaps, gnext.Options{Sound: true})
	if !slices.Equal(c.Features, []string{"GNext 1"}) || slices.Contains(c.Unsupported, "GNext.Sound") {
		t.Fatalf("%q %q", c.Features, c.Unsupported)
	}
	framed := guiCaps
	framed.Features = append(slices.Clone(BaseFeatures), "frames")
	if c := RelayCaps(framed, gnext.Options{}); slices.Contains(c.Unsupported, "GNext.Frame") {
		t.Fatalf("a client that claims frames named them unsupported: %q", c.Unsupported)
	}
}
