// SPDX-License-Identifier: GPL-3.0-or-later

package remote

// pkg.go: the ext.head feature pkg, package management over the link (docs/design/05-forwarding.md,
// "Packages over the link"). A world attached from another engine runs its scripts there (ruling
// R7: scripts run where the session is held), so its packages must be installed there too: a
// display asks the engine with pkg.req (list, info, install, enable, disable, reload, uninstall,
// update, repo, repoicon), the engine's package manager (pkg/mpkg) does the work for that world
// and answers pkg.res. An install's consent question goes to the display that asked (pkg.ask,
// answered with pkg.answer); a file dropped on the display travels first, in pkg.put chunks
// (size-capped, sha256-checked). Every display hears pkg.changed when a world's packages change,
// whoever changed them (a display, or /package typed on the engine).
//
// The library (docs/design/25 5.3, phase D): one library of packages per engine, activated per
// world or client-wide. pkg.req gains library, activate, deactivate, order, suspend, resume,
// needs, grants, revoke, settings, scope, autoadd and exclude. Adopting a package another world's
// game delivered, and running one client-wide, are decided by the rendering client (it shows the
// adoption notice, PkgLibItem.Notice, and the client-level prompt); the engine only carries out
// what it is asked. pkg.changed carries library: true when the library or a client-wide
// activation changed.
//
// Permissions (PkgRole): reading is for every role; changing one world's packages (and uploads
// and answers) needs operator; anything client-wide on the engine (a client-wide activation or
// its excluded worlds, scope to global, installing into the library or client-wide, uninstalling
// everywhere, suspending, auto-add rules, the needs override for every world) needs admin (D9).

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"time"

	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/swp/wire"
)

// FeatPkg is the feature.
const FeatPkg = "pkg"

// Its messages.
const (
	TPkgReq      = "pkg.req"      // to the engine, with id: an operation; answered pkg.res
	TPkgPut      = "pkg.put"      // to the engine, with id: a chunk of a dropped file; answered pkg.res
	TPkgAnswer   = "pkg.answer"   // to the engine: the answer to a pkg.ask
	TPkgRes      = "pkg.res"      // to the head: the answer to pkg.req or pkg.put (reqId)
	TPkgAsk      = "pkg.ask"      // to the head that asked for an install: the consent question
	TPkgProgress = "pkg.progress" // to the head that asked: what a running request is doing
	TPkgChanged  = "pkg.changed"  // to every head: a world's packages changed
)

// Package operations (PkgReq.Op).
const (
	PkgList      = "list"
	PkgInfo      = "info"
	PkgInstall   = "install"
	PkgEnable    = "enable"
	PkgDisable   = "disable"
	PkgReload    = "reload"
	PkgUninstall = "uninstall"
	PkgUpdate    = "update"
	PkgRepoOp    = "repo"
	PkgRepoIcon  = "repoicon"

	// the library and activations (25 5.3)
	PkgLibrary    = "library"    // the engine's library, with each entry's state (Session optional)
	PkgActivate   = "activate"   // Name in the session's world (Version: a library version), or Global
	PkgDeactivate = "deactivate" // Name in the session's world, or Global
	PkgOrder      = "order"      // Name to position Pos (1 = first) of the world's order
	PkgSuspend    = "suspend"    // Name off everywhere, activations kept
	PkgResume     = "resume"
	PkgNeeds      = "needs"    // read; with Needs or Reset set: for the world, or Global for every world
	PkgGrants     = "grants"   // Name's grants in the world
	PkgRevoke     = "revoke"   // Capability from Name in the world
	PkgSettings   = "settings" // not available yet (package settings)
	PkgScope      = "scope"    // Name to Scope (global needs Approved: the display showed the prompt)
	PkgAutoAdd    = "autoadd"  // read; SetRule: Rule (nil off); Exclude: the session's world out of it
	PkgExclude    = "exclude"  // the session's world out of (Include: back into) Name's client-wide activation
)

