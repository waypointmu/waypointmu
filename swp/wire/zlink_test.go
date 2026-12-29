// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package wire

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/waypointmu/waypointmu/swp/auth"
	"github.com/waypointmu/waypointmu/swp/proto"
)

func gameText(n int) []byte {
	var sb strings.Builder
	for i := 0; sb.Len() < n; i++ {
		fmt.Fprintf(&sb, "\x1b[1;32mPlayer%d\x1b[0m says, \"The shuttle to deck %d departs in %d minutes.\" (room #%d)\r\n", i%17, i%9, i%60, 1000+i%40)
	}
	return []byte(sb.String()[:n])
}

func TestZlinkRoundTripAndThreshold(t *testing.T) {
	if zlinkEncode(gameText(zlinkMinBytes-1)) != nil {
		t.Fatal("a short frame was compressed")
	}
	in := gameText(8000)
	z := zlinkEncode(in)
	if z == nil || z[0] != zlinkMark || len(z) >= len(in)/2 {
		t.Fatalf("not compressed well: %d -> %d", len(in), len(z))
	}
	out, err := zlinkDecode(z, MaxFrameBytes)
	if err != nil || !bytes.Equal(out, in) {
		t.Fatalf("round trip: %v", err)
	}
	rnd := make([]byte, 4000)
	_, _ = rand.Read(rnd)
	if zlinkEncode(rnd) != nil {
		t.Fatal("incompressible data was sent compressed")
	}
}

func deflateOf(b []byte) []byte {
	var buf bytes.Buffer
	buf.WriteByte(zlinkMark)
	w, _ := flate.NewWriter(&buf, flate.BestCompression)
	_, _ = w.Write(b)
	_ = w.Close()
	return buf.Bytes()
}

func TestZlinkBombGuards(t *testing.T) {
	// huge output from a tiny input: stopped at the cap, not allocated
	if _, err := zlinkDecode(deflateOf(make([]byte, 64<<20)), MaxFrameBytes); err == nil {
		t.Fatal("64 MiB bomb inflated")
	}
	// within the size cap but beyond the ratio cap
	if _, err := zlinkDecode(deflateOf(make([]byte, 900<<10)), MaxFrameBytes); err == nil {
		t.Fatal("ratio bomb inflated")
	}
	// and the sender never produces a frame its peer would refuse
	if zlinkEncode(make([]byte, 900<<10)) != nil {
		t.Fatal("sender produced a ratio-bomb frame")
	}
	for _, bad := range [][]byte{nil, {zlinkMark}, {0x00, 1, 2, 3}, {zlinkMark, 0xff, 0xff, 0xff}} {
		if _, err := zlinkDecode(bad, MaxFrameBytes); err == nil {
			t.Fatalf("garbage %v accepted", bad)
		}
	}
}

// bigLines is n game lines of about 300 bytes each.
func bigLines(n int) []json.RawMessage {
	var raws []json.RawMessage
	for i := 1; i <= n; i++ {
		b, _ := json.Marshal(proto.Line{V: 1, T: "line", Session: "s-1", Seq: uint64(i), Kind: "game",
			Spans: []proto.Span{{S: string(gameText(300))}}})
		raws = append(raws, b)
	}
	return raws
}

func zlinkRig(t *testing.T, on bool) (*rig, []json.RawMessage) {
	raws := bigLines(40)
	r := newRig(t, func(c *ServerConfig) { c.Zlink = on })
	r.fb.attach = func(p Peer, req AttachReq) error {
		from := uint64(1)
		if req.Since != nil {
			from = *req.Since + 1
		}
		p.Send(AttachedMsg{V: 1, T: TAttached, Session: "s-1", FirstSeq: 1, LastSeq: 40, ReplayFrom: from})
		p.Send(BacklogMsg{V: 1, T: TBacklog, Session: "s-1", Entries: raws[from-1:], Done: true})
		return nil
	}
	return r, raws
}

func gotBacklog(t *testing.T, c *Client) []Entry {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-c.Events():
			if b, ok := ev.(Backlog); ok {
				return b.Entries
			}
		case <-deadline:
			t.Fatal("no backlog")
		}
	}
}

