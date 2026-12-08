// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"slices"
	"strconv"

	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/gmcp/gnext/mux"
)

// RelayCaps is what a rendering client of a relayed world tells the relay's mux: what GNextOptions
// would announce on a direct connection. o is the same options the client's gnext.Client was made
// with; extra names further features it claims ("GNext.Sound 1").
func RelayCaps(caps Caps, o gnext.Options, extra ...string) mux.Caps {
	o = GNextOptions(caps, o)
	features := []string{gnext.Marker + " " + strconv.Itoa(gnext.Revision), "GNext.Cmd 1", "GNext.Subscribe 1", "GNext.Layout 1", "GNext.Package 1"}
	if o.Integrity {
		features = append(features, "GNext.Integrity 1")
	}
	return mux.Caps{Classes: slices.Clone(o.Classes), Widgets: slices.Clone(o.Widgets), MaxBody: o.MaxBody,
		Features: append(features, extra...)}
}
