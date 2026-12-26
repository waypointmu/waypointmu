// SPDX-License-Identifier: GPL-3.0-or-later

package gplustest

// Linked packages on the real path: a game offers signed releases, gmcpkg says what is linked,
// the package manager runs them and the presentation shares between them.

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

const baseMain = `local gn
function start(api)
  gn = api
  api.storage:set("mine", "base-only")
  api:publish("Helm", { speed = 4 })
end
function leak() return (pcall(function() gn:publish("Leak", { t = "my hunter22!" }) end)) end
function headingText(data) return "course " .. tostring((data.Helm or {}).speed) end
function salute() gn:send("hud.go", {}); return "saluted" end
function secret() return "hunter22" end
`

const lookMain = `local api0
function start(api)
  api0 = api
  local ok, basic = pcall(require, "@dev/trek/basic")
  api:log("info", "linked " .. tostring(ok))
  if ok then
    api:log("info", basic.salute())
    api:log("info", "secret " .. tostring((pcall(basic.secret))))
  end
  api:log("info", "module " .. tostring((pcall(require, "@dev/trek/basic/main"))))
  api:log("info", "theirs " .. tostring(api.storage:get("mine")))
  api:log("info", "helm " .. tostring((api:data("Helm") or {}).speed))
end
function warcry() return "Qapla!" end
`

