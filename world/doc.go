// SPDX-License-Identifier: GPL-3.0-or-later

// Package world is the world model behind worlds.json and TF world files (docs/design/03-go-client-api.md,
// "world"). A Book holds every world; with a Backend (lang/tf.WorldBackend over gtfparser) it drives and
// follows TF's own world database, so /addworld, /loadworld and /saveworld keep TF's semantics and file
// format. Fields TF has no slot for, and per-world overrides such as script limits, are /worldset lines
// in ~/.wpmu/worldsets.tf (Set, SaveSettings, LoadSettings). worlds.json is read and written in
// squatClient's layout, byte for byte, keeping keys this version does not know.
package world
