// SPDX-License-Identifier: GPL-3.0-or-later

package widgetset

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

// The descriptors of the four first-party packages, as their manifests carry them in
// attributes["waypointmu-client"].widget (waypointmu-libs). They are the defaults the client once
// listed itself: the rules are exactly those.
const (
	chatPattern = `^(?:[^ ].{0,40} pages?: |Long distance to [^:]{1,40}: |[^ ].{0,40} tells you[:,] |You (?:paged|tell) [^ ]+|<[A-Za-z][^>]{0,30}> [^ ])`
	descMap     = `{"id":"map","name":"Map","icon":"◈","region":"right","when":{"op":"any","items":[{"kind":"game","values":["diku","lp","moo","evennia","cold","coffeemud","ironrealms"]},{"kind":"oob","values":["Room.Info","Room.Map"]}]},"never":{"kind":"game","values":["mush"]}}`
	descVitals  = `{"id":"vitals","name":"Vitals","icon":"♥","region":"top","when":{"op":"any","items":[{"kind":"game","values":["diku","lp","moo","evennia","cold","coffeemud","ironrealms"]},{"kind":"oob","values":["Char.Vitals","HEALTH"]}]},"never":{"kind":"game","values":["mush"]}}`
	descRoom    = `{"id":"room","name":"Room & Inventory","icon":"⌂","region":"right","when":{"op":"any","items":[{"kind":"oob","values":["Room.Info"]},{"kind":"oob","values":["Room.Players"]},{"kind":"oob","values":["Char.Items"]}]}}`
)

var descChat = `{"id":"chat","name":"Chat","icon":"✉","region":"bottom","when":{"op":"any","items":[{"kind":"oob","values":["Comm.Channel"]},{"kind":"text","regex":true,"values":[` + jsonString(chatPattern) + `]}]}}`

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

// firstParty is every widget package of the standard set: id, package, descriptor.
var firstParty = []struct{ id, pkg, desc string }{
	{"map", "c/waypointmu/waypoint-mapper", descMap},
	{"vitals", "c/waypointmu/waypoint-vitals", descVitals},
	{"chat", "c/waypointmu/waypoint-chat", descChat},
	{"room", "c/waypointmu/waypoint-room", descRoom},
}

// widgetManifest is a stand-in package manifest: a Lua entry and, when desc is not empty, the widget
// descriptor under the client's namespace.
func widgetManifest(id, desc string, n int) (string, map[string]string) {
	attrs := `{"categories":["ui"]}`
	if desc != "" {
		attrs = `{"categories":["ui"],"waypointmu-client":{"widget":` + desc + `}}`
	}
	return fmt.Sprintf(`{"format":1,"id":%q,"kind":"world","version":"1.0.%d","title":"T","scope":"world","attributes":%s,
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
		"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`, id, n, attrs), map[string]string{"main.lua": "v = 1"}
}

// descHost is a Host with real packages (so the Widget Manager's package switches are the
// package manager's), a game per world and the widget descriptors of what is installed.
type descHost struct {
	pkgHost
	info map[string]GameInfo
}

func (h *descHost) Game(w string) GameInfo { return h.info[w] }
func (h *descHost) WidgetDescriptors() map[string]json.RawMessage {
	return h.m.WidgetDescriptors()
}

// widgetEnv installs the stand-in packages (pkg -> descriptor, "" for a package that is no widget)
// in world A and gives a set over them. install adds more later.
type widgetEnv struct {
	t    *testing.T
	repo *stdtest.Repo
	m    *mpkg.Manager
	h    *descHost
	Set  *Set
	n    int
}

