// SPDX-License-Identifier: GPL-3.0-or-later

package devtools

import "strconv"

// optionNames are the telnet options by number, from IANA's telnet options registry plus the MUD
// protocols that use unregistered numbers.
var optionNames = map[byte]string{
	0: "BINARY", 1: "ECHO", 2: "RCP", 3: "SGA", 4: "NAMS", 5: "STATUS", 6: "TIMING-MARK", 7: "RCTE",
	8: "NAOL", 9: "NAOP", 10: "NAOCRD", 11: "NAOHTS", 12: "NAOHTD", 13: "NAOFFD", 14: "NAOVTS",
	15: "NAOVTD", 16: "NAOLFD", 17: "EXTEND-ASCII", 18: "LOGOUT", 19: "BM", 20: "DET", 21: "SUPDUP",
	22: "SUPDUP-OUTPUT", 23: "SEND-LOCATION", 24: "TTYPE", 25: "EOR", 26: "TUID", 27: "OUTMRK",
	28: "TTYLOC", 29: "3270-REGIME", 30: "X.3-PAD", 31: "NAWS", 32: "TSPEED", 33: "LFLOW",
	34: "LINEMODE", 35: "XDISPLOC", 36: "ENVIRON", 37: "AUTHENTICATION", 38: "ENCRYPT",
	39: "NEW-ENVIRON", 40: "TN3270E", 41: "XAUTH", 42: "CHARSET", 43: "RSP", 44: "COM-PORT",
	45: "SLE", 46: "START-TLS", 47: "KERMIT", 48: "SEND-URL", 49: "FORWARD-X",
	69: "MSDP", 70: "MSSP", 85: "MCCP1", 86: "MCCP2", 87: "MCCP3", 90: "MSP", 91: "MXP", 93: "ZMP",
	102: "AARDWOLF", 200: "ATCP", 201: "GMCP", 255: "EXOPL",
}

// OptionName names a telnet option ("GMCP"), or gives its number when it has no name.
func OptionName(opt byte) string {
	if n, ok := optionNames[opt]; ok {
		return n
	}
	return "OPT-" + strconv.Itoa(int(opt))
}

var cmdNames = map[byte]string{
	236: "EOF", 237: "SUSP", 238: "ABORT", 239: "EOR", 240: "SE", 241: "NOP", 242: "DM", 243: "BRK",
	244: "IP", 245: "AO", 246: "AYT", 247: "EC", 248: "EL", 249: "GA", 250: "SB", 251: "WILL",
	252: "WONT", 253: "DO", 254: "DONT", 255: "IAC",
}

// CommandName names a telnet command byte ("WILL").
func CommandName(c byte) string {
	if n, ok := cmdNames[c]; ok {
		return n
	}
	return "CMD-" + strconv.Itoa(int(c))
}
