// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/net"
)

func TestOfflineFeedAndCharset(t *testing.T) {
	l := core.NewLoop(core.LoopOptions{Workers: core.InlineWorkers})
	var text string
	var prompts int
	m := NewManager(l, func(context.Context, string) (Conn, error) { return nil, errors.New("no network") }, Options{
		OnEvent: func(s *Session, ev net.Event) {
			switch e := ev.(type) {
			case net.Text:
				text += string(e.Data)
				if string(e.Data) == "again" {
					_ = s.Feed([]byte("!")) // queued until the current data is done
				}
			case net.Prompt:
				prompts++
			}
		},
	})
	s := m.Offline("w")
	if s.State() != Closed || s.Charset() != "UTF-8" {
		t.Fatalf("offline session: %v %s", s.State(), s.Charset())
	}
	if err := s.SetCharset("cp437"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCharset("klingon"); !errors.Is(err, net.ErrUnknownCharset) {
		t.Fatalf("unknown: %v", err)
	}
	if err := s.Feed([]byte("\x80>\xff\xf9again")); err != nil {
		t.Fatal(err)
	}
	if text != "Ç>again!" || prompts != 1 || s.Charset() != "CP437" {
		t.Errorf("text %q prompts %d charset %s", text, prompts, s.Charset())
	}
	if got := m.Offline("w"); got != s {
		t.Error("Offline made a second session")
	}
	if len(Charsets()) < 40 {
		t.Errorf("charsets: %d", len(Charsets()))
	}
}
