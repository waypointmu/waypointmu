// SPDX-License-Identifier: GPL-3.0-or-later

//go:build wpmu_speech && darwin && cgo

package native

import (
	"github.com/itsnotyoutoday/waypointmu/speech"
	"github.com/itsnotyoutoday/waypointmu/speech/apple"
)

// Compiled reports whether this build has the wpmu_speech tag.
const Compiled = true

// Backend is Apple Speech (on-device SFSpeechRecognizer).
func Backend() (speech.Backend, string) { return apple.New(), "" }
