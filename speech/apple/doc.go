// SPDX-License-Identifier: GPL-3.0-or-later

// Package apple is the macOS speech-to-text backend: SFSpeechRecognizer with on-device
// recognition required, audio from AVAudioEngine, vocabulary as contextualStrings
// (docs/design/18-input-emoji-speech.md, B3). It is compiled only with the build tag wpmu_speech on
// darwin with cgo; otherwise this package is empty.
//
// The process must be an app bundle whose Info.plist carries NSMicrophoneUsageDescription and
// NSSpeechRecognitionUsageDescription (the WaypointMU Client's does): macOS asks the person once,
// and a binary run from a terminal is refused rather than asked on the terminal's behalf.
package apple
