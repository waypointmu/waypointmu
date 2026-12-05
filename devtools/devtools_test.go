// SPDX-License-Identifier: GPL-3.0-or-later

package devtools_test

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/devtools"
	gnet "github.com/itsnotyoutoday/waypointmu/net"
	"github.com/itsnotyoutoday/waypointmu/net/nettest"
	"github.com/itsnotyoutoday/waypointmu/net/telnet"
)

// view collects messages.
type view struct {
	mu   sync.Mutex
	msgs []devtools.Msg
}

func (v *view) add(m devtools.Msg) { v.mu.Lock(); v.msgs = append(v.msgs, m); v.mu.Unlock() }

func (v *view) frames() []devtools.Frame {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []devtools.Frame
	for _, m := range v.msgs {
		if m.Net != nil {
			out = append(out, *m.Net)
		}
	}
	return out
}

func attach(t *testing.T, h *devtools.Hub) *view {
	v := &view{}
	t.Cleanup(h.Attach(v.add))
	return v
}

func TestDecodeSplitSequences(t *testing.T) {
	h := devtools.NewHub(devtools.Options{})
	v := attach(t, h)
	tap := h.Session("w")
	stream := []byte("hello\r\n")
	stream = append(stream, telnet.IAC, telnet.WILL, telnet.OptGMCP)
	stream = append(stream, telnet.IAC, telnet.SB, telnet.OptGMCP)
	stream = append(stream, []byte(`Char.Vitals {"hp":92,"maxhp":100}`)...)
	stream = append(stream, telnet.IAC, telnet.SE, telnet.IAC, telnet.GA)
	stream = append(stream, telnet.IAC, telnet.SB, telnet.OptNAWS, 0, 80, 0, 24, telnet.IAC, telnet.SE)
	// one byte at a time: every sequence is split
	for i := range stream {
		tap.In(stream[i:i+1], 1, false)
	}
	var kinds []string
	var text string
	var gmcp, naws *devtools.Frame
	for _, f := range v.frames() {
		switch f.Kind {
		case devtools.KindText:
			text += f.Text
			continue
		case devtools.KindSB:
			if f.Proto == "gmcp" {
				gmcp = &f
			} else if f.Proto == "naws" {
				naws = &f
			}
		}
		kinds = append(kinds, f.Kind+":"+f.Cmd+f.OptName)
	}
	if text != "hello\r\n" {
		t.Fatalf("text %q", text)
	}
	if got := strings.Join(kinds, " "); got != "neg:WILLGMCP sb:GMCP cmd:GA sb:NAWS" {
		t.Fatalf("kinds %q", got)
	}
	if gmcp.Name != "Char.Vitals" || gmcp.Value.(map[string]any)["hp"] != float64(92) {
		t.Fatalf("gmcp %+v", gmcp)
	}
	if !bytes.Equal(gmcp.Raw[:3], []byte{telnet.IAC, telnet.SB, telnet.OptGMCP}) {
		t.Fatalf("raw % x", gmcp.Raw)
	}
	if m := naws.Value.(map[string]any); m["cols"] != float64(80) || m["rows"] != float64(24) {
		t.Fatalf("naws %+v", naws.Value)
	}
}

