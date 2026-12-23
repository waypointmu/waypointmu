// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
)

// wpmu.dialog.form: the general form dialog (docs/guide/abi/dialog-form.md). A script describes a form
// (title, fields, buttons) and the client shows it as a modal dialog labelled with the package that
// asked; the call answers {button, values, cancelled} when it closes. With onChange the script hears
// each change while the dialog is open (live settings), may answer {values, errors, fields, message}
// to update it, and may close it from outside (dialog.form.close).

// FormOpen is one form to show.
type FormOpen struct {
	World, Owner string
	// Spec is the normalised form (NormalizeForm): title, description, fields, buttons.
	Spec map[string]any
	// Values are the initial values by field id.
	Values map[string]any
	// OnChange is called with the current values and the field (or keepOpen button) that changed; a
	// non-nil result updates the dialog (FormUpdate keys). nil: no live callback.
	OnChange func(values map[string]any, field string) map[string]any
	// Done is called once, when the dialog closes (by a button, Esc, close(), or its owner going away).
	Done func(FormResult)
}

// FormResult is how a form ended.
type FormResult struct {
	Button    string         `json:"button"`
	Values    map[string]any `json:"values"`
	Cancelled bool           `json:"cancelled"`
}

// FormHost is the client's form dialogs; nil in Hosts: not available.
type FormHost interface {
	// Open shows the form; an error is a refusal (too many open, too fast, no window).
	Open(o FormOpen) error
	// Update changes an open form of owner: keys values, errors (field -> message), fields (field ->
	// {label, hint, help, options, disabled, value}), message.
	Update(owner, id string, u map[string]any) error
	// Close ends an open form of owner as cancelled.
	Close(owner, id string) error
}

const (
	maxFormFields  = 60
	maxFormButtons = 8
	maxFormOptions = 200
)

var formKinds = map[string]bool{"text": true, "password": true, "number": true, "textarea": true, "check": true,
	"choice": true, "list": true, "color": true, "label": true, "separator": true, "button": true,
	"range": true, "preview": true, "section": true}

