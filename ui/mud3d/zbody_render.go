// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"image"
	"runtime"
	"sync"

	"github.com/waypointmu/gmcpkg/mud3de"
)

// BodyPicture is a picture of one planet or star by itself.
type BodyPicture struct {
	W, H    int
	Zoom    float32 // 1 fits the body and its air, rings or corona in the picture; 2 shows it twice as large
	AA      bool    // two samples a side
	Workers int
	BG      [3]uint8
	Stars   bool // a few stars behind
	// Transparent leaves what the body does not cover clear, for composing it over another picture.
	Transparent bool
}

// RenderBody draws a body from a view (see NewBodyView) as a picture. The view's pxR is set from the size.
func RenderBody(b *mud3de.Body, v *BodyView, o BodyPicture) *image.NRGBA {
	W, H := o.W, o.H
	zoom := o.Zoom
	if zoom <= 0 {
		zoom = 1
	}
	quad := b.Quad / zoom
	rpx := float32(min(W, H)) / 2 / quad
	v.pxR = rpx
	img := image.NewNRGBA(image.Rect(0, 0, W, H))
	for y := 0; y < H; y++ {
		row := img.Pix[y*img.Stride:]
		for x := 0; x < W; x++ {
			if !o.Transparent {
				row[4*x], row[4*x+1], row[4*x+2], row[4*x+3] = o.BG[0], o.BG[1], o.BG[2], 255
			}
		}
	}
	if o.Stars {
		st := uint32(777)
		rnd := func() float32 { st = st*1664525 + 1013904223; return float32(st>>8) / 16777216 }
		for i := 0; i < W*H/1800; i++ {
			x, y := int(rnd()*float32(W)), int(rnd()*float32(H))
			br := rnd()
			br = 0.25 + 0.75*br*br*br
			p := img.Pix[y*img.Stride+4*x:]
			p[0], p[1], p[2] = uint8(float32(o.BG[0])+(215-float32(o.BG[0]))*br), uint8(float32(o.BG[1])+(228-float32(o.BG[1]))*br), uint8(float32(o.BG[2])+(255-float32(o.BG[2]))*br)
		}
	}
	workers := o.Workers
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	n := 1
	if o.AA {
		n = 2
	}
	cx, cy := float32(W)/2, float32(H)/2
	var wg sync.WaitGroup
	rows := make(chan int, H)
	for y := 0; y < H; y++ {
		rows <- y
	}
	close(rows)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for y := range rows {
				row := img.Pix[y*img.Stride:]
				for x := 0; x < W; x++ {
					var r, g, bb, a float32
					for sy := 0; sy < n; sy++ {
						for sx := 0; sx < n; sx++ {
							qx := (float32(x) + (float32(sx)+0.5)/float32(n) - cx) / rpx
							qy := -(float32(y) + (float32(sy)+0.5)/float32(n) - cy) / rpx
							if qx*qx+qy*qy > quad*quad*1.01 {
								continue
							}
							p := v.Shade(qx, qy)
							r, g, bb, a = r+p.R*p.A, g+p.G*p.A, bb+p.B*p.A, a+p.A
						}
					}
					if a == 0 {
						continue
					}
					k := 1 / float32(n*n)
					dst := row[4*x:]
					if o.Transparent {
						dst[0], dst[1], dst[2] = uint8(min(255, r/a*255+0.5)), uint8(min(255, g/a*255+0.5)), uint8(min(255, bb/a*255+0.5))
						dst[3] = uint8(min(255, a*k*255+0.5))
						continue
					}
					ia := 1 - a*k
					dst[0] = uint8(min(255, r*k*255+float32(dst[0])*ia+0.5))
					dst[1] = uint8(min(255, g*k*255+float32(dst[1])*ia+0.5))
					dst[2] = uint8(min(255, bb*k*255+float32(dst[2])*ia+0.5))
				}
			}
		}()
	}
	wg.Wait()
	return img
}
