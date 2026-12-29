package sema

import (
	"math/big"
	"strings"
	"testing"

	"karsis/syntax"
)

func newTestChecker(opts Options) *Checker {
	prog := &CheckedProgram{
		PkgName:       "test",
		PkgPath:       "test/pkg",
		Opts:          opts,
		ExprTypes:     make(map[syntax.Expr]*Type),
		CallTargets:   make(map[*syntax.CallExpr]*CallTarget),
		StmtTypes:     make(map[syntax.Stmt][]*Type),
		ConstVals:     make(map[syntax.Expr]*ConstVal),
		EnumsByName:   make(map[string]*EnumInstance),
		StructsByName: make(map[string]*StructInstance),
		FuncsByName:   make(map[string]*FuncInstance),
		GlobalsByName: make(map[string]*GlobalInstance),
		Ifaces:        make(map[string]*syntax.InterfaceDecl),
		Aliases:       make(map[string]AliasInfo),
		UsedStd:       make(map[string]bool),
		ImportedPkgs:  make(map[string]*CheckedProgram),
	}
	return &Checker{
		prog:        prog,
		imports:     make(map[string]string),
		aliases:     make(map[string]*syntax.TypeAliasDecl),
		aliasRes:    make(map[string]*Type),
		aliasVis:    make(map[string]int),
		enums:       make(map[string]*syntax.EnumDecl),
		structs:     make(map[string]*syntax.StructDecl),
		ifaces:      make(map[string]*syntax.InterfaceDecl),
		funcs:       make(map[string]*syntax.FuncDecl),
		globals:     make(map[string]*syntax.GlobalDecl),
		structCache: make(map[string]*StructInstance),
		structVis:   make(map[string]int),
		funcCache:   make(map[string]*FuncInstance),
		enumCache:   make(map[string]*EnumInstance),
		globalCache: make(map[string]*GlobalInstance),
		callEdges:   make(map[string]map[string]bool),
		callerPos:   make(map[string]syntax.Pos),
	}
}

func hasErrSubstr(c *Checker, sub string) bool {
	for _, e := range c.errors {
		if strings.Contains(e.Msg, sub) {
			return true
		}
	}
	return false
}

func TestSemaCovStmtBorrow_IntersectRetAssigned(t *testing.T) {
	if got := intersectRetAssigned(nil, map[string]bool{"a": true}); got != nil {
		t.Fatalf("expected nil for empty a, got %v", got)
	}
	if got := intersectRetAssigned(map[string]bool{}, map[string]bool{"a": true}); got != nil {
		t.Fatalf("expected nil for empty map a, got %v", got)
	}
	a := map[string]bool{"x": true, "y": true, "z": false}
	b := map[string]bool{"x": true, "y": false, "z": true, "w": true}
	got := intersectRetAssigned(a, b)
	if !got["x"] || got["y"] || got["z"] || got["w"] {
		t.Fatalf("unexpected intersection result: %v", got)
	}
}

func TestSemaCovStmtBorrow_IntersectAssigned(t *testing.T) {
	dst := map[string]bool{}
	req := map[string]bool{"a": true, "b": true, "c": true}
	// Empty sets: no-op
	intersectAssigned(dst, req)
	if len(dst) != 0 {
		t.Fatalf("expected empty dst for no sets, got %v", dst)
	}
	s1 := map[string]bool{"a": true, "b": true}
	s2 := map[string]bool{"a": true, "c": true}
	intersectAssigned(dst, req, s1, s2)
	if !dst["a"] || dst["b"] || dst["c"] {
		t.Fatalf("unexpected dst after intersectAssigned: %v", dst)
	}
}

