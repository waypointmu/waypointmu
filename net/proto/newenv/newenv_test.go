package newenv

import (
	"bytes"
	"strconv"
	"testing"

	"github.com/waypointmu/waypointmu/net/proto/ttype"
	"github.com/waypointmu/waypointmu/net/telnet"
)

func mtts(t *testing.T, e telnet.EnvInfo) string {
	t.Helper()
	return Values(e)["MTTS"]
}

// The MTTS variable carries the screen reader bit (64) exactly when the client says a screen reader is used.
func TestMTTSVariableScreenReader(t *testing.T) {
	e := telnet.EnvInfo{TermName: "xterm-256color", UTF8: true}
	off := mtts(t, e)
	if n, _ := strconv.Atoi(off); n&ttype.Screen != 0 {
		t.Fatalf("MTTS %s has the screen reader bit without a screen reader", off)
	}
	e.ScreenReader = true
	on := mtts(t, e)
	if n, _ := strconv.Atoi(on); n&ttype.Screen == 0 {
		t.Fatalf("MTTS %s lacks the screen reader bit", on)
	}
}

// An answer to SEND "MTTS" holds the value, as an IS with the variable and its value.
func TestAnswerMTTSValue(t *testing.T) {
	e := telnet.EnvInfo{TermName: "xterm", ScreenReader: true}
	body := append([]byte{varT}, "MTTS"...)
	got := Answer(e, body)
	want := append([]byte{is, varT}, "MTTS"...)
	want = append(want, value)
	want = append(want, mtts(t, e)...)
	if !bytes.Equal(got, want) {
		t.Errorf("answer %q, want %q", got, want)
	}
}
