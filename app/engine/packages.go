// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// packages.go: packages in the WaypointMU Client (waypointmu pkg/mpkg, shared with wpmu: the same
// data folder layout, so a package installed in one shows in the other). /package and /mudletrepo
// come from waypointmu's TF host (the engine implements tf.Packager); the window's Package Manager
// and repository browser call the methods below. Every install is shown to the player first, in a
// dialog (the engine's Asker): Mudlet packages carry no signature, and the dialog says so, with
// where the package came from, its size and its sha256. A world with enabled packages gets its
// Lua state when it connects, so they run without a /lua first. Games' Client.GUI offers follow
// mudlet_push (never, ask or automatic; default never): the world's own setting, else %mudlet_push.

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/lang/lua/mudlet"
	"github.com/waypointmu/waypointmu/lang/tf"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// pkgManager returns the package manager, creating it on first use. On the loop.
func (e *Engine) pkgManager() *mpkg.Manager {
	if e.pkgs != nil {
		return e.pkgs
	}
	data := e.data
	e.pkgs = mpkg.NewManager(mpkg.Options{
		DataDir:    data,
		Local:      e.localFiles(data),
		Managed:    e.managedHook(),
		Withheld:   e.withheld(),
		Perms:      func() *perm.Manager { return e.scr().pm },
		MudletHome: e.mudletHome,
		Loop:       e.loop,
		Fetch: func() *fetch.Client {
			return fetch.New(fetch.Config{CacheDir: filepath.Join(data, "cache", "fetch"), UserAgent: WireName + "/" + e.o.Version, MaxSize: mpkg.MaxArchive, HTTP: e.webClient(fetch.DefaultTimeout)})
		},
		Target: func(world string) mpkg.Target {
			if world == "" || isWindowID(world) {
				// an attached world's packages run under its relay key "host:port @relay"
				// (waypointmu 25 5.3; attached.go), never under its tab's id
				return nil
			}
			rt := e.luaRuntime(world)
			if rt == nil {
				return nil
			}
			return mudlet.TargetFor(rt)
		},
		// client-wide Lua packages run in the client's own state
		Global: func() mpkg.Target {
			rt := e.luaRuntime("")
			if rt == nil {
				return nil
			}
			return mudlet.TargetFor(rt)
		},
		JS:     e.jsPackageTarget,
		TF:     engineTF{e},
		Forget: e.forgetPackageGrant,
		// a game's web certificate that does not verify is asked about before its offers are fetched
		Certificates: e.packageCertificates(),
		Std:          mpkg.StdOptions{HTTP: e.packageHTTP(), Platform: "waypointmu-client", Version: e.o.Version, Shipped: pkg.ShippedIDs()},
		Asker:        pkgAsker{e},
		Output:       e.pkgOutput,
		Width:        func() int { return e.caps.Cols },
		// the download of a game's packages, for the progress strip and the status bar
		Transfer: e.packageTransferred,
		Record:   e.o.Diag.Package,
		// the steps of an install, for the window that asked (not coalesced: each one is shown)
		Steps:      func(ev mpkg.StepEvent) { e.emitOnce("", "package-step", ev) },
		PushPolicy: e.mudletPush,
		// what the game signed installs without a question unless the player turned that off
		AutoInstallSigned: e.gameSignedInstall,
		MudletMode:        e.packageMudletMode,
		Stopped:           e.scriptsDisabled,
		GameType:          e.gameTypeOf,
		Worlds: func() []string {
			var out []string
			if e.mud.pkgWorlds != nil {
				out = e.mud.pkgWorlds()
			}
			for _, s := range e.order {
				out = append(out, s.id())
			}
			return out
		},
		LibraryChanged: func() {
			e.emitEvent("", "packages:", "packages", map[string]any{"world": ""})
			e.gplusLibraryChanged()
		},
		Extensions: extHost{e},
		// which Lua library a Mudlet package runs on, and Mudlet's fetched with consent (libs.go)
		Libraries: libsHost{e},
		// lua_force_mudlet: modules that resolve to Mudlet's own in the world (16 P3; langs.go)
		ForceMudlet: e.forceMudlet,
		// one activation key per world, whatever name a window gives an attached one (attached.go)
		WorldKey: e.attWorldKey,
	})
	excl := e.pkgs.Excluded // the port's exclusions (25 phase F; contexts.go)
	e.excludedFn.Store(&excl)
	return e.pkgs
}

