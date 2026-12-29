package ir_test

import (
	"math/big"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func lowerSingleFunc(checked *sema.CheckedProgram, stmts ...syntax.Stmt) *ir.Func {
	if len(checked.Funcs) == 0 {
		checked.Funcs = []*sema.FuncInstance{{
			Name: "f",
			Decl: &syntax.FuncDecl{
				Body: syntax.FnBlock{Stmts: stmts},
			},
		}}
	}
	prog := ir.Lower(checked)
	return prog.Funcs[0]
}

func exprStmtAt(t *testing.T, fn *ir.Func, idx int) ir.Expr {
	t.Helper()
	es, ok := fn.Body[idx].(*ir.ExprStmt)
	if !ok {
		t.Fatalf("stmt[%d]: expected *ir.ExprStmt, got %T", idx, fn.Body[idx])
	}
	return es.Expr
}

func TestLowerExprKinds(t *testing.T) {
	pos := syntax.Pos{Line: 1, Column: 1}
	localID := &syntax.IdentExpr{Pos: pos, Name: "x"}
	constID := &syntax.IdentExpr{Pos: pos, Name: "K"}
	genConstID := &syntax.IdentExpr{Pos: pos, Name: "N"}
	thisExpr := &syntax.ThisExpr{Pos: pos}

	litInt := &syntax.IntLitExpr{Pos: pos, Lexeme: "42"}
	litFloat := &syntax.FloatLitExpr{Pos: pos, Lexeme: "3.14"}
	litBool := &syntax.BoolLitExpr{Pos: pos, Value: true}
	litChar := &syntax.CharLitExpr{Pos: pos, Lexeme: "'a'"}
	litStr := &syntax.StringLitExpr{Pos: pos, Lexeme: `"hi"`}
	litNil := &syntax.NilExpr{Pos: pos}

	unaryNeg := &syntax.UnaryExpr{Pos: pos, Op: syntax.MINUS, Operand: localID}
	unaryDeref := &syntax.UnaryExpr{Pos: pos, Op: syntax.STAR, Operand: localID}
	binAdd := &syntax.BinaryExpr{Pos: pos, Op: syntax.PLUS, Left: litInt, Right: localID}

	arrID := &syntax.IdentExpr{Pos: pos, Name: "arr"}
	idxExpr := &syntax.IndexExpr{Pos: pos, Target: arrID, Index: litInt}
	sliceExpr := &syntax.SliceExpr{Pos: pos, Target: arrID, Low: litInt, High: localID}
	memberExpr := &syntax.MemberExpr{Pos: pos, Target: localID, Name: "len"}
	convExpr := &syntax.ConversionExpr{Pos: pos, Expr: litInt}
	compLit := &syntax.CompositeLitExpr{
		Pos:   pos,
		Type:  &syntax.NamedType{Name: "Point"},
		Elems: []syntax.Expr{litInt, localID},
	}
	declassExpr := &syntax.DeclassifyExpr{Pos: pos, Expr: localID}
	rangeExpr := &syntax.RangeExpr{Pos: pos, Low: litInt, High: localID}
	sizeOfExpr := &syntax.SizeAlignExpr{
		Pos:  pos,
		Op:   syntax.SIZEOF,
		Type: &syntax.FundamentalType{Kind: syntax.KW_I32},
	}
	alignOfExpr := &syntax.SizeAlignExpr{
		Pos:  pos,
		Op:   syntax.ALIGNOF,
		Type: &syntax.FundamentalType{Kind: syntax.KW_UI64},
	}
	boundExpr := &syntax.TypeBoundExpr{Pos: pos, Kind: syntax.KW_I32, Bound: "max"}
	rawFallback := &syntax.ChainedCmpExpr{Pos: pos}

	errEnum := &sema.Type{
		Kind: sema.Enum,
		Name: "Err",
		EnumInfo: &sema.EnumType{
			Members: []sema.EnumMemberInfo{
				{Name: "FAIL", Value: 1},
				{Name: "OK", Value: 0},
			},
		},
	}
	tryInner := &syntax.IdentExpr{Pos: pos, Name: "res"}
	tryExpr := &syntax.TryExpr{Pos: pos, Expr: tryInner}

	stmts := []syntax.Stmt{
		&syntax.ExprStmt{Expr: localID},
		&syntax.ExprStmt{Expr: constID},
		&syntax.ExprStmt{Expr: genConstID},
		&syntax.ExprStmt{Expr: thisExpr},
		&syntax.ExprStmt{Expr: litInt},
		&syntax.ExprStmt{Expr: litFloat},
		&syntax.ExprStmt{Expr: litBool},
		&syntax.ExprStmt{Expr: litChar},
		&syntax.ExprStmt{Expr: litStr},
		&syntax.ExprStmt{Expr: litNil},
		&syntax.ExprStmt{Expr: unaryNeg},
		&syntax.ExprStmt{Expr: unaryDeref},
		&syntax.ExprStmt{Expr: binAdd},
		&syntax.ExprStmt{Expr: idxExpr},
		&syntax.ExprStmt{Expr: sliceExpr},
		&syntax.ExprStmt{Expr: memberExpr},
		&syntax.ExprStmt{Expr: convExpr},
		&syntax.ExprStmt{Expr: compLit},
		&syntax.ExprStmt{Expr: declassExpr},
		&syntax.ExprStmt{Expr: tryExpr},
		&syntax.ExprStmt{Expr: rangeExpr},
		&syntax.ExprStmt{Expr: sizeOfExpr},
		&syntax.ExprStmt{Expr: alignOfExpr},
		&syntax.ExprStmt{Expr: boundExpr},
		&syntax.ExprStmt{Expr: rawFallback},
	}

	fi := &sema.FuncInstance{
		Name: "allExprs",
		TypeEnv: map[string]sema.GenArg{
			"N": {HasInt: true, IntVal: big.NewInt(16)},
		},
		Decl: &syntax.FuncDecl{Body: syntax.FnBlock{Stmts: stmts}},
	}
	checked := &sema.CheckedProgram{
		Funcs: []*sema.FuncInstance{fi},
		ExprTypes: map[syntax.Expr]*sema.Type{
			localID:     sema.MakeSecret(sema.TI32),
			constID:     sema.TI32,
			arrID:       sema.MakeArray(sema.TI32, 4),
			idxExpr:     sema.TI32,
			sliceExpr:   sema.MakeView(sema.TI32, false),
			memberExpr:  sema.TSizeT,
			convExpr:    sema.TI64,
			compLit:     sema.TI32,
			declassExpr: sema.TI32,
			tryInner:    errEnum,
			tryExpr:     sema.TVoid,
			sizeOfExpr:  sema.TSizeT,
			alignOfExpr: sema.TSizeT,
			boundExpr:   sema.TI32,
			rawFallback: sema.TBool,
		},
		ConstVals: map[syntax.Expr]*sema.ConstVal{
			constID: {Type: sema.TI32, IntVal: big.NewInt(7)},
		},
	}

	fn := lowerSingleFunc(checked)

	// IdentExpr: local (secret), const, generic const param substitution, this
	id0, ok := exprStmtAt(t, fn, 0).(*ir.IdentExpr)
	if !ok || id0.Name != "x" || id0.IsConst || !id0.IsSecret {
		t.Fatalf("unexpected local IdentExpr: %#v", exprStmtAt(t, fn, 0))
	}
	id1, ok := exprStmtAt(t, fn, 1).(*ir.IdentExpr)
	if !ok || id1.Name != "K" || !id1.IsConst || id1.IsSecret {
		t.Fatalf("unexpected const IdentExpr: %#v", exprStmtAt(t, fn, 1))
	}
	genLit, ok := exprStmtAt(t, fn, 2).(*ir.LitExpr)
	if !ok || genLit.Kind != ir.LitInt || genLit.Lexeme != "16" || genLit.Type() != sema.TSizeT {
		t.Fatalf("expected generic const param N -> LitInt(16, size_t), got %#v", exprStmtAt(t, fn, 2))
	}
	thisID, ok := exprStmtAt(t, fn, 3).(*ir.IdentExpr)
	if !ok || thisID.Name != "this" {
		t.Fatalf("expected IdentExpr(this), got %#v", exprStmtAt(t, fn, 3))
	}

	// LitExpr kinds: int, float, bool, char, string, nil
	wantLits := []struct {
		idx     int
		kind    ir.LitKind
		lexeme  string
		boolVal bool
	}{
		{4, ir.LitInt, "42", false},
		{5, ir.LitFloat, "3.14", false},
		{6, ir.LitBool, "", true},
		{7, ir.LitChar, "'a'", false},
		{8, ir.LitString, `"hi"`, false},
		{9, ir.LitNil, "", false},
	}
	for _, wl := range wantLits {
		le, ok := exprStmtAt(t, fn, wl.idx).(*ir.LitExpr)
		if !ok || le.Kind != wl.kind || le.Lexeme != wl.lexeme || le.BoolVal != wl.boolVal {
			t.Fatalf("stmt[%d]: got %#v, want kind=%v lexeme=%q bool=%v", wl.idx, exprStmtAt(t, fn, wl.idx), wl.kind, wl.lexeme, wl.boolVal)
		}
	}

	// UnaryExpr & DerefExpr
	ue, ok := exprStmtAt(t, fn, 10).(*ir.UnaryExpr)
	if !ok || ue.Op != syntax.MINUS {
		t.Fatalf("expected UnaryExpr(MINUS), got %#v", exprStmtAt(t, fn, 10))
	}
	if _, ok := exprStmtAt(t, fn, 11).(*ir.DerefExpr); !ok {
		t.Fatalf("expected DerefExpr for unary STAR, got %#v", exprStmtAt(t, fn, 11))
	}

	// BinaryExpr, IndexExpr, SliceExpr, MemberExpr, ConvExpr
	be, ok := exprStmtAt(t, fn, 12).(*ir.BinaryExpr)
	if !ok || be.Op != syntax.PLUS {
		t.Fatalf("expected BinaryExpr(PLUS), got %#v", exprStmtAt(t, fn, 12))
	}
	ie, ok := exprStmtAt(t, fn, 13).(*ir.IndexExpr)
	if !ok || ie.IsBitset {
		t.Fatalf("expected non-bitset IndexExpr, got %#v", exprStmtAt(t, fn, 13))
	}
	se, ok := exprStmtAt(t, fn, 14).(*ir.SliceExpr)
	if !ok || se.Target == nil || se.Low == nil || se.High == nil {
		t.Fatalf("unexpected SliceExpr: %#v", exprStmtAt(t, fn, 14))
	}
	me, ok := exprStmtAt(t, fn, 15).(*ir.MemberExpr)
	if !ok || me.Name != "len" || me.AutoDeref {
		t.Fatalf("unexpected MemberExpr: %#v", exprStmtAt(t, fn, 15))
	}
	ce, ok := exprStmtAt(t, fn, 16).(*ir.ConvExpr)
	if !ok || ce.To != sema.TI64 {
		t.Fatalf("unexpected ConvExpr: %#v", exprStmtAt(t, fn, 16))
	}

	// CompositeLitExpr, DeclassifyExpr, TryExpr, RangeExpr
	cl, ok := exprStmtAt(t, fn, 17).(*ir.CompositeLitExpr)
	if !ok || cl.TypeName != "Point" || len(cl.Elems) != 2 {
		t.Fatalf("unexpected CompositeLitExpr: %#v", exprStmtAt(t, fn, 17))
	}
	if _, ok := exprStmtAt(t, fn, 18).(*ir.DeclassifyExpr); !ok {
		t.Fatalf("expected DeclassifyExpr, got %#v", exprStmtAt(t, fn, 18))
	}
	te, ok := exprStmtAt(t, fn, 19).(*ir.TryExpr)
	if !ok || te.Call != nil || !te.HasOkValue || te.OkValue != 0 {
		t.Fatalf("unexpected TryExpr: %#v", exprStmtAt(t, fn, 19))
	}
	re, ok := exprStmtAt(t, fn, 20).(*ir.RangeExpr)
	if !ok || re.Low == nil || re.High == nil {
		t.Fatalf("unexpected RangeExpr: %#v", exprStmtAt(t, fn, 20))
	}

	// SizeAlignExpr (sizeof / alignof), TypeBoundExpr, RawExpr fallback
	sz, ok := exprStmtAt(t, fn, 21).(*ir.SizeAlignExpr)
	if !ok || sz.Query != "sizeof" || sz.TargetType != sema.TI32 {
		t.Fatalf("unexpected sizeof SizeAlignExpr: %#v", exprStmtAt(t, fn, 21))
	}
	al, ok := exprStmtAt(t, fn, 22).(*ir.SizeAlignExpr)
	if !ok || al.Query != "alignof" || al.TargetType != sema.TUI64 {
		t.Fatalf("unexpected alignof SizeAlignExpr: %#v", exprStmtAt(t, fn, 22))
	}
	tb, ok := exprStmtAt(t, fn, 23).(*ir.TypeBoundExpr)
	if !ok || tb.Kind != syntax.KW_I32 || tb.Bound != "max" {
		t.Fatalf("unexpected TypeBoundExpr: %#v", exprStmtAt(t, fn, 23))
	}
	raw, ok := exprStmtAt(t, fn, 24).(*ir.RawExpr)
	if !ok || raw.Raw != rawFallback || raw.Pos() != pos || raw.Type() != sema.TBool {
		t.Fatalf("unexpected RawExpr fallback: %#v", exprStmtAt(t, fn, 24))
	}
}

func TestLowerChainedCmpOperandCounts(t *testing.T) {
	a := &syntax.IdentExpr{Name: "a"}
	b := &syntax.IdentExpr{Name: "b"}
	c := &syntax.IdentExpr{Name: "c"}
	d := &syntax.IdentExpr{Name: "d"}

	one := &syntax.ChainedCmpExpr{Operands: []syntax.Expr{a}}
	two := &syntax.ChainedCmpExpr{Operands: []syntax.Expr{a, b}, Ops: []syntax.Kind{syntax.EQ}}
	four := &syntax.ChainedCmpExpr{
		Operands: []syntax.Expr{a, b, c, d},
		Ops:      []syntax.Kind{syntax.LT, syntax.LE, syntax.LT},
	}

	checked := &sema.CheckedProgram{
		ExprTypes: map[syntax.Expr]*sema.Type{
			a: sema.TI32, b: sema.TI32, c: sema.TI32, d: sema.TI32,
			one: sema.TBool, two: sema.TBool, four: sema.TBool,
		},
	}
	fn := lowerSingleFunc(checked,
		&syntax.ExprStmt{Expr: one},
		&syntax.ExprStmt{Expr: two},
		&syntax.ExprStmt{Expr: four},
	)

	if id, ok := exprStmtAt(t, fn, 0).(*ir.IdentExpr); !ok || id.Name != "a" {
		t.Fatalf("1-operand chain: expected IdentExpr(a), got %#v", exprStmtAt(t, fn, 0))
	}
	if be, ok := exprStmtAt(t, fn, 1).(*ir.BinaryExpr); !ok || be.Op != syntax.EQ {
		t.Fatalf("2-operand chain: expected BinaryExpr(EQ), got %#v", exprStmtAt(t, fn, 1))
	}
	outer, ok := exprStmtAt(t, fn, 2).(*ir.LetExpr)
	if !ok {
		t.Fatalf("4-operand chain: expected outer LetExpr, got %#v", exprStmtAt(t, fn, 2))
	}
	outerAnd, ok := outer.Body.(*ir.BinaryExpr)
	if !ok || outerAnd.Op != syntax.LAND {
		t.Fatalf("4-operand chain: expected outer LAND, got %#v", outer.Body)
	}
	inner, ok := outerAnd.Right.(*ir.LetExpr)
	if !ok {
		t.Fatalf("4-operand chain: expected nested LetExpr, got %#v", outerAnd.Right)
	}
	innerAnd, ok := inner.Body.(*ir.BinaryExpr)
	if !ok || innerAnd.Op != syntax.LAND {
		t.Fatalf("4-operand chain: expected inner LAND, got %#v", inner.Body)
	}
}

func TestLowerConstIntCases(t *testing.T) {
	constLen := &syntax.IdentExpr{Name: "N"}
	litLen := &syntax.IntLitExpr{Lexeme: "6"}
	negLen := &syntax.UnaryExpr{Op: syntax.MINUS, Operand: &syntax.IntLitExpr{Lexeme: "4"}}

	szNil := &syntax.SizeAlignExpr{
		Op:   syntax.SIZEOF,
		Type: &syntax.ArrayType{Elem: &syntax.FundamentalType{Kind: syntax.KW_UI8}, Len: nil},
	}
	szConst := &syntax.SizeAlignExpr{
		Op:   syntax.SIZEOF,
		Type: &syntax.ArrayType{Elem: &syntax.FundamentalType{Kind: syntax.KW_UI8}, Len: constLen},
	}
	szLit := &syntax.SizeAlignExpr{
		Op:   syntax.SIZEOF,
		Type: &syntax.ArrayType{Elem: &syntax.FundamentalType{Kind: syntax.KW_UI8}, Len: litLen},
	}
	descRange := &syntax.ForRangeStmt{
		Key:  "i",
		Iter: &syntax.RangeExpr{Low: &syntax.IntLitExpr{Lexeme: "0"}, High: negLen},
	}

	checked := &sema.CheckedProgram{
		ConstVals: map[syntax.Expr]*sema.ConstVal{
			constLen: {Type: sema.TSizeT, IntVal: big.NewInt(12)},
		},
	}
	fn := lowerSingleFunc(checked,
		&syntax.ExprStmt{Expr: szNil},
		&syntax.ExprStmt{Expr: szConst},
		&syntax.ExprStmt{Expr: szLit},
		descRange,
	)

	if n := exprStmtAt(t, fn, 0).(*ir.SizeAlignExpr).TargetType.Len; n != 0 {
		t.Fatalf("nil len: got Len=%d, want 0", n)
	}
	if n := exprStmtAt(t, fn, 1).(*ir.SizeAlignExpr).TargetType.Len; n != 12 {
		t.Fatalf("ConstVals len: got Len=%d, want 12", n)
	}
	if n := exprStmtAt(t, fn, 2).(*ir.SizeAlignExpr).TargetType.Len; n != 6 {
		t.Fatalf("IntLitExpr len: got Len=%d, want 6", n)
	}
	fr := fn.Body[3].(*ir.ForRangeStmt)
	if !fr.Descending {
		t.Fatal("expected unary minus High (-4) < Low (0) to set Descending=true")
	}
}

func TestLowerCallExprsAndHelpers(t *testing.T) {
	statusEnum := &sema.Type{
		Kind: sema.Enum,
		Name: "Status",
		EnumInfo: &sema.EnumType{
			Members: []sema.EnumMemberInfo{
				{Name: "OK", Value: 5},
				{Name: "ERR", Value: 9},
			},
		},
	}

	// Structs for interface-monomorphized method resolution via varTypes.
	typeA := &sema.Type{Kind: sema.Struct, Name: "A"}
	typeB := &sema.Type{Kind: sema.Struct, Name: "B"}
	methodA := &sema.MethodInstance{Name: "run", CName: "A_run"}
	methodB := &sema.MethodInstance{Name: "run", CName: "B_run"}
	structA := &sema.StructInstance{CName: "A", Type: typeA, Methods: []*sema.MethodInstance{methodA}}
	structB := &sema.StructInstance{CName: "B", Type: typeB, Methods: []*sema.MethodInstance{methodB}}
	methodA.Owner = structA
	methodB.Owner = structB

	userFn := &sema.FuncInstance{
		Name:    "helper",
		Returns: []sema.ReturnInfo{{Type: sema.TI32}, {Type: statusEnum}},
	}
	callUser := &syntax.CallExpr{Callee: &syntax.IdentExpr{Name: "helper"}}

	sharedMethodTarget := &sema.CallTarget{Kind: sema.CallMethod, MethodInst: methodA}
	callMethod := &syntax.CallExpr{
		Callee: &syntax.MemberExpr{Target: &syntax.IdentExpr{Name: "r"}, Name: "run"},
	}

	callSliceBE := &syntax.CallExpr{Callee: &syntax.IdentExpr{Name: "toBytes"}}
	callCTBE := &syntax.CallExpr{Callee: &syntax.IdentExpr{Name: "toBytes"}}

	makeTimeCall := func(unit string) *syntax.CallExpr {
		return &syntax.CallExpr{
			Callee:   &syntax.IdentExpr{Name: "sleep"},
			TypeArgs: []syntax.TypeArg{{Type: &syntax.NamedType{Name: unit}}},
		}
	}
	callNS := makeTimeCall("NS")
	callUS := makeTimeCall("US")
	callMS := makeTimeCall("MS")
	callSEC := makeTimeCall("SEC")
	callBadUnit := makeTimeCall("DAYS")

	// Fallback OkValue from call's own expr type when ReturnTypes has no enum OK.
	callExprTypeOK := &syntax.CallExpr{Callee: &syntax.IdentExpr{Name: "rawErr"}}

	caller := &sema.FuncInstance{
		Name:   "caller",
		Params: []sema.ParamInfo{{Name: "r", Type: sema.MakePointer(typeB, false)}},
		Decl: &syntax.FuncDecl{
			Body: syntax.FnBlock{
				Stmts: []syntax.Stmt{
					&syntax.ExprStmt{Expr: callUser},
					&syntax.ExprStmt{Expr: callMethod},
					&syntax.ExprStmt{Expr: callSliceBE},
					&syntax.ExprStmt{Expr: callCTBE},
					&syntax.ExprStmt{Expr: callNS},
					&syntax.ExprStmt{Expr: callUS},
					&syntax.ExprStmt{Expr: callMS},
					&syntax.ExprStmt{Expr: callSEC},
					&syntax.ExprStmt{Expr: callBadUnit},
					&syntax.ExprStmt{Expr: callExprTypeOK},
				},
			},
		},
	}

	checked := &sema.CheckedProgram{
		Funcs:   []*sema.FuncInstance{userFn, caller},
		Structs: []*sema.StructInstance{structA, structB},
		ExprTypes: map[syntax.Expr]*sema.Type{
			callExprTypeOK: statusEnum,
		},
		CallTargets: map[*syntax.CallExpr]*sema.CallTarget{
			callUser:   {Kind: sema.CallUserFunc, FuncInst: userFn},
			callMethod: sharedMethodTarget,
			callSliceBE: {
				Kind:     sema.CallStdFunc,
				StdFunc:  &sema.StdFunc{Pkg: "slice", Name: "toBytes", Returns: []*sema.Type{sema.TVoid}},
				TypeArgs: []sema.GenArg{{EnumM: "BE"}},
			},
			callCTBE: {
				Kind:     sema.CallStdFunc,
				StdFunc:  &sema.StdFunc{Pkg: "ct", Name: "toBytes", Returns: []*sema.Type{sema.TVoid}},
				TypeArgs: []sema.GenArg{{IsType: true, Type: sema.TUI32}, {HasInt: true, IntVal: big.NewInt(1)}},
			},
		},
	}

	prog := ir.Lower(checked)
	fn := prog.Funcs[1]

	// User func call + OkValue from last ReturnType
	cUser := exprStmtAt(t, fn, 0).(*ir.CallExpr)
	if len(cUser.ReturnTypes) != 2 || !cUser.HasOkValue || cUser.OkValue != 5 {
		t.Fatalf("unexpected user call: %+v", cUser)
	}

	// Interface-monomorphized method resolution via varTypes (pointer to B) without mutating shared target
	cMethod := exprStmtAt(t, fn, 1).(*ir.CallExpr)
	if cMethod.Target == nil || cMethod.Target.MethodInst != methodB {
		t.Fatalf("expected resolved MethodInst=B.run, got %+v", cMethod.Target)
	}
	if sharedMethodTarget.MethodInst != methodA {
		t.Fatal("shared CallTarget must not be mutated during lowering")
	}

	// Stdlib calls with isBigEndianArg (enum member "BE" and second arg int 1 after type arg)
	cSlice := exprStmtAt(t, fn, 2).(*ir.CallExpr)
	if cSlice.StdPkg != "slice" || cSlice.StdName != "toBytes" || !cSlice.IsBigEndian {
		t.Fatalf("unexpected slice.toBytes call: %+v", cSlice)
	}
	cCT := exprStmtAt(t, fn, 3).(*ir.CallExpr)
	if cCT.StdPkg != "ct" || cCT.StdName != "toBytes" || !cCT.IsBigEndian {
		t.Fatalf("unexpected ct.toBytes call: %+v", cCT)
	}

	// timeUnitNanos cases
	wantUnits := []struct {
		idx int
		has bool
		ns  int64
	}{
		{4, true, 1},
		{5, true, 1000},
		{6, true, 1000000},
		{7, true, 1000000000},
		{8, false, 0},
	}
	for _, wu := range wantUnits {
		c := exprStmtAt(t, fn, wu.idx).(*ir.CallExpr)
		if c.HasTimeUnit != wu.has || c.TimeUnitNanos != wu.ns {
			t.Fatalf("stmt[%d]: got HasTimeUnit=%v TimeUnitNanos=%d, want %v/%d", wu.idx, c.HasTimeUnit, c.TimeUnitNanos, wu.has, wu.ns)
		}
	}

	// Fallback OkValue from call's own expression type
	cFallback := exprStmtAt(t, fn, 9).(*ir.CallExpr)
	if !cFallback.HasOkValue || cFallback.OkValue != 5 {
		t.Fatalf("expected fallback OkValue=5 from ExprTypes, got %+v", cFallback)
	}
}
