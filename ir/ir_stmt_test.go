package ir

import (
	"math/big"
	"testing"

	"karsis/sema"
	"karsis/syntax"
)

func TestIRStmtLowerNil(t *testing.T) {
	if got := Lower(nil); got != nil {
		t.Fatalf("Lower(nil) = %+v, want nil", got)
	}
}

func TestIRStmtBasePosAndMarker(t *testing.T) {
	pos := syntax.Pos{File: "test.krs", Line: 12, Column: 4}
	b := baseStmt{SrcPos: pos}
	if b.Pos() != pos {
		t.Fatalf("baseStmt.Pos() = %+v, want %+v", b.Pos(), pos)
	}
	b.irStmt()
	var _ Stmt = b
}

func TestIRStmtRecordVarTypes(t *testing.T) {
	l := &lowerer{varTypes: make(map[string]*sema.Type)}
	l.recordVarTypes([]string{"a", "_", "", "b", "c"}, []*sema.Type{sema.TI32, sema.TBool, sema.TUI8, nil})
	if l.varTypes["a"] != sema.TI32 {
		t.Fatalf("varTypes[a] = %v, want TI32", l.varTypes["a"])
	}
	if _, ok := l.varTypes["_"]; ok {
		t.Fatal("expected blank identifier '_' not to be recorded")
	}
	if _, ok := l.varTypes[""]; ok {
		t.Fatal("expected empty identifier not to be recorded")
	}
	if _, ok := l.varTypes["b"]; ok {
		t.Fatal("expected nil type for 'b' not to be recorded")
	}
	if _, ok := l.varTypes["c"]; ok {
		t.Fatal("expected out-of-range 'c' not to be recorded")
	}

	nilLowerer := &lowerer{}
	nilLowerer.recordVarTypes([]string{"x"}, []*sema.Type{sema.TI32})
}

