// SPDX-License-Identifier: GPL-3.0-or-later

package fetch

import (
	"context"
	"io"
)

type progressKey struct{}

// WithProgress returns a context whose downloads tell fn how many bytes of the body have come
// (Progressed). fn is called on the downloading goroutine, often, and must not block.
func WithProgress(ctx context.Context, fn func(done int)) context.Context {
	return context.WithValue(ctx, progressKey{}, fn)
}

// Progressed reports that done bytes of the body of the download made with ctx have come; 0 when
// the answer has begun. It does nothing for a context without WithProgress.
func Progressed(ctx context.Context, done int) {
	if fn, ok := ctx.Value(progressKey{}).(func(int)); ok {
		fn(done)
	}
}

// Counted reads r, reporting each part to Progressed.
func Counted(ctx context.Context, r io.Reader) io.Reader {
	if _, ok := ctx.Value(progressKey{}).(func(int)); !ok {
		return r
	}
	Progressed(ctx, 0)
	return &counted{ctx: ctx, r: r}
}

type counted struct {
	ctx context.Context
	r   io.Reader
	n   int
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.n += n
		Progressed(c.ctx, c.n)
	}
	return n, err
}
