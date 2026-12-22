// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build !js

package wire

import (
	"net/http"

	"github.com/coder/websocket"
)

// dialOptions makes the websocket dial use the TLS rules in hc.
func dialOptions(hc *http.Client) *websocket.DialOptions {
	return &websocket.DialOptions{HTTPClient: hc}
}
