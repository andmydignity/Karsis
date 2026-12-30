package ir

import (
	"testing"

	"karsis/sema"
)

func TestR6PropagateAsyncViaCallCtor(t *testing.T) {
	asyncStruct := &sema.StructInstance{
		Type: &sema.Type{Kind: sema.Struct, Name: "AsyncBox"},
	}
	syncStruct := &sema.StructInstance{
		Type: &sema.Type{Kind: sema.Struct, Name: "SyncBox"},
	}
	asyncCtor := &Func{
		Name:  "AsyncBox",
		Kind:  FuncCtor,
		Owner: asyncStruct,
		Body:  []Stmt{&ForRangeStmt{RangeKind: RangeStream}},
	}
	syncCtor := &Func{
		Name:  "SyncBox",
		Kind:  FuncCtor,
		Owner: syncStruct,
	}

	callerAsync := &Func{
		Name: "makeAsync",
		Kind: FuncFree,
		Body: []Stmt{
			&ExprStmt{
				Expr: &CallExpr{
					Target: &sema.CallTarget{
						Kind:       sema.CallCtor,
						StructInst: asyncStruct,
					},
				},
			},
		},
	}
	callerSync := &Func{
		Name: "makeSync",
		Kind: FuncFree,
		Body: []Stmt{
			&ExprStmt{
				Expr: &CallExpr{
					Target: &sema.CallTarget{
						Kind:       sema.CallCtor,
						StructInst: syncStruct,
					},
				},
			},
		},
	}

	l := &lowerer{
		out: &Program{
			Funcs: []*Func{callerAsync, callerSync},
			Ctors: []*Func{asyncCtor, syncCtor},
		},
		fnMap:     map[*sema.FuncInstance]*Func{},
		methodMap: map[*sema.MethodInstance]*Func{},
		ctorMap: map[*sema.StructInstance]*Func{
			asyncStruct: asyncCtor,
			syncStruct:  syncCtor,
		},
	}
	l.propagateAsync()

	if !asyncCtor.IsAsync {
		t.Fatalf("expected asyncCtor to be marked IsAsync")
	}
	if !callerAsync.IsAsync {
		t.Fatalf("expected caller of async constructor to be marked IsAsync")
	}
	if syncCtor.IsAsync {
		t.Fatalf("expected syncCtor to remain IsAsync=false")
	}
	if callerSync.IsAsync {
		t.Fatalf("expected caller of sync constructor to remain IsAsync=false")
	}
}
