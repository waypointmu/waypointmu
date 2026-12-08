// SPDX-License-Identifier: GPL-3.0-or-later

package mudart

import (
	"crypto/sha256"
	"slices"
	"sync"
)

// A drawing is read once however often it is composed: reading a large one costs far more than a
// frame of it. A Doc is not changed by use, so callers share it.
const (
	cachedDocs  = 32
	cachedBytes = 16 << 20 // of their sources
)

var cache struct {
	sync.Mutex
	list []cached // the last used at the end
}

type cached struct {
	sum  [sha256.Size]byte
	size int
	doc  *Doc
}

// ReadCached is Read, keeping the drawings used last.
func ReadCached(source []byte) (*Doc, error) {
	if len(source) > MaxBytes {
		return Read(source)
	}
	sum := sha256.Sum256(source)
	cache.Lock()
	defer cache.Unlock()
	if i := slices.IndexFunc(cache.list, func(c cached) bool { return c.sum == sum }); i >= 0 {
		c := cache.list[i]
		cache.list = append(slices.Delete(cache.list, i, i+1), c)
		return c.doc, nil
	}
	d, err := Read(source)
	if err != nil {
		return nil, err
	}
	cache.list = append(cache.list, cached{sum, len(source), d})
	total := 0
	for _, c := range cache.list {
		total += c.size
	}
	for len(cache.list) > cachedDocs || total > cachedBytes {
		total -= cache.list[0].size
		cache.list = slices.Delete(cache.list, 0, 1)
	}
	return d, nil
}