func TestIRStmtDeclsAssignsAndIncDec(t *testing.T) {
	pos1 := syntax.Pos{Line: 1, Column: 1}
	pos2 := syntax.Pos{Line: 2, Column: 1}
	pos3 := syntax.Pos{Line: 3, Column: 1}
	pos4 := syntax.Pos{Line: 4, Column: 1}
	pos5 := syntax.Pos{Line: 5, Column: 1}

	varInit := &syntax.IntLitExpr{Pos: pos1, Lexeme: "7"}
	varDecl := &syntax.VarDeclStmt{Pos: pos1, IsConst: true, Name: "n", Init: varInit}

	shortInit := &syntax.IdentExpr{Pos: pos2, Name: "n"}
	shortDecl := &syntax.ShortDeclStmt{Pos: pos2, IsImmut: true, Names: []string{"m", "k"}, Init: shortInit}

	lhs := &syntax.IdentExpr{Pos: pos3, Name: "m"}
	rhs := &syntax.IntLitExpr{Pos: pos3, Lexeme: "2"}
	assign := &syntax.AssignStmt{Pos: pos3, Op: syntax.ASSIGN, LHS: []syntax.Expr{lhs}, RHS: rhs}

	incTarget := &syntax.IdentExpr{Pos: pos4, Name: "m"}
	incStmt := &syntax.IncDecStmt{Pos: pos4, Target: incTarget, Op: syntax.INC}

	decTarget := &syntax.IdentExpr{Pos: pos5, Name: "m"}
	decStmt := &syntax.IncDecStmt{Pos: pos5, Target: decTarget, Op: syntax.DEC}

	exprStmt := &syntax.ExprStmt{Pos: pos5, Expr: lhs}

	checked := &sema.CheckedProgram{
		StmtTypes: map[syntax.Stmt][]*sema.Type{
			varDecl:   {sema.TI32},
			shortDecl: {sema.TI32, sema.TBool},
		},
		ExprTypes: map[syntax.Expr]*sema.Type{
			varInit:   sema.TI32,
			shortInit: sema.TI32,
			lhs:       sema.TI32,
			rhs:       sema.TI32,
			incTarget: sema.TI32,
			decTarget: sema.TI32,
		},
	}
	l := &lowerer{prog: checked, varTypes: make(map[string]*sema.Type)}

	vd, ok := l.lowerStmt(varDecl).(*VarDeclStmt)
	if !ok || !vd.IsConst || len(vd.Names) != 1 || vd.Names[0] != "n" || vd.Pos() != pos1 {
		t.Fatalf("unexpected VarDeclStmt: %#v", vd)
	}
	if l.varTypes["n"] != sema.TI32 {
		t.Fatalf("expected n recorded as TI32, got %v", l.varTypes["n"])
	}

	sd, ok := l.lowerStmt(shortDecl).(*VarDeclStmt)
	if !ok || !sd.IsImmut || sd.IsConst || len(sd.Names) != 2 || sd.Names[0] != "m" || sd.Names[1] != "k" {
		t.Fatalf("unexpected ShortDeclStmt: %#v", sd)
	}
	if l.varTypes["m"] != sema.TI32 || l.varTypes["k"] != sema.TBool {
		t.Fatalf("expected m:TI32, k:TBool recorded, got %v", l.varTypes)
	}

	as, ok := l.lowerStmt(assign).(*AssignStmt)
	if !ok || as.Op != syntax.ASSIGN || len(as.LHS) != 1 || as.RHS == nil {
		t.Fatalf("unexpected AssignStmt: %#v", as)
	}

	inc, ok := l.lowerStmt(incStmt).(*AssignStmt)
	if !ok || inc.Op != syntax.PLUS_EQ {
		t.Fatalf("expected PLUS_EQ for ++, got %#v", inc)
	}
	if lit, ok := inc.RHS.(*LitExpr); !ok || lit.Kind != LitInt || lit.Lexeme != "1" || lit.Type() != sema.TI32 {
		t.Fatalf("expected typed int literal 1 for ++, got %#v", inc.RHS)
	}

	dec, ok := l.lowerStmt(decStmt).(*AssignStmt)
	if !ok || dec.Op != syntax.MINUS_EQ {
		t.Fatalf("expected MINUS_EQ for --, got %#v", dec)
	}

	es, ok := l.lowerStmt(exprStmt).(*ExprStmt)
	if !ok || es.Expr == nil || es.Pos() != pos5 {
		t.Fatalf("unexpected ExprStmt: %#v", es)
	}
}