func TestDecoders(t *testing.T) {
	h := devtools.NewHub(devtools.Options{})
	v := attach(t, h)
	tap := h.Session("w")
	sb := func(opt byte, data ...byte) []byte {
		out := append([]byte{telnet.IAC, telnet.SB, opt}, data...)
		return append(out, telnet.IAC, telnet.SE)
	}
	in := bytes.Join([][]byte{
		sb(telnet.OptMSDP, append(append([]byte{1}, "HEALTH"...), append([]byte{2}, "50"...)...)...),
		sb(telnet.OptMSSP, append(append([]byte{1}, "NAME"...), append([]byte{2}, "Test"...)...)...),
		sb(telnet.OptTType, 1),
		sb(telnet.OptCharset, append([]byte{1}, " UTF-8 ISO-8859-1"...)...),
		sb(200, []byte("Room.Num 1234")...),
		sb(telnet.OptGMCP, []byte(`Cobra.Hello {"v":2}`)...),
		sb(telnet.OptGMCP, []byte(`Core.Ping`)...),
		{telnet.IAC, telnet.WILL, 123},
	}, nil)
	tap.In(in, len(in), false)
	fs := v.frames()
	if len(fs) != 8 {
		t.Fatalf("%d frames", len(fs))
	}
	check := func(i int, proto, want string) {
		t.Helper()
		b, _ := json.Marshal(fs[i].Value)
		if fs[i].Proto != proto || string(b) != want {
			t.Fatalf("frame %d: %s %s", i, fs[i].Proto, b)
		}
	}
	check(0, "msdp", `{"HEALTH":"50"}`)
	check(1, "mssp", `{"NAME":"Test"}`)
	check(2, "ttype", `{"op":"SEND"}`)
	check(3, "charset", `{"charsets":["UTF-8","ISO-8859-1"],"op":"REQUEST"}`)
	if fs[4].Proto != "atcp" || fs[4].Name != "Room.Num" || fs[4].Text != "1234" {
		t.Fatalf("atcp %+v", fs[4])
	}
	if !fs[5].CMCP || fs[6].Name != "Core.Ping" || fs[6].Value != nil {
		t.Fatalf("gmcp %+v %+v", fs[5], fs[6])
	}
	if fs[7].OptName != "OPT-123" {
		t.Fatalf("%+v", fs[7])
	}
}

func TestRedaction(t *testing.T) {
	h := devtools.NewHub(devtools.Options{})
	v := attach(t, h)
	tap := h.Session("w")
	tap.Out([]byte("hunter2\r\n"), true)
	tap.Out([]byte("connect Bob hunter2\r\n"), false)
	tap.Out([]byte("@password old=new\r\n"), false)
	tap.Out([]byte("look\r\n"), false)
	login := append([]byte{telnet.IAC, telnet.SB, telnet.OptGMCP}, `Char.Login {"name":"Bob","password":"hunter2"}`...)
	tap.Out(append(login, telnet.IAC, telnet.SE), false)
	var all bytes.Buffer
	for _, f := range v.frames() {
		b, _ := json.Marshal(f)
		all.Write(b)
		all.WriteByte('\n')
	}
	var cap bytes.Buffer
	if err := h.Export(&cap, ""); err != nil {
		t.Fatal(err)
	}
	c, err := devtools.ReadCapture(&cap)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range c.Frames {
		b, _ := json.Marshal(f)
		all.Write(b)
	}
	s := all.String()
	if strings.Contains(s, "hunter2") || strings.Contains(s, "aHVudGVyMg") || strings.Contains(s, "old=new") {
		t.Fatalf("secret recorded:\n%s", s)
	}
	fs := v.frames()
	if !fs[0].Redacted || fs[0].Len != 9 || fs[1].Text != "connect Bob "+devtools.Hidden+"\r\n" || fs[3].Redacted {
		t.Fatalf("%+v", fs)
	}
	if fs[4].Value.(map[string]any)["name"] != "Bob" || !c.Header.Redacted {
		t.Fatalf("%+v", fs[4])
	}
}

func TestNothingRecordedWithoutAView(t *testing.T) {
	h := devtools.NewHub(devtools.Options{})
	tap := h.Session("w")
	tap.In([]byte{telnet.IAC, telnet.SB, telnet.OptGMCP, 'C', 'o'}, 5, false)
	h.Event("w", "gmcp.Char", "engine", "x")
	if len(h.Frames("")) != 0 || len(h.Snapshot("").Events) != 0 {
		t.Fatal("recorded with no view")
	}
	v := attach(t, h)
	// the sequence begun before the view attached still decodes whole
	tap.In([]byte{'r', 'e', telnet.IAC, telnet.SE}, 4, false)
	fs := v.frames()
	if len(fs) != 1 || fs[0].Name != "Core" {
		t.Fatalf("%+v", fs)
	}
	// logs are kept regardless
	h.Log(devtools.LogEntry{Level: devtools.LevelError, Text: "boom"})
	h.SetRecording(true)
	if !h.Active() {
		t.Fatal("not active")
	}
}

