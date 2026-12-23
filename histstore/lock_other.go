// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js && !windows && !darwin && !linux && !freebsd && !netbsd && !openbsd && !dragonfly

package histstore

import (
	"os"
	"sync"
)

// Platforms without flock: a lock file that exists is a held lock (O_EXCL), removed on Close. A
// crash leaves a stale file the person must delete; the platforms that land here are not ones the
// product ships on.
type fileLock struct {
	path string
	once sync.Once
}

func lockFile(path string) (*fileLock, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return nil, ErrInUse
		}
		return nil, err
	}
	f.Write(pidBytes())
	f.Close()
	return &fileLock{path: path}, nil
}

func (l *fileLock) Close() error {
	l.once.Do(func() { os.Remove(l.path) })
	return nil
}
