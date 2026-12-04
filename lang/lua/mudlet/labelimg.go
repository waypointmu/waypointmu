// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"bytes"
	"errors"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/ui/img"
	"github.com/itsnotyoutoday/waypointmu/ui/qss"
)

// Label images and movies as Mudlet 5.1.2's TLabel keeps them: a raster image in the label's
// content slot (setBackgroundImage; text replaces it and it replaces text), an SVG layer under
// the content (text shows over it), and a movie (setMovie) the label keeps for reuse while text
// takes its place. Images are read through the layer's file area (never an arbitrary path) and
// described by ui/img, the Client API's image reader; Mudlet's built-in resources (":/...") come
// from Options.Resources.

// labelImage is an image a label shows.
type labelImage struct {
	path string
	w, h int
}

// movieState is QMovie::MovieState.
type movieState int

const (
	movieStopped movieState = iota
	moviePaused
	movieRunning
)

// labelMovie is a label's movie (QMovie): kept by the label once set, shown until text replaces it.
type labelMovie struct {
	path   string
	w, h   int
	frames int
	frame  int
	speed  int
	state  movieState
	shown  bool // QLabel::movie() is this movie
	scaled bool
}

// errNoResources is reading a ":/" resource when the host gave none.
var errNoResources = errors.New("no built-in resources")

// readImageFile reads an image a script names: ":/..." from Mudlet's built-in resources
// (Options.Resources, read-only), anything else through the file area as io.open would.
func (m *Layer) readImageFile(p string) ([]byte, error) {
	if rest, ok := strings.CutPrefix(p, ":/"); ok {
		if m.opts.Resources == nil {
			return nil, errNoResources
		}
		return m.opts.Resources.ReadFile(rest)
	}
	return m.readFile(p)
}

// imageInfo describes the image at p, or fails when it cannot be read or is no image.
func (m *Layer) imageInfo(p string) (img.Info, error) {
	if p == "" {
		return img.Info{}, img.ErrUnknown
	}
	b, err := m.readImageFile(p)
	if err != nil {
		return img.Info{}, err
	}
	return img.Read(b)
}

// svgCandidate is TLabelModel::svgCandidate: gzip, or the first non-blank byte is '<'.
func svgCandidate(b []byte) bool {
	if bytes.HasPrefix(b, []byte{0x1f, 0x8b}) {
		return true
	}
	b = bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})
	b = b[:min(len(b), 64)]
	for _, c := range b {
		switch c {
		case 0, ' ', '\t', '\n', '\r', '\f', '\v':
			continue
		}
		return c == '<'
	}
	return false
}

// labelHasContent is what TLabel::sizeHint asks: a raster, a movie or visible text.
func (w *mwin) labelHasContent() bool {
	return w.raster != nil || (w.mov != nil && w.mov.shown) || strings.TrimSpace(w.rich.Text()) != ""
}

// shownImage is the image path the front ends draw: the SVG layer, else the raster or movie.
func (w *mwin) shownImage() string {
	switch {
	case w.raster != nil:
		return w.raster.path
	case w.mov != nil && w.mov.shown:
		return w.mov.path
	case w.svg != nil:
		return w.svg.path
	}
	return ""
}

// setLabelImage is TLabel::setBackgroundImage: an SVG becomes the label's SVG layer; anything
// else must be a readable image, or "" (the old way of clearing it), and takes the content slot
// (the text goes, as with QLabel::setPixmap). It reports whether the label took the image; a
// path it cannot load leaves the label as it was.
func (m *Layer) setLabelImage(w *mwin, p string) bool {
	if p != "" {
		if b, err := m.readImageFile(p); err == nil {
			if svgCandidate(b) {
				if info, err := img.Read(b); err == nil && info.Format == "svg" {
					w.svg = &labelImage{path: p, w: info.Width, h: info.Height}
					w.raster = nil // a raster would stay on top of the new SVG layer
					m.markDirty()
					return true
				}
			}
			info, err := img.Read(b)
			if err != nil || info.Format == "svg" {
				return false
			}
			w.svg = nil
			m.stopLabelMovie(w)
			w.raster = &labelImage{path: p, w: info.Width, h: info.Height}
			w.html, w.rich = "", qss.Rich{}
			m.markDirty()
			return true
		}
		return false
	}
	w.svg = nil
	m.stopLabelMovie(w)
	w.raster = nil
	w.html, w.rich = "", qss.Rich{}
	m.markDirty()
	return true
}

// resetLabelImage is TLabel::resetBackgroundImage: the SVG layer and an image in the content
// slot go (text stays), and a background-image outside the sheet's rules is taken out.
func (m *Layer) resetLabelImage(w *mwin) {
	w.svg = nil
	if w.raster != nil || (w.mov != nil && w.mov.shown) {
		m.stopLabelMovie(w)
		w.raster = nil
		w.html, w.rich = "", qss.Rich{}
	}
	if s := qss.WithoutBackgroundImage(w.sheet); s != w.sheet {
		m.restyleLabel(w, s)
	}
	m.markDirty()
}

