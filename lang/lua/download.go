// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/vfs"
)

// httpDownload is wpmu.http.download(url, path) in Lua, the same call as JavaScript's (lang/js
// api_download.go) with the same rules, which fetch.DownloadRequest and fetch.DownloadAnswer hold:
// only http and https, a 2xx answer, 64 MiB at most. The body is written to path in the package's
// own folder (vfs, no ".." out of it), and the call returns {status, url, size}, or nil and a
// message, when the request or the write fails. The net permission is the host's, as for
// wpmu.http.request. It is like wpmu.http.fetch: the script waits for it, where a script can wait.
func (r *Runtime) httpDownload(L *glua.LState, so *scriptEnv) int {
	req, _, err := fetch.DownloadRequest(L.CheckString(1))
	if err != nil {
		return fail(L, err.Error())
	}
	path := L.CheckString(2)
	p := r.std[so.name]
	if p == nil || p.Dir == "" {
		return fail(L, "files are not available")
	}
	if !r.cur.live {
		return fail(L, "wpmu.http.download: not while replaying")
	}
	world, owner := r.cur.world, so.name
	w, n := r.Suspend(L, SuspendSpec{Fn: "wpmu.http.download", Timeout: NoTimeout})
	r.HTTP(world, owner, req, nil, func(res fetch.Response, err error) {
		if err := fetch.DownloadAnswer(res, err); err != nil {
			w.Resume(glua.LNil, glua.LString(err.Error()))
			return
		}
		fsys, err := vfs.NewDir(p.Dir, vfs.Options{MaxFile: fetch.DownloadMax})
		if err == nil {
			err = fsys.WriteFile(path, res.Body)
		}
		if err != nil {
			w.Resume(glua.LNil, glua.LString(err.Error()))
			return
		}
		t := r.L.CreateTable(0, 3)
		t.RawSetString("status", glua.LNumber(res.Status))
		t.RawSetString("url", glua.LString(res.URL))
		t.RawSetString("size", glua.LNumber(len(res.Body)))
		w.Resume(t)
	})
	return n
}
