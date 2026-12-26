// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import "testing"

type cmdRec struct{ got []string }

func (c *cmdRec) RunCommand(_ string, _ Owner, cmd string, _ map[string]Value) {
	c.got = append(c.got, cmd)
}

// A command is one line: what a row or a data path puts into it cannot add another.
func TestCommandDataIsOneLine(t *testing.T) {
	rec := &cmdRec{}
	tr := NewTrees(Options{Commands: rec})
	id, err := tr.Mount("u", "s", Surface{Kind: "panel"}, &Node{ID: "r", Widget: "col", Children: []*Node{
		{ID: "l", Widget: "list", Props: map[string]Value{"rows": []any{}}, On: map[string]Action{"select": {Command: "get {name}"}}},
		{ID: "b", Widget: "button", Props: map[string]Value{"text": "x"}, On: map[string]Action{"click": {Command: "say {t}", Args: map[string]Value{"t": "@gmcp.t"}}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	tr.SetData("e", "s", "gmcp", map[string]any{"t": "hi\r\nquit\x1b[2J"})
	if err := tr.Emit(id, "l", "select", map[string]any{"name": "a\nquit"}); err != nil {
		t.Fatal(err)
	}
	if err := tr.Emit(id, "b", "click", nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"get aquit", "say hiquit[2J"}
	if len(rec.got) != 2 || rec.got[0] != want[0] || rec.got[1] != want[1] {
		t.Fatalf("commands %q", rec.got)
	}
}