func TestSemaCovStmtBorrow_IsBoxBorrowField(t *testing.T) {
	if isBoxBorrowField(nil) {
		t.Fatal("nil should not be a box borrow field")
	}
	boxT := &Type{Kind: Box}
	arrBox := MakeArray(boxT, 2)
	arrInt := MakeArray(TI32, 2)
	for _, tc := range []struct {
		name string
		ty   *Type
		want bool
	}{
		{"ptr", MakePointer(TI32, false), true},
		{"view", MakeView(TI32, true), true},
		{"box", boxT, true},
		{"vec", MakeVec(TI32, false), true},
		{"slot", MakeSlot(TI32, false), true},
		{"arr_box", arrBox, true},
		{"arr_int", arrInt, false},
		{"i32", TI32, false},
	} {
		if got := isBoxBorrowField(tc.ty); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSemaCovStmtBorrow_ResolveMemberStruct(t *testing.T) {
	c := newTestChecker(Options{})
	si := &StructType{IsBox: false}
	bi := &StructType{IsBox: true}
	structT := &Type{Kind: Struct, Name: "S", PkgPath: c.prog.PkgPath, StructInfo: si}
	boxT := &Type{Kind: Box, Name: "B", PkgPath: c.prog.PkgPath, StructInfo: bi}
	otherPkgT := &Type{Kind: Struct, Name: "Ext", PkgPath: "other/pkg", StructInfo: si}

	thisME := &syntax.MemberExpr{Target: &syntax.ThisExpr{}, Name: "f"}
	// Method scope on struct
	scMethod := &scope{method: &MethodInstance{Owner: &StructInstance{Type: structT}}}
	if got, isBox := c.resolveMemberStruct(thisME, scMethod, false); got != si || isBox {
		t.Fatalf("method struct mismatch: %v, %v", got, isBox)
	}
	// Method scope on box
	scMethodBox := &scope{method: &MethodInstance{Owner: &StructInstance{Type: boxT}}}
	if got, isBox := c.resolveMemberStruct(thisME, scMethodBox, false); got != bi || !isBox {
		t.Fatalf("method box mismatch: %v, %v", got, isBox)
	}
	// Ctor scope with "this"
	scCtor := &scope{isCtor: true, vars: map[string]*varBinding{"this": {Name: "this", Type: boxT}}}
	if got, isBox := c.resolveMemberStruct(thisME, scCtor, false); got != bi || !isBox {
		t.Fatalf("ctor box mismatch: %v, %v", got, isBox)
	}
	// Bare scope with `this`
	if got, _ := c.resolveMemberStruct(thisME, &scope{vars: map[string]*varBinding{}}, false); got != nil {
		t.Fatalf("expected nil for bare scope this, got %v", got)
	}

	// Non-this target via ExprTypes
	target := &syntax.IdentExpr{Name: "x"}
	me := &syntax.MemberExpr{Target: target, Name: "f"}
	if got, _ := c.resolveMemberStruct(me, &scope{}, false); got != nil {
		t.Fatalf("expected nil for missing ExprType, got %v", got)
	}
	c.prog.ExprTypes[target] = MakePointer(boxT, false)
	if got, isBox := c.resolveMemberStruct(me, &scope{}, true); got != bi || !isBox {
		t.Fatalf("ptr box same-pkg mismatch: %v, %v", got, isBox)
	}
	c.prog.ExprTypes[target] = otherPkgT
	if got, _ := c.resolveMemberStruct(me, &scope{}, true); got != nil {
		t.Fatalf("expected nil for other-pkg when samePkgOnly=true, got %v", got)
	}
	if got, isBox := c.resolveMemberStruct(me, &scope{}, false); got != si || isBox {
		t.Fatalf("expected struct for other-pkg when samePkgOnly=false, got %v, %v", got, isBox)
	}
	c.prog.ExprTypes[target] = TI32
	if got, _ := c.resolveMemberStruct(me, &scope{}, false); got != nil {
		t.Fatalf("expected nil for non-struct, got %v", got)
	}
}

func TestSemaCovStmtBorrow_CheckConstRequires(t *testing.T) {
	c := newTestChecker(Options{})
	c.inConstRequire = false
	posCl := syntax.Pos{File: "t.kr", Line: 10, Column: 1}
	c.checkConstRequires([]syntax.Expr{&syntax.BoolLitExpr{Pos: posCl, Value: true}}, nil, nil, "must pass")
	if len(c.errors) != 0 {
		t.Fatalf("expected no errors, got %v", c.errors)
	}
	if c.inConstRequire {
		t.Fatal("inConstRequire should be restored to false")
	}

	// Failing clause uses clause pos when constReqPos.Line == 0
	c.checkConstRequires([]syntax.Expr{&syntax.BoolLitExpr{Pos: posCl, Value: false}}, nil, nil, "failed A")
	if len(c.errors) != 1 || c.errors[0].Pos.Line != 10 || c.errors[0].Msg != "failed A" {
		t.Fatalf("unexpected error: %v", c.errors)
	}

	// Failing clause with nil evalConst uses c.constReqPos when Line > 0
	c.errors = nil
	c.constReqPos = syntax.Pos{File: "caller.kr", Line: 42, Column: 3}
	c.checkConstRequires([]syntax.Expr{&syntax.IdentExpr{Pos: posCl, Name: "unknown"}}, nil, nil, "failed B")
	if len(c.errors) != 1 || c.errors[0].Pos.Line != 42 || c.errors[0].Msg != "failed B" {
		t.Fatalf("unexpected override pos error: %v", c.errors)
	}
}

func TestSemaCovStmtBorrow_AlphaRenameExpr(t *testing.T) {
	c := newTestChecker(Options{})
	if c.alphaRenameExpr(nil, map[string]string{"a": "b"}) != nil {
		t.Fatal("expected nil for nil expr")
	}
	idA := &syntax.IdentExpr{Name: "a"}
	idKeep := &syntax.IdentExpr{Name: "keep"}
	if got := c.alphaRenameExpr(idA, nil); got != idA {
		t.Fatal("expected same expr when renames is empty")
	}
	renames := map[string]string{"a": "x"}
	c.prog.ExprTypes[idA] = TI32

	// Renamed and unrenamed IdentExpr
	outA := c.alphaRenameExpr(idA, renames).(*syntax.IdentExpr)
	if outA.Name != "x" || c.prog.ExprTypes[outA] != TI32 {
		t.Fatalf("IdentExpr rename failed: %+v, type=%v", outA, c.prog.ExprTypes[outA])
	}
	if got := c.alphaRenameExpr(idKeep, renames); got != idKeep {
		t.Fatal("unmapped ident should return itself")
	}

	// All AST branches
	if u := c.alphaRenameExpr(&syntax.UnaryExpr{Op: syntax.MINUS, Operand: idA}, renames).(*syntax.UnaryExpr); u.Operand.(*syntax.IdentExpr).Name != "x" {
		t.Fatal("UnaryExpr rename failed")
	}
	if b := c.alphaRenameExpr(&syntax.BinaryExpr{Op: syntax.PLUS, Left: idA, Right: idKeep}, renames).(*syntax.BinaryExpr); b.Left.(*syntax.IdentExpr).Name != "x" || b.Right.(*syntax.IdentExpr).Name != "keep" {
		t.Fatal("BinaryExpr rename failed")
	}
	if cc := c.alphaRenameExpr(&syntax.ChainedCmpExpr{Operands: []syntax.Expr{idA, idKeep}, Ops: []syntax.Kind{syntax.LT}}, renames).(*syntax.ChainedCmpExpr); cc.Operands[0].(*syntax.IdentExpr).Name != "x" {
		t.Fatal("ChainedCmpExpr rename failed")
	}
	if m := c.alphaRenameExpr(&syntax.MemberExpr{Target: idA, Name: "len"}, renames).(*syntax.MemberExpr); m.Target.(*syntax.IdentExpr).Name != "x" {
		t.Fatal("MemberExpr rename failed")
	}
	if idx := c.alphaRenameExpr(&syntax.IndexExpr{Target: idA, Index: idA}, renames).(*syntax.IndexExpr); idx.Index.(*syntax.IdentExpr).Name != "x" {
		t.Fatal("IndexExpr rename failed")
	}
	if sl := c.alphaRenameExpr(&syntax.SliceExpr{Target: idA, Low: idA, High: idKeep}, renames).(*syntax.SliceExpr); sl.Low.(*syntax.IdentExpr).Name != "x" {
		t.Fatal("SliceExpr rename failed")
	}
	if rg := c.alphaRenameExpr(&syntax.RangeExpr{Low: idA, High: idKeep}, renames).(*syntax.RangeExpr); rg.Low.(*syntax.IdentExpr).Name != "x" {
		t.Fatal("RangeExpr rename failed")
	}
	if cl := c.alphaRenameExpr(&syntax.CompositeLitExpr{Elems: []syntax.Expr{idA}}, renames).(*syntax.CompositeLitExpr); cl.Elems[0].(*syntax.IdentExpr).Name != "x" {
		t.Fatal("CompositeLitExpr rename failed")
	}
	if cv := c.alphaRenameExpr(&syntax.ConversionExpr{Expr: idA}, renames).(*syntax.ConversionExpr); cv.Expr.(*syntax.IdentExpr).Name != "x" {
		t.Fatal("ConversionExpr rename failed")
	}
	if tr := c.alphaRenameExpr(&syntax.TryExpr{Expr: idA}, renames).(*syntax.TryExpr); tr.Expr.(*syntax.IdentExpr).Name != "x" {
		t.Fatal("TryExpr rename failed")
	}
	if dc := c.alphaRenameExpr(&syntax.DeclassifyExpr{Expr: idA}, renames).(*syntax.DeclassifyExpr); dc.Expr.(*syntax.IdentExpr).Name != "x" {
		t.Fatal("DeclassifyExpr rename failed")
	}
	if call := c.alphaRenameExpr(&syntax.CallExpr{Callee: idA, Args: []syntax.CallArg{{Expr: idA}}}, renames).(*syntax.CallExpr); call.Callee.(*syntax.IdentExpr).Name != "x" || call.Args[0].Expr.(*syntax.IdentExpr).Name != "x" {
		t.Fatal("CallExpr rename failed")
	}
	lit := &syntax.IntLitExpr{Lexeme: "5"}
	if got := c.alphaRenameExpr(lit, renames); got != lit {
		t.Fatal("default case should return original expr")
	}
}

func TestSemaCovStmtBorrow_CheckStreamMove(t *testing.T) {
	pos := syntax.Pos{File: "s.kr", Line: 1, Column: 1}
	c := newTestChecker(Options{})

	// Non-ident and nil scope
	c.checkStreamMove(pos, &syntax.IntLitExpr{Lexeme: "1"}, &scope{}, "call")
	c.checkStreamMove(pos, &syntax.IdentExpr{Name: "s"}, nil, "call")

	// Non-stream and already moved
	bInt := &varBinding{Name: "n", Type: TI32}
	bMoved := &varBinding{Name: "m", Type: MakeStream(TI32, 4), Moved: true}
	sc0 := &scope{vars: map[string]*varBinding{"n": bInt, "m": bMoved}}
	c.checkStreamMove(pos, &syntax.IdentExpr{Name: "n"}, sc0, "call")
	c.checkStreamMove(pos, &syntax.IdentExpr{Name: "m"}, sc0, "call")
	if len(c.errors) != 0 {
		t.Fatalf("unexpected errors: %v", c.errors)
	}

	// Normal move marks Moved=true
	bOk := &varBinding{Name: "ok", Type: MakeStream(TI32, 4)}
	sc0.vars["ok"] = bOk
	c.checkStreamMove(pos, &syntax.IdentExpr{Name: "ok"}, sc0, "assign")
	if !bOk.Moved || len(c.errors) != 0 {
		t.Fatalf("expected clean move, moved=%v errs=%v", bOk.Moved, c.errors)
	}

	// Outer stream moved inside loop + service param moved in call
	bOuter := &varBinding{Name: "s", Type: MakeStream(TI32, 4), IsParam: true}
	outer := &scope{vars: map[string]*varBinding{"s": bOuter}, inSvc: true}
	inner := &scope{parent: outer, vars: map[string]*varBinding{}, isLoop: true, inSvc: true}
	c.checkStreamMove(pos, &syntax.IdentExpr{Name: "s"}, inner, "call")
	if !hasErrSubstr(c, "inside a loop") || !hasErrSubstr(c, "service inbound stream parameter") {
		t.Fatalf("expected loop and service param errors, got %v", c.errors)
	}
	if !bOuter.Moved {
		t.Fatal("expected bOuter.Moved to be set")
	}
}

func TestSemaCovStmtBorrow_CheckShiftOp(t *testing.T) {
	pos := syntax.Pos{File: "sh.kr", Line: 1, Column: 1}
	bs8 := MakeBitset(8, false)

	c := newTestChecker(Options{VRACheck: true})
	c.checkShiftOp(pos, syntax.SHL, TI32, TUI32, &syntax.IntLitExpr{Lexeme: "1"})
	if !hasErrSubstr(c, "prohibited on type") {
		t.Fatalf("expected non-bitset error, got %v", c.errors)
	}

	c.errors = nil
	c.checkShiftOp(pos, syntax.SHL, bs8, MakeSecret(TUI32), &syntax.IntLitExpr{Lexeme: "1"})
	if !hasErrSubstr(c, "secret shift count") {
		t.Fatalf("expected secret shift error, got %v", c.errors)
	}

	c.errors = nil
	c.checkShiftOp(pos, syntax.SHL, bs8, TI32, &syntax.IntLitExpr{Lexeme: "1"})
	if !hasErrSubstr(c, "unsigned integer") {
		t.Fatalf("expected signed shift error, got %v", c.errors)
	}

	// VRA negative and >= len
	c.errors = nil
	c.vraState = NewState()
	c.vraState.SetVar("k", VarState{Iv: Interval{Lo: big.NewInt(-1), Hi: big.NewInt(9)}})
	c.checkShiftOp(pos, syntax.SHL, bs8, TUI32, &syntax.IdentExpr{Name: "k"})
	if !hasErrSubstr(c, "may be negative") || !hasErrSubstr(c, "may be >= 8") {
		t.Fatalf("expected VRA shift bound errors, got %v", c.errors)
	}

	// VRA valid
	c.errors = nil
	c.vraState.SetVar("k", VarState{Iv: Interval{Lo: big.NewInt(0), Hi: big.NewInt(7)}})
	c.checkShiftOp(pos, syntax.SHL, bs8, TUI32, &syntax.IdentExpr{Name: "k"})
	if len(c.errors) != 0 {
		t.Fatalf("expected no errors for valid shift, got %v", c.errors)
	}
}

func TestSemaCovStmtBorrow_CheckForBodyContradiction(t *testing.T) {
	pos := syntax.Pos{File: "l.kr", Line: 1, Column: 1}
	c := newTestChecker(Options{})
	idI := &syntax.IdentExpr{Pos: pos, Name: "i"}
	idN := &syntax.IdentExpr{Pos: pos, Name: "n"}

	body := &syntax.BlockStmt{
		Stmts: []syntax.Stmt{
			&syntax.IncDecStmt{Pos: pos, Target: idI, Op: syntax.DEC},
			&syntax.IncDecStmt{Pos: pos, Target: idN, Op: syntax.INC},
			&syntax.AssignStmt{Pos: pos, LHS: []syntax.Expr{idI}, Op: syntax.ASSIGN, RHS: &syntax.IntLitExpr{Lexeme: "0"}},
			&syntax.AssignStmt{Pos: pos, LHS: []syntax.Expr{idI}, Op: syntax.MINUS_EQ, RHS: &syntax.IntLitExpr{Lexeme: "1"}},
			&syntax.AssignStmt{Pos: pos, LHS: []syntax.Expr{idN}, Op: syntax.PLUS_EQ, RHS: &syntax.IntLitExpr{Lexeme: "1"}},
			&syntax.ExprStmt{Pos: pos, Expr: &syntax.UnaryExpr{Pos: pos, Op: syntax.AMP, Operand: idI}},
			&syntax.VarDeclStmt{Pos: pos, Init: &syntax.UnaryExpr{Pos: pos, Op: syntax.AMP, Operand: idN}},
			&syntax.ShortDeclStmt{Pos: pos, Init: &syntax.UnaryExpr{Pos: pos, Op: syntax.AMP, Operand: idI}},
		},
	}
	c.checkForBodyContradiction(body, "i", "n", syntax.LT, pos)
	for _, sub := range []string{"reverses loop variable", "resets loop variable", "mutates loop bound", "takes address of loop variable", "takes address of loop bound"} {
		if !hasErrSubstr(c, sub) {
			t.Errorf("expected error containing %q, got %v", sub, c.errors)
		}
	}
}

func TestSemaCovStmtBorrow_CheckForTermination(t *testing.T) {
	pos := syntax.Pos{File: "f.kr", Line: 1, Column: 1}
	idI := &syntax.IdentExpr{Pos: pos, Name: "i"}
	idN := &syntax.IdentExpr{Pos: pos, Name: "n"}
	idStep := &syntax.IdentExpr{Pos: pos, Name: "step"}
	ltCond := &syntax.BinaryExpr{Pos: pos, Op: syntax.LT, Left: idI, Right: idN}
	gtCond := &syntax.BinaryExpr{Pos: pos, Op: syntax.GT, Left: idI, Right: idN}
	neCond := &syntax.BinaryExpr{Pos: pos, Op: syntax.NE, Left: idI, Right: idN}
	emptyBody := &syntax.BlockStmt{}

	cases := []struct {
		name string
		stmt *syntax.ForStmt
		step *Interval
		want string
	}{
		{"nil_cond", &syntax.ForStmt{Pos: pos, Body: emptyBody}, nil, "unbounded for loop"},
		{"const_cond", &syntax.ForStmt{Pos: pos, Cond: &syntax.BoolLitExpr{Value: true}, Body: emptyBody}, nil, "constant condition"},
		{"no_advance", &syntax.ForStmt{Pos: pos, Cond: ltCond, Body: emptyBody}, nil, "no condition variable advances"},
		{"post_nil_const_assign", &syntax.ForStmt{
			Pos:  pos,
			Cond: ltCond,
			Body: &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.AssignStmt{LHS: []syntax.Expr{idI}, Op: syntax.ASSIGN, RHS: &syntax.IntLitExpr{Lexeme: "5"}}}},
		}, nil, "only assigned constants"},
		{"post_nil_wrong_way", &syntax.ForStmt{
			Pos:  pos,
			Cond: ltCond,
			Body: &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.IncDecStmt{Target: idI, Op: syntax.DEC}}},
		}, nil, "no progressing update"},
		{"post_nil_ok", &syntax.ForStmt{
			Pos:  pos,
			Cond: ltCond,
			Body: &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.IncDecStmt{Target: idI, Op: syntax.INC}}},
		}, nil, ""},
		{"land_chain_non_binary", &syntax.ForStmt{
			Pos:  pos,
			Cond: &syntax.BinaryExpr{Op: syntax.LAND, Left: idI, Right: idN},
			Post: &syntax.IncDecStmt{Target: idI, Op: syntax.INC},
			Body: emptyBody,
		}, nil, ""},
		{"incdec_dec_with_lt", &syntax.ForStmt{
			Pos:  pos,
			Cond: &syntax.BinaryExpr{Op: syntax.LAND, Left: ltCond, Right: &syntax.BoolLitExpr{Value: true}},
			Post: &syntax.IncDecStmt{Target: idI, Op: syntax.DEC},
			Body: emptyBody,
		}, nil, "decrements with <"},
		{"incdec_inc_with_gt", &syntax.ForStmt{
			Pos:  pos,
			Cond: gtCond,
			Post: &syntax.IncDecStmt{Target: idI, Op: syntax.INC},
			Body: emptyBody,
		}, nil, "increments with >"},
		{"pluseq_const_zero", &syntax.ForStmt{
			Pos:  pos,
			Cond: ltCond,
			Post: &syntax.AssignStmt{LHS: []syntax.Expr{idI}, Op: syntax.PLUS_EQ, RHS: &syntax.IntLitExpr{Lexeme: "0"}},
			Body: emptyBody,
		}, nil, "loop variable"},
		{"pluseq_dyn_not_pos", &syntax.ForStmt{
			Pos:  pos,
			Cond: ltCond,
			Post: &syntax.AssignStmt{LHS: []syntax.Expr{idI}, Op: syntax.PLUS_EQ, RHS: idStep},
			Body: emptyBody,
		}, &Interval{Lo: big.NewInt(0), Hi: big.NewInt(2)}, "not proved > 0"},
		{"minuseq_dyn_not_neg", &syntax.ForStmt{
			Pos:  pos,
			Cond: gtCond,
			Post: &syntax.AssignStmt{LHS: []syntax.Expr{idI}, Op: syntax.MINUS_EQ, RHS: idStep},
			Body: emptyBody,
		}, &Interval{Lo: big.NewInt(-1), Hi: big.NewInt(1)}, "not proved < 0"},
		{"ne_dyn_zero", &syntax.ForStmt{
			Pos:  pos,
			Cond: neCond,
			Post: &syntax.AssignStmt{LHS: []syntax.Expr{idI}, Op: syntax.PLUS_EQ, RHS: idStep},
			Body: emptyBody,
		}, &Interval{Lo: big.NewInt(0), Hi: big.NewInt(0)}, "step is 0"},
		{"ne_dyn_nonunit", &syntax.ForStmt{
			Pos:  pos,
			Cond: neCond,
			Post: &syntax.AssignStmt{LHS: []syntax.Expr{idI}, Op: syntax.PLUS_EQ, RHS: idStep},
			Body: emptyBody,
		}, &Interval{Lo: big.NewInt(2), Hi: big.NewInt(2)}, "non-unit step"},
		{"assign_const_post", &syntax.ForStmt{
			Pos:  pos,
			Cond: ltCond,
			Post: &syntax.AssignStmt{LHS: []syntax.Expr{idI}, Op: syntax.ASSIGN, RHS: &syntax.IntLitExpr{Lexeme: "1"}},
			Body: emptyBody,
		}, nil, "assigned a constant"},
		{"assign_plus_const", &syntax.ForStmt{
			Pos:  pos,
			Cond: ltCond,
			Post: &syntax.AssignStmt{LHS: []syntax.Expr{idI}, Op: syntax.ASSIGN, RHS: &syntax.BinaryExpr{Op: syntax.PLUS, Left: idI, Right: &syntax.IntLitExpr{Lexeme: "1"}}},
			Body: emptyBody,
		}, nil, ""},
		{"assign_minus_const", &syntax.ForStmt{
			Pos:  pos,
			Cond: gtCond,
			Post: &syntax.AssignStmt{LHS: []syntax.Expr{idI}, Op: syntax.ASSIGN, RHS: &syntax.BinaryExpr{Op: syntax.MINUS, Left: idI, Right: &syntax.IntLitExpr{Lexeme: "1"}}},
			Body: emptyBody,
		}, nil, ""},
		{"assign_nonconst_step", &syntax.ForStmt{
			Pos:  pos,
			Cond: ltCond,
			Post: &syntax.AssignStmt{LHS: []syntax.Expr{idI}, Op: syntax.ASSIGN, RHS: &syntax.BinaryExpr{Op: syntax.PLUS, Left: idI, Right: idStep}},
			Body: emptyBody,
		}, nil, "non-constant step"},
		{"assign_nonmonotonic_bin", &syntax.ForStmt{
			Pos:  pos,
			Cond: ltCond,
			Post: &syntax.AssignStmt{LHS: []syntax.Expr{idI}, Op: syntax.ASSIGN, RHS: &syntax.BinaryExpr{Op: syntax.PLUS, Left: idN, Right: &syntax.IntLitExpr{Lexeme: "1"}}},
			Body: emptyBody,
		}, nil, "not monotonic"},
		{"assign_nonmonotonic_id", &syntax.ForStmt{
			Pos:  pos,
			Cond: ltCond,
			Post: &syntax.AssignStmt{LHS: []syntax.Expr{idI}, Op: syntax.ASSIGN, RHS: idN},
			Body: emptyBody,
		}, nil, "not monotonic"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestChecker(Options{VRACheck: true})
			c.vraState = NewState()
			if tc.step != nil {
				c.vraState.SetVar("step", VarState{Iv: *tc.step})
			}
			c.checkForTermination(tc.stmt, &scope{}, nil)
			if tc.want == "" {
				if len(c.errors) != 0 {
					t.Fatalf("expected no error, got %v", c.errors)
				}
			} else if !hasErrSubstr(c, tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, c.errors)
			}
		})
	}
}

