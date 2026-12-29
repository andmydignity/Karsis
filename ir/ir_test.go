package ir_test

import (
	"math/big"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func TestLowerNil(t *testing.T) {
	if got := ir.Lower(nil); got != nil {
		t.Fatalf("Lower(nil) = %+v, want nil", got)
	}
}

func TestLowerMetadataAndFuncs(t *testing.T) {
	checked := &sema.CheckedProgram{
		PkgName:   "crypto",
		PkgPath:   "app/crypto",
		LibPrefix: "6crypto",
		HasSecret: true,
		Funcs: []*sema.FuncInstance{
			{
				Name:       "sign",
				CName:      "krs_6crypto_sign",
				IsService:  false,
				IsProducer: false,
				HasSecret:  true,
			},
			{
				Name:       "serve",
				CName:      "krs_6crypto_serve",
				IsService:  true,
				IsProducer: true,
				HasSecret:  false,
			},
		},
	}

	prog := ir.Lower(checked)
	if prog == nil {
		t.Fatal("expected non-nil IR program")
	}
	if prog.PkgName != "crypto" || prog.PkgPath != "app/crypto" || prog.LibPrefix != "6crypto" || !prog.HasSecret {
		t.Fatalf("unexpected program metadata: %+v", prog)
	}
	if prog.Checked != checked {
		t.Fatal("expected Checked pointer to reference input CheckedProgram")
	}
	if len(prog.Funcs) != 2 {
		t.Fatalf("expected 2 lowered funcs, got %d", len(prog.Funcs))
	}

	f0 := prog.Funcs[0]
	if f0.Name != "sign" || f0.Symbol != "krs_6crypto_sign" || f0.IsService || f0.IsProducer || !f0.HasSecret {
		t.Fatalf("unexpected Func[0]: %+v", f0)
	}
	f1 := prog.Funcs[1]
	if f1.Name != "serve" || f1.Symbol != "krs_6crypto_serve" || !f1.IsService || !f1.IsProducer || f1.HasSecret {
		t.Fatalf("unexpected Func[1]: %+v", f1)
	}
}

func TestLowerChainedCmp(t *testing.T) {
	a := &syntax.IdentExpr{Name: "a"}
	b := &syntax.IdentExpr{Name: "b"}
	c := &syntax.IdentExpr{Name: "c"}
	chain := &syntax.ChainedCmpExpr{
		Operands: []syntax.Expr{a, b, c},
		Ops:      []syntax.Kind{syntax.LT, syntax.LE},
	}
	fi := &sema.FuncInstance{
		Name: "inRange",
		Decl: &syntax.FuncDecl{
			Body: syntax.FnBlock{
				Stmts: []syntax.Stmt{&syntax.ReturnStmt{Values: []syntax.Expr{chain}}},
			},
		},
	}
	checked := &sema.CheckedProgram{
		Funcs: []*sema.FuncInstance{fi},
		ExprTypes: map[syntax.Expr]*sema.Type{
			a:     sema.TI32,
			b:     sema.TI32,
			c:     sema.TI32,
			chain: sema.TBool,
		},
	}

	prog := ir.Lower(checked)
	ret, ok := prog.Funcs[0].Body[0].(*ir.ReturnStmt)
	if !ok || len(ret.Values) != 1 {
		t.Fatalf("expected single return stmt, got %T", prog.Funcs[0].Body[0])
	}
	letExpr, ok := ret.Values[0].(*ir.LetExpr)
	if !ok {
		t.Fatalf("expected LetExpr for chained cmp, got %T", ret.Values[0])
	}
	if val, ok := letExpr.Value.(*ir.IdentExpr); !ok || val.Name != "b" {
		t.Fatalf("expected LetExpr.Value to be ident 'b', got %#v", letExpr.Value)
	}
	andExpr, ok := letExpr.Body.(*ir.BinaryExpr)
	if !ok || andExpr.Op != syntax.LAND {
		t.Fatalf("expected BinaryExpr(LAND), got %#v", letExpr.Body)
	}
	leftCmp, ok := andExpr.Left.(*ir.BinaryExpr)
	if !ok || leftCmp.Op != syntax.LT {
		t.Fatalf("expected left comparison LT, got %#v", andExpr.Left)
	}
	rightCmp, ok := andExpr.Right.(*ir.BinaryExpr)
	if !ok || rightCmp.Op != syntax.LE {
		t.Fatalf("expected right comparison LE, got %#v", andExpr.Right)
	}
	lr, ok1 := leftCmp.Right.(*ir.IdentExpr)
	rl, ok2 := rightCmp.Left.(*ir.IdentExpr)
	if !ok1 || !ok2 || lr.Name != letExpr.Name || rl.Name != letExpr.Name {
		t.Fatalf("expected middle temp %q reused on both sides, got %#v and %#v", letExpr.Name, leftCmp.Right, rightCmp.Left)
	}
}

func TestLowerIncDecStmt(t *testing.T) {
	x := &syntax.IdentExpr{Name: "x"}
	y := &syntax.IdentExpr{Name: "y"}
	fi := &sema.FuncInstance{
		Name: "bump",
		Decl: &syntax.FuncDecl{
			Body: syntax.FnBlock{
				Stmts: []syntax.Stmt{
					&syntax.IncDecStmt{Target: x, Op: syntax.INC},
					&syntax.IncDecStmt{Target: y, Op: syntax.DEC},
				},
			},
		},
	}
	checked := &sema.CheckedProgram{
		Funcs: []*sema.FuncInstance{fi},
		ExprTypes: map[syntax.Expr]*sema.Type{
			x: sema.TI32,
			y: sema.TI32,
		},
	}

	prog := ir.Lower(checked)
	body := prog.Funcs[0].Body
	if len(body) != 2 {
		t.Fatalf("expected 2 stmts, got %d", len(body))
	}
	a0, ok := body[0].(*ir.AssignStmt)
	if !ok || a0.Op != syntax.PLUS_EQ {
		t.Fatalf("expected AssignStmt(PLUS_EQ), got %#v", body[0])
	}
	if lit, ok := a0.RHS.(*ir.LitExpr); !ok || lit.Kind != ir.LitInt || lit.Lexeme != "1" {
		t.Fatalf("expected RHS literal 1, got %#v", a0.RHS)
	}
	a1, ok := body[1].(*ir.AssignStmt)
	if !ok || a1.Op != syntax.MINUS_EQ {
		t.Fatalf("expected AssignStmt(MINUS_EQ), got %#v", body[1])
	}
}

func TestLowerForRangeKindsAndDescending(t *testing.T) {
	lo := &syntax.IntLitExpr{Lexeme: "10"}
	hi := &syntax.IntLitExpr{Lexeme: "0"}
	intRange := &syntax.RangeExpr{Low: lo, High: hi}
	streamIdent := &syntax.IdentExpr{Name: "s"}
	arrIdent := &syntax.IdentExpr{Name: "arr"}

	fi := &sema.FuncInstance{
		Name: "loops",
		Decl: &syntax.FuncDecl{
			Body: syntax.FnBlock{
				Stmts: []syntax.Stmt{
					&syntax.ForRangeStmt{Key: "i", Iter: intRange},
					&syntax.ForRangeStmt{Key: "v", Iter: streamIdent},
					&syntax.ForRangeStmt{Key: "k", Val: "e", Iter: arrIdent},
				},
			},
		},
	}
	checked := &sema.CheckedProgram{
		Funcs: []*sema.FuncInstance{fi},
		ExprTypes: map[syntax.Expr]*sema.Type{
			lo:          sema.TI32,
			hi:          sema.TI32,
			streamIdent: sema.MakeStream(sema.TI32, 4),
			arrIdent:    sema.MakeArray(sema.TUI8, 8),
		},
		ConstVals: map[syntax.Expr]*sema.ConstVal{
			lo: {Type: sema.TI32, IntVal: big.NewInt(10)},
			hi: {Type: sema.TI32, IntVal: big.NewInt(0)},
		},
	}

	prog := ir.Lower(checked)
	body := prog.Funcs[0].Body
	r0 := body[0].(*ir.ForRangeStmt)
	if r0.RangeKind != ir.RangeInt || !r0.Descending || r0.Low == nil || r0.High == nil {
		t.Fatalf("unexpected int range: %+v", r0)
	}
	r1 := body[1].(*ir.ForRangeStmt)
	if r1.RangeKind != ir.RangeStream || r1.KeyType != sema.TI32 {
		t.Fatalf("unexpected stream range: %+v", r1)
	}
	r2 := body[2].(*ir.ForRangeStmt)
	if r2.RangeKind != ir.RangeArray || r2.KeyType != sema.TSizeT || r2.ValType != sema.TUI8 {
		t.Fatalf("unexpected array range: %+v", r2)
	}
}

func TestLowerAsyncPropagation(t *testing.T) {
	streamIdent := &syntax.IdentExpr{Name: "s"}
	leaf := &sema.FuncInstance{
		Name: "leaf",
		Decl: &syntax.FuncDecl{
			Body: syntax.FnBlock{
				Stmts: []syntax.Stmt{
					&syntax.ForRangeStmt{Key: "x", Iter: streamIdent},
				},
			},
		},
	}
	callLeaf := &syntax.CallExpr{Callee: &syntax.IdentExpr{Name: "leaf"}}
	mid := &sema.FuncInstance{
		Name: "mid",
		Decl: &syntax.FuncDecl{
			Body: syntax.FnBlock{
				Stmts: []syntax.Stmt{&syntax.ExprStmt{Expr: callLeaf}},
			},
		},
	}
	callMid := &syntax.CallExpr{Callee: &syntax.IdentExpr{Name: "mid"}}
	top := &sema.FuncInstance{
		Name: "top",
		Decl: &syntax.FuncDecl{
			Body: syntax.FnBlock{
				Stmts: []syntax.Stmt{&syntax.ExprStmt{Expr: callMid}},
			},
		},
	}
	prod := &sema.FuncInstance{
		Name:       "prod",
		IsProducer: true,
		Decl: &syntax.FuncDecl{
			Body: syntax.FnBlock{
				Stmts: []syntax.Stmt{&syntax.ForRangeStmt{Key: "x", Iter: streamIdent}},
			},
		},
	}

	checked := &sema.CheckedProgram{
		Funcs: []*sema.FuncInstance{top, mid, leaf, prod},
		ExprTypes: map[syntax.Expr]*sema.Type{
			streamIdent: sema.MakeStream(sema.TI32, 4),
		},
		CallTargets: map[*syntax.CallExpr]*sema.CallTarget{
			callLeaf: {Kind: sema.CallUserFunc, FuncInst: leaf},
			callMid:  {Kind: sema.CallUserFunc, FuncInst: mid},
		},
	}

	prog := ir.Lower(checked)
	if !prog.Funcs[0].IsAsync || !prog.Funcs[1].IsAsync || !prog.Funcs[2].IsAsync {
		t.Fatalf("expected top/mid/leaf async=true, got %v/%v/%v",
			prog.Funcs[0].IsAsync, prog.Funcs[1].IsAsync, prog.Funcs[2].IsAsync)
	}
	if prog.Funcs[3].IsAsync {
		t.Fatal("expected producer func not to be marked async")
	}
}

func TestLowerTryExprOkValueAndAccessFlags(t *testing.T) {
	errEnum := &sema.Type{
		Kind: sema.Enum,
		Name: "Err",
		EnumInfo: &sema.EnumType{
			Members: []sema.EnumMemberInfo{
				{Name: "FAIL", Value: 0},
				{Name: "OK", Value: 7},
			},
		},
	}
	call := &syntax.CallExpr{Callee: &syntax.IdentExpr{Name: "doWork"}}
	tryExpr := &syntax.TryExpr{Expr: call}

	ptrIdent := &syntax.IdentExpr{Name: "p"}
	member := &syntax.MemberExpr{Target: ptrIdent, Name: "field"}

	bsIdent := &syntax.IdentExpr{Name: "bs"}
	idx := &syntax.IndexExpr{Target: bsIdent, Index: &syntax.IntLitExpr{Lexeme: "2"}}

	callee := &sema.FuncInstance{
		Name:    "doWork",
		Returns: []sema.ReturnInfo{{Type: errEnum}},
	}
	caller := &sema.FuncInstance{
		Name: "run",
		Decl: &syntax.FuncDecl{
			Body: syntax.FnBlock{
				Stmts: []syntax.Stmt{
					&syntax.ExprStmt{Expr: tryExpr},
					&syntax.ExprStmt{Expr: member},
					&syntax.ExprStmt{Expr: idx},
				},
			},
		},
	}

	checked := &sema.CheckedProgram{
		Funcs: []*sema.FuncInstance{callee, caller},
		ExprTypes: map[syntax.Expr]*sema.Type{
			call:     errEnum,
			tryExpr:  sema.TVoid,
			ptrIdent: sema.MakePointer(sema.TI32, false),
			member:   sema.TI32,
			bsIdent:  sema.MakeBitset(8, false),
			idx:      sema.TBool,
		},
		CallTargets: map[*syntax.CallExpr]*sema.CallTarget{
			call: {Kind: sema.CallUserFunc, FuncInst: callee},
		},
	}

	prog := ir.Lower(checked)
	body := prog.Funcs[1].Body
	te := body[0].(*ir.ExprStmt).Expr.(*ir.TryExpr)
	if !te.HasOkValue || te.OkValue != 7 || te.Call == nil || !te.Call.IsTry || !te.Call.HasOkValue || te.Call.OkValue != 7 {
		t.Fatalf("unexpected TryExpr: %+v (call=%+v)", te, te.Call)
	}
	me := body[1].(*ir.ExprStmt).Expr.(*ir.MemberExpr)
	if !me.AutoDeref {
		t.Fatal("expected MemberExpr.AutoDeref == true for pointer base")
	}
	ie := body[2].(*ir.ExprStmt).Expr.(*ir.IndexExpr)
	if !ie.IsBitset {
		t.Fatal("expected IndexExpr.IsBitset == true for bitset target")
	}
}

func TestEliminateDeadCode(t *testing.T) {
	usedInst := &sema.FuncInstance{Name: "used", CName: "used"}
	unusedInst := &sema.FuncInstance{Name: "unused", CName: "unused"}
	mainInst := &sema.FuncInstance{Name: "main", CName: "main"}
	callUsed := &syntax.CallExpr{Callee: &syntax.IdentExpr{Name: "used"}}

	checked := &sema.CheckedProgram{
		PkgName: "main",
		Funcs:   []*sema.FuncInstance{mainInst, usedInst, unusedInst},
		CallTargets: map[*syntax.CallExpr]*sema.CallTarget{
			callUsed: {Kind: sema.CallUserFunc, FuncInst: usedInst},
		},
	}
	mainInst.Decl = &syntax.FuncDecl{
		Name: "main",
		Body: syntax.FnBlock{Stmts: []syntax.Stmt{&syntax.ExprStmt{Expr: callUsed}}},
	}
	usedInst.Decl = &syntax.FuncDecl{Name: "used"}
	unusedInst.Decl = &syntax.FuncDecl{Name: "unused"}

	prog := ir.Lower(checked)
	if len(prog.Funcs) != 3 {
		t.Fatalf("expected 3 funcs before DCE, got %d", len(prog.Funcs))
	}
	prog.EliminateDeadCode()
	if len(prog.Funcs) != 2 {
		t.Fatalf("expected 2 funcs after DCE, got %d", len(prog.Funcs))
	}
	for _, fn := range prog.Funcs {
		if fn.Name == "unused" {
			t.Fatal("expected unused function to be eliminated by DCE")
		}
	}
}
