package ir

import (
	"math/big"
	"testing"

	"karsis/sema"
	"karsis/syntax"
)

func TestR7IsBigEndianArgBounds(t *testing.T) {
	twoPow64Plus1 := new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 64), big.NewInt(1))

	cases := []struct {
		name string
		arg  sema.GenArg
		want bool
	}{
		{"enum BE", sema.GenArg{EnumM: "BE"}, true},
		{"int 1", sema.GenArg{HasInt: true, IntVal: big.NewInt(1)}, true},
		{"int 0", sema.GenArg{HasInt: true, IntVal: big.NewInt(0)}, false},
		{"int -1", sema.GenArg{HasInt: true, IntVal: big.NewInt(-1)}, false},
		{"int 2^64+1", sema.GenArg{HasInt: true, IntVal: twoPow64Plus1}, false},
		{"nil IntVal", sema.GenArg{HasInt: true, IntVal: nil}, false},
	}

	for _, tc := range cases {
		if got := isBigEndianArg(tc.arg); got != tc.want {
			t.Errorf("%s: isBigEndianArg() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestR7MemberExprAutoDerefUsesVarTypes(t *testing.T) {
	structT := &sema.Type{Kind: sema.Struct, Name: "Point"}
	ptrT := sema.MakePointer(structT, false)

	ident := &syntax.IdentExpr{Name: "p"}
	mem := &syntax.MemberExpr{Target: ident, Name: "x"}

	prog := &sema.CheckedProgram{
		ExprTypes: map[syntax.Expr]*sema.Type{
			ident: structT, // shared AST last-checked as value type
			mem:   sema.TI32,
		},
	}

	// Specialized lowering sees `p` as a pointer in l.varTypes.
	lPtr := &lowerer{
		prog:     prog,
		varTypes: map[string]*sema.Type{"p": ptrT},
	}
	gotPtr, ok := lPtr.lowerExpr(mem).(*MemberExpr)
	if !ok {
		t.Fatalf("expected *MemberExpr")
	}
	if !gotPtr.AutoDeref {
		t.Fatalf("expected AutoDeref=true when l.varTypes[p] is pointer, got false")
	}

	// Conversely, if shared AST has pointer type but l.varTypes has value type, AutoDeref must be false.
	prog.ExprTypes[ident] = ptrT
	lVal := &lowerer{
		prog:     prog,
		varTypes: map[string]*sema.Type{"p": structT},
	}
	gotVal, ok := lVal.lowerExpr(mem).(*MemberExpr)
	if !ok {
		t.Fatalf("expected *MemberExpr")
	}
	if gotVal.AutoDeref {
		t.Fatalf("expected AutoDeref=false when l.varTypes[p] is value struct, got true")
	}
}
