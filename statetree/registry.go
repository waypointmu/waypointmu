// SPDX-License-Identifier: GPL-3.0-or-later

package statetree

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const (
	maxText   = 4000
	maxList   = 500
	maxValue  = 2 << 20 // bytes of one answer's JSON
	maxPathLn = 512
)

// Call is what a provider is asked: the wildcard segments of its pattern, the query of the path
// (?after=12&limit=50) and the path as a whole.
type Call struct {
	Params []string // what each * of the pattern matched, in order
	Query  url.Values
	Path   string
}

// Param is the i-th wildcard of the pattern ("" when there is none).
func (c *Call) Param(i int) string {
	if i < len(c.Params) {
		return c.Params[i]
	}
	return ""
}

// Int is the query value name as an integer (def when absent or bad).
func (c *Call) Int(name string, def int) int {
	if n, err := strconv.Atoi(c.Query.Get(name)); err == nil {
		return n
	}
	return def
}

// Getter returns the value of a provider's path: anything encoding/json can marshal. It is called
// from whatever goroutine asks; a provider that needs the engine's loop asks for it itself.
type Getter func(c *Call) (any, error)

type provider struct {
	pattern []string
	doc     string
	get     Getter
}

// Value is an answer: the path, the redacted plain value and a version that changes when the
// value does (the hash of its JSON).
type Value struct {
	Path    string `json:"path"`
	Value   any    `json:"value"`
	Version string `json:"version"`
}

// Child is an entry of a listing.
type Child struct {
	Name string `json:"name"`
	// Kind is object, array, value (a scalar) or provider (a registered path below it).
	Kind string `json:"kind"`
	Doc  string `json:"doc,omitempty"`
	Size int    `json:"size,omitempty"` // members of an object or array
}

// ProviderInfo describes a registered pattern.
type ProviderInfo struct {
	Pattern string `json:"pattern"`
	Doc     string `json:"doc"`
}

type watcher struct {
	id   int
	path string
	last string
	cb   func(Value)
}

// Registry is the tree of providers. It is safe for concurrent use.
type Registry struct {
	mu      sync.RWMutex
	provs   []*provider
	watch   map[int]*watcher
	nextWID int
}

// New makes a registry that already answers "providers", the list of every pattern.
func New() *Registry {
	r := &Registry{watch: map[int]*watcher{}}
	r.Register("providers", "every registered path pattern with its description", func(*Call) (any, error) {
		return r.Providers(), nil
	})
	return r
}

func split(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	segs := strings.Split(p, "/")
	for i, x := range segs {
		if u, err := url.PathUnescape(x); err == nil {
			segs[i] = u // a name with a / in it (a relay's tab, @home/s1) is written @home%2Fs1
		}
	}
	return segs
}

// Escape makes a name safe as one path segment: a / in it becomes %2F.
func Escape(name string) string {
	return strings.NewReplacer("%", "%25", "/", "%2F", "?", "%3F").Replace(name)
}

// Register adds a provider for a pattern such as "worlds/*/widgets"; a * matches one segment. A
// pattern registered twice is replaced, so a subsystem may re-register after a restart.
func (r *Registry) Register(pattern, doc string, g Getter) {
	p := &provider{pattern: split(pattern), doc: doc, get: g}
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, o := range r.provs {
		if strings.Join(o.pattern, "/") == strings.Join(p.pattern, "/") {
			r.provs[i] = p
			return
		}
	}
	r.provs = append(r.provs, p)
}

// Providers lists the patterns, sorted.
func (r *Registry) Providers() []ProviderInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ProviderInfo, 0, len(r.provs))
	for _, p := range r.provs {
		out = append(out, ProviderInfo{Pattern: strings.Join(p.pattern, "/"), Doc: p.doc})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Pattern < out[j].Pattern })
	return out
}

func matchPrefix(pat, segs []string) (params []string, ok bool) {
	if len(pat) > len(segs) {
		return nil, false
	}
	for i, s := range pat {
		switch {
		case s == "*":
			params = append(params, segs[i])
		case s != segs[i]:
			return nil, false
		}
	}
	return params, true
}

// find is the provider with the longest pattern that starts the path.
func (r *Registry) find(segs []string) (*provider, []string, int) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var best *provider
	var bestParams []string
	for _, p := range r.provs {
		if params, ok := matchPrefix(p.pattern, segs); ok && (best == nil || len(p.pattern) > len(best.pattern)) {
			best, bestParams = p, params
		}
	}
	if best == nil {
		return nil, nil, 0
	}
	return best, bestParams, len(best.pattern)
}

func splitQuery(path string) (string, url.Values) {
	p, q, _ := strings.Cut(path, "?")
	v, _ := url.ParseQuery(q)
	return p, v
}

func version(v any) string {
	b, _ := json.Marshal(v)
	h := fnv.New64a()
	_, _ = h.Write(b)
	return strconv.FormatUint(h.Sum64(), 16)
}

// lookup finds the member seg of a plain value: a map key, an array index, or the element of an
// array whose id, name or key field is seg.
func lookup(v any, seg string) (any, bool) {
	switch x := v.(type) {
	case map[string]any:
		e, ok := x[seg]
		return e, ok
	case []any:
		for _, e := range x {
			if m, ok := e.(map[string]any); ok {
				for _, f := range []string{"id", "name", "key"} {
					if s, ok := m[f].(string); ok && s == seg {
						return e, true
					}
				}
			}
		}
		if i, err := strconv.Atoi(seg); err == nil && i >= 0 && i < len(x) {
			return x[i], true
		}
	}
	return nil, false
}