func newWidgetEnv(t *testing.T, worlds []string, info map[string]GameInfo) *widgetEnv {
	t.Helper()
	t.Setenv("WPMU_REPOSITORY", "")
	t.Setenv("WPMU_REPOSITORY_ROOT", "")
	repo := stdtest.New(t)
	data := t.TempDir()
	cfg, _ := json.Marshal(map[string]any{"location": repo.Dir, "roots": []string{repo.RootFile}})
	if err := os.WriteFile(filepath.Join(data, pkg.RepositoryFile), cfg, 0o644); err != nil {
		t.Fatal(err)
	}
	m := mpkg.NewManager(mpkg.Options{DataDir: data, Asker: yesAsker{}, Output: func(string, string) {},
		Target: func(string) mpkg.Target { return &target{loaded: map[string]bool{}} }})
	h := &descHost{pkgHost: pkgHost{fakeHost: fakeHost{loaded: map[string]bool{}, worlds: worlds}, m: m}, info: info}
	return &widgetEnv{t: t, repo: repo, m: m, h: h, Set: New(data, FrontGUI, h)}
}

func (e *widgetEnv) install(id, desc string) {
	e.t.Helper()
	e.n++
	e.repo.Add(widgetManifest(id, desc, e.n))
	var err error
	e.m.Install(mpkg.Request{World: "A", Arg: id}, func(_ string, er error) { err = er })
	if err != nil {
		e.t.Fatal(err)
	}
}

// installFirstParty installs the four packages.
func (e *widgetEnv) installFirstParty() {
	e.t.Helper()
	for _, p := range firstParty {
		e.install(p.pkg, p.desc)
	}
}

func TestDescriptorsParse(t *testing.T) {
	for _, p := range firstParty {
		d, ok := ParseDescriptor(p.pkg, []byte(p.desc))
		if !ok || d.ID != p.id || d.Author.Name == "" || d.Author.When == nil {
			t.Errorf("%s: %+v %v", p.id, d, ok)
		}
	}
	for name, bad := range map[string]string{
		"region": `{"id":"x","region":"middle"}`, "id": `{"id":"New"}`, "reserved": `{"id":"all"}`,
		"tree": `{"id":"x","when":{"kind":"nope","values":["a"]}}`, "json": `[1]`,
	} {
		if _, ok := ParseDescriptor("ns/x", []byte(bad)); ok {
			t.Errorf("%s is not a descriptor", name)
		}
	}
	// no id: the package's short name
	if d, ok := ParseDescriptor("ns/my-widget", []byte(`{"name":"Mine"}`)); !ok || d.ID != "my-widget" {
		t.Errorf("%+v %v", d, ok)
	}
}

// The first-party manifests in waypointmu-libs carry exactly the descriptors of these tests (and so
// the defaults the client once listed itself). Skipped where the libs repository is not beside this one
// (set WPMU_LIBS to its folder).
func TestLibsManifestsCarryTheDescriptors(t *testing.T) {
	root := os.Getenv("WPMU_LIBS")
	if root == "" {
		for _, c := range []string{"../../waypointmu-libs", "../../../squat/waypointmu-libs", "/Users/rock/mush/squat/waypointmu-libs"} {
			if st, err := os.Stat(c); err == nil && st.IsDir() {
				root = c
				break
			}
		}
	}
	if root == "" {
		t.Skip("waypointmu-libs is not here")
	}
	for _, p := range firstParty {
		b, err := os.ReadFile(filepath.Join(root, strings.TrimPrefix(p.pkg, "c/waypointmu/"), "mudpackage.json"))
		if err != nil {
			t.Skipf("%v", err)
		}
		var man struct {
			Attributes map[string]any `json:"attributes"`
		}
		if err := json.Unmarshal(b, &man); err != nil {
			t.Fatal(err)
		}
		raw := mpkg.WidgetDeclaration(man.Attributes)
		if raw == nil {
			t.Errorf("%s declares no widget (a checkout that is older than the descriptors?)", p.pkg)
			continue
		}
		var got, want any
		_ = json.Unmarshal(raw, &got)
		_ = json.Unmarshal([]byte(p.desc), &want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: manifest %s, tests %s", p.pkg, raw, p.desc)
		}
	}
}
