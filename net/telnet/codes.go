// SPDX-License-Identifier: GPL-3.0-or-later

package telnet

import "bytes"

// CodesVersion is the version of the ParseCodes table (Mudlet's parseTelnetCodes table version).
const CodesVersion = 1

// codes are the "<..>" names ParseCodes knows: hex digits, O_ telnet options, ASCII control names
// and T_ telnet commands (Mudlet's TLuaInterpreter::parseTelnetCodes table, version 1, including
// its "<DC2" spelling).
var codes = map[string]byte{
	"<00>": 0x00, "<O_BINARY>": 0x00, "<NUL>": 0x00,
	"<01>": 0x01, "<O_ECHO>": 0x01, "<SOH>": 0x01,
	"<02>": 0x02, "<STX>": 0x02,
	"<03>": 0x03, "<O_SGA>": 0x03, "<ETX>": 0x03,
	"<04>": 0x04, "<EOT>": 0x04,
	"<05>": 0x05, "<O_STATUS>": 0x05, "<ENQ>": 0x05,
	"<06>": 0x06, "<ACK>": 0x06,
	"<07>": 0x07, "<BELL>": 0x07,
	"<08>": 0x08, "<BS>": 0x08,
	"<09>": 0x09, "<HTAB>": 0x09,
	"<0A>": 0x0a, "<LF>": 0x0a,
	"<0B>": 0x0b, "<VTAB>": 0x0b,
	"<0C>": 0x0c,
	"<0D>": 0x0d, "<CR>": 0x0d,
	"<0E>": 0x0e, "<SO>": 0x0e,
	"<0F>": 0x0f, "<SI>": 0x0f,
	"<10>": 0x10, "<DLE>": 0x10,
	"<11>": 0x11, "<DC1>": 0x11,
	"<12>": 0x12, "<DC2": 0x12,
	"<13>": 0x13, "<DC3>": 0x13,
	"<14>": 0x14, "<DC4>": 0x14,
	"<15>": 0x15, "<NAK>": 0x15,
	"<16>": 0x16, "<SYN>": 0x16,
	"<17>": 0x17, "<ETB>": 0x17,
	"<18>": 0x18, "<O_TERM>": 0x18, "<CAN>": 0x18,
	"<19>": 0x19, "<O_EOR>": 0x19, "<EM>": 0x19,
	"<1A>": 0x1a, "<SUB>": 0x1a,
	"<1B>": 0x1b, "<ESC>": 0x1b,
	"<1C>": 0x1c, "<FS>": 0x1c,
	"<1D>": 0x1d, "<GS>": 0x1d,
	"<1E>": 0x1e, "<RS>": 0x1e,
	"<1F>": 0x1f, "<O_NAWS>": 0x1f, "<US>": 0x1f,
	"<SP>":         0x20,
	"<O_NENV>":     0x27,
	"<O_CHARS>":    0x2a,
	"<O_KERMIT>":   0x2f,
	"<O_MSDP>":     0x45,
	"<O_MSSP>":     0x46,
	"<O_MCCP>":     0x55,
	"<O_MCCP2>":    0x56,
	"<O_MSP>":      0x5a,
	"<O_MXP>":      0x5b,
	"<O_ZENITH>":   0x5d,
	"<O_AARDWULF>": 0x66,
	"<DEL>":        0x7f,
	"<O_ATCP>":     0xc8,
	"<O_GMCP>":     0xc9,
	"<T_EOR>":      0xef,
	"<F0>":         0xf0, "<T_SE>": 0xf0,
	"<F1>": 0xf1, "<T_NOP>": 0xf1,
	"<F2>": 0xf2, "<T_DM>": 0xf2,
	"<F3>": 0xf3, "<T_BRK>": 0xf3,
	"<F4>": 0xf4, "<T_IP>": 0xf4,
	"<F5>": 0xf5, "<T_ABOP>": 0xf5,
	"<F6>": 0xf6, "<T_AYT>": 0xf6,
	"<F7>": 0xf7, "<T_EC>": 0xf7,
	"<F8>": 0xf8, "<T_EL>": 0xf8,
	"<F9>": 0xf9, "<T_GA>": 0xf9,
	"<FA>": 0xfa, "<T_SB>": 0xfa,
	"<FB>": 0xfb, "<T_WILL>": 0xfb,
	"<FC>": 0xfc, "<T_WONT>": 0xfc,
	"<FD>": 0xfd, "<T_DO>": 0xfd,
	"<FE>": 0xfe, "<T_DONT>": 0xfe,
	"<FF>": 0xff, "<T_IAC>": 0xff,
}

// ParseCodes turns "<..>" codes into the bytes they name, so telnet data can be written readably
// ("<T_IAC><T_SB><O_GMCP>Core.Ping<T_IAC><T_SE>"): "<<" is '<' and ">>" is '>'; an unknown tag, a
// lone '<' or '>' stays as it is (Mudlet's parseTelnetCodes). "<0C>" is form feed; note that Mudlet's
// table also lists "<FF>" for form feed, where the later IAC entry wins.
func ParseCodes(in []byte) []byte {
	out := make([]byte, 0, len(in))
	for i := 0; i < len(in); i++ {
		c := in[i]
		if c == '<' {
			if i+1 < len(in) && in[i+1] == '<' {
				out = append(out, '<')
				i++
				continue
			}
			if end := bytes.IndexByte(in[i:], '>'); end > 0 {
				tag := string(in[i : i+end+1])
				if b, ok := codes[tag]; ok {
					out = append(out, b)
				} else {
					out = append(out, tag...)
				}
				i += end
				continue
			}
		} else if c == '>' && i+1 < len(in) && in[i+1] == '>' {
			out = append(out, '>')
			i++
			continue
		}
		out = append(out, c)
	}
	return out
}
