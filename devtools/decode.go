// SPDX-License-Identifier: GPL-3.0-or-later

package devtools

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/waypointmu/waypointmu/net/proto/msdp"
	"github.com/waypointmu/waypointmu/net/proto/mssp"
	"github.com/waypointmu/waypointmu/net/telnet"
)

// Frame kinds.
const (
	KindText = "text" // a run of application data
	KindCmd  = "cmd"  // IAC GA, EOR, NOP, AYT ...
	KindNeg  = "neg"  // IAC WILL/WONT/DO/DONT <option>
	KindSB   = "sb"   // IAC SB <option> ... IAC SE
	KindMCCP = "mccp" // compression switched on or off
	KindNote = "note" // connect, disconnect, recording gaps
)

// Frame is one decoded piece of a session's telnet stream.
type Frame struct {
	Seq      uint64 `json:"seq"`
	T        int64  `json:"t"` // unix milliseconds
	Session  string `json:"session"`
	Dir      string `json:"dir"` // "in" (from the game) or "out"
	Kind     string `json:"kind"`
	Cmd      string `json:"cmd,omitempty"`     // WILL, DO, GA ... for cmd and neg
	Opt      int    `json:"opt,omitempty"`     // option number for neg and sb
	OptName  string `json:"optName,omitempty"` // "GMCP"
	Proto    string `json:"proto,omitempty"`   // decoder used: gmcp, msdp, mssp, atcp, ttype, naws, charset, environ, mccp, mxp
	Name     string `json:"name,omitempty"`    // GMCP / ATCP package
	Value    any    `json:"value,omitempty"`   // decoded payload
	Text     string `json:"text,omitempty"`    // text runs (UTF-8, invalid bytes replaced); notes
	Raw      []byte `json:"raw,omitempty"`     // exact bytes (incoming: after MCCP inflation)
	Wire     int    `json:"wire,omitempty"`    // bytes read off the wire for this chunk when compressed
	On       bool   `json:"on,omitempty"`      // mccp on/off
	Redacted bool   `json:"redacted,omitempty"`
	Len      int    `json:"len,omitempty"` // redacted frames: the length of what was hidden
	// Via names the relay a frame was seen through: the frame is what this client received from
	// that relay (a line, a GMCP or MSDP message, a session state), not the raw telnet bytes, which
	// only the relay has. "" for a direct connection's own tap.
	Via string `json:"via,omitempty"`
}

// size is roughly what a frame costs in the ring.
func (f *Frame) size() int {
	return 160 + len(f.Raw) + len(f.Text) + len(f.Name)
}

// decoder turns one direction of a telnet stream into frames. Sequences split across chunks are
// held until they complete.
type decoder struct {
	st   uint8
	cmd  byte
	opt  byte
	sb   []byte
	txt  []byte
	pend []byte // bytes of the frame being collected (raw)
}

const (
	dData uint8 = iota
	dIAC
	dNeg
	dSB
	dSBData
	dSBIAC
)

const maxSB = 1 << 20

// feed decodes p, calling emit for every complete frame. Text is emitted at the end of each chunk
// (a text run never waits for the next read).
func (d *decoder) feed(p []byte, emit func(Frame)) {
	flush := func() {
		if len(d.txt) > 0 {
			emit(textFrame(d.txt))
			d.txt = nil
		}
	}
	for _, c := range p {
		switch d.st {
		case dData:
			if c == telnet.IAC {
				d.st = dIAC
			} else {
				d.txt = append(d.txt, c)
			}
		case dIAC:
			d.st = dData
			switch c {
			case telnet.IAC:
				d.txt = append(d.txt, telnet.IAC, telnet.IAC)
			case telnet.WILL, telnet.WONT, telnet.DO, telnet.DONT:
				d.cmd, d.st = c, dNeg
			case telnet.SB:
				d.st = dSB
			default:
				flush()
				emit(Frame{Kind: KindCmd, Cmd: CommandName(c), Raw: []byte{telnet.IAC, c}})
			}
		case dNeg:
			d.st = dData
			flush()
			emit(Frame{Kind: KindNeg, Cmd: CommandName(d.cmd), Opt: int(c), OptName: OptionName(c),
				Raw: []byte{telnet.IAC, d.cmd, c}})
		case dSB:
			d.opt, d.sb, d.st = c, nil, dSBData
		case dSBData:
			if c == telnet.IAC {
				d.st = dSBIAC
				continue
			}
			if len(d.sb) < maxSB {
				d.sb = append(d.sb, c)
			}
		case dSBIAC:
			switch c {
			case telnet.SE:
				d.st = dData
				flush()
				emit(sbFrame(d.opt, d.sb))
				d.sb = nil
			case telnet.IAC:
				d.sb = append(d.sb, telnet.IAC)
				d.st = dSBData
			default:
				d.st = dSBData
			}
		}
	}
	flush()
}

func textFrame(raw []byte) Frame {
	r := append([]byte(nil), raw...)
	t := bytes.ReplaceAll(r, []byte{telnet.IAC, telnet.IAC}, []byte{telnet.IAC})
	return Frame{Kind: KindText, Raw: r, Text: strings.ToValidUTF8(string(t), string(utf8.RuneError))}
}

// sbRaw re-encodes a subnegotiation (IAC doubled inside).
func sbRaw(opt byte, data []byte) []byte {
	out := []byte{telnet.IAC, telnet.SB, opt}
	out = append(out, telnet.Escape(data)...)
	return append(out, telnet.IAC, telnet.SE)
}

