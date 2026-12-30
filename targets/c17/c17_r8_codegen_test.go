package c17

import (
	"strings"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func TestR8LibBoundaryTiledArraySpillsElement(t *testing.T) {
	enumT := &sema.Type{
		Kind: sema.Enum,
		Name: "Color",
		EnumInfo: &sema.EnumType{
			Members: []sema.EnumMemberInfo{
				{Name: "Red", Value: 0},
				{Name: "Blue", Value: 1},
			},
		},
	}
	tiledT := sema.MakeArray(enumT, 4)
	tiledT.Tiled = true

	g := newCovEdgeGen(false)
	g.emitBoundaryValueCheck(tiledT, "arr")
	out := g.bodyBuf.String()
	if strings.Contains(out, "&(KARSIS_TILED_ARR_") {
		t.Fatalf("expected tiled element spilled to temp before taking address, got:\n%s", out)
	}
	if !strings.Contains(out, "KARSIS_AE_") || !strings.Contains(out, "_get(&(arr),") {
		t.Fatalf("expected spilled AE temp from tiled _get, got:\n%s", out)
	}
}

func TestR8IsImmutLvalueGlobalAndNoDuplicateConst(t *testing.T) {
	g := newCovEdgeGen(true)
	g.prog = &sema.CheckedProgram{
		Globals: []*sema.GlobalInstance{
			{Name: "G_ARR", Type: sema.MakeArray(sema.TI32, 4)},
		},
	}
	g.varTypes = map[string]*sema.Type{}
	gArr := covIdent("G_ARR", sema.MakeArray(sema.TI32, 4))
	if !g.isImmutLvalue(gArr) {
		t.Fatalf("expected global ident to be treated as immutable lvalue")
	}
	gElem := &ir.IndexExpr{Target: gArr, Index: covLitInt("0", sema.TSizeT)}
	gElem.Typ = sema.TI32
	if !g.isImmutLvalue(gElem) {
		t.Fatalf("expected element of global array to be treated as immutable lvalue")
	}

	// Hardened index on immutable pointer must not emit duplicate "const const".
	pArrT := sema.MakePointer(sema.MakeArray(sema.TI32, 4), true)
	pIdx := &ir.IndexExpr{Target: covIdent("pa", pArrT), Index: covLitInt("0", sema.TSizeT)}
	pIdx.Typ = sema.TI32
	var b strings.Builder
	_ = g.emitIndexExprC(&b, pIdx)
	if strings.Contains(b.String(), "const const ") {
		t.Fatalf("unexpected duplicate const qualifier in:\n%s", b.String())
	}
}

func TestR8IndexExprSpillsNonLvalueTiledVecSlot(t *testing.T) {
	g := newCovEdgeGen(false)
	tiledT := sema.MakeArray(sema.TI32, 4)
	tiledT.Tiled = true
	vecT := sema.MakeVec(sema.TI32, false)
	slotT := sema.MakeSlot(sema.TI32, false)

	cases := []struct {
		name string
		ty   *sema.Type
		idx  *sema.Type
		want string
	}{
		{"tiled rvalue", tiledT, sema.TSizeT, "KARSIS_TVAL_"},
		{"vec rvalue", vecT, sema.TSizeT, "KARSIS_CVAL_"},
		{"slot rvalue", slotT, sema.TSlotHandle, "KARSIS_CVAL_"},
	}
	for _, tc := range cases {
		var b strings.Builder
		call := &ir.CallExpr{
			Callee: covIdent("mk", sema.TVoid),
			Target: &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: &sema.FuncInstance{Name: "mk", CName: "mk", Returns: []sema.ReturnInfo{{Type: tc.ty}}}},
		}
		call.Typ = tc.ty
		ix := &ir.IndexExpr{Target: call, Index: covLitInt("0", tc.idx)}
		ix.Typ = sema.TI32
		got := g.emitIndexExprC(&b, ix)
		if !strings.Contains(b.String(), tc.want) || strings.Contains(got, "&mk(") {
			t.Fatalf("%s: expected spilled temp %s without &mk(...), buf:\n%s\nexpr: %s", tc.name, tc.want, b.String(), got)
		}
	}
}

func TestR8MultiAssignTakesAddressOfPointerLHS(t *testing.T) {
	g := newCovEdgeGen(false)
	pIntT := sema.MakePointer(sema.TI32, false)
	fi := &sema.FuncInstance{
		Name:    "pair",
		CName:   "pair",
		Returns: []sema.ReturnInfo{{Type: pIntT}, {Type: sema.TI32}},
	}
	call := &ir.CallExpr{
		Callee: covIdent("pair", sema.TVoid),
		Target: &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: fi},
	}
	s := &ir.AssignStmt{
		LHS: []ir.Expr{covIdent("p", pIntT), covIdent("n", sema.TI32)},
		Op:  syntax.ASSIGN,
		RHS: call,
	}
	var b strings.Builder
	g.emitMultiAssign(&b, s, call)
	out := b.String()
	if !strings.Contains(out, "pair(&p, &n)") {
		t.Fatalf("expected &p passed to multi-return callee, got:\n%s", out)
	}
}

