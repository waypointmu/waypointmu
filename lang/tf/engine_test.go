// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package tf

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/waypointmu/gtfparser2/v2/engine"
	"github.com/waypointmu/gtfparser2/v2/engine/hosttest"
	"github.com/waypointmu/waypointmu/tfe"
)

type sess struct {
	open         bool
	sent, screen []string
}

// memClient is a Client over screens and sessions in memory. The "" screen is the one an app
// shows for no world.
type memClient struct {
	sess  map[string]*sess
	home  []string
	front string
	alert []string
}

func newMemClient() *memClient { return &memClient{sess: map[string]*sess{}} }

func (c *memClient) line(t Target, s string) {
	if x := c.sess[t.World]; x != nil {
		x.screen = append(x.screen, s)
		return
	}
	c.home = append(c.home, s)
}
func (c *memClient) PrintAttr(t Target, s tfe.AttrString) bool { c.line(t, s.Text); return false }
func (c *memClient) PrintText(t Target, _, text string)        { c.line(t, text) }
func (c *memClient) WorldOutput(w string, s tfe.AttrString)    { c.line(Target{World: w}, s.Text) }
func (c *memClient) DisplayGameLine(w, line string)            { c.line(Target{World: w}, line) }
func (c *memClient) Alert(s string)                            { c.alert = append(c.alert, s) }
func (c *memClient) MarkAlert(string)                          {}
func (c *memClient) CaptureFailed()                            {}
func (c *memClient) ScheduleRender()                           {}
func (c *memClient) Help(string)                               {}
func (c *memClient) HasSession(w string) bool                  { return c.sess[w] != nil }
func (c *memClient) SessionOpen(w string) bool                 { return c.sess[w] != nil && c.sess[w].open }
func (c *memClient) IsForeground(w string) bool                { return c.front == w }
func (c *memClient) ForegroundWorld() string                   { return c.front }
func (c *memClient) XWorld() string                            { return "" }
func (c *memClient) Send(w, text string) bool {
	if !c.SessionOpen(w) {
		return false
	}
	c.sess[w].sent = append(c.sess[w].sent, text)
	return true
}
func (c *memClient) ConnectWorld(w tfe.WorldInfo, _ tfe.ConnectOptions) error {
	if c.sess[w.Name] == nil {
		c.sess[w.Name] = &sess{}
	}
	c.sess[w.Name].open = true
	return nil
}
func (c *memClient) FlushPartial(string)            {}
func (c *memClient) Zombie(w, _ string)             { c.sess[w].open = false }
func (c *memClient) SetForeground(w string, _ bool) { c.front = w }
func (c *memClient) SocketFacts() (out []SocketFacts) {
	for name, s := range c.sess {
		state := tfe.SockConnected
		if !s.open {
			state = tfe.SockZombie
		}
		out = append(out, SocketFacts{World: name, State: state, Foreground: c.front == name})
	}
	return out
}
func (c *memClient) SetPrompt(string, string) {}
func (c *memClient) RequestEcho(string, bool) {}
func (c *memClient) WorldEvent(tfe.Event)     {}
func (c *memClient) Started() time.Time       { return time.Time{} }
func (c *memClient) TermSize() (int, int)     { return 100, 30 }
func (c *memClient) WinLines() int            { return 28 }
func (c *memClient) Paused(string) bool       { return false }
func (c *memClient) Held(string) int          { return 0 }
func (c *memClient) ScrollMore(int) int       { return 0 }
func (c *memClient) Refilter(string) int      { return 0 }
func (c *memClient) Beep()                    {}
func (c *memClient) Suspend() bool            { return false }
func (c *memClient) DoKey(string)             {}
func (c *memClient) view(w string) string {
	if x := c.sess[w]; x != nil {
		return strings.Join(x.screen, "\n")
	}
	return strings.Join(c.home, "\n")
}

func openEngine(c Client, opts ...tfe.Option) (*Host, *tfe.Interp) {
	h := NewHost(c)
	in := tfe.New(h, append([]tfe.Option{tfe.WithIdentity(tfe.Identity{Name: "WaypointMU Client", Version: "test"})}, opts...)...)
	h.Attach(in)
	SetFront(in, FrontGUI)
	return h, in
}

