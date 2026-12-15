// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs && wpmu_qjs_modernc

package js

import (
	"errors"
	"strconv"

	lib "modernc.org/libquickjs"
	"modernc.org/quickjs"
)

// Available reports whether this build runs JavaScript.
const Available = true

type qjsEngine struct{}

func defaultEngine() engine { return qjsEngine{} }

func (qjsEngine) bytecode() bool { return true }

func (qjsEngine) newVM() (vm, error) {
	m, err := quickjs.NewVM()
	if err != nil {
		return nil, err
	}
	return &qjsVM{m: m}, nil
}

// fingerprint names everything that decides whether bytecode can be loaded: the Go module and
// its version, the QuickJS C version, the bytecode format number, the Client API version, and the
// build options (docs/design/09-cmcp-0.3.md, "Cache file header").
func (qjsEngine) fingerprint() Fingerprint {
	return Fingerprint{
		Engine:        "modernc.org/quickjs",
		EngineVersion: moduleVersion("modernc.org/quickjs"),
		CVersion:      lib.MCONFIG_VERSION,
		BCVersion:     strconv.Itoa(lib.MBC_VERSION),
		Build:         "std",
	}
}

type qjsVM struct {
	m     *quickjs.VM
	limit int64
}

func (v *qjsVM) SetMemoryLimit(n int64) {
	if n > 0 {
		v.limit = n
		v.m.SetMemoryLimit(uintptr(n))
	}
}

// errOutOfMemory is reported when a runtime hit its memory limit. When QuickJS cannot even
// allocate its "out of memory" error it throws null instead; under a memory limit that null is
// the limit being hit, so it is reported as such rather than as "null".
var errOutOfMemory = errors.New("out of memory")

func (v *qjsVM) oom(err error) error {
	if err != nil && v.limit > 0 && err.Error() == "null" {
		return errOutOfMemory
	}
	return err
}

func (v *qjsVM) Interrupt() { v.m.Interrupt() }

func (v *qjsVM) Host(name string, fn func(args []any) (any, error)) error {
	return v.m.RegisterHostFunc(name, quickjs.HostFunc(fn))
}

func (v *qjsVM) Compile(src, name string) ([]byte, error) {
	_ = name // modernc compiles under "<eval>"; the binding prefixes errors with the package
	return v.m.Compile(src, quickjs.EvalModule)
}

func (v *qjsVM) RunModule(bc []byte) error {
	r, err := v.m.EvalBytecodeValue(bc)
	if err != nil {
		return v.oom(err)
	}
	r.Free()
	return nil
}

func (v *qjsVM) Eval(src string) error {
	_, err := v.m.Eval(src, quickjs.EvalGlobal)
	return v.oom(err)
}

func (v *qjsVM) Call(fn string, args ...any) (any, error) {
	r, err := v.m.Call(fn, args...)
	if _, ok := r.(quickjs.Undefined); ok {
		r = nil
	}
	return r, v.oom(err)
}

func (v *qjsVM) Jobs() error {
	_, err := v.m.ExecutePendingJobs()
	return v.oom(err)
}

func (v *qjsVM) Loader(normalize func(base, name string) (string, error), load func(name string) (string, error)) {
	v.m.SetModuleLoader(
		func(_ *quickjs.VM, name string) (string, error) { return load(name) },
		func(_ *quickjs.VM, base, name string) (string, error) { return normalize(base, name) })
}

func (v *qjsVM) Close() error {
	if v.m == nil {
		return errors.New("js: vm closed twice")
	}
	err := v.m.Close()
	v.m = nil
	return err
}
