// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package app is the application layer of the graphical WaypointMU clients: what sits between a UI
// and the engine packages. It has no window toolkit in it, so the desktop app, the phone apps and
// anything else with a UI share it.
//
//   - app/engine: sessions, output, history, packages, widgets, scripts, permissions
//   - app/config: worlds and settings on disk
//   - app/themes: the player's theme files
//
// It was waypointmu-client/internal/{engine,config,themes}; its history up to the move is in that
// repository.
package app
