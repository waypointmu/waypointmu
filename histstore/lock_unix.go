// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin || linux || freebsd || netbsd || openbsd || dragonfly

package histstore

import (
	"errors"
	"os"
	"syscall"
)

type fileLock struct{ f *os.File }

// lockFile takes flock(LOCK_EX|LOCK_NB) on path: the lock goes with the process (a crash or an
// exec frees it) and also conflicts between two opens inside one process.
func lockFile(path string) (*fileLock, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, ErrInUse
		}
		return nil, err
	}
	_ = f.Truncate(0)
	_, _ = f.WriteAt(pidBytes(), 0)
	return &fileLock{f}, nil
}

func (l *fileLock) Close() error {
	syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	return l.f.Close()
}
