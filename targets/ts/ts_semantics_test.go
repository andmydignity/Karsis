package ts

import (
	"strings"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func TestFloatToInt64Helpers(t *testing.T) {
	if got := emitConversion("x", sema.TFloat, sema.TI64); got != "rt.karsisFloatToI64(x)" {
		t.Fatalf("float->i64 = %q", got)
	}
	if got := emitConversion("x", sema.TDouble, sema.TUI64); got != "rt.karsisFloatToU64(x)" {
		t.Fatalf("double->ui64 = %q", got)
	}
	if got := emitConversion("x", sema.TDouble, sema.MakeBitset(128, false)); got != "BigInt.asUintN(128, rt.karsisFloatToU64(x))" {
		t.Fatalf("double->bitset[128] = %q", got)
	}
	if !strings.Contains(RuntimeTS, "export function karsisFloatToI64(x: number): bigint") {
		t.Fatalf("missing karsisFloatToI64 in RuntimeTS")
	}
	if !strings.Contains(RuntimeTS, "export function karsisFloatToU64(x: number): bigint") {
		t.Fatalf("missing karsisFloatToU64 in RuntimeTS")
	}
	if !strings.Contains(RuntimeTS, "if (!Number.isFinite(x)) return 0n;") {
		t.Fatalf("missing non-finite guard in float-to-i64/u64 helpers")
	}
}

func TestCopySemanticsStrBufAndCompositeLiterals(t *testing.T) {
	e := newTestEmitter()

	// conv.StrBuf should be cloned by value
	sbT := &sema.Type{Kind: sema.Struct, PkgName: "conv", Name: "StrBuf"}
	sb := &ir.IdentExpr{Name: "sb"}
	sb.Typ = sbT
	if got := e.emitExprAs(sb, sbT); got != "rt.karsisCloneValue(sb)" {
		t.Fatalf("StrBuf clone = %q, want rt.karsisCloneValue(sb)", got)
	}

	// time.* should still NOT be cloned
	tmT := &sema.Type{Kind: sema.Struct, PkgName: "time", Name: "Instant"}
	tm := &ir.IdentExpr{Name: "tm"}
	tm.Typ = tmT
	if got := e.emitExprAs(tm, tmT); got != "tm" {
		t.Fatalf("time.Instant should not clone, got %q", got)
	}

	// Composite literal with nested struct field should clone by value
	ptT := &sema.Type{Kind: sema.Struct, PkgName: "main", Name: "Pt"}
	outerT := &sema.Type{
		Kind:    sema.Struct,
		PkgName: "main",
		Name:    "Outer",
		StructInfo: &sema.StructType{
			Fields: []sema.StructField{{Name: "p", Type: ptT}},
		},
	}
	ptId := &ir.IdentExpr{Name: "p1"}
	ptId.Typ = ptT
	lit := &ir.CompositeLitExpr{Elems: []ir.Expr{ptId}}
	lit.Typ = outerT
	if got := e.emitExpr(lit); got != "new Outer(rt.karsisCloneValue(p1))" {
		t.Fatalf("struct composite lit = %q, want new Outer(rt.karsisCloneValue(p1))", got)
	}

	// Composite literal with nested array element should clone by value
	arrT := sema.MakeArray(sema.TI32, 2)
	matT := sema.MakeArray(arrT, 1)
	row := &ir.IdentExpr{Name: "r0"}
	row.Typ = arrT
	matLit := &ir.CompositeLitExpr{Elems: []ir.Expr{row}}
	matLit.Typ = matT
	if got := e.emitExpr(matLit); got != "[[...r0]]" {
		t.Fatalf("nested array composite lit = %q, want [[...r0]]", got)
	}
}

func TestBigIntShiftMaskingAndUnsignedRightShift(t *testing.T) {
	e := newTestEmitter()
	u := &ir.IdentExpr{Name: "u"}
	u.Typ = sema.TUI64
	s := &ir.IdentExpr{Name: "s"}
	s.Typ = sema.TI64
	k := &ir.IdentExpr{Name: "k"}
	k.Typ = sema.TUI64

	shrU := &ir.BinaryExpr{Left: u, Right: k, Op: syntax.SHR}
	shrU.Typ = sema.TUI64
	if got := e.emitExpr(shrU); got != "BigInt.asUintN(64, (BigInt.asUintN(64, u) >> (k & 63n)))" {
		t.Fatalf("ui64 >> k = %q", got)
	}

	shlS := &ir.BinaryExpr{Left: s, Right: k, Op: syntax.SHL}
	shlS.Typ = sema.TI64
	if got := e.emitExpr(shlS); got != "BigInt.asIntN(64, (s << (k & 63n)))" {
		t.Fatalf("i64 << k = %q", got)
	}

	if got := e.emitCompoundRHS("u", syntax.SHR_EQ, "k", sema.TUI64, sema.TUI64); got != "BigInt.asUintN(64, (BigInt.asUintN(64, u) >> (k & 63n)))" {
		t.Fatalf("ui64 >>= k = %q", got)
	}
}

func TestBitsetLargerThan64NotClamped(t *testing.T) {
	bs128 := sema.MakeBitset(128, false)
	if got := tsMaskIntFromBig("x", bs128); got != "BigInt.asUintN(128, x)" {
		t.Fatalf("tsMaskIntFromBig(bitset[128]) = %q, want BigInt.asUintN(128, x)", got)
	}
	if got := emitConversion("x", sema.TI64, bs128); got != "BigInt.asUintN(128, x)" {
		t.Fatalf("emitConversion(i64 -> bitset[128]) = %q, want BigInt.asUintN(128, x)", got)
	}
	lit := &ir.LitExpr{Kind: ir.LitInt, Lexeme: "1"}
	lit.Typ = &sema.Type{Kind: sema.UntypedInt}
	if got, ok := emitBigIntLitConv(lit, bs128); !ok || got != "BigInt.asUintN(128, 1n)" {
		t.Fatalf("emitBigIntLitConv(1 -> bitset[128]) = (%q, %v)", got, ok)
	}
}
