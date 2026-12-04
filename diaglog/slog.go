// SPDX-License-Identifier: GPL-3.0-or-later

package diaglog

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
)

// Handler tees a program's slog records into the log (warnings and errors at every level but off,
// info at normal, debug at verbose) and passes them on to next (which may be nil).
func Handler(next slog.Handler, l *Log, cat string) slog.Handler {
	return &handler{next: next, l: l, cat: cat}
}

type handler struct {
	next  slog.Handler
	l     *Log
	cat   string
	attrs []slog.Attr
	group string
}

func sevOf(lv slog.Level) Severity {
	switch {
	case lv >= slog.LevelError:
		return Error
	case lv >= slog.LevelWarn:
		return Warn
	case lv >= slog.LevelInfo:
		return Info
	}
	return Debug
}

func (h *handler) Enabled(ctx context.Context, lv slog.Level) bool {
	return h.l.Keeps(sevOf(lv)) || (h.next != nil && h.next.Enabled(ctx, lv))
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	if sev := sevOf(r.Level); h.l.Keeps(sev) {
		var b strings.Builder
		b.WriteString(r.Message)
		add := func(a slog.Attr) {
			k := a.Key
			if h.group != "" {
				k = h.group + "." + k
			}
			fmt.Fprintf(&b, " %s=%v", k, a.Value.Resolve())
		}
		for _, a := range h.attrs {
			add(a)
		}
		r.Attrs(func(a slog.Attr) bool { add(a); return true })
		h.l.Write(sev, h.cat, "", b.String(), nil)
	}
	if h.next != nil && h.next.Enabled(ctx, r.Level) {
		return h.next.Handle(ctx, r)
	}
	return nil
}

func (h *handler) WithAttrs(as []slog.Attr) slog.Handler {
	c := *h
	c.attrs = append(append([]slog.Attr{}, h.attrs...), as...)
	if h.next != nil {
		c.next = h.next.WithAttrs(as)
	}
	return &c
}

func (h *handler) WithGroup(name string) slog.Handler {
	c := *h
	if c.group != "" {
		c.group += "." + name
	} else {
		c.group = name
	}
	if h.next != nil {
		c.next = h.next.WithGroup(name)
	}
	return &c
}
