// SPDX-License-Identifier: GPL-3.0-or-later

package devtools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/itsnotyoutoday/waypointmu/net/telnet"
)

// CaptureFormat and CaptureVersion name the capture file format (docs/design/17-devtools.md).
const (
	CaptureFormat  = "wpmu-capture"
	CaptureVersion = 1
	CaptureExt     = ".wpcap.zst"
)

// CaptureHeader is a capture's first line.
type CaptureHeader struct {
	Format   string   `json:"format"`
	Version  int      `json:"version"`
	Client   string   `json:"client,omitempty"`
	Created  string   `json:"created"`
	Sessions []string `json:"sessions"`
	Redacted bool     `json:"redacted"`
}

// Capture is a read capture.
type Capture struct {
	Header CaptureHeader
	Frames []Frame
}

// Export writes the network ring for session ("" = every session) as a capture: zstd-compressed
// NDJSON, a header line then one frame per line. Secrets were redacted when the frames were
// recorded, so nothing is left to hide here.
func (h *Hub) Export(w io.Writer, session string) error {
	frames := h.Frames(session)
	return WriteCapture(w, h.o.Client, h.o.Now(), frames)
}

// WriteCapture writes frames as a capture.
func WriteCapture(w io.Writer, client string, created time.Time, frames []Frame) error {
	seen := map[string]bool{}
	hdr := CaptureHeader{Format: CaptureFormat, Version: CaptureVersion, Client: client,
		Created: created.UTC().Format(time.RFC3339), Sessions: []string{}, Redacted: true}
	for _, f := range frames {
		if !seen[f.Session] {
			seen[f.Session] = true
			hdr.Sessions = append(hdr.Sessions, f.Session)
		}
	}
	zw, err := zstd.NewWriter(w)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(zw)
	if err := enc.Encode(hdr); err != nil {
		zw.Close()
		return err
	}
	for i := range frames {
		if err := enc.Encode(&frames[i]); err != nil {
			zw.Close()
			return err
		}
	}
	return zw.Close()
}

// ErrNotCapture is returned when a file is not a capture.
var ErrNotCapture = errors.New("devtools: not a capture")

// ReadCapture reads a capture (zstd-compressed or plain NDJSON).
func ReadCapture(r io.Reader) (*Capture, error) {
	br := bufio.NewReader(r)
	var src io.Reader = br
	if magic, _ := br.Peek(4); bytes.Equal(magic, []byte{0x28, 0xb5, 0x2f, 0xfd}) {
		zr, err := zstd.NewReader(br)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		src = zr
	}
	dec := json.NewDecoder(src)
	c := &Capture{}
	if err := dec.Decode(&c.Header); err != nil || c.Header.Format != CaptureFormat {
		return nil, ErrNotCapture
	}
	if c.Header.Version > CaptureVersion {
		return nil, fmt.Errorf("devtools: capture version %d is newer than this client reads (%d)", c.Header.Version, CaptureVersion)
	}
	for {
		var f Frame
		err := dec.Decode(&f)
		if err == io.EOF {
			return c, nil
		}
		if err != nil {
			return nil, err
		}
		c.Frames = append(c.Frames, f)
	}
}

// ReplayOptions control Replay.
type ReplayOptions struct {
	Session string  // "" = the capture's first session
	Speed   float64 // 0 = as fast as possible; 1 = real time; 2 = twice as fast
}

// IncomingStream is the bytes a session received, in order, as a plain stream: MCCP start
// subnegotiations are dropped (the bytes after them were recorded inflated), so a client reading
// it never tries to decompress.
func (c *Capture) IncomingStream(session string) []byte {
	var out []byte
	for _, f := range c.incoming(session) {
		out = append(out, f.Raw...)
	}
	return out
}

func (c *Capture) firstSession() string {
	if len(c.Header.Sessions) > 0 {
		return c.Header.Sessions[0]
	}
	for _, f := range c.Frames {
		return f.Session
	}
	return ""
}

func (c *Capture) incoming(session string) []Frame {
	if session == "" {
		session = c.firstSession()
	}
	var out []Frame
	for _, f := range c.Frames {
		if f.Session != session || f.Dir != "in" || len(f.Raw) == 0 {
			continue
		}
		if f.Kind == KindSB && f.Opt == telnet.OptMCCP2 {
			continue
		}
		out = append(out, f)
	}
	return out
}

// Replay writes a session's incoming frames to w with their recorded timing scaled by Speed.
func (c *Capture) Replay(ctx context.Context, w io.Writer, o ReplayOptions) error {
	var last int64
	for i, f := range c.incoming(o.Session) {
		if o.Speed > 0 && i > 0 && f.T > last {
			d := time.Duration(float64(time.Duration(f.T-last)*time.Millisecond) / o.Speed)
			t := time.NewTimer(d)
			select {
			case <-ctx.Done():
				t.Stop()
				return ctx.Err()
			case <-t.C:
			}
		}
		last = f.T
		if _, err := w.Write(f.Raw); err != nil {
			return err
		}
	}
	return nil
}

// ReplayServer listens on addr ("127.0.0.1:0") and replays the capture to each client that
// connects, then keeps the connection open until the client closes it or ctx ends. It returns
// the listener (its Addr is where to point a client) and serves in the background.
func (c *Capture) ReplayServer(ctx context.Context, addr string, o ReplayOptions) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				if c.Replay(ctx, conn, o) != nil {
					return
				}
				io.Copy(io.Discard, conn) // hold the line open until the client leaves
			}()
		}
	}()
	return ln, nil
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// CaptureName is the file name a capture of session gets: <world>-<yyyymmdd-hhmmss>.wpcap.zst.
func CaptureName(session string, t time.Time) string {
	s := unsafeName.ReplaceAllString(session, "_")
	if s == "" {
		s = "all"
	}
	return s + "-" + t.Format("20060102-150405") + CaptureExt
}
