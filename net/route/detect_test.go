// SPDX-License-Identifier: GPL-3.0-or-later

package route

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func dialer(cfg *tls.Config) func(context.Context, string, int, bool, bool) (net.Conn, error) {
	return func(ctx context.Context, host string, port int, useTLS, _ bool) (net.Conn, error) {
		addr := net.JoinHostPort(host, strconv.Itoa(port))
		if useTLS {
			return (&tls.Dialer{Config: cfg}).DialContext(ctx, "tcp", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
}

// A silent HTTP port is found to be a WebSocket; a silent TLS one is upgraded to TLS, and with a WebSocket
// behind it to a secure WebSocket; a refused certificate ends the attempt.
func TestDetect(t *testing.T) {
	game := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"telnet"}})
		if err != nil {
			return
		}
		for {
			if _, _, err := c.Read(r.Context()); err != nil {
				return
			}
		}
	})
	plain, secure := httptest.NewServer(game), httptest.NewTLSServer(game)
	defer plain.Close()
	defer secure.Close()
	trust := secure.Client().Transport.(*http.Transport).TLSClientConfig
	for _, c := range []struct {
		name string
		s    *httptest.Server
		cfg  *tls.Config
		want string
	}{{"ws", plain, nil, KindWS}, {"wss", secure, trust, KindWSS}, {"bad certificate", secure, &tls.Config{}, ""}} {
		f, err := Connect(context.Background(), Probe{Host: "127.0.0.1", Port: c.s.Listener.Addr().(*net.TCPAddr).Port,
			Mode: ModeUpgrade, Silence: 200 * time.Millisecond, Dial: dialer(c.cfg)})
		if c.want == "" {
			if !BadCertificate(err) {
				t.Fatalf("%s: %v %+v", c.name, err, f)
			}
			continue
		}
		if err != nil || f.Kind != c.want {
			t.Fatalf("%s: %v %+v", c.name, err, f)
		}
		f.Conn.Close()
	}
}
