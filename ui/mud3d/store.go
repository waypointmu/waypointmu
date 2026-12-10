// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

// The store: one parsed model for each content in the whole client, counted by the loads that hold
// it, and the drawings made of it, shared by every window that shows the same view.

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"

	m3 "github.com/waypointmu/gmcpkg/mud3d"
)

// Bounds beyond those of one file.
const (
	maxLoads        = 128       // loads one script environment holds at once
	maxModelBytes   = 64 << 20  // parsed models, all together
	DefaultLimit    = 32 << 20  // cached pictures, unless a script says otherwise
	ceilingLimit    = 256 << 20 // "no limit" still ends here
	geometryLimit   = 24 << 20  // rasterised views kept for recolouring
	warmLimit       = 8 << 20   // models read ahead and not yet asked for
	maxPictureQuery = 4096
	maxIdle         = 8 // pre-draws waiting; more are dropped
)

type refusal string

func (r refusal) Error() string { return "mud3d: " + string(r) }

// Info is what load returns.
type Info struct {
	ID       string   `json:"id"`
	Hash     string   `json:"hash"`
	Name     string   `json:"name"`
	Title    string   `json:"title"`
	Zones    []string `json:"zones"`
	Palettes []string `json:"palettes"`
	Faces    int      `json:"faces"`
	Vertices int      `json:"vertices"`
	Kind     string   `json:"kind"` // solid, globe, ...
	View     struct {
		Heading   float64 `json:"heading"`
		Elevation float64 `json:"elevation"`
	} `json:"view"`
}

type entry struct {
	key   string // hex of SHA-256, 128 bits
	hash  string // cairn's
	model *Model
	refs  int
}

type loaded struct {
	holder *Holder
	entry  *entry
}

// Stats counts what is held and what has been done.
type Stats struct {
	Models, Loads, Pictures           int
	ModelBytes, PictureBytes, IDBytes int
	Parses, Rasters, Paints, Hits     int
}

type inflight struct {
	done chan struct{}
	png  []byte
	err  error
}

// Store holds models and pictures. It is safe for any goroutine.
type Store struct {
	mu      sync.Mutex
	models  map[string]*entry
	ids     map[string]loaded
	holders map[*Holder]bool
	next    int
	pics    lru[[]byte]
	geoms   lru[*geometry]
	drawing map[string]*inflight
	warm    lru[*entry]        // read ahead; refs 0
	files   map[string]*Holder // by owner: who reads the files a 3D view names (asset.go)
	assets  lru[*asset]        // the models 3D views name, by content
	scenes  lru[*drawnScene]   // the 3D views laid out, by content
	queue   queue              // drawings at once
	bytes   int                // of parsed models
	stats   Stats
}

// NewStore returns an empty store.
func NewStore() *Store {
	n := max(1, min(6, runtime.GOMAXPROCS(0)-2))
	return &Store{models: map[string]*entry{}, ids: map[string]loaded{}, holders: map[*Holder]bool{},
		drawing: map[string]*inflight{}, queue: queue{free: n}, files: map[string]*Holder{},
		assets: lru[*asset]{limit: maxAssetBytes}, scenes: lru[*drawnScene]{limit: maxSceneStore},
		pics: lru[[]byte]{limit: DefaultLimit}, geoms: lru[*geometry]{limit: geometryLimit}, warm: lru[*entry]{limit: warmLimit}}
}

// Shared is the client's one store: every world, package and window uses it.
var Shared = NewStore()

// Holder is what one script environment loaded. Close it when the environment goes.
type Holder struct {
	s      *Store
	owner  string // the ui owner of the trees that may show these loads
	ids    map[string]bool
	limit  int             // what it asked for; -1 nothing
	ahead  map[string]bool // keys it had read ahead
	gone   bool            // closed since reading ahead began
	files  func(name string) ([]byte, error)
	byPath map[string]*asset
}

