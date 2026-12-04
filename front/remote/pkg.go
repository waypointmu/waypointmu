// SPDX-License-Identifier: GPL-3.0-or-later

package remote

// pkg.go: the ext.head feature pkg: what a relay's own packages are, READ-ONLY for displays
// (docs/design/25 5.3, owner 2026-12-04). Packages and scripts of an attached world always run in
// the rendering client, installed into that computer's library (its own /package and Package
// Manager). A relay runs only packages installed on the relay itself, managed there (its own
// terminal, wpmu's /package typed on it). A display may read what a relay runs for a world
// (pkg.req list, info, library, grants, needs, scope, autoadd without changes, repo, repoicon;
// answered pkg.res, shown "Runs on <relay>: manage it there"); every operation that would change
// anything (install, enable, disable, reload, uninstall, update, activate, deactivate, order,
// suspend, resume, setting needs, revoke, settings, scope, autoadd, exclude), pkg.put and
// pkg.answer are refused with that message, whatever the display's link role. There is no way to
// push code or packages to a relay from a display. Every display hears pkg.changed when a world's
// packages on the relay change (library: true when its library did), so read-only views refresh.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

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

	// the library (25 5.3): reads, Session optional for library, scope, autoadd and Global needs
	PkgLibrary  = "library"  // the relay's library, with each entry's state in the session's world
	PkgNeeds    = "needs"    // Name's runtime needs override (the world's, or Global every world's)
	PkgGrants   = "grants"   // Name's grants in the world (every package's without Name)
	PkgSettings = "settings" // Name's settings in the world (Global: client-wide), secrets masked
	PkgScope    = "scope"    // Name's scope
	PkgAutoAdd  = "autoadd"  // Name's auto-add rule

	// changes, recognised only to be refused with RelayRefusal: a relay's packages are managed on
	// the relay (install, enable, disable, reload, uninstall and update above are refused too)
	PkgActivate   = "activate"
	PkgDeactivate = "deactivate"
	PkgOrder      = "order"
	PkgSuspend    = "suspend"
	PkgResume     = "resume"
	PkgRevoke     = "revoke"
	PkgExclude    = "exclude"
)

// PkgReadOnly reports whether an operation only reads; known is false for an unknown operation.
// The others would change a relay's packages and are refused (RelayRefusal).
func PkgReadOnly(q PkgReq) (readOnly, known bool) {
	switch q.Op {
	case PkgList, PkgInfo, PkgRepoOp, PkgRepoIcon, PkgLibrary, PkgGrants, PkgNeeds, PkgSettings, PkgScope, PkgAutoAdd:
		return true, true
	case PkgInstall, PkgEnable, PkgDisable, PkgReload, PkgUpdate, PkgOrder, PkgRevoke, PkgUninstall,
		PkgActivate, PkgDeactivate, PkgExclude, PkgSuspend, PkgResume:
		return false, true
	}
	return false, false
}

// pkgNeedsWorld reports whether a read names one world, so its Session must name one.
func pkgNeedsWorld(q PkgReq) bool {
	switch q.Op {
	case PkgLibrary, PkgScope, PkgAutoAdd:
		return false
	case PkgNeeds, PkgSettings:
		return !q.Global
	}
	return true
}

// RelayRefusal is the answer to a display that asks a relay to change its packages.
func RelayRefusal(relay string) string {
	if strings.TrimSpace(relay) == "" {
		relay = "the relay"
	}
	return "Runs on " + relay + ": manage it there"
}

// ErrRelayPackages is a refusal as an error (the head side, before anything is sent).
var ErrRelayPackages = errors.New(RelayRefusal(""))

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

	// Global: needs reads the override for every world, not the session's world's.
	Global bool `json:"global,omitempty"`
}

