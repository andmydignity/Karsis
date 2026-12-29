package ir

import (
	"math/big"
	"testing"

	"karsis/sema"
	"karsis/syntax"
)

func TestR3MethodTypeEnvUsed(t *testing.T) {
	retIdent := &syntax.IdentExpr{Name: "N"}
	methodDecl := &syntax.MethodDecl{
		Name: "getN",
		Body: syntax.FnBlock{
			Stmts: []syntax.Stmt{
				&syntax.ReturnStmt{Values: []syntax.Expr{retIdent}},
			},
		},
	}
	si := &sema.StructInstance{
		CName:   "Box",
		Type:    &sema.Type{Kind: sema.Struct, Name: "Box"},
		TypeEnv: map[string]sema.GenArg{"N": {HasInt: true, IntVal: big.NewInt(10)}},
	}
	mi := &sema.MethodInstance{
		Name:    "getN",
		CName:   "Box_getN",
		Owner:   si,
		Decl:    methodDecl,
		TypeEnv: map[string]sema.GenArg{"N": {HasInt: true, IntVal: big.NewInt(42)}},
	}
	si.Methods = []*sema.MethodInstance{mi}

	prog := &sema.CheckedProgram{
		PkgName: "test",
		Structs: []*sema.StructInstance{si},
	}
	irProg := Lower(prog)
	if len(irProg.Methods) != 1 {
		t.Fatalf("expected 1 method, got %d", len(irProg.Methods))
	}
	ret, ok := irProg.Methods[0].Body[0].(*ReturnStmt)
	if !ok || len(ret.Values) != 1 {
		t.Fatalf("expected single return stmt, got %#v", irProg.Methods[0].Body)
	}
	lit, ok := ret.Values[0].(*LitExpr)
	if !ok || lit.Kind != LitInt || lit.Lexeme != "42" {
		t.Fatalf("expected method TypeEnv N=42, got %#v", ret.Values[0])
	}
}

func TestR3ConstIntChecksTypeEnvBeforeConstVals(t *testing.T) {
	loExpr := &syntax.IdentExpr{Name: "LO"}
	hiExpr := &syntax.IdentExpr{Name: "HI"}
	fallbackExpr := &syntax.IdentExpr{Name: "FB"}

	l := &lowerer{
		prog: &sema.CheckedProgram{
			ConstVals: map[syntax.Expr]*sema.ConstVal{
				loExpr:       {IntVal: big.NewInt(1)},
				hiExpr:       {IntVal: big.NewInt(5)},
				fallbackExpr: {IntVal: big.NewInt(77)},
			},
		},
		typeEnv: map[string]sema.GenArg{
			"LO": {HasInt: true, IntVal: big.NewInt(10)},
			"HI": {HasInt: true, IntVal: big.NewInt(2)},
		},
	}

	if v, ok := l.constInt(loExpr); !ok || v.Cmp(big.NewInt(10)) != 0 {
		t.Fatalf("expected LO=10 from typeEnv, got %v (ok=%v)", v, ok)
	}
	if v, ok := l.constInt(fallbackExpr); !ok || v.Cmp(big.NewInt(77)) != 0 {
		t.Fatalf("expected FB=77 fallback from ConstVals, got %v (ok=%v)", v, ok)
	}

	fr := &syntax.ForRangeStmt{
		Iter: &syntax.RangeExpr{Low: loExpr, High: hiExpr},
		Key:  "i",
		Body: &syntax.BlockStmt{},
	}
	out := l.lowerForRangeStmt(fr)
	if !out.Descending {
		t.Fatalf("expected Descending=true when typeEnv LO=10 > HI=2")
	}
}

