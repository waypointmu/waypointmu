// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package mud3d

// The pictures over HTTP, for a front end that asks for them by address. A browser build asks
// Request directly and carries no net/http.

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// Serve answers a request for a picture with what draw returns for its name.
func Serve(w http.ResponseWriter, r *http.Request, draw func(name string) ([]byte, error)) {
	name, ok := strings.CutPrefix(r.URL.Path, Prefix)
	if !ok || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	b, err := draw(name + "?" + r.URL.RawQuery)
	if err != nil {
		if errors.Is(err, ErrGone) {
			http.NotFound(w, r)
		} else {
			http.Error(w, "mud3d", http.StatusInternalServerError)
		}
		return
	}
	h := w.Header()
	if strings.HasPrefix(name, assetPrefix) {
		h.Set("Content-Type", "application/json")
	} else {
		h.Set("Content-Type", "image/png")
	}
	h.Set("Content-Length", strconv.Itoa(len(b)))
	// the name holds the content's hash and the whole view, so it never means anything else
	h.Set("Cache-Control", "max-age=86400, immutable")
	_, _ = w.Write(b)
}

// ServeHTTP serves the store's pictures.
func (s *Store) ServeHTTP(w http.ResponseWriter, r *http.Request) { Serve(w, r, s.Request) }
