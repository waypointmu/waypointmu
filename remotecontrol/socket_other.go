// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !(darwin || linux || freebsd)

package remotecontrol

import (
	"errors"
	"net"
)

const socketSupported = false

var errAlreadyListening = errors.New("another window of this program already has the socket")

func listenSocket(string) (net.Listener, error) {
	return nil, errors.New("sockets are not used on this system")
}

func dialSocket(string) (net.Conn, error) {
	return nil, errors.New("sockets are not used on this system")
}
