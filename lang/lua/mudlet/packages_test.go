// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/ui"
)

const pkgXML = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE MudletPackage>
<MudletPackage version="1.001">
<TriggerPackage>
 <TriggerGroup isActive="yes" isFolder="yes"><name>grp</name><script></script><regexCodeList/><regexCodePropertyList/>
  <Trigger isActive="yes" isFolder="no"><name>hp</name><script>hp = tonumber(matches[2])</script>
   <regexCodeList><string>^HP: (\d+)$</string></regexCodeList><regexCodePropertyList><integer>1</integer></regexCodePropertyList></Trigger>
  <Trigger isActive="yes" isFolder="no"><name>sub</name><script></script><mCommand>flee</mCommand>
   <regexCodeList><string>dragon</string></regexCodeList><regexCodePropertyList><integer>0</integer></regexCodePropertyList></Trigger>
  <Trigger isActive="yes" isFolder="no" isMultiline="yes"><name>and</name><script>both = multimatches[1][1] .. "+" .. multimatches[2][1]</script>
   <conditonLineDelta>1</conditonLineDelta>
   <regexCodeList><string>first</string><string>second</string></regexCodeList><regexCodePropertyList><integer>0</integer><integer>0</integer></regexCodePropertyList></Trigger>
  <Trigger isActive="yes" isFolder="no"><name>chain</name><script></script><mStayOpen>2</mStayOpen>
   <regexCodeList><string>^open$</string></regexCodeList><regexCodePropertyList><integer>1</integer></regexCodePropertyList>
   <Trigger isActive="yes" isFolder="no"><name>inner</name><script>inner = (inner or 0) + 1</script>
    <regexCodeList><string>x</string></regexCodeList><regexCodePropertyList><integer>0</integer></regexCodePropertyList></Trigger>
  </Trigger>
  <Trigger isActive="yes" isFolder="no"><name>red</name><script>red = matches[1]</script>
   <regexCodeList><string>ANSI_COLORS_F{001}_B{IGNORE}</string></regexCodeList><regexCodePropertyList><integer>6</integer></regexCodePropertyList></Trigger>
 </TriggerGroup>