// PkgRole is the role a request needs (D9), ok false for an unknown operation. It is decided
// from the request alone, before the engine's loop sees it.
func PkgRole(q PkgReq) (head.Role, bool) {
	switch q.Op {
	case PkgList, PkgInfo, PkgRepoOp, PkgRepoIcon, PkgLibrary, PkgGrants:
		return head.Viewer, true
	case PkgEnable, PkgDisable, PkgReload, PkgUpdate, PkgOrder, PkgRevoke:
		return head.Operator, true
	case PkgInstall:
		if q.Global || q.LibraryOnly {
			return head.Admin, true
		}
		return head.Operator, true
	case PkgUninstall:
		if q.Everywhere {
			return head.Admin, true
		}
		return head.Operator, true
	case PkgActivate, PkgDeactivate, PkgExclude:
		if q.Global {
			return head.Admin, true
		}
		return head.Operator, true
	case PkgSuspend, PkgResume:
		return head.Admin, true
	case PkgNeeds:
		switch {
		case len(q.Needs) == 0 && !q.Reset:
			return head.Viewer, true
		case q.Global:
			return head.Admin, true
		}
		return head.Operator, true
	case PkgSettings:
		switch {
		case q.Settings == nil:
			return head.Viewer, true
		case q.Global:
			return head.Admin, true
		}
		return head.Operator, true
	case PkgScope:
		if q.Scope == mpkg.ScopeWorld {
			return head.Operator, true
		}
		return head.Admin, true
	case PkgAutoAdd:
		switch {
		case q.SetRule:
			return head.Admin, true
		case q.Exclude != nil:
			return head.Operator, true
		}
		return head.Viewer, true
	}
	return head.Viewer, false
}

// pkgNeedsWorld reports whether a request acts on (or reads) one world, so its Session must name
// one; the others may leave it out.
func pkgNeedsWorld(q PkgReq) bool {
	switch q.Op {
	case PkgLibrary, PkgSuspend, PkgResume, PkgScope:
		return false
	case PkgAutoAdd:
		return q.Exclude != nil
	case PkgActivate, PkgDeactivate, PkgNeeds, PkgSettings:
		return !q.Global
	case PkgUninstall:
		return !q.Everywhere
	case PkgInstall:
		return !q.Global && !q.LibraryOnly
	}
	return true
}

func roleName(r head.Role) string {
	switch r {
	case head.Viewer:
		return "viewer"
	case head.Operator:
		return "operator"
	}
	return "admin"
}

// pkgForbidden is the error for a request above the display's role.
func pkgForbidden(have, need head.Role, op string) string {
	if need == head.Admin {
		return "this device is attached as " + roleName(have) + ": " + op + " changes packages for the whole engine (every world), which needs admin"
	}
	return "this device is paired as a viewer: " + op + " needs operator"
}

// Upload limits: a dropped package file travels in chunks of at most MaxPkgChunk bytes (under the
// engine's 1 MiB frame cap once base64), at most MaxPkgUpload bytes in all, and a display has at
// most two uploads open at once.
const (
	MaxPkgChunk   = 512 << 10
	MaxPkgUpload  = 16 << 20
	maxPkgUploads = 2
)

// PkgReq is what a display asks of a world's packages (or of the engine's library).
type PkgReq struct {
	Session string `json:"session,omitempty"` // the session (the world) whose packages
	Op      string `json:"op"`                // PkgList...
	Name    string `json:"name,omitempty"`    // the package (info, enable, ..., repoicon)
	Arg     string `json:"arg,omitempty"`     // install: a repository name or a URL
	Origin  string `json:"origin,omitempty"`  // install: mpkg.OriginRepo, OriginURL ("" decides)
	Upload  string `json:"upload,omitempty"`  // install: a finished pkg.put upload (a dropped file)
	Refresh bool   `json:"refresh,omitempty"`

	// Global: client-wide (activate, deactivate, exclude, needs, settings; install: into the
	// library and activated client-wide).
	Global bool `json:"global,omitempty"`
	// LibraryOnly: install into the library without activating it anywhere.
	LibraryOnly bool `json:"libraryOnly,omitempty"`
	// Version: activate this library version (a version key; "" the newest).
	Version string `json:"version,omitempty"`
	// Pos: order's new position, 1 = first.
	Pos int `json:"pos,omitempty"`
	// Needs: needs' new override (mpkg.NeedsOverride); Reset clears it.
	Needs json.RawMessage `json:"needs,omitempty"`
	Reset bool            `json:"reset,omitempty"`
	// Capability: revoke's grant.
	Capability string `json:"capability,omitempty"`
	// Settings: settings' new values (not available yet).
	Settings map[string]string `json:"settings,omitempty"`
	// Scope: scope's new scope; Approved says the display showed the client-level prompt (25 7.2)
	// and the user accepted (scope global, activate Global, install Global).
	Scope    string `json:"scope,omitempty"`
	Approved bool   `json:"approved,omitempty"`
	// SetRule: autoadd sets Rule (nil: off). Exclude: autoadd excludes the session's world from the
	// rule (false: includes it again).
	SetRule bool              `json:"setRule,omitempty"`
	Rule    *mpkg.AutoAddRule `json:"rule,omitempty"`
	Exclude *bool             `json:"exclude,omitempty"`
	// Include: exclude takes the world back into the client-wide activation.
	Include bool `json:"include,omitempty"`
	// Everywhere: uninstall from every world and the library (D8); Keep keeps each world's data.
	Everywhere bool `json:"everywhere,omitempty"`
	Keep       bool `json:"keep,omitempty"`
}