func TestRingBounds(t *testing.T) {
	h := devtools.NewHub(devtools.Options{NetFrames: 10, Entries: 3})
	attach(t, h)
	tap := h.Session("w")
	for range 25 {
		tap.In([]byte{telnet.IAC, telnet.NOP}, 2, false)
	}
	for i := range 5 {
		h.Event("", "e", "engine", i)
	}
	s := h.Snapshot("")
	if len(s.Net) != 10 || s.Dropped != 15 || s.Net[9].Seq != 25 || len(s.Events) != 3 {
		t.Fatalf("net %d dropped %d events %d", len(s.Net), s.Dropped, len(s.Events))
	}
}

func TestEval(t *testing.T) {
	h := devtools.NewHub(devtools.Options{})
	h.RegisterEval("lua", func(session, code string) devtools.Result {
		return devtools.Result{Values: []devtools.Value{devtools.FromAny(map[string]any{"a": []any{1.0, "x"}})}}
	})
	r := h.Eval("lua", "w", "return t")
	if r.Error != nil || r.Values[0].Children[0].Key != "a" || r.Values[0].Children[0].Value.Children[1].Value.Text != `"x"` {
		t.Fatalf("%+v", r)
	}
	if r := h.Eval("js", "w", "1"); r.Error == nil {
		t.Fatal("no evaluator: no error")
	}
	if langs := h.Langs(); len(langs) != 1 || langs[0] != "lua" {
		t.Fatal(langs)
	}
	if n := len(h.Snapshot("w").Logs); n != 2 {
		t.Fatalf("%d logs", n)
	}
}

func TestStacks(t *testing.T) {
	lua := "console:1: boom\nstack traceback:\n\t[G]: in function 'error'\n\tconsole:1: in function 'f'\n\tpkg/init.lua:12: in main chunk\n\t[G]: ?"
	fs := devtools.ParseLuaStack(lua)
	if len(fs) != 2 || fs[0].File != "console" || fs[1].Line != 12 || fs[0].Func != "f" {
		t.Fatalf("%+v", fs)
	}
	js := "Error: boom\n    at f (pkg/main.js:3)\n    at <eval> (<input>:1:5)\n"
	fs = devtools.ParseJSStack(js)
	if len(fs) != 2 || fs[0].Func != "f" || fs[0].Line != 3 || fs[1].File != "<input>" {
		t.Fatalf("%+v", fs)
	}
}

