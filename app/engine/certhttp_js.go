// SPDX-License-Identifier: GPL-3.0-or-later

//go:build js

package engine

// A browser checks certificates itself.

import (
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/net/certpin"
)

type webTransport = struct{}

func (e *Engine) webClient(time.Duration) fetch.HTTPClient { return e.o.HTTP }

func (e *Engine) packageHTTP() gmcpkg.HTTPOptions { return gmcpkg.HTTPOptions{} }

func (e *Engine) packageCertificates() *certpin.Store { return nil }
