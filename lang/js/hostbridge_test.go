//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/perm"
)

type fakeMedia struct {
	plays   []MediaRequest
	stops   []string
	failing error
}

func (f *fakeMedia) Play(world string, r MediaRequest) (string, error) {
	f.plays = append(f.plays, r)
	if f.failing != nil {
		return "", f.failing
	}
	return "m1", nil
}
func (f *fakeMedia) Stop(world, h string) error { f.stops = append(f.stops, h); return nil }

const wavName = `"hit.wav"`

// The permission is checked before anything crosses, and the denial text is the usual one.
func TestMediaPermissionFirst(t *testing.T) {
	c := newClientRig(t)
	m := &fakeMedia{}
	c.rs.o.Media = m
	c.answer = perm.DenyAnswer
	r := c.extension(false, "someone/snd", `export function start() {}`)
	got := c.run(r, `wpmu.media.play("https://example.org/a.mp3")`)
	if !strings.Contains(got, "permission") || len(m.plays) != 0 {
		t.Fatalf("%s %v", got, m.plays)
	}
	if got := c.run(r, `wpmu.media.stop("m1")`); !strings.Contains(got, "permission") || len(m.stops) != 0 {
		t.Fatalf("stop: %s", got)
	}
}

// A file of the package's own crosses as bytes and a type, an address only when net allows it, and a
// handle is stopped by its owner alone.
func TestMediaTypedRequestsAndOwnership(t *testing.T) {
	c := newClientRig(t)
	m := &fakeMedia{}
	c.rs.o.Media = m
	r := c.extension(false, "someone/snd", `export function start() {}`, perm.Media, perm.Net("example.org"))
	if got := c.run(r, `wpmu.fs.write(`+wavName+`, "RIFFxxxx")`); strings.Contains(got, "error") {
		t.Skip("fs.write unavailable here: " + got)
	}
	if got := c.run(r, `wpmu.media.play(`+wavName+`, {volume: 0.5, loop: true})`); got != `"m1"` {
		t.Fatalf("play file: %s", got)
	}
	p := m.plays[0]
	if p.URL != "" || string(p.Data) != "RIFFxxxx" || p.MIME != "audio/wav" || p.Volume != 0.5 || !p.Loop {
		t.Fatalf("%+v", p)
	}
	if got := c.run(r, `wpmu.media.play("https://example.org/a.mp3")`); got != `"m1"` || m.plays[1].URL != "https://example.org/a.mp3" || m.plays[1].Data != nil {
		t.Fatalf("url: %s %+v", got, m.plays[1])
	}
	for _, bad := range []string{`wpmu.media.play("http://example.org/a.mp3")`, `wpmu.media.play("file:///etc/passwd")`, `wpmu.media.play("x.txt")`, `wpmu.media.play(` + wavName + `, {volume: 2})`} {
		n := len(m.plays)
		if got := c.run(r, bad); !strings.Contains(got, "error") || len(m.plays) != n {
			t.Fatalf("%s -> %s", bad, got)
		}
	}
	if got := c.run(r, `wpmu.media.play("https://other.example/a.mp3")`); !strings.Contains(got, "error") || len(m.plays) != 2 {
		t.Fatalf("net: %s", got)
	}
	other := c.extension(false, "someone/other", `export function start() {}`, perm.Media)
	if got := c.run(other, `wpmu.media.stop("m1")`); !strings.Contains(got, "no such sound") || len(m.stops) != 0 {
		t.Fatalf("others' handle: %s", got)
	}
	if got := c.run(r, `wpmu.media.stop("m1")`); got != "null" || len(m.stops) != 1 {
		t.Fatalf("stop: %s", got)
	}
}

func TestMediaHostErrorAndAbsent(t *testing.T) {
	c := newClientRig(t)
	r := c.extension(false, "someone/snd", `export function start() {}`, perm.Media, perm.Net("example.org"))
	if got := c.run(r, `wpmu.media.play("https://example.org/a.mp3")`); !strings.Contains(got, "not available in this client") {
		t.Fatalf("absent: %s", got)
	}
	c.rs.o.Media = &fakeMedia{failing: errors.New("needs a user action in the window first")}
	if got := c.run(r, `wpmu.media.play("https://example.org/a.mp3")`); !strings.Contains(got, "needs a user action") {
		t.Fatalf("host error: %s", got)
	}
}

// A host with Deliver gets the bytes after a save; one without is unchanged.
type deliveringPanels struct {
	fakePanels
	got map[string]string
}

func (d *deliveringPanels) Deliver(p string, b []byte) error {
	d.got[p] = string(b)
	return nil
}

func TestDialogDeliverAfterSave(t *testing.T) {
	c := newClientRig(t)
	dp := &deliveringPanels{got: map[string]string{}}
	dir := realTemp(t)
	dp.save = dir + "/out.txt"
	c.dlgs.Host = dp
	r := c.extension(true, "waypointmu/object-editor-client", `export function start() {}`, dialogCaps...)
	if got := c.run(r, `wpmu.dialog.saveFile({text: "hello"})`); strings.Contains(got, "error") {
		t.Fatal(got)
	}
	if dp.got[dp.save] != "hello" {
		t.Fatalf("%v", dp.got)
	}
	if got := c.run(r, `wpmu.dialog.writeFile(`+jstr(dp.save)+`, "again")`); strings.Contains(got, "error") || dp.got[dp.save] != "again" {
		t.Fatalf("%s %v", got, dp.got)
	}
}

// clipboard.set: a game's package is refused before the host is called; the host's own error text
// (the browser's "needs a user action in the window first") reaches the script unchanged.
func TestClipboardDeniedFirstAndErrorsMap(t *testing.T) {
	c := newClientRig(t)
	var texts []string
	var fail error
	c.rs.o.Clipboard = func(world, text string) error { texts = append(texts, text); return fail }
	w := c.mustLoad("w", "waypointmu/inworld", `export function start() {}`)
	if got := c.run(w, `wpmu.clipboard.set("x")`); !strings.Contains(got, "permission denied") || len(texts) != 0 {
		t.Fatalf("%s %v", got, texts)
	}
	r := c.extension(false, "someone/clip", `export function start() {}`)
	if got := c.run(r, `wpmu.clipboard.set("hi")`); got != "true" || len(texts) != 1 || texts[0] != "hi" {
		t.Fatalf("%s %v", got, texts)
	}
	fail = errors.New("needs a user action in the window first")
	if got := c.run(r, `wpmu.clipboard.set("hi")`); !strings.Contains(got, "needs a user action in the window first") {
		t.Fatalf("%s", got)
	}
}
