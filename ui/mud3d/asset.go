// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg" // a planet's painted maps
	"image/png"
	"math"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/waypointmu/gmcpkg/m3b"
	m3e "github.com/waypointmu/gmcpkg/mud3de"
)

// The model files a 3D view names: a .mud3de (a model, a planet or a star), the .m3b that ships one, or a .mud3d. A
// package's files are read by the reader its script environment gives (Holder.Files), which holds the paths to the
// package and the packages it requires. A host that draws with its own renderer fetches an asset's polygons, colours
// or recipe by the asset's content key ("mud3d/a/<key>/..."): it never sees a path.

const (
	maxAssetBytes = 128 << 20
	maxSceneStore = maxSceneBytes
	assetPrefix   = "a/"
)

type asset struct {
	key         string
	path        string
	name, title string
	faction     string
	sizeM       float64
	view        [2]float64
	bytes       int

	doc    *m3e.Doc
	body   *m3e.Body
	files  map[string][]byte // a body's painted maps, by key (albedo ...)
	mimes  map[string]string
	mu     sync.Mutex
	levels [4]*ZRenderer
	maps   *BodyMaps         // decoded
	urls   map[string]string // the maps as a host takes them, with the baked ones
	baked  bool
}

func (a *asset) kind() string {
	if a.body != nil {
		return "body"
	}
	return "model"
}

// Files gives the holder the files of its package (and of what it requires): the paths a 3D view may name.
func (h *Holder) Files(read func(name string) ([]byte, error)) {
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	h.files, h.gone = read, false
	h.s.files[h.owner] = h
}