func sources(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for n, s := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func packSource(t *testing.T, key gmcpkg.Key, files map[string]string) (id string, archive []byte, sha string) {
	t.Helper()
	dir := t.TempDir()
	for n, s := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b, err := gmcpkg.Pack(dir, key, nil, time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	p, err := gmcpkg.Open(b)
	if err != nil {
		t.Fatal(err)
	}
	return p.Manifest.ID, b, p.SHA
}

func trek(t *testing.T, baseKey, lookKey gmcpkg.Key) [][3]any {
	t.Helper()
	target := `"targets":[{"platform":"gnext","versions":"1","features":["gnext-api-1","GNext.Layout","linked"],"sandbox":"enforced"}],
	  "entries":[{"lang":"lua","file":"main.lua","priority":1}],"profiles":{"gmcp-plus":{"file":"gmcp.xml"}}`
	var out [][3]any
	add := func(key gmcpkg.Key, files map[string]string) {
		id, b, sha := packSource(t, key, files)
		out = append(out, [3]any{id, b, sha})
	}
	add(baseKey, map[string]string{
		"mudpackage.json": `{"format":1,"id":"dev/trek/basic","kind":"world","version":"1.0.0","title":"Basic","scope":"world",
		  "permissions":[{"name":"send","reason":"salute"}],
		  "settings":[{"key":"token","type":"string","secret":true}],` + target + `}`,
		"main.lua": baseMain,
		"gmcp.xml": `<gmcp format="1"><routes><route kind="console" view="helm"/></routes>
		  <views><view name="helm"><layout file="helm.layout.xml" requires=""/></view></views></gmcp>`,
		"helm.layout.xml": `<layout format="1" id="helm" version="1"><screen id="helm"><label id="title" text="base helm"/><textport/></screen></layout>`,
	})
	add(lookKey, map[string]string{
		"mudpackage.json": `{"format":1,"id":"dev/trek/klingon","kind":"world","version":"1.0.0","title":"Klingon","scope":"world",
		  "requires":[{"id":"dev/trek/basic","version":"^1.0"}],` + target + `}`,
		"main.lua": lookMain,
		"gmcp.xml": `<gmcp format="1"><look id="klingon" title="Klingon"/><routes><route kind="console" view="helm"/></routes>
		  <views><view name="helm"><layout file="helm.layout.xml" requires="linked"/></view></views></gmcp>`,
		"helm.layout.xml": `<layout format="1" id="khelm" version="1"><screen id="helm"><label id="title" text="KLINGON helm"/>
		  <label id="course" text="{fn:headingText}"/><label id="cry" text="{fn:warcry}"/><label id="speed" text="{@Helm:speed}"/>
		  <textport/></screen></layout>`,
	})
	return out
}

func deliverAll(t *testing.T, r *rig, list [][3]any) {
	t.Helper()
	var offers []any
	for _, p := range list {
		b := p[1].([]byte)
		offers = append(offers, map[string]any{"id": p[0], "version": "1.0.0", "manifest_sha256": p[2], "size": len(b),
			"sha256": gmcpkg.Hash(b)})
	}
	r.welcome(t, offers)
	for _, p := range list {
		r.feed(t, "GNext.Package.Chunk", map[string]any{"id": p[0], "version": "1.0.0", "n": 1, "of": 1,
			"data": base64.StdEncoding.EncodeToString(p[1].([]byte))})
	}
}

func logged(r *rig, sub string) int {
	n := 0
	for _, l := range r.lua.logs {
		if strings.Contains(l, sub) {
			n++
		}
	}
	return n
}

func aboard(t *testing.T, r *rig, theme string) {
	t.Helper()
	r.feed(t, "Player.Place", map[string]any{"places": []any{
		map[string]any{"kind": "console", "id": "helm", "theme": theme}}})
}

func labels(t *testing.T, r *rig) map[string]any {
	t.Helper()
	w, ok := r.client.World("s1")
	if !ok {
		t.Fatal("no world")
	}
	out := map[string]any{}
	for _, s := range w.Model().Screens {
		for _, n := range s.Nodes {
			out[n.ID] = n.Props["text"]
		}
	}
	return out
}

func TestLinkedSignedReleases(t *testing.T) {
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, true, perm.PushAsk)
	deliverAll(t, r, trek(t, key, key))
	var asked []string
	for _, c := range r.asker.asked {
		asked = append(asked, c.Lines...)
	}
	w, _ := r.client.World("s1")
	if !slices.Equal(w.Packages(), []string{"dev/trek/basic", "dev/trek/klingon"}) {
		t.Fatal(w.Packages(), r.shown, r.lua.logs, r.game.got("GNext.Package.State"))
	}
	if !strings.Contains(strings.Join(asked, "\n"), "dev/trek/klingon uses the code of dev/trek/basic, which runs with the rights of dev/trek/basic") {
		t.Error("the question does not say whose code and rights:", asked)
	}
	aboard(t, r, "")
	if got := labels(t, r); got["main/title"] != "base helm" || logged(r, "linked ") != 0 {
		t.Fatal("before the theme:", got, r.lua.logs)
	}
	g, err := r.pm.Std()
	if err != nil {
		t.Fatal(err)
	}
	if err := g.SetSetting("w", "dev/trek/basic", "token", "hunter22"); err != nil {
		t.Fatal(err)
	}
	if v, err := r.pm.CallLinked("w", "dev/trek/klingon", "dev/trek/basic", "leak", nil); err != nil || v != false {
		t.Error("a secret was published", v, err)
	}

	aboard(t, r, "klingon")
	got := labels(t, r)
	if got["main/title"] != "KLINGON helm" || got["main/course"] != "course 4" || got["main/cry"] != "Qapla!" || got["main/speed"] != "4" {
		t.Fatal(got, r.lua.logs, r.shown)
	}
	for _, want := range []string{"linked true", "saluted", "secret false", "module true", "theirs nil", "helm 4"} {
		if logged(r, want) == 0 {
			t.Error("no", want, r.lua.logs)
		}
	}
	if len(r.game.got("GNext.Cmd")) != 1 {
		t.Error("the base's send:", r.game.got("GNext.Cmd"))
	}
	if ids := r.pm.Running("w"); !slices.Equal(ids, []string{"dev/trek/basic", "dev/trek/klingon"}) {
		t.Fatal("running", ids)
	}
	aboard(t, r, "")
	if ids := r.pm.Running("w"); !slices.Equal(ids, []string{"dev/trek/basic"}) {
		t.Fatal("still running", ids)
	}
	aboard(t, r, "klingon")
	if logged(r, "linked true") != 2 {
		t.Error("no fresh start", r.lua.logs)
	}

	// only the dependent reaches the dependency, never the other way, and never start
	if _, err := r.pm.CallLinked("w", "dev/trek/basic", "dev/trek/klingon", "warcry", nil); err == nil {
		t.Error("the base called its dependent")
	}
	if _, err := r.pm.CallLinked("w", "other/pack", "dev/trek/basic", "salute", nil); err == nil {
		t.Error("a stranger called the base")
	}
	for _, name := range []string{"start", "require", "loadstring", "print", "nothing"} {
		if v, err := r.pm.CallLinked("w", "dev/trek/klingon", "dev/trek/basic", name, nil); err == nil {
			t.Error("callable:", name, v)
		}
	}

	// the connection ends: the look's code stops, the base's goes on
	r.client.Detach("s1")
	if ids := r.pm.Running("w"); !slices.Equal(ids, []string{"dev/trek/basic"}) {
		t.Fatal("after the connection", ids)
	}
}

func TestAnotherPublisherIsNotLinked(t *testing.T) {
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	other, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, true, perm.PushAsk)
	deliverAll(t, r, trek(t, key, other))
	aboard(t, r, "klingon")
	w, _ := r.client.World("s1")
	if !slices.Contains(w.Packages(), "dev/trek/klingon") {
		t.Fatal(w.Packages(), r.shown, r.lua.logs)
	}
	// an ordinary world package: it runs, takes no region the base routes, and gets nothing
	got := labels(t, r)
	if got["main/title"] != "base helm" {
		t.Error("an unlinked look took the screen:", got)
	}
	for _, want := range []string{"linked false", "module false", "theirs nil", "helm nil"} {
		if logged(r, want) != 1 {
			t.Error("no", want, r.lua.logs)
		}
	}
	if !strings.Contains(strings.Join(r.shown, "\n"), "they are not from the same publisher") {
		t.Error("the player was not told", r.shown)
	}
	if len(r.game.got("GNext.Cmd")) != 0 {
		t.Error("it made the base send", r.game.got("GNext.Cmd"))
	}
	if _, err := r.pm.CallLinked("w", "dev/trek/klingon", "dev/trek/basic", "salute", nil); err == nil {
		t.Error("called without a link")
	}
}