func TestIRStmtIfAndSwitch(t *testing.T) {
	c1 := &syntax.BoolLitExpr{Value: true}
	c2 := &syntax.BoolLitExpr{Value: false}

	ifNoElse := &syntax.IfStmt{
		Cond: c1,
		Then: &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.ReturnStmt{}}},
	}
	ifWithElse := &syntax.IfStmt{
		Cond: c1,
		Then: &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.BreakStmt{}}},
		Else: &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.ContinueStmt{}}},
	}
	ifElseIf := &syntax.IfStmt{
		Cond: c1,
		Then: &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.ReturnStmt{}}},
		Else: &syntax.IfStmt{
			Cond: c2,
			Then: &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.BreakStmt{}}},
		},
	}

	tag := &syntax.IdentExpr{Name: "x"}
	caseVal := &syntax.IntLitExpr{Lexeme: "1"}
	sw := &syntax.SwitchStmt{
		Tag: tag,
		Cases: []syntax.CaseClause{
			{Exprs: []syntax.Expr{caseVal}, Stmts: []syntax.Stmt{&syntax.BreakStmt{}}},
		},
		Default: &syntax.CaseClause{
			Stmts: []syntax.Stmt{&syntax.ReturnStmt{}},
		},
	}

	checked := &sema.CheckedProgram{
		ExprTypes: map[syntax.Expr]*sema.Type{
			c1:      sema.TBool,
			c2:      sema.TBool,
			tag:     sema.TI32,
			caseVal: sema.TI32,
		},
	}
	l := &lowerer{prog: checked, varTypes: make(map[string]*sema.Type)}

	gotNoElse := l.lowerStmt(ifNoElse).(*IfStmt)
	if len(gotNoElse.Then) != 1 || len(gotNoElse.Else) != 0 {
		t.Fatalf("unexpected if-without-else: %#v", gotNoElse)
	}

	gotWithElse := l.lowerStmt(ifWithElse).(*IfStmt)
	if len(gotWithElse.Then) != 1 || len(gotWithElse.Else) != 1 {
		t.Fatalf("unexpected if-with-else: %#v", gotWithElse)
	}
	if j, ok := gotWithElse.Else[0].(*JumpStmt); !ok || j.Kind != JumpContinue {
		t.Fatalf("expected continue in else branch, got %#v", gotWithElse.Else[0])
	}

	gotElseIf := l.lowerStmt(ifElseIf).(*IfStmt)
	if len(gotElseIf.Else) != 1 {
		t.Fatalf("expected 1 nested else-if stmt, got %d", len(gotElseIf.Else))
	}
	if _, ok := gotElseIf.Else[0].(*IfStmt); !ok {
		t.Fatalf("expected nested *IfStmt, got %T", gotElseIf.Else[0])
	}

	gotSw := l.lowerStmt(sw).(*SwitchStmt)
	if gotSw.Tag == nil || len(gotSw.Cases) != 1 || len(gotSw.Cases[0].Exprs) != 1 || len(gotSw.Cases[0].Body) != 1 || len(gotSw.Default) != 1 {
		t.Fatalf("unexpected SwitchStmt: %#v", gotSw)
	}
}

