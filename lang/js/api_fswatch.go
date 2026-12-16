// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"
	"fmt"

	"github.com/waypointmu/waypointmu/fswatch"
)

// MaxFileWatches is how many files a package may watch at once (wpmu.fs.watch).
const MaxFileWatches = 32

func init() {
	API = append(API, APIEntry{"fs.watch", Sync, []string{"path", "fn"}}, APIEntry{"fs.unwatch", Sync, []string{"handle"}})
	syncFns["fs.watch"] = (*Realm).fsWatch
	syncFns["fs.unwatch"] = func(r *Realm, a args) (any, error) {
		h := int(a.num(0))
		if r.fsWatches[h] {
			delete(r.fsWatches, h)
			r.unsubscribe(h)
		}
		return nil, nil
	}
}

// fsWatch is wpmu.fs.watch(path, fn): fn(path) when the file in the package's own files folder
// changes, looked at once a second (fswatch.Interval). It returns a handle for fs.unwatch. Only the
// package's own storage: a shared or another package's path is refused, as is a name outside it.
func (r *Realm) fsWatch(a args) (any, error) {
	cb, err := a.cb(1)
	if err != nil {
		return nil, err
	}
	if len(r.fsWatches) >= MaxFileWatches {
		return nil, fmt.Errorf("a package may watch %d files", MaxFileWatches)
	}
	s, err := r.storage()
	if err == nil && s.FS == nil {
		err = errors.New("files are not available")
	}
	if err != nil {
		return nil, err
	}
	name := a.str(0)
	w, err := fswatch.New(s.FS.Stat, name)
	if err != nil {
		return nil, err
	}
	loop := r.rt.rs.o.Loop
	id := loop.Every(fswatch.Interval, func() {
		if r.closed || r.off {
			return
		}
		if w.Changed() {
			_, _ = r.fire(callHandler, "fs watch", cb, name)
		}
	})
	r.nextSub++
	h := r.nextSub
	r.subs[h] = func() { loop.Stop(id) }
	if r.fsWatches == nil {
		r.fsWatches = map[int]bool{}
	}
	r.fsWatches[h] = true
	return h, nil
}
