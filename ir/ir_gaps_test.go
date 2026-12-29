package ir

import (
	"testing"

	"karsis/sema"
	"karsis/syntax"
)

func TestLowerTryWithStmt(t *testing.T) {
	pos := syntax.Pos{File: "test.krs", Line: 1, Column: 1}
	recv := &syntax.IdentExpr{Pos: pos, Name: "boxVal"}
	bodyExpr := &syntax.IdentExpr{Pos: pos, Name: "v"}
	elseExpr := &syntax.IntLitExpr{Pos: pos, Lexeme: "0"}

	withElse := &syntax.TryWithStmt{
		Pos:      pos,
		Receiver: recv,
		VarName:  "v",
		Body:     &syntax.BlockStmt{Pos: pos, Stmts: []syntax.Stmt{&syntax.ExprStmt{Pos: pos, Expr: bodyExpr}}},
		Else:     &syntax.BlockStmt{Pos: pos, Stmts: []syntax.Stmt{&syntax.ExprStmt{Pos: pos, Expr: elseExpr}}},
	}
	noElse := &syntax.TryWithStmt{
		Pos:      pos,
		Receiver: recv,
		VarName:  "v",
		Body:     &syntax.BlockStmt{Pos: pos, Stmts: []syntax.Stmt{&syntax.ExprStmt{Pos: pos, Expr: bodyExpr}}},
	}

	checked := &sema.CheckedProgram{
		StmtTypes: map[syntax.Stmt][]*sema.Type{
			withElse: {sema.TI32},
		},
		ExprTypes: map[syntax.Expr]*sema.Type{
			recv:     sema.TI32,
			bodyExpr: sema.TI32,
			elseExpr: sema.TI32,
		},
	}
	l := &lowerer{prog: checked, varTypes: make(map[string]*sema.Type)}

	gotWithElse, ok := l.lowerStmt(withElse).(*TryWithStmt)
	if !ok {
		t.Fatalf("expected *TryWithStmt, got %T", l.lowerStmt(withElse))
	}
	if gotWithElse.VarName != "v" || gotWithElse.VarType != sema.TI32 {
		t.Fatalf("unexpected VarName/VarType: %q / %v", gotWithElse.VarName, gotWithElse.VarType)
	}
	if len(gotWithElse.Body) != 1 || len(gotWithElse.Else) != 1 {
		t.Fatalf("expected Body len 1 and Else len 1, got %d and %d", len(gotWithElse.Body), len(gotWithElse.Else))
	}

	gotNoElse, ok := l.lowerStmt(noElse).(*TryWithStmt)
	if !ok {
		t.Fatalf("expected *TryWithStmt, got %T", l.lowerStmt(noElse))
	}
	if gotNoElse.VarType != nil {
		t.Fatalf("expected nil VarType without StmtTypes, got %v", gotNoElse.VarType)
	}
	if gotNoElse.Else != nil {
		t.Fatalf("expected nil Else, got %#v", gotNoElse.Else)
	}
}

func TestLowerForRangeStmtWithTwoStmtTypes(t *testing.T) {
	pos := syntax.Pos{File: "test.krs", Line: 2, Column: 1}
	iter := &syntax.IdentExpr{Pos: pos, Name: "arr"}
	st := &syntax.ForRangeStmt{
		Pos:  pos,
		Key:  "k",
		Val:  "v",
		Iter: iter,
		Body: &syntax.BlockStmt{Pos: pos},
	}

	checked := &sema.CheckedProgram{
		StmtTypes: map[syntax.Stmt][]*sema.Type{
			st: {sema.TSizeT, sema.TI32},
		},
		ExprTypes: map[syntax.Expr]*sema.Type{
			iter: {Kind: sema.Vec, Elem: sema.TI32},
		},
	}
	l := &lowerer{prog: checked, varTypes: make(map[string]*sema.Type)}

	got := l.lowerForRangeStmt(st)
	if got.KeyType != sema.TSizeT || got.ValType != sema.TI32 {
		t.Fatalf("got KeyType=%v ValType=%v, want TSizeT and TI32", got.KeyType, got.ValType)
	}
	if got.RangeKind != RangeVec {
		t.Fatalf("got RangeKind=%v, want RangeVec", got.RangeKind)
	}
}

func TestConstIntFallback(t *testing.T) {
	l := &lowerer{prog: &sema.CheckedProgram{}}
	nonConst := &syntax.IdentExpr{Name: "x"}
	v, ok := l.constInt(nonConst)
	if ok || v != nil {
		t.Fatalf("constInt(nonConst) = (%v, %v), want (nil, false)", v, ok)
	}
}

func TestLowerCallExprWithArgs(t *testing.T) {
	pos := syntax.Pos{File: "test.krs", Line: 3, Column: 1}
	callee := &syntax.IdentExpr{Pos: pos, Name: "add"}
	arg1 := &syntax.IntLitExpr{Pos: pos, Lexeme: "1"}
	arg2 := &syntax.IntLitExpr{Pos: pos, Lexeme: "2"}
	call := &syntax.CallExpr{
		Pos:    pos,
		Callee: callee,
		Args:   []syntax.CallArg{{Expr: arg1}, {Expr: arg2}},
	}
	checked := &sema.CheckedProgram{
		ExprTypes: map[syntax.Expr]*sema.Type{
			arg1: sema.TI32,
			arg2: sema.TI32,
		},
	}
	l := &lowerer{prog: checked, varTypes: make(map[string]*sema.Type)}

	got := l.lowerCallExpr(call, sema.TI32)
	if len(got.Args) != 2 {
		t.Fatalf("len(got.Args) = %d, want 2", len(got.Args))
	}
	if lit, ok := got.Args[0].(*LitExpr); !ok || lit.Lexeme != "1" {
		t.Fatalf("arg[0] = %#v, want LitExpr 1", got.Args[0])
	}
	if lit, ok := got.Args[1].(*LitExpr); !ok || lit.Lexeme != "2" {
		t.Fatalf("arg[1] = %#v, want LitExpr 2", got.Args[1])
	}
}

func TestTimeUnitNanosNonNamedType(t *testing.T) {
	ex := &syntax.CallExpr{
		TypeArgs: []syntax.TypeArg{
			{Type: &syntax.FundamentalType{Kind: syntax.KW_I32}},
		},
	}
	ns, ok := timeUnitNanos(ex)
	if ns != 1 || ok {
		t.Fatalf("timeUnitNanos(fundamental) = (%d, %v), want (1, false)", ns, ok)
	}
}