// isAttachedID reports whether a world is an attached (relayed) world: a window session of a relay
// (internal/attach: "@<squatter>/<id>"; local world names never start with "@") or its package
// world, the relay-world key "host:port @relay" (mpkg.RelayWorld).
func isAttachedID(world string) bool {
	return isWindowID(world) || mpkg.IsRelayWorld(world)
}

// isWindowID reports whether a world is an attached world's tab ("@<squatter>/<id>"), which is
// never a package world: its packages and scripts run under its relay key (attached.go).
func isWindowID(world string) bool {
	return strings.HasPrefix(world, "@") && strings.Contains(world, "/")
}

// packageMudletMode is mpkg's Options.MudletMode: a Mudlet package arrived in a world whose Lua
// runs native. Unless the world's lua_mode is set to native (Preferences > Scripting, or
// %lua_mode), its Lua state starts again in Mudlet mode, whose layer loads the world's enabled
// packages. It reports whether the world runs Mudlet mode now. On the loop.
func (e *Engine) packageMudletMode(world string) bool {
	if world == "" || isWindowID(world) || e.worldLuaMode(world) != "mudlet" || e.luaDisabled(world) {
		return false
	}
	if e.luaStop(world) {
		e.pkgOutput(world, "% "+world+" runs Mudlet mode for its Mudlet packages: its Lua state was started again in that mode.")
	}
	e.luaRuntime(world)
	return e.isMudlet(world)
}

// SetPackageWorlds sets where the package manager learns the client's worlds (the saved worlds'
// names and the attached worlds' keys), for /package -w and the auto-add rules. f must not call
// into the engine's loop.
func (e *Engine) SetPackageWorlds(f func() []string) {
	_ = e.Do(func() { e.mud.pkgWorlds = f })
}

// SetAttachedNote sets where package notices for attached worlds ("@<relay>/<id>") are shown:
// their windows are the attach service's.
func (e *Engine) SetAttachedNote(f func(world, text string)) {
	_ = e.Do(func() { e.mud.attachedNote = f })
}

// PackageCommand runs /package or /mudletrepo typed in an attached world on this computer: the
// world's packages are this computer's (waypointmu 25 5.3). The answers go to the world's window.
func (e *Engine) PackageCommand(world, text string) { e.packageCommand(world, text, false) }

// PlayerPackageCommand is PackageCommand for a line that is the player's own (PlayerSend).
func (e *Engine) PlayerPackageCommand(world, text string) { e.packageCommand(world, text, true) }

func (e *Engine) packageCommand(world, text string, byPlayer bool) {
	cmd, args, _ := strings.Cut(strings.TrimSpace(text), " ")
	cmd = strings.Replace(cmd, "/@", "/", 1)
	_ = e.Do(func() {
		world = e.activationKey(world) // an attached world under any of its names (attached.go)
		needs := mpkg.NeedsPlayer
		if strings.EqualFold(cmd, "/mudletrepo") {
			needs = mpkg.NeedsPlayerRepo
		}
		if !byPlayer && needs(strings.TrimSpace(args)) {
			e.echo(mpkg.NotTyped)
			return
		}
		c := e.Packages()
		if strings.EqualFold(cmd, "/mudletrepo") {
			if strings.TrimSpace(args) == "" && e.OpenMudletRepo(world) {
				return
			}
			c.MudletRepo(world, strings.TrimSpace(args))
			return
		}
		c.Package(world, strings.TrimSpace(args))
	})
}

// DataDir is the data folder (packages are under its packages/ and mudlet/).
func (e *Engine) DataDir() string { return e.data }

// PackageForget uninstalls a package of a world without running anything (a package installed
// on this computer for an attached world, which never ran here).
func (e *Engine) PackageForget(world, name string) (string, error) {
	world = e.actWorld(world)
	return e.pkgWait(func(done mpkg.Done) { e.pkgManager().Uninstall(world, name, done) })
}

// DataURL is an image's bytes as a data URL (PNG unless the bytes say otherwise).
func DataURL(b []byte) string {
	typ := "image/png"
	switch {
	case len(b) > 3 && b[0] == 0xff && b[1] == 0xd8:
		typ = "image/jpeg"
	case len(b) > 4 && string(b[:4]) == "GIF8":
		typ = "image/gif"
	case strings.Contains(string(b[:min(len(b), 256)]), "<svg"):
		typ = "image/svg+xml"
	}
	return "data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(b)
}

