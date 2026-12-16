// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"
	"fmt"
	"net/url"

	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/store"
	"github.com/waypointmu/waypointmu/vfs"
)

// DownloadMax caps a wpmu.http.download body: 64 MiB. A larger response fails, and nothing is written.
const DownloadMax = 64 << 20

// downloadTo is wpmu.http.download(url, path): GET url (only http and https), and when the answer
// is 2xx, write its body to path in the package's own folder, with fs.write's path rules. It
// reuses the net permission of wpmu.http.request for the host. The promise resolves to
// {status, url, size}; a non-2xx answer or a failed request rejects and writes nothing.
func downloadTo(r *Realm, a args, done func(any, error), fsFor func(*Realm, string, bool, func(any, error)) (vfs.FS, string, bool)) {
	raw := a.str(0)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		done(nil, errors.New("http.download: only http and https URLs"))
		return
	}
	if err := r.check(perm.Net(u.Hostname())); err != nil {
		done(nil, err)
		return
	}
	fsys, rel, ok := fsFor(r, a.str(1), true, done)
	if !ok {
		return
	}
	p := r.owner
	if p.World == "" {
		p.World = r.rt.world
	}
	req := fetch.Request{URL: raw, MaxSize: DownloadMax}
	r.rt.rs.gate().Do(p, req, "", nil, func(res fetch.Response, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		if !res.OK() {
			done(nil, fmt.Errorf("http.download: the server answered %d", res.Status))
			return
		}
		store.Run(store.Async{Loop: r.rt.rs.o.Loop, Src: r.rt.rs.o.Src}, func() (struct{}, error) {
			return struct{}{}, fsys.WriteFile(rel, res.Body)
		}, func(_ struct{}, err error) {
			if err != nil {
				done(nil, err)
				return
			}
			done(map[string]any{"status": res.Status, "url": res.URL, "size": len(res.Body)}, nil)
		})
	})
}
