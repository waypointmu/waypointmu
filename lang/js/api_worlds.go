// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.worlds: a client-level extension's view of the player's worlds and its own fields on them
// (needs ui:worlds, official only; a world package has none of it).
//
//	wpmu.worlds.list()                    -> [{name, id, group, connected, host, port, game}]
//	wpmu.worlds.get(name)                 -> {name, id, group, connected, host, port, game} | null
//	wpmu.worlds.fields.register(spec)     add a field to every world's connection dialog
//	wpmu.worlds.fields.unregister(id)
//	wpmu.worlds.getField(name, id)        the stored value of this package's field (null: unset)
//	wpmu.worlds.setField(name, id, value) store it (checked against the field's type)
//
// A field is {id, label, type: "select"|"text"|"toggle", options, help}. options may be a function,
// called with the name of the world being edited. options is a list of
// strings or {value, label}, or a function returning one, asked each time the dialog opens
// (select only). The value is kept with the world record under the key "<package id>.<id>" in the
// record's "ext" object (ext.<package>.<id>), so it survives export, import and renaming of
// worlds; a package reaches only its own keys. Text is up to 4096 characters, a toggle a boolean.
// A field is withdrawn when its package unloads.
//
// Events for such an extension (wpmu.events.on): "world.opened" (a world's session was made) and
// "world.connected" (its connection is up), each with {name}; both are raised by the host on the
// client's session ("").

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/waypointmu/waypointmu/perm"
)

// WorldRef is a world as wpmu.worlds shows it.
type WorldRef struct {
	Name      string `json:"name"`
	ID        string `json:"id"`
	Group     string `json:"group"`
	Connected bool   `json:"connected"`
	// Host and Port are where the world connects ("" and 0 when the host does not say). Game is
	// the identity of the game they name, "host:port" in lower case ("" without a host): two
	// worlds the player named differently for the same game share it. The host fills Host and
	// Port; the engine makes Game.
	Host string `json:"host"`
	Port int    `json:"port"`
	Game string `json:"game"`
}

// GameID is the identity of the game at host and port: "host:port", host in lower case without a
// trailing dot; "" when there is no host.
func GameID(host string, port int) string {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" {
		return ""
	}
	return host + ":" + strconv.Itoa(port)
}

// withGame is w with Game made from its Host and Port.
func (w WorldRef) withGame() WorldRef {
	w.Game = GameID(w.Host, w.Port)
	return w
}

// WorldsHost is the client's list of worlds with their extension fields (Options.Worlds). Calls
// come on the engine loop; the host must not call back into it.
type WorldsHost interface {
	Worlds() []WorldRef
	// WorldField is the stored value of key ("<package>.<field>") of a world; nil when unset.
	// An unknown world is an error.
	WorldField(world, key string) (any, error)
	// SetWorldField stores (nil removes) a value; the host persists it with the world.
	SetWorldField(world, key string, value any) error
}

// Limits of world fields.
const (
	MaxWorldFields   = 16
	maxFieldText     = 4096
	maxFieldOptions  = 200
	maxFieldLabelLen = 120
	maxFieldHelpLen  = 400
)

var fieldIDRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

type worldField struct {
	ID, Label, Type, Help string
	Options               []FieldOption
	OptionsCB             int // a function returning the options, else 0
}

// FieldOption is one choice of a select field.
type FieldOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// WorldField is a registered field as a client shows it.
type WorldField struct {
	Package string        `json:"package"` // the registering package's id
	Key     string        `json:"key"`     // "<package>.<id>": the key in the world's ext
	ID      string        `json:"id"`
	Label   string        `json:"label"`
	Type    string        `json:"type"`
	Help    string        `json:"help,omitempty"`
	Options []FieldOption `json:"options,omitempty"`
}

var worldsAPI = []APIEntry{
	{"worlds.list", Sync, nil},
	{"worlds.get", Sync, []string{"name"}},
	{"worlds.fields.register", Sync, []string{"spec"}},
	{"worlds.fields.unregister", Sync, []string{"id"}},
	{"worlds.getField", Sync, []string{"name", "id"}},
	{"worlds.setField", Sync, []string{"name", "id", "value"}},
}

