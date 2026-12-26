// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"sync"

	"github.com/waypointmu/waypointmu/media/picture"
)

// ImageResult is a picture ready for the window: Data is a complete data: URI.
type ImageResult = picture.Result

var (
	picMu sync.Mutex
	pics  = map[string]*picture.Fetcher{}
)

// pictures is the process-wide fetcher for a data folder: its limits (per world, per minute) and its
// coalescing only mean something when every caller shares it, and a Service is made afresh per call.
func pictures(dataDir string, guard func(*http.Transport)) *picture.Fetcher {
	picMu.Lock()
	defer picMu.Unlock()
	f := pics[dataDir]
	if f == nil {
		dir := ""
		if dataDir != "" {
			dir = filepath.Join(dataDir, "cache", "images")
		}
		f = picture.New(picture.Config{Dir: dir, Client: guard})
		pics[dataDir] = f
	}
	return f
}

// imagePolicy is what a session's world allows: the world's own images setting, else the global one,
// and the world's host (the one saved or connected to).
func (s *Service) imagePolicy(world string) (picture.Policy, error) {
	var host, worldID string
	if s.eng != nil {
		for _, si := range s.Sessions() {
			if si.ID == world {
				host, worldID = si.Host, si.WorldID
				break
			}
		}
	}
	if host == "" && s.cfg != nil {
		if w, err := s.cfg.World(world); err == nil { // a saved world by id, with no session
			host, worldID = w.Host, w.ID
		}
	}
	if host == "" {
		return picture.Policy{}, errors.New("no such world")
	}
	mode := ""
	if s.cfg != nil {
		if worldID != "" {
			if w, err := s.cfg.World(worldID); err == nil {
				mode = w.Images
			}
		}
		if mode == "" {
			mode = s.cfg.Settings().Images
		}
	}
	return picture.Policy{Mode: picture.NormalizeMode(mode), OwnHost: host}, nil
}

// FetchImage fetches a picture a game named (src, as the game wrote it) for a session. The window
// never loads such an address itself. A refused or failed fetch is an error whose message is short and
// safe to show.
func (s *Service) FetchImage(world, src string) (ImageResult, error) {
	pol, err := s.imagePolicy(world)
	if err != nil {
		return ImageResult{}, err
	}
	f := s.pics
	if f == nil {
		dir := ""
		var guard func(*http.Transport) // the certificates the player accepted count for pictures too
		if s.eng != nil {
			dir = s.eng.DataDir()
			guard = s.eng.GuardTransport
		}
		f = pictures(dir, guard)
	}
	return f.Fetch(context.Background(), world, pol, src)
}
