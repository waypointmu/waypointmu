// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"
)

// /abi calls table entries through abi.Invoke; the result and the error go to TF variables.
func TestABICommand(t *testing.T) {
	e, _ := newEngine(t)
	run := func(line string) (res, errv string) {
		_ = e.Do(func() {
			e.in.Exec(line)
			res, errv = e.in.Var("abi_result"), e.in.Var("abi_error")
		})
		return
	}
	if r, er := run("/abi perm.has ui:slot"); r != "true" || er != "" {
		t.Fatalf("perm.has: %q %q", r, er)
	}
	if r, _ := run(`/abi crypto.sha256 abc`); r != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("sha256: %q", r)
	}
	if r, _ := run(`/abi crypto.sha256 {"base64":["YWJj"]}`); !strings.HasPrefix(r, "ba78") {
		t.Fatalf("sha256 base64: %q", r)
	}
	if r, _ := run(`/abi supports widget.box`); r == "" {
		t.Fatal("supports gave nothing")
	}
	if r, er := run("/abi crypto.random 0"); r != "" || !strings.Contains(er, "n must be 1..65536") {
		t.Fatalf("an error goes to abi_error: %q %q", r, er)
	}
	if _, er := run("/abi no.such.entry"); !strings.Contains(er, "no such entry") {
		t.Fatalf("unknown entry: %q", er)
	}
	_ = e.Do(func() {
		e.in.Exec("/abi -i 9 perm.has ui:slot")
		if got := e.in.Var("abi_result_9"); got != "true" {
			t.Errorf("abi_result_9 = %q", got)
		}
	})
}
