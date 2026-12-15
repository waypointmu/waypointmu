// SPDX-License-Identifier: GPL-3.0-or-later

package gmcp

import (
	"reflect"
	"testing"
)

type bodyRec struct{ got [][]any }

func (b *bodyRec) Emit(_, name string, args ...any) {
	if name == "gmcp.Comm.Channel.Text" {
		b.got = append(b.got, args)
	}
}

// Two messages of one name back to back: each event carries its own message's body.
func TestEmitCarriesTheMessagesBody(t *testing.T) {
	r := &bodyRec{}
	s := New(Options{Emitter: r})
	for _, m := range []string{`Comm.Channel.Text {"text":"one"}`, `Comm.Channel.Text {"text":"two"}`, `Comm.Channel.Text`} {
		if _, err := s.Feed("w", []byte(m)); err != nil {
			t.Fatal(err)
		}
	}
	want := [][]any{
		{"gmcp.Comm.Channel.Text", map[string]any{"text": "one"}},
		{"gmcp.Comm.Channel.Text", map[string]any{"text": "two"}},
		{"gmcp.Comm.Channel.Text", nil},
	}
	if !reflect.DeepEqual(r.got, want) {
		t.Fatalf("%#v", r.got)
	}
}
