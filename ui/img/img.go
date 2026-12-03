// SPDX-License-Identifier: GPL-3.0-or-later

// Package img reads what a front end needs to know about an image before it draws it: its
// format, its size in px and, for an animation, how many frames it has. It decodes headers only
// (and a GIF's frame list), never the pixels a front end will draw, and it never opens a file:
// callers pass the bytes they were allowed to read (docs/design/03-go-client-api.md, "Images").
package img

import (
	"bytes"
	"encoding/xml"
	"errors"
	"image"
	"image/gif"
	_ "image/jpeg" // registers JPEG with image.DecodeConfig
	_ "image/png"  // registers PNG with image.DecodeConfig
	"io"
	"math"
	"strconv"
	"strings"
)

// Info describes an image.
type Info struct {
	Format string // "png", "jpeg", "gif", "svg"
	Width  int    // px
	Height int    // px
	Frames int    // 1 for a still image; a GIF's frame count
}

// Animated reports whether the image has more than one frame.
func (i Info) Animated() bool { return i.Frames > 1 }

// ErrUnknown is the error for bytes that are no image this package reads.
var ErrUnknown = errors.New("img: not a PNG, JPEG, GIF or SVG image")

// Read describes the image in data.
func Read(data []byte) (Info, error) {
	if isSVG(data) {
		return readSVG(data)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Info{}, ErrUnknown
	}
	info := Info{Format: format, Width: cfg.Width, Height: cfg.Height, Frames: 1}
	if format == "gif" {
		g, err := gif.DecodeAll(bytes.NewReader(data))
		if err != nil || len(g.Image) == 0 {
			return Info{}, ErrUnknown
		}
		info.Frames = len(g.Image)
	}
	return info, nil
}

// Movie describes data as an animation a label can play: a GIF (any number of frames). Other
// formats are refused, as Qt's QMovie refuses them.
func Movie(data []byte) (Info, error) {
	i, err := Read(data)
	if err != nil || i.Format != "gif" {
		return Info{}, ErrUnknown
	}
	return i, nil
}

func isSVG(data []byte) bool {
	head := data[:min(len(data), 1024)]
	s := strings.ToLower(string(bytes.TrimSpace(head)))
	return strings.Contains(s, "<svg")
}

// readSVG is QSvgRenderer::defaultSize: the root's width and height (px, or the units Qt
// converts), else its viewBox's size.
func readSVG(data []byte) (Info, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	for {
		tok, err := d.Token()
		if err != nil {
			if err == io.EOF {
				return Info{}, ErrUnknown
			}
			return Info{}, ErrUnknown
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if se.Name.Local != "svg" {
			return Info{}, ErrUnknown
		}
		var w, h, vb string
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "width":
				w = a.Value
			case "height":
				h = a.Value
			case "viewBox":
				vb = a.Value
			}
		}
		var vw, vh float64
		if f := strings.FieldsFunc(vb, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' }); len(f) == 4 {
			vw, _ = strconv.ParseFloat(f[2], 64)
			vh, _ = strconv.ParseFloat(f[3], 64)
		}
		width, okW := svgLength(w)
		height, okH := svgLength(h)
		if !okW {
			width = vw
		}
		if !okH {
			height = vh
		}
		if !okW && !okH && vb == "" {
			// Qt's default for an SVG without either: 100 x 100
			width, height = 100, 100
		}
		return Info{Format: "svg", Width: int(math.Round(width)), Height: int(math.Round(height)), Frames: 1}, nil
	}
}

// svgLength converts an SVG length to px as Qt's SVG module does (96 dpi: 1in = 96px, 1pt =
// 1.25px). A percentage or nothing is no length here (the viewBox decides).
func svgLength(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasSuffix(s, "%") {
		return 0, false
	}
	units := map[string]float64{"px": 1, "pt": 1.25, "pc": 15, "in": 96, "cm": 96 / 2.54, "mm": 96 / 25.4, "em": 16, "ex": 8}
	mul := 1.0
	for u, f := range units {
		if strings.HasSuffix(s, u) {
			s, mul = strings.TrimSpace(strings.TrimSuffix(s, u)), f
			break
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return v * mul, true
}
