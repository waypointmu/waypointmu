// SPDX-License-Identifier: GPL-3.0-or-later

package abi

// What an event carries between scripts (events.raise, pkg.raise): data both languages have. A binder converts its
// values to nil, bool, float64, string, []any, map[string]any and NumberKeyed; every listener gets its own copy.

import (
	"encoding/json"
	"errors"
	"fmt"
)

// EmptyTable is an empty Lua table that says neither what it is: JavaScript gets [] (a script that reads a list
// calls length and forEach), and a Lua listener an empty table.
type EmptyTable struct{}

// MarshalJSON implements json.Marshaler.
func (EmptyTable) MarshalJSON() ([]byte, error) { return []byte("[]"), nil }

// MaxEventDepth is how deeply event data may nest.
const MaxEventDepth = 128

// NumberKeyed is a map that had number keys in Lua: JavaScript gets an object with them as text, a Lua listener gets
// the numbers back.
type NumberKeyed struct {
	M       map[string]any
	Numbers map[string]float64 // the keys of M that are numbers
}

// MarshalJSON implements json.Marshaler: the map, its keys as text.
func (n NumberKeyed) MarshalJSON() ([]byte, error) { return json.Marshal(n.M) }

// eventArgs checks what a script raises. A function cannot cross to the other language, so it is left out as
// JSON.stringify leaves it out: nil in a list, no member in a map.
func eventArgs(args []any) ([]any, error) {
	out := make([]any, len(args))
	for i, v := range args {
		x, err := eventData(v, 0)
		if err != nil {
			return nil, err
		}
		out[i] = x
	}
	return out, nil
}

func eventData(v any, depth int) (any, error) {
	if depth > MaxEventDepth {
		return nil, fmt.Errorf("the data is nested more than %d deep", MaxEventDepth)
	}
	switch x := v.(type) {
	case Func:
		return nil, nil
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			y, err := eventData(e, depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = y
		}
		return out, nil
	case map[string]any:
		return eventMap(x, depth)
	case NumberKeyed:
		m, err := eventMap(x.M, depth)
		return NumberKeyed{M: m, Numbers: x.Numbers}, err
	}
	return v, nil
}

func eventMap(x map[string]any, depth int) (map[string]any, error) {
	out := make(map[string]any, len(x))
	for k, e := range x {
		if _, fn := e.(Func); fn {
			continue
		}
		y, err := eventData(e, depth+1)
		if err != nil {
			return nil, err
		}
		out[k] = y
	}
	return out, nil
}

// errNotPackage is pkg.on and pkg.raise from a script that is no package.
var errNotPackage = errors.New("wpmu.pkg.on and wpmu.pkg.raise are for packages: this script is not one")

// channelOf is the caller's package-private event channel.
func channelOf(c Ctx) (EventBus, *Channel, error) {
	h := c.Hosts()
	if h.Events == nil {
		return nil, nil, errors.New("events are not available")
	}
	if h.Channel == nil {
		return nil, nil, errNotPackage
	}
	ch, err := h.Channel()
	return h.Events, ch, err
}