// OpenMudletRepo implements tf.RepoBrowser: bare /mudletrepo opens the window that browses Mudlet's
// package repository (the Tools menu no longer has an entry for it), for the world typed in.
func (e *Engine) OpenMudletRepo(world string) bool {
	e.emitOnce("", "dialog", map[string]any{"name": "mudletrepo"})
	return true
}

// Packages implements tf.Packager: /package and /mudletrepo.
// The command runs now (on the loop): its tab is where its notices of no world go.
func (e *Engine) Packages() *mpkg.Commands {
	if e.org.set {
		e.mud.pkgOrigin = e.org
	}
	return e.pkgManager().Commands()
}

// pkgOutput shows a package notice in the world's window; a notice of no world ("": /package -g,
// /package list) shows in the tab the command was typed in.
func (e *Engine) pkgOutput(world, text string) {
	defer e.emitEvent(world, "packages:"+world, "packages", map[string]any{"world": world})
	e.gplusLibraryChanged()
	if isAttachedID(world) && e.mud.attachedNote != nil {
		// an attached world's window is the attach service's (internal/attach)
		e.mud.attachedNote(world, text)
		return
	}
	if ws := e.sessions[world]; ws != nil && world != "" {
		e.echoTo(ws, "", text)
		return
	}
	if !e.org.set && e.mud.pkgOrigin.set {
		e.typedIn(e.mud.pkgOrigin.tab, func() { e.echo(text) })
		return
	}
	e.echo(text)
}

// mudletPush is a world's setting for packages a game offers: its own, else %mudlet_push, else never.
func (e *Engine) mudletPush(world string) perm.PushPolicy {
	if m, ok := e.mud.worldModes[world]; ok && strings.TrimSpace(m.MudletPush) != "" {
		if p, err := perm.ParsePushPolicy(m.MudletPush); err == nil {
			return p
		}
	}
	// the world's own is the window's settings; the variable is only as loose as the player chose
	if p, err := perm.ParsePushPolicy(e.guardedVar("mudlet_push")); err == nil {
		return p
	}
	return perm.PushNever
}

// gameSignedInstall is "Install this game's signed packages automatically": the world's own choice, else the
// global one, else on. Only the window's settings set it: no script variable does.
func (e *Engine) gameSignedInstall(world string) bool {
	if m, ok := e.mud.worldModes[world]; ok && m.GameSignedInstall != "" {
		return m.GameSignedInstall != "off"
	}
	return e.mud.gameSigned != "off"
}

// packagesConnect starts what a connecting world's packages run in: its Lua state, and its
// JavaScript realms for the JavaScript ones.
func (e *Engine) packagesConnect(world string) {
	e.armChoices() // what runs from here on is not the player's own start-up
	e.packagesStart(world)
}

// packagesStart is the starting alone, which a connection waits for before it dials
// (extstart.go); what runs already is left as it is.
func (e *Engine) packagesStart(world string) {
	if e.scriptsDisabled(world) {
		return
	}
	m := e.pkgManager()
	lua, js := false, false
	for _, r := range m.List(world) {
		if r.Enabled {
			for _, l := range append([]string{r.Lang}, r.AlsoLangs...) {
				js = js || l == "js"
				lua = lua || l != "js"
			}
		}
	}
	if lua {
		e.luaRuntime(world)
	}
	if js {
		if t := e.jsPackageTarget(world); t != nil {
			m.Attach(world, t)
		}
	}
	e.syncUserWidgets(world) // the player's widgets that are on here (userwidgets.go)
	e.startClientWide()
}

// startClientWide runs the client-wide packages, unless the start is safe or without
// extensions. On the loop.
func (e *Engine) startClientWide() {
	if e.boot != nil {
		if mode := e.boot.Mode(); mode.Safe || mode.NoExt {
			return
		}
	}
	e.pkgManager().RefreshTrustOnce()
	e.pkgManager().StartClientWide()
}

// jsPackageTarget is a world's JavaScript runtime as the package manager loads into it (""
// the client-wide one); nil in a build without JavaScript.
func (e *Engine) jsPackageTarget(world string) mpkg.Target {
	rs, err := e.jsRuntimes()
	if err != nil || rs == nil {
		return nil
	}
	return rs.PackageTarget(world)
}

