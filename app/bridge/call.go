// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

// The one door in and the one door out. Every string that leaves is valid UTF-8: Swift and Kotlin
// turn anything else into an empty string or worse.

// The "code" of an error answer, beside its "error" text.
const (
	CodeUnknown   = "unknown-method"
	CodeArguments = "bad-arguments"
	CodeClosed    = "closed"
	CodeFailed    = "failed" // the method said no
	CodePanic     = "panic"  // a fault in the method: a bug to report
)

var (
	errArguments = errors.New("the arguments could not be read")
	errRelayName = errors.New("a session on your relay keeps the name its world has there")
)

// guard is the shell's listener: nothing is told after Close.
type guard struct {
	to     Listener
	closed atomic.Bool
}

func (g *guard) Event(name, payload string) {
	if !g.closed.Load() {
		g.to.Event(name, strings.ToValidUTF8(payload, "\uFFFD"))
	}
}

func marshal(v any) string {
	s, err := json.Marshal(v)
	if err != nil {
		s, _ = json.Marshal(map[string]string{"error": err.Error(), "code": CodeFailed})
	}
	if !utf8.Valid(s) { // a json.RawMessage is copied as it is
		return strings.ToValidUTF8(string(s), "\uFFFD")
	}
	return string(s)
}

func failure(code, text string) string {
	return marshal(map[string]string{"error": text, "code": code})
}

// Call runs one method. args is a JSON object of its arguments ("" for none). The answer is
// {"ok": value} or {"error": "what went wrong", "code": one of the Code constants}; Call itself
// never fails. It is safe from any goroutine, but not from inside Listener.Event.
func (b *Bridge) Call(method string, args string) (answer string) {
	if b.listener != nil && b.listener.closed.Load() {
		return failure(CodeClosed, "the app's engine is closed")
	}
	fn := b.methods[method]
	if fn == nil {
		return failure(CodeUnknown, fmt.Sprintf("%.100s is not available in this app", method))
	}
	if args == "" {
		args = "{}"
	}
	if args == describe {
		return failure(CodeArguments, errArguments.Error())
	}
	defer func() {
		if r := recover(); r != nil {
			answer = failure(CodePanic, fmt.Sprintf("%.100s failed: %.300v", method, r))
		}
	}()
	v, err := fn(json.RawMessage(args))
	switch {
	case errors.Is(err, errArguments):
		return failure(CodeArguments, err.Error())
	case err != nil:
		return failure(CodeFailed, err.Error())
	}
	return marshal(map[string]any{"ok": v})
}

// Close ends every connection. It may be called more than once, and while calls are running.
func (b *Bridge) Close() {
	b.closing.Do(func() {
		b.listener.closed.Store(true)
		b.relay.Shutdown() // the relay keeps the games
		b.own.Close()
		b.svc.Engine().Close()
		close(b.done)
		b.reports.Close()
	})
}

// Methods lists what Call knows, sorted, as a JSON array.
func (b *Bridge) Methods() string {
	names := make([]string, 0, len(b.methods))
	for n := range b.methods {
		names = append(names, n)
	}
	sort.Strings(names)
	return marshal(names)
}

// describe asks a method for its arguments instead of running it.
const describe = "\x00arguments"

// Arguments is what each method reads, as JSON {"method": {"name": "string"|"number"|"bool"|
// "list"|"object"}}: the shells check the names they send against it.
func (b *Bridge) Arguments() string {
	out := map[string]any{}
	for name, fn := range b.methods {
		out[name], _ = fn(json.RawMessage(describe))
	}
	return marshal(out)
}

func argumentKinds(t reflect.Type, into map[string]string) {
	if t.Kind() != reflect.Struct {
		return
	}
	for i := range t.NumField() {
		f := t.Field(i)
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous && tag == "" {
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			argumentKinds(ft, into)
			continue
		}
		if !f.IsExported() || tag == "-" {
			continue
		}
		if tag == "" {
			tag = f.Name
		}
		kind := "object"
		ft := f.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		switch k := ft.Kind(); {
		case k == reflect.String:
			kind = "string"
		case k == reflect.Bool:
			kind = "bool"
		case k >= reflect.Int && k <= reflect.Float64:
			kind = "number"
		case k == reflect.Slice || k == reflect.Array:
			kind = "list"
		}
		into[tag] = kind
	}
}

// take decodes a method's arguments and runs it.
func take[A any](fn func(A) (any, error)) func(json.RawMessage) (any, error) {
	return func(raw json.RawMessage) (any, error) {
		if string(raw) == describe {
			kinds := map[string]string{}
			argumentKinds(reflect.TypeFor[A](), kinds)
			return kinds, nil
		}
		var a A
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, fmt.Errorf("%w: %w", errArguments, err)
		}
		return fn(a)
	}
}
