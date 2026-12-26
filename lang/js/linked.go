// SPDX-License-Identifier: GPL-3.0-or-later

package js

// Linked packages (gmcpkg part III 7.8): import from "@<id>" calls the running entry of a linked
// package, in its realm with its rights, and import from "@<id>/<path>" runs a copy of one of its
// modules in this realm, with this package's. Only data crosses a call.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// Linked is what a package's code reaches of the packages it is linked to (mpkg.Linked).
type Linked interface {
	Exports(id string) ([]string, error)
	Call(id, name string, args []any) (any, error)
	Module(id, path string) ([]byte, error)
}

const (
	linkRoot   = "_link/"   // the module that calls a linked package: _link/<id>
	linkedRoot = "_linked/" // a copy of one of its modules: _linked/<id>/<path>.js
)

func (r *Realm) linked() Linked {
	if r.std == nil {
		return nil
	}
	return r.std.Linked
}

func (r *Realm) normalizeLinked(name string) (string, error) {
	id, p, ok := gmcpkg.ParseLinkedName(name)
	switch {
	case !ok:
		return "", fmt.Errorf("js: %s: import %q: not a name of a linked package", r.id, name)
	case r.linked() == nil:
		return "", fmt.Errorf("js: %s: import %q: this package is linked to nothing", r.id, name)
	case p == "":
		return linkRoot + id, nil
	}
	return linkedRoot + id + "/" + p + ".js", nil
}

var identifier = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// loadLinked is the source of a module under linkRoot or linkedRoot.
func (r *Realm) loadLinked(name string) (string, error) {
	l := r.linked()
	if l == nil {
		return "", fmt.Errorf("js: %s: module %q not found in the package", r.id, name)
	}
	if rest, ok := strings.CutPrefix(name, linkedRoot); ok {
		parts := strings.SplitN(rest, "/", 4) // <kind>/<owner>/<package>/<path>
		if len(parts) < 4 {
			return "", fmt.Errorf("js: %s: module %q not found", r.id, name)
		}
		src, err := l.Module(strings.Join(parts[:3], "/"), strings.TrimSuffix(parts[3], ".js"))
		return string(src), err
	}
	id := strings.TrimPrefix(name, linkRoot)
	names, err := l.Exports(id)
	if err != nil {
		return "", fmt.Errorf("js: %s: import %q: %w", r.id, "@"+id, err)
	}
	var b strings.Builder
	b.WriteString(`const call = (n) => (...a) => {
  const r = globalThis.__wpmu_linked(` + quote(id) + `, n, JSON.stringify(a, (k, v) => {
    if (typeof v === "function") throw new TypeError("only data passes between packages");
    return v;
  }));
  return r === "" ? undefined : JSON.parse(r);
};
const all = Object.create(null);
`)
	for i, n := range names {
		if n == "start" {
			continue
		}
		fmt.Fprintf(&b, "const f%d = call(%s); all[%s] = f%d;\n", i, quote(n), quote(n), i)
		if identifier.MatchString(n) && n != "default" {
			fmt.Fprintf(&b, "export { f%d as %s };\n", i, n)
		}
	}
	b.WriteString("export default Object.freeze(all);\n")
	return b.String(), nil
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// installLinked registers what the modules under linkRoot call. The host checks the link at every
// call, so calling it by hand reaches no more.
func (r *Realm) installLinked() error {
	return r.vm.Host("__wpmu_linked", func(in []any) (any, error) {
		l := r.linked()
		if l == nil || len(in) != 3 {
			return nil, errors.New("this package is linked to nothing")
		}
		id, _ := in[0].(string)
		name, _ := in[1].(string)
		raw, _ := in[2].(string)
		var args []any
		if err := json.Unmarshal([]byte(raw), &args); err != nil {
			return nil, err
		}
		v, err := l.Call(id, name, args)
		if err != nil {
			return nil, err
		}
		if v == nil {
			return "", nil
		}
		b, err := json.Marshal(v)
		return string(b), err
	})
}

var reDeclared = regexp.MustCompile(`(?m)\bexport\s+(?:async\s+)?(?:function\s*\*?|const|let|var|class)\s*([A-Za-z_$][A-Za-z0-9_$]*)`)

// ExportNames implements mpkg.LinkedExporter: the functions the entry module exports, without
// start.
func (t Target) ExportNames(_, id string) ([]string, error) {
	r := t.rt.realms[id]
	if r == nil || t.rt.loading[id] {
		return nil, mpkg.ErrNotRunning
	}
	if r.exportNames != nil {
		return slices.Clone(r.exportNames), nil
	}
	var declared []string
	for _, m := range reDeclared.FindAllStringSubmatch(r.files[r.entry], -1) {
		declared = append(declared, m[1])
	}
	b, err := json.Marshal(append([]string{}, declared...))
	if err != nil {
		return nil, err
	}
	out := "[]"
	if err := r.call(callHandler, "exports", func() error {
		v, err := r.vm.Call("__wpmu_names", string(b))
		if s, ok := v.(string); ok {
			out = s
		}
		return err
	}); err != nil {
		return nil, err
	}
	var names []string
	if err := json.Unmarshal([]byte(out), &names); err != nil {
		return nil, err
	}
	slices.Sort(names)
	r.exportNames = slices.Compact(append([]string{}, names...)) // a module's exports do not change
	return slices.Clone(r.exportNames), nil
}

// CallLinkedExport implements mpkg.LinkedExporter.
func (t Target) CallLinkedExport(world, id, name string, args []any) (any, error) {
	names, err := t.ExportNames(world, id)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(names, name) {
		return nil, mpkg.ErrNoExport
	}
	return t.CallExport(world, id, name, args)
}
