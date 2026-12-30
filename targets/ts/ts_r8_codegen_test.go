package ts

import (
	"strings"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func TestR8DeferRunsBeforeEnsureOnFallthrough(t *testing.T) {
	e := newCovEmitter()
	fn := &ir.Func{
		Name: "f",
		Contracts: []ir.ContractClause{
			{Kind: ir.ContractEnsure, Predicates: []ir.Expr{&ir.IdentExpr{Name: "ENSURE_MARKER"}}},
		},
		Body: []ir.Stmt{
			&ir.DeferStmt{
				Body: []ir.Stmt{
					&ir.ExprStmt{Expr: &ir.IdentExpr{Name: "DEFER_MARKER"}},
				},
			},
		},
	}
	e.emitCallable(fn, "", "void", false)
	out := e.String()
	idxDefer := strings.Index(out, "DEFER_MARKER")
	idxEnsure := strings.Index(out, "ENSURE_MARKER")
	if idxDefer < 0 || idxEnsure < 0 {
		t.Fatalf("expected both defer and ensure markers, got:\n%s", out)
	}
	if idxDefer > idxEnsure {
		t.Fatalf("expected defer to run before ensure on fallthrough, got:\n%s", out)
	}
}

func TestR8MultiAssignPointerVecAndSlotUnwrap(t *testing.T) {
	e := newCovEmitter()
	vecT := sema.MakeVec(sema.TI32, false)
	slotT := sema.MakeSlot(sema.TI32, false)
	pv := &ir.IdentExpr{Name: "pv"}
	pv.Typ = sema.MakePointer(vecT, false)
	ps := &ir.IdentExpr{Name: "ps"}
	ps.Typ = sema.MakePointer(slotT, false)
	i0 := &ir.LitExpr{Kind: ir.LitInt, Lexeme: "0"}
	i0.Typ = sema.TSizeT
	vIdx := &ir.IndexExpr{Target: pv, Index: i0}
	vIdx.Typ = sema.TI32
	sIdx := &ir.IndexExpr{Target: ps, Index: i0}
	sIdx.Typ = sema.TI32
	rhs := &ir.IdentExpr{Name: "pair"}
	rhs.Typ = sema.TVoid

	e.emitAssignStmt(&ir.AssignStmt{
		LHS: []ir.Expr{vIdx, sIdx},
		Op:  syntax.ASSIGN,
		RHS: rhs,
	})
	out := e.String()
	if !strings.Contains(out, "pv.value.set(0,") || !strings.Contains(out, "ps.value.set(0,") {
		t.Fatalf("expected .value.set for *vec and *slot in multi-assign, got:\n%s", out)
	}
}

func TestR8BitsetPointerReadAndAssignOrder(t *testing.T) {
	e := newCovEmitter()
	bs64 := sema.MakeBitset(64, false)
	pbs := &ir.IdentExpr{Name: "pbs"}
	pbs.Typ = sema.MakePointer(bs64, false)
	idx := &ir.IdentExpr{Name: "getIdx"}
	idx.Typ = sema.TSizeT
	rhs := &ir.LitExpr{Kind: ir.LitBool, BoolVal: true}
	rhs.Typ = sema.TBool

	ix := &ir.IndexExpr{Target: pbs, Index: idx, IsBitset: true}
	ix.Typ = sema.TBool
	gotRead := e.emitExpr(ix)
	if !strings.Contains(gotRead, "pbs.value") || !strings.Contains(gotRead, "BigInt(") {
		t.Fatalf("expected *bitset[64] read to unwrap .value and use BigInt, got: %q", gotRead)
	}

	tgtCall := &ir.IdentExpr{Name: "TGT_FIRST"}
	tgtCall.Typ = sema.MakePointer(bs64, false)
	idxCall := &ir.IdentExpr{Name: "IDX_SECOND"}
	idxCall.Typ = sema.TSizeT
	ixAssign := &ir.IndexExpr{Target: tgtCall, Index: idxCall, IsBitset: true}
	ixAssign.Typ = sema.TBool
	e.emitAssignStmt(&ir.AssignStmt{
		LHS: []ir.Expr{ixAssign},
		Op:  syntax.ASSIGN,
		RHS: rhs,
	})
	out := e.String()
	if !strings.Contains(out, "BigInt.asUintN(64") {
		t.Fatalf("expected BigInt.asUintN(64) for *bitset[64] assign, got:\n%s", out)
	}
	if !strings.Contains(out, ".value") {
		t.Fatalf("expected .value unwrap for *bitset[64] assign, got:\n%s", out)
	}
	if strings.Index(out, "TGT_FIRST") > strings.Index(out, "IDX_SECOND") {
		t.Fatalf("expected target evaluated before index, got:\n%s", out)
	}
}

func TestR8CompoundAssignEvaluatesLHSBeforeRHS(t *testing.T) {
	e := newCovEmitter()
	arrT := sema.MakeArray(sema.TI32, 4)
	arr := &ir.IdentExpr{Name: "LHS_ARR"}
	arr.Typ = arrT
	idx := &ir.LitExpr{Kind: ir.LitInt, Lexeme: "0"}
	idx.Typ = sema.TSizeT
	ix := &ir.IndexExpr{Target: arr, Index: idx}
	ix.Typ = sema.TI32
	rhs := &ir.IdentExpr{Name: "RHS_EXPR"}
	rhs.Typ = sema.TI32

	e.emitAssignStmt(&ir.AssignStmt{
		LHS: []ir.Expr{ix},
		Op:  syntax.PLUS_EQ,
		RHS: rhs,
	})
	out := e.String()
	iL := strings.Index(out, "LHS_ARR")
	iR := strings.Index(out, "RHS_EXPR")
	if iL < 0 || iR < 0 || iL > iR {
		t.Fatalf("expected LHS bound before RHS evaluated, got:\n%s", out)
	}
}

func TestR8CTCSwapNoShortCircuitAndUnwrapsPointer(t *testing.T) {
	e := newCovEmitter()
	pArrT := sema.MakePointer(sema.MakeArray(sema.TI32, 4), false)
	pa := &ir.IdentExpr{Name: "pa"}
	pa.Typ = pArrT
	i0 := &ir.LitExpr{Kind: ir.LitInt, Lexeme: "0"}
	i0.Typ = sema.TSizeT
	i1 := &ir.LitExpr{Kind: ir.LitInt, Lexeme: "1"}
	i1.Typ = sema.TSizeT
	cond := &ir.IdentExpr{Name: "cond"}
	cond.Typ = sema.TBool
	ix0 := &ir.IndexExpr{Target: pa, Index: i0}
	ix0.Typ = sema.TI32
	ix1 := &ir.IndexExpr{Target: pa, Index: i1}
	ix1.Typ = sema.TI32
	u0 := &ir.UnaryExpr{Op: syntax.AMP, Operand: ix0}
	u1 := &ir.UnaryExpr{Op: syntax.AMP, Operand: ix1}
	call := &ir.CallExpr{
		StdPkg:  "ct",
		StdName: "cswap",
		Args:    []ir.Expr{cond, u0, u1},
	}
	got := e.emitStdCall(call, nil, "ct", "cswap", []string{"cond", "&pa[0]", "&pa[1]"})
	if strings.Contains(got, ": undefined") {
		t.Fatalf("ct.cswap must not short-circuit with ternary ': undefined', got:\n%s", got)
	}
	if !strings.Contains(got, ".value[") {
		t.Fatalf("expected pointer unwrap in ct.cswap bindLval, got:\n%s", got)
	}
}
