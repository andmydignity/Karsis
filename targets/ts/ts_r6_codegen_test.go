package ts

import (
	"math/big"
	"strings"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func TestR6MaskToBitsetOver64NegativeInput(t *testing.T) {
	e := newCovEmitter()
	ct := &sema.CallTarget{
		Kind:     sema.CallStdFunc,
		StdFunc:  &sema.StdFunc{Pkg: "ct", Name: "maskToBitset"},
		TypeArgs: []sema.GenArg{{HasInt: true, IntVal: big.NewInt(128)}},
	}
	got := e.emitStdCall(&ir.CallExpr{Target: ct}, ct, "ct", "maskToBitset", []string{"-1"})
	want := "(BigInt.asUintN(64, BigInt(-1)) & ((1n << 128n) - 1n))"
	if got != want {
		t.Fatalf("maskToBitset[128](-1) = %q, want %q", got, want)
	}
}

func TestR6ArrayComparisons(t *testing.T) {
	e := newCovEmitter()
	arrT := sema.MakeArray(sema.TI32, 3)
	a := &ir.IdentExpr{Name: "a"}
	a.Typ = arrT
	b := &ir.IdentExpr{Name: "b"}
	b.Typ = arrT
	s := &ir.LitExpr{Kind: ir.LitInt, Lexeme: "5"}
	s.Typ = sema.TI32

	gotArr := e.emitExpr(&ir.BinaryExpr{Op: syntax.EQ, Left: a, Right: b})
	if !strings.Contains(gotArr, "for (let _i = 0; _i < 3; _i++)") || !strings.Contains(gotArr, "_l[_i] === _r[_i]") {
		t.Fatalf("expected elementwise array equality, got %q", gotArr)
	}

	gotScalar := e.emitExpr(&ir.BinaryExpr{Op: syntax.LT, Left: a, Right: s})
	if !strings.Contains(gotScalar, "for (let _i = 0; _i < 3; _i++)") || !strings.Contains(gotScalar, "_l[_i] < _r") {
		t.Fatalf("expected elementwise array-scalar <, got %q", gotScalar)
	}
}

func TestR6ConstValStructBitsetAndFloatPrecision(t *testing.T) {
	e := newCovEmitter()
	st := &sema.Type{Kind: sema.Struct, Name: "Pair"}
	gotStruct := e.constVal(&sema.ConstVal{
		Type:   st,
		IsComp: true,
		Elems: []*sema.ConstVal{
			{Type: sema.TI32, IntVal: big.NewInt(1)},
			{Type: sema.TI32, IntVal: big.NewInt(2)},
		},
	})
	if gotStruct != "new Pair(1, 2)" {
		t.Fatalf("constVal(struct) = %q, want %q", gotStruct, "new Pair(1, 2)")
	}

	bs := sema.MakeBitset(40, false)
	gotBS := e.constVal(&sema.ConstVal{
		Type:   bs,
		IsComp: true,
		Elems: []*sema.ConstVal{
			{Type: sema.TBool, BoolVal: true},
			{Type: sema.TBool, BoolVal: false},
			{Type: sema.TBool, BoolVal: true},
		},
	})
	if gotBS != "5n" {
		t.Fatalf("constVal(bitset[40]) = %q, want %q", gotBS, "5n")
	}

	gotFloat := e.constVal(&sema.ConstVal{
		Type:     sema.TDouble,
		FloatVal: 1.23456789012345,
	})
	if gotFloat != "1.23456789012345" {
		t.Fatalf("constVal(double) = %q, want full precision 1.23456789012345", gotFloat)
	}
}

func TestR6MultiAssignPointerLHS(t *testing.T) {
	e := newCovEmitter()
	p := &ir.IdentExpr{Name: "p"}
	p.Typ = sema.MakePointer(sema.TI32, false)
	q := &ir.IdentExpr{Name: "q"}
	q.Typ = sema.TI32
	rhs := &ir.IdentExpr{Name: "pair"}
	e.emitAssignStmt(&ir.AssignStmt{
		LHS: []ir.Expr{p, q},
		Op:  syntax.ASSIGN,
		RHS: rhs,
	})
	out := e.String()
	if !strings.Contains(out, "p.value = ") {
		t.Fatalf("expected p.value in multi-assign LHS, got:\n%s", out)
	}
	if strings.Contains(out, "q.value = ") {
		t.Fatalf("did not expect q.value for non-pointer LHS, got:\n%s", out)
	}
}

func TestR6CallBuiltinMethodNarrowedNullable(t *testing.T) {
	e := newCovEmitter()
	vecT := sema.MakeVec(sema.TI32, false)
	optVecT := sema.MakeNullable(vecT)
	base := &ir.IdentExpr{Name: "ov"}
	base.Typ = optVecT
	me := &ir.MemberExpr{Base: base, Name: "push", AutoDeref: false}
	arg := &ir.LitExpr{Kind: ir.LitInt, Lexeme: "9"}
	arg.Typ = sema.TI32
	call := &ir.CallExpr{
		Callee: me,
		Args:   []ir.Expr{arg},
		Target: &sema.CallTarget{Kind: sema.CallBuiltinMethod, MethodName: "vec.push"},
	}
	got := e.emitExpr(call)
	if !strings.Contains(got, "(ov).value.push(9)") {
		t.Fatalf("expected narrowed nullable unwrap in CallBuiltinMethod, got %q", got)
	}
}
