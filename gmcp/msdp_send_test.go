// SPDX-License-Identifier: GPL-3.0-or-later

package gmcp

import (
	"errors"
	"testing"
)

// plainSender sends GMCP only: it cannot send MSDP.
type plainSender struct{}

func (plainSender) SendGMCP(string, []byte) error { return nil }

// msdpRec sends GMCP and records the MSDP variables it is asked to send.
type msdpRec struct {
	plainSender
	name  string
	value any
	err   error
}

func (m *msdpRec) SendMSDP(_ string, name string, value any) error {
	m.name, m.value = name, value
	return m.err
}

// SendMSDP needs a Sender that can send MSDP: without one it is ErrMSDPNotAvailable; with one the
// variable reaches it, and an empty name is refused before anything is sent.
func TestSendMSDP(t *testing.T) {
	if err := New(Options{Sender: plainSender{}}).SendMSDP("s", "LIST", nil); !errors.Is(err, ErrMSDPNotAvailable) {
		t.Fatalf("a sender without MSDP: %v", err)
	}
	rec := &msdpRec{}
	st := New(Options{Sender: rec})
	if err := st.SendMSDP("s", "LIST", []any{"a"}); err != nil || rec.name != "LIST" {
		t.Fatalf("send: %v %+v", err, rec)
	}
	if list, ok := rec.value.([]any); !ok || len(list) != 1 {
		t.Fatalf("value: %#v", rec.value)
	}
	if err := st.SendMSDP("s", "", nil); err == nil {
		t.Fatal("an empty name was sent")
	}
	rec.err = ErrMSDPNotAvailable
	if err := st.SendMSDP("s", "HEALTH", 3); !errors.Is(err, ErrMSDPNotAvailable) {
		t.Fatalf("the sender's refusal: %v", err)
	}
}
