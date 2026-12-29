package ts

import (
	"strings"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
	"karsis/target"
	"karsis/targets/shared"
)

func newTestEmitter() *emitter {
	return &emitter{
		Writer:     shared.Writer{Unit: "  "},
		asyncFuncs: make(map[string]bool),
		deferFlags: make(map[int]string),
		prog: &sema.CheckedProgram{
			ExprTypes: make(map[syntax.Expr]*sema.Type),
		},
	}
}

func TestValidateUnsupportedStdlib(t *testing.T) {
	b := &Backend{}
	call := &syntax.CallExpr{Pos: syntax.Pos{File: "a.kr", Line: 3, Column: 5}}
	prog := &ir.Program{
		Checked: &sema.CheckedProgram{
			CallTargets: map[*syntax.CallExpr]*sema.CallTarget{
				call: {
					Kind:    sema.CallStdFunc,
					StdFunc: &sema.StdFunc{Pkg: "os", Name: "nonExistentFn"},
				},
			},
		},
	}
	ds := b.Validate(prog, target.EmitOptions{})
	if len(ds) != 1 || ds[0].Code != "TS-UNSUPPORTED-STDLIB" {
		t.Fatalf("expected TS-UNSUPPORTED-STDLIB diagnostic, got %+v", ds)
	}
}

func TestEmitNamedReturnTailMixedAndAsyncMethod(t *testing.T) {
	e := newTestEmitter()
	e.retNames = []string{"a", ""}
	e.retTypes = []*sema.Type{sema.TI32, sema.TI32}
	e.emitNamedReturnTail(true)
	if !strings.Contains(e.String(), "return;") {
		t.Fatalf("expected bare return; for mixed named/unnamed multi-return, got %q", e.String())
	}

	e = newTestEmitter()
	e.emitMethod(&ir.Func{
		Name:    "fetch",
		IsAsync: true,
		Returns: []sema.ReturnInfo{{Type: sema.TI32}},
	})
	out := e.String()
	if !strings.Contains(out, "async fetch(): Promise<number>") {
		t.Fatalf("expected async method signature, got:\n%s", out)
	}
}

func TestEmitConversionAndMaskHelpers(t *testing.T) {
	if got := emitConversion("opt", sema.MakeNullable(sema.TI32), sema.TI32); got != "((opt).value)" {
		t.Errorf("Nullable->nonNullable = %q", got)
	}
	if got := emitConversion("v", sema.MakeVec(sema.TI32, false), sema.MakeView(sema.TI32, false)); got != "rt.karsisViewFromArray((v).items)" {
		t.Errorf("Vec->View = %q", got)
	}
	if got := emitConversion("f", sema.TDouble, sema.TI64); got != "rt.karsisFloatToI64(f)" {
		t.Errorf("float->i64 = %q", got)
	}
	if got := emitConversion("f", sema.TDouble, sema.TUI64); got != "rt.karsisFloatToU64(f)" {
		t.Errorf("float->u64 = %q", got)
	}
	if got := emitConversion("f", sema.TDouble, sema.TI16); !strings.Contains(got, "Math.trunc(f)") {
		t.Errorf("float->small int = %q", got)
	}

	if got := tsMaskInt("x", sema.MakeBitset(4, false)); got != "(((x) & 0xf) >>> 0)" {
		t.Errorf("tsMaskInt(4) = %q", got)
	}
	if got := tsMaskInt("x", sema.MakeBitset(12, false)); got != "(((x) & 0xfff) >>> 0)" {
		t.Errorf("tsMaskInt(12) = %q", got)
	}

	// stdSwap non-addr-of fallback
	e := newTestEmitter()
	swapNonAddr := e.emitStdCall(
		&ir.CallExpr{Args: []ir.Expr{&ir.IdentExpr{Name: "pa"}, &ir.IdentExpr{Name: "pb"}}},
		nil,
		"slice", "swap", []string{"pa", "pb"},
	)
	if swapNonAddr != "rt.karsisSliceSwap(pa, pb)" {
		t.Errorf("swapNonAddr = %q", swapNonAddr)
	}

	// stdBigOrMath
	bigMin := e.emitStdCall(
		&ir.CallExpr{Args: []ir.Expr{&ir.IdentExpr{Name: "a"}, &ir.IdentExpr{Name: "b"}}},
		&sema.CallTarget{TypeArgs: []sema.GenArg{{IsType: true, Type: sema.TI64}}},
		"math", "min", []string{"a", "b"},
	)
	if bigMin != "rt.karsisMinBig(a, b)" {
		t.Errorf("bigMin = %q", bigMin)
	}

	// stdCTShift (bigint & 32-bit)
	ctShrBig := e.emitStdCall(
		&ir.CallExpr{Args: []ir.Expr{&ir.IdentExpr{Name: "a"}, &ir.IdentExpr{Name: "k"}}},
		&sema.CallTarget{TypeArgs: []sema.GenArg{{IsType: true, Type: sema.TUI64}}},
		"ct", "shr", []string{"a", "k"},
	)
	if !strings.Contains(ctShrBig, "BigInt.asUintN(64") || !strings.Contains(ctShrBig, ">>") {
		t.Errorf("ctShrBig = %q", ctShrBig)
	}
	ctShr32 := e.emitStdCall(
		&ir.CallExpr{Args: []ir.Expr{&ir.IdentExpr{Name: "a"}, &ir.IdentExpr{Name: "k"}}},
		&sema.CallTarget{TypeArgs: []sema.GenArg{{IsType: true, Type: sema.TUI32}}},
		"ct", "shr", []string{"a", "k"},
	)
	if !strings.Contains(ctShr32, ">>>") {
		t.Errorf("ctShr32 = %q", ctShr32)
	}

	// emitBigIntLitConv unary -/+
	if got, ok := emitBigIntLitConv(&ir.UnaryExpr{Op: syntax.MINUS, Operand: &ir.LitExpr{Kind: ir.LitInt, Lexeme: "5"}}, sema.TI64); !ok || got != "BigInt.asIntN(64, -5n)" {
		t.Errorf("emitBigIntLitConv(-) = (%q, %v)", got, ok)
	}
	if got, ok := emitBigIntLitConv(&ir.UnaryExpr{Op: syntax.PLUS, Operand: &ir.LitExpr{Kind: ir.LitInt, Lexeme: "7"}}, sema.TUI64); !ok || got != "BigInt.asUintN(64, 7n)" {
		t.Errorf("emitBigIntLitConv(+) = (%q, %v)", got, ok)
	}

	// nested loops reusing label name (pushLoopLabel save/restore)
	e.emitStmt(&ir.LoopStmt{
		Label: "L",
		Body: []ir.Stmt{
			&ir.LoopStmt{
				Label: "L",
				Body:  []ir.Stmt{&ir.JumpStmt{Kind: ir.JumpBreak, Label: "L"}},
			},
		},
	})
	if strings.Count(e.String(), "L: while (true)") != 2 {
		t.Errorf("expected nested loops with same label:\n%s", e.String())
	}
	if _, stillSet := e.loopDeferBase["L"]; stillSet {
		t.Errorf("expected label L cleaned up from loopDeferBase")
	}
}