// needWorlds checks that the realm is a client-level extension holding ui:worlds.
func (r *Realm) needWorlds() (WorldsHost, error) {
	if !r.clientLevel() {
		return nil, fmt.Errorf("%w: wpmu.worlds is for client-level extensions", errPermission)
	}
	if err := r.check(perm.UIWorlds); err != nil {
		return nil, err
	}
	h := r.rt.rs.o.Worlds
	if h == nil {
		return nil, errors.New("the world list is not available in this client")
	}
	return h, nil
}

// needWorldsPerm is needWorlds without the host (for subscribing to world events).
func (r *Realm) needWorldsPerm() (struct{}, error) {
	if !r.clientLevel() {
		return struct{}{}, fmt.Errorf("%w: world events are for client-level extensions", errPermission)
	}
	return struct{}{}, r.check(perm.UIWorlds)
}

// parseOptions reads a field's static options: strings or {value, label}.
func parseOptions(raw json.RawMessage) ([]FieldOption, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, errors.New("options: a list of strings or {value, label} expected")
	}
	if len(items) > maxFieldOptions {
		return nil, fmt.Errorf("options: up to %d", maxFieldOptions)
	}
	out := make([]FieldOption, 0, len(items))
	seen := map[string]bool{}
	for _, it := range items {
		var o FieldOption
		var s string
		if json.Unmarshal(it, &s) == nil {
			o = FieldOption{Value: s, Label: s}
		} else if err := json.Unmarshal(it, &o); err != nil {
			return nil, errors.New("options: a list of strings or {value, label} expected")
		}
		if o.Label == "" {
			o.Label = o.Value
		}
		if len(o.Value) > 256 || len(o.Label) > maxFieldLabelLen || seen[o.Value] || strings.ContainsFunc(o.Value+o.Label, unicode.IsControl) {
			return nil, errors.New("options: values up to 256 characters, distinct, no control characters")
		}
		seen[o.Value] = true
		out = append(out, o)
	}
	return out, nil
}

// WorldFields returns every field the loaded client-level extensions registered, options
// resolved now (a function is called on the loop). Call it on the engine loop.
func (rs *Runtimes) WorldFields() []WorldField { return rs.WorldFieldsFor("") }