func sbFrame(opt byte, data []byte) Frame {
	f := Frame{Kind: KindSB, Opt: int(opt), OptName: OptionName(opt), Raw: sbRaw(opt, data)}
	decodeSB(&f, opt, data)
	return f
}

// Subnegotiation codes shared by TTYPE, CHARSET and NEW-ENVIRON.
const (
	sbIS   = 0
	sbSEND = 1
	sbINFO = 2
)

func decodeSB(f *Frame, opt byte, data []byte) {
	switch opt {
	case telnet.OptGMCP, 200: // GMCP, ATCP
		f.Proto = "gmcp"
		if opt == 200 {
			f.Proto = "atcp"
		}
		name, body, _ := strings.Cut(string(data), " ")
		if opt == 200 {
			// ATCP separates the package from its value with a space or a newline
			if i := strings.IndexAny(string(data), " \n"); i >= 0 {
				name, body = string(data[:i]), string(data[i+1:])
			}
		}
		f.Name = name
		body = strings.TrimSpace(body)
		if body != "" {
			var v any
			if opt == telnet.OptGMCP && json.Unmarshal([]byte(body), &v) == nil {
				f.Value = v
			} else {
				f.Text = strings.ToValidUTF8(body, string(utf8.RuneError))
			}
		}
	case telnet.OptMSDP:
		f.Proto = "msdp"
		m := map[string]any{}
		for _, kv := range msdp.Parse(data) {
			m[kv.Name] = kv.Value
		}
		f.Value = m
	case telnet.OptMSSP:
		f.Proto = "mssp"
		m := map[string]any{}
		for _, kv := range mssp.Parse(data) {
			switch old := m[kv[0]].(type) {
			case nil:
				m[kv[0]] = kv[1]
			case []any:
				m[kv[0]] = append(old, kv[1])
			default:
				m[kv[0]] = []any{old, kv[1]}
			}
		}
		f.Value = m
	case telnet.OptTType:
		f.Proto = "ttype"
		if len(data) > 0 && data[0] == sbIS {
			f.Value = map[string]any{"op": "IS", "value": string(data[1:])}
		} else if len(data) > 0 && data[0] == sbSEND {
			f.Value = map[string]any{"op": "SEND"}
		}
	case telnet.OptNAWS:
		f.Proto = "naws"
		if len(data) == 4 {
			f.Value = map[string]any{"cols": float64(binary.BigEndian.Uint16(data)), "rows": float64(binary.BigEndian.Uint16(data[2:]))}
		}
	case telnet.OptCharset:
		f.Proto = "charset"
		f.Value = decodeCharset(data)
	case telnet.OptNewEnv, 36:
		f.Proto = "environ"
		f.Value = decodeEnviron(data)
	case telnet.OptMCCP2:
		f.Proto = "mccp"
		f.Value = map[string]any{"op": "start"}
	case telnet.OptMXP:
		f.Proto = "mxp"
		f.Value = map[string]any{"op": "start"}
	}
}

func decodeCharset(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	ops := map[byte]string{1: "REQUEST", 2: "ACCEPTED", 3: "REJECTED", 4: "TTABLE-IS", 5: "TTABLE-REJECTED", 6: "TTABLE-ACK", 7: "TTABLE-NAK"}
	op, ok := ops[b[0]]
	if !ok {
		op = "OP-" + strconv.Itoa(int(b[0]))
	}
	m := map[string]any{"op": op}
	rest := b[1:]
	switch b[0] {
	case 1:
		if bytes.HasPrefix(rest, []byte("[TTABLE]")) && len(rest) > 9 {
			rest = rest[9:]
		}
		if len(rest) > 1 {
			sep := string(rest[0])
			list := []any{}
			for _, c := range strings.Split(string(rest[1:]), sep) {
				list = append(list, c)
			}
			m["charsets"] = list
		}
	case 2:
		m["charset"] = string(rest)
	}
	return m
}

func decodeEnviron(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	ops := map[byte]string{sbIS: "IS", sbSEND: "SEND", sbINFO: "INFO"}
	m := map[string]any{"op": ops[b[0]]}
	var vars []any
	var cur map[string]any
	var field *strings.Builder
	for i := 1; i < len(b); i++ {
		c := b[i]
		switch c {
		case 0, 3: // VAR, USERVAR
			if cur != nil {
				flushEnv(cur, field)
			}
			cur = map[string]any{"type": map[byte]string{0: "VAR", 3: "USERVAR"}[c], "name": ""}
			vars = append(vars, cur)
			field = &strings.Builder{}
			cur["_f"] = "name"
		case 1: // VALUE
			if cur != nil {
				flushEnv(cur, field)
				field = &strings.Builder{}
				cur["_f"] = "value"
			}
		case 2: // ESC
			if i+1 < len(b) && field != nil {
				i++
				field.WriteByte(b[i])
			}
		default:
			if field != nil {
				field.WriteByte(c)
			}
		}
	}
	if cur != nil {
		flushEnv(cur, field)
	}
	for _, v := range vars {
		delete(v.(map[string]any), "_f")
	}
	if vars != nil {
		m["vars"] = vars
	}
	return m
}

func flushEnv(cur map[string]any, field *strings.Builder) {
	if field == nil {
		return
	}
	k, _ := cur["_f"].(string)
	if k != "" {
		cur[k] = field.String()
	}
}
