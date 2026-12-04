// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"io"
	"reflect"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/gopher-lua/ast"
	"github.com/itsnotyoutoday/gopher-lua/parse"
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
func Load(L *glua.LState, r io.Reader, name string) (*glua.LFunction, error) {
	chunk, err := parse.Parse(r, name)
	if err != nil {
		return nil, &glua.ApiError{Type: glua.ApiErrorSyntax, Object: glua.LString(err.Error()), Cause: err}
	}
	padGenericFor(reflect.ValueOf(chunk))
	proto, err := glua.Compile(chunk, name)
	if err != nil {
		return nil, &glua.ApiError{Type: glua.ApiErrorSyntax, Object: glua.LString(err.Error()), Cause: err}
	}
	return L.NewFunctionFromProto(proto), nil
}

var (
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