// stopLabelMovie is TLabel::stopMovie plus QLabel's clearing of its movie: the label keeps the
// movie (and the profile counts it) but no longer shows it.
func (m *Layer) stopLabelMovie(w *mwin) {
	if w.mov != nil && w.mov.shown {
		w.mov.state = movieStopped
		w.mov.shown = false
	}
}

// gifStats counts the labels' movies for getProfileStats: all of them, and the running ones.
func (m *Layer) gifStats() (total, active int) {
	for _, w := range m.ws.wins {
		if w.mov != nil {
			total++
			if w.mov.state == movieRunning {
				active++
			}
		}
	}
	return total, active
}

// labelSizeHint is TLabel::sizeHint: an SVG with nothing over it is its document size, else
// QLabel's answer (the raster's or movie's size, or the text's), each with the margins, borders
// and padding the sheet gives the label.
func (m *Layer) labelSizeHint(w *mwin) (int, int) {
	st := w.parsed.Normal
	bw := 0.0
	if st.Border != nil {
		bw = st.Border.Width
	}
	mw := int(st.Padding[1] + st.Padding[3] + st.Margin[1] + st.Margin[3] + 2*bw)
	mh := int(st.Padding[0] + st.Padding[2] + st.Margin[0] + st.Margin[2] + 2*bw)
	switch {
	case w.svg != nil && !w.labelHasContent() && w.svg.w > 0 && w.svg.h > 0:
		return w.svg.w + mw, w.svg.h + mh
	case w.raster != nil:
		return w.raster.w + mw, w.raster.h + mh
	case w.mov != nil && w.mov.shown:
		return w.mov.w + mw, w.mov.h + mh
	}
	cw, ch := m.fontMetrics(w.fontSize, w.font)
	cols, rows := 0, max(len(w.rich.Lines), 1)
	for _, l := range w.rich.Lines {
		n := 0
		for _, r := range l {
			n += len([]rune(r.Text))
		}
		cols = max(cols, n)
	}
	return cols*cw + mw, rows*ch + mh
}