// The host contract's kit, over the client's own adapters.
func TestHostContract(t *testing.T) {
	hosttest.Run(t, func(t *testing.T) hosttest.Subject {
		c := newMemClient()
		h, in := openEngine(c)
		e := in.Engine()
		names := map[string]string{}
		return hosttest.Subject{
			Engine: e,
			Connect: func(w string) {
				if !in.DefineWorld(tfe.WorldInfo{Name: w, Host: "example.invalid", Port: "1"}) {
					t.Fatal("define " + w)
				}
				if err := h.ConnectWith(w, tfe.ConnectOptions{}); err != nil {
					t.Fatal(err)
				}
				e.Connected(w)
			},
			Received: func(w string) []string {
				if now, ok := names[w]; ok {
					w = now
				}
				return slices.Clone(c.sess[w].sent)
			},
			View:  func(x engine.Context) string { return c.view(x.Name) },
			Step:  func() { time.Sleep(20 * time.Millisecond); in.RunDue() },
			Front: func() engine.Context { return engine.World(c.front) },
			Rename: func(old, name string) {
				c.sess[name], names[old] = c.sess[old], name
				delete(c.sess, old)
				if c.front == old {
					c.front = name
				}
				if _, err := in.RenameWorld(old, name); err != nil {
					t.Fatal(err)
				}
			},
			Remove: func(w string) {
				h.Disconnect(w)
				if err := in.DeleteWorld(w); err != nil {
					t.Fatal(err)
				}
			},
		}
	})
}

// memFS is a file system that is nowhere on disk. Names are resolved against base, as a client
// with a virtual file system does it.
type memFS struct {
	files fstest.MapFS
	base  string
}

func (m memFS) name(n string) string {
	if !path.IsAbs(n) {
		n = path.Join(m.base, n)
	}
	return strings.TrimPrefix(n, "/")
}
func (m memFS) Open(n string) (io.ReadCloser, error) { return m.files.Open(m.name(n)) }
func (m memFS) Stat(n string) (os.FileInfo, error)   { return m.files.Stat(m.name(n)) }
func (m memFS) OpenFile(n string, app bool) (io.WriteCloser, error) {
	return &memFile{m: m, name: m.name(n), app: app}, nil
}

type memFile struct {
	bytes.Buffer
	m    memFS
	name string
	app  bool
}

func (f *memFile) Close() error {
	var old []byte
	if x := f.m.files[f.name]; x != nil && f.app {
		old = x.Data
	}
	f.m.files[f.name] = &fstest.MapFile{Data: append(slices.Clone(old), f.Bytes()...)}
	return nil
}

// guard is middleware: nothing outside /home is written.
type guard struct{ tfe.FS }

func (g guard) OpenFile(n string, app bool) (io.WriteCloser, error) {
	if path.IsAbs(n) && !strings.HasPrefix(n, "/home/") {
		return nil, &fs.PathError{Op: "open", Path: n, Err: fs.ErrPermission}
	}
	return g.FS.OpenFile(n, app)
}

func (g guard) LogName(n string) string { return n }

func TestVirtualFiles(t *testing.T) {
	m := memFS{base: "/home/waypoint", files: fstest.MapFS{
		"home/waypoint/mine.tf": {Data: []byte("/set mine=yes\n")},
		"lib/tf/lib.tf":         {Data: []byte("/set lib=yes\n")},
		"etc/keep":              {Data: []byte("x")},
	}}
	c := newMemClient()
	_, in := openEngine(c, tfe.WithFS(guard{m}))
	in.SetLibDirs([]string{"/lib/tf"}, "/lib/tf")
	e := in.Engine()
	run := func(line string) { e.TypeIn(engine.System, line) }

	run("/load mine.tf")
	run("/load lib.tf")
	if e.Var("mine") != "yes" || e.Var("lib") != "yes" {
		t.Errorf("load: mine=%q lib=%q\n%s", e.Var("mine"), e.Var("lib"), c.view(""))
	}
	run(`/test tfwrite(h := tfopen("out.txt", "w"), "hi"), tfclose(h)`)
	if f := m.files["home/waypoint/out.txt"]; f == nil || string(f.Data) != "hi\n" {
		t.Errorf("write: %v\n%s", f, c.view(""))
	}
	run("/def x = /echo y")
	run("/save defs.tf")
	if f := m.files["home/waypoint/defs.tf"]; f == nil || !strings.Contains(string(f.Data), "/def") {
		t.Errorf("save: %v\n%s", f, c.view(""))
	}
	run("/log talk.log")
	run("/echo logged line")
	run("/log off")
	run("/echo not logged")
	if f := m.files["home/waypoint/talk.log"]; f == nil || !strings.Contains(string(f.Data), "logged line") || strings.Contains(string(f.Data), "not logged") {
		t.Errorf("log: %v\n%s", f, c.view(""))
	}
	before := len(c.home)
	run(`/test tfopen("/etc/keep", "w")`)
	if string(m.files["etc/keep"].Data) != "x" || len(c.home) == before {
		t.Errorf("guard: %q\n%s", m.files["etc/keep"].Data, c.view(""))
	}
}

