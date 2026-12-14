// SPDX-License-Identifier: GPL-3.0-or-later

//go:build js

package mpkg

import (
	"net/http"
	"time"
)

// loopbackClient is the browser's own fetch: a page cannot choose the address dialed. The caller
// has already checked that the URL names this computer (loopbackHTTP). A custom Transport dialer
// would switch fetch off, so there is none.
func loopbackClient() *http.Client {
	return &http.Client{Timeout: time.Minute, CheckRedirect: noRedirect}
}