// WorldFieldsFor is WorldFields for the world being edited: an options function is called with its
// name ("" for a world not saved yet). Loop only.
func (rs *Runtimes) WorldFieldsFor(world string) []WorldField {
	rt := rs.worlds[""]
	if rt == nil {
		return nil
	}
	ids := make([]string, 0, len(rt.realms))
	for id := range rt.realms {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []WorldField
	for _, id := range ids {
		r := rt.realms[id]
		if r.closed || r.off {
			continue
		}
		fids := make([]string, 0, len(r.worldFields))
		for f := range r.worldFields {
			fids = append(fids, f)
		}
		sort.Strings(fids)
		for _, fid := range fids {
			f := r.worldFields[fid]
			wf := WorldField{Package: r.id, Key: r.id + "." + f.ID, ID: f.ID, Label: f.Label, Type: f.Type, Help: f.Help, Options: f.Options}
			if f.OptionsCB != 0 {
				if res, err := r.fire(callHandler, "world field options "+f.ID, f.OptionsCB, world); err == nil {
					if opts, err := parseOptions(json.RawMessage(res)); err == nil {
						wf.Options = opts
					} else {
						rs.logf("warn", r.id, "world field %s: %v", f.ID, err)
					}
				}
			}
			out = append(out, wf)
		}
	}
	return out
}

func (r *Realm) fieldOf(a args) (*worldField, string, error) {
	f := r.worldFields[a.str(1)]
	if f == nil {
		return nil, "", fmt.Errorf("worlds: this package registered no field %q", a.str(1))
	}
	return f, r.id + "." + f.ID, nil
}

func init() {
	API = append(API, worldsAPI...)
	syncFns["worlds.list"] = func(r *Realm, _ args) (any, error) {
		h, err := r.needWorlds()
		if err != nil {
			return nil, err
		}
		ws := h.Worlds()
		if ws == nil {
			ws = []WorldRef{}
		}
		for i := range ws {
			ws[i] = ws[i].withGame()
		}
		return ws, nil
	}
	syncFns["worlds.get"] = func(r *Realm, a args) (any, error) {
		h, err := r.needWorlds()
		if err != nil {
			return nil, err
		}
		for _, w := range h.Worlds() {
			if strings.EqualFold(w.Name, a.str(0)) {
				return w.withGame(), nil
			}
		}
		return nil, nil
	}
	syncFns["worlds.fields.register"] = func(r *Realm, a args) (any, error) {
		if _, err := r.needWorlds(); err != nil {
			return nil, err
		}
		var in struct {
			ID, Label, Type, Help string
			Options               json.RawMessage `json:"options"`
		}
		if len(a) < 1 || json.Unmarshal(a[0], &in) != nil {
			return nil, errors.New("fields.register: {id, label, type, options?, help?} expected")
		}
		f := &worldField{ID: in.ID, Label: in.Label, Type: in.Type, Help: in.Help}
		switch {
		case !fieldIDRe.MatchString(f.ID):
			return nil, errors.New("fields.register: id: lower-case letters, digits, - and _, up to 32, starting with a letter")
		case f.Label == "" || len(f.Label) > maxFieldLabelLen || len(f.Help) > maxFieldHelpLen:
			return nil, errors.New("fields.register: label required (up to 120 characters), help up to 400")
		case f.Type != "select" && f.Type != "text" && f.Type != "toggle":
			return nil, errors.New("fields.register: type: select, text or toggle")
		}
		if f.Type == "select" && len(in.Options) > 0 && string(in.Options) != "null" {
			var cb struct {
				CB int `json:"$cb"`
			}
			if json.Unmarshal(in.Options, &cb) == nil && cb.CB != 0 {
				f.OptionsCB = cb.CB
			} else {
				opts, err := parseOptions(in.Options)
				if err != nil {
					return nil, fmt.Errorf("fields.register: %w", err)
				}
				f.Options = opts
			}
		} else if f.Type == "select" {
			return nil, errors.New("fields.register: a select needs options")
		}
		if r.worldFields == nil {
			r.worldFields = map[string]*worldField{}
		}
		if _, replace := r.worldFields[f.ID]; !replace && len(r.worldFields) >= MaxWorldFields {
			return nil, fmt.Errorf("fields.register: a package may add %d fields", MaxWorldFields)
		}
		r.worldFields[f.ID] = f
		return nil, nil
	}
	syncFns["worlds.fields.unregister"] = func(r *Realm, a args) (any, error) {
		if _, err := r.needWorlds(); err != nil {
			return nil, err
		}
		delete(r.worldFields, a.str(0))
		return nil, nil
	}
	syncFns["worlds.getField"] = func(r *Realm, a args) (any, error) {
		h, err := r.needWorlds()
		if err != nil {
			return nil, err
		}
		_, key, err := r.fieldOf(args{a[0], a[1]})
		if err != nil {
			return nil, err
		}
		return h.WorldField(a.str(0), key)
	}
	syncFns["worlds.setField"] = func(r *Realm, a args) (any, error) {
		h, err := r.needWorlds()
		if err != nil {
			return nil, err
		}
		f, key, err := r.fieldOf(a)
		if err != nil {
			return nil, err
		}
		var v any
		if len(a) > 2 {
			_ = json.Unmarshal(a[2], &v)
		}
		switch x := v.(type) {
		case nil:
		case string:
			if f.Type == "toggle" || len(x) > maxFieldText || strings.ContainsRune(x, 0) {
				return nil, errors.New("setField: a text of up to 4096 characters for a select or text field")
			}
			if f.Type == "select" && f.OptionsCB == 0 {
				ok := false
				for _, o := range f.Options {
					ok = ok || o.Value == x
				}
				if !ok && x != "" {
					return nil, fmt.Errorf("setField: %q is not one of the field's options", x)
				}
			}
		case bool:
			if f.Type != "toggle" {
				return nil, errors.New("setField: this field takes text")
			}
		default:
			return nil, errors.New("setField: a string, a boolean or null expected")
		}
		return nil, h.SetWorldField(a.str(0), key, v)
	}
}
