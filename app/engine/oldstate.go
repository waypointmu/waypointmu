// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// oldstate.go: the part of a replay that says how things stand, to be given to listeners once it is
// all in. A snapshot (the room, the list of a container) replaces the one before it and the changes
// made to it; a change to a list (an item added, a player gone) is kept after its snapshot, in
// order, so that a listener ends where a live one would have; and messages that may carry only what
// changed (Char.Status) are put together.

import (
	"encoding/json"
	"slices"
	"strings"
)

// stateMessages are the GMCP messages that say how things stand, as against those that say
// something happened.
var stateMessages = map[string]bool{
	"char.name": true, "char.vitals": true, "char.status": true, "char.statusvars": true,
	"char.stats": true, "char.maxstats": true, "char.base": true, "char.worth": true,
	"char.items.list": true, "char.group": true, "group": true,
	"room.info": true, "room.players": true, "room.map": true,
	"comm.channel.list": true, "comm.channel.players": true,
}

// stateChanges are the messages that change a list a state message gave.
var stateChanges = map[string]string{
	"char.items.add": "char.items.list", "char.items.remove": "char.items.list", "char.items.update": "char.items.list",
	"room.addplayer": "room.players", "room.removeplayer": "room.players",
}

// partialMessages may send only the fields that changed.
var partialMessages = map[string]bool{
	"char.name": true, "char.vitals": true, "char.status": true, "char.statusvars": true,
	"char.stats": true, "char.maxstats": true, "char.base": true, "char.worth": true,
}

// isStateMessage reports whether name says or changes how things stand.
func isStateMessage(name string) bool {
	low := strings.ToLower(name)
	return stateMessages[low] || stateChanges[low] != ""
}

// oldMessage is one message of the state to be given.
type oldMessage struct {
	name, raw string
	key       string // the snapshot it is, or changes
}

// foldState takes a replayed message into the state to be given.
func foldState(list []oldMessage, name, raw string) []oldMessage {
	if !isStateMessage(name) {
		return list
	}
	low := strings.ToLower(name)
	base, change := stateChanges[low]
	if !change {
		base = low
	}
	if strings.HasPrefix(low, "char.items.") { // a list for each place: the inventory, the room, a bag
		var at struct {
			Location any `json:"location"`
		}
		_ = json.Unmarshal([]byte(raw), &at)
		b, _ := json.Marshal(at.Location)
		base += " " + string(b)
	}
	if change {
		if len(list) >= batchMost {
			list = slices.Delete(list, 0, 1)
		}
		return append(list, oldMessage{name, raw, base})
	}
	if partialMessages[low] {
		if i := slices.IndexFunc(list, func(m oldMessage) bool { return m.key == base }); i >= 0 {
			raw = mergeObjects(list[i].raw, raw)
		}
	}
	list = slices.DeleteFunc(list, func(m oldMessage) bool { return m.key == base })
	return append(list, oldMessage{name, raw, base})
}

// mergeObjects is old with the fields of new over it; new as it is when either is not an object.
func mergeObjects(old, new string) string {
	var a, b map[string]json.RawMessage
	if json.Unmarshal([]byte(old), &a) != nil || json.Unmarshal([]byte(new), &b) != nil || a == nil {
		return new
	}
	for k, v := range b {
		a[k] = v
	}
	out, err := json.Marshal(a)
	if err != nil {
		return new
	}
	return string(out)
}
