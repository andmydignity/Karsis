package ts

import (
	"strings"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func assertR5ContainsAll(t *testing.T, haystack string, needles ...string) {
	t.Helper()
	for _, n := range needles {
		if !strings.Contains(haystack, n) {
			t.Fatalf("missing %q in:\n%s", n, haystack)
		}
	}
}

func TestR5DeferBeforeEnsureAndTryNamedReturns(t *testing.T) {
	e := newCovEmitter()
	errT := &sema.Type{
		Kind: sema.Enum,
		Name: "MyErr",
		EnumInfo: &sema.EnumType{
			Members: []sema.EnumMemberInfo{
				{Name: "FAIL", Value: 0},
				{Name: "OK", Value: 1},
			},
		},
	}
	e.retTypes = []*sema.Type{sema.TI32, errT}
	e.retNames = []string{"out", "err"}
	cond := &ir.LitExpr{Kind: ir.LitBool, BoolVal: true}
	cond.Typ = sema.TBool
	e.curFn = &ir.Func{
		Contracts: []ir.ContractClause{
			{Kind: ir.ContractEnsure, Predicates: []ir.Expr{cond}},
		},
	}
	e.defers = [][][]ir.Stmt{{{
		&ir.ExprStmt{Expr: &ir.IdentExpr{Name: "cleanup"}},
	}}}
	e.deferFlags = map[int]string{0: ""}

	e.emitTryErrCheck("e0", 0, false, errT)
	out := e.String()
	// Bug 8: OK value must be 1, not hardcoded 0
	if !strings.Contains(out, "if (e0 !== 1)") {
		t.Fatalf("expected enum OK value 1 in try check:\n%s", out)
	}
	// Bug 3: named returns assigned before ensure, defer flushed before ensure
	assignPos := strings.Index(out, "err = e0;")
	deferPos := strings.Index(out, "cleanup;")
	ensurePos := strings.Index(out, "ensure contract violated")
	if assignPos < 0 || deferPos < 0 || ensurePos < 0 {
		t.Fatalf("missing expected statements in try check:\n%s", out)
	}
	if !(assignPos < deferPos && deferPos < ensurePos) {
		t.Fatalf("expected order assign < defer < ensure, got %d, %d, %d in:\n%s", assignPos, deferPos, ensurePos, out)
	}
}

func TestR5AbsIntAndFClampHelpers(t *testing.T) {
	e := newCovEmitter()
	// math.abs[i32]
	i32Arg := &ir.LitExpr{Kind: ir.LitInt, Lexeme: "-5"}
	i32Arg.Typ = sema.TI32
	ctI32 := &sema.CallTarget{
		Kind:     sema.CallStdFunc,
		StdFunc:  &sema.StdFunc{Pkg: "math", Name: "abs"},
		TypeArgs: []sema.GenArg{{Type: sema.TI32}},
	}
	if got := e.emitStdCall(&ir.CallExpr{Target: ctI32, Args: []ir.Expr{i32Arg}}, ctI32, "math", "abs", []string{"-5"}); !strings.Contains(got, "rt.karsisAbsInt(-5, -2147483648)") {
		t.Fatalf("abs[i32] = %q, want rt.karsisAbsInt(-5, -2147483648)", got)
	}
	// math.abs[i64]
	i64Arg := &ir.LitExpr{Kind: ir.LitInt, Lexeme: "-5"}
	i64Arg.Typ = sema.TI64
	ctI64 := &sema.CallTarget{
		Kind:     sema.CallStdFunc,
		StdFunc:  &sema.StdFunc{Pkg: "math", Name: "abs"},
		TypeArgs: []sema.GenArg{{Type: sema.TI64}},
	}
	if got := e.emitStdCall(&ir.CallExpr{Target: ctI64, Args: []ir.Expr{i64Arg}}, ctI64, "math", "abs", []string{"-5n"}); !strings.Contains(got, "rt.karsisAbsBig(-5n)") {
		t.Fatalf("abs[i64] = %q, want rt.karsisAbsBig(-5n)", got)
	}
	// math.clamp[f64]
	ctFC := &sema.CallTarget{
		Kind:     sema.CallStdFunc,
		StdFunc:  &sema.StdFunc{Pkg: "math", Name: "clamp"},
		TypeArgs: []sema.GenArg{{IsType: true, Type: sema.TDouble}},
	}
	fcCall := &ir.CallExpr{Target: ctFC}
	fcCall.Typ = sema.TDouble
	if got := e.emitStdCall(fcCall, ctFC, "math", "clamp", []string{"1.0", "2.0", "0.5"}); got != "rt.karsisFClamp(1.0, 2.0, 0.5)" {
		t.Fatalf("clamp = %q, want rt.karsisFClamp(1.0, 2.0, 0.5)", got)
	}

	assertR5ContainsAll(t, RuntimeTS,
		"export function karsisAbsInt(",
		"if (x === minVal) karsisFault(\"overflow\");",
		"if (x === -9223372036854775808n) karsisFault(\"overflow\");",
		"export function karsisFClamp(",
		"lo > hi) return NaN;",
	)
}

func TestR5BitsetIndexAssignMaskAndSingleEval(t *testing.T) {
	e := newCovEmitter()
	bsT := &sema.Type{Kind: sema.Bitset, Len: 5}
	baseCall := &ir.CallExpr{
		Callee: &ir.IdentExpr{Name: "getObj"},
		Target: &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: &sema.FuncInstance{Name: "getObj"}},
	}
	baseCall.Typ = &sema.Type{Kind: sema.Struct, Name: "Obj"}
	base := &ir.MemberExpr{Base: baseCall, Name: "bs"}
	base.Typ = bsT
	idx := &ir.LitExpr{Kind: ir.LitInt, Lexeme: "1"}
	idx.Typ = sema.TSizeT
	ie := &ir.IndexExpr{Target: base, Index: idx, IsBitset: true}
	ie.Typ = sema.TBool
	rhs := &ir.LitExpr{Kind: ir.LitBool, BoolVal: true}
	rhs.Typ = sema.TBool

	e.emitAssignStmt(&ir.AssignStmt{LHS: []ir.Expr{ie}, Op: syntax.ASSIGN, RHS: rhs})
	out := e.String()
	// Len=5 => mask 31 (0x1f)
	if !strings.Contains(out, "& 31) >>> 0") {
		t.Fatalf("expected 5-bit mask & 31 in bitset assign:\n%s", out)
	}
	if strings.Count(out, "getObj()") != 1 {
		t.Fatalf("expected single eval of getObj() in bitset assign:\n%s", out)
	}
}