func TestR3VarTypesScopedPerBlockAndBorrows(t *testing.T) {
	typeA := &sema.Type{Kind: sema.Struct, Name: "A", PkgPath: "p"}
	typeB := &sema.Type{Kind: sema.Struct, Name: "B", PkgPath: "p"}

	methodA := &sema.MethodInstance{Name: "ping", CName: "A_ping"}
	methodB := &sema.MethodInstance{Name: "ping", CName: "B_ping"}
	structA := &sema.StructInstance{CName: "A", Type: typeA, Methods: []*sema.MethodInstance{methodA}}
	structB := &sema.StructInstance{CName: "B", Type: typeB, Methods: []*sema.MethodInstance{methodB}}
	methodA.Owner = structA
	methodB.Owner = structB

	makePingCall := func(varName string) *syntax.CallExpr {
		return &syntax.CallExpr{
			Callee: &syntax.MemberExpr{
				Target: &syntax.IdentExpr{Name: varName},
				Name:   "ping",
			},
		}
	}

	// 1. Block shadowing must not leak to outer scope.
	shadowDecl := &syntax.ShortDeclStmt{Names: []string{"x"}, Init: &syntax.IntLitExpr{Lexeme: "0"}}
	outerDecl := &syntax.ShortDeclStmt{Names: []string{"x"}, Init: &syntax.IntLitExpr{Lexeme: "0"}}
	callInner := makePingCall("x")
	callAfter := makePingCall("x")

	// 2. WithStmt binds VarName inside its body only.
	callInWith := makePingCall("w")
	withStmt := &syntax.WithStmt{
		VarName: "w",
		Body:    &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.ExprStmt{Expr: callInWith}}},
	}

	// 3. TryWithStmt binds VarName inside its body only.
	callInTryWith := makePingCall("tw")
	tryWithStmt := &syntax.TryWithStmt{
		VarName: "tw",
		Body:    &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.ExprStmt{Expr: callInTryWith}}},
	}

	// 4. ForRangeStmt binds Key/Val BEFORE lowering Body.
	callInRange := makePingCall("v")
	forRangeStmt := &syntax.ForRangeStmt{
		Key:  "k",
		Val:  "v",
		Iter: &syntax.IdentExpr{Name: "items"},
		Body: &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.ExprStmt{Expr: callInRange}}},
	}

	// Stale CallTargets point to methodA; varTypes resolution must redirect to methodB.
	fnDecl := &syntax.FuncDecl{
		Name: "f",
		Body: syntax.FnBlock{
			Stmts: []syntax.Stmt{
				outerDecl,
				&syntax.BlockStmt{
					Stmts: []syntax.Stmt{
						shadowDecl,
						&syntax.ExprStmt{Expr: callInner},
					},
				},
				&syntax.ExprStmt{Expr: callAfter},
				withStmt,
				tryWithStmt,
				forRangeStmt,
			},
		},
	}
	fi := &sema.FuncInstance{Name: "f", CName: "f", Decl: fnDecl}

	prog := &sema.CheckedProgram{
		PkgName: "p",
		Funcs:   []*sema.FuncInstance{fi},
		Structs: []*sema.StructInstance{structA, structB},
		StmtTypes: map[syntax.Stmt][]*sema.Type{
			outerDecl:    {typeA},
			shadowDecl:   {typeB},
			withStmt:     {typeB},
			tryWithStmt:  {typeB},
			forRangeStmt: {sema.TSizeT, typeB},
		},
		CallTargets: map[*syntax.CallExpr]*sema.CallTarget{
			callInner:     {Kind: sema.CallMethod, MethodInst: methodA},
			callAfter:     {Kind: sema.CallMethod, MethodInst: methodA},
			callInWith:    {Kind: sema.CallMethod, MethodInst: methodA},
			callInTryWith: {Kind: sema.CallMethod, MethodInst: methodA},
			callInRange:   {Kind: sema.CallMethod, MethodInst: methodA},
		},
	}

	irProg := Lower(prog)
	body := irProg.Funcs[0].Body

	innerCall := body[1].(*BlockStmt).Stmts[1].(*ExprStmt).Expr.(*CallExpr)
	if innerCall.Target.MethodInst != methodB {
		t.Fatalf("expected inner shadowed call to resolve to B.ping, got %s", innerCall.Target.MethodInst.CName)
	}
	afterCall := body[2].(*ExprStmt).Expr.(*CallExpr)
	if afterCall.Target.MethodInst != methodA {
		t.Fatalf("expected outer call after block to stay A.ping (no shadow leak), got %s", afterCall.Target.MethodInst.CName)
	}
	withCall := body[3].(*WithStmt).Body[0].(*ExprStmt).Expr.(*CallExpr)
	if withCall.Target.MethodInst != methodB {
		t.Fatalf("expected WithStmt body call to resolve to B.ping, got %s", withCall.Target.MethodInst.CName)
	}
	tryWithCall := body[4].(*TryWithStmt).Body[0].(*ExprStmt).Expr.(*CallExpr)
	if tryWithCall.Target.MethodInst != methodB {
		t.Fatalf("expected TryWithStmt body call to resolve to B.ping, got %s", tryWithCall.Target.MethodInst.CName)
	}
	rangeCall := body[5].(*ForRangeStmt).Body[0].(*ExprStmt).Expr.(*CallExpr)
	if rangeCall.Target.MethodInst != methodB {
		t.Fatalf("expected ForRangeStmt body call to resolve to B.ping, got %s", rangeCall.Target.MethodInst.CName)
	}
}

func TestR3LowerConstRequires(t *testing.T) {
	crFunc := syntax.ConstRequireDecl{Clauses: []syntax.Expr{&syntax.BoolLitExpr{Value: true}}}
	crCtor := syntax.ConstRequireDecl{Clauses: []syntax.Expr{&syntax.BoolLitExpr{Value: true}}}
	crMeth := syntax.ConstRequireDecl{Clauses: []syntax.Expr{&syntax.BoolLitExpr{Value: true}}}

	fi := &sema.FuncInstance{
		Name: "fn",
		Decl: &syntax.FuncDecl{
			Name: "fn",
			Body: syntax.FnBlock{ConstRequires: []syntax.ConstRequireDecl{crFunc}},
		},
	}
	si := &sema.StructInstance{
		CName: "S",
		Type:  &sema.Type{Kind: sema.Struct, Name: "S"},
		Ctor: &syntax.CtorDecl{
			Name: "init",
			Body: syntax.FnBlock{ConstRequires: []syntax.ConstRequireDecl{crCtor}},
		},
	}
	mi := &sema.MethodInstance{
		Name:  "m",
		Owner: si,
		Decl: &syntax.MethodDecl{
			Name: "m",
			Body: syntax.FnBlock{ConstRequires: []syntax.ConstRequireDecl{crMeth}},
		},
	}
	si.Methods = []*sema.MethodInstance{mi}

	irProg := Lower(&sema.CheckedProgram{
		PkgName: "p",
		Funcs:   []*sema.FuncInstance{fi},
		Structs: []*sema.StructInstance{si},
	})

	checkHasConstReq := func(label string, fn *Func) {
		t.Helper()
		if len(fn.Contracts) != 1 || fn.Contracts[0].Kind != ContractConstRequire || len(fn.Contracts[0].Predicates) != 1 {
			t.Fatalf("%s: expected 1 ContractConstRequire with 1 predicate, got %#v", label, fn.Contracts)
		}
	}
	checkHasConstReq("func", irProg.Funcs[0])
	checkHasConstReq("ctor", irProg.Ctors[0])
	checkHasConstReq("method", irProg.Methods[0])
}
