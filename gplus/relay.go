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
// with. GNext is the whole standard (SPEC.2 2.2.1): the parts the client lacks are named in
// Unsupported, as GNext.Core.Client would.
func RelayCaps(caps Caps, o gnext.Options) mux.Caps {
	o = GNextOptions(caps, o)
	features := []string{gnext.Marker + " " + strconv.Itoa(gnext.Revision)}
	if o.Integrity {
		features = append(features, "GNext.Integrity 1")
	}
	return mux.Caps{Classes: slices.Clone(o.Classes), Widgets: slices.Clone(o.Widgets), MaxBody: o.MaxBody,
		Features: features, Unsupported: o.UnsupportedParts()}
}