func TestIRStmtLoopsJumpsDeferReturnWithStreamBlock(t *testing.T) {
	cond := &syntax.BoolLitExpr{Value: true}
	init := &syntax.ShortDeclStmt{Names: []string{"i"}, Init: &syntax.IntLitExpr{Lexeme: "0"}}
	post := &syntax.IncDecStmt{Target: &syntax.IdentExpr{Name: "i"}, Op: syntax.INC}

	forStmt := &syntax.ForStmt{
		Label: "outer",
		Init:  init,
		Cond:  cond,
		Post:  post,
		Body: &syntax.BlockStmt{Stmts: []syntax.Stmt{
			&syntax.BreakStmt{Label: "outer"},
			&syntax.ContinueStmt{Label: "outer"},
		}},
	}
	loopStmt := &syntax.LoopStmt{
		Label: "spin",
		Body:  &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.BreakStmt{}}},
	}
	deferSingle := &syntax.DeferStmt{
		Body: &syntax.ExprStmt{Expr: &syntax.IdentExpr{Name: "cleanup"}},
	}
	deferBlock := &syntax.DeferStmt{
		Body: &syntax.BlockStmt{Stmts: []syntax.Stmt{
			&syntax.ExprStmt{Expr: &syntax.IdentExpr{Name: "a"}},
			&syntax.ExprStmt{Expr: &syntax.IdentExpr{Name: "b"}},
		}},
	}
	retStmt := &syntax.ReturnStmt{Values: []syntax.Expr{&syntax.IntLitExpr{Lexeme: "1"}, &syntax.BoolLitExpr{Value: true}}}

	recv := &syntax.IdentExpr{Name: "slot"}
	handle := &syntax.IdentExpr{Name: "h"}
	withStmt := &syntax.WithStmt{
		Receiver: recv,
		Handle:   handle,
		VarName:  "elem",
		Body:     &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.ReturnStmt{}}},
	}

	stream := &syntax.IdentExpr{Name: "ch"}
	sendVal := &syntax.IntLitExpr{Lexeme: "42"}
	sendStmt := &syntax.StreamSendStmt{Stream: stream, Value: sendVal}

	blockStmt := &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.ReturnStmt{}, &syntax.BreakStmt{}}}

	checked := &sema.CheckedProgram{
		StmtTypes: map[syntax.Stmt][]*sema.Type{
			init:     {sema.TI32},
			withStmt: {sema.TI32},
		},
		ExprTypes: map[syntax.Expr]*sema.Type{
			cond:    sema.TBool,
			recv:    sema.MakeSlot(sema.TI32, false),
			handle:  sema.TSlotHandle,
			stream:  sema.MakeStream(sema.TI32, 4),
			sendVal: sema.TI32,
		},
	}
	l := &lowerer{prog: checked, varTypes: make(map[string]*sema.Type)}

	fs := l.lowerStmt(forStmt).(*ForStmt)
	if fs.Label != "outer" || fs.Init == nil || fs.Cond == nil || fs.Post == nil || len(fs.Body) != 2 {
		t.Fatalf("unexpected ForStmt: %#v", fs)
	}
	if b, ok := fs.Body[0].(*JumpStmt); !ok || b.Kind != JumpBreak || b.Label != "outer" {
		t.Fatalf("unexpected break stmt: %#v", fs.Body[0])
	}
	if c, ok := fs.Body[1].(*JumpStmt); !ok || c.Kind != JumpContinue || c.Label != "outer" {
		t.Fatalf("unexpected continue stmt: %#v", fs.Body[1])
	}

	ls := l.lowerStmt(loopStmt).(*LoopStmt)
	if ls.Label != "spin" || len(ls.Body) != 1 {
		t.Fatalf("unexpected LoopStmt: %#v", ls)
	}

	ds := l.lowerStmt(deferSingle).(*DeferStmt)
	if len(ds.Body) != 1 {
		t.Fatalf("expected 1 stmt in single defer, got %d", len(ds.Body))
	}
	db := l.lowerStmt(deferBlock).(*DeferStmt)
	if len(db.Body) != 2 {
		t.Fatalf("expected 2 stmts in block defer, got %d", len(db.Body))
	}

	rs := l.lowerStmt(retStmt).(*ReturnStmt)
	if len(rs.Values) != 2 {
		t.Fatalf("expected 2 return values, got %d", len(rs.Values))
	}

	ws := l.lowerStmt(withStmt).(*WithStmt)
	if ws.Receiver == nil || ws.Handle == nil || ws.VarName != "elem" || ws.VarType != sema.TI32 || len(ws.Body) != 1 {
		t.Fatalf("unexpected WithStmt: %#v", ws)
	}

	ss := l.lowerStmt(sendStmt).(*StreamSendStmt)
	if ss.Stream == nil || ss.Value == nil {
		t.Fatalf("unexpected StreamSendStmt: %#v", ss)
	}

	bs := l.lowerStmt(blockStmt).(*BlockStmt)
	if len(bs.Stmts) != 2 {
		t.Fatalf("expected 2 stmts in BlockStmt, got %d", len(bs.Stmts))
	}
}