func TestSwitchingTheBaseOffEndsTheLink(t *testing.T) {
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, true, perm.PushAsk)
	deliverAll(t, r, trek(t, key, key))
	var ids []string
	for _, l := range r.pm.Presented("w") {
		ids = append(ids, l.Manifest.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"dev/trek/basic", "dev/trek/klingon"}) {
		t.Fatal(ids)
	}
	if deps := r.pm.LinkedDeps("w", "dev/trek/klingon"); !slices.Equal(deps, []string{"dev/trek/basic"}) {
		t.Fatal(deps)
	}
	if err := r.pm.SwitchOffered("w", "dev/trek/basic", false); err != nil {
		t.Fatal(err)
	}
	if deps := r.pm.LinkedDeps("w", "dev/trek/klingon"); len(deps) != 0 {
		t.Fatal("still linked", deps)
	}
	if _, err := r.pm.CallLinked("w", "dev/trek/klingon", "dev/trek/basic", "salute", nil); err == nil {
		t.Fatal("called a switched-off base")
	}
}

// Unsigned local files link in developer mode, and only while it is on.
func TestDeveloperModeLinksLocalFiles(t *testing.T) {
	r := newRig(t, true, perm.PushAsk)
	g, err := r.pm.Std()
	if err != nil {
		t.Fatal(err)
	}
	if err := g.SetDeveloper(true); err != nil {
		t.Fatal(err)
	}
	r.welcome(t, nil)
	file := func(id, extra string) string {
		dir := sources(t, map[string]string{
			"mudpackage.json": `{"format":1,"id":"` + id + `","kind":"world","version":"1.0.0","title":"T","scope":"world",` + extra + `
			  "targets":[{"platform":"gnext","versions":"1","features":["gnext-api-1","linked"],"sandbox":"enforced"}],
			  "entries":[{"lang":"lua","file":"main.lua","priority":1}],"profiles":{"gmcp-plus":{"file":"gmcp.xml"}}}`,
			"main.lua": `function start(api) end function hello() return "hi" end`,
			"gmcp.xml": `<gmcp format="1"/>`,
		})
		b, err := gmcpkg.Build(dir, gmcpkg.BuildOptions{})
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(t.TempDir(), "p.mudcpk")
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	var failed []string
	done := func(msg string, err error) {
		if err != nil {
			failed = append(failed, msg+" "+err.Error())
		}
	}
	r.pm.Install(mpkg.Request{World: "w", Arg: file("dev/me/base", "")}, done)
	r.pm.Install(mpkg.Request{World: "w", Arg: file("dev/me/addon", `"requires":[{"id":"dev/me/base","version":"^1.0"}],`)}, done)
	if v, err := r.pm.CallLinked("w", "dev/me/addon", "dev/me/base", "hello", nil); err != nil || v != "hi" {
		t.Fatal(v, err, failed, r.pm.Running("w"), r.lua.logs)
	}
	r.pm.SetDeveloper("w", false, nil, done)
	if deps := r.pm.LinkedDeps("w", "dev/me/addon"); len(deps) != 0 {
		t.Fatal("still linked with developer mode off", deps)
	}
	if _, err := r.pm.CallLinked("w", "dev/me/addon", "dev/me/base", "hello", nil); err == nil {
		t.Fatal("called with developer mode off")
	}
}
