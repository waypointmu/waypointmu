// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package wire

// msgs_worlds.go: a relay's world book over ext.head, feature "worlds" (docs/design/27, "Relay
// world edits over ext.head"). One source of truth on the relay: every display reads it
// (worlds.list) and hears every change (worlds.changed), whoever made it (the relay's own
// terminal, a script, another display); an admin display may ask for edits (worlds.put,
// worlds.rename, worlds.delete), which the relay applies as its own terminal would and then
// broadcasts. These sit next to tf-squatterd's world.* messages (msgs_tf.go), which they extend:
// a world carries its group and game type, and its connected session.

import "github.com/waypointmu/waypointmu/swp/proto"

// The messages.
const (
	TWorldsList    = "worlds.list"    // display -> relay, with id: answered worlds.res {list}
	TWorldsPut     = "worlds.put"     // display -> relay, with id, admin: add or change a world
	TWorldsRename  = "worlds.rename"  // display -> relay, with id, admin: rename a world
	TWorldsDelete  = "worlds.delete"  // display -> relay, with id, admin: delete a world
	TWorldsRes     = "worlds.res"     // relay -> the display that asked (reqId)
	TWorldsChanged = "worlds.changed" // relay -> every display: a world was added, changed, renamed or deleted
)

// Error codes of world edits, besides proto.ErrForbidden (not an admin), proto.ErrBusy (deleting a
// connected world) and proto.ErrBadRequest. They are tf-squatterd's (and gtf's) codes.
const (
	ErrWorldConflict = "conflict"  // baseRev is stale; the error's data is {"current": RelayWorld|null}
	ErrWorldNotFound = "not_found" // no such world
	ErrWorldExists   = "exists"    // a world of that name exists (rename, or put without baseRev)
)

// World change operations (WorldsChange.Op).
const (
	WorldsOpPut    = "put"
	WorldsOpDelete = "delete"
	WorldsOpRename = "rename"
	// WorldsOpReset is never sent: a Link delivers it after a resync or a reconnect, when changes
	// may have been missed, so the display lists the worlds again.
	WorldsOpReset = "reset"
)

// RelayWorld is one world of a relay's book: TinyFugue's record (never the password: PassSet
// says whether one is stored; Rev is the record's revision, the base of an edit), with the
// settings that travel beside it as world settings (/worldset group, game_type) and the session
// the world is connected as on the relay, if it is.
type RelayWorld struct {
	proto.TFWorld
	// ID is the holder's own record id (feature "worldids" of ext.head); omitted for a holder or a
	// display that did not agree it.
	ID       string `json:"id,omitempty"`
	Group    string `json:"group,omitempty"`
	GameType string `json:"gameType,omitempty"`
	Session  string `json:"session,omitempty"` // the relay's session id while connected ("" when not)
}

// WorldsList is the relay's book.
type WorldsList struct {
	Worlds []RelayWorld `json:"worlds"`
	// Groups are the relay's groups in its order, empty ones included (a world's Group names one).
	Groups []string `json:"groups,omitempty"`
	// Rev is the book's revision: every change counts it up by one, so a display that sees a
	// worlds.changed whose Rev is not one more than what it holds lists again.
	Rev uint64 `json:"rev"`
	// Role is the asking device's link role (viewer, operator, admin): only admin may edit.
	Role string `json:"role,omitempty"`
}

// WorldsChange is one change to the book, as every display hears it (worlds.changed) and as the
// answer to the edit that made it.
type WorldsChange struct {
	Op      string      `json:"op"`                // WorldsOpPut, WorldsOpDelete, WorldsOpRename
	Name    string      `json:"name"`              // the world (its new name after a rename)
	ID      string      `json:"id,omitempty"`      // the record's id (feature "worldids")
	OldName string      `json:"oldName,omitempty"` // rename: the name it had
	World   *RelayWorld `json:"world,omitempty"`   // put and rename: the record after the change
	Created bool        `json:"created,omitempty"` // put: the world is new
	Rev     uint64      `json:"rev"`               // the book's revision after the change
	Author  string      `json:"author,omitempty"`  // the device that made it, "local" for the relay itself
}

// WorldsPutReq is worlds.put: create the world (BaseRev 0) or replace every field of the one
// whose current Rev is BaseRev. The password is write-only: kept unless Password is set or
// ClearPassword. A macro file (MFile) cannot be set from a display. Save also writes the relay's
// world file (it is written anyway when the relay saves world edits, squatter_world_save).
type WorldsPutReq struct {
	World         RelayWorld `json:"world"`
	BaseRev       uint64     `json:"baseRev"`
	Password      string     `json:"password,omitempty"`
	ClearPassword bool       `json:"clearPassword,omitempty"`
	Save          bool       `json:"save,omitempty"`
}

// WorldsRenameReq is worlds.rename: a live rename (a connected world keeps its connection).
type WorldsRenameReq struct {
	// ID addresses the record by its id when set (feature "worldids"; wins over Name, which stays
	// for relays that do not announce ids). Its member is "worldId" because "id" on a request is
	// the request id of the frame.
	ID      string `json:"worldId,omitempty"`
	Name    string `json:"name"`
	NewName string `json:"newName"`
	BaseRev uint64 `json:"baseRev"`
	Save    bool   `json:"save,omitempty"`
}

// WorldsDeleteReq is worlds.delete; a connected world is refused (proto.ErrBusy).
type WorldsDeleteReq struct {
	ID      string `json:"worldId,omitempty"` // as WorldsRenameReq.ID
	Name    string `json:"name"`
	BaseRev uint64 `json:"baseRev"`
	Save    bool   `json:"save,omitempty"`
}

// WorldsRes is the answer to worlds.list (List) or to an edit (Change, and whether the world file
// was written).
type WorldsRes struct {
	List      *WorldsList   `json:"list,omitempty"`
	Change    *WorldsChange `json:"change,omitempty"`
	Saved     bool          `json:"saved,omitempty"`
	SaveError string        `json:"saveError,omitempty"` // why the world file was not written (short, no paths)
}

// WorldsResMsg is worlds.res on the wire.
type WorldsResMsg struct {
	V     int    `json:"v"`
	T     string `json:"t"`
	ReqID string `json:"reqId,omitempty"`
	WorldsRes
}

// WorldsChangedMsg is worlds.changed on the wire.
type WorldsChangedMsg struct {
	V int    `json:"v"`
	T string `json:"t"`
	WorldsChange
}

// WorldConflictData is the data of an ErrWorldConflict error: the world as it is now (nil when it
// no longer exists).
type WorldConflictData struct {
	Current *RelayWorld `json:"current"`
}