func TestR5SingleEvalIndexSliceAndSwap(t *testing.T) {
	e := newCovEmitter()
	viewT := sema.MakeView(sema.TI32, false)
	mkView := &ir.CallExpr{
		Callee: &ir.IdentExpr{Name: "mkV"},
		Target: &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: &sema.FuncInstance{Name: "mkV"}},
	}
	mkView.Typ = viewT
	idx := &ir.LitExpr{Kind: ir.LitInt, Lexeme: "2"}
	idx.Typ = sema.TSizeT
	ie := &ir.IndexExpr{Target: mkView, Index: idx}
	ie.Typ = sema.TI32

	gotIdx := e.emitExpr(ie)
	if strings.Count(gotIdx, "mkV()") != 1 || !strings.Contains(gotIdx, "=>") {
		t.Fatalf("expected IIFE single-eval for View IndexExpr, got: %s", gotIdx)
	}

	se := &ir.SliceExpr{Target: mkView, Low: idx}
	se.Typ = viewT
	gotSlice := e.emitExpr(se)
	if strings.Count(gotSlice, "mkV()") != 1 || !strings.Contains(gotSlice, "=>") {
		t.Fatalf("expected IIFE single-eval for View SliceExpr, got: %s", gotSlice)
	}

	// slice.swap with non-ident IndexExpr
	arrT := &sema.Type{Kind: sema.Array, Elem: sema.TI32, Len: 4}
	mkArr := &ir.CallExpr{
		Callee: &ir.IdentExpr{Name: "mkA"},
		Target: &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: &sema.FuncInstance{Name: "mkA"}},
	}
	mkArr.Typ = arrT
	i0 := &ir.IndexExpr{Target: mkArr, Index: idx}
	i0.Typ = sema.TI32
	i1 := &ir.IndexExpr{Target: &ir.IdentExpr{Name: "arr"}, Index: idx}
	i1.Typ = sema.TI32
	u0 := &ir.UnaryExpr{Op: syntax.AMP, Operand: i0}
	u1 := &ir.UnaryExpr{Op: syntax.AMP, Operand: i1}
	ct := &sema.CallTarget{Kind: sema.CallStdFunc, StdFunc: &sema.StdFunc{Pkg: "slice", Name: "swap"}}
	swapCall := &ir.CallExpr{Target: ct, Args: []ir.Expr{u0, u1}}
	gotSwap := e.emitStdCall(swapCall, ct, "slice", "swap", []string{"", ""})
	if strings.Count(gotSwap, "mkA()") != 1 || !strings.Contains(gotSwap, "=>") {
		t.Fatalf("expected IIFE single-eval for slice.swap, got: %s", gotSwap)
	}
}

func TestR5RuntimeFmtRadixAndStrBufBytes(t *testing.T) {
	assertR5ContainsAll(t, RuntimeTS,
		"if (base < 2 || base > 36) return [0, 2];",
		"private bytes: number[] = [];",
		"return this.bytes.length;",
	)
}

func TestR5MemberLenPointerToArray(t *testing.T) {
	e := newCovEmitter()
	arrT := &sema.Type{Kind: sema.Array, Elem: sema.TI32, Len: 10}
	ptrArrT := sema.MakePointer(arrT, false)
	base := &ir.IdentExpr{Name: "p"}
	base.Typ = ptrArrT
	me := &ir.MemberExpr{Base: base, Name: "len"}
	me.Typ = sema.TSizeT
	if got := e.emitExpr(me); got != "p.value.length" {
		t.Fatalf("(*T[N]).len = %q, want p.value.length", got)
	}
}
