package ir

import (
	"math/big"
	"testing"

	"karsis/sema"
	"karsis/syntax"
)

func TestR5TypeParamShadowedInConstIntAndLowerExpr(t *testing.T) {
	id := &syntax.IdentExpr{Name: "N"}
	typeEnv := map[string]sema.GenArg{
		"N": {HasInt: true, IntVal: big.NewInt(42)},
	}

	// Shadowed by local variable in l.varTypes.
	lVar := &lowerer{
		prog:     &sema.CheckedProgram{},
		typeEnv:  typeEnv,
		varTypes: map[string]*sema.Type{"N": sema.TI64},
	}
	if _, ok := lVar.constInt(id); ok {
		t.Fatalf("expected constInt not to substitute shadowed local N")
	}
	if _, isLit := lVar.lowerExpr(id).(*LitExpr); isLit {
		t.Fatalf("expected lowerExpr not to substitute shadowed local N with LitExpr")
	}

	// Shadowed by global in l.prog.GlobalsByName.
	lGlob := &lowerer{
		prog: &sema.CheckedProgram{
			GlobalsByName: map[string]*sema.GlobalInstance{"N": {}},
		},
		typeEnv: typeEnv,
	}
	if _, ok := lGlob.constInt(id); ok {
		t.Fatalf("expected constInt not to substitute shadowed global N")
	}
	if _, isLit := lGlob.lowerExpr(id).(*LitExpr); isLit {
		t.Fatalf("expected lowerExpr not to substitute shadowed global N with LitExpr")
	}

	// Unshadowed generic const parameter still substitutes.
	lFree := &lowerer{
		prog:    &sema.CheckedProgram{},
		typeEnv: typeEnv,
	}
	v, ok := lFree.constInt(id)
	if !ok || v.Cmp(big.NewInt(42)) != 0 {
		t.Fatalf("expected unshadowed constInt(N) = 42, got (%v, %v)", v, ok)
	}
	lit, ok := lFree.lowerExpr(id).(*LitExpr)
	if !ok || lit.Kind != LitInt || lit.Lexeme != "42" {
		t.Fatalf("expected unshadowed lowerExpr(N) to be LitInt(42), got %#v", lFree.lowerExpr(id))
	}
}

func TestR5DCETraversesContracts(t *testing.T) {
	helperInst := &sema.FuncInstance{Name: "checkHelper"}
	deadInst := &sema.FuncInstance{Name: "deadHelper"}

	mainFn := &Func{
		Name: "main",
		Contracts: []ContractClause{
			{
				Kind: ContractRequire,
				Predicates: []Expr{
					&CallExpr{
						Target: &sema.CallTarget{
							Kind:     sema.CallUserFunc,
							FuncInst: helperInst,
						},
					},
				},
			},
		},
	}
	helperFn := &Func{Name: "checkHelper", Raw: helperInst}
	deadFn := &Func{Name: "deadHelper", Raw: deadInst}

	p := &Program{Funcs: []*Func{mainFn, helperFn, deadFn}}
	p.EliminateDeadCode()

	if len(p.Funcs) != 2 {
		t.Fatalf("expected 2 live funcs (main + checkHelper), got %d", len(p.Funcs))
	}
	if p.Funcs[0] != mainFn || p.Funcs[1] != helperFn {
		t.Fatalf("expected [main, checkHelper], got [%s, %s]", p.Funcs[0].Name, p.Funcs[1].Name)
	}
}

func TestR5PropagateAsyncIncludesCtors(t *testing.T) {
	asyncInst := &sema.FuncInstance{Name: "fetch"}
	asyncFn := &Func{Name: "fetch", IsAsync: true, Raw: asyncInst}

	ctorStream := &Func{
		Name: "StreamBox",
		Kind: FuncCtor,
		Body: []Stmt{&ForRangeStmt{RangeKind: RangeStream}},
	}
	ctorCallsAsync := &Func{
		Name: "AsyncBox",
		Kind: FuncCtor,
		Body: []Stmt{
			&ExprStmt{
				Expr: &CallExpr{
					Target: &sema.CallTarget{
						Kind:     sema.CallUserFunc,
						FuncInst: asyncInst,
					},
				},
			},
		},
	}
	ctorSync := &Func{
		Name: "SyncBox",
		Kind: FuncCtor,
	}

	l := &lowerer{
		out: &Program{
			Funcs: []*Func{asyncFn},
			Ctors: []*Func{ctorStream, ctorCallsAsync, ctorSync},
		},
		fnMap:     map[*sema.FuncInstance]*Func{asyncInst: asyncFn},
		methodMap: map[*sema.MethodInstance]*Func{},
	}
	l.propagateAsync()

	if !ctorStream.IsAsync {
		t.Fatalf("expected constructor with RangeStream to be marked IsAsync")
	}
	if !ctorCallsAsync.IsAsync {
		t.Fatalf("expected constructor calling async func to be marked IsAsync")
	}
	if ctorSync.IsAsync {
		t.Fatalf("expected sync constructor to remain IsAsync=false")
	}
}

func TestR5MethodRebindingImportedAndNonIdentReceiver(t *testing.T) {
	origOwner := &sema.StructInstance{
		Type: &sema.Type{Kind: sema.Struct, Name: "Orig"},
	}
	origMethod := &sema.MethodInstance{Name: "run", Owner: origOwner}

	impType := &sema.Type{Kind: sema.Struct, Name: "ImpImpl", PkgPath: "ext/pkg"}
	impMethod := &sema.MethodInstance{Name: "run"}
	impOwner := &sema.StructInstance{
		Type:    impType,
		Methods: []*sema.MethodInstance{impMethod},
	}
	impMethod.Owner = impOwner

	recvExpr := &syntax.IndexExpr{}
	memberExpr := &syntax.MemberExpr{Target: recvExpr, Name: "run"}
	callExpr := &syntax.CallExpr{Callee: memberExpr}

	sharedTarget := &sema.CallTarget{
		Kind:       sema.CallMethod,
		MethodInst: origMethod,
	}
	prog := &sema.CheckedProgram{
		ImportedPkgs: map[string]*sema.CheckedProgram{
			"ext/pkg": {Structs: []*sema.StructInstance{impOwner}},
		},
		ExprTypes: map[syntax.Expr]*sema.Type{
			recvExpr: impType,
		},
		CallTargets: map[*syntax.CallExpr]*sema.CallTarget{
			callExpr: sharedTarget,
		},
	}

	l := &lowerer{prog: prog}
	got := l.lowerExpr(callExpr).(*CallExpr)
	if got.Target == nil || got.Target.MethodInst != impMethod {
		t.Fatalf("expected rebound MethodInst for imported struct on non-ident receiver, got %#v", got.Target)
	}
	if sharedTarget.MethodInst != origMethod {
		t.Fatalf("expected shared CallTarget not to be mutated")
	}
}