// NewHolder is a holder for the windows of owner.
func (s *Store) NewHolder(owner string) *Holder {
	return &Holder{s: s, owner: owner, ids: map[string]bool{}, limit: -1}
}

func contentKey(text []byte) string {
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:16])
}

func read(key string, text []byte) (*entry, error) {
	m, err := Parse(text)
	if err != nil {
		return nil, err
	}
	return &entry{key: key, hash: m3.Hash(text), model: m}, nil
}

// Load reads a model (.m3b or .mud3d), or shares the one already read with the same content.
func (h *Holder) Load(text []byte) (Info, error) {
	if len(text) > MaxBytes {
		return Info{}, refusal("the file is too large")
	}
	key := contentKey(text)
	s := h.s
	s.mu.Lock()
	e := s.models[key]
	if e == nil {
		e, _ = s.warm.get(key)
	}
	full := len(h.ids) >= maxLoads
	s.mu.Unlock()
	if full {
		return Info{}, refusal("too many models loaded")
	}
	if e == nil {
		var err error
		if e, err = read(key, text); err != nil {
			return Info{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if have := s.models[key]; have != nil {
		e = have
	} else {
		if s.bytes+e.model.size() > maxModelBytes {
			return Info{}, refusal("too many models in memory")
		}
		e = &entry{key: key, hash: e.hash, model: e.model}
		s.models[key] = e
		s.warm.drop(key)
		s.bytes += e.model.size()
		s.stats.Parses++
	}
	e.refs++
	s.next++
	id := fmt.Sprintf("m3d%d", s.next)
	s.ids[id] = loaded{holder: h, entry: e}
	h.ids[id] = true
	h.gone = false
	s.holders[h] = true
	m := e.model
	info := Info{ID: id, Hash: e.hash, Name: m.Name, Title: m.Title, Faces: m.Faces, Vertices: m.Vertices, Kind: m.Kind,
		Zones: append([]string{}, m.Zones...), Palettes: append([]string{}, m.Palettes...)}
	info.View.Heading, info.View.Elevation = m.Heading, m.Elev
	return info, nil
}

// ReadAhead reads models a package may ask for next, so that loading them costs the engine loop
// no more than a hash. It returns at once; next gives one file at a time (nil ends), and each is
// read only when no picture is waited for. What is never loaded goes when the holder closes.
func (h *Holder) ReadAhead(next func() []byte) {
	s := h.s
	s.mu.Lock()
	if h.ahead != nil {
		s.mu.Unlock()
		return
	}
	h.ahead = map[string]bool{}
	s.mu.Unlock()
	go func() {
		defer func() { _ = recover() }() // only ever a convenience
		for {
			s.queue.enter(idle)
			text := next()
			var e *entry
			key := ""
			if text != nil && len(text) <= MaxBytes {
				key = contentKey(text)
				s.mu.Lock()
				_, have := s.warm.get(key)
				have = have || s.models[key] != nil
				s.mu.Unlock()
				if !have {
					e, _ = read(key, text)
				}
			}
			s.queue.leave()
			s.mu.Lock()
			gone := h.gone
			if e != nil && !gone && s.models[key] == nil {
				s.warm.put(key, key, e, e.model.size())
				h.ahead[key] = true
			}
			s.mu.Unlock()
			if text == nil || gone {
				return
			}
		}
	}()
}

// Unload gives up one load. An id this holder does not have is ignored.
func (h *Holder) Unload(id string) {
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	h.drop(id)
}

// drop is Unload with the store locked.
func (h *Holder) drop(id string) {
	if !h.ids[id] {
		return
	}
	delete(h.ids, id)
	s := h.s
	e := s.ids[id].entry
	delete(s.ids, id)
	if e.refs--; e.refs > 0 {
		return
	}
	delete(s.models, e.key)
	s.bytes -= e.model.size()
	s.pics.drop(e.key)
	s.geoms.drop(e.key)
}

// Close unloads everything the holder has. It may be used again.
func (h *Holder) Close() {
	h.s.mu.Lock()
	if h.s.files[h.owner] == h {
		delete(h.s.files, h.owner)
	}
	h.files, h.byPath = nil, nil
	h.s.mu.Unlock()
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	for id := range h.ids {
		h.drop(id)
	}
	for key := range h.ahead {
		h.s.warm.drop(key)
	}
	h.ahead, h.gone = nil, true
	delete(h.s.holders, h)
	h.limit = -1
	h.s.relimit()
}

// Limit asks for at most n bytes of cached pictures; 0 asks for no limit. The cache is the whole
// client's, so the largest wish of those holding models is the one kept.
func (h *Holder) Limit(n int) {
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	if n <= 0 || n > ceilingLimit {
		n = ceilingLimit
	}
	h.limit = n
	h.s.holders[h] = true
	h.s.relimit()
}

func (s *Store) relimit() {
	limit := 0
	for h := range s.holders {
		n := h.limit
		if n < 0 {
			n = DefaultLimit
		}
		limit = max(limit, n)
	}
	if limit == 0 {
		limit = DefaultLimit
	}
	s.pics.limit = limit
	s.pics.trim()
}

// Stats reports what the store holds.
func (s *Store) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.stats
	st.Models, st.Loads, st.Pictures = len(s.models), len(s.ids), s.pics.len()
	st.ModelBytes, st.PictureBytes, st.IDBytes = s.bytes, s.pics.used, s.geoms.used
	return st
}

// Picture is the rounded view a mud3d node of owner asks for, as the name a front end fetches
// ("<model>?az=..&el=..&lod=..[&p=..][&d=..]"), or "" when there is nothing to draw: no model, or
// an id that owner did not load.
func (s *Store) Picture(owner string, props map[string]any) string {
	id, _ := props["model"].(string)
	if id == "" {
		return ""
	}
	s.mu.Lock()
	l, ok := s.ids[id]
	s.mu.Unlock()
	if !ok || l.holder.owner != owner {
		return ""
	}
	v := l.entry.model.known(HostView(props["heading"], props["elevation"], props["palette"], props["damage"], props["lod"], props["step"]))
	out := fmt.Sprintf("%s?az=%d&el=%d&lod=%d", l.entry.key, v.Az, v.El, v.LOD)
	if v.Palette != "" {
		out += "&p=" + v.Palette
	}
	if len(v.Damage) > 0 {
		out += "&d=" + strings.Join(v.Damage, ",")
	}
	return out
}

// ErrGone is returned for a picture of a model nothing holds.
var ErrGone = errors.New("mud3d: no such model")

// Draw returns the PNG of a view of the model key, width pixels wide, from the cache when it is
// there. A draft is the quick look shown while a first picture is made: flat colours, no lines or
// anti-aliasing, half the size. It runs on the caller's goroutine, after anything more urgent.
func (s *Store) Draw(key string, v View, width int, draft bool) ([]byte, error) {
	width = SnapWidth(width)
	pri := width
	if draft {
		pri += draftBoost
	}
	return s.draw(key, v, width, draft, pri)
}

// Ahead draws a view nobody has asked for yet (the next step of a turn), when there is time.
func (s *Store) Ahead(key string, v View, width int) {
	if s.queue.waiting() >= maxIdle {
		return
	}
	go func() { _, _ = s.draw(key, v, SnapWidth(width), false, idle) }()
}

func (s *Store) draw(key string, v View, width int, draft bool, pri int) ([]byte, error) {
	v.LOD = max(0, min(3, v.LOD))
	s.mu.Lock()
	if sc, ok := s.scenes.get(key); ok {
		s.mu.Unlock()
		return s.drawScene(key, sc, width, pri)
	}
	e := s.models[key]
	if e == nil {
		s.mu.Unlock()
		return nil, ErrGone
	}
	v = e.model.known(v)
	ss := samples(width)
	if draft {
		v.LOD, ss, width = 0, 1, SnapWidth(width/2)
	}
	geomKey := fmt.Sprintf("%s|%d|%d|%d|%d|%d", key, v.Az, v.El, v.LOD, width, ss)
	picKey := geomKey + "|" + v.Palette + "|" + strings.Join(v.Damage, ",")
	if b, ok := s.pics.get(picKey); ok {
		s.stats.Hits++
		s.mu.Unlock()
		return b, nil
	}
	if f := s.drawing[picKey]; f != nil { // someone is making it
		s.stats.Hits++
		s.mu.Unlock()
		<-f.done
		return f.png, f.err
	}
	f := &inflight{done: make(chan struct{})}
	s.drawing[picKey] = f
	s.mu.Unlock()

	s.queue.enter(pri)
	func() {
		defer func() {
			if recover() != nil {
				f.err = errors.New("mud3d: the model cannot be drawn")
			}
		}()
		s.mu.Lock()
		g, ok := s.geoms.get(geomKey)
		s.mu.Unlock()
		if !ok {
			g = rasterise(e.model, v.Az, v.El, v.LOD, width, ss)
		}
		f.png = encodePNG(paint(e.model, g, v))
		s.mu.Lock()
		defer s.mu.Unlock()
		s.stats.Paints++
		if !ok {
			s.stats.Rasters++
		}
		if s.models[key] != e {
			return // let go of meanwhile
		}
		if !ok && !draft {
			s.geoms.put(geomKey, key, g, g.bytes())
		}
		s.pics.put(picKey, key, f.png, len(f.png)+len(picKey)+64)
	}()
	s.queue.leave()
	s.mu.Lock()
	delete(s.drawing, picKey)
	s.mu.Unlock()
	close(f.done)
	return f.png, f.err
}

// lru is a cache bounded by bytes, whose entries belong to a model.
type lru[T any] struct {
	limit, used int
	order       *list.List // of *lruItem[T], newest first
	items       map[string]*list.Element
}

type lruItem[T any] struct {
	key, model string
	v          T
	size       int
}

func (c *lru[T]) len() int { return len(c.items) }

func (c *lru[T]) get(key string) (T, bool) {
	if el := c.items[key]; el != nil {
		c.order.MoveToFront(el)
		return el.Value.(*lruItem[T]).v, true
	}
	var zero T
	return zero, false
}

func (c *lru[T]) put(key, model string, v T, size int) {
	if c.items == nil {
		c.items, c.order = map[string]*list.Element{}, list.New()
	}
	if el := c.items[key]; el != nil {
		c.remove(el)
	}
	if size > c.limit {
		return
	}
	c.items[key] = c.order.PushFront(&lruItem[T]{key, model, v, size})
	c.used += size
	c.trim()
}

func (c *lru[T]) remove(el *list.Element) {
	it := c.order.Remove(el).(*lruItem[T])
	delete(c.items, it.key)
	c.used -= it.size
}

func (c *lru[T]) trim() {
	for c.used > c.limit && c.order.Len() > 0 {
		c.remove(c.order.Back())
	}
}

func (c *lru[T]) drop(model string) {
	for _, el := range c.items {
		if el.Value.(*lruItem[T]).model == model {
			c.remove(el)
		}
	}
}

// drawScene is Draw for the picture of a 3D view.
func (s *Store) drawScene(key string, sc *drawnScene, width, pri int) ([]byte, error) {
	picKey := fmt.Sprintf("%s|scene|%d", key, width)
	s.mu.Lock()
	b, ok := s.pics.get(picKey)
	s.mu.Unlock()
	if ok {
		return b, nil
	}
	s.queue.enter(pri)
	b = encodePNG(sc.draw(width))
	s.queue.leave()
	s.mu.Lock()
	s.pics.put(picKey, key, b, len(b)+len(picKey)+64)
	s.mu.Unlock()
	return b, nil
}
