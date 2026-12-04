// SPDX-License-Identifier: GPL-3.0-or-later

package media

import "time"

// Cue is one sound request a host relays to its displays (docs/design/05-forwarding.md, "Media
// cues"): a CMCP Sound.* request after the core checked it, or a theme sound. It is posted to the
// head hub in the Cue class (never replayed, dropped when older than 2 s) and reaches only the
// displays that play sound.
type Cue struct {
	Session  string    `json:"session"`
	At       time.Time `json:"-"`
	Op       string    `json:"op"`              // play | stop | pause | update
	Event    string    `json:"event,omitempty"` // the game's sound event ("hull_hit"), or a theme sound
	ID       string    `json:"id,omitempty"`    // a sound id from a pack
	Category string    `json:"category,omitempty"`
	Pack     string    `json:"pack,omitempty"`
	SHA256   string    `json:"sha256,omitempty"`
	Volume   float64   `json:"volume,omitempty"`
	Loops    int       `json:"loops,omitempty"`
	Tag      string    `json:"tag,omitempty"`
}

// Cue ops.
const (
	OpPlay   = "play"
	OpStop   = "stop"
	OpPause  = "pause"
	OpUpdate = "update"
)
