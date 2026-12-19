// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"bufio"
	"net"
	"os"
	"strings"
	"testing"
)

// echoGame sends back every line it receives that starts with "say ", without the prefix.
func echoGame(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		sc := bufio.NewScanner(c)
		for sc.Scan() {
			if strings.TrimRight(sc.Text(), "\r") == "bye" {
				c.Close()
				return
			}
			if l, ok := strings.CutPrefix(strings.TrimRight(sc.Text(), "\r"), "say "); ok {
				c.Write([]byte(l + "\r\n"))
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

// a11yOf is the annotation of the shown line that contains text (nil: the line has none; ok false: no such line).
func a11yOf(r *recorder, text string) (map[string]any, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.evs {
		if e.name != "lines" {
			continue
		}
		for _, l := range e.data.([]any) {
			m := l.(map[string]any)
			var sb strings.Builder
			for _, s := range m["spans"].([]any) {
				sb.WriteString(s.(map[string]any)["s"].(string))
			}
			if m["kind"] == "game" && strings.Contains(sb.String(), text) {
				a, _ := m["a11y"].(map[string]any)
				return a, true
			}
		}
	}
	return nil, false
}

func a11yGame(t *testing.T) (*Engine, *recorder) {
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "a11y", Host: "127.0.0.1", Port: echoGame(t)}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "connected", func() bool { return r.has("% Connected to a11y.") })
	return e, r
}

func sendLine(e *Engine, text string) { e.Head().SendLine("a11y", text) }

func waitLine(t *testing.T, r *recorder, text string) map[string]any {
	t.Helper()
	var a map[string]any
	eventually(t, r, "line "+text, func() bool {
		var ok bool
		a, ok = a11yOf(r, text)
		return ok
	})
	return a
}

func TestA11ySayOnATrigger(t *testing.T) {
	e, r := a11yGame(t)
	sendLine(e, `/def -F -mregexp -t'^(.*) pages: (.*)$' = /a11y say -i Page from %{P1}`)
	sendLine(e, "say Dana pages: hello there")
	a := waitLine(t, r, "Dana pages: hello there")
	if a["say"] != "Page from Dana" || a["important"] != true {
		t.Fatalf("annotation %v", a)
	}
}

func TestA11yMuteKeepsTheLineAndOtherTriggers(t *testing.T) {
	e, r := a11yGame(t)
	sendLine(e, `/def -F -t'<Public>*' -p2 a11y_1 = /a11y mute`)
	sendLine(e, `/def -t'<Public>*' -p1 other = /echo -w%{world_name} other trigger ran`)
	sendLine(e, "say <Public> Bob: noise")
	a := waitLine(t, r, "<Public> Bob: noise")
	if a["mute"] != true {
		t.Fatalf("annotation %v", a)
	}
	eventually(t, r, "other trigger", func() bool { return r.has("other trigger ran") })
}

func TestA11yOrderCategoryAndUnmute(t *testing.T) {
	e, r := a11yGame(t)
	sendLine(e, `/def -F -t'ping*' -p3 = /a11y mute %; /a11y category channel %; /a11y say first`)
	sendLine(e, `/def -F -t'ping*' -p2 = /a11y unmute %; /a11y say second %; /a11y sound`)
	sendLine(e, "say ping now")
	a := waitLine(t, r, "ping now")
	if a["say"] != "first second" || a["category"] != "channel" || a["sound"] != "beep" {
		t.Fatalf("annotation %v", a)
	}
	if _, has := a["mute"]; has {
		t.Fatalf("unmute did not clear the mute: %v", a)
	}
}

func TestA11yOffAndOn(t *testing.T) {
	e, r := a11yGame(t)
	sendLine(e, `/def -t'zap*' = /a11y say zapped`)
	sendLine(e, `/a11y off`)
	sendLine(e, "say zap one")
	if a := waitLine(t, r, "zap one"); a != nil {
		t.Fatalf("off still annotated: %v", a)
	}
	sendLine(e, `/a11y on`)
	sendLine(e, "say zap two")
	if a := waitLine(t, r, "zap two"); a["say"] != "zapped" {
		t.Fatalf("on: %v", a)
	}
}

func TestA11ySayOutsideALineIsAnEvent(t *testing.T) {
	e, r := a11yGame(t)
	sendLine(e, `/a11y say -i Connection check`)
	eventually(t, r, "event", func() bool { return len(r.named("a11y")) == 1 })
	d := r.named("a11y")[0].(map[string]any)
	a := d["a11y"].(map[string]any)
	if a["say"] != "Connection check" || a["important"] != true || d["session"] != "a11y" {
		t.Fatalf("event %v", d)
	}
}

func TestA11yGaggedLineStillSpeaks(t *testing.T) {
	e, r := a11yGame(t)
	sendLine(e, `/def -ag -t'secret*' = /a11y say Secret seen`)
	sendLine(e, "say secret stuff")
	eventually(t, r, "event", func() bool { return len(r.named("a11y")) == 1 })
	if _, ok := a11yOf(r, "secret stuff"); ok {
		t.Fatal("the gagged line was shown")
	}
}

func TestA11yUsageErrors(t *testing.T) {
	e, r := a11yGame(t)
	for _, c := range []string{"/a11y", "/a11y say", "/a11y say -z hi", "/a11y category", "/a11y bogus"} {
		before := strings.Count(r.dump(), "% usage: /a11y")
		sendLine(e, c)
		eventually(t, r, c, func() bool { return strings.Count(r.dump(), "% usage: /a11y") > before })
	}
}

func TestA11yListShowsRules(t *testing.T) {
	e, r := a11yGame(t)
	sendLine(e, `/def -t'x*' a11y_7 = /a11y say x`)
	sendLine(e, `/a11y list`)
	eventually(t, r, "list", func() bool { return strings.Count(r.dump(), "a11y_7") >= 1 })
}

func TestA11yFromAHookMacro(t *testing.T) {
	e, r := a11yGame(t)
	sendLine(e, `/def -hDISCONNECT a11y_disc = /echo hooked %; /a11y say -i Connection lost`)
	sendLine(e, "bye")
	eventually(t, r, "hook event", func() bool {
		for _, d := range r.named("a11y") {
			if d.(map[string]any)["a11y"].(map[string]any)["say"] == "Connection lost" {
				return true
			}
		}
		return false
	})
}

func TestA11yListJSONRules(t *testing.T) {
	e, r := a11yGame(t)
	sendLine(e, `/def -F -mregexp -t'^(.*) pages: (.*)$' a11y_1 = /a11y say -i Page from %{P1}`)
	sendLine(e, `/def -E0 -F -t'x*' -w a11y_2 = /a11y mute`)
	sendLine(e, `/def -hCONNECT a11y_3_CONNECT = /a11y say Connected`)
	sendLine(e, `/def -t'y*' unrelated = /echo no`)
	sendLine(e, `/a11y list -j`)
	eventually(t, r, "rules", func() bool { return len(r.named("a11y-rules")) == 1 })
	rules := r.named("a11y-rules")[0].(map[string]any)["rules"].([]any)
	if len(rules) != 3 {
		t.Fatalf("rules %v", rules)
	}
	r1 := rules[0].(map[string]any)
	if r1["name"] != "a11y_1" || r1["style"] != "regexp" || r1["pattern"] != "^(.*) pages: (.*)$" || r1["enabled"] != true || r1["body"] != "/a11y say -i Page from %{P1}" {
		t.Fatalf("rule 1 %v", r1)
	}
	if rules[1].(map[string]any)["enabled"] != false || rules[2].(map[string]any)["hook"] != true {
		t.Fatalf("rules %v", rules)
	}
}

func TestA11yDisabledRuleDoesNotFire(t *testing.T) {
	e, r := a11yGame(t)
	sendLine(e, `/def -E0 -F -t'quiet*' a11y_4 = /a11y say nope`)
	sendLine(e, "say quiet please")
	if a := waitLine(t, r, "quiet please"); a != nil {
		t.Fatalf("a disabled rule fired: %v", a)
	}
}

func TestA11yWholeLineAndCaptures(t *testing.T) {
	e, r := a11yGame(t)
	sendLine(e, `/def -F -mregexp -t'(?i)^(.+?) says, "(.*)"$' a11y_5 = /a11y category room %; /a11y say %{P1} says: %{P2} (%*) 100%%`)
	sendLine(e, `say Dana says, "Hello"`)
	a := waitLine(t, r, `Dana says, "Hello"`)
	if a["say"] != `Dana says: Hello (Dana says, "Hello") 100%` || a["category"] != "room" {
		t.Fatalf("annotation %v", a)
	}
}

func TestA11ySaveAndLoadKeepTheRules(t *testing.T) {
	e, r := a11yGame(t)
	sendLine(e, `/def -F -mregexp -t'^(.*) pages: (.*)$' -wa11y a11y_1 = /a11y say -i Page from %{P1}`)
	sendLine(e, `/def -E0 -F -mregexp -t"it's" a11y_2 = /a11y mute`)
	sendLine(e, `/def -F -hDISCONNECT a11y_3_DISCONNECT = /a11y say Lost`)
	sendLine(e, `/a11y save`)
	eventually(t, r, "saved", func() bool { return r.has("3 rules kept in") })
	b, err := os.ReadFile(e.a11yFile())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`/def -F -mregexp -t'^(.*) pages: (.*)$' -wa11y a11y_1 = /a11y say -i Page from %{P1}`,
		`/def -E0 -F -mregexp -t"it's" a11y_2 = /a11y mute`,
		`/def -F -hDISCONNECT a11y_3_DISCONNECT = /a11y say Lost`,
	}
	for _, w := range want {
		if !strings.Contains(string(b), w+"\n") {
			t.Fatalf("missing %q in\n%s", w, b)
		}
	}
	sendLine(e, `/undef a11y_1`)
	sendLine(e, `/undef a11y_2`)
	sendLine(e, `/undef a11y_3_DISCONNECT`)
	sendLine(e, `/a11y load`)
	sendLine(e, `/a11y list -j`)
	eventually(t, r, "rules back", func() bool {
		ev := r.named("a11y-rules")
		return len(ev) > 0 && len(ev[len(ev)-1].(map[string]any)["rules"].([]any)) == 3
	})
}
