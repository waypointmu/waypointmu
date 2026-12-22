// SPDX-License-Identifier: GPL-3.0-or-later

// Package remotecontrol is a local MCP server by which a developer's tool on the same computer
// (Claude Code) can look into a running client and, when allowed, act in it. The desktop client
// and wpmu share it; each supplies a Host.
//
// The rules:
//   - It is off unless the program was started with --remote-inspect or --remote-act, or the
//     player typed /remote and confirmed it (control.go). No setting, script call, package
//     permission, game message or tool starts or widens it.
//   - It listens on a Unix socket private to the user (the default where sockets work), or on
//     127.0.0.1 only, on the port given with --remote-port or not at all.
//   - On a socket only the user's own processes can connect. On the port every request needs the
//     bearer token (256 random bits, a 0600 file in a 0700 folder), and a browser page (an Origin
//     that is not this computer) and a foreign Host are refused.
//   - Acting needs --remote-act.
//   - What goes out is redacted (scrub.go). There is no tool for a shell, for evaluating code or
//     for files, and a line sent to a game is sent to the game, never run as a client command.
//   - Every request is written to a log, and the client shows that the server is on.
package remotecontrol

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/waypointmu/waypointmu/devtools"
)

// Options are what the program was started with.
type Options struct {
	Inspect bool
	Act     bool // implies Inspect
	Port    int  // 0: the client's default
	// Socket asks for the private Unix socket instead of the loopback port (--remote-socket, or
	// WPMU_REMOTE_SOCKET=1 in the environment, which an administrator can set for everyone). Claude
	// Code reaches it through the program's --remote-bridge; a tool that only takes a URL cannot.
	Socket bool
}

// On reports whether a server was asked for.
func (o Options) On() bool { return o.Inspect || o.Act }

// Usage describes the options for a program's help.
const Usage = `  --remote-inspect  let a tool on this computer (Claude Code) look into the running client over a local MCP server
  --remote-act      the same, and let it send lines, switch views and operate controls
  --remote-port N   the port for it on 127.0.0.1 (default: a port of your own, the same each time)
  --remote-socket   use a socket only your own account can open instead of a port (Claude Code reaches it through --remote-bridge)`

// ParseArgs takes the remote-control options out of a command line and returns the rest.
func ParseArgs(args []string) (Options, []string, error) {
	var o Options
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--remote-inspect":
			o.Inspect = true
		case a == "--remote-act":
			o.Inspect, o.Act = true, true
		case a == "--remote-socket":
			o.Socket = true
		case a == "--remote-port" || strings.HasPrefix(a, "--remote-port="):
			v, ok := strings.CutPrefix(a, "--remote-port=")
			if !ok {
				if i+1 >= len(args) {
					return Options{}, args, errors.New("--remote-port needs a number")
				}
				i++
				v = args[i]
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 65535 {
				return Options{}, args, fmt.Errorf("--remote-port %q is not a port", v)
			}
			o.Port = n
		default:
			rest = append(rest, a)
		}
	}
	return o, rest, nil
}

// Config is what a client gives Start.
type Config struct {
	Options
	App         string // the MCP server's name, and the name of its files
	Version     string
	Dir         string // the client's data folder
	DefaultPort int
	// Socket is the path of a Unix socket for the server, in the user's own run folder. Where
	// sockets work and no --remote-port was given, the server listens there and nowhere else: only
	// this user's own processes can connect (the folder is 0700, the socket 0600, and every
	// connection's user is checked), so two accounts on one machine cannot reach each other's
	// client and no port is taken. Claude Code reaches it through `<program> --remote-bridge`.
	// "" (or a --remote-port) is the loopback port as before.
	Socket string
	// Bridge is how Claude Code is told to start the bridge: the program and its argument.
	Bridge string
	Host   Host
	// Changed is called, from any goroutine, after every request and when the state changes: the
	// client redraws its marker from State.
	Changed func()
}

