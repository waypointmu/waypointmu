// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

// A PNG writer for the pictures here: one filter for every row and the fastest compression, which
// is several times quicker than image/png and suits flat-shaded drawings on a clear ground.

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"sync"

	"github.com/klauspost/compress/zlib"
)

type pngWriter struct {
	z   *zlib.Writer
	row []byte
}

var pngWriters = sync.Pool{New: func() any {
	z, _ := zlib.NewWriterLevel(nil, zlib.BestSpeed)
	return &pngWriter{z: z}
}}

func chunk(out *bytes.Buffer, name string, data []byte) {
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(data)))
	out.Write(n[:])
	start := out.Len()
	out.WriteString(name)
	out.Write(data)
	binary.BigEndian.PutUint32(n[:], crc32.ChecksumIEEE(out.Bytes()[start:]))
	out.Write(n[:])
}

// encodePNG writes an 8-bit RGBA PNG.
func encodePNG(img *image.NRGBA) []byte {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	p := pngWriters.Get().(*pngWriter)
	defer pngWriters.Put(p)
	var data bytes.Buffer
	p.z.Reset(&data)
	if cap(p.row) < 1+4*w {
		p.row = make([]byte, 1+4*w)
	}
	row := p.row[:1+4*w]
	for y := range h {
		cur := img.Pix[y*img.Stride:][:4*w]
		row[0] = 2 // Up
		if y == 0 {
			copy(row[1:], cur)
		} else {
			up := img.Pix[(y-1)*img.Stride:][:4*w]
			for i, v := range cur {
				row[1+i] = v - up[i]
			}
		}
		_, _ = p.z.Write(row) // to memory
	}
	_ = p.z.Close()
	out := bytes.NewBuffer(make([]byte, 0, data.Len()+57))
	out.WriteString("\x89PNG\r\n\x1a\n")
	var head [13]byte
	binary.BigEndian.PutUint32(head[0:], uint32(w))
	binary.BigEndian.PutUint32(head[4:], uint32(h))
	head[8], head[9] = 8, 6 // 8 bits, RGBA
	chunk(out, "IHDR", head[:])
	chunk(out, "IDAT", data.Bytes())
	chunk(out, "IEND", nil)
	return out.Bytes()
}
