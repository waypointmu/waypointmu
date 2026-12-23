// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// forms.go: the client side of wpmu.dialog.form (abi/form.go). The window draws the form (ui-common's
// FormDialog) from the "form" event and answers with activations on formTree: {id, event: "change" |
// "close", field, button, values}; the engine runs the script's onChange and answers with "form-update"
// events, and "form-close" when a script (or an unloading package) ends the form.

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/abi"
)

// formTree is the Activation.Tree of the window's answers from a form dialog.
const formTree = "wpmu-form"

const (
	maxFormsOpen   = 4                // at once, per package
	maxFormsPerMin = 30               // opened, per package
	formRateWindow = 60 * time.Second //
)

type openForm struct {
	key      string // owner + "\x00" + id
	owner    string
	id       string // the id the window knows it by
	userID   string // spec.id ("" when none)
	onChange func(map[string]any, string) map[string]any
	done     func(abi.FormResult)
	values   map[string]any
}

// formHost is abi.FormHost for the window.
type formHost struct {
	e     *Engine
	open  map[string]*openForm // by window id
	byKey map[string]*openForm // by owner and spec.id
	opens map[string][]time.Time
	seq   int
}

// Forms is the host's form dialogs (lang/lua FormDialogs and js.Options.Form).
func (e *Engine) Forms() abi.FormHost {
	if e.forms == nil {
		e.forms = &formHost{e: e, open: map[string]*openForm{}, byKey: map[string]*openForm{}, opens: map[string][]time.Time{}}
	}
	return e.forms
}

func (h *formHost) Open(o abi.FormOpen) error {
	owner := o.Owner
	if owner == "" {
		owner = "player"
	}
	userID, _ := o.Spec["id"].(string)
	if userID != "" {
		if _, dup := h.byKey[owner+"\x00"+userID]; dup {
			return abi.ErrFormOpen
		}
	}
	n := 0
	for _, f := range h.open {
		if f.owner == owner {
			n++
		}
	}
	if n >= maxFormsOpen {
		return fmt.Errorf("dialog.form: %s has %d dialogs open already", owner, n)
	}
	now := time.Now()
	recent := h.opens[owner][:0]
	for _, t := range h.opens[owner] {
		if now.Sub(t) < formRateWindow {
			recent = append(recent, t)
		}
	}
	if len(recent) >= maxFormsPerMin {
		return errors.New("dialog.form: too many dialogs opened too fast")
	}
	h.opens[owner] = append(recent, now)
	h.seq++
	f := &openForm{owner: owner, id: fmt.Sprintf("form-%d", h.seq), userID: userID, onChange: o.OnChange, done: o.Done, values: o.Values}
	f.key = owner + "\x00" + userID
	h.open[f.id] = f
	if userID != "" {
		h.byKey[f.key] = f
	}
	h.e.emitOnce("", "form", map[string]any{"id": f.id, "owner": owner, "world": o.World, "spec": o.Spec, "values": o.Values})
	return nil
}

func (h *formHost) find(owner, id string) *openForm {
	if owner == "" {
		owner = "player"
	}
	return h.byKey[owner+"\x00"+id]
}

func (h *formHost) Update(owner, id string, u map[string]any) error {
	f := h.find(owner, id)
	if f == nil {
		return fmt.Errorf("dialog.form: no open form %q", id)
	}
	h.send(f, u)
	return nil
}

func (h *formHost) send(f *openForm, u map[string]any) {
	if u == nil {
		return
	}
	out := map[string]any{"id": f.id}
	for _, k := range []string{"values", "errors", "fields", "message"} {
		if v, ok := u[k]; ok {
			out[k] = v
		}
	}
	if vs, ok := u["values"].(map[string]any); ok {
		for k, v := range vs {
			f.values[k] = v
		}
	}
	h.e.emitOnce("", "form-update", out)
}

func (h *formHost) Close(owner, id string) error {
	f := h.find(owner, id)
	if f == nil {
		return nil
	}
	h.e.emitOnce("", "form-close", map[string]any{"id": f.id})
	h.finish(f, abi.FormResult{Values: f.values, Cancelled: true})
	return nil
}

func (h *formHost) finish(f *openForm, r abi.FormResult) {
	if h.open[f.id] == nil {
		return
	}
	delete(h.open, f.id)
	if f.userID != "" {
		delete(h.byKey, f.key)
	}
	if r.Values == nil {
		r.Values = map[string]any{}
	}
	if f.done != nil {
		f.done(r)
	}
}

// formAnswer is an activation on formTree: the window changed a field, pressed a keepOpen button, or closed.
func (e *Engine) formAnswer(v any) {
	m, ok := v.(map[string]any)
	if !ok || e.forms == nil {
		return
	}
	id, _ := m["id"].(string)
	f := e.forms.open[id]
	if f == nil {
		return
	}
	vals, _ := m["values"].(map[string]any)
	if vals != nil {
		f.values = vals
	}
	switch m["event"] {
	case "change":
		field, _ := m["field"].(string)
		if f.onChange != nil {
			e.forms.send(f, f.onChange(f.values, field))
		}
	case "close":
		button, _ := m["button"].(string)
		cancelled, _ := m["cancelled"].(bool)
		e.forms.finish(f, abi.FormResult{Button: button, Values: f.values, Cancelled: cancelled})
	}
}

// OpenPackageManager asks the window to open the Package Manager on package id's page.
func (e *Engine) OpenPackageManager(id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("a package id expected")
	}
	e.emitOnce("", "dialog", map[string]any{"name": "packages", "args": id})
	return nil
}

// OpenPackageSettings pops up package id's settings form for the player (the remote control's
// open_dialog "package-settings://<id>", and the Package Manager): the same form as
// wpmu.pkg.settings.open, shown in the foreground world.
func (e *Engine) OpenPackageSettings(id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("a package id expected")
	}
	world := e.actWorld("")
	var err error
	_ = e.Do(func() {
		ps, ok := e.pkgManager().PackageSettings(world, "pkg:"+id)
		if !ok || ps == nil {
			err = errors.New(id + " is not in the package library")
			return
		}
		var o abi.FormOpen
		if o, err = abi.PackageSettingsForm(id, ps, e.OpenPackageManager); err != nil {
			return
		}
		o.World, o.Owner = world, "player"
		if err = e.Forms().Open(o); errors.Is(err, abi.ErrFormOpen) {
			err = nil
		}
	})
	return err
}

// OpenPackageManager is for native Lua.
func (h luaHost) OpenPackageManager(id string) error { return h.e.OpenPackageManager(id) }

// Forms is for native Lua.
func (h luaHost) Forms() abi.FormHost { return h.e.Forms() }
