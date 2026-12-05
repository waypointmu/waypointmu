// SPDX-License-Identifier: GPL-3.0-or-later

package world

import (
	"strings"

	"github.com/itsnotyoutoday/waypointmu/session"
)

// TFType is a TF world type (/addworld -T) that tf-lib's stdlib.tf knows: its WORLD and LOGIN
// hooks match the type (as a glob, so "tiny.mush" is a "tiny.*" world) and choose the automatic
// login format and the lp setting. TF accepts any type string; a type no hook matches gets no
// automatic login and keeps the flags as they are.
type TFType struct {
	Type    string // "" is no type
	Label   string // for a choice list
	Summary string // one line: what the type does
}

// TFTypes are the world types the World forms offer, in the order shown. A world whose type is
// not listed keeps it (the forms' "Other..." entry).
var TFTypes = []TFType{
	{"", "(none)", "No type: TinyMUD-style login (connect <name> <password>); flags unchanged; on connect, a telnet login: or other unterminated prompt makes it telnet or prompt."},
	{"tiny", "tiny", "TinyMUD family: logs in with connect <name> <password>; lp off (prompts end with a newline)."},
	{"tiny.mush", "tiny.mush", "MUSH (PennMUSH, TinyMUX, RhostMUSH...): tiny's login and flags; tf-lib's MUSH commands (/name) use MUSH syntax."},
	{"tiny.muck", "tiny.muck", "MUCK (Fuzzball, TinyMUCK): tiny's login (connect <name> <password>) and flags."},
	{"lp", "lp", "LPMud: sends the name and the password on separate lines; lp on (shows unterminated prompts)."},
	{"lpp", "lpp", "LPMud with telnet end-of-prompt markers: name and password on separate lines; lp off."},
	{"diku", "diku", "DikuMUD (Circle, ROM, SMAUG...): name and password on separate lines; lp on."},
	{"aber", "aber", "AberMUD: name and password on separate lines; lp on."},
	{"prompt", "prompt", "A game with unterminated prompts and no known login: lp on; no automatic login."},
	{"telnet", "telnet", "A telnet login: answers the login: and password: prompts; lp on; local echo on except at the password."},
}

// TFTypeInfo returns the listed type t (case-insensitive), or false for a custom one.
func TFTypeInfo(t string) (TFType, bool) {
	for _, x := range TFTypes {
		if strings.EqualFold(x.Type, t) {
			return x, true
		}
	}
	return TFType{}, false
}

// DefaultTFType is the world type a new world gets from its game type (a session.GameKinds type
// or family; "" or "auto" while unknown): the MUSH family is tiny.mush, MUCK tiny.muck, MOO and
// other TinyMUD-style games tiny, LP lp, Diku diku; anything else (and unknown) has no type.
func DefaultTFType(gameType string) string {
	gt := strings.ToLower(strings.TrimSpace(gameType))
	fam := session.GameTypeFamily(gt)
	if fam == "" {
		fam = gt
	}
	switch fam {
	case "mush":
		return "tiny.mush"
	case "muck":
		return "tiny.muck"
	case "moo":
		return "tiny"
	case "lp":
		return "lp"
	case "diku":
		return "diku"
	}
	return ""
}
