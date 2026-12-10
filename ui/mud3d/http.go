// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Prefix is where a front end asks for pictures: Prefix + a node's "picture" + "&w=<pixels>"
// (and "&draft=1" for a quick first look, "&next=<az>" to have that heading drawn too when there
// is time: the next step of a turn).
const Prefix = "/mud3d/"

// Request draws what one picture name asks for: "<model>?az=..&el=..&lod=..&w=..".
func (s *Store) Request(name string) ([]byte, error) {
	if len(name) > maxPictureQuery {
		return nil, ErrGone
	}
	if strings.HasPrefix(name, assetPrefix) {
		return s.AssetData(name)
	}
	key, query, _ := strings.Cut(name, "?")
	q, err := url.ParseQuery(query)
	if err != nil || len(key) != 32 {
		return nil, ErrGone
	}
	num := func(k string, low, high int) (int, bool) {
		n, err := strconv.Atoi(q.Get(k))
		return n, err == nil && n >= low && n <= high
	}
	az, ok1 := num("az", 0, 359)
	el, ok2 := num("el", -90, 90)
	lod, ok3 := num("lod", 0, 3)
	w, ok4 := num("w", 1, 1<<16)
	if !(ok1 && ok2 && ok3 && ok4) {
		return nil, ErrGone
	}
	v := View{Az: az, El: el, LOD: lod, Palette: q.Get("p")}
	if d := q.Get("d"); d != "" {
		v.Damage = Quantise(nil, nil, nil, nil, strings.Split(d, ","), nil, nil).Damage
	}
	b, err := s.Draw(key, v, w, q.Get("draft") == "1")
	if next, ok := num("next", 0, 359); ok && err == nil {
		v.Az = next
		s.Ahead(key, v, w)
	}
	return b, err
}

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