// engineTF runs the TF of packages in the engine's interpreter.
type engineTF struct{ e *Engine }

func (t engineTF) LoadTF(owner, file string) error {
	return tf.PackageRunner(t.e.in).LoadTF(owner, t.e.named(file))
}
func (t engineTF) UnloadTF(owner string) { tf.PackageRunner(t.e.in).UnloadTF(owner) }

// forgetPackageGrant is mpkg's Options.Forget: /package revoke of a remembered permission.
func (e *Engine) forgetPackageGrant(world, id, capability string) bool {
	pm := e.scr().pm
	for _, g := range pm.Remembered() {
		if g.Subject == id && string(g.Cap) == capability && (g.World == world || g.World == perm.EveryWorld || g.World == "") {
			if pm.Revoke(perm.Principal{Kind: perm.WorldPkg, ID: id, World: g.World, Hash: g.Key}, g.Cap) == nil {
				e.saveGrants()
				return true
			}
		}
	}
	return false
}

// pkgRecords is the package manager as the keeper of its packages' permissions.
type pkgRecords struct{ e *Engine }

func (r pkgRecords) Decide(p perm.Principal, c perm.Capability) (perm.Decision, bool) {
	return r.e.pkgManager().Decide(p, c)
}

func (r pkgRecords) Remember(p perm.Principal, c perm.Capability, world string) (bool, error) {
	return r.e.pkgManager().Remember(p, c, world)
}

// packagesNative loads a world's Lua .wpk packages into a native (not Mudlet mode) Lua state; a
// Mudlet layer loads every package itself when it is installed.
func (e *Engine) packagesNative(world string, rt *lua.Runtime) {
	if world == "" || e.isMudlet(world) {
		return
	}
	for _, r := range e.pkgManager().List(world) {
		if r.Enabled && (r.Lang == "lua" || slices.Contains(r.AlsoLangs, "lua")) {
			e.pkgManager().Attach(world, mudlet.TargetFor(rt))
			return
		}
	}
}

// ---- consent: a dialog in the window ----

// PkgConsent is an install question shown to the player (frontend contract: PackageConsent).
type PkgConsent struct {
	ID     int      `json:"id"`
	World  string   `json:"world"`
	Title  string   `json:"title"`
	Warn   string   `json:"warn,omitempty"`
	Lines  []string `json:"lines"`
	Kind   string   `json:"kind"`
	Name   string   `json:"name"`
	Source string   `json:"source"`
	SHA256 string   `json:"sha256,omitempty"`
	Size   int64    `json:"size"`
	Offer  bool     `json:"offer,omitempty"`
	// Session is the window's session the world is shown in, for the banner of a game's question
	// the player has not answered yet.
	Session string `json:"session,omitempty"`
	// Question is set when it is not an install ("lua-library": which Lua library a Mudlet package
	// runs on); Yes and No are then what each answer does, the dialog's button labels.
	Question string `json:"question,omitempty"`
	Yes      string `json:"yes,omitempty"`
	No       string `json:"no,omitempty"`
	// Host and HostWorld are set for a question of an attached engine (internal/attach): the
	// package installs there, in its world HostWorld.
	Host      string `json:"host,omitempty"`
	HostWorld string `json:"hostWorld,omitempty"`
}

type pkgConsent struct {
	q      PkgConsent
	answer func(bool)
}

type pkgAsker struct{ e *Engine }

// Confirm implements mpkg.Asker: the window shows the question; the answer comes back through
// AnswerPackageConsent. On the loop.
func (a pkgAsker) Confirm(c mpkg.Consent, answer func(bool)) {
	e := a.e
	if e.mud.consents == nil {
		e.mud.consents = map[int]*pkgConsent{}
	}
	e.mud.consentNext++
	q := PkgConsent{ID: e.mud.consentNext, World: c.World, Title: c.Title, Warn: c.Warn, Lines: append([]string{}, c.Lines...),
		Kind: c.Kind, Name: c.Name, Source: c.Source, SHA256: c.SHA256, Size: c.Size, Offer: c.Offer,
		Question: c.Question, Yes: c.Yes, No: c.No, Session: e.attWin(c.World)}
	e.mud.consents[q.ID] = &pkgConsent{q: q, answer: e.carryBool(answer)}
	e.emitOnce(c.World, "package.consent", q)
}