// What the adapter keeps for the client: the macro and key lists, the world table and its file
// lines.
func TestEngineLists(t *testing.T) {
	c := newMemClient()
	_, in := openEngine(c)
	in.Exec(`/def -p5 -F -mregexp -t'a(\'b) x' -E1 n = /echo x`)
	in.Exec(`/bind ^['q = /echo q`)
	m := in.FindMacro("n")
	if m == nil || m.Body != "/echo x" || m.Priority != 5 || !m.Fall || m.Cond != "1" || m.Trig == nil || m.Trig.Str != "a('b) x" || m.Trig.Style != "regexp" {
		t.Fatalf("macro: %+v %+v", m, in.Macros())
	}
	if b, ok := in.FindKey("\x1b'q"); !ok || b.Body != "/echo q" {
		t.Fatalf("key: %v %+v", ok, in.Bindings())
	}
	if !in.DefineWorld(tfe.WorldInfo{Name: "w", Host: "h", Port: "1", SSL: true}) {
		t.Fatal("define")
	}
	if l := in.WorldDefinitions(); len(l) != 1 || !strings.HasPrefix(l[0], `/test addworld("w"`) {
		t.Fatalf("definitions: %q", l)
	}
	if n := len(in.InputHistory()); n != 0 {
		t.Fatalf("listing was recorded as typed: %d", n)
	}
	r := in.ProcessText(tfe.LineInput{World: "w", Text: "nothing"})
	in.RecordWorldLineStyled("w", "nothing", "", 7)
	if r.Gag || len(in.HistoryLines("", "w")) != 1 {
		t.Fatalf("history: %+v %q", r, in.HistoryLines("", "w"))
	}
}

type protoClient struct {
	*memClient
	got []string
}

func (p *protoClient) ScriptGMCP(w, pkg, data string) error {
	p.got = append(p.got, w+"|"+pkg+"|"+data)
	return nil
}
func (p *protoClient) ScriptMSDP(w, name string, v any) error { return nil }

func TestAdditions(t *testing.T) {
	c := &protoClient{memClient: newMemClient()}
	_, in := openEngine(c)
	e := in.Engine()
	run := func(line string) { e.TypeIn(engine.System, line) }
	run(`/test gmcp("Core.Ping {}", "A")`)
	if !slices.Equal(c.got, []string{"A|Core.Ping|{}"}) {
		t.Errorf("gmcp: %v %s", c.got, c.view(""))
	}
	run("/set wpmu_front=tui")
	in.PollVars()
	if e.Var("wpmu_front") != FrontGUI {
		t.Errorf("wpmu_front = %q", e.Var("wpmu_front"))
	}
	run("/addworld W example.invalid 1")
	run("/connect W")
	if !c.SessionOpen("W") {
		t.Fatalf("connect: %s", c.view(""))
	}
	run("/dc W")
	if c.SessionOpen("W") {
		t.Fatalf("dc: %s", c.view(""))
	}
	run("/reconnect W")
	if !c.SessionOpen("W") {
		t.Fatalf("reconnect: %s / %s", c.view(""), c.view("W"))
	}
}

// A typed line runs through the engine's queue, so a macro it names may /await; what is typed
// while the server has echo off stays out of the histories.
func TestTypedAwaitAndSecret(t *testing.T) {
	c := &protoClient{memClient: newMemClient()}
	_, in := openEngine(c)
	typed := func(line string) {
		in.Input().Set(line, len(line))
		in.SubmitInput()
	}
	typed("/def m = /await r := op_sleep(0)%; /set done=%{?}")
	typed("/m")
	for i := 0; i < 50 && in.Var("done") == ""; i++ {
		time.Sleep(time.Millisecond)
		in.RunDue()
	}
	if in.Var("done") == "" {
		t.Fatalf("the typed macro did not get past /await: %s", c.view(""))
	}
	in.SetLocalEcho("", false)
	typed("/test 'hunter2'")
	in.SetLocalEcho("", true)
	if h := in.HistoryLines(tfe.HistInput, ""); strings.Contains(strings.Join(h, "\n"), "hunter2") {
		t.Fatalf("a secret line is in the input history: %q", h)
	}
}