// Call is one request as the log keeps it. No arguments are kept but the world's name.
type Call struct {
	T     int64  `json:"t"`
	Name  string `json:"name"`
	World string `json:"world,omitempty"`
	OK    bool   `json:"ok"`
	Err   string `json:"err,omitempty"`
	// Act marks a call of a tool that changes things; Detail is what it was asked and Answer a clip
	// of what it said (both cleaned), for the activity log.
	Act    bool   `json:"act,omitempty"`
	Detail string `json:"-"`
	Answer string `json:"-"`
}

// State is what the client shows. The token is never part of it.
type State struct {
	Asked     bool   `json:"asked"` // started with the options
	On        bool   `json:"on"`    // listening
	Act       bool   `json:"act"`
	Port      int    `json:"port"`
	Address   string `json:"address"`
	TokenPath string `json:"tokenPath"`
	Command   string `json:"command"` // adds the server to Claude Code
	Error     string `json:"error,omitempty"`
	Requests  int    `json:"requests"`
	Calls     []Call `json:"calls"` // newest last
}

// Server is a running (or failed) remote-control server.
type Server struct {
	cfg   Config
	port  int
	token string

	srv    *http.Server
	detach func()
	ln     net.Listener // the socket's listener, when it listens on one
	socket string       // the socket's path, when it does
	done   chan struct{}

	mu       sync.Mutex
	failed   string
	closed   bool
	requests int
	calls    []Call
}

const (
	maxCalls   = 50
	maxLogSize = 1 << 20
	maxRequest = 1 << 20
)

// Start starts the server the options ask for. It returns nil when they ask for none. When it
// cannot listen it returns a Server whose State says why: another port is never chosen.
func Start(cfg Config) *Server {
	if !cfg.On() || cfg.Host == nil {
		return nil
	}
	s := &Server{cfg: cfg, port: cfg.Port}
	s.cfg.Inspect = true
	if s.port == 0 {
		s.port = cfg.DefaultPort
	}
	fail := func(err error) *Server {
		s.failed = err.Error()
		s.write(Call{T: time.Now().UnixMilli(), Name: "start", Err: s.failed})
		return s
	}
	if s.usesSocket() {
		return startSocket(s, fail)
	}
	tok, err := s.loadToken()
	if err != nil {
		return fail(fmt.Errorf("the token file could not be made: %w", err))
	}
	s.token = tok
	ln, err := s.listenPort()
	if err != nil {
		return fail(err)
	}
	s.port = ln.Addr().(*net.TCPAddr).Port
	server := s.build()
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{})
	mux := http.NewServeMux()
	mux.Handle("/mcp", s.guard(http.MaxBytesHandler(h, maxRequest)))
	s.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	// the traffic is recorded from now on, as while Developer Tools is open
	if hub := cfg.Host.DevTools(); hub != nil {
		s.detach = hub.Attach(func(devtools.Msg) {})
	}
	go func() { _ = s.srv.Serve(ln) }()
	s.write(Call{T: time.Now().UnixMilli(), Name: "start", OK: true})
	return s
}

// Close stops the server.
func (s *Server) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	closed := s.closed
	s.closed = true
	s.mu.Unlock()
	if closed {
		return
	}
	if s.detach != nil {
		s.detach()
	}
	if s.ln != nil {
		_ = s.ln.Close()
		_ = os.Remove(s.socket)
	}
	if s.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if s.srv.Shutdown(ctx) != nil {
			_ = s.srv.Close()
		}
	}
}

// Dir is the folder the token and the log are kept in.
func (s *Server) dir() string       { return filepath.Join(s.cfg.Dir, "remote-control") }
func (s *Server) tokenPath() string { return filepath.Join(s.dir(), s.cfg.App+"-token") }
func (s *Server) logPath() string   { return filepath.Join(s.dir(), s.cfg.App+"-activity.log") }

