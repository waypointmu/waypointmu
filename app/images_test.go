// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"bytes"
	"image"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/app/engine"
	"github.com/waypointmu/waypointmu/media/picture"
)

type nopEmit struct{}

func (nopEmit) Emit(string, any) {}

// FetchImage takes the mode from the session's saved world, else the global setting, and the game's
// own host from the world: a game on the loopback address serves pictures from there over plain http.
func TestFetchImageResolvesWorldMode(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		var b bytes.Buffer
		_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 5, 4)))
		_, _ = w.Write(b.Bytes())
	}))
	defer srv.Close()
	game, err := net.Listen("tcp", "127.0.0.1:0") // the game's telnet port; it only has to accept
	if err != nil {
		t.Fatal(err)
	}
	defer game.Close()
	go func() {
		for {
			c, err := game.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	home := t.TempDir()
	e, err := engine.New(engine.Options{Emit: nopEmit{}, Version: "test", Home: home, DataDir: filepath.Join(home, ".wpmu"), NoRC: true})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	defer e.Close()
	cfg, err := config.Open(filepath.Join(home, "cfg"))
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(e, cfg, nil)
	svc.pics = picture.New(picture.Config{Dir: filepath.Join(home, "pics")})
	w, err := cfg.SaveWorld(config.World{Name: "Testgame", Host: "127.0.0.1", Port: game.Addr().(*net.TCPAddr).Port})
	if err != nil {
		t.Fatal(err)
	}
	si, err := svc.Connect(ConnectTarget{WorldID: w.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, picPort, _ := net.SplitHostPort(srv.Listener.Addr().String())
	src := "http://127.0.0.1:" + picPort + "/x.png"
	if _, err := strconv.Atoi(picPort); err != nil {
		t.Fatal(err)
	}

	r, err := svc.FetchImage(si.ID, src)
	if err != nil || r.W != 5 || r.H != 4 || r.Mime != "image/png" {
		t.Fatalf("default (auto): %+v %v", r, err)
	}
	// the world's setting beats the global one, and a cache hit still honours it
	w.Images = "off"
	if _, err := cfg.SaveWorld(w); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.FetchImage(si.ID, src); err == nil || err.Error() != "pictures are off for this world" {
		t.Fatalf("world off: %v", err)
	}
	w.Images = "https"
	if _, err := cfg.SaveWorld(w); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.FetchImage(si.ID, src); err == nil || err.Error() != "not an https address" {
		t.Fatalf("world https: %v", err)
	}
	// "" follows the global setting
	w.Images = ""
	if _, err := cfg.SaveWorld(w); err != nil {
		t.Fatal(err)
	}
	st := cfg.Settings()
	st.Images = "off"
	if err := cfg.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.FetchImage(si.ID, src); err == nil || err.Error() != "pictures are off for this world" {
		t.Fatalf("global off: %v", err)
	}
	st.Images = "bogus"
	if cfg.SaveSettings(st) == nil {
		t.Fatal("a bad images setting was saved")
	}
	if _, err := svc.FetchImage("nobody", src); err == nil {
		t.Fatal("unknown world")
	}
	if hits != 1 {
		t.Fatalf("%d network fetches, want 1 (the rest refused or cached)", hits)
	}
}
