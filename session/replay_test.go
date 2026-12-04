// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"encoding/binary"
	"testing"
	"time"
)

func record(delay int64, wide bool, payload string) []byte {
	var b []byte
	if wide {
		b = binary.BigEndian.AppendUint64(b, uint64(delay))
	} else {
		b = binary.BigEndian.AppendUint32(b, uint32(delay))
	}
	b = binary.BigEndian.AppendUint32(b, uint32(len(payload)))
	return append(b, payload...)
}

func TestReplayFormat(t *testing.T) {
	narrow := append(record(0, false, "one\r\n"), record(10, false, "two\r\n")...)
	if ok, wide := CheckReplay(narrow); !ok || wide {
		t.Fatalf("narrow: ok %v wide %v", ok, wide)
	}
	c, bad := ReadReplayChunk(narrow, 0, false)
	if bad || string(c.Data) != "one\r\n" {
		t.Fatalf("first record: %q %v", c.Data, bad)
	}
	c, bad = ReadReplayChunk(narrow, c.Next, false)
	if bad || string(c.Data) != "two\r\n" || c.Delay != 10*time.Millisecond {
		t.Fatalf("second record: %+v %v", c, bad)
	}
	wideRec := record(0, true, "Zq\n")
	if ok, wide := CheckReplay(wideRec); !ok || !wide {
		t.Fatalf("wide: ok %v wide %v", ok, wide)
	}
	for _, bad := range [][]byte{[]byte("this is not a replay"), make([]byte, 64), {0, 0}, {0, 0, 0, 0, 255, 255, 255, 255}} {
		if ok, _ := CheckReplay(bad); ok {
			t.Errorf("%q passed as a replay", bad)
		}
	}
}