func (r *Registry) value(segs []string, q url.Values, path string) (any, error) {
	p, params, n := r.find(segs)
	if p == nil {
		return nil, fmt.Errorf("no state at %q (state list shows what there is)", path)
	}
	raw, err := p.get(&Call{Params: params, Query: q, Path: path})
	if err != nil {
		return nil, err
	}
	v := Redact(raw, maxText)
	for _, s := range segs[n:] {
		var ok bool
		if v, ok = lookup(v, s); !ok {
			return nil, fmt.Errorf("no %q at %q", s, path)
		}
	}
	return v, nil
}

// Get answers a path, redacted and size-bounded.
func (r *Registry) Get(path string) (Value, error) {
	if len(path) > maxPathLn {
		return Value{}, errors.New("the path is too long")
	}
	p, q := splitQuery(path)
	v, err := r.value(split(p), q, strings.Trim(p, "/"))
	if err != nil {
		return Value{}, err
	}
	b, _ := json.Marshal(v)
	if len(b) > maxValue {
		return Value{}, fmt.Errorf("%s is too large (%d bytes): ask for a part of it, or page it with ?after=&limit=", path, len(b))
	}
	return Value{Path: strings.Trim(p, "/"), Value: v, Version: version(v)}, nil
}

func kindOf(v any) (string, int) {
	switch x := v.(type) {
	case map[string]any:
		return "object", len(x)
	case []any:
		return "array", len(x)
	}
	return "value", 0
}

// List says what is below a path: the members of its value and the registered paths under it.
func (r *Registry) List(path string) ([]Child, error) {
	p, q := splitQuery(path)
	segs := split(p)
	seen := map[string]Child{}
	if len(segs) > 0 {
		if v, err := r.value(segs, q, strings.Trim(p, "/")); err == nil {
			switch x := v.(type) {
			case map[string]any:
				for k, e := range x {
					kd, n := kindOf(e)
					seen[Escape(k)] = Child{Name: Escape(k), Kind: kd, Size: n}
				}
			case []any:
				for i, e := range x {
					if i >= maxList {
						break
					}
					name := strconv.Itoa(i)
					if m, ok := e.(map[string]any); ok {
						for _, f := range []string{"id", "name", "key"} {
							if s, ok := m[f].(string); ok && s != "" {
								name = s
								break
							}
						}
					}
					kd, n := kindOf(e)
					name = Escape(name)
					seen[name] = Child{Name: name, Kind: kd, Size: n}
				}
			}
		} else if r.under(segs) == nil {
			return nil, err
		}
	}
	for _, name := range r.under(segs) {
		if _, ok := seen[name]; !ok {
			seen[name] = Child{Name: name, Kind: "provider"}
		}
	}
	out := make([]Child, 0, len(seen))
	for _, c := range seen {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) == 0 && len(segs) > 0 {
		if _, err := r.value(segs, q, strings.Trim(p, "/")); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// under is the literal next segments of the patterns below segs.
func (r *Registry) under(segs []string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []string
	seen := map[string]bool{}
	for _, p := range r.provs {
		if len(p.pattern) <= len(segs) {
			continue
		}
		ok := true
		for i, s := range segs {
			if p.pattern[i] != "*" && p.pattern[i] != s {
				ok = false
				break
			}
		}
		if next := p.pattern[len(segs)]; ok && next != "*" && !seen[next] {
			seen[next] = true
			out = append(out, next)
		}
	}
	return out
}

// Watch calls cb with the value of path now, and again after every Changed that touches it when the
// value's version differs. The returned function stops it. cb runs on the goroutine that calls
// Changed (the engine's loop, for the providers of the engine).
func (r *Registry) Watch(path string, cb func(Value)) (cancel func(), err error) {
	v, err := r.Get(path)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.nextWID++
	w := &watcher{id: r.nextWID, path: path, last: v.Version, cb: cb}
	r.watch[w.id] = w
	r.mu.Unlock()
	cb(v)
	return func() {
		r.mu.Lock()
		delete(r.watch, w.id)
		r.mu.Unlock()
	}, nil
}

// Changed tells the registry that the state at prefix (and below, and above) may have changed:
// the watchers there are asked again. "" means everything.
func (r *Registry) Changed(prefix string) {
	prefix = strings.Trim(prefix, "/")
	r.mu.RLock()
	var ws []*watcher
	for _, w := range r.watch {
		p, _ := splitQuery(w.path)
		p = strings.Trim(p, "/")
		if prefix == "" || p == prefix || strings.HasPrefix(p, prefix+"/") || strings.HasPrefix(prefix, p+"/") {
			ws = append(ws, w)
		}
	}
	r.mu.RUnlock()
	for _, w := range ws {
		v, err := r.Get(w.path)
		r.mu.Lock()
		_, live := r.watch[w.id]
		changed := err == nil && live && v.Version != w.last
		if changed {
			w.last = v.Version
		}
		r.mu.Unlock()
		if changed {
			w.cb(v)
		}
	}
}