// loadToken reads the kept token or makes one, so that one `claude mcp add` stays valid.
func (s *Server) loadToken() (string, error) {
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(s.dir(), 0o700); err != nil {
		return "", err
	}
	p := s.tokenPath()
	if st, err := os.Lstat(p); err == nil {
		if !st.Mode().IsRegular() {
			return "", fmt.Errorf("%s is not a plain file", p)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return "", err
		}
		if t := strings.TrimSpace(string(b)); len(t) == 64 {
			return t, os.Chmod(p, 0o600)
		}
		if err := os.Remove(p); err != nil {
			return "", err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(raw)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	if _, err = f.WriteString(tok + "\n"); err != nil {
		f.Close()
		return "", err
	}
	return tok, f.Close()
}

// State is what to show.
func (s *Server) State() State {
	if s == nil {
		return State{Calls: []Call{}}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := State{Asked: true, On: s.failed == "" && !s.closed, Act: s.cfg.Act, Port: s.port, Error: s.failed,
		Address: fmt.Sprintf("http://127.0.0.1:%d/mcp", s.port), TokenPath: s.tokenPath(), Requests: s.requests,
		Calls: append([]Call{}, s.calls...)}
	if s.usesSocket() {
		st.Port, st.Address, st.TokenPath = 0, "unix:"+s.cfg.Socket, ""
		st.Command = fmt.Sprintf(`claude mcp add --scope user %s -- %s`, s.cfg.App, s.cfg.Bridge)
		return st
	}
	st.Command = fmt.Sprintf(`claude mcp add --scope user --transport http %s %s --header "Authorization: Bearer $(cat %s)"`,
		s.cfg.App, st.Address, shellQuote(st.TokenPath))
	return st
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// write appends one line to the log file.
func (s *Server) write(c Call) {
	if os.MkdirAll(s.dir(), 0o700) != nil {
		return
	}
	p := s.logPath()
	if st, err := os.Stat(p); err == nil && st.Size() > maxLogSize {
		_ = os.Rename(p, p+".1")
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	result := "ok"
	if !c.OK {
		result = "refused: " + c.Err
	}
	label := ""
	if c.Act {
		label = " ACT"
	}
	line := fmt.Sprintf("%s%s %s world=%q %s", time.UnixMilli(c.T).Format(time.RFC3339), label, c.Name, c.World, result)
	if c.Detail != "" {
		line += " asked=" + c.Detail
	}
	if c.Answer != "" {
		line += " answer=" + strconv.Quote(c.Answer)
	}
	fmt.Fprintln(f, line)
}

// record logs a request and tells the client.
func (s *Server) record(name, world string, err error) {
	s.recordDetail(name, world, err, false, "", "")
}

// recordDetail is record for a tool: act says it changes things, detail what it was asked and
// answer a clip of what it said.
func (s *Server) recordDetail(name, world string, err error, act bool, detail, answer string) {
	c := Call{T: time.Now().UnixMilli(), Name: name, World: clip(oneLine(world), 80), OK: err == nil, Act: act, Detail: detail, Answer: answer}
	if err != nil {
		c.Err = clip(oneLine(err.Error()), 200)
	}
	s.mu.Lock()
	s.requests++
	s.calls = append(s.calls, c)
	if len(s.calls) > maxCalls {
		s.calls = s.calls[len(s.calls)-maxCalls:]
	}
	s.write(c)
	s.mu.Unlock()
	if s.cfg.Changed != nil {
		s.cfg.Changed()
	}
}

func isLocalHost(h string) bool {
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	h = strings.ToLower(strings.Trim(h, "[]"))
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

// guard is the door.
func (s *Server) guard(next http.Handler) http.Handler {
	want := []byte(s.token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refuse := func(code int, why string) {
			s.record("http "+r.Method, "", errors.New(why))
			http.Error(w, why, code)
		}
		if o := r.Header.Get("Origin"); o != "" {
			u, err := url.Parse(o)
			if err != nil || u.Host == "" || !isLocalHost(u.Host) {
				refuse(http.StatusForbidden, "forbidden origin")
				return
			}
		}
		if !isLocalHost(r.Host) {
			refuse(http.StatusForbidden, "forbidden host")
			return
		}
		got := r.Header.Get("Authorization")
		if len(want) == 0 || len(got) < 7 || !strings.EqualFold(got[:7], "bearer ") ||
			subtle.ConstantTimeCompare([]byte(strings.TrimSpace(got[7:])), want) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+s.cfg.App+`"`)
			refuse(http.StatusUnauthorized, "unauthorized")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// usesSocket says the server is, or would be, on the Unix socket.
func (s *Server) usesSocket() bool {
	want := s.cfg.Options.Socket || os.Getenv("WPMU_REMOTE_SOCKET") == "1"
	return want && s.cfg.Socket != "" && s.cfg.Port == 0 && socketSupported
}

func (s *Server) portFile() string { return filepath.Join(s.dir(), s.cfg.App+"-port") }

func listen4(port int) (net.Listener, error) {
	return net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
}

// listenPort binds the loopback port. A port asked for (--remote-port) is the only one tried. The
// default is shared by everyone on a machine, so when another account has it, the port this user had
// last time is tried, then a free one; the choice is kept in the user's own folder, so the address
// they gave `claude mcp add` stays the same.
func (s *Server) listenPort() (net.Listener, error) {
	if s.cfg.Port != 0 || s.cfg.DefaultPort == 0 {
		ln, err := listen4(s.port)
		if err != nil {
			return nil, fmt.Errorf("port %d is not free (another program or another window of this one has it): %w", s.port, err)
		}
		return ln, nil
	}
	if b, err := os.ReadFile(s.portFile()); err == nil {
		if p, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && p > 0 && p < 65536 {
			if ln, err := listen4(p); err == nil {
				return ln, nil
			}
		}
	}
	ln, err := listen4(s.cfg.DefaultPort)
	if err == nil {
		_ = os.Remove(s.portFile())
		return ln, nil
	}
	if !errors.Is(err, syscall.EADDRINUSE) {
		return nil, fmt.Errorf("port %d: %w", s.cfg.DefaultPort, err)
	}
	ln, err2 := listen4(0)
	if err2 != nil {
		return nil, fmt.Errorf("port %d is not free and no other could be found: %w", s.cfg.DefaultPort, err)
	}
	_ = os.MkdirAll(s.dir(), 0o700)
	_ = os.WriteFile(s.portFile(), []byte(strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)+"\n"), 0o600)
	return ln, nil
}

// startSocket serves MCP over the user's Unix socket: one session per connection, the connection
// being the line-delimited JSON the stdio transport speaks, so the bridge is a plain byte copy.
func startSocket(s *Server, fail func(error) *Server) *Server {
	ln, err := listenSocket(s.cfg.Socket)
	if err != nil {
		if errors.Is(err, errAlreadyListening) {
			return fail(fmt.Errorf("%w (%s)", err, s.cfg.Socket))
		}
		return fail(fmt.Errorf("the socket %s could not be made: %w", s.cfg.Socket, err))
	}
	s.ln, s.socket, s.done = ln, s.cfg.Socket, make(chan struct{})
	server := s.build()
	if hub := s.cfg.Host.DevTools(); hub != nil {
		s.detach = hub.Attach(func(devtools.Msg) {})
	}
	go func() {
		defer close(s.done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				sess, err := server.Connect(ctx, &mcp.IOTransport{Reader: c, Writer: c}, nil)
				if err != nil {
					c.Close()
					return
				}
				_ = sess.Wait()
				c.Close()
			}()
		}
	}()
	s.write(Call{T: time.Now().UnixMilli(), Name: "start", OK: true})
	return s
}

// Bridge copies a stdio MCP session (what Claude Code starts) to the socket of a running client,
// and back, until either side ends. It is `<program> --remote-bridge`.
func Bridge(socket string, in io.Reader, out io.Writer) error {
	c, err := dialSocket(socket)
	if err != nil {
		return fmt.Errorf("no client is listening for remote control at %s (start it with --remote-inspect, or /remote inspect): %w", socket, err)
	}
	defer c.Close()
	errc := make(chan error, 2)
	go func() { _, err := io.Copy(c, in); errc <- err }()
	go func() { _, err := io.Copy(out, c); errc <- err }()
	return <-errc
}

// SocketPath is where a program's remote-control socket is: in the user's run folder (paths.RunDirFor),
// named for the program.
func SocketPath(runDir, app string) string { return filepath.Join(runDir, "remote-"+app+".sock") }

// BridgeMain is `<program> --remote-bridge`, what Claude Code starts as its MCP server: it connects
// standard input and output to the socket of the running program. It returns the exit status.
func BridgeMain(socket string) int {
	if err := Bridge(socket, os.Stdin, os.Stdout); err != nil && !errors.Is(err, io.EOF) {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
