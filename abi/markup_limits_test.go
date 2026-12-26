// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"
)

func allocMiB(f func()) uint64 {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return (b.TotalAlloc - a.TotalAlloc) >> 20
}

// Text cut into many pieces by comments is joined once, not once a piece.
func TestXMLSplitTextCost(t *testing.T) {
	src := "<a>" + strings.Repeat("<!---->"+strings.Repeat("x", 73), 20_000) + "</a>"
	var root map[string]any
	got := allocMiB(func() {
		var err error
		if root, err = parseXML(src); err != nil {
			t.Fatal(err)
		}
	})
	kids := root["children"].([]any)
	if len(kids) != 1 || len(kids[0].(map[string]any)["text"].(string)) != 73*20_000 || len(root["text"].(string)) != 73*20_000 {
		t.Fatal("the text is not whole")
	}
	if got > 100 {
		t.Errorf("%d MiB allocated for %d bytes", got, len(src))
	}
}

// What indenting would make is measured before it is made, and the measure is exact.
func TestIndentJSONLimit(t *testing.T) {
	deep := []byte(strings.Repeat("[", 120) + strings.Repeat("1,", 100_000) + "1" + strings.Repeat("]", 120))
	got := allocMiB(func() {
		if _, err := IndentJSON(deep, 8); err == nil {
			t.Fatal("too long a text was made")
		}
	})
	if got > 1 {
		t.Errorf("%d MiB allocated to refuse it", got)
	}
	for _, src := range []string{`{"a":[],"b":{},"c":"[{,:\"\\","d":[1,{"e":null}]}`, `[]`, `"x"`} {
		out, err := IndentJSON([]byte(src), 4)
		if err != nil {
			t.Fatal(err)
		}
		if n := indentedSize([]byte(src), 4); n != len(out) || !json.Valid([]byte(out)) {
			t.Errorf("%s: measured %d, made %d", src, n, len(out))
		}
	}
}
