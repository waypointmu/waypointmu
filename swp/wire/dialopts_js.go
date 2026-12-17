// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build js

package wire

import (
	"net/http"

	"github.com/coder/websocket"
)

// dialOptions: a browser makes its own TLS and websocket handshake, so there is nothing to give it.
func dialOptions(*http.Client) *websocket.DialOptions { return &websocket.DialOptions{} }