// PkgLibItem is a relay's library entry as a display lists it (read-only), with its state in the
// session's world.
type PkgLibItem struct {
	mpkg.LibraryItem
	Here    string `json:"here,omitempty"`    // its activation state in the session's world
	HereWhy string `json:"hereWhy,omitempty"` // why it waits or failed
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
	Needs   json.RawMessage   `json:"needs,omitempty"`   // needs: the override
	Grants  []string          `json:"grants,omitempty"`  // grants
	Rule    *mpkg.AutoAddRule `json:"rule,omitempty"`    // autoadd: the rule
	Scope   string            `json:"scope,omitempty"`   // scope: the scope

	Settings *mpkg.SettingsView `json:"settings,omitempty"` // settings: schema and values, secrets masked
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

// PkgCall is one read-only pkg.req from a display, as the engine's PkgHost serves it (on the loop).
type PkgCall struct {
	Head     head.ID
	HeadName string
	Req      PkgReq
	reply    func(PkgRes)
}

// PkgHost is an engine's package manager shown read-only to its displays. Every method and
// callback runs on the engine loop.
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
	// Relay is the engine's name as displays know it, for "Runs on <relay>: manage it there"
	// ("" the relay).
	Relay func() string
	// TempDir and Notice are no longer used: displays do not install on the engine (25 5.3).
	TempDir func() string
	Notice  func(world, text string)
}

func (h *PkgHost) relayName() string {
	if h != nil && h.Relay != nil {
		return h.Relay()
	}
	return ""
}

// Changed tells every display that world's packages on the engine changed (the engine's own
// /package calls it), so read-only views refresh.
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
	case PkgLibrary, PkgNeeds, PkgGrants, PkgSettings, PkgScope, PkgAutoAdd:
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

// handlePkg serves pkg.* frames from p (on p's reader goroutine): reads are served, everything
// else is refused (25 5.3: a relay's packages are managed on the relay).
func (s *Server) handlePkg(r *Head, p wire.Peer, t, reqID string, raw []byte) (bool, error) {
	switch t {
	case TPkgReq, TPkgPut, TPkgAnswer:
	default:
		return false, nil
	}
	if !r.Has(FeatPkg) || s.Pkg == nil {
		return true, unagreed(t)
	}
	refuse := wire.Errf(proto.ErrForbidden, RelayRefusal(s.Pkg.relayName()))
	if t != TPkgReq {
		return true, refuse
	}
	var m PkgReqMsg
	if json.Unmarshal(raw, &m) != nil || len(m.Session) > 256 || len(m.Name) > 256 || len(m.Arg) > 4096 {
		return true, bad(t)
	}
	readOnly, known := PkgReadOnly(m.PkgReq)
	if !known {
		return true, bad(t)
	}
	if !readOnly || m.Upload != "" {
		return true, refuse
	}
	if m.Session == "" && pkgNeedsWorld(m.PkgReq) {
		return true, bad(t)
	}
	call := &PkgCall{Head: r.id, HeadName: p.DeviceName(), Req: m.PkgReq}
	if s.Name != nil {
		call.HeadName = s.Name(p)
	}
	call.reply = func(res PkgRes) {
		p.Send(PkgResMsg{V: proto.Version, T: TPkgRes, ReqID: reqID, PkgRes: res})
	}
	s.Post(func() { s.Pkg.Serve(call) })
	return true, nil
}

// ---- the head side ----

// Package reads a relay's packages for one of its sessions (or its library) and waits for the
// answer. A request that would change them is refused here, before anything is sent: a relay's
// packages are managed on the relay (25 5.3). An answer with an error returns it as well.
func (l *Link) Package(ctx context.Context, req PkgReq) (PkgRes, error) {
	if ro, _ := PkgReadOnly(req); !ro || req.Upload != "" {
		return PkgRes{}, ErrRelayPackages
	}
	c, err := l.pkgClient()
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

// PackageUpload is refused: a display does not install packages on a relay (25 5.3).
func (l *Link) PackageUpload(context.Context, string, []byte) (string, error) {
	return "", ErrRelayPackages
}

// AnswerPackage does nothing: a relay puts no install questions to displays any more.
func (l *Link) AnswerPackage(int, bool) {}

func (l *Link) pkgClient() (*wire.Client, error) {
	l.mu.Lock()
	c, agreed := l.c, l.agreed
	l.mu.Unlock()
	switch {
	case c == nil:
		return nil, errors.New("not connected to the engine")
	case !containsStr(agreed, FeatPkg):
		return nil, errors.New("the engine does not show its packages to attached displays (update it to a newer wpmu)")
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