func TestZlinkNegotiatedAndResumeReplay(t *testing.T) {
	r, raws := zlinkRig(t, true)
	c, err := r.dial(ClientOptions{Zlink: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !c.HasZlink() {
		t.Fatal("zlink not agreed")
	}
	if err := c.Attach(context.Background(), "s-1", nil, 100); err != nil {
		t.Fatal(err)
	}
	es := gotBacklog(t, c)
	if len(es) != 40 || es[0].Seq() != 1 || es[39].Seq() != 40 {
		t.Fatalf("entries %d", len(es))
	}
	// a resume from seq 30 (a new connection) replays 31..40, the seqs those of the game bytes
	c2, err := r.dial(ClientOptions{Zlink: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	since := uint64(30)
	if err := c2.Attach(context.Background(), "s-1", &since, 100); err != nil {
		t.Fatal(err)
	}
	es = gotBacklog(t, c2)
	if len(es) != 10 || es[0].Seq() != 31 || c2.LastSeq("s-1") != 40 {
		t.Fatalf("resume: %d entries, last %d", len(es), c2.LastSeq("s-1"))
	}
	var want proto.Line
	_ = json.Unmarshal(raws[33], &want)
	if es[3].Line == nil || es[3].Line.Seq != 34 || es[3].Line.Spans[0].S != want.Spans[0].S {
		t.Fatal("replayed entry differs from the original bytes")
	}
	// a long client request is compressed too and arrives intact at the backend
	long := string(gameText(5000))
	if err := c2.Send(context.Background(), "s-1", long); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "send arrived", func() bool { return slices.Contains(r.fb.records(), "send s-1 "+long) })
}

// rawHello authenticates a raw websocket with the given offer and returns it with the welcome.
func rawHello(t *testing.T, r *rig, offer []string) (*websocket.Conn, Welcome) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, r.url, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	var ch Challenge
	_, data, _ := ws.Read(ctx)
	_ = json.Unmarshal(data, &ch)
	key, _ := auth.GenerateKey()
	code, _, _ := r.as.NewPairing()
	r.enrol(key, code)
	sig, _ := auth.SignNonce(key, ch.Nonce)
	b, _ := json.Marshal(Hello{V: 1, T: THello, PublicKey: auth.PublicKeyB64(key), Sig: sig, Offer: offer})
	_ = ws.Write(ctx, websocket.MessageText, b)
	typ, data, err := ws.Read(ctx)
	var w Welcome
	if err != nil || typ != websocket.MessageText || json.Unmarshal(data, &w) != nil || w.T != TWelcome {
		t.Fatalf("welcome: %v %s", err, data)
	}
	return ws, w
}

// attachAndRead attaches on a raw connection and returns the type of every message until the backlog.
func attachAndRead(t *testing.T, ws *websocket.Conn) []websocket.MessageType {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b, _ := json.Marshal(map[string]any{"v": 1, "t": TAttach, "session": "s-1"})
	_ = ws.Write(ctx, websocket.MessageText, b)
	var types []websocket.MessageType
	for {
		typ, data, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		types = append(types, typ)
		if typ == websocket.MessageBinary {
			z, err := zlinkDecode(data, MaxFrameBytes)
			if err != nil {
				t.Fatal(err)
			}
			data = z
		}
		if strings.Contains(string(data), `"backlog"`) {
			return types
		}
	}
}

func TestZlinkMixedPeersAndDefaultOff(t *testing.T) {
	r, _ := zlinkRig(t, true)
	// a client that did not offer it sees plain text only and no mention of zlink in negotiated
	ws, w := rawHello(t, r, nil)
	if slices.Contains(w.Negotiated, FeatureZlink) {
		t.Fatal("negotiated without an offer")
	}
	for _, typ := range attachAndRead(t, ws) {
		if typ != websocket.MessageText {
			t.Fatal("binary frame for a peer that did not offer zlink")
		}
	}
	// one that did gets binary for the large frame, text for the small ones
	ws2, w2 := rawHello(t, r, []string{FeatureZlink})
	if !slices.Contains(w2.Negotiated, FeatureZlink) || !slices.Contains(w2.Features, FeatureZlink) {
		t.Fatalf("not negotiated: %+v", w2)
	}
	if ts := attachAndRead(t, ws2); ts[len(ts)-1] != websocket.MessageBinary {
		t.Fatalf("backlog not compressed: %v", ts)
	}
	// the server with the feature off: offering changes nothing
	r2, _ := zlinkRig(t, false)
	ws3, w3 := rawHello(t, r2, []string{FeatureZlink})
	if slices.Contains(w3.Negotiated, FeatureZlink) || slices.Contains(w3.Features, FeatureZlink) {
		t.Fatalf("zlink announced while off: %+v", w3)
	}
	for _, typ := range attachAndRead(t, ws3) {
		if typ != websocket.MessageText {
			t.Fatal("binary frame from a server with zlink off")
		}
	}
	c, err := r2.dial(ClientOptions{Zlink: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.HasZlink() {
		t.Fatal("client believes zlink is on")
	}
	// a client without the option, against a server with it, stays plain
	c3, err := r.dial(ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer c3.Close()
	if c3.HasZlink() {
		t.Fatal("zlink agreed without an offer")
	}
}

func TestZlinkServerRefusesBombAndUnnegotiatedBinary(t *testing.T) {
	r, _ := zlinkRig(t, true)
	ws, _ := rawHello(t, r, []string{FeatureZlink})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = ws.Write(ctx, websocket.MessageBinary, deflateOf(make([]byte, 64<<20)))
	if _, _, err := ws.Read(ctx); err == nil {
		t.Fatal("connection survived a decompression bomb")
	}
	ws2, _ := rawHello(t, r, nil)
	_ = ws2.Write(ctx, websocket.MessageBinary, deflateOf(gameText(1000)))
	if _, _, err := ws2.Read(ctx); err == nil {
		t.Fatal("binary accepted from a peer that did not negotiate")
	}
}

func BenchmarkZlinkEncode(b *testing.B) {
	in := gameText(32 << 10)
	z := zlinkEncode(in)
	b.SetBytes(int64(len(in)))
	b.ReportMetric(float64(len(in))/float64(len(z)), "ratio")
	for b.Loop() {
		zlinkEncode(in)
	}
}
