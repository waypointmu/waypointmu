// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"math"
	"sync"

	"github.com/waypointmu/gmcpkg/m3b"
	"golang.org/x/image/webp"
	m3e "github.com/waypointmu/gmcpkg/mud3de"
)

// The one entry point that draws a shipped model: "render this .m3b at this size and capability". Every client of
// the engine (the GUI, the TUI, the Studio) calls it, so what a file shows is decided in one place. The choice of how
// to draw is not made here: m3b.File.Plan reads the header and manifest and returns the ways the file can be shown,
// best first, for what the caller can do (Caps). This code takes the first way it can carry out and says which.
//
// Ways: "recipe" is the .mud3de drawn by the depth-buffer renderer into a picture; "views" is the baked view nearest
// the angle, as compiled art for the caller's art renderer; "text" is the alt text and the thumbnail. "mesh" is for
// clients with no engine and is not drawn here (a plan for our own clients never lists it first). A planet or a star
// is drawn from its recipe by the body renderer, which is not yet joined to this entry point: such a file falls to its
// views, then text.

// EngineCaps is what the engine can do: the recipe at any level, views as art, text.
func EngineCaps() m3b.Caps {
	return m3b.Caps{Recipe3D: true, RecipeLevel: 3, Views: true, Text: true}
}

// M3BRequest is one drawing.
type M3BRequest struct {
	W, H               int     // the picture's size in pixels (recipe)
	Heading, Elevation float64 // degrees; 0, 0 sees the model from ahead
	Zoom               float64 // 1 fits the model; 0 means 1
	Palette            string  // a faction; "" is the model's own
	Damage             []string
	Level              int  // level of detail of the recipe, 0 to 3; -1 chooses by the size of the picture
	Creases, AA        bool // as ZOptions
	Outline            ZOutline

	// Caps says what the caller can do; nil means EngineCaps().
	Caps *m3b.Caps
}

// M3BResult is what was made. Way says which way of the plan was used.
type M3BResult struct {
	Plan      m3b.Plan
	Way       m3b.Way
	Image     *image.NRGBA // recipe: the picture
	Art       []byte       // views: the compiled art (.mudart) of the view nearest the angle
	ArtView   string       // views: the view's name
	Alt       string       // text: the alternative text (also set with every way)
	Thumbnail []byte       // text: the PNG, when the file has one
	Stats     ZStats       // recipe: where the time went
}

// ErrNothing is returned when the file can be shown no way at all.
var ErrNothing = errors.New("m3b: nothing in the file can be shown")

// M3BModel is an opened file. It keeps the tessellated levels and the renderers between drawings, so drawing the
// same model again at another angle costs only the drawing. It is safe for use by several goroutines; they take
// turns.
type M3BModel struct {
	f    *m3b.File
	mu   sync.Mutex
	doc  *m3e.Doc
	lvl  [4]*ZRenderer
	fail error
}

// OpenM3B wraps a parsed file.
func OpenM3B(f *m3b.File) *M3BModel { return &M3BModel{f: f} }

// AutoLevel is the level of detail that suits a picture of this size: fine detail is wasted on a small one.
func AutoLevel(w, h int) int {
	switch p := min(w, h); {
	case p <= 120:
		return 0
	case p <= 240:
		return 1
	case p <= 480:
		return 2
	}
	return 3
}

func (m *M3BModel) renderer(level int) (*ZRenderer, error) {
	if m.lvl[level] != nil {
		return m.lvl[level], nil
	}
	if m.doc == nil {
		if m.fail != nil {
			return nil, m.fail
		}
		b, err := m.f.Recipe()
		if err == nil {
			m.doc, err = m3e.Parse(b)
		}
		if err != nil {
			m.fail = err
			return nil, err
		}
	}
	mesh, err := m.doc.Tessellate(level)
	if err != nil {
		return nil, err
	}
	m.lvl[level] = NewZRenderer(ZFromMesh(mesh))
	return m.lvl[level], nil
}

