// SPDX-License-Identifier: GPL-3.0-or-later

package remotecontrol

import "golang.org/x/sys/unix"

func peerCred(fd int) (int, error) {
	c, err := unix.GetsockoptXucred(fd, 0 /* SOL_LOCAL */, unix.LOCAL_PEERCRED)
	if err != nil {
		return -1, err
	}
	return int(c.Uid), nil
}