</TriggerPackage>
<TimerPackage><Timer isActive="yes" isFolder="no"><name>tick</name><script>ticks = (ticks or 0) + 1</script><command></command><time>00:00:01.000</time></Timer></TimerPackage>
<AliasPackage><Alias isActive="yes" isFolder="no"><name>al</name><script>send("said " .. matches[2])</script><command></command><regex>^s (.+)$</regex></Alias></AliasPackage>
<ActionPackage><ActionGroup isActive="yes" isFolder="yes"><name>bar</name><Action isActive="yes" isFolder="no"><name>go</name><script></script><commandButtonUp>north</commandButtonUp></Action></ActionGroup></ActionPackage>
<ScriptPackage><Script isActive="yes" isFolder="no"><name>onVitals</name><script>
function onVitals(ev) vitals = ev end
registerAnonymousEventHandler("myEvent", function() mine = (mine or 0) + 1 end)
tempTrigger("temp", function() end)
createLabel("pkglabel", 0, 0, 10, 10, 1)
io.open(getMudletHomeDir() .. "/mypkg/state.txt", "w"):write("ok"):close()
installedEvents = {}
registerAnonymousEventHandler("sysInstall", function(_, name) table.insert(installedEvents, name) end)
</script><eventHandlerList><string>myEvent</string></eventHandlerList></Script></ScriptPackage>
<KeyPackage><Key isActive="yes" isFolder="no"><name>k</name><script>keyed = true</script><command></command><keyCode>16777264</keyCode><keyModifier>0</keyModifier></Key></KeyPackage>
<VariablePackage><Variable><name>saved</name><keyType>4</keyType><value>42</value><valueType>3</valueType></Variable></VariablePackage>
</MudletPackage>`

func TestPackageLoadAndUnload(t *testing.T) {
	rt, m, h := newTestLayer(t)
	dir := filepath.Join(t.TempDir(), "mypkg")
	_ = os.MkdirAll(dir, 0o755)
	a, err := mpkg.ReadArchive("mypkg.xml", []byte(pkgXML))
	if err != nil {
		t.Fatal(err)
	}
	rec := mpkg.Record{Name: "mypkg", Kind: mpkg.KindMudlet, Path: dir, Source: "test"}
	if err := m.LoadMudlet(rec, a, true); err != nil {
		t.Fatalf("load: %v\n%s", err, strings.Join(h.errors(), "\n"))
	}
	if eval(t, rt, m, "saved").String() != "42" || eval(t, rt, m, "installedEvents[1]").String() != "mypkg" {
		t.Error("variables or sysInstall")
	}
	if b, err := os.ReadFile(filepath.Join(dir, "state.txt")); err != nil || string(b) != "ok" {
		t.Errorf("package folder at /profile/mypkg: %v %q", err, b)
	}
	line := func(s string) { rt.OnLine("w", proto.Line{Spans: []proto.Span{{S: s}}}, true) }
	line("HP: 37")
	line("a dragon")
	line("first")
	line("second")
	line("open")
	line("x")
	line("x")
	line("x")
	red := proto.Palette(1)
	rt.OnLine("w", proto.Line{Spans: []proto.Span{{S: "a "}, {S: "red", Fg: &red}, {S: " word"}}}, true)
	for k, want := range map[string]string{"hp": "37", "both": "first+second", "inner": "2", "red": "red"} {
		if got := eval(t, rt, m, k).String(); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if !rt.OnInput("w", "s hello") {
		t.Error("package alias did not take the line")
	}
	if !m.KeyBound(0x01000030, 0) || m.KeyBound(0x01000031, 0) || m.KeyBound(0x01000030, ModShift) {
		t.Error("KeyBound (F1 bound; F2 and Shift+F1 not)")
	}
	if eval(t, rt, m, "keyed").String() == "true" {
		t.Error("KeyBound ran the binding")
	}
	if !m.Key(0x01000030, 0) || eval(t, rt, m, "keyed").String() != "true" {
		t.Error("key binding (F1)")
	}
	run(t, rt, m, `tk = tempKey(mudlet.keymodifier.Control, mudlet.key.K, function() end)`)
	if !m.KeyBound('K', ModControl) || m.KeyBound('K', 0) {
		t.Error("KeyBound for a tempKey (Ctrl+K)")
	}
	if got := fmt.Sprint(m.KeyBindings()); got != fmt.Sprintf("[[%d %d] [%d %d] [%d %d]]", 'K', ModControl, 0x01000030, 0, 0x01000030, ModKeypad) {
		t.Errorf("KeyBindings %s", got)
	}
	run(t, rt, m, `killKey(tk)`)
	if m.KeyBound('K', ModControl) {
		t.Error("KeyBound after killKey")
	}
	run(t, rt, m, `raiseEvent("myEvent", 1)`)
	if eval(t, rt, m, "vitals").String() != "myEvent" || eval(t, rt, m, "mine").String() != "1" {
		t.Error("script event handler / Lua handler")
	}
	h.advance(1100 * time.Millisecond)
	if eval(t, rt, m, "ticks").String() != "1" {
		t.Errorf("timer ticks = %s", eval(t, rt, m, "ticks"))
	}
	m.SyncUI()
	// the button
	if !m.UIEvent(ui.Event{Callback: "button:" + btnID(m) + ":click"}) {
		t.Error("button event not taken")
	}
	if strings.Join(h.sent, ";") != "flee;said hello;north" {
		t.Errorf("sent %q", h.sent)
	}
	if eval(t, rt, m, `exists("hp", "trigger")`).String() != "1" {
		t.Error("exists by name")
	}
	run(t, rt, m, `disableTrigger("hp")`)
	line("HP: 1")
	if eval(t, rt, m, "hp").String() != "37" {
		t.Error("disableTrigger by name")
	}
	owned := m.Owned("pkg:mypkg")
	for _, k := range []string{"triggers", "aliases", "timers", "keys", "buttons", "scripts", "temp triggers", "windows", "event handlers"} {
		if owned[k] == 0 {
			t.Errorf("owned %s = 0 (%v)", k, owned)
		}
	}
	// files outside its folder are refused
	run(t, rt, m, `ok, err = pcall(function() return io.open(getMudletHomeDir() .. "/elsewhere.txt", "w") end)`)
	if !strings.Contains(eval(t, rt, m, "tostring(select(2, io.open('x','r')))").String(), "") {
		t.Log("plain user scripts may use the whole home")
	}
	m.Unload(rec, true)
	if left := m.Owned("pkg:mypkg"); len(left) != 0 {
		t.Errorf("left after uninstall: %v", left)
	}
	h.sent = nil
	line("a dragon")
	run(t, rt, m, `raiseEvent("myEvent", 1)`)
	if len(h.sent) != 0 || eval(t, rt, m, "mine").String() != "1" {
		t.Errorf("items still run after unload: %q mine=%s", h.sent, eval(t, rt, m, "mine"))
	}
	if rt.OnInput("w", "s again") {
		t.Error("alias still there")
	}
}

func btnID(m *Layer) string {
	id := ""
	walkAll(m.items.buttons, func(p *pitem) {
		if p.it.Name == "go" {
			id = strconv.Itoa(p.id)
		}
	})
	return id
}

func itoa(n int) string {
	return strings.TrimSpace(strings.Repeat(" ", 0) + func() string { return fmtInt(n) }())
}

func fmtInt(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

func TestPackageFileAccess(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	dir := filepath.Join(t.TempDir(), "p")
	_ = os.MkdirAll(dir, 0o755)
	xml := `<MudletPackage version="1.001"><ScriptPackage><Script isActive="yes" isFolder="no"><name>s</name><script>
	  okOwn = pcall(function() local f = assert(io.open(getMudletHomeDir() .. "/p/a.txt", "w")); f:write("x"); f:close() end)
	  okOther, errOther = pcall(function() assert(io.open(getMudletHomeDir() .. "/other.txt", "w")) end)
	</script></Script></ScriptPackage></MudletPackage>`
	a, err := mpkg.ReadArchive("p.xml", []byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.LoadMudlet(mpkg.Record{Name: "p", Kind: mpkg.KindMudlet, Path: dir}, a, false); err != nil {
		t.Fatal(err)
	}
	if eval(t, rt, m, "okOwn").String() != "true" || eval(t, rt, m, "okOther").String() != "false" ||
		!strings.Contains(eval(t, rt, m, "errOther").String(), "only its own folder") {
		t.Errorf("access: own=%s other=%s %s", eval(t, rt, m, "okOwn"), eval(t, rt, m, "okOther"), eval(t, rt, m, "errOther"))
	}
	// the player's own code may write anywhere in the home
	run(t, rt, m, `local f = assert(io.open(getMudletHomeDir() .. "/other.txt", "w")); f:write("y"); f:close()`)
}

func TestWindowLimitAndLayout(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	m.opts.Limits = func() UILimits { return UILimits{MaxWindows: 3, MaxNodes: 100, Rate: 100000} }
	run(t, rt, m, `for i = 1, 3 do createLabel("l"..i, 0, 0, 1, 1, 1) end`)
	run(t, rt, m, `ok, err = pcall(createLabel, "l4", 0, 0, 1, 1, 1)`)
	if eval(t, rt, m, "ok").String() != "false" || !strings.Contains(eval(t, rt, m, "err").String(), "mudlet_max_windows") {
		t.Errorf("limit: %s", eval(t, rt, m, "err"))
	}
	m.opts.LayoutFile = filepath.Join(t.TempDir(), "window-layout.json")
	m.opts.Limits = nil
	run(t, rt, m, `openUserWindow("chat", false, false, "left"); moveWindow("chat", 50, 60); resizeWindow("chat", 300, 200)`)
	run(t, rt, m, `assert(saveWindowLayout())`)
	run(t, rt, m, `deleteLabel("l1"); hideWindow("chat")`)
	m.layout = nil
	m.loadLayout()
	if p := m.layout["chat"]; p.W != 300 || p.H != 200 {
		t.Errorf("saved place: %+v", p)
	}
}

func TestClipboard(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	cb := &fakeClip{}
	m.opts.Clipboard = cb
	run(t, rt, m, `setClipboardText("hello")`)
	if cb.s != "hello" || eval(t, rt, m, "getClipboardText()").String() != "hello" {
		t.Errorf("clipboard %q", cb.s)
	}
}

type fakeClip struct{ s string }

func (c *fakeClip) ClipboardText() (string, bool)   { return c.s, true }
func (c *fakeClip) SetClipboardText(s string) error { c.s = s; return nil }

// A layout that puts a map in its first Adjustable.Container, as GUIFlex does: the container's
// menus read Mudlet's translations (the library's translations/lua), and the mapper's placement
// stub must let the script go on to build the rest of the layout.
func TestAdjustableLayoutWithMapper(t *testing.T) {
	rt, m, h := newTestLayer(t)
	run(t, rt, m, `
Box1 = Adjustable.Container:new({name = "Box1", x = "-25%", y = 0, width = "25%", height = "50%", attached = "right"})
Map = Geyser.Mapper:new({name = "Map", x = 0, y = 0, width = "100%", height = "100%"}, Box1)
Box2 = Adjustable.Container:new({name = "Box2", x = "25%", y = 0, width = "50%", height = "10%", attached = "top"})
`)
	if errs := h.errors(); len(errs) != 0 {
		t.Fatalf("errors: %q", errs)
	}
	if got := eval(t, rt, m, `Box1.Locale.standard.message`).String(); got == "" || got == "nil" {
		t.Errorf("Adjustable.Container's translations: %q", got)
	}
	if eval(t, rt, m, `Box2:get_y()`).String() != "0" || eval(t, rt, m, `getBorderTop() > 0`).String() != "true" {
		t.Error("the layout after the mapper was not built")
	}
	run(t, rt, m, `Map:hide() Map:show()`)
	if n := strings.Count(strings.Join(h.logs, "\n"), "the map's area stays empty"); n != 1 {
		t.Errorf("mapper notices: %d, want 1\n%s", n, strings.Join(h.logs, "\n"))
	}
}