// Render draws the file the best way the plan and the caller allow.
func (m *M3BModel) Render(rq M3BRequest) (*M3BResult, error) {
	caps := EngineCaps()
	if rq.Caps != nil {
		caps = *rq.Caps
	}
	plan, err := m.f.Plan(caps)
	res := &M3BResult{Plan: plan, Alt: m.f.Manifest.Alt}
	if err != nil {
		return res, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, way := range plan.Ways {
		switch way.Style {
		case "recipe":
			if plan.Kind == "planet" || plan.Kind == "star" {
				img, err := m.renderBody(rq)
				if err != nil {
					return res, err
				}
				res.Image = img
				res.Way = way
				return res, nil
			}
			level := rq.Level
			if level < 0 || level > 3 {
				level = AutoLevel(rq.W, rq.H)
			}
			level = min(level, way.Level)
			r, err := m.renderer(level)
			if err != nil {
				return res, err
			}
			res.Image = r.Render(ZOptions{W: rq.W, H: rq.H, Az: rq.Heading, El: rq.Elevation, Zoom: rq.Zoom, Palette: rq.Palette,
				Damage: rq.Damage, Outline: rq.Outline, Creases: rq.Creases, AA: rq.AA})
			res.Stats = r.Stats
			res.Way = way
			res.Way.Level = level
			return res, nil
		case "views":
			v, ok := m.f.Nearest(rq.Heading, rq.Elevation, rq.Palette)
			if !ok {
				continue
			}
			art, err := m.f.View(v.Name)
			if err != nil {
				return res, err
			}
			res.Art, res.ArtView, res.Way = art, v.Name, way
			return res, nil
		case "text":
			res.Thumbnail, _ = m.f.Thumbnail()
			res.Way = way
			return res, nil
		}
	}
	return res, ErrNothing
}

// renderBody draws a planet or a star from its recipe, per pixel, with the body renderer. The maps a recipe names are
// not loaded (no WebP decoder in the engine): with none, the body is worked out from the recipe, as the recipe allows.
func (m *M3BModel) renderBody(rq M3BRequest) (*image.NRGBA, error) { return m.renderBodyWith(rq, true) }

// renderBodyWith draws the planet or star; withMaps says whether the painted maps the file holds are wrapped on it.
func (m *M3BModel) renderBodyWith(rq M3BRequest, withMaps bool) (*image.NRGBA, error) {
	if m.doc == nil {
		b, err := m.f.Recipe()
		if err != nil {
			return nil, err
		}
		if m.doc, err = m3e.Parse(b); err != nil {
			return nil, err
		}
	}
	if m.doc.Body == nil {
		return nil, fmt.Errorf("m3b: the recipe is a %s with no body", m.doc.Kind)
	}
	w, h := max(1, rq.W), max(1, rq.H)
	// the light from the view's right, up and toward the viewer (the same as the solid renderer)
	a, e := rq.Heading*math.Pi/180, rq.Elevation*math.Pi/180
	ca, sa, ce, se := math.Cos(a), math.Sin(a), math.Cos(e), math.Sin(e)
	right := [3]float64{sa, -ca, 0}
	up := [3]float64{-se * ca, -se * sa, ce}
	dir := [3]float64{ce * ca, ce * sa, se}
	light := [3]float32{}
	var ll float64
	for i := range light {
		v := -0.42*right[i] + 0.6*up[i] + 0.68*dir[i]
		light[i] = float32(v)
		ll += v * v
	}
	for i := range light {
		light[i] /= float32(math.Sqrt(ll))
	}
	v := NewBodyView(m.doc.Body, light, 0, 0, 0)
	if withMaps {
		v.Maps = m.bodyMaps(m.doc.Body)
	}
	return RenderBody(m.doc.Body, v, BodyPicture{W: w, H: h, Zoom: float32(max(1, rq.Zoom)), BG: [3]uint8{0, 0, 0}}), nil
}

// bodyMaps reads the painted maps a recipe names (albedo, clouds, lights, height) from the file, decoded from WebP. A
// map the file does not hold is left out, so the body is worked out from the recipe for that part.
func (m *M3BModel) bodyMaps(b *m3e.Body) *BodyMaps {
	load := func(path string) image.Image {
		if path == "" {
			return nil
		}
		raw, err := m.f.Map(path)
		if err != nil {
			return nil
		}
		img, err := webp.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil
		}
		return img
	}
	return NewBodyMaps(load(b.Maps.Albedo), load(b.Maps.Clouds), load(b.Maps.Lights), load(b.Maps.Height))
}