// PkgLibItem is a library entry as a display lists it: with the state of the session's world and
// the adoption notice the display shows before adding it there (D3; "" none).
type PkgLibItem struct {
	mpkg.LibraryItem
	Here    string `json:"here,omitempty"`    // its activation state in the session's world
	HereWhy string `json:"hereWhy,omitempty"` // why it waits or failed
	Notice  string `json:"notice,omitempty"`
}

// PkgReqMsg is pkg.req on the wire.
type PkgReqMsg struct {
	V  int    `json:"v"`
	T  string `json:"t"`
	ID string `json:"id,omitempty"`
	PkgReq
}

// PkgPutMsg is one chunk of a dropped file: chunks come in order, Offset is where this one
// starts, Last closes the upload, which must then be Size bytes with that SHA256.
type PkgPutMsg struct {
	V      int    `json:"v"`
	T      string `json:"t"`
	ID     string `json:"id,omitempty"`
	Upload string `json:"upload"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Offset int64  `json:"offset"`
	Data   string `json:"data"` // base64
	Last   bool   `json:"last,omitempty"`
}

// PkgRecord is an installed package as a display sees it: the engine's record, and what it has
// running in the world now.
type PkgRecord struct {
	mpkg.Record
	Running map[string]int `json:"running,omitempty"`
}

// PkgRepo is Mudlet's repository index as the engine read it.
type PkgRepo struct {
	Updated  string           `json:"updated,omitempty"`
	Fetched  int64            `json:"fetched,omitempty"` // Unix ms
	Packages []mpkg.RepoEntry `json:"packages"`
}

// PkgRes is the engine's answer.
type PkgRes struct {
	World    string         `json:"world,omitempty"` // the engine's name for the world
	Msg      string         `json:"msg,omitempty"`
	Err      string         `json:"error,omitempty"`
	Packages []PkgRecord    `json:"packages,omitempty"`
	Repo     *PkgRepo       `json:"repo,omitempty"`
	Icon     []byte         `json:"icon,omitempty"`
	Left     map[string]int `json:"left,omitempty"` // uninstall: what the package still has running
	Upload   string         `json:"upload,omitempty"`
	Have     int64          `json:"have,omitempty"` // pkg.put: bytes received so far

	Library []PkgLibItem      `json:"library,omitempty"` // library
	Needs   json.RawMessage   `json:"needs,omitempty"`   // needs: the override now
	Grants  []string          `json:"grants,omitempty"`  // grants
	Rule    *mpkg.AutoAddRule `json:"rule,omitempty"`    // autoadd: the rule now
	Scope   string            `json:"scope,omitempty"`   // scope: the scope now
}

// PkgResMsg is pkg.res on the wire.
type PkgResMsg struct {
	V     int    `json:"v"`
	T     string `json:"t"`
	ReqID string `json:"reqId,omitempty"`
	PkgRes
}

// PkgAsk is an install's consent question for the display that asked for the install.
type PkgAsk struct {
	Ask     int      `json:"ask"`
	Session string   `json:"session"`
	World   string   `json:"world"`
	Title   string   `json:"title"`
	Warn    string   `json:"warn,omitempty"`
	Lines   []string `json:"lines"`
	Kind    string   `json:"kind"`
	Name    string   `json:"name"`
	Source  string   `json:"source"`
	SHA256  string   `json:"sha256,omitempty"`
	Size    int64    `json:"size"`
	Offer   bool     `json:"offer,omitempty"`
}

// PkgAskMsg is pkg.ask on the wire.
type PkgAskMsg struct {
	V int    `json:"v"`
	T string `json:"t"`
	PkgAsk
}

// PkgAnswerMsg is pkg.answer.
type PkgAnswerMsg struct {
	V   int    `json:"v"`
	T   string `json:"t"`
	Ask int    `json:"ask"`
	Yes bool   `json:"yes"`
}

// PkgProgress is a line about a running request, for the display that made it.
type PkgProgress struct {
	Session string `json:"session"`
	Text    string `json:"text"`
}

// PkgProgressMsg is pkg.progress on the wire.
type PkgProgressMsg struct {
	V int    `json:"v"`
	T string `json:"t"`
	PkgProgress
}

// PkgChanged says a world's packages changed: displays showing them read them again. An engine
// posts it to its hub (every head); a Link delivers it to its sink.
type PkgChanged struct {
	Session string `json:"session,omitempty"`
	World   string `json:"world"`
	// Library: the library itself or a client-wide activation changed (25 5.3).
	Library bool `json:"library,omitempty"`
}

// PkgChangedMsg is pkg.changed on the wire.
type PkgChangedMsg struct {
	V int    `json:"v"`
	T string `json:"t"`
	PkgChanged
}

// ---- the engine side ----

// PkgCall is one pkg.req from a display, as the engine's PkgHost serves it (on the loop).
type PkgCall struct {
	Head     head.ID
	HeadName string
	Req      PkgReq
	File     []byte // install: the uploaded file
	FileName string
	reply    func(PkgRes)
	progress func(string)
	ask      func(PkgAsk) bool
}

// PkgHost is an engine's package manager served to its displays. Every method and callback runs
// on the engine loop.
type PkgHost struct {
	// Manager is the engine's package manager (required).
	Manager func() *mpkg.Manager
	// World is the package manager's world for a session a display names (an SWP session id, or
	// the world's name); ok false when there is none.
	World func(session string) (world string, ok bool)
	// Session is the SWP session id of a world, for pkg.changed ("" when it has none).
	Session func(world string) string
	// Hub returns the engine's hub (pkg.changed goes to every head).
	Hub func() *head.Hub
	// TempDir is where a dropped file is written while it installs (default os.TempDir()).
	TempDir func() string
	// Notice shows a line in the world on the engine ("" when unset).
	Notice func(world, text string)

	asks map[int]*pkgAsk
	next int
}

type pkgAsk struct {
	head   head.ID
	answer func(bool)
}

// Changed tells every display that world's packages changed (the engine's own /package calls it
// too, so displays and the engine's terminal share one package state).
func (h *PkgHost) Changed(world string) {
	if h.Hub == nil {
		return
	}
	hub := h.Hub()
	if hub == nil {
		return
	}
	sess := ""
	if h.Session != nil {
		sess = h.Session(world)
	}
	hub.Post(head.Message{Class: head.Ephemeral, Session: sess, Payload: PkgChanged{Session: sess, World: world}})
}

// LibraryChanged tells every display that the engine's library or its client-wide activations
// changed (pkg.changed library: true). Clients wire mpkg.Options.LibraryChanged to it, so the
// engine's own /package tells the displays too.
func (h *PkgHost) LibraryChanged() {
	if h.Hub == nil {
		return
	}
	if hub := h.Hub(); hub != nil {
		hub.Post(head.Message{Class: head.Ephemeral, Payload: PkgChanged{Library: true}})
	}
}

// Serve runs one call; its answer goes back to the display that asked.
func (h *PkgHost) Serve(c *PkgCall) {
	fail := func(err error) { c.reply(PkgRes{Err: err.Error()}) }
	m := h.Manager()
	if m == nil {
		fail(errors.New("this engine cannot manage packages"))
		return
	}
	world, ok := "", false
	if h.World != nil && c.Req.Session != "" {
		world, ok = h.World(c.Req.Session)
	}
	if (!ok || world == "") && (c.Req.Session != "" || pkgNeedsWorld(c.Req)) {
		fail(fmt.Errorf("no world %q on this engine", c.Req.Session))
		return
	}
	res := func(msg string, err error) PkgRes {
		r := PkgRes{World: world, Msg: msg}
		if err != nil {
			r.Err = err.Error()
		}
		return r
	}
	changed := func(msg string, err error) {
		c.reply(res(msg, err))
		h.Changed(world)
	}
	switch c.Req.Op {
	case PkgList:
		r := PkgRes{World: world, Packages: []PkgRecord{}}
		for _, rec := range m.List(world) {
			r.Packages = append(r.Packages, PkgRecord{Record: rec, Running: running(m.Owned(world, rec.Name))})
		}
		c.reply(r)
	case PkgInfo:
		rec, ok := m.Get(world, c.Req.Name)
		if !ok {
			fail(fmt.Errorf("no package %q in %s", c.Req.Name, world))
			return
		}
		c.reply(PkgRes{World: world, Packages: []PkgRecord{{Record: rec, Running: running(m.Owned(world, rec.Name))}}})
	case PkgEnable:
		changed(m.Enable(world, c.Req.Name))
	case PkgDisable:
		changed(m.Disable(world, c.Req.Name))
	case PkgReload:
		changed(m.Reload(world, c.Req.Name))
	case PkgUninstall:
		name := c.Req.Name
		m.Uninstall(world, name, func(msg string, err error) {
			r := res(msg, err)
			r.Left = running(m.Owned(world, name))
			c.reply(r)
			h.Changed(world)
		})
	case PkgUpdate:
		if strings.TrimSpace(c.Req.Name) == "" {
			fail(errors.New("update which package?"))
			return
		}
		once := false
		m.Update(world, c.Req.Name, func(msg string, err error) {
			if !once {
				once = true
				changed(msg, err)
			}
		})
	case PkgInstall:
		h.install(c, m, world)
	case PkgLibrary, PkgActivate, PkgDeactivate, PkgOrder, PkgSuspend, PkgResume, PkgNeeds, PkgGrants, PkgRevoke,
		PkgSettings, PkgScope, PkgAutoAdd, PkgExclude:
		h.serveLibrary(c, m, world)
	case PkgRepoOp:
		m.RepoIndex(world, c.Req.Refresh, func(ix *mpkg.RepoIndex, err error) {
			if err != nil {
				fail(err)
				return
			}
			r := PkgRes{World: world, Repo: &PkgRepo{Packages: []mpkg.RepoEntry{}}}
			if ix != nil {
				r.Repo.Updated, r.Repo.Packages = ix.Updated, ix.Packages
				if !ix.Fetched.IsZero() {
					r.Repo.Fetched = ix.Fetched.UnixMilli()
				}
			}
			c.reply(r)
		})
	case PkgRepoIcon:
		m.RepoIndex(world, false, func(ix *mpkg.RepoIndex, err error) {
			if err != nil || ix == nil {
				fail(errors.Join(errors.New("Mudlet's repository is not available"), err))
				return
			}
			e, ok := ix.Find(c.Req.Name)
			if !ok {
				fail(fmt.Errorf("no package %s in Mudlet's repository", c.Req.Name))
				return
			}
			m.RepoIcon(e, func(b []byte, err error) {
				if err != nil {
					fail(err)
					return
				}
				c.reply(PkgRes{World: world, Icon: b})
			})
		})
	default:
		fail(fmt.Errorf("unknown package operation %q", c.Req.Op))
	}
}

func running(owned map[string]int) map[string]int {
	out := map[string]int{}
	for k, v := range owned {
		if v > 0 {
			out[k] = v
		}
	}
	return out
}

func (h *PkgHost) install(c *PkgCall, m *mpkg.Manager, world string) {
	by := "a display attached to this engine"
	if c.HeadName != "" {
		by = c.HeadName + " (attached)"
	}
	q := mpkg.Request{World: world, Arg: c.Req.Arg, Origin: c.Req.Origin, By: by, Asker: hostAsker{h, c},
		LibraryOnly: c.Req.LibraryOnly || c.Req.Global}
	where := world
	if q.LibraryOnly {
		where = "the engine's library"
	}
	var cleanup func()
	if c.File != nil {
		dir, err := os.MkdirTemp(h.tempDir(), "wpmu-dropped-")
		if err != nil {
			c.reply(PkgRes{World: world, Err: err.Error()})
			return
		}
		cleanup = func() { _ = os.RemoveAll(dir) }
		p := filepath.Join(dir, c.FileName)
		if err := os.WriteFile(p, c.File, 0o600); err != nil {
			cleanup()
			c.reply(PkgRes{World: world, Err: err.Error()})
			return
		}
		q.Arg, q.Origin = p, mpkg.OriginFile
	}
	if strings.TrimSpace(q.Arg) == "" {
		c.reply(PkgRes{World: world, Err: "install what? A repository name, a URL or a file"})
		return
	}
	if h.Notice != nil {
		h.Notice(world, "% "+by+" asked to install "+nzName(c.FileName, c.Req.Arg)+" in "+where+".")
	}
	c.progress("installing on the engine in " + where)
	m.Install(q, func(msg string, err error) {
		if err == nil && c.Req.Global {
			if id := m.InstalledID(q.Arg); id == "" {
				err = errors.New("installed into the library, but which package it is could not be told; activate it client-wide from the library")
			} else if err = globalOn(m, id, c.Req.Approved); err == nil {
				msg += " " + id + " is active client-wide."
			}
		}
		if cleanup != nil {
			cleanup()
		}
		r := PkgRes{World: world, Msg: msg}
		if err != nil {
			r.Err = err.Error()
		}
		c.reply(r)
		if q.LibraryOnly {
			h.LibraryChanged()
		}
		if world != "" {
			h.Changed(world)
		}
	})
}

func nzName(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (h *PkgHost) tempDir() string {
	if h.TempDir != nil {
		if d := h.TempDir(); d != "" {
			_ = os.MkdirAll(d, 0o700)
			return d
		}
	}
	return os.TempDir()
}

// hostAsker sends an install's consent question to the display that asked for it.
type hostAsker struct {
	h *PkgHost
	c *PkgCall
}

func (a hostAsker) Confirm(con mpkg.Consent, answer func(bool)) {
	h := a.h
	if h.asks == nil {
		h.asks = map[int]*pkgAsk{}
	}
	h.next++
	id := h.next
	q := PkgAsk{Ask: id, Session: a.c.Req.Session, World: con.World, Title: con.Title, Warn: con.Warn,
		Lines: append([]string{}, con.Lines...), Kind: con.Kind, Name: con.Name, Source: con.Source, SHA256: con.SHA256,
		Size: con.Size, Offer: con.Offer}
	h.asks[id] = &pkgAsk{head: a.c.Head, answer: answer}
	if !a.c.ask(q) {
		delete(h.asks, id)
		answer(false)
	}
}

// Answer answers a consent question; only the display it was put to may answer it.
func (h *PkgHost) Answer(from head.ID, ask int, yes bool) {
	q := h.asks[ask]
	if q == nil || q.head != from {
		return
	}
	delete(h.asks, ask)
	q.answer(yes)
}

// Gone declines the questions put to a display that left.
func (h *PkgHost) Gone(id head.ID) {
	for k, q := range h.asks {
		if q.head == id {
			delete(h.asks, k)
			q.answer(false)
		}
	}
}

// ---- the server's part: decoding, roles, uploads ----

type pkgUpload struct {
	name, sum string
	size      int64
	buf       []byte
	done      bool
}

// handlePkg serves pkg.* frames from p (on p's reader goroutine).
func (s *Server) handlePkg(r *Head, p wire.Peer, t, reqID string, raw []byte) (bool, error) {
	switch t {
	case TPkgReq, TPkgPut, TPkgAnswer:
	default:
		return false, nil
	}
	if !r.Has(FeatPkg) || s.Pkg == nil {
		return true, unagreed(t)
	}
	op := RoleOf(p) >= head.Operator
	switch t {
	case TPkgAnswer:
		var m PkgAnswerMsg
		if json.Unmarshal(raw, &m) != nil || m.Ask <= 0 {
			return true, bad(t)
		}
		if !op {
			return true, wire.Errf(proto.ErrForbidden, "this device is paired as a viewer: installing packages needs operator")
		}
		s.Post(func() { s.Pkg.Answer(r.id, m.Ask, m.Yes) })
		return true, nil
	case TPkgPut:
		if !op {
			return true, wire.Errf(proto.ErrForbidden, "this device is paired as a viewer: installing packages needs operator")
		}
		var m PkgPutMsg
		if json.Unmarshal(raw, &m) != nil || m.Upload == "" || len(m.Upload) > 64 {
			return true, bad(t)
		}
		have, err := s.putChunk(p, m)
		if err != nil {
			return true, err
		}
		p.Send(PkgResMsg{V: proto.Version, T: TPkgRes, ReqID: reqID, PkgRes: PkgRes{Upload: m.Upload, Have: have}})
		return true, nil
	}
	var m PkgReqMsg
	if json.Unmarshal(raw, &m) != nil || len(m.Session) > 256 || len(m.Name) > 256 || len(m.Arg) > 4096 {
		return true, bad(t)
	}
	need, known := PkgRole(m.PkgReq)
	if !known || (m.Session == "" && pkgNeedsWorld(m.PkgReq)) || len(m.Version) > 256 || len(m.Capability) > 1024 ||
		len(m.Needs) > 64<<10 || len(m.Settings) > 256 || (m.Rule != nil && len(m.Rule.GameTypes) > 64) {
		return true, bad(t)
	}
	if have := RoleOf(p); have < need {
		return true, wire.Errf(proto.ErrForbidden, pkgForbidden(have, need, m.Op))
	}
	call := &PkgCall{Head: r.id, HeadName: p.DeviceName(), Req: m.PkgReq}
	if s.Name != nil {
		call.HeadName = s.Name(p)
	}
	if m.Upload != "" {
		if m.Op != PkgInstall {
			return true, bad(t)
		}
		u := s.takeUpload(p, m.Upload)
		if u == nil {
			return true, wire.Errf(proto.ErrBadRequest, "pkg.req: no finished upload "+m.Upload)
		}
		call.File, call.FileName = u.buf, u.name
	}
	call.reply = func(res PkgRes) {
		p.Send(PkgResMsg{V: proto.Version, T: TPkgRes, ReqID: reqID, PkgRes: res})
	}
	call.progress = func(text string) {
		p.Send(PkgProgressMsg{V: proto.Version, T: TPkgProgress, PkgProgress: PkgProgress{Session: m.Session, Text: text}})
	}
	call.ask = func(q PkgAsk) bool {
		return p.Send(PkgAskMsg{V: proto.Version, T: TPkgAsk, PkgAsk: q})
	}
	s.Post(func() { s.Pkg.Serve(call) })
	return true, nil
}

// putChunk adds one chunk to p's upload.
func (s *Server) putChunk(p wire.Peer, m PkgPutMsg) (int64, error) {
	name := filepath.Base(filepath.Clean(strings.ReplaceAll(m.Name, "\\", "/")))
	l := strings.ToLower(name)
	if name == "." || name == "/" || (!mpkg.IsArchiveName(l) && !strings.HasSuffix(l, ".wpk")) {
		return 0, wire.Errf(proto.ErrBadRequest, m.Name+" is not a package file (.mpackage, .zip, .xml or .wpk)")
	}
	if m.Size <= 0 || m.Size > MaxPkgUpload {
		return 0, wire.Errf(proto.ErrBadRequest, fmt.Sprintf("%s is too large to send (%d bytes; at most %d)", name, m.Size, MaxPkgUpload))
	}
	data, err := base64.StdEncoding.DecodeString(m.Data)
	if err != nil || len(data) > MaxPkgChunk {
		return 0, wire.Errf(proto.ErrBadRequest, "pkg.put: a bad chunk")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.uploads == nil {
		s.uploads = map[uint64]map[string]*pkgUpload{}
	}
	ups := s.uploads[p.ID()]
	if ups == nil {
		ups = map[string]*pkgUpload{}
		s.uploads[p.ID()] = ups
	}
	u := ups[m.Upload]
	if u == nil {
		if m.Offset != 0 {
			return 0, wire.Errf(proto.ErrBadRequest, "pkg.put: an upload starts at offset 0")
		}
		open := 0
		for _, x := range ups {
			if !x.done {
				open++
			}
		}
		if open >= maxPkgUploads || len(ups) >= 2*maxPkgUploads {
			return 0, wire.Errf(proto.ErrRateLimited, "pkg.put: too many uploads at once")
		}
		u = &pkgUpload{name: name, sum: strings.ToLower(m.SHA256), size: m.Size}
		ups[m.Upload] = u
	}
	fail := func(msg string) (int64, error) {
		delete(ups, m.Upload)
		return 0, wire.Errf(proto.ErrBadRequest, "pkg.put: "+msg)
	}
	if u.done || m.Offset != int64(len(u.buf)) || m.Size != u.size || int64(len(u.buf)+len(data)) > u.size {
		return fail("chunk out of order")
	}
	u.buf = append(u.buf, data...)
	if m.Last {
		if int64(len(u.buf)) != u.size {
			return fail(fmt.Sprintf("%s arrived short (%d of %d bytes)", name, len(u.buf), u.size))
		}
		sum := sha256.Sum256(u.buf)
		if hex.EncodeToString(sum[:]) != u.sum {
			return fail(name + " did not arrive whole (sha256 differs)")
		}
		u.done = true
	}
	return int64(len(u.buf)), nil
}

func (s *Server) takeUpload(p wire.Peer, id string) *pkgUpload {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.uploads[p.ID()][id]
	if u == nil || !u.done {
		return nil
	}
	delete(s.uploads[p.ID()], id)
	return u
}

// ---- the head side ----

// Package runs a package operation on the engine for one of its sessions and waits for the answer
// (an install waits for its consent question too; ctx bounds the wait). An answer with an error
// returns it as well.
func (l *Link) Package(ctx context.Context, req PkgReq) (PkgRes, error) {
	need, _ := PkgRole(req)
	c, err := l.pkgClient(need, req.Op)
	if err != nil {
		return PkgRes{}, err
	}
	v, err := c.RawRequest(ctx, TPkgReq, fields(PkgReqMsg{PkgReq: req}))
	if err != nil {
		return PkgRes{}, err
	}
	res, err := pkgRes(v)
	if err != nil {
		return PkgRes{}, err
	}
	if res.Err != "" {
		return res, errors.New(res.Err)
	}
	return res, nil
}

// PackageUpload sends a dropped package file to the engine and returns the upload's id for an
// install (PkgReq.Upload).
func (l *Link) PackageUpload(ctx context.Context, name string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New(name + " is empty")
	}
	if len(data) > MaxPkgUpload {
		return "", fmt.Errorf("%s is too large to send to the engine (%d bytes; at most %d)", name, len(data), MaxPkgUpload)
	}
	c, err := l.pkgClient(head.Operator, PkgInstall)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	id := fmt.Sprintf("u%d", time.Now().UnixNano())
	for off := 0; off < len(data); off += MaxPkgChunk {
		end := min(off+MaxPkgChunk, len(data))
		m := PkgPutMsg{Upload: id, Name: name, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:]), Offset: int64(off),
			Data: base64.StdEncoding.EncodeToString(data[off:end]), Last: end == len(data)}
		v, err := c.RawRequest(ctx, TPkgPut, fields(m))
		if err != nil {
			return "", err
		}
		if _, err := pkgRes(v); err != nil {
			return "", err
		}
	}
	return id, nil
}

// AnswerPackage answers a consent question the engine put to this display (pkg.ask).
func (l *Link) AnswerPackage(ask int, yes bool) {
	if l.Has(FeatPkg) {
		l.raw(TPkgAnswer, PkgAnswerMsg{Ask: ask, Yes: yes})
	}
}

func (l *Link) pkgClient(need head.Role, op string) (*wire.Client, error) {
	l.mu.Lock()
	c, agreed, role := l.c, l.agreed, l.info.Role
	l.mu.Unlock()
	have := head.Admin
	switch role {
	case wire.RoleViewer:
		have = head.Viewer
	case wire.RoleOperator:
		have = head.Operator
	}
	switch {
	case c == nil:
		return nil, errors.New("not connected to the engine")
	case !containsStr(agreed, FeatPkg):
		return nil, errors.New("the engine does not manage packages for attached displays (update it to a newer wpmu)")
	case have < need:
		return nil, errors.New(pkgForbidden(have, need, op))
	}
	return c, nil
}

func containsStr(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func pkgRes(v any) (PkgRes, error) {
	e, ok := v.(wire.Ext)
	if !ok || e.T != TPkgRes {
		return PkgRes{}, errors.New("the engine answered something else")
	}
	var m PkgResMsg
	if err := json.Unmarshal(e.Raw, &m); err != nil {
		return PkgRes{}, err
	}
	return m.PkgRes, nil
}

// pkgExt decodes pkg.ask, pkg.progress and pkg.changed for the sink.
func (l *Link) pkgExt(e wire.Ext) bool {
	switch e.T {
	case TPkgAsk:
		var m PkgAskMsg
		if json.Unmarshal(e.Raw, &m) == nil && m.Ask > 0 {
			l.deliver(head.Message{Class: head.Ephemeral, Session: m.Session, Payload: m.PkgAsk})
		}
	case TPkgProgress:
		var m PkgProgressMsg
		if json.Unmarshal(e.Raw, &m) == nil {
			l.deliver(head.Message{Class: head.Ephemeral, Session: m.Session, Payload: m.PkgProgress})
		}
	case TPkgChanged:
		var m PkgChangedMsg
		if json.Unmarshal(e.Raw, &m) == nil {
			l.deliver(head.Message{Class: head.Ephemeral, Session: m.Session, Payload: m.PkgChanged})
		}
	default:
		return false
	}
	return true
}
