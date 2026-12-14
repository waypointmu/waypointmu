// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package mpkg

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

// loopbackClient reaches only this computer, whatever a name resolves to, and follows nothing.
func loopbackClient() *http.Client {
	dialer := net.Dialer{Timeout: 10 * time.Second}
	return &http.Client{
		Timeout:       time.Minute,
		CheckRedirect: noRedirect,
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true,
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				c, err := dialer.DialContext(ctx, network, address)
				if err != nil {
					return nil, err
				}
				if a, ok := c.RemoteAddr().(*net.TCPAddr); !ok || !a.IP.IsLoopback() {
					c.Close()
					return nil, errors.New("not an address of this computer")
				}
				return c, nil
			}},
	}
}
