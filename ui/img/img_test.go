// SPDX-License-Identifier: GPL-3.0-or-later

package img

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"testing"
)

func TestReadPNG(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 7, 3))); err != nil {
		t.Fatal(err)
	}
	i, err := Read(b.Bytes())
	if err != nil || i != (Info{Format: "png", Width: 7, Height: 3, Frames: 1}) {
		t.Fatalf("got %+v, %v", i, err)
	}
	if _, err := Movie(b.Bytes()); err == nil {
		t.Fatal("a PNG is no movie")
	}
}

func TestReadGIFFrames(t *testing.T) {
	pal := color.Palette{color.Black, color.White}
	g := &gif.GIF{}
	for range 3 {
		g.Image = append(g.Image, image.NewPaletted(image.Rect(0, 0, 4, 2), pal))
		g.Delay = append(g.Delay, 10)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	i, err := Movie(b.Bytes())
	if err != nil || i.Frames != 3 || i.Width != 4 || i.Height != 2 || !i.Animated() {
		t.Fatalf("got %+v, %v", i, err)
	}
}

func TestReadSVG(t *testing.T) {
	for _, c := range []struct {
		doc  string
		w, h int
	}{
		{`<svg xmlns="http://www.w3.org/2000/svg" width="30" height="12"/>`, 30, 12},
		{`<?xml version="1.0"?><svg viewBox="0 0 10 20"></svg>`, 10, 20},
		{`<svg width="1in" height="12pt"/>`, 96, 15},
		{`<svg width="100%" viewBox="0,0,8,9"/>`, 8, 9},
	} {
		i, err := Read([]byte(c.doc))
		if err != nil || i.Format != "svg" || i.Width != c.w || i.Height != c.h {
			t.Errorf("%s: got %+v, %v", c.doc, i, err)
		}
	}
	if _, err := Read([]byte("this is not an image")); err == nil {
		t.Error("text is no image")
	}
}