func TestIRStmtForRangeAllKinds(t *testing.T) {
	loAsc := &syntax.IntLitExpr{Lexeme: "0"}
	hiAsc := &syntax.IntLitExpr{Lexeme: "5"}
	loDesc := &syntax.IntLitExpr{Lexeme: "5"}
	hiDesc := &syntax.IntLitExpr{Lexeme: "0"}

	arrExpr := &syntax.IdentExpr{Name: "arr"}
	viewExpr := &syntax.IdentExpr{Name: "vw"}
	streamExpr := &syntax.IdentExpr{Name: "st"}
	vecExpr := &syntax.IdentExpr{Name: "vc"}
	slotExpr := &syntax.IdentExpr{Name: "sl"}

	asc := &syntax.ForRangeStmt{Key: "i", Iter: &syntax.RangeExpr{Low: loAsc, High: hiAsc}}
	desc := &syntax.ForRangeStmt{Key: "i", Iter: &syntax.RangeExpr{Low: loDesc, High: hiDesc}}
	arr := &syntax.ForRangeStmt{Key: "i", Val: "v", Iter: arrExpr}
	view := &syntax.ForRangeStmt{Key: "i", Val: "v", Iter: viewExpr}
	stream := &syntax.ForRangeStmt{Key: "v", Iter: streamExpr}
	vec := &syntax.ForRangeStmt{Key: "i", Val: "v", Iter: vecExpr}
	slot := &syntax.ForRangeStmt{Key: "h", Val: "v", Iter: slotExpr}

	checked := &sema.CheckedProgram{
		ExprTypes: map[syntax.Expr]*sema.Type{
			loAsc:      sema.TI32,
			hiAsc:      sema.TI32,
			loDesc:     sema.TI32,
			hiDesc:     sema.TI32,
			arrExpr:    sema.MakeArray(sema.TUI8, 4),
			viewExpr:   sema.MakeView(sema.TI32, true),
			streamExpr: sema.MakeStream(sema.TBool, 2),
			vecExpr:    sema.MakeVec(sema.TI64, false),
			slotExpr:   sema.MakeSlot(sema.TUI8, false),
		},
		ConstVals: map[syntax.Expr]*sema.ConstVal{
			loAsc:  {Type: sema.TI32, IntVal: big.NewInt(0)},
			hiAsc:  {Type: sema.TI32, IntVal: big.NewInt(5)},
			loDesc: {Type: sema.TI32, IntVal: big.NewInt(5)},
			hiDesc: {Type: sema.TI32, IntVal: big.NewInt(0)},
		},
	}
	l := &lowerer{prog: checked, varTypes: make(map[string]*sema.Type)}

	tests := []struct {
		name     string
		stmt     *syntax.ForRangeStmt
		wantKind RangeKind
		wantDesc bool
		wantKey  *sema.Type
		wantVal  *sema.Type
	}{
		{"ascending int", asc, RangeInt, false, sema.TI32, nil},
		{"descending int", desc, RangeInt, true, sema.TI32, nil},
		{"array", arr, RangeArray, false, sema.TSizeT, sema.TUI8},
		{"view", view, RangeView, false, sema.TSizeT, sema.TI32},
		{"stream", stream, RangeStream, false, sema.TBool, nil},
		{"karex vec", vec, RangeVec, false, sema.TSizeT, sema.TI64},
		{"karex slot", slot, RangeSlot, false, sema.TSlotHandle, sema.TUI8},
	}

	for _, tc := range tests {
		got := l.lowerStmt(tc.stmt).(*ForRangeStmt)
		if got.RangeKind != tc.wantKind || got.Descending != tc.wantDesc || got.KeyType != tc.wantKey || got.ValType != tc.wantVal {
			t.Errorf("%s: got (kind=%v desc=%v key=%v val=%v), want (kind=%v desc=%v key=%v val=%v)",
				tc.name, got.RangeKind, got.Descending, got.KeyType, got.ValType,
				tc.wantKind, tc.wantDesc, tc.wantKey, tc.wantVal)
		}
	}
}

