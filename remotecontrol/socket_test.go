// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin || linux || freebsd

package remotecontrol

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "rc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

func socketConfig(t *testing.T, h Host, o Options) (Config, string) {
	sock := filepath.Join(shortDir(t), "run", "remote.sock")
	return Config{Options: o, App: "test-client", Version: "1", Dir: t.TempDir(), DefaultPort: 47799, Host: h,
		Socket: sock, Bridge: "/usr/local/bin/test-client --remote-bridge"}, sock
}

func connectSocket(t *testing.T, sock string) *mcp.ClientSession {
	t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := c.Connect(context.Background(), &mcp.IOTransport{Reader: conn, Writer: conn}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// With a socket configured and no --remote-port the server listens on the socket and on no port.
func TestSocketServerAnswersAndUsesNoPort(t *testing.T) {
	cfg, sock := socketConfig(t, &fakeHost{}, Options{Inspect: true, Socket: true})
	s := Start(cfg)
	defer s.Close()
	st := s.State()
	if !st.On || st.Error != "" {
		t.Fatalf("not on: %+v", st)
	}
	if st.Port != 0 || st.TokenPath != "" || !strings.HasPrefix(st.Address, "unix:") {
		t.Fatalf("a socket server has no port and no token: %+v", st)
	}
	if !strings.Contains(st.Command, "--remote-bridge") || strings.Contains(st.Command, "Bearer") {
		t.Fatalf("the command to add it should start the bridge: %s", st.Command)
	}
	cs := connectSocket(t, sock)
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_worlds"})
	if err != nil || res.IsError {
		t.Fatalf("list_worlds: %v %+v", err, res)
	}
	// the socket and its folder are the user's alone
	if fi, _ := os.Stat(sock); fi.Mode().Perm() != 0o600 {
		t.Errorf("socket mode %v", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(filepath.Dir(sock)); fi.Mode().Perm() != 0o700 {
		t.Errorf("folder mode %v", fi.Mode().Perm())
	}
}

// An explicit --remote-port keeps the loopback server of before.
func TestPortOptionKeepsTheLoopbackServer(t *testing.T) {
	cfg, sock := socketConfig(t, &fakeHost{}, Options{Inspect: true, Socket: true})
	cfg.Port = freePort(t) // a port asked for wins over the socket
	s := Start(cfg)
	defer s.Close()
	if st := s.State(); st.Port != cfg.Port || !strings.HasPrefix(st.Address, "http://127.0.0.1:") {
		t.Fatalf("%+v", st)
	}
	if _, err := os.Stat(sock); err == nil {
		t.Fatal("a socket was made though a port was asked for")
	}
}

// Closing the server removes the socket, and a second window of the same program is told so.
func TestSocketIsRemovedAndNotTakenTwice(t *testing.T) {
	cfg, sock := socketConfig(t, &fakeHost{}, Options{Inspect: true, Socket: true})
	s := Start(cfg)
	second := Start(cfg)
	if st := second.State(); st.On || !strings.Contains(st.Error, "already") {
		t.Fatalf("a second server on the same socket: %+v", st)
	}
	s.Close()
	if _, err := os.Stat(sock); err == nil {
		t.Fatal("the socket was left behind")
	}
	// a socket file nobody answers on is replaced
	if err := os.WriteFile(sock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s3 := Start(cfg)
	defer s3.Close()
	if !s3.State().On {
		t.Fatalf("a stale socket file stopped it: %+v", s3.State())
	}
}

// A folder that is another user's, or too open, is refused or tightened.
func TestSocketFolderIsTightenedAndLongPathRefused(t *testing.T) {
	dir := filepath.Join(shortDir(t), "run")
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	os.Chmod(dir, 0o777)
	l, err := listenSocket(filepath.Join(dir, "r.sock"))
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("an open folder was not tightened: %v", fi.Mode().Perm())
	}
	long := filepath.Join(shortDir(t), strings.Repeat("x", 120), "r.sock")
	if _, err := listenSocket(long); err == nil {
		t.Error("a path too long for a socket was accepted")
	}
}

// The peer check: connections from another user are dropped. The test runs as one user, so it asks
// the listener to expect a different one.
func TestSocketDropsAnotherUsersConnection(t *testing.T) {
	sock := filepath.Join(shortDir(t), "a.sock")
	raw, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	p := &peerListener{UnixListener: raw, uid: os.Getuid() + 1} // pretend we are someone else
	got := make(chan net.Conn, 1)
	go func() {
		c, err := p.Accept()
		if err == nil {
			got <- c
		}
	}()
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	select {
	case <-got:
		t.Fatal("a connection from a different user was accepted")
	case <-time.After(300 * time.Millisecond):
	}
	// the same user is accepted (on a socket of its own: the first Accept is still looping)
	sock2 := filepath.Join(shortDir(t), "b.sock")
	raw2, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock2, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer raw2.Close()
	p2 := &peerListener{UnixListener: raw2, uid: os.Getuid()}
	go func() {
		c, err := p2.Accept()
		if err == nil {
			got <- c
		}
	}()
	c2, err := net.Dial("unix", sock2)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("this user's connection was refused")
	}
}

// Bridge is a byte copy between stdio and the socket: an MCP client over the pipe pair reaches the server.
func TestBridgeCarriesASession(t *testing.T) {
	cfg, sock := socketConfig(t, &fakeHost{}, Options{Inspect: true, Socket: true})
	s := Start(cfg)
	defer s.Close()

	inR, inW := io.Pipe()   // what the tool writes
	outR, outW := io.Pipe() // what the tool reads
	go Bridge(sock, inR, outW)
	c := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	cs, err := c.Connect(context.Background(), &mcp.IOTransport{Reader: outR, Writer: inW}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	if _, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_worlds"}); err != nil {
		t.Fatal(err)
	}
	if err := Bridge(filepath.Join(shortDir(t), "none.sock"), strings.NewReader(""), io.Discard); err == nil || !strings.Contains(err.Error(), "--remote-inspect") {
		t.Fatalf("a bridge with nothing to reach should say how to start it: %v", err)
	}
}

// Without --remote-socket the default is the port, so any MCP client that takes a URL can connect.
func TestDefaultIsThePortNotTheSocket(t *testing.T) {
	cfg, sock := socketConfig(t, &fakeHost{}, Options{Inspect: true})
	cfg.DefaultPort = freePort(t)
	s := Start(cfg)
	defer s.Close()
	st := s.State()
	if !st.On || st.Port != cfg.DefaultPort || !strings.HasPrefix(st.Address, "http://127.0.0.1:") || st.TokenPath == "" {
		t.Fatalf("%+v", st)
	}
	if _, err := os.Stat(sock); err == nil {
		t.Fatal("a socket was made without being asked for")
	}
}

func TestEnvironmentAsksForTheSocket(t *testing.T) {
	t.Setenv("WPMU_REMOTE_SOCKET", "1")
	cfg, _ := socketConfig(t, &fakeHost{}, Options{Inspect: true})
	s := Start(cfg)
	defer s.Close()
	if !strings.HasPrefix(s.State().Address, "unix:") {
		t.Fatalf("%+v", s.State())
	}
}

// Two accounts each running the program want the same default port. The second gets a free one that is
// kept for it, so the address it gave `claude mcp add` is the same next time.
func TestDefaultPortFallsBackAndIsRemembered(t *testing.T) {
	cfg, _ := socketConfig(t, &fakeHost{}, Options{Inspect: true})
	hold, err := net.Listen("tcp4", "127.0.0.1:0") // another account's server holds the default
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	cfg.DefaultPort = hold.Addr().(*net.TCPAddr).Port
	s := Start(cfg)
	st := s.State()
	if !st.On || st.Port == cfg.DefaultPort || st.Port == 0 {
		t.Fatalf("a taken default must not stop it: %+v", st)
	}
	first := st.Port
	s.Close()
	s2 := Start(cfg)
	defer s2.Close()
	if s2.State().Port != first {
		t.Fatalf("the remembered port was not reused: %d, want %d", s2.State().Port, first)
	}
	// a port that was asked for is never swapped
	cfg2, _ := socketConfig(t, &fakeHost{}, Options{Inspect: true})
	cfg2.Port = cfg.DefaultPort
	if s3 := Start(cfg2); s3.State().On || !strings.Contains(s3.State().Error, "not free") {
		t.Fatalf("an explicit port that is taken must fail: %+v", s3.State())
	}
}