// TestTapOnConnAndReplay records a real connection (negotiation, MCCP, GMCP), checks the
// timeline reads request before reply, exports a capture and replays it through a second
// connection, which must see the same text and GMCP.
func TestTapOnConnAndReplay(t *testing.T) {
	h := devtools.NewHub(devtools.Options{Client: "test"})
	v := attach(t, h)
	rw, srv := nettest.Pair(t)
	tap := h.Session("game")
	c := gnet.NewConn(rw, gnet.Options{Tap: tap})
	tap.SetStates(c.OptionStates)
	t.Cleanup(func() { c.Close() })

	srv.Send(nettest.IAC(telnet.WILL, telnet.OptGMCP))
	srv.Expect(nettest.IAC(telnet.DO, telnet.OptGMCP))
	srv.Send(nettest.IAC(telnet.WILL, telnet.OptMCCP2))
	srv.Expect(nettest.IAC(telnet.DO, telnet.OptMCCP2))
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	zw.Write([]byte("compressed line\r\n"))
	zw.Write(append(append([]byte{telnet.IAC, telnet.SB, telnet.OptGMCP}, `Room.Info {"num":7}`...), telnet.IAC, telnet.SE))
	zw.Close()
	srv.Send(nettest.SB(telnet.OptMCCP2), z.Bytes(), []byte("after\r\n"))

	var text strings.Builder
	var gotGMCP bool
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(text.String(), "after") && time.Now().Before(deadline) {
		select {
		case e := <-c.Events():
			switch x := e.(type) {
			case gnet.Text:
				text.Write(x.Data)
			case gnet.Message:
				gotGMCP = gotGMCP || x.Name == "Room.Info"
			}
		case <-time.After(100 * time.Millisecond):
		}
	}
	if text.String() != "compressed line\r\nafter\r\n" || !gotGMCP {
		t.Fatalf("live: %q gmcp %v", text.String(), gotGMCP)
	}

	// request before reply
	var seq []string
	var sawCompressedWire bool
	for _, f := range v.frames() {
		if f.Kind == devtools.KindNeg {
			seq = append(seq, f.Dir+":"+f.Cmd+":"+f.OptName)
		}
		if f.Kind == devtools.KindMCCP {
			seq = append(seq, "mccp")
		}
		sawCompressedWire = sawCompressedWire || f.Wire > 0
	}
	got := strings.Join(seq, " ")
	if !strings.Contains(got, "in:WILL:GMCP out:DO:GMCP") || !strings.Contains(got, "in:WILL:MCCP2 out:DO:MCCP2") || !strings.Contains(got, "mccp") {
		t.Fatalf("timeline %s", got)
	}
	if !sawCompressedWire {
		t.Fatal("no wire count on compressed input")
	}
	states := h.Snapshot("game").Sessions
	if len(states) != 1 || len(states[0].Options) == 0 {
		t.Fatalf("states %+v", states)
	}

	// export, read back, replay to a second connection
	var buf bytes.Buffer
	if err := h.Export(&buf, "game"); err != nil {
		t.Fatal(err)
	}
	capt, err := devtools.ReadCapture(&buf)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ln, err := capt.ReplayServer(ctx, "127.0.0.1:0", devtools.ReplayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	host, port, _ := strings.Cut(ln.Addr().String(), ":")
	c2, err := gnet.Dial(ctx, gnet.TCP{Timeout: 2 * time.Second}, host, port, gnet.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	var text2 strings.Builder
	gotGMCP = false
	deadline = time.Now().Add(3 * time.Second)
	for !(strings.Contains(text2.String(), "after") && gotGMCP) && time.Now().Before(deadline) {
		select {
		case e := <-c2.Events():
			switch x := e.(type) {
			case gnet.Text:
				text2.Write(x.Data)
			case gnet.Message:
				gotGMCP = gotGMCP || x.Name == "Room.Info"
			}
		case <-time.After(100 * time.Millisecond):
		}
	}
	if text2.String() != text.String() || !gotGMCP {
		t.Fatalf("replay: %q gmcp %v", text2.String(), gotGMCP)
	}
}

func TestCaptureName(t *testing.T) {
	n := devtools.CaptureName("My World/1", time.Date(2026, 12, 3, 10, 4, 5, 0, time.UTC))
	if n != "My_World_1-20261203-100405.wpcap.zst" {
		t.Fatal(n)
	}
}

func TestFormat(t *testing.T) {
	f := devtools.Frame{Kind: devtools.KindSB, OptName: "GMCP", Proto: "gmcp", Name: "Char.Vitals", Value: map[string]any{"hp": 1.0}, Dir: "in"}
	if s := devtools.Summary(f); s != `SB GMCP Char.Vitals {"hp":1}` {
		t.Fatal(s)
	}
	if !devtools.Matches(f, "gmcp vitals") || devtools.Matches(f, "gmcp -vitals") || devtools.Matches(f, "out") {
		t.Fatal("filter")
	}
	if d := devtools.HexDump([]byte("hello\xff")); len(d) != 1 || !strings.HasSuffix(d[0], "hello.") {
		t.Fatal(d)
	}
	v := devtools.FromAny(map[string]any{"a": map[string]any{"b": 1.0}})
	rows := devtools.Flatten(v, "", "0", map[string]bool{"0": true})
	if len(rows) != 2 || rows[1].Key != "a" || rows[1].Leaf {
		t.Fatalf("%+v", rows)
	}
	rows = devtools.Flatten(v, "", "0", map[string]bool{"0": true, "0/a": true})
	if len(rows) != 3 || rows[2].Depth != 2 {
		t.Fatalf("%+v", rows)
	}
}

// A renamed session's tap keeps counting and reports the new name.
func TestHubRenameSession(t *testing.T) {
	h := devtools.NewHub(devtools.Options{})
	tap := h.Session("old")
	h.Rename("old", "new")
	if h.Session("new") != tap {
		t.Fatal("tap did not move")
	}
	if tap.Info().Name != "new" {
		t.Fatalf("info %+v", tap.Info())
	}
}
