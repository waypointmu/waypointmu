// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package histstore

import "syscall"

type fileLock struct{ h syscall.Handle }

// lockFile opens path with no sharing: a second open fails with a sharing violation, and the
// handle closes with the process.
func lockFile(path string) (*fileLock, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		if err == syscall.Errno(32) /* ERROR_SHARING_VIOLATION */ || err == syscall.ERROR_ACCESS_DENIED {
			return nil, ErrInUse
		}
		return nil, err
	}
	return &fileLock{h}, nil
}

func (l *fileLock) Close() error { return syscall.CloseHandle(l.h) }
