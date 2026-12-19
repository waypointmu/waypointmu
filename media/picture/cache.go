// SPDX-License-Identifier: GPL-3.0-or-later

package picture

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// The cache is one file per picture, Dir/<sha256 of the requested address>: a JSON header line (the
// final address after redirects, the type, whether a private address served it) and the raw bytes.
// Pictures are already compressed, so nothing else is applied.

type meta struct {
	Final   string `json:"final"`
	Mime    string `json:"mime"`
	Private bool   `json:"private,omitempty"`
}

// cacheGet serves a stored picture only if the current policy still allows its address (and the
// final one it was redirected to); a hit never touches the network except the world's own host
// lookup for a picture that came from a private address.
func (f *Fetcher) cacheGet(ctx context.Context, pol Policy, canon string) (Result, bool) {
	if f.c.Dir == "" {
		return Result{}, false
	}
	p := filepath.Join(f.c.Dir, cacheKey(canon))
	raw, err := os.ReadFile(p)
	if err != nil {
		return Result{}, false
	}
	line, body, ok := bytes.Cut(raw, []byte("\n"))
	var m meta
	if !ok || json.Unmarshal(line, &m) != nil {
		return Result{}, false
	}
	fu, err := parse(m.Final)
	if err != nil || pol.check(fu) != nil {
		return Result{}, false
	}
	if m.Private && !(OwnHost(fu.Hostname(), pol.OwnHost) && f.ownPrivate(ctx, pol)) {
		return Result{}, false
	}
	mime, w, h, err := sniff(body)
	if err != nil {
		return Result{}, false
	}
	now := f.c.Now()
	_ = os.Chtimes(p, now, now)
	return result(mime, w, h, body), true
}

func (f *Fetcher) cachePut(canon, final, mime string, private bool, body []byte) {
	if f.c.Dir == "" {
		return
	}
	if err := os.MkdirAll(f.c.Dir, 0o700); err != nil {
		return
	}
	hdr, _ := json.Marshal(meta{Final: final, Mime: mime, Private: private})
	p := filepath.Join(f.c.Dir, cacheKey(canon))
	tmp, err := os.CreateTemp(f.c.Dir, ".tmp-")
	if err != nil {
		return
	}
	_, e1 := tmp.Write(append(append(hdr, '\n'), body...))
	e2 := tmp.Close()
	if e1 != nil || e2 != nil || os.Rename(tmp.Name(), p) != nil {
		_ = os.Remove(tmp.Name())
		return
	}
	f.evict()
}

// evict removes the oldest entries until the folder is within CacheCap.
func (f *Fetcher) evict() {
	ents, err := os.ReadDir(f.c.Dir)
	if err != nil {
		return
	}
	type ent struct {
		p    string
		size int64
		mod  time.Time
	}
	var all []ent
	var total int64
	for _, e := range ents {
		fi, err := e.Info()
		if err != nil || e.IsDir() {
			continue
		}
		all = append(all, ent{filepath.Join(f.c.Dir, e.Name()), fi.Size(), fi.ModTime()})
		total += fi.Size()
	}
	if total <= CacheCap {
		return
	}
	sort.Slice(all, func(i, j int) bool { return all[i].mod.Before(all[j].mod) })
	for _, e := range all {
		if total <= CacheCap {
			break
		}
		if os.Remove(e.p) == nil {
			total -= e.size
		}
	}
}
