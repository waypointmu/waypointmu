// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"bytes"
	"io"
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/gopher-lua/ast"
	"github.com/waypointmu/gopher-lua/parse"
	"github.com/waypointmu/waypointmu/pkg/stdlib"
)

// Load compiles a chunk like LState.Load, working around a gopher-lua v1.1.2 compiler fault: a
// generic for whose expression list is shorter than three (`for k, v in next, t do`) does not
// always clear the control variable, so the loop can start from a stale value and end at once
// (luassert's deepcompare and Mudlet code use that form). The fix pads the list with nil, as Lua
// itself does, before compiling. The function's environment is the state's current one, as with
// LState.Load; callers set fn.Env.
//
// It also coerces a numeric for's start, limit and step from numeric strings, as Lua 5.1's
// FORPREP does and gopher-lua's does not (Mudlet's speedwalk loops "for i = 1, count" with a
// count captured as a string): each non-constant one becomes (e + 0).
//
// A number literal too big for a double (1e999) is infinity, as in Lua 5.1 (gopher-lua reads NaN).
//
// And a multiple assignment whose right side reads a variable the left side assigns (a, b = b,
// a + b) is evaluated in full before anything is assigned, as Lua does: gopher-lua v1.1.2 assigns
// a local as soon as its value is computed, so "c, d = nil, c" leaves d nil. Such a statement
// becomes do local t1, t2 = <right side>; a, b = t1, t2 end.
func Load(L *glua.LState, r io.Reader, name string) (*glua.LFunction, error) {
	src, err := io.ReadAll(r)
	if err != nil {
		return nil, &glua.ApiError{Type: glua.ApiErrorSyntax, Object: glua.LString(err.Error()), Cause: err}
	}
	sources.put(L, name, src) // the debugger's Sources (debug.go)
	// The client's own cairn is compiled once. A prototype is read only: every environment gets a
	// function of its own from it, with its own upvalues and tables.
	module := strings.TrimPrefix(name, "@")
	built := false
	if stdlib.Is(module) {
		if own, ok := stdlib.Lua(module); ok && bytes.Equal(own, src) {
			built = true
			if p, ok := builtProtos.Load(module); ok {
				return L.NewFunctionFromProto(p.(*glua.FunctionProto)), nil
			}
		}
	}
	chunk, err := parse.Parse(bytes.NewReader(src), name)
	if err != nil {
		return nil, &glua.ApiError{Type: glua.ApiErrorSyntax, Object: glua.LString(err.Error()), Cause: err}
	}
	padGenericFor(reflect.ValueOf(chunk))
	proto, err := glua.Compile(chunk, name)
	if err != nil {
		return nil, &glua.ApiError{Type: glua.ApiErrorSyntax, Object: glua.LString(err.Error()), Cause: err}
	}
	if built {
		builtProtos.Store(module, proto)
	}
	return L.NewFunctionFromProto(proto), nil
}

// builtProtos are the compiled modules of the client's own cairn, by module name.
var builtProtos sync.Map

var (
	stmtSliceType  = reflect.TypeOf([]ast.Stmt(nil))
	genericForType = reflect.TypeOf(&ast.GenericForStmt{})
	numberForType  = reflect.TypeOf(&ast.NumberForStmt{})
)

func coerce(e ast.Expr) ast.Expr {
	switch e.(type) {
	case nil, *ast.NumberExpr:
		return e
	}
	return &ast.ArithmeticOpExpr{Operator: "+", Lhs: e, Rhs: &ast.NumberExpr{Value: "0"}}
}