func TestSemaCovStmtBorrow_PropagateCallEnsure(t *testing.T) {
	c := newTestChecker(Options{VRACheck: true})
	call := &syntax.CallExpr{Args: []syntax.CallArg{{Expr: &syntax.IdentExpr{Name: "argX"}}}}

	// Early exits: nil vraState, Bot vraState, non-call, missing CallTarget
	c.propagateCallEnsure(call, []string{"res"})
	c.vraState = NewState()
	c.vraState.Bot = true
	c.propagateCallEnsure(call, []string{"res"})
	c.vraState.Bot = false
	c.propagateCallEnsure(&syntax.IntLitExpr{Lexeme: "1"}, []string{"res"})
	c.propagateCallEnsure(call, []string{"res"})

	// CallUserFunc without ensure, with InferredRet
	inferred := Interval{Lo: big.NewInt(1), Hi: big.NewInt(5)}
	c.vraState.SetVar("res", NewVarState(TI32))
	c.prog.CallTargets[call] = &CallTarget{
		Kind: CallUserFunc,
		FuncInst: &FuncInstance{
			Decl:        &syntax.FuncDecl{Vis: syntax.VisPrivate, Body: syntax.FnBlock{}},
			InferredRet: &inferred,
		},
	}
	c.propagateCallEnsure(call, []string{"res"})
	if vs := c.vraState.Vars["res"]; vs.Iv.Lo.Cmp(big.NewInt(1)) != 0 || vs.Iv.Hi.Cmp(big.NewInt(5)) != 0 {
		t.Fatalf("expected inferred ret [1,5], got %v", vs.Iv)
	}

	// CallMethod with ensure clause that produces DBM, GuardPred renaming, and interval refinement
	c.vraState = NewState()
	c.vraState.SetVar("argX", VarState{Iv: Interval{Lo: big.NewInt(0), Hi: big.NewInt(10)}})
	c.vraState.SetVar("out", NewVarState(TI32))
	c.vraState.SetVar("out2", NewVarState(TI32))
	ensureClause := &syntax.BinaryExpr{
		Op:    syntax.LE,
		Left:  &syntax.IdentExpr{Name: "r"},
		Right: &syntax.IdentExpr{Name: "p"},
	}
	guardClause := &syntax.BinaryExpr{
		Op:    syntax.EQ,
		Left:  &syntax.IdentExpr{Name: "r"},
		Right: &syntax.BinaryExpr{Op: syntax.PLUS, Left: &syntax.IdentExpr{Name: "p"}, Right: &syntax.IdentExpr{Name: "N"}},
	}
	c.prog.CallTargets[call] = &CallTarget{
		Kind: CallMethod,
		MethodInst: &MethodInstance{
			Decl: &syntax.MethodDecl{
				Vis: syntax.VisPrivate,
				Body: syntax.FnBlock{
					Contracts: []syntax.ContractClause{
						{Kind: syntax.ENSURE, Clauses: []syntax.Expr{ensureClause, guardClause}},
					},
				},
			},
			Params:  []ParamInfo{{Name: "p", Type: TI32}, {Name: "extra", Type: TI32}},
			Returns: []ReturnInfo{{Name: "r", Type: TI32}, {Name: "r2", Type: TI32}},
			TypeEnv: map[string]GenArg{"N": {HasInt: true, IntVal: big.NewInt(1)}},
		},
	}
	c.propagateCallEnsure(call, []string{"out", "out2"})
	if len(c.vraState.DBM) == 0 {
		t.Fatal("expected DBM constraint propagated from method ensure")
	}

	// Ensure with GuardPred referencing free var -> dropped soundly, plus non-matching return slot skipped
	c.vraState = NewState()
	c.vraState.SetVar("out", NewVarState(TI32))
	freePred := &syntax.BinaryExpr{
		Op:    syntax.EQ,
		Left:  &syntax.IdentExpr{Name: "r"},
		Right: &syntax.IdentExpr{Name: "freeVar"},
	}
	c.prog.CallTargets[call] = &CallTarget{
		Kind: CallUserFunc,
		FuncInst: &FuncInstance{
			Decl: &syntax.FuncDecl{
				Vis: syntax.VisPrivate,
				Body: syntax.FnBlock{
					Contracts: []syntax.ContractClause{
						{Kind: syntax.ENSURE, Clauses: []syntax.Expr{freePred}},
					},
				},
			},
			Returns: []ReturnInfo{{Name: "r", Type: TI32}},
		},
	}
	c.propagateCallEnsure(call, []string{"_", "ignored"})
	c.propagateCallEnsure(call, []string{"out"})

	// Contradictory ensure -> tmp.Bot early return
	c.vraState = NewState()
	c.vraState.SetVar("out", NewVarState(TI32))
	c.prog.CallTargets[call] = &CallTarget{
		Kind: CallUserFunc,
		FuncInst: &FuncInstance{
			Decl: &syntax.FuncDecl{
				Vis: syntax.VisPublic,
				Body: syntax.FnBlock{
					Contracts: []syntax.ContractClause{
						{Kind: syntax.ENSURE, Clauses: []syntax.Expr{&syntax.BoolLitExpr{Value: false}}},
					},
				},
			},
			Returns: []ReturnInfo{{Name: "r", Type: TI32}},
		},
	}
	c.propagateCallEnsure(call, []string{"out"})
}
