package c17

import (
	"strings"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func TestR6LetExprSecretUsesBlockCleanup(t *testing.T) {
	g := newCovEdgeGen(false)
	g.exitStack = [][]exitEntry{nil}
	secT := sema.MakeSecret(sema.TI32)
	val := covLitInt("7", secT)
	body := covIdent("tmpSec", secT)
	le := &ir.LetExpr{Name: "tmpSec", Value: val, Body: body}
	le.Typ = secT

	var b strings.Builder
	_ = g.emitLetExprC(&b, le, nil)
	if len(g.retWipes) != 0 {
		t.Fatalf("expected secret let-expr to avoid registerRetWipe, got retWipes=%v", g.retWipes)
	}
	if len(g.exitStack[0]) != 1 {
		t.Fatalf("expected 1 block-scoped cleanup entry, got %d", len(g.exitStack[0]))
	}
	if !strings.Contains(g.exitStack[0][0].cln, "KARSIS_CLEANUP_POP") {
		t.Fatalf("expected KARSIS_CLEANUP_POP in block cleanup, got %q", g.exitStack[0][0].cln)
	}
}

func TestR6ForRangeTempVecRegistersCleanup(t *testing.T) {
	g := newCovEdgeGen(false)
	g.exitStack = [][]exitEntry{nil}
	vecT := sema.MakeVec(sema.TI32, false)
	call := &ir.CallExpr{
		Callee: covIdent("makeVec", sema.TVoid),
		Target: &sema.CallTarget{
			Kind: sema.CallUserFunc,
			FuncInst: &sema.FuncInstance{
				Name:    "makeVec",
				CName:   "makeVec",
				Returns: []sema.ReturnInfo{{Type: vecT}},
			},
		},
	}
	call.Typ = vecT
	s := &ir.ForRangeStmt{
		RangeKind: ir.RangeVec,
		Iter:      call,
		ValName:   "v",
	}

	var b strings.Builder
	g.emitForRange(&b, s)
	if len(g.exitStack[0]) != 1 {
		t.Fatalf("expected temp vec in for-range to register cleanup, got %d entries", len(g.exitStack[0]))
	}
	if !strings.Contains(g.exitStack[0][0].cln, "_free(&") {
		t.Fatalf("expected vec free cleanup, got %q", g.exitStack[0][0].cln)
	}
}

func TestR6BitsetShiftAndIndexAssignEvalLHSOnce(t *testing.T) {
	g := newCovEdgeGen(true)
	bsT := sema.MakeBitset(32, false)
	callLHS := &ir.CallExpr{
		Callee: covIdent("getBS", sema.TVoid),
		Target: &sema.CallTarget{
			Kind: sema.CallUserFunc,
			FuncInst: &sema.FuncInstance{
				Name:    "getBS",
				CName:   "getBS",
				Returns: []sema.ReturnInfo{{Type: bsT}},
			},
		},
	}
	callLHS.Typ = bsT

	var b strings.Builder
	g.emitAssignStmt(&b, &ir.AssignStmt{
		LHS: []ir.Expr{callLHS},
		Op:  syntax.SHL_EQ,
		RHS: covLitInt("1", sema.TUI32),
	})
	out := b.String()
	if strings.Count(out, "getBS(") != 1 {
		t.Fatalf("expected getBS() evaluated once in bitset <<=, got:\n%s", out)
	}
	if !strings.Contains(out, "*KARSIS_BSP_") {
		t.Fatalf("expected cached pointer temp in bitset <<=, got:\n%s", out)
	}

	b.Reset()
	ie := &ir.IndexExpr{
		Target:   callLHS,
		Index:    covLitInt("3", sema.TSizeT),
		IsBitset: true,
	}
	ie.Typ = sema.TBool
	g.emitBitsetIndexAssign(&b, ie, &ir.LitExpr{Kind: ir.LitBool, BoolVal: true})
	out = b.String()
	if strings.Count(out, "getBS(") != 1 {
		t.Fatalf("expected getBS() evaluated once in bitset index assign, got:\n%s", out)
	}
	if !strings.Contains(out, "KARSIS_BSWP_") {
		t.Fatalf("expected cached pointer temp in bitset index assign, got:\n%s", out)
	}
}

func TestR6HardenedRvalueNullableReceiver(t *testing.T) {
	g := newCovEdgeGen(true)
	structT := &sema.Type{
		Kind:       sema.Struct,
		Name:       "Foo",
		StructInfo: &sema.StructType{},
	}
	optT := sema.MakeNullable(structT)
	callBase := &ir.CallExpr{
		Callee: covIdent("getOptFoo", sema.TVoid),
		Target: &sema.CallTarget{
			Kind: sema.CallUserFunc,
			FuncInst: &sema.FuncInstance{
				Name:    "getOptFoo",
				CName:   "getOptFoo",
				Returns: []sema.ReturnInfo{{Type: optT}},
			},
		},
	}
	callBase.Typ = optT
	mi := &sema.MethodInstance{
		Name:  "bar",
		CName: "Foo_bar",
		Owner: &sema.StructInstance{Type: structT},
	}
	me := &ir.MemberExpr{Base: callBase, Name: "bar"}
	call := &ir.CallExpr{
		Callee: me,
		Target: &sema.CallTarget{Kind: sema.CallMethod, MethodInst: mi},
	}
	call.Typ = sema.TVoid

	var b strings.Builder
	_ = g.emitMethodCall(&b, call, call.Target)
	out := b.String()
	if strings.Contains(out, "*OPT_") && strings.Contains(out, "&(") {
		t.Fatalf("must not take address of rvalue nullable receiver:\n%s", out)
	}
	if !strings.Contains(out, ".valid != 1u") {
		t.Fatalf("expected value-temp valid check for rvalue nullable receiver:\n%s", out)
	}
}

func TestR6TiledContainerOverflowChecks(t *testing.T) {
	elemT := &sema.Type{
		Kind: sema.Struct,
		Name: "TileRec",
		StructInfo: &sema.StructType{
			Fields: []sema.StructField{
				{Name: "x", Type: sema.TI32},
				{Name: "meta", Type: sema.TI64, Cold: true},
			},
		},
	}
	g := newCovEdgeGen(false)
	var b strings.Builder
	g.emitTiledVecWrapper(&b, sema.MakeVec(elemT, false))
	vecOut := b.String()
	for _, want := range []string{
		"if (n > SIZE_MAX - 7u) KARSIS_FAULT_UNWIND();",
		"if (chunks > SIZE_MAX / sizeof(",
		"if (nc > SIZE_MAX / sizeof(",
		"if (v->cap > SIZE_MAX / 2u) KARSIS_FAULT_UNWIND();",
	} {
		if !strings.Contains(vecOut, want) {
			t.Fatalf("missing %q in tiled vec wrapper:\n%s", want, vecOut)
		}
	}

	b.Reset()
	g.emitTiledSlotWrapper(&b, sema.MakeSlot(elemT, false))
	slotOut := b.String()
	for _, want := range []string{
		"if (a->cap > SIZE_MAX / 2u) KARSIS_FAULT_UNWIND();",
		"if (nc > SIZE_MAX - 7u) KARSIS_FAULT_UNWIND();",
		"if (chunks > SIZE_MAX / sizeof(",
		"if (nc > SIZE_MAX / sizeof(",
	} {
		if !strings.Contains(slotOut, want) {
			t.Fatalf("missing %q in tiled slot wrapper:\n%s", want, slotOut)
		}
	}
}

func TestR6SecretLargeBitsetIndexBarriers(t *testing.T) {
	g := newCovEdgeGen(false)
	secBS := sema.MakeBitset(128, true)
	ie := &ir.IndexExpr{
		Target:   covIdent("sb", secBS),
		Index:    covLitInt("10", sema.TSizeT),
		IsBitset: true,
	}
	ie.Typ = sema.TBool

	var b strings.Builder
	read := g.emitIndexExprC(&b, ie)
	if !strings.Contains(read, "KARSIS_SECRET_BARRIER_U64") {
		t.Fatalf("expected KARSIS_SECRET_BARRIER_U64 on secret bitset[128] read, got:\n%s", read)
	}

	b.Reset()
	g.emitBitsetIndexAssign(&b, ie, &ir.LitExpr{Kind: ir.LitBool, BoolVal: true})
	write := b.String()
	if !strings.Contains(write, "KARSIS_SECRET_BARRIER_U64") {
		t.Fatalf("expected KARSIS_SECRET_BARRIER_U64 on secret bitset[128] write, got:\n%s", write)
	}
}
