// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package wire

import (
	"encoding/json"

	"github.com/waypointmu/waypointmu/swp/proto"
)

// TFSP extension messages (kind "tf-squatterd").
const TWorldList = "world.list"

// Features advertised by kind "tf-squatterd".
const (
	FeatureTF     = "tf"
	FeatureWorlds = "worlds"
)

// The input and automation values of a session's proto.TFInfo.
const (
	ModeTF   = "tf"
	ModeBoth = "both"
)

// WorldListMsg is world.list (request has no fields; reply carries Worlds).
type WorldListMsg struct {
	V      int             `json:"v"`
	T      string          `json:"t"`
	ID     string          `json:"id,omitempty"`
	ReqID  string          `json:"reqId,omitempty"`
	Worlds []proto.TFWorld `json:"worlds"`
}

// More kind "tf-squatterd" messages: editing worlds, GMCP and remote commands.
const (
	TWorldPut     = "world.put"
	TWorldDelete  = "world.delete"
	TWorldRename  = "world.rename"
	TWorldChanged = "world.changed"
	TGmcpSend     = "gmcp.send"
	TExec         = "tf.exec"
	TExecResult   = "tf.exec.result"
)

// Features advertised by kind "tf-squatterd" when the server supports them.
const (
	FeatureWorldEdit = "worldedit"
	FeatureGmcp      = "gmcp"
	FeatureExec      = "tfexec" // remote commands are switched on in the server
)

// WorldPutReq is world.put: create the world if Name is new, otherwise replace
// every field of the existing record. The password is write-only: it is kept
// unless Password is non-empty (set) or ClearPassword is true. MFile (a macro
// file loaded on connect, i.e. code) is only honoured for admins and
// only when SetMFile is true; otherwise the stored one is kept.
type WorldPutReq struct {
	ID            string        `json:"id,omitempty"`
	World         proto.TFWorld `json:"world"`
	Password      string        `json:"password,omitempty"`
	ClearPassword bool          `json:"clearPassword,omitempty"`
	SetMFile      bool          `json:"setMfile,omitempty"`
	Save          bool          `json:"save,omitempty"` // also run /saveworld
}

// WorldDeleteReq is world.delete (refused while the world is connected).
type WorldDeleteReq struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
}

// WorldRenameReq is world.rename: give a world record a new name (its other fields,
// password and macros stay). It works while the world is connected.
type WorldRenameReq struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name"`
	NewName string `json:"newName"`
	Save    bool   `json:"save,omitempty"` // also run /saveworld
}

// WorldChangedMsg is sent to every client after a world was created, edited or
// deleted through the bridge. Clients re-list to see the record.
type WorldChangedMsg struct {
	V       int    `json:"v"`
	T       string `json:"t"`
	ReqID   string `json:"reqId,omitempty"`
	Name    string `json:"name"`
	Deleted bool   `json:"deleted,omitempty"`
	Created bool   `json:"created,omitempty"`
	// OldName is set when the world was renamed (Name is the new name).
	OldName string `json:"oldName,omitempty"`
	// gtf extension (docs/SWP-GTF.md, feature "worlds"), all optional: the kind of change
	// ("put", "delete", "rename"), the record after it, its revision and who made the change.
	Op     string         `json:"op,omitempty"`
	Rev    uint64         `json:"rev,omitempty"`
	Author string         `json:"author,omitempty"`
	World  *proto.TFWorld `json:"world,omitempty"`
}

// GmcpSendReq is gmcp.send: Package plus optional JSON Data, sent to the game.
type GmcpSendReq struct {
	ID      string          `json:"id,omitempty"`
	Session string          `json:"session"`
	Package string          `json:"package"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// ExecReq is tf.exec: run a command line (it must start with "/").
// Admin only, and only when the server has remote commands on.
type ExecReq struct {
	ID   string `json:"id,omitempty"`
	Line string `json:"line"`
}

// ExecResultMsg is the reply to tf.exec: what the command printed.
type ExecResultMsg struct {
	V     int      `json:"v"`
	T     string   `json:"t"`
	ReqID string   `json:"reqId,omitempty"`
	OK    bool     `json:"ok"`
	Out   []string `json:"out"`
}

// State snapshots: the latest value of every GMCP package and MSDP variable of
// a session, so a client that attaches late (or with a short backlog) shows
// gauges and panels correctly at once.
const (
	TStateGet    = "state.get"
	TState       = "state"
	FeatureState = "state"
)

// StateGetReq is state.get.
type StateGetReq struct {
	ID      string `json:"id,omitempty"`
	Session string `json:"session"`
}

// StateMsg is sent after every attach (when the session has any data) and as
// the reply to state.get. AsOf is the session's last sequence number when it
// was taken: entries with a higher seq are newer than the snapshot.
type StateMsg struct {
	V       int                        `json:"v"`
	T       string                     `json:"t"`
	ReqID   string                     `json:"reqId,omitempty"`
	Session string                     `json:"session"`
	AsOf    uint64                     `json:"asOf"`
	Gmcp    map[string]json.RawMessage `json:"gmcp"` // package -> latest data
	Msdp    map[string]any             `json:"msdp"` // variable -> latest value
}

// MSDP (kind "tf-squatterd").
const (
	TMsdpSend   = "msdp.send"
	FeatureMsdp = "msdp"
)

// MsdpSendReq is msdp.send: variables to send to the game, e.g.
// {"LIST":"COMMANDS"} or {"REPORT":["HEALTH","MANA"]}. Values are strings,
// arrays and objects (tables); numbers and booleans are sent as text.
type MsdpSendReq struct {
	ID      string         `json:"id,omitempty"`
	Session string         `json:"session"`
	Vars    map[string]any `json:"vars"`
}
