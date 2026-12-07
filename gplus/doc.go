// SPDX-License-Identifier: GPL-3.0-or-later

// Package gplus is the presentation of GMCP+ packages (SPEC.3.PACKAGE.md), front-end neutral:
// it loads a package's compiled files, follows the player's places to views, evaluates
// bindings, runs actions, keeps the player's choices, and hands a front end a Model to draw.
//
// An Engine serves one front end (its Caps) and holds one World per connection. A World's
// Model says what to draw and where the player's own output and input go (Model.Textport);
// the front end reports what the player does with Activate, Key and the arrangement calls.
// Client (client.go) wires an Engine to the GNext protocol and the package manager.
//
// Nothing here locks: every method runs on the engine loop.
package gplus
