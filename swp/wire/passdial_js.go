// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build js

package wire

import (
	"context"
	"net/url"

	"github.com/coder/websocket"
)

// DialRoots is nothing in a browser.
type DialRoots struct{}

// dial: a browser checks the certificate itself and connects only when it is valid for the name,
// and it does not say which certificate that was. The pairing is bound to the name and port.
func (DialRoots) dial(ctx context.Context, u *url.URL) (*websocket.Conn, func() (string, bool), error) {
	ws, _, err := websocket.Dial(ctx, u.String(), dialOptions(nil))
	return ws, func() (string, bool) { return "", true }, err
}