// PendingPackageConsents lists the install questions waiting for an answer (a window that loads).
func (e *Engine) PendingPackageConsents() []PkgConsent {
	var out []PkgConsent
	_ = e.Do(func() {
		for _, c := range e.mud.consents {
			out = append(out, c.q)
		}
	})
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// AnswerPackageConsent answers an install question.
func (e *Engine) AnswerPackageConsent(id int, yes bool) error {
	var err error
	_ = e.Do(func() {
		c := e.mud.consents[id]
		if c == nil {
			err = errors.New("that question was already answered")
			return
		}
		delete(e.mud.consents, id)
		c.answer(yes)
	})
	return err
}

// ---- the window's Package Manager ----

// PkgInfo is one installed package (frontend contract: PackageInfo).
type PkgInfo struct {
	Name        string            `json:"name"`
	Title       string            `json:"title"`
	Kind        string            `json:"kind"`
	Version     string            `json:"version,omitempty"`
	Origin      string            `json:"origin"`
	Source      string            `json:"source"`
	Path        string            `json:"path"`
	Linked      bool              `json:"linked,omitempty"`
	Enabled     bool              `json:"enabled"`
	SHA256      string            `json:"sha256,omitempty"`
	Signer      string            `json:"signer,omitempty"`
	Author      string            `json:"author,omitempty"`
	Description string            `json:"description,omitempty"`
	Installed   int64             `json:"installed,omitempty"` // unix ms
	Grants      []string          `json:"grants"`
	Running     map[string]int    `json:"running"`        // what it has in the world's runtime now, by kind
	Page        string            `json:"page,omitempty"` // Mudlet's repository page
	Info        map[string]string `json:"info,omitempty"`
}

func pkgInfoOf(r mpkg.Record, owned map[string]int) PkgInfo {
	p := PkgInfo{Name: r.Name, Title: r.Title(), Kind: r.Kind, Version: r.Version, Origin: r.Origin, Source: r.Source, Path: r.Path,
		Linked: r.Linked, Enabled: r.Enabled, SHA256: r.SHA256, Signer: r.Signer, Author: firstLine(r.Info["author"]),
		Description: r.Info["description"], Grants: append([]string{}, r.Grants...), Running: map[string]int{}, Info: r.Info}
	if !r.Installed.IsZero() {
		p.Installed = r.Installed.UnixMilli()
	}
	for k, v := range owned {
		if v > 0 {
			p.Running[k] = v
		}
	}
	if r.Origin == mpkg.OriginRepo {
		p.Page = mpkg.SiteURL(r.Name)
	}
	return p
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return s
}

// PackageList lists a world's packages.
func (e *Engine) PackageList(world string) []PkgInfo {
	world = e.actWorld(world)
	out := []PkgInfo{}
	_ = e.Do(func() {
		m := e.pkgManager()
		for _, r := range m.List(world) {
			out = append(out, pkgInfoOf(r, m.Owned(world, r.Name)))
		}
	})
	return out
}

// AllPackages lists every installed package, those of single worlds too (a bug report).
func (e *Engine) AllPackages() []PkgInfo {
	out := []PkgInfo{}
	_ = e.Do(func() {
		for _, r := range e.pkgManager().Everything() {
			out = append(out, pkgInfoOf(r, nil))
		}
	})
	return out
}

// PackageLeft is what a package that is not installed (any more) still has running in a world:
// after an uninstall it is empty ("Nothing it made is left").
func (e *Engine) PackageLeft(world, name string) map[string]int {
	world = e.actWorld(world)
	out := map[string]int{}
	_ = e.Do(func() {
		for k, v := range e.pkgManager().Owned(world, name) {
			if v > 0 {
				out[k] = v
			}
		}
	})
	return out
}

// PackageAction runs enable, disable, reload, uninstall or update on a world's package and
// returns the manager's message. Uninstall and update wait for the work to end.
func (e *Engine) PackageAction(world, action, name string) (string, error) {
	world = e.actWorld(world)
	switch action {
	case "uninstall", "update":
		if e.IsManaged(name) && !(action == "uninstall" && e.pkgManager().IsShipped(name)) {
			return "", e.managedErr(name, map[string]string{"update": "updated", "uninstall": "uninstalled"}[action])
		}
		return e.pkgWait(func(done mpkg.Done) {
			if action == "uninstall" {
				e.pkgManager().Uninstall(world, name, done)
			} else {
				e.pkgManager().Update(world, name, done)
			}
		})
	}
	var msg string
	var err error
	_ = e.Do(func() {
		m := e.pkgManager()
		switch action {
		case "enable":
			msg, err = m.Enable(world, name)
		case "disable":
			msg, err = m.Disable(world, name)
		case "reload":
			msg, err = m.Reload(world, name)
		default:
			err = errors.New("unknown package action " + action)
		}
	})
	e.emitEvent(world, "packages:"+world, "packages", map[string]any{"world": world})
	return msg, err
}

// pkgWaitMax bounds how long a binding waits for an install (the consent dialog included).
const pkgWaitMax = 30 * time.Minute

// pkgWait starts work on the loop and waits for its Done.
func (e *Engine) pkgWait(start func(mpkg.Done)) (string, error) {
	type res struct {
		msg string
		err error
	}
	ch := make(chan res, 1)
	_ = e.Do(func() {
		start(func(msg string, err error) {
			select {
			case ch <- res{msg, err}:
			default:
			}
		})
	})
	select {
	case r := <-ch:
		return r.msg, r.err
	case <-e.done:
		return "", errors.New("the client is closing")
	case <-time.After(pkgWaitMax):
		return "", errors.New("the install did not finish")
	}
}

// PackageInstall installs a package into a world from a file, a URL or Mudlet's repository (a
// name). The player is asked first. It returns when the install ended (or was declined).
func (e *Engine) PackageInstall(world, arg, origin string) (string, error) {
	world = e.actWorld(world)
	// a registry package (namespace/name) needs no world: a library, or a client-wide package, installs into
	// the shared library for the whole client. Only a package file, URL or Mudlet name goes into a world.
	libraryOnly := strings.TrimSpace(world) == "" && mpkg.IsStdID(strings.TrimSpace(arg))
	if strings.TrimSpace(world) == "" && !libraryOnly {
		return "", errors.New("open a world first: packages are installed into a world")
	}
	msg, err := e.pkgWait(func(done mpkg.Done) {
		e.pkgManager().Install(mpkg.Request{World: world, Arg: arg, Origin: origin, LibraryOnly: libraryOnly}, done)
	})
	e.emitEvent(world, "packages:"+world, "packages", map[string]any{"world": world})
	return msg, err
}

// PackageInstallData installs a package file the window was given as bytes (a file dropped on
// it): the file is kept under <data>/cache/dropped/ with its own name and installed from there.
func (e *Engine) PackageInstallData(world, name, b64 string) (string, error) {
	world = e.actWorld(world)
	base := filepath.Base(filepath.Clean(strings.ReplaceAll(name, "\\", "/")))
	l := strings.ToLower(base)
	if strings.HasSuffix(l, ".wpk") || strings.HasSuffix(l, ".gnpk") {
		return "", errors.New(name + ": the .wpk and .gnpk formats are retired; get the package as a .mudcpk")
	}
	if base == "." || base == "/" || (!mpkg.IsArchiveName(l) && !mpkg.IsStdFile(l)) {
		return "", errors.New(name + " is not a package file (.mudcpk, .mpackage, .zip or .xml)")
	}
	b, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return "", errors.New("the dropped file could not be read")
	}
	if int64(len(b)) > mpkg.MaxArchive {
		return "", errors.New(name + " is too large for a package")
	}
	dir, err := os.MkdirTemp(filepath.Join(e.data, "cache"), "dropped-")
	if err != nil {
		if err := os.MkdirAll(filepath.Join(e.data, "cache"), 0o755); err != nil {
			return "", err
		}
		if dir, err = os.MkdirTemp(filepath.Join(e.data, "cache"), "dropped-"); err != nil {
			return "", err
		}
	}
	// a .mudcpk keeps the dropped file's path as where it came from, so it stays
	if !mpkg.IsStdFile(l) {
		defer os.RemoveAll(dir)
	}
	p := filepath.Join(dir, base)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return "", err
	}
	return e.PackageInstall(world, p, mpkg.OriginFile)
}

