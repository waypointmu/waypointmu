// SPDX-License-Identifier: GPL-3.0-or-later

package js

// Host bridges: wpmu.media.play and stop, for a client whose player is its own (the browser page).
// The permission checks (media, and net for an address) happen here, in Go, before anything
// crosses. What the host receives is only typed data: an address or the bytes of a file of the
// package's own, a type, a volume, a flag. It is never given the package's identity or code.
// A client without a MediaHost answers "not available in this client", as before.
//
// The same shape serves wpmu.clipboard.set (Options.Clipboard) and wpmu.dialog.* (Options.Dialogs
// with the optional DialogDeliverer): their seams predate this file and are unchanged.

import "github.com/waypointmu/waypointmu/abi"

// MediaMaxFileBytes caps the bytes of a package's own file handed to the player.
const MediaMaxFileBytes = abi.MediaMaxFileBytes

// MediaRequest is one sound to play (abi/net.go).
type MediaRequest = abi.MediaRequest

// MediaHost plays sounds (abi/net.go).
type MediaHost = abi.MediaHost