func TestIRStmtContractsAndConstSubstitution(t *testing.T) {
	reqPos := syntax.Pos{Line: 10, Column: 2}
	ensPos := syntax.Pos{Line: 11, Column: 2}

	nIdent := &syntax.IdentExpr{Name: "N"}
	xIdent := &syntax.IdentExpr{Name: "x"}
	freeReq := &syntax.BinaryExpr{Op: syntax.LT, Left: xIdent, Right: nIdent}
	freeEns := &syntax.BinaryExpr{Op: syntax.GE, Left: xIdent, Right: &syntax.IntLitExpr{Lexeme: "0"}}

	fi := &sema.FuncInstance{
		Name:    "check",
		CName:   "check_8",
		TypeEnv: map[string]sema.GenArg{"N": {HasInt: true, IntVal: big.NewInt(8)}},
		Decl: &syntax.FuncDecl{
			Body: syntax.FnBlock{
				Contracts: []syntax.ContractClause{
					{Pos: reqPos, Kind: syntax.REQUIRE, Clauses: []syntax.Expr{freeReq}},
					{Pos: ensPos, Kind: syntax.ENSURE, Clauses: []syntax.Expr{freeEns}},
				},
			},
		},
	}

	ctorReq := &syntax.BinaryExpr{Op: syntax.GT, Left: &syntax.IdentExpr{Name: "cap"}, Right: nIdent}
	methodEns := &syntax.BinaryExpr{Op: syntax.EQ, Left: &syntax.IdentExpr{Name: "res"}, Right: nIdent}

	si := &sema.StructInstance{
		Type:    &sema.Type{Kind: sema.Struct, Name: "Buf"},
		CName:   "Buf_16",
		TypeEnv: map[string]sema.GenArg{"N": {HasInt: true, IntVal: big.NewInt(16)}},
		Ctor: &syntax.CtorDecl{
			Name: "Buf",
			Body: syntax.FnBlock{
				Contracts: []syntax.ContractClause{
					{Kind: syntax.REQUIRE, Clauses: []syntax.Expr{ctorReq}},
				},
			},
		},
		Methods: []*sema.MethodInstance{
			{
				Name:  "len",
				CName: "Buf_16_len",
				Decl: &syntax.MethodDecl{
					Body: syntax.FnBlock{
						Contracts: []syntax.ContractClause{
							{Kind: syntax.ENSURE, Clauses: []syntax.Expr{methodEns}},
						},
					},
				},
			},
		},
	}

	prog := Lower(&sema.CheckedProgram{
		Funcs:   []*sema.FuncInstance{fi},
		Structs: []*sema.StructInstance{si},
	})

	if len(prog.Funcs[0].Contracts) != 2 {
		t.Fatalf("expected 2 contracts on free func, got %d", len(prog.Funcs[0].Contracts))
	}
	fc0 := prog.Funcs[0].Contracts[0]
	if fc0.Kind != ContractRequire || fc0.SrcPos != reqPos {
		t.Fatalf("unexpected free func require contract: %#v", fc0)
	}
	if lit, ok := fc0.Predicates[0].(*BinaryExpr).Right.(*LitExpr); !ok || lit.Kind != LitInt || lit.Lexeme != "8" {
		t.Fatalf("expected generic const N substituted as 8 in free func contract, got %#v", fc0.Predicates[0].(*BinaryExpr).Right)
	}
	fc1 := prog.Funcs[0].Contracts[1]
	if fc1.Kind != ContractEnsure || fc1.SrcPos != ensPos {
		t.Fatalf("unexpected free func ensure contract: %#v", fc1)
	}

	if len(prog.Ctors) != 1 || len(prog.Ctors[0].Contracts) != 1 {
		t.Fatalf("expected 1 ctor with 1 contract, got %#v", prog.Ctors)
	}
	cc := prog.Ctors[0].Contracts[0]
	if cc.Kind != ContractRequire {
		t.Fatalf("expected ContractRequire on ctor, got %v", cc.Kind)
	}
	if lit, ok := cc.Predicates[0].(*BinaryExpr).Right.(*LitExpr); !ok || lit.Lexeme != "16" {
		t.Fatalf("expected generic const N substituted as 16 in ctor contract, got %#v", cc.Predicates[0].(*BinaryExpr).Right)
	}

	if len(prog.Methods) != 1 || len(prog.Methods[0].Contracts) != 1 {
		t.Fatalf("expected 1 method with 1 contract, got %#v", prog.Methods)
	}
	mc := prog.Methods[0].Contracts[0]
	if mc.Kind != ContractEnsure {
		t.Fatalf("expected ContractEnsure on method, got %v", mc.Kind)
	}
	if lit, ok := mc.Predicates[0].(*BinaryExpr).Right.(*LitExpr); !ok || lit.Lexeme != "16" {
		t.Fatalf("expected generic const N substituted as 16 in method contract, got %#v", mc.Predicates[0].(*BinaryExpr).Right)
	}
}
