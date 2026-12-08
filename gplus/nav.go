// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

// atPlaces is the views of p that the places the player has now route, chrome apart: all that Nav
// lists and show reaches (SPEC.3 3.2.20). Several routes of one place are the functions of what
// the player is at; a route that names the place's id replaces those that name only its kind.
func (w *World) atPlaces(p *pack) map[string]bool {
	out := map[string]bool{}
	for _, pl := range w.places {
		named := map[string]bool{} // regions with a route for this very id
		for _, r := range p.set.GMCP.Routes {
			if r.Kind == pl.Kind && r.ID != "" && r.ID == pl.ID {
				named[r.Region] = true
			}
		}
		for _, r := range p.set.GMCP.Routes {
			if r.Region != RegionChrome && r.Kind == pl.Kind && (r.ID == pl.ID && r.ID != "" || r.ID == "" && !named[r.Region]) {
				out[r.View] = true
			}
		}
	}
	return out
}
