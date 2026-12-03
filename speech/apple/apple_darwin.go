// SPDX-License-Identifier: GPL-3.0-or-later

//go:build wpmu_speech && darwin && cgo

package apple

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework AVFoundation -framework Speech
#include <stdlib.h>
#include "apple.h"
*/
import "C"

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"unsafe"

	"github.com/itsnotyoutoday/waypointmu/speech"
)

// Backend is Apple Speech. Its methods run on the engine loop; macOS calls back on the
// recognizer's own queue, and those reports go to the Sink.
type Backend struct {
	h C.int

	mu   sync.Mutex
	sink speech.Sink
	req  int // the current capture; reports of another are dropped
}

var (
	regMu sync.Mutex
	reg   = map[int]*Backend{}
)

// New returns the backend (no permission is asked until Start).
func New() *Backend {
	b := &Backend{h: C.wpmuSpeechNew()}
	regMu.Lock()
	reg[int(b.h)] = b
	regMu.Unlock()
	return b
}

func (b *Backend) Name() string { return "Apple Speech" }
func (b *Backend) Key() string  { return "apple" }

// Caps: contextual strings bias recognition; segments carry word timings; on-device is required.
func (b *Backend) Caps() speech.Capabilities {
	return speech.Capabilities{Biasing: true, Words: true, OnDevice: true}
}

func (b *Backend) Version() string { return "macOS " + goString(C.wpmuSpeechOSVersion()) }

func (b *Backend) Language() string {
	cs := C.CString("")
	defer C.free(unsafe.Pointer(cs))
	return goString(C.wpmuSpeechLanguage(cs))
}

// Init checks the process can ask macOS for permission; Apple Speech loads no models.
func (b *Backend) Init(model string, sink speech.Sink) error {
	if model != "" {
		return errors.New("Apple Speech loads no models: initialise it without a path")
	}
	if p := C.wpmuSpeechCheck(); p != nil {
		return errors.New(goString(p))
	}
	b.mu.Lock()
	b.sink = sink
	b.mu.Unlock()
	return nil
}

func (b *Backend) Start(r speech.Request) error {
	b.mu.Lock()
	b.req++
	req := b.req
	b.mu.Unlock()
	lang := C.CString(r.Language)
	vocab := C.CString(strings.Join(clean(r.Vocabulary), "\n"))
	defer C.free(unsafe.Pointer(lang))
	defer C.free(unsafe.Pointer(vocab))
	C.wpmuSpeechStart(b.h, C.int(req), lang, vocab)
	return nil
}

func clean(ws []string) []string {
	out := make([]string, 0, len(ws))
	for _, w := range ws {
		if w = strings.TrimSpace(strings.ReplaceAll(w, "\n", " ")); w != "" {
			out = append(out, w)
		}
	}
	return out
}

func (b *Backend) Stop() error {
	b.mu.Lock()
	req := b.req
	b.mu.Unlock()
	C.wpmuSpeechStop(b.h, C.int(req))
	return nil
}

func (b *Backend) Cancel() error {
	b.mu.Lock()
	b.req++ // nothing more is reported for the cancelled capture
	b.mu.Unlock()
	C.wpmuSpeechCancel(b.h)
	return nil
}

func (b *Backend) Close() error {
	b.mu.Lock()
	b.req++
	b.mu.Unlock()
	C.wpmuSpeechClose(b.h)
	return nil
}

func goString(p *C.char) string {
	if p == nil {
		return ""
	}
	s := C.GoString(p)
	C.free(unsafe.Pointer(p))
	return s
}

// current returns the backend's sink when req is its current capture.
func current(h C.int, req C.int) speech.Sink {
	regMu.Lock()
	b := reg[int(h)]
	regMu.Unlock()
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if req >= 0 && int(req) != b.req {
		return nil
	}
	return b.sink
}

//export wpmuSpeechOnPartial
func wpmuSpeechOnPartial(h, req C.int, text *C.char) {
	if s := current(h, req); s != nil {
		s.Partial(C.GoString(text))
	}
}

//export wpmuSpeechOnFinal
func wpmuSpeechOnFinal(h, req C.int, text, words *C.char) {
	s := current(h, req)
	if s == nil {
		return
	}
	var ws []speech.Word
	_ = json.Unmarshal([]byte(C.GoString(words)), &ws)
	s.Final(C.GoString(text), ws)
}

//export wpmuSpeechOnState
func wpmuSpeechOnState(h, req C.int, state *C.char) {
	if s := current(h, req); s != nil {
		s.State(speech.State(C.GoString(state)))
	}
}

//export wpmuSpeechOnError
func wpmuSpeechOnError(h, req C.int, msg *C.char) {
	if s := current(h, req); s != nil {
		s.Error(C.GoString(msg))
	}
}

//export wpmuSpeechOnLevel
func wpmuSpeechOnLevel(h C.int, level C.double) {
	if s := current(h, -1); s != nil {
		s.Level(float64(level))
	}
}