// PackageLink runs a folder or .xml in place as a package of a world (edits show at its reload). A folder
// that holds the standard's mudpackage.json is a developer's package (an extension runs client-wide, the
// way "/package link <folder>" does it, with developer mode on); any other folder is a Mudlet package.
func (e *Engine) PackageLink(world, p string) (string, error) {
	world = e.actWorld(world)
	if strings.TrimSpace(world) == "" {
		return "", errors.New("open a world first: packages are linked into a world")
	}
	msg, err := e.pkgWait(func(done mpkg.Done) {
		if !e.pkgManager().LinkStdFolder(world, p, done) {
			e.pkgManager().Link(world, p, done)
		}
	})
	e.emitEvent(world, "packages:"+world, "packages", map[string]any{"world": world})
	return msg, err
}

// ---- Mudlet's repository ----

// RepoPackage is one entry of Mudlet's package repository (frontend contract: RepoPackage).
type RepoPackage struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Author      string `json:"author"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Icon        bool   `json:"icon"`
	Page        string `json:"page"`
	Installed   string `json:"installed,omitempty"` // the installed version in the world ("" when not)
}

// RepoListing is Mudlet's repository as the window shows it.
type RepoListing struct {
	Updated  string        `json:"updated"`
	Fetched  int64         `json:"fetched"`
	Packages []RepoPackage `json:"packages"`
}

// MudletRepo returns Mudlet's repository index (refresh downloads it again).
func (e *Engine) MudletRepo(world string, refresh bool) (RepoListing, error) {
	type res struct {
		ix  *mpkg.RepoIndex
		err error
	}
	ch := make(chan res, 1)
	installed := map[string]string{}
	_ = e.Do(func() {
		for _, r := range e.pkgManager().List(world) {
			installed[strings.ToLower(r.Name)] = nzs(r.Version, "?")
		}
		e.pkgManager().RepoIndex(world, refresh, func(ix *mpkg.RepoIndex, err error) {
			select {
			case ch <- res{ix, err}:
			default:
			}
		})
	})
	var r res
	select {
	case r = <-ch:
	case <-e.done:
		return RepoListing{}, errors.New("the client is closing")
	case <-time.After(2 * time.Minute):
		return RepoListing{}, errors.New("Mudlet's repository did not answer")
	}
	if r.err != nil {
		return RepoListing{}, r.err
	}
	out := RepoListing{Packages: []RepoPackage{}}
	if r.ix == nil {
		return out, nil
	}
	out.Updated = r.ix.Updated
	if !r.ix.Fetched.IsZero() {
		out.Fetched = r.ix.Fetched.UnixMilli()
	}
	for _, p := range r.ix.Packages {
		out.Packages = append(out.Packages, RepoPackage{Name: p.Name, Title: nzs(p.Title, p.Name), Author: p.Author, Version: p.Version,
			Description: p.Description, Icon: p.Icon != "", Page: mpkg.SiteURL(p.Name), Installed: installed[strings.ToLower(p.Name)]})
	}
	sort.Slice(out.Packages, func(i, j int) bool {
		return strings.ToLower(out.Packages[i].Title) < strings.ToLower(out.Packages[j].Title)
	})
	return out, nil
}

// MudletRepoIcon returns a repository package's icon as a data URL (downloaded once, then from
// the fetch cache).
func (e *Engine) MudletRepoIcon(world, name string) (string, error) {
	type res struct {
		b   []byte
		err error
	}
	ch := make(chan res, 1)
	send := func(b []byte, err error) {
		select {
		case ch <- res{b, err}:
		default:
		}
	}
	_ = e.Do(func() {
		m := e.pkgManager()
		m.RepoIndex(world, false, func(ix *mpkg.RepoIndex, err error) {
			if err != nil || ix == nil {
				send(nil, nzErr(err, "Mudlet's repository is not available"))
				return
			}
			ent, ok := ix.Find(name)
			if !ok {
				send(nil, errors.New("no package "+name+" in Mudlet's repository"))
				return
			}
			m.RepoIcon(ent, send)
		})
	})
	var r res
	select {
	case r = <-ch:
	case <-e.done:
		return "", errors.New("the client is closing")
	case <-time.After(time.Minute):
		return "", errors.New("the icon did not download")
	}
	if r.err != nil {
		return "", r.err
	}
	return DataURL(r.b), nil
}

func nzs(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}

func nzErr(err error, msg string) error {
	if err != nil {
		return err
	}
	return errors.New(msg)
}
