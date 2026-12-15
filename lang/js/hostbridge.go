// SPDX-License-Identifier: GPL-3.0-or-later

package js

// Host bridges: wpmu.media.play and stop, for a client whose player is its own (the browser page).
// The permission checks (media, and net for an address) happen here, in Go, before anything
// crosses. What the host receives is only typed data: an address or the bytes of a file of the
// package's own, a type, a volume, a flag. It is never given the package's identity or code.
// A client without a MediaHost answers "not available in this client", as before.
//
// The same shape serves wpmu.clipboard.set (Options.Clipboard) and wpmu.dialog.* (Options.Dialogs
// with the optional DialogDeliverer): their seams predate this file and are unchanged.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"sync"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/store"
)

// MediaMaxFileBytes caps the bytes of a package's own file handed to the player.
const MediaMaxFileBytes = 8 << 20

// MediaRequest is one sound to play: URL (an https address the net permission allows) or Data (a
// file of the package's own, with its MIME type), never both.
type MediaRequest struct {
	URL    string
	Data   []byte
	MIME   string
	Volume float64 // 0..1
	Loop   bool
}

// MediaHost plays sounds. Play blocks until the sound has started (or failed) and returns the
// host's handle for it; it is called off the loop.
type MediaHost interface {
	Play(world string, req MediaRequest) (handle string, err error)
	Stop(world, handle string) error
}

type mediaTable struct {
	mu sync.Mutex
	by map[string]string // world+"\x00"+handle -> owner id
}

func (t *mediaTable) add(world, handle, owner string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.by == nil {
		t.by = map[string]string{}
	}
	t.by[world+"\x00"+handle] = owner
}

func (t *mediaTable) owns(world, handle, owner string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.by[world+"\x00"+handle] == owner
}

func (t *mediaTable) drop(world, handle string) {
	t.mu.Lock()
	delete(t.by, world+"\x00"+handle)
	t.mu.Unlock()
}

var mediaMIME = map[string]string{
	".wav": "audio/wav", ".mp3": "audio/mpeg", ".ogg": "audio/ogg", ".oga": "audio/ogg",
	".opus": "audio/ogg", ".m4a": "audio/mp4", ".flac": "audio/flac", ".webm": "audio/webm",
}

func init() {
	API = append(API, APIEntry{"media.play", Async, []string{"src", "opts"}}, APIEntry{"media.stop", Sync, []string{"handle"}})
	asyncFns["media.play"] = func(r *Realm, a args, done func(any, error)) {
		if err := r.check(perm.Media); err != nil {
			done(nil, err)
			return
		}
		h := r.rt.rs.o.Media
		if h == nil {
			done(nil, errors.New("media is not available in this client"))
			return
		}
		src := strings.TrimSpace(a.str(0))
		if src == "" {
			done(nil, errors.New("media.play(src, opts): src is empty"))
			return
		}
		var o struct {
			Volume *float64 `json:"volume"`
			Loop   bool     `json:"loop"`
		}
		if len(a) > 1 && string(a[1]) != "null" && string(a[1]) != "undefined" {
			if err := json.Unmarshal(a[1], &o); err != nil {
				done(nil, fmt.Errorf("media.play: options: %w", err))
				return
			}
		}
		req := MediaRequest{Volume: 1, Loop: o.Loop}
		if o.Volume != nil {
			if *o.Volume < 0 || *o.Volume > 1 || *o.Volume != *o.Volume {
				done(nil, errors.New("media.play: volume must be between 0 and 1"))
				return
			}
			req.Volume = *o.Volume
		}
		if u, err := url.Parse(src); err == nil && u.Scheme != "" {
			if u.Scheme != "https" {
				done(nil, errors.New("media.play: only https addresses and the package's own files can be played"))
				return
			}
			if err := r.check(perm.Net(u.Hostname())); err != nil {
				done(nil, err)
				return
			}
			req.URL = u.String()
		} else {
			s, err := r.storage()
			if err == nil && s.FS == nil {
				err = errors.New("files are not available")
			}
			if err != nil {
				done(nil, err)
				return
			}
			mime := mediaMIME[strings.ToLower(path.Ext(src))]
			if mime == "" {
				done(nil, errors.New("media.play: not a sound file type (wav, mp3, ogg, opus, m4a, flac, webm)"))
				return
			}
			req.MIME = mime
			world, owner := r.rt.world, r.owner.ID
			store.Run(store.Async{Loop: r.rt.rs.o.Loop, Src: r.rt.rs.o.Src}, func() (string, error) {
				b, err := s.FS.ReadFile(src)
				if err != nil {
					return "", err
				}
				if len(b) > MediaMaxFileBytes {
					return "", errors.New("media.play: the file is too large to play")
				}
				req.Data = b
				return h.Play(world, req)
			}, func(handle string, err error) {
				if err != nil {
					done(nil, err)
					return
				}
				r.rt.rs.media.add(world, handle, owner)
				done(handle, nil)
			})
			return
		}
		world, owner := r.rt.world, r.owner.ID
		store.Run(store.Async{Loop: r.rt.rs.o.Loop, Src: r.rt.rs.o.Src}, func() (string, error) {
			return h.Play(world, req)
		}, func(handle string, err error) {
			if err != nil {
				done(nil, err)
				return
			}
			r.rt.rs.media.add(world, handle, owner)
			done(handle, nil)
		})
	}
	syncFns["media.stop"] = func(r *Realm, a args) (any, error) {
		if err := r.check(perm.Media); err != nil {
			return nil, err
		}
		h := r.rt.rs.o.Media
		if h == nil {
			return nil, errors.New("media is not available in this client")
		}
		handle := a.str(0)
		if !r.rt.rs.media.owns(r.rt.world, handle, r.owner.ID) {
			return nil, errors.New("media.stop: no such sound")
		}
		r.rt.rs.media.drop(r.rt.world, handle)
		return nil, h.Stop(r.rt.world, handle)
	}
}