func (m *Layer) installLabelImages() {
	// getImageSize(location)
	m.fn("getImageSize", func(L *glua.LState) int {
		p := strArg(L, "getImageSize", 1, "image location")
		if p == "" {
			return warn(L, false, "image location cannot be an empty string")
		}
		info, err := m.imageInfo(p)
		if err != nil {
			return warn(L, false, "couldn't retrieve image size, is the location '%s' correct?", p)
		}
		L.Push(glua.LNumber(info.Width))
		L.Push(glua.LNumber(info.Height))
		return 2
	})
	m.fn("getLabelSizeHint", func(L *glua.LState) int {
		name := strArg(L, "getLabelSizeHint", 1, "label name")
		if name == "" {
			return warn(L, false, "label name cannot be an empty string")
		}
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label '%s' does not exist", name)
		}
		wd, ht := m.labelSizeHint(w)
		L.Push(glua.LNumber(wd))
		L.Push(glua.LNumber(ht))
		return 2
	})

	// setBackgroundImage([name,] path[, mode[, fullWindow]])
	m.fn("setBackgroundImage", func(L *glua.LState) int {
		const fn = "setBackgroundImage"
		n := L.GetTop()
		name, at := "main", 1
		hasName := n > 1 && L.Get(2).Type() == glua.LTString
		if hasName {
			strArg(L, fn, 1, "console or label name")
			at = 2
		}
		p := strArg(L, fn, at, "image path")
		mode, full := 1, false
		if at+1 <= n {
			mode = intArg(L, fn, at+1, "mode")
		}
		if at+2 <= n {
			full = boolArg(L, fn, at+2, "fullWindow")
		}
		if hasName {
			name = L.ToString(1)
		}
		if mode < 1 || mode > 5 {
			return warn(L, false, "%d is not a valid mode! Valid modes are 1 'border', 2 'center', 3 'tile', 4 'style', 5 'cover'", mode)
		}
		if mode == 5 && !full {
			return warn(L, false, "mode 'cover' is not supported for the main display - pass true as the 4th argument to apply it to the full window background instead")
		}
		if full && !(name == "" || name == "main") {
			return warn(L, false, "the full window background can only be used with the main console")
		}
		if mode != 4 {
			p = strings.ReplaceAll(p, "\\", "/")
		}
		ok := true
		switch {
		case full, name == "" || name == "main":
			m.ws.mainImage = p
			m.markDirty()
		case m.labelNamed(name) != nil:
			ok = m.setLabelImage(m.labelNamed(name), p)
		default:
			if w := m.win(name); w != nil && (w.kind == kMini || w.kind == kUser) {
				w.image = p
				m.markDirty()
			} else {
				ok = false
			}
		}
		if !ok {
			if full {
				return warn(L, false, "could not use '%s' as a full window background image", p)
			}
			return warn(L, false, "console or label '%s' not found, or '%s' could not be loaded as an image", name, p)
		}
		return pushTrue(L)
	})
	// resetBackgroundImage([name][, fullWindow])
	m.fn("resetBackgroundImage", func(L *glua.LState) int {
		const fn = "resetBackgroundImage"
		n := L.GetTop()
		name, at := "main", 1
		hasName := n > 0 && L.Get(1).Type() == glua.LTString
		if hasName {
			at = 2
		}
		full := false
		if at <= n {
			full = boolArg(L, fn, at, "fullWindow")
		}
		if hasName {
			name = L.ToString(1)
		}
		if full && !(name == "" || name == "main") {
			return warn(L, false, "the full window background can only be reset on the main console")
		}
		switch {
		case full, name == "" || name == "main":
			m.ws.mainImage = ""
			m.markDirty()
		case m.labelNamed(name) != nil:
			m.resetLabelImage(m.labelNamed(name))
		default:
			w := m.win(name)
			if w == nil || (w.kind != kMini && w.kind != kUser) {
				return warn(L, false, "console '%s' not found", name)
			}
			w.image = ""
			m.markDirty()
		}
		return pushTrue(L)
	})

	// ------------------------------------------------------------ movies
	m.fn("setMovie", func(L *glua.LState) int {
		const fn = "setMovie"
		name := strArg(L, fn, 1, "label name")
		if name == "" {
			return warn(L, false, "label name cannot be an empty string")
		}
		p := strArg(L, fn, 2, "movie (gif) path")
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label '%s' does not exist", name)
		}
		b, err := m.readImageFile(p)
		var info img.Info
		if err == nil {
			info, err = img.Movie(b)
		}
		if err != nil {
			return warn(L, false, "no valid movie found at '%s'", p)
		}
		if w.mov == nil {
			w.mov = &labelMovie{speed: 100}
		}
		w.raster = nil
		w.mov.path, w.mov.w, w.mov.h, w.mov.frames, w.mov.frame = p, info.Width, info.Height, info.Frames, 0
		w.mov.shown, w.mov.state = true, movieRunning
		w.html, w.rich = "", qss.Rich{} // QLabel::setMovie empties the text
		m.markDirty()
		return pushTrue(L)
	})
	movie := func(fn string, run func(L *glua.LState, mv *labelMovie) int) {
		m.fn(fn, func(L *glua.LState) int {
			name := strArg(L, fn, 1, "label name")
			if name == "" {
				return warn(L, false, "label name cannot be an empty string")
			}
			w := m.labelNamed(name)
			if w == nil {
				return warn(L, false, "label \"%s\" not found", name)
			}
			if w.mov == nil || !w.mov.shown {
				return warn(L, false, "no movie found at label '%s'", name)
			}
			n := run(L, w.mov)
			m.markDirty()
			return n
		})
	}
	movie("startMovie", func(L *glua.LState, mv *labelMovie) int {
		if mv.state == movieStopped {
			mv.frame = 0
		}
		mv.state = movieRunning
		return pushTrue(L)
	})
	movie("pauseMovie", func(L *glua.LState, mv *labelMovie) int {
		if mv.state == movieRunning {
			mv.state = moviePaused
		}
		return pushTrue(L)
	})
	movie("setMovieFrame", func(L *glua.LState, mv *labelMovie) int {
		f := intArgStrict(L, "setMovieFrame", 2, "movie frame number")
		if f < 0 || f >= mv.frames {
			L.Push(glua.LFalse)
			return 1
		}
		mv.frame = f
		return pushTrue(L)
	})
	movie("setMovieSpeed", func(L *glua.LState, mv *labelMovie) int {
		mv.speed = intArgStrict(L, "setMovieSpeed", 2, "movie playback speed in %")
		return pushTrue(L)
	})
	movie("scaleMovie", func(L *glua.LState, mv *labelMovie) int {
		on := true
		if L.GetTop() > 1 {
			on = boolArgOpt(L, "scaleMovie", 2, "activate/deactivate scaling movie")
		}
		mv.scaled = on
		return pushTrue(L)
	})
}

// intArgStrict is checkIntArg: a number (lua_isnumber), else Mudlet's argument error.
func intArgStrict(L *glua.LState, fn string, n int, what string) int {
	if f, ok := numberOf(L.Get(n)); ok {
		return int(f)
	}
	L.RaiseError("%s: bad argument #%d type (%s as number expected, got %s!)", fn, n, what, L.Get(n).Type().String())
	return 0
}

// boolArgOpt is checkBoolArg with isOptional.
func boolArgOpt(L *glua.LState, fn string, n int, what string) bool {
	v, ok := L.Get(n).(glua.LBool)
	if !ok {
		L.RaiseError("%s: bad argument #%d type (%s as boolean is optional, got %s!)", fn, n, what, L.Get(n).Type().String())
	}
	return bool(v)
}
