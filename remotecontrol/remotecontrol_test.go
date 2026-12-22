// SPDX-License-Identifier: GPL-3.0-or-later

package remotecontrol

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

type fakeHost struct {
	sent  []string
	lines []Line
	hub   *devtools.Hub
}

func (f *fakeHost) Do(fn func()) error              { fn(); return nil }
func (f *fakeHost) Gplus(string) (GplusInfo, error) { return GplusInfo{}, errors.New("no screens") }
func (f *fakeHost) Packages() *mpkg.Manager         { return nil }
func (f *fakeHost) DevTools() *devtools.Hub         { return f.hub }
func (f *fakeHost) Worlds() ([]World, error) {
	return []World{{Name: "w", State: "connected"}}, nil
}
func (f *fakeHost) Scrollback(string, uint64, int) ([]Line, error) { return f.lines, nil }
func (f *fakeHost) Secrets() []string                              { return []string{"hunter22"} }
func (f *fakeHost) Screenshot(context.Context, func(string) string) (Shot, error) {
	return Shot{Text: "screen"}, nil
}
func (f *fakeHost) Send(_, line string) error { f.sent = append(f.sent, line); return nil }
func (f *fakeHost) Focus(string) error        { return nil }
func (f *fakeHost) Reconnect(string) error    { return nil }
func (f *fakeHost) Redraw() error             { return nil }

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func config(t *testing.T, h Host, o Options) Config {
	o.Port = freePort(t)
	return Config{Options: o, App: "test-client", Version: "1", Dir: t.TempDir(), DefaultPort: 47799, Host: h}
}

type auth struct{ token string }

func (a auth) RoundTrip(r *http.Request) (*http.Response, error) {
	r.Header.Set("Authorization", "Bearer "+a.token)
	return http.DefaultTransport.RoundTrip(r)
}

func connect(t *testing.T, s *Server) *mcp.ClientSession {
	t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	cs, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: s.State().Address,
		HTTPClient: &http.Client{Transport: auth{s.token}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	r, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(name, err)
	}
	var b strings.Builder
	for _, c := range r.Content {
		if x, ok := c.(*mcp.TextContent); ok {
			b.WriteString(x.Text)
		}
	}
	return b.String(), r.IsError
}

func TestOffByDefault(t *testing.T) {
	cfg := config(t, &fakeHost{}, Options{})
	if Start(cfg) != nil {
		t.Fatal("a server without being asked")
	}
	c := NewControl(cfg)
	defer c.Close()
	if st := c.State(); st.On || st.Act || st.Asked {
		t.Fatalf("%+v", st)
	}
	if _, err := net.Dial("tcp4", "127.0.0.1:"+strings.Split(strings.Split(c.State().Address, ":")[2], "/")[0]); err == nil {
		t.Fatal("something listens")
	}
	if _, err := os.Stat(cfg.Dir + "/remote-control/test-client-token"); err == nil {
		t.Fatal("a token was made while off")
	}
}

func TestParseArgs(t *testing.T) {
	o, rest, err := ParseArgs([]string{"-n", "--remote-act", "--remote-port", "5000", "world"})
	if err != nil || !o.Inspect || !o.Act || o.Port != 5000 || !slices.Equal(rest, []string{"-n", "world"}) {
		t.Fatalf("%+v %v %v", o, rest, err)
	}
	if o, _, _ := ParseArgs([]string{"--remote-inspect", "--remote-port=1234"}); !o.Inspect || o.Act || o.Port != 1234 {
		t.Fatalf("%+v", o)
	}
	if o, _, _ := ParseArgs([]string{"--remote-port", "5"}); o.On() {
		t.Fatal("a port alone starts nothing")
	}
	if _, _, err := ParseArgs([]string{"--remote-port", "x"}); err == nil {
		t.Fatal("a bad port")
	}
}

