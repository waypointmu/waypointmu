// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"fmt"
	"slices"
	"strings"
)

// Lists and notices name a package by its short name, the last segment of its id; the whole id is
// for its details, and for two listed packages whose short names are the same. Stored ids are
// never changed.

// ShortName is the last segment of a package id.
func ShortName(id string) string {
	return id[strings.LastIndex(id, "/")+1:]
}

// ShortNames maps each id of one list to what the list calls it.
func ShortNames(ids []string) map[string]string {
	seen := map[string]map[string]bool{}
	for _, id := range ids {
		k := strings.ToLower(ShortName(id))
		if seen[k] == nil {
			seen[k] = map[string]bool{}
		}
		seen[k][strings.ToLower(id)] = true
	}
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		if len(seen[strings.ToLower(ShortName(id))]) > 1 {
			out[id] = id
		} else {
			out[id] = ShortName(id)
		}
	}
	return out
}

// knownIDs are the packages a command in world can name.
func (c *Commands) knownIDs(world string) []string {
	var out []string
	for _, it := range c.m.LibraryItems() {
		out = append(out, it.ID)
	}
	if world != "" {
		for _, r := range c.m.List(world) {
			out = append(out, r.Name)
		}
	}
	if c.m.o.Extensions != nil {
		for _, x := range c.m.o.Extensions.Extensions(world) {
			out = append(out, x.ID)
		}
	}
	return out
}

// resolveName is the id the player meant by name in world: an id as it is, else the one package
// with that short name. When several have it, none is chosen and the error lists them. A name
// nothing has is returned as it is, for the command to say so.
func (c *Commands) resolveName(world, name string) (string, error) {
	ids := c.knownIDs(world)
	for _, id := range ids {
		if strings.EqualFold(id, name) {
			return name, nil
		}
	}
	var found []string
	for _, id := range ids {
		if strings.EqualFold(ShortName(id), name) && !slices.Contains(found, id) {
			found = append(found, id)
		}
	}
	switch len(found) {
	case 0:
		return name, nil
	case 1:
		return found[0], nil
	}
	slices.Sort(found)
	return "", fmt.Errorf("%q names more than one package: %s. Give the whole id", name, strings.Join(found, ", "))
}