// asset reads the model a view of owner names, once for each holder.
func (s *Store) asset(owner, name string) (*asset, error) {
	s.mu.Lock()
	h := s.files[owner]
	var have *asset
	var read func(string) ([]byte, error)
	if h != nil {
		have, read = h.byPath[name], h.files
	}
	s.mu.Unlock()
	if have != nil {
		return have, nil
	}
	if read == nil {
		return nil, refusal("this package's files cannot be read")
	}
	b, err := read(name)
	if stem, ok := strings.CutSuffix(name, ".mud3de"); ok && err != nil {
		// a packed package ships <name>.m3b in place of a <name>.mud3de that has baked views
		b, err = read(stem + m3b.Ext)
	}
	if err != nil {
		return nil, fmt.Errorf("mud3d: no model %.200q in the package or what it requires", name)
	}
	key := contentKey(b)
	s.mu.Lock()
	a, ok := s.assets.get(key)
	s.mu.Unlock()
	if !ok {
		if a, err = readAsset(name, b, read); err != nil {
			return nil, err
		}
		a.key = key
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(h.byPath) >= maxLoads {
		return nil, refusal("too many models loaded")
	}
	if h.byPath == nil {
		h.byPath = map[string]*asset{}
	}
	h.byPath[name] = a
	s.assets.put(key, key, a, a.bytes)
	return a, nil
}

func readAsset(name string, b []byte, read func(string) ([]byte, error)) (a *asset, err error) {
	defer func() {
		if recover() != nil {
			a, err = nil, refusal("the model cannot be read")
		}
	}()
	if len(b) > MaxBytes {
		return nil, refusal("the file is too large")
	}
	a = &asset{path: name, bytes: len(b)}
	recipe := b
	var packed *m3b.File
	if m3b.IsContainer(b) {
		if packed, err = m3b.Parse(b); err != nil {
			return nil, err
		}
		if recipe, err = packed.Recipe(); err != nil {
			return nil, err
		}
	}
	if t := bytes.TrimSpace(recipe); packed == nil && (len(t) == 0 || t[0] != '{' || !bytes.Contains(t, []byte(`"mud3de"`))) {
		// a version 1 or 2 .mud3d, or its compiled form
		m, err := Parse(b)
		if err != nil {
			return nil, err
		}
		z := ZFromModel(m)
		if z.Triangles == 0 {
			return nil, refusal("a 3D view draws models of polygons only")
		}
		r := NewZRenderer(z)
		a.name, a.title, a.sizeM, a.view = z.Name, z.Title, z.SizeM, [2]float64{z.Heading, z.Elev}
		a.levels = [4]*ZRenderer{r, r, r, r}
		a.bytes = len(b) + 100*z.Triangles
		return a, nil
	}
	if a.doc, err = m3e.Parse(recipe); err != nil {
		return nil, err
	}
	d := a.doc
	a.name, a.title, a.faction, a.sizeM, a.view, a.body = d.Name, d.Title, d.Faction, d.SizeM, d.View, d.Body
	if a.body == nil {
		a.bytes = 8 << 20 // its tessellated levels, near enough
		return a, nil
	}
	a.name, a.title, a.sizeM, a.view = a.body.Name, a.body.Title, a.body.SizeM, a.body.View
	a.files, a.mimes = map[string][]byte{}, map[string]string{}
	maps := a.body.Maps
	for k, file := range map[string]string{"albedo": maps.Albedo, "clouds": maps.Clouds, "lights": maps.Lights, "height": maps.Height} {
		if file == "" {
			continue
		}
		var m []byte
		if packed != nil {
			m, err = packed.Map(file)
		} else {
			m, err = read(path.Join(path.Dir(name), file))
		}
		if err != nil {
			return nil, fmt.Errorf("mud3d: %.200s: the %s map cannot be read", name, k)
		}
		mime := map[string]string{".webp": "image/webp", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg"}[strings.ToLower(path.Ext(file))]
		a.files[k], a.mimes[k] = m, mime
		a.bytes += len(m)
	}
	a.bytes += 6 << 20 // decoded or baked maps
	return a, nil
}

// renderer is the Go renderer of a level, tessellated on first use. The caller holds a.mu.
func (a *asset) renderer(level int) (*ZRenderer, error) {
	level = max(0, min(3, level))
	if a.levels[level] != nil {
		return a.levels[level], nil
	}
	if a.doc == nil || a.body != nil {
		return nil, refusal("not a model of polygons")
	}
	mesh, err := a.doc.Tessellate(level)
	if err != nil {
		return nil, err
	}
	a.levels[level] = NewZRenderer(ZFromMesh(mesh))
	return a.levels[level], nil
}

// bodyMaps are a planet's or a star's maps, decoded for the Go renderer and as data URLs for a host: the painted
// ones the recipe names, else ones baked from it. The caller holds a.mu.
func (a *asset) bodyMaps() (*BodyMaps, map[string]string, error) {
	if a.maps != nil {
		return a.maps, a.urls, nil
	}
	urls, imgs := map[string]string{}, map[string]image.Image{}
	for k, b := range a.files {
		img, _, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			if a.mimes[k] != "image/webp" { // the host reads webp itself
				return nil, nil, fmt.Errorf("mud3d: the %s map cannot be decoded", k)
			}
		} else {
			imgs[k] = img
		}
		urls[k] = "data:" + a.mimes[k] + ";base64," + base64.StdEncoding.EncodeToString(b)
	}
	if imgs["albedo"] == nil {
		baked := BakeBody(a.body, BakeOptions{W: 1024})
		put := func(k string, img image.Image) {
			imgs[k] = img
			if _, ok := urls[k]; ok {
				return
			}
			var buf bytes.Buffer
			enc := png.Encoder{CompressionLevel: png.BestSpeed}
			if enc.Encode(&buf, img) == nil {
				urls[k] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
			}
		}
		put("albedo", baked.Albedo)
		if baked.Clouds != nil {
			put("clouds", baked.Clouds)
		}
		if baked.Lights != nil {
			put("lights", baked.Lights)
		}
		if baked.Height != nil {
			put("height", baked.Height)
		}
		a.baked = true
	}
	a.maps, a.urls = NewBodyMaps(imgs["albedo"], imgs["clouds"], imgs["lights"], imgs["height"]), urls
	return a.maps, a.urls, nil
}

// The wire forms below are those of wp-mudart-render's types (MudeMeshResult, MudeTablesResult, BodyData).

func b64le[T float32 | int32 | uint32](v []T) string {
	b := make([]byte, 0, 4*len(v))
	for _, x := range v {
		var u uint32
		switch n := any(x).(type) {
		case float32:
			u = math.Float32bits(n)
		case int32:
			u = uint32(n)
		case uint32:
			u = n
		}
		b = binary.LittleEndian.AppendUint32(b, u)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func orEmpty[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

// AssetData answers "a/<key>/mesh?lod=n", "a/<key>/tables?lod=n&p=<palette>" and "a/<key>/body" with JSON.
func (s *Store) AssetData(name string) (out []byte, err error) {
	rest, ok := strings.CutPrefix(name, assetPrefix)
	if !ok || len(name) > maxPictureQuery {
		return nil, ErrGone
	}
	rest, query, _ := strings.Cut(rest, "?")
	key, what, _ := strings.Cut(rest, "/")
	q, err := url.ParseQuery(query)
	if err != nil {
		return nil, ErrGone
	}
	s.mu.Lock()
	a, ok := s.assets.get(key)
	s.mu.Unlock()
	if !ok {
		return nil, ErrGone
	}
	lod, err := strconv.Atoi(q.Get("lod"))
	if err != nil {
		lod = 2
	}
	s.queue.enter(0)
	defer s.queue.leave()
	a.mu.Lock()
	defer a.mu.Unlock()
	defer func() {
		if recover() != nil {
			out, err = nil, refusal("the model cannot be drawn")
		}
	}()
	switch what {
	case "mesh":
		r, err := a.renderer(lod)
		if err != nil {
			return nil, err
		}
		x := r.m.Export()
		info := map[string]any{"path": a.name, "bytes": a.bytes, "name": a.name, "title": a.title, "faction": a.faction, "sizeM": a.sizeM,
			"heading": a.view[0], "elevation": a.view[1], "zones": orEmpty(x.Zones), "palettes": orEmpty(x.Palettes), "levels": []any{}, "parseMs": 0}
		return json.Marshal(map[string]any{"info": info, "lod": lod, "radius": x.Radius, "smooth": x.Smooth, "faces": x.Faces,
			"triangles": x.Triangles, "vertices": 3 * x.Triangles, "pos": b64le(x.Pos), "cn": b64le(x.CN), "fn": b64le(x.FN),
			"ids": b64le(x.Ids), "faceN": b64le(x.FaceN), "faceI": b64le(x.FaceI), "partZone": orEmpty(x.PartZone), "slots": orEmpty(x.Slots),
			"glows": orEmpty(x.Glows), "parseMs": 0, "tessMs": 0, "exportMs": 0, "bytes": 0})
	case "tables":
		r, err := a.renderer(lod)
		if err != nil {
			return nil, err
		}
		t := r.m.ExportTables(q.Get("p"), OutlineLight)
		return json.Marshal(map[string]any{"tabs": b64le(t.Tabs), "rim": orEmpty(t.Rim), "crease": orEmpty(t.Crease),
			"glowRGB": orEmpty(t.GlowRGB), "hurt": t.Hurt, "palette": t.Palette})
	case "body":
		if a.body == nil {
			return nil, ErrGone
		}
		_, urls, err := a.bodyMaps()
		if err != nil {
			return nil, err
		}
		table := make([]float32, 0, m3e.Rows*4)
		for _, row := range a.body.Table {
			table = append(table, row[:]...)
		}
		return json.Marshal(map[string]any{"name": a.name, "title": a.title, "kind": a.doc.Kind, "star": a.body.Star, "sizeM": a.sizeM,
			"table": b64le(table), "quad": a.body.Quad, "view": a.view, "maps": urls, "baked": a.baked, "bakeMs": 0, "source": map[string]string{}})
	}
	return nil, ErrGone
}
