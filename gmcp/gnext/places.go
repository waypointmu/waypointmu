// SPDX-License-Identifier: GPL-3.0-or-later

package gnext

import "encoding/json"

// Place is one entry of the places list of Player.Place (SPEC.2 section 2.3.5). The kind is the
// game's own name for the kind of place; the specification defines no kinds.
type Place struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
	Ship  string `json:"ship,omitempty"`
	Theme string `json:"theme,omitempty"`
}

// Places returns the current places of a session. Player.Place is a data package: it is subscribed
// with Subscribe like any other, and each change arrives as a patch that replaces the whole places
// list. ok is false when no Player.Place document is held (not subscribed, or no snapshot yet). An
// empty list is valid: the player is in no place with a screen.
func (c *Client) Places(session string) (places []Place, ok bool) {
	v, held := c.Doc(session, PlacePkg)
	if !held {
		return nil, false
	}
	obj, isObj := v.(map[string]any)
	if !isObj {
		return nil, false
	}
	list, has := obj["places"]
	if !has || list == nil {
		return []Place{}, true
	}
	b, err := json.Marshal(list)
	if err != nil {
		return nil, false
	}
	var out []Place
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, false
	}
	if out == nil {
		out = []Place{}
	}
	return out, true
}