var formIDRe = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,60}$`)

func strOf(m map[string]any, k string, max int) (string, error) {
	v, ok := m[k]
	if !ok || v == nil {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s must be text", k)
	}
	if len(s) > max {
		return "", fmt.Errorf("%s is longer than %d", k, max)
	}
	return s, nil
}

// NormalizeForm checks a form spec and returns it in the form the window draws, with the initial
// values by field id. Buttons default to OK and Cancel.
func NormalizeForm(in map[string]any) (spec map[string]any, values map[string]any, err error) {
	if in == nil {
		return nil, nil, errors.New("dialog.form(spec): a spec {title, fields, buttons} expected")
	}
	title, err := strOf(in, "title", 200)
	if err != nil {
		return nil, nil, err
	}
	desc, err := strOf(in, "description", 4000)
	if err != nil {
		return nil, nil, err
	}
	rawFields, _ := in["fields"].([]any)
	if in["fields"] != nil && rawFields == nil {
		return nil, nil, errors.New("fields must be a list")
	}
	if len(rawFields) > maxFormFields {
		return nil, nil, fmt.Errorf("at most %d fields", maxFormFields)
	}
	values = map[string]any{}
	seen := map[string]bool{}
	fields := make([]any, 0, len(rawFields))
	for i, rf := range rawFields {
		f, ok := rf.(map[string]any)
		if !ok {
			return nil, nil, fmt.Errorf("field %d: an object expected", i+1)
		}
		kind, _ := f["kind"].(string)
		if kind == "" {
			kind = "text"
		}
		if !formKinds[kind] {
			return nil, nil, fmt.Errorf("field %d: kind %q is none of text, password, number, textarea, check, choice, list, color, range, preview, section, label, separator, button", i+1, kind)
		}
		id, _ := f["id"].(string)
		if kind != "label" && kind != "separator" && kind != "section" || id != "" {
			if !formIDRe.MatchString(id) {
				return nil, nil, fmt.Errorf("field %d: id must be 1 to 60 letters, digits or _.:-", i+1)
			}
			if seen[id] {
				return nil, nil, fmt.Errorf("field %d: id %q is used twice", i+1, id)
			}
			seen[id] = true
		}
		out := map[string]any{"kind": kind}
		if id != "" {
			out["id"] = id
		}
		for _, k := range []string{"label", "hint", "help", "pattern", "patternMessage"} {
			lim := 400
			if k == "help" || k == "hint" {
				lim = 1000
			}
			if k == "pattern" {
				lim = 200
			}
			s, err := strOf(f, k, lim)
			if err != nil {
				return nil, nil, fmt.Errorf("field %q: %v", id, err)
			}
			if s != "" {
				out[k] = s
			}
		}
		if p, _ := out["pattern"].(string); p != "" {
			if _, err := regexp.Compile(p); err != nil {
				return nil, nil, fmt.Errorf("field %q: pattern: %v", id, err)
			}
		}
		for _, k := range []string{"required", "disabled"} {
			if b, ok := f[k].(bool); ok && b {
				out[k] = true
			}
		}
		for _, k := range []string{"min", "max"} {
			if n, ok := f[k].(float64); ok && n == n {
				out[k] = n
			} else if f[k] != nil {
				return nil, nil, fmt.Errorf("field %q: %s must be a number", id, k)
			}
		}
		if kind == "range" {
			lo, ok1 := f["min"].(float64)
			hi, ok2 := f["max"].(float64)
			if !ok1 || !ok2 || !(lo < hi) {
				return nil, nil, fmt.Errorf("field %q: a range needs min and max, min below max", id)
			}
			step := 1.0
			if st, ok := f["step"].(float64); ok {
				if !(st > 0) {
					return nil, nil, fmt.Errorf("field %q: step must be above 0", id)
				}
				step = st
			}
			out["step"] = step
			if u, err := strOf(f, "unit", 8); err != nil {
				return nil, nil, fmt.Errorf("field %q: %v", id, err)
			} else if u != "" {
				out["unit"] = u
			}
			out["showValue"] = f["showValue"] != false
			if rm, ok := f["marks"].([]any); ok {
				if len(rm) > 12 {
					return nil, nil, fmt.Errorf("field %q: at most 12 marks", id)
				}
				marks := make([]any, 0, len(rm))
				for _, m := range rm {
					mm, _ := m.(map[string]any)
					mv, ok := mm["value"].(float64)
					if !ok || mv < lo || mv > hi {
						return nil, nil, fmt.Errorf("field %q: a mark {value, label} needs a value between min and max", id)
					}
					ml, _ := mm["label"].(string)
					marks = append(marks, map[string]any{"value": mv, "label": ml})
				}
				out["marks"] = marks
			}
		}
		if kind == "preview" {
			items, _ := f["items"].([]any)
			if len(items) > 40 {
				return nil, nil, fmt.Errorf("field %q: at most 40 preview items", id)
			}
			if items != nil {
				out["items"] = items
			}
			if h, ok := f["height"].(float64); ok {
				out["height"] = h
			}
			for _, k := range []string{"variant", "density"} {
				if v, err := strOf(f, k, 16); err != nil {
					return nil, nil, fmt.Errorf("field %q: %v", id, err)
				} else if v != "" {
					out[k] = v
				}
			}
			for _, k := range []string{"fill", "wrap"} {
				if b, ok := f[k].(bool); ok && b {
					out[k] = true
				}
			}
		}
		if kind == "choice" || kind == "list" {
			ro, _ := f["options"].([]any)
			if len(ro) == 0 || len(ro) > maxFormOptions {
				return nil, nil, fmt.Errorf("field %q: options: 1 to %d entries expected", id, maxFormOptions)
			}
			opts := make([]any, 0, len(ro))
			for _, o := range ro {
				switch x := o.(type) {
				case string:
					opts = append(opts, map[string]any{"value": x, "label": x})
				case map[string]any:
					v, ok := x["value"].(string)
					if !ok {
						return nil, nil, fmt.Errorf("field %q: an option {value, label} needs a text value", id)
					}
					l, _ := x["label"].(string)
					if l == "" {
						l = v
					}
					opts = append(opts, map[string]any{"value": v, "label": l})
				default:
					return nil, nil, fmt.Errorf("field %q: options are text or {value, label}", id)
				}
			}
			out["options"] = opts
		}
		if id != "" && kind != "label" && kind != "separator" && kind != "button" && kind != "preview" && kind != "section" {
			v := f["value"]
			switch kind {
			case "check":
				b, _ := v.(bool)
				v = b
			case "number":
				if n, ok := v.(float64); ok {
					v = n
				} else {
					v = nil
				}
			case "range":
				n, ok := v.(float64)
				if !ok {
					n = out["min"].(float64)
				}
				v = math.Max(out["min"].(float64), math.Min(out["max"].(float64), n))
			case "list":
				var l []any
				if a, ok := v.([]any); ok {
					for _, e := range a {
						if s, ok := e.(string); ok {
							l = append(l, s)
						}
					}
				}
				if l == nil {
					l = []any{}
				}
				v = l
			case "choice":
				s, _ := v.(string)
				if s == "" {
					s = out["options"].([]any)[0].(map[string]any)["value"].(string)
				}
				v = s
			default:
				s, _ := v.(string)
				v = s
			}
			values[id] = v
		}
		fields = append(fields, out)
	}
	rawButtons, _ := in["buttons"].([]any)
	if in["buttons"] != nil && rawButtons == nil {
		return nil, nil, errors.New("buttons must be a list")
	}
	if len(rawButtons) == 0 {
		rawButtons = []any{
			map[string]any{"id": "ok", "label": "OK", "default": true},
			map[string]any{"id": "cancel", "label": "Cancel", "cancel": true},
		}
	}
	if len(rawButtons) > maxFormButtons {
		return nil, nil, fmt.Errorf("at most %d buttons", maxFormButtons)
	}
	buttons := make([]any, 0, len(rawButtons))
	for i, rb := range rawButtons {
		b, ok := rb.(map[string]any)
		if !ok {
			return nil, nil, fmt.Errorf("button %d: an object {id, label} expected", i+1)
		}
		id, _ := b["id"].(string)
		if !formIDRe.MatchString(id) || seen["button:"+id] {
			return nil, nil, fmt.Errorf("button %d: a unique id of 1 to 60 letters, digits or _.:- expected", i+1)
		}
		seen["button:"+id] = true
		label, err := strOf(b, "label", 100)
		if err != nil {
			return nil, nil, fmt.Errorf("button %q: %v", id, err)
		}
		if label == "" {
			label = id
		}
		ob := map[string]any{"id": id, "label": label}
		for _, k := range []string{"default", "cancel", "keepOpen"} {
			if v, ok := b[k].(bool); ok && v {
				ob[k] = true
			}
		}
		buttons = append(buttons, ob)
	}
	pkgID, err := strOf(in, "package", 120)
	if err != nil {
		return nil, nil, err
	}
	spec = map[string]any{"title": title, "fields": fields, "buttons": buttons, "live": in["onChange"] != nil || in["live"] == true}
	if desc != "" {
		spec["description"] = desc
	}
	if pkgID != "" {
		spec["package"] = pkgID // the window shows the package's own title
	}
	if v, ok := in["values"].(map[string]any); ok { // initial values override the fields' own
		for k, x := range v {
			if _, known := values[k]; known {
				values[k] = x
			}
		}
	}
	return spec, values, nil
}

func formID(a Args, i int) (string, error) {
	id := a.Str(i)
	if !formIDRe.MatchString(id) {
		return "", errors.New("dialog.form: the form's id (spec.id) expected")
	}
	return id, nil
}

func init() {
	Register(
		&Entry{Path: "dialog.form", Kind: Async, Params: []Param{{Name: "spec", Type: "object"}}, Result: "object", Tier: Shaped, Shapes: []string{"options", "promise", "callback"},
			PermDoc: "none (the dialog is labelled with the package that asked; a few at once, a few a minute)",
			Doc:     "Shows a form dialog and answers {button, values, cancelled} when it closes. spec: {id?, title, description?, package?, fields: [{id, kind: text|password|number|textarea|check|choice|list|color|range|preview|section|label|separator|button, label, hint, help, value, options, min, max, pattern, patternMessage, required, disabled}], buttons: [{id, label, default?, cancel?, keepOpen?}], values?, onChange?(values, fieldId)}. onChange runs while the dialog is open (also for a keepOpen button) and may return {values, errors, fields, message} to update it.",
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				h := c.Hosts().Form
				if h == nil || c.Front() == "tui" {
					done(nil, errors.New("dialog.form is not available in this client"))
					return
				}
				in, _ := a.at(0).(map[string]any)
				spec, values, err := NormalizeForm(in)
				if err != nil {
					done(nil, err)
					return
				}
				o := FormOpen{World: c.World(), Owner: strings.TrimPrefix(c.Owner(), "pkg:"), Spec: spec, Values: values}
				if id, _ := in["id"].(string); id != "" {
					if !formIDRe.MatchString(id) {
						done(nil, errors.New("dialog.form: spec.id must be 1 to 60 letters, digits or _.:-"))
						return
					}
					spec["id"] = id
				}
				if fn, ok := in["onChange"].(Func); ok {
					o.OnChange = func(vals map[string]any, field string) map[string]any {
						if !c.Active() {
							return nil
						}
						r, err := fn.Call(vals, field)
						if err != nil {
							return map[string]any{"message": err.Error()}
						}
						m, _ := r.(map[string]any)
						return m
					}
				}
				o.Done = func(r FormResult) {
					if !c.Active() {
						return
					}
					done(map[string]any{"button": r.Button, "values": r.Values, "cancelled": r.Cancelled}, nil)
				}
				if err := h.Open(o); err != nil {
					done(nil, err)
					return
				}
				c.OnClose(func() { _ = h.Close(o.Owner, formKey(spec)) })
			}},
		&Entry{Path: "dialog.form.update", Kind: Sync, Params: []Param{{Name: "id", Type: "string"}, {Name: "patch", Type: "object"}}, Result: "", Effects: true,
			PermDoc: "none (a package's own forms)",
			Doc:     "Updates an open form of this package, named by its spec.id: patch {values: {field: value}, errors: {field: message}, fields: {field: {label, hint, help, options, disabled}}, message}.",
			Handler: func(c Ctx, a Args) (any, error) {
				id, err := formID(a, 0)
				if err != nil {
					return nil, err
				}
				h := c.Hosts().Form
				if h == nil {
					return nil, errors.New("dialog.form is not available in this client")
				}
				p, _ := a.at(1).(map[string]any)
				return nil, h.Update(strings.TrimPrefix(c.Owner(), "pkg:"), id, p)
			}},
		&Entry{Path: "dialog.form.close", Kind: Sync, Params: []Param{{Name: "id", Type: "string"}}, Result: "", Effects: true,
			PermDoc: "none (a package's own forms)",
			Doc:     "Closes an open form of this package, named by its spec.id; its call answers as cancelled.",
			Handler: func(c Ctx, a Args) (any, error) {
				id, err := formID(a, 0)
				if err != nil {
					return nil, err
				}
				h := c.Hosts().Form
				if h == nil {
					return nil, errors.New("dialog.form is not available in this client")
				}
				return nil, h.Close(strings.TrimPrefix(c.Owner(), "pkg:"), id)
			}},
	)
}

// formKey is the id a form is known by to its owner: spec.id, or "" (such a form cannot be updated or closed by id).
func formKey(spec map[string]any) string {
	id, _ := spec["id"].(string)
	return id
}
