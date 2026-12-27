// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/app/engine"
)

type nullEmit struct{}

func (nullEmit) Emit(string, any) {}

type noNet struct{}

func (noNet) RoundTrip(*http.Request) (*http.Response, error) { return nil, http.ErrNotSupported }

// A saved world's Encoding setting reaches the connection through Service.Connect.
func TestServiceConnectCarriesEncoding(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	e, err := engine.New(engine.Options{Emit: nullEmit{}, Version: "test", Home: t.TempDir(), NoRC: true, HTTP: &http.Client{Transport: noNet{}}})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	defer e.Close()
	cfg, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(e, cfg, nil)
	port := ln.Addr().(*net.TCPAddr).Port
	for _, c := range []struct{ enc, charset, source string }{
		{"latin1", "ISO-8859-1", "override"},
		{"auto", "UTF-8", "default"},
		{"cp437", "CP437", "override"},
	} {
		w, err := cfg.SaveWorld(config.World{Name: "w-" + c.enc, Host: "127.0.0.1", Port: port, Encoding: c.enc})
		if err != nil {
			t.Fatal(err)
		}
		info, err := svc.Connect(ConnectTarget{WorldID: w.ID})
		if err != nil {
			t.Fatal(err)
		}
		if info.Charset != c.charset || info.CharsetSource != c.source {
			t.Errorf("%s: %+v", c.enc, info)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
