// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.ui.slot and wpmu.ui.bar are table entries (abi/slots.go); the checks of an entry's spec
// and the registry the front ends read are abi/slotspec. This file keeps the names the JS binding
// and its host have always used.

import "github.com/waypointmu/waypointmu/abi/slotspec"

// Limits of a slot entry.
const (
	MaxBarItems    = slotspec.MaxBarItems
	MaxSlotEntries = slotspec.MaxSlotEntries
	MaxBarLabel    = slotspec.MaxBarLabel
	MaxSlotLayout  = slotspec.MaxSlotLayout
	InputAbove     = slotspec.InputAbove
)

// The entry types a front end reads.
type (
	SlotItem   = slotspec.Item
	SlotNode   = slotspec.Node
	SlotEntry  = slotspec.Entry
	SlotSize   = slotspec.Size
	SlotLen    = slotspec.Len
	SlotCanvas = slotspec.Canvas
	SlotHit    = slotspec.Hit
)

// Slots lists the entries shown in the slots of world, by slot, order, package, id. Loop only.
func (rs *Runtimes) Slots(world string) []SlotEntry { return rs.slots.Slots(world) }

// RunSlot runs the callback of a button the player clicked (slotspec.Registry.Run). Only a front
// end calls it, on the loop, in the scope of a typed line (app/engine/slots.go).
func (rs *Runtimes) RunSlot(world, pkg, slot, entry, item string) error {
	return rs.slots.Run(world, pkg, slot, entry, item)
}