func TestR8EmitCTCmpInt128EvaluatesOperandsOnce(t *testing.T) {
	for _, op := range []syntax.Kind{syntax.EQ, syntax.NE, syntax.LT, syntax.GT, syntax.LE, syntax.GE} {
		got := emitCTCmp(op, sema.TI64, sema.TUI64, "side_l()", "side_r()")
		if !strings.Contains(got, "__int128") {
			t.Fatalf("op %v: expected __int128 in %q", op, got)
		}
		if c := strings.Count(got, "side_l()"); c != 1 {
			t.Fatalf("op %v: expected side_l() evaluated once, got %d in %q", op, c, got)
		}
		if c := strings.Count(got, "side_r()"); c != 1 {
			t.Fatalf("op %v: expected side_r() evaluated once, got %d in %q", op, c, got)
		}
	}
}

func TestR8VariadicSecretVargsWiped(t *testing.T) {
	g := newCovEdgeGen(false)
	g.exitStack = [][]exitEntry{{}}
	secU8 := sema.MakeSecret(sema.TUI8)
	varView := sema.MakeView(secU8, true)
	fi := &sema.FuncInstance{
		Name:   "take",
		CName:  "take",
		Decl:   &syntax.FuncDecl{Params: []syntax.Param{{Name: "xs", IsVariadic: true}}},
		Params: []sema.ParamInfo{{Name: "xs", Type: varView}},
	}
	call := &ir.CallExpr{
		Callee: covIdent("take", sema.TVoid),
		Args:   []ir.Expr{covIdent("a", secU8), covIdent("b", secU8)},
		Target: &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: fi},
	}
	var b strings.Builder
	_ = g.emitCallExpr(&b, call, nil)
	if len(g.exitStack[0]) == 0 || !strings.Contains(g.exitStack[0][0].cln, "KARSIS_WIPE_BYTES(&KARSIS_VARGS_") {
		t.Fatalf("expected VARGS cleanup wipe registered, got exitStack=%+v buf=%s", g.exitStack[0], b.String())
	}
}

func TestR8StrBufEvaluatesReceiverOnce(t *testing.T) {
	strBufT := &sema.Type{
		Kind:    sema.Struct,
		PkgPath: "conv",
		Name:    "StrBuf",
		Len:     16,
	}
	cases := []struct {
		method string
		targs  []sema.GenArg
		args   []ir.Expr
	}{
		{"conv.StrBuf.reset", nil, nil},
		{"conv.StrBuf.str", nil, []ir.Expr{covLitInt("0", sema.MakeView(sema.TChar, true))}},
		{"conv.StrBuf.ch", nil, []ir.Expr{covLitInt("65", sema.TChar)}},
		{"conv.StrBuf.fmt", []sema.GenArg{{Type: sema.TI64}}, []ir.Expr{covLitInt("7", sema.TI64)}},
		{"conv.StrBuf.fmtRadix", nil, []ir.Expr{covLitInt("15", sema.TUI64), covLitInt("16", sema.TUI8)}},
		{"conv.StrBuf.fmtFloat", nil, []ir.Expr{covLitInt("1", sema.TDouble), covLitInt("2", sema.TUI8)}},
	}
	for _, tc := range cases {
		g := newCovEdgeGen(false)
		recvCall := &ir.CallExpr{
			Callee: covIdent("get_sb", sema.TVoid),
			Target: &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: &sema.FuncInstance{Name: "get_sb", CName: "get_sb", Returns: []sema.ReturnInfo{{Type: strBufT}}}},
		}
		recvCall.Typ = strBufT
		call := &ir.CallExpr{
			Callee: &ir.MemberExpr{Base: recvCall, Name: "m"},
			Args:   tc.args,
			Target: &sema.CallTarget{Kind: sema.CallBuiltinMethod, MethodName: tc.method, TypeArgs: tc.targs},
		}
		var b strings.Builder
		expr := g.emitBuiltinMethodCall(&b, call, call.Target)
		full := b.String() + expr
		if c := strings.Count(full, "get_sb()"); c != 1 {
			t.Fatalf("%s: expected receiver get_sb() evaluated once, got %d in:\n%s", tc.method, c, full)
		}
	}
}

func TestR8CTShrSignedNarrowZeroExtends(t *testing.T) {
	cases := []struct {
		ty   *sema.Type
		want string
	}{
		{sema.TI8, "(uint64_t)(uint8_t)(x)"},
		{sema.TI16, "(uint64_t)(uint16_t)(x)"},
		{sema.TI32, "(uint64_t)(uint32_t)(x)"},
		{sema.TI64, "(uint64_t)(x)"},
	}
	for _, tc := range cases {
		g := newCovEdgeGen(false)
		ct := &sema.CallTarget{
			Kind:     sema.CallStdFunc,
			TypeArgs: []sema.GenArg{{Type: tc.ty}},
		}
		call := &ir.CallExpr{
			StdPkg:  "ct",
			StdName: "shr",
			Args:    []ir.Expr{covIdent("x", tc.ty), covLitInt("1", sema.TUI8)},
			Target:  ct,
		}
		var b strings.Builder
		got := g.emitStdCtCall(&b, call, ct, "shr")
		if !strings.Contains(got, tc.want) {
			t.Fatalf("ct.shr(%s) = %q, want cast %q", tc.ty.Canonical(), got, tc.want)
		}
	}
}
