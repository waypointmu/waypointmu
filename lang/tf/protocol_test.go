package tf

import (
	"fmt"
	"testing"

	"github.com/waypointmu/waypointmu/tfe"
)

type protoFake struct {
	fake
	sent []string
}

func (f *protoFake) ScriptGMCP(w, p, d string) error {
	f.sent = append(f.sent, fmt.Sprintf("gmcp|%s|%s|%s", w, p, d))
	return nil
}

func (f *protoFake) ScriptMSDP(w, n string, v any) error {
	f.sent = append(f.sent, fmt.Sprintf("msdp|%s|%s|%v", w, n, v))
	return nil
}

func TestProtocolFunctions(t *testing.T) {
	f := &protoFake{}
	h := NewHost(f)
	in := tfe.New(h)
	h.Attach(in)
	in.ExecFull(`/test gmcp('Core.Ping {"a":1}', 'w'), msdp("LIST={ a b }")`)
	want := `[gmcp|w|Core.Ping|{"a":1} msdp||LIST|[a b]]`
	if got := fmt.Sprint(f.sent); got != want {
		t.Fatalf("sent %s", got)
	}
}