// padGenericFor walks the syntax tree and gives every generic for three expressions.
func padGenericFor(v reflect.Value) {
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			return
		}
		if v.Kind() == reflect.Interface && v.CanSet() {
			if ne, ok := v.Interface().(*ast.NumberExpr); ok && overflows(ne.Value) {
				// a literal too big for a double is infinity, as strtod reads it (gopher-lua
				// makes it NaN): 1/0
				one, zero := &ast.NumberExpr{Value: "1"}, &ast.NumberExpr{Value: "0"}
				div := &ast.ArithmeticOpExpr{Operator: "/", Lhs: one, Rhs: zero}
				div.SetLine(ne.Line())
				div.SetLastLine(ne.LastLine())
				v.Set(reflect.ValueOf(div))
				return
			}
		}
		if v.Type() == genericForType {
			st := v.Interface().(*ast.GenericForStmt)
			for len(st.Exprs) < 3 && !endsInMulti(st.Exprs) {
				st.Exprs = append(st.Exprs, &ast.NilExpr{})
			}
		}
		if v.Type() == numberForType {
			st := v.Interface().(*ast.NumberForStmt)
			st.Init, st.Limit, st.Step = coerce(st.Init), coerce(st.Limit), coerce(st.Step)
		}
		padGenericFor(v.Elem())
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			padGenericFor(v.Index(i))
		}
		if v.Type() == stmtSliceType {
			for i := 0; i < v.Len(); i++ {
				if st, ok := v.Index(i).Interface().(*ast.AssignStmt); ok && assignReadsTarget(st) {
					v.Index(i).Set(reflect.ValueOf(splitAssign(st)))
				}
			}
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				padGenericFor(v.Field(i))
			}
		}
	}
}

// endsInMulti reports whether the list ends in a call or ..., whose results fill the rest.
func endsInMulti(exprs []ast.Expr) bool {
	if len(exprs) == 0 {
		return false
	}
	switch exprs[len(exprs)-1].(type) {
	case *ast.FuncCallExpr, *ast.Comma3Expr:
		return true
	}
	return false
}

// assignReadsTarget: a multiple assignment where a name it assigns is read on the right side, or
// in another target's expression.
func assignReadsTarget(st *ast.AssignStmt) bool {
	if len(st.Lhs) < 2 {
		return false
	}
	names := map[string]bool{}
	for _, e := range st.Lhs {
		if id, ok := e.(*ast.IdentExpr); ok {
			names[id.Value] = true
		}
	}
	if len(names) == 0 {
		return false
	}
	found := false
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		if found {
			return
		}
		switch v.Kind() {
		case reflect.Interface, reflect.Pointer:
			if v.IsNil() {
				return
			}
			if id, ok := v.Interface().(*ast.IdentExpr); ok && names[id.Value] {
				found = true
				return
			}
			walk(v.Elem())
		case reflect.Slice:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		}
	}
	for _, e := range st.Rhs {
		walk(reflect.ValueOf(e))
	}
	for _, e := range st.Lhs {
		if _, ok := e.(*ast.IdentExpr); !ok {
			walk(reflect.ValueOf(e))
		}
	}
	return found
}

// splitAssign is do local t1, t2, ... = <rhs>; <lhs> = t1, t2, ... end (one temporary per target).
func splitAssign(st *ast.AssignStmt) ast.Stmt {
	temps := make([]string, len(st.Lhs))
	refs := make([]ast.Expr, len(st.Lhs))
	for i := range st.Lhs {
		temps[i] = "(assign " + strconv.Itoa(i+1) + ")" // not a name Lua code can spell
		id := &ast.IdentExpr{Value: temps[i]}
		id.SetLine(st.Line())
		id.SetLastLine(st.LastLine())
		refs[i] = id
	}
	local := &ast.LocalAssignStmt{Names: temps, Exprs: st.Rhs}
	assign := &ast.AssignStmt{Lhs: st.Lhs, Rhs: refs}
	do := &ast.DoBlockStmt{Stmts: []ast.Stmt{local, assign}}
	for _, s := range []ast.Stmt{local, assign, do} {
		s.SetLine(st.Line())
		s.SetLastLine(st.LastLine())
	}
	return do
}

// overflows: a decimal literal beyond the largest double.
func overflows(lit string) bool {
	if strings.ContainsAny(lit, "xX") {
		return false
	}
	f, err := strconv.ParseFloat(lit, 64)
	return err != nil && math.IsInf(f, 0)
}