func TestTheDoor(t *testing.T) {
	cfg := config(t, &fakeHost{}, Options{Inspect: true})
	s := Start(cfg)
	defer s.Close()
	st := s.State()
	if !st.On || st.Act {
		t.Fatalf("%+v", st)
	}
	for p, mode := range map[string]os.FileMode{s.dir(): 0o700, s.tokenPath(): 0o600, s.logPath(): 0o600} {
		if i, err := os.Stat(p); err != nil || i.Mode().Perm() != mode {
			t.Fatalf("%s: %v %v", p, i.Mode(), err)
		}
	}
	if len(s.token) != 64 || strings.Contains(st.Command, s.token) {
		t.Fatal("the token is 256 bits and is not shown")
	}
	for name, c := range map[string]struct {
		token, origin, host string
		want                int
	}{
		"no token":      {"", "", "", 401},
		"wrong token":   {strings.Repeat("0", 64), "", "", 401},
		"a web page":    {s.token, "https://example.com", "", 403},
		"a null origin": {s.token, "null", "", 403},
		"foreign host":  {s.token, "", "example.com", 403},
	} {
		r, _ := http.NewRequest("POST", st.Address, strings.NewReader("{}"))
		if c.token != "" {
			r.Header.Set("Authorization", "Bearer "+c.token)
		}
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if c.host != "" {
			r.Host = c.host
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != c.want {
			t.Errorf("%s: %d, want %d", name, res.StatusCode, c.want)
		}
	}
	// the port taken: it says so and takes no other
	two := Start(cfg)
	defer two.Close()
	if st2 := two.State(); st2.On || st2.Error == "" || st2.Port != st.Port {
		t.Fatalf("%+v", st2)
	}
	// the token stays for the next start
	was := s.token
	s.Close()
	again := Start(cfg)
	defer again.Close()
	if again.token != was {
		t.Fatal("the token changed")
	}
}

func TestActAndRedaction(t *testing.T) {
	h := &fakeHost{hub: devtools.NewHub(devtools.Options{}), lines: []Line{
		{Seq: 1, Text: "connect bob s3cretpw"}, {Seq: 2, Text: "your word is hunter22 today"}, {Seq: 3, Text: "a plain line"}}}
	s := Start(config(t, h, Options{Inspect: true}))
	defer s.Close()
	cs := connect(t, s)
	text, isErr := call(t, cs, "read_scrollback", map[string]any{"world": "w"})
	if isErr || strings.Contains(text, "s3cretpw") || strings.Contains(text, "hunter22") || !strings.Contains(text, "a plain line") {
		t.Fatal(text)
	}
	for tool, args := range map[string]map[string]any{
		"send_line": {"world": "w", "line": "look"}, "focus_world": {"world": "w"}, "reconnect": {"world": "w"},
		"reload": {}, "switch_view": {"world": "w", "presentation": "text"},
		"arrange_widget": {"world": "w", "op": "remove", "id": "x"}, "activate_control": {"world": "w", "target": "x"},
	} {
		if text, isErr := call(t, cs, tool, args); !isErr || !strings.Contains(text, "not allowed") {
			t.Errorf("%s without act: %v %s", tool, isErr, text)
		}
	}
	if len(h.sent) != 0 {
		t.Fatal("sent without act")
	}
	// no tool changes what is allowed or reaches files; the owner's explicit exception is eval (and
	// abi_call), which run code in the world's realm and exist only for acting: they must be act tools
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range tools.Tools {
		for _, bad := range []string{"remote", "eval", "exec", "shell", "file", "developer", "setting"} {
			if strings.Contains(x.Name, bad) {
				if x.Name == "eval" && x.Annotations != nil && !x.Annotations.ReadOnlyHint {
					continue
				}
				t.Errorf("a tool named %s", x.Name)
			}
		}
	}
	if n := len(s.State().Calls); n < 8 {
		t.Errorf("requests are logged: %d", n)
	}
}

func TestActSends(t *testing.T) {
	h := &fakeHost{}
	s := Start(config(t, h, Options{Act: true}))
	defer s.Close()
	cs := connect(t, s)
	if text, isErr := call(t, cs, "send_line", map[string]any{"world": "w", "line": "look"}); isErr {
		t.Fatal(text)
	}
	if _, isErr := call(t, cs, "send_line", map[string]any{"world": "w", "line": "a\nb"}); !isErr {
		t.Fatal("two lines")
	}
	if !slices.Equal(h.sent, []string{"look"}) {
		t.Fatal(h.sent)
	}
}

func TestScrubValue(t *testing.T) {
	sc := newScrubber([]string{"hunter22", "pw"})
	got := sc.Value(map[string]any{"password": "x1", "auth_token": "abc", "tokens": map[string]any{"bg": "#000"},
		"note": "say hunter22", "short": "pw here, pwned stays", "compass": "north"}).(map[string]any)
	if got["password"] != "[redacted]" || got["auth_token"] != "[redacted]" || got["compass"] != "north" ||
		strings.Contains(got["note"].(string), "hunter22") || !strings.Contains(got["short"].(string), "pwned") ||
		strings.HasPrefix(got["short"].(string), "pw ") {
		t.Fatal(got)
	}
	if got["tokens"].(map[string]any)["bg"] != "#000" {
		t.Fatal("a palette is not a secret", got)
	}
}
