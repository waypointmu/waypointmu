// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"bytes"
	"runtime"
	"strconv"
)

// goid returns the calling goroutine's runtime number ("goroutine N [...").
func goid() uint64 {
	var buf [64]byte
	b := buf[:runtime.Stack(buf[:], false)]
	b = bytes.TrimPrefix(b, []byte("goroutine "))
	if i := bytes.IndexByte(b, ' '); i > 0 {
		b = b[:i]
	}
	n, _ := strconv.ParseUint(string(b), 10, 64)
	return n
}
