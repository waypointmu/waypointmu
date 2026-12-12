// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin || linux || freebsd

package remotecontrol

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// socketSupported: the server can listen on a Unix socket in the user's own folder.
const socketSupported = true

// listenSocket makes the server's socket: in a folder only this user can use (0700, owned by the
// user), the socket itself 0600, and every connection checked to come from this user's own
// process. A leftover socket nobody answers on is replaced; one that answers means another
// window of this program has it.
func listenSocket(path string) (net.Listener, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	st, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !st.IsDir() || !ok || int(sys.Uid) != os.Getuid() {
		return nil, fmt.Errorf("%s is not a folder of this user's", dir)
	}
	if st.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return nil, err
		}
	}
	if len(path) > 103 {
		return nil, fmt.Errorf("the path %s is too long for a Unix socket", path)
	}
	if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
		c.Close()
		return nil, errAlreadyListening
	}
	_ = os.Remove(path)
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return nil, err
	}
	return &peerListener{UnixListener: l}, nil
}

var errAlreadyListening = errors.New("another window of this program already has the socket")

// peerListener accepts only connections whose process is this user's.
type peerListener struct {
	*net.UnixListener
	uid int // the user that may connect; 0 means this process's own (tests set another)
}

func (p *peerListener) want() int {
	if p.uid != 0 {
		return p.uid
	}
	return os.Getuid()
}

func (p *peerListener) Accept() (net.Conn, error) {
	for {
		c, err := p.UnixListener.AcceptUnix()
		if err != nil {
			return nil, err
		}
		uid, err := peerUID(c)
		if err != nil || uid != p.want() {
			c.Close()
			continue
		}
		return c, nil
	}
}

func peerUID(c *net.UnixConn) (int, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return -1, err
	}
	uid := -1
	var cerr error
	if err := raw.Control(func(fd uintptr) { uid, cerr = peerCred(int(fd)) }); err != nil {
		return -1, err
	}
	return uid, cerr
}

func dialSocket(path string) (net.Conn, error) { return net.DialTimeout("unix", path, 3*time.Second) }
