package ir

import (
	"testing"

	"karsis/sema"
	"karsis/syntax"
)

func TestR8CrossPackageAsyncPropagation(t *testing.T) {
	// Imported package A exposes an async function, async method, and async ctor.
	fiAsync := &sema.FuncInstance{Name: "depAsyncFn", CName: "a_depAsyncFn"}
	siAsync := &sema.StructInstance{Type: &sema.Type{Kind: sema.Struct, Name: "Dep"}, CName: "a_Dep"}
	miAsync := &sema.MethodInstance{Name: "run", CName: "a_Dep_run"}
	siAsyncCtor := &sema.StructInstance{Type: &sema.Type{Kind: sema.Struct, Name: "DepCtor"}, CName: "a_DepCtor"}

	depProg := &Program{
		PkgName: "a",
		Funcs: []*Func{
			{Name: "depAsyncFn", Symbol: "a_depAsyncFn", Kind: FuncFree, IsAsync: true, Raw: fiAsync},
		},
		Methods: []*Func{
			{Name: "run", Symbol: "a_Dep_run", Kind: FuncMethod, Owner: siAsync, IsAsync: true, RawMethod: miAsync},
		},
		Ctors: []*Func{
			{Name: "DepCtor", Symbol: "a_DepCtor_ctor", Kind: FuncCtor, Owner: siAsyncCtor, IsAsync: true},
		},
	}

	makeCaller := func(name string, target *sema.CallTarget) (*sema.FuncInstance, *sema.CheckedProgram) {
		callExpr := &syntax.CallExpr{}
		retStmt := &syntax.ReturnStmt{Values: []syntax.Expr{callExpr}}
		fi := &sema.FuncInstance{
			Name:  name,
			CName: "b_" + name,
			Decl: &syntax.FuncDecl{
				Body: syntax.FnBlock{Stmts: []syntax.Stmt{retStmt}},
			},
		}
		checked := &sema.CheckedProgram{
			PkgName:     "b",
			Funcs:       []*sema.FuncInstance{fi},
			CallTargets: map[*syntax.CallExpr]*sema.CallTarget{callExpr: target},
		}
		return fi, checked
	}

	cases := []struct {
		name   string
		target *sema.CallTarget
	}{
		{"func", &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: fiAsync}},
		{"method", &sema.CallTarget{Kind: sema.CallMethod, MethodInst: miAsync}},
		{"ctor", &sema.CallTarget{Kind: sema.CallCtor, StructInst: siAsyncCtor}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, checked := makeCaller("caller", tc.target)

			// Without deps, caller cannot see A's async flag.
			without := Lower(checked)
			if without.Funcs[0].IsAsync {
				t.Fatalf("expected caller.IsAsync=false without deps")
			}

			// With deps, caller must be marked IsAsync=true.
			with := Lower(checked, depProg)
			if !with.Funcs[0].IsAsync {
				t.Fatalf("expected caller.IsAsync=true when calling cross-package async %s", tc.name)
			}
		})
	}
}

func TestR8CrossPackageAsyncTransitivePropagation(t *testing.T) {
	fiAsync := &sema.FuncInstance{Name: "depAsyncFn", CName: "a_depAsyncFn"}
	depProg := &Program{
		PkgName: "a",
		Funcs: []*Func{
			{Name: "depAsyncFn", Symbol: "a_depAsyncFn", Kind: FuncFree, IsAsync: true, Raw: fiAsync},
		},
	}

	callDep := &syntax.CallExpr{}
	helper := &sema.FuncInstance{
		Name:  "helper",
		CName: "b_helper",
		Decl: &syntax.FuncDecl{
			Body: syntax.FnBlock{Stmts: []syntax.Stmt{&syntax.ExprStmt{Expr: callDep}}},
		},
	}
	callHelper := &syntax.CallExpr{}
	entry := &sema.FuncInstance{
		Name:  "entry",
		CName: "b_entry",
		Decl: &syntax.FuncDecl{
			Body: syntax.FnBlock{Stmts: []syntax.Stmt{&syntax.ExprStmt{Expr: callHelper}}},
		},
	}
	checked := &sema.CheckedProgram{
		PkgName: "b",
		Funcs:   []*sema.FuncInstance{entry, helper},
		CallTargets: map[*syntax.CallExpr]*sema.CallTarget{
			callDep:    {Kind: sema.CallUserFunc, FuncInst: fiAsync},
			callHelper: {Kind: sema.CallUserFunc, FuncInst: helper},
		},
	}

	out := Lower(checked, depProg)
	if !out.Funcs[1].IsAsync {
		t.Fatalf("expected helper.IsAsync=true")
	}
	if !out.Funcs[0].IsAsync {
		t.Fatalf("expected entry.IsAsync=true via transitive call to helper -> depAsyncFn")
	}
}
