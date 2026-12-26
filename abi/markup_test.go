// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"strings"
	"testing"
)

func TestParseXML(t *testing.T) {
	r, err := parseXML("<?xml version=\"1.0\"?>\n<a x=\"1\" b:y=\"&amp;2\">one<!-- c --><![CDATA[<two>]]>\n  <b/></a>")
	if err != nil {
		t.Fatal(err)
	}
	kids := r["children"].([]any)
	b := kids[len(kids)-1].(map[string]any)
	if r["name"] != "a" || r["attrs"].(map[string]any)["b:y"] != "&2" || r["attrOrder"].([]any)[1] != "b:y" ||
		kids[0].(map[string]any)["text"] != "one<two>\n  " || b["name"] != "b" || b["line"] != 3.0 || b["col"] != 3.0 {
		t.Fatalf("%v", r)
	}
	for _, bad := range []string{"", "<a>", "<a></b>", "<a/><b/>", "x<a/>", "<!DOCTYPE a><a/>", `<a x="1" x="2"/>`, "<a>&nbsp;</a>",
		strings.Repeat("<a>", 65) + strings.Repeat("</a>", 65)} {
		if _, err := parseXML(bad); err == nil || bad != "" && !strings.HasPrefix(err.Error(), "line ") && !strings.HasPrefix(err.Error(), "the ") {
			t.Errorf("%.40q: %v", bad, err)
		}
	}
}

func TestParseHTML(t *testing.T) {
	r, err := parseHTML(`<DIV data-mud-action="look" class=a>hp&nbsp;<b>5<br></DIV><script>x<1</script>`)
	if err != nil {
		t.Fatal(err)
	}
	div := r["children"].([]any)[0].(map[string]any)
	if r["name"] != "fragment" || div["name"] != "div" || div["attrs"].(map[string]any)["data-mud-action"] != "look" ||
		div["text"] != "hp\u00a0" || div["children"].([]any)[1].(map[string]any)["name"] != "b" {
		t.Fatalf("%v", r)
	}
	if _, err := parseHTML(strings.Repeat("<div>", 200)); err == nil {
		t.Error("too deep was read")
	}
}
