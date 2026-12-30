package c17

import (
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func TestR7MultiReturnEvaluatesAllBeforeEpilogueAndOutWrites(t *testing.T) {
	g := newCovEdgeGen(true)
	g.retTypes = []*sema.Type{sema.TI32, sema.TI32}
	g.retNames = []string{"a", "b"}
	g.exitStack = [][]exitEntry{{
		{cln: "/* DEFER_MARKER */"},
	}}
	s := &ir.ReturnStmt{
		Values: []ir.Expr{
			covIdent("b", sema.TI32),
			covIdent("a", sema.TI32),
		},
	}
	var b strings.Builder
	g.emitReturnStmt(&b, s)
	out := b.String()
	// Both temps must be computed before either named return var or *ret_i is written.
	idxTmp0 := strings.Index(out, "KARSIS_mret_1 =")
	idxTmp1 := strings.Index(out, "KARSIS_mret_2 =")
	if idxTmp0 < 0 || idxTmp1 < 0 {
		t.Fatalf("expected both return values evaluated into mret temporaries, got:\n%s", out)
	}
	idxDefer := strings.Index(out, "/* DEFER_MARKER */")
	idxOut0 := strings.Index(out, "*ret_0 =")
	idxOut1 := strings.Index(out, "*ret_1 =")
	if idxDefer < 0 || idxOut0 < 0 || idxOut1 < 0 {
		t.Fatalf("expected defer marker and out-param writes, got:\n%s", out)
	}
	if idxTmp1 > idxDefer {
		t.Fatalf("expected all return expressions evaluated before defer epilogue, got:\n%s", out)
	}
	if idxOut0 < idxDefer || idxOut1 < idxDefer {
		t.Fatalf("expected *ret_i written after defer epilogue, got:\n%s", out)
	}
	idxMutA := strings.Index(out, "a = ")
	if idxMutA >= 0 && idxMutA < idxTmp1 {
		t.Fatalf("expected named return var 'a' not mutated before evaluating 'b', got:\n%s", out)
	}
}

func TestR7IsSliceLvalueRejectsContainerAndTiledIndex(t *testing.T) {
	vecT := sema.MakeVec(sema.TI32, false)
	slotT := sema.MakeSlot(sema.TI32, false)
	tiledT := sema.MakeArray(sema.TI32, 4)
	tiledT.Tiled = true
	plainArrT := sema.MakeArray(sema.TI32, 4)
	bsT := sema.MakeBitset(32, false)

	cases := []struct {
		name string
		expr ir.Expr
		want bool
	}{
		{"vec index", &ir.IndexExpr{Target: covIdent("v", vecT), Index: covLitInt("0", sema.TSizeT)}, false},
		{"ptr vec index", &ir.IndexExpr{Target: covIdent("pv", sema.MakePointer(vecT, false)), Index: covLitInt("0", sema.TSizeT)}, false},
		{"slot index", &ir.IndexExpr{Target: covIdent("s", slotT), Index: covLitInt("0", sema.TSlotHandle)}, false},
		{"tiled index", &ir.IndexExpr{Target: covIdent("ta", tiledT), Index: covLitInt("0", sema.TSizeT)}, false},
		{"bitset index", &ir.IndexExpr{Target: covIdent("bs", bsT), Index: covLitInt("0", sema.TSizeT), IsBitset: true}, false},
		{"plain array index", &ir.IndexExpr{Target: covIdent("a", plainArrT), Index: covLitInt("0", sema.TSizeT)}, true},
	}
	for _, tc := range cases {
		if got := isSliceLvalue(tc.expr); got != tc.want {
			t.Errorf("%s: isSliceLvalue = %v, want %v", tc.name, got, tc.want)
		}
	}

	g := newCovEdgeGen(true)
	immutArrT := sema.MakeArray(sema.TI32, 4)
	immutArrT.IsImmut = true
	sl := &ir.SliceExpr{
		Target: covIdent("ia", immutArrT),
		Low:    covLitInt("0", sema.TSizeT),
		High:   covLitInt("2", sema.TSizeT),
	}
	sl.Typ = sema.MakeView(sema.TI32, true)
	var b strings.Builder
	_ = g.emitSliceExprC(&b, sl, nil)
	if !strings.Contains(b.String(), "const ") {
		t.Fatalf("expected const qualifier when slicing immut array lvalue, got:\n%s", b.String())
	}
}

func TestR7PointerToVecAndSlotUnwrap(t *testing.T) {
	g := newCovEdgeGen(false)
	vecT := sema.MakeVec(sema.TI32, false)
	pVecT := sema.MakePointer(vecT, false)
	slotT := sema.MakeSlot(sema.TI32, false)
	pSlotT := sema.MakePointer(slotT, false)

	var b strings.Builder
	vIdx := &ir.IndexExpr{Target: covIdent("pv", pVecT), Index: covLitInt("0", sema.TSizeT)}
	vIdx.Typ = sema.TI32
	gotVecIdx := g.emitIndexExprC(&b, vIdx)
	if !strings.Contains(gotVecIdx, "_get(pv,") {
		t.Fatalf("expected _get(pv, ...) for *vec index, got %q", gotVecIdx)
	}

	sIdx := &ir.IndexExpr{Target: covIdent("ps", pSlotT), Index: covLitInt("0", sema.TSlotHandle)}
	sIdx.Typ = sema.TI32
	gotSlotIdx := g.emitIndexExprC(&b, sIdx)
	if !strings.Contains(gotSlotIdx, "_get(ps,") {
		t.Fatalf("expected _get(ps, ...) for *slot index, got %q", gotSlotIdx)
	}

	b.Reset()
	vIdx1 := &ir.IndexExpr{Target: covIdent("pv", pVecT), Index: covLitInt("1", sema.TSizeT)}
	vIdx1.Typ = sema.TI32
	g.emitAssignStmt(&b, &ir.AssignStmt{
		LHS: []ir.Expr{vIdx1},
		Op:  syntax.ASSIGN,
		RHS: covLitInt("42", sema.TI32),
	})
	if !strings.Contains(b.String(), "_set(") || strings.Contains(b.String(), "&(pv)") {
		t.Fatalf("expected _set on unwrapped *vec without taking address of ptr, got:\n%s", b.String())
	}

	b.Reset()
	gotCall := g.emitBuiltinMethodCall(&b, &ir.CallExpr{
		Callee: &ir.MemberExpr{Base: covIdent("pv", pVecT), Name: "len"},
		Target: &sema.CallTarget{Kind: sema.CallBuiltinMethod, MethodName: "vec.len"},
	}, &sema.CallTarget{Kind: sema.CallBuiltinMethod, MethodName: "vec.len"})
	if !strings.Contains(gotCall, "(*(pv)).len") {
		t.Fatalf("expected dereferenced pointer for vec.len, got %q", gotCall)
	}
}

func TestR7LibBoundaryCheckUsesTiledGet(t *testing.T) {
	g := newCovEdgeGen(false)
	st := &sema.Type{
		Kind: sema.Struct,
		Name: "Item",
		StructInfo: &sema.StructType{
			Fields: []sema.StructField{{Name: "p", Type: sema.MakePointer(sema.TI32, false)}},
		},
	}
	arrT := sema.MakeArray(st, 8)
	arrT.Tiled = true
	g.emitBoundaryValueCheckSeen(arrT, "arr", map[*sema.Type]bool{})
	out := g.bodyBuf.String()
	if strings.Contains(out, "(arr).data[") {
		t.Fatalf("expected tiled array boundary check to avoid .data[], got:\n%s", out)
	}
	if !strings.Contains(out, "_get(&(arr),") {
		t.Fatalf("expected tiled array boundary check to use _get, got:\n%s", out)
	}
}

func TestR7AssembleSecretCUIncludesLibModeSingleFileGlobals(t *testing.T) {
	g := newCovEdgeGen(false)
	g.pkgMode = false
	g.opts.Mode = "lib"
	g.secretBuf.WriteString("void sec_fn(void) {}\n")
	g.prog = &sema.CheckedProgram{
		PkgName: "p",
		PkgPath: "p",
		Globals: []*sema.GlobalInstance{{
			Name: "G_VAL",
			Type: sema.TI32,
			Val:  &sema.ConstVal{Type: sema.TI32, IntVal: big.NewInt(7)},
		}},
	}
	out := g.assembleSecretCU("/* banner */\n", "")
	if !strings.Contains(out, "static const int32_t") || !strings.Contains(out, "G_VAL") {
		t.Fatalf("expected static const global in single-file lib secret TU, got:\n%s", out)
	}
}

func TestR7LetExprShadowsAliasAndUsesGlobal(t *testing.T) {
	g := newCovEdgeGen(false)
	g.prog = &sema.CheckedProgram{
		PkgName: "p",
		PkgPath: "p",
		Globals: []*sema.GlobalInstance{{Name: "G", Type: sema.TI32}},
	}
	g.letAliases = map[string]string{"x": "outer_alias"}
	var b strings.Builder
	// Non-ident LetExpr must shadow outer letAlias["x"].
	le := &ir.LetExpr{
		Name:  "x",
		Value: covLitInt("5", sema.TI32),
		Body:  covIdent("x", sema.TI32),
	}
	le.Typ = sema.TI32
	res := g.emitLetExprC(&b, le, nil)
	if res == "outer_alias" {
		t.Fatalf("expected non-ident LetExpr to shadow outer letAlias, got %q", res)
	}
	if g.letAliases["x"] != "outer_alias" {
		t.Fatalf("expected outer letAlias restored after LetExpr, got %q", g.letAliases["x"])
	}

	// Ident LetExpr aliasing a global must use mangled global name.
	b.Reset()
	leG := &ir.LetExpr{
		Name:  "y",
		Value: covIdent("G", sema.TI32),
		Body:  covIdent("y", sema.TI32),
	}
	leG.Typ = sema.TI32
	resG := g.emitLetExprC(&b, leG, nil)
	if resG != g.mangleGlobal("G") {
		t.Fatalf("expected ident LetExpr to resolve global %q, got %q", g.mangleGlobal("G"), resG)
	}
}

func TestR7CTMaskToBitsetWipesSecretTemp(t *testing.T) {
	g := newCovEdgeGen(false)
	g.exitStack = [][]exitEntry{nil}
	resT := sema.MakeBitset(128, true)
	ct := &sema.CallTarget{
		Kind:     sema.CallStdFunc,
		StdFunc:  &sema.StdFunc{Pkg: "ct", Name: "maskToBitset"},
		TypeArgs: []sema.GenArg{{HasInt: true, IntVal: big.NewInt(128)}, {Type: sema.TUI64}},
	}
	ce := &ir.CallExpr{
		Args:   []ir.Expr{covLitInt("1", sema.MakeSecret(sema.TUI64))},
		Target: ct,
	}
	ce.Typ = resT
	var b strings.Builder
	_ = g.emitStdCtCall(&b, ce, ct, "maskToBitset")
	if !strings.Contains(b.String(), "KARSIS_WIPE_BYTES(&") {
		t.Fatalf("expected KARSIS_WIPE_BYTES for maskToBitset temp, got:\n%s", b.String())
	}
	if len(g.exitStack[0]) != 1 || !strings.Contains(g.exitStack[0][0].cln, "KARSIS_CLEANUP_POP") {
		t.Fatalf("expected secret bitset temp registered for cleanup, got %v", g.exitStack[0])
	}
}

func TestR7BitsetShiftWideHardenedFaults(t *testing.T) {
	g := newCovEdgeGen(true)
	bsT := sema.MakeBitset(128, false)
	var b strings.Builder
	_, _ = g.emitBitsetShiftC(&b, bsT, true, "a", "sh")
	out := b.String()
	if !strings.Contains(out, ">= 128u") || !strings.Contains(out, "KARSIS_FAULT_UNWIND") {
		t.Fatalf("expected hardened fault on shift >= 128 for wide bitset, got:\n%s", out)
	}
}

func TestR7TiledFieldAccessPreservesConst(t *testing.T) {
	g := newCovEdgeGen(false)
	st := &sema.Type{
		Kind: sema.Struct,
		Name: "Node",
		StructInfo: &sema.StructType{
			Fields: []sema.StructField{{Name: "x", Type: sema.TI32}},
		},
	}
	arrT := sema.MakeArray(st, 8)
	arrT.Tiled = true
	immutPtrT := sema.MakePointer(arrT, true)
	tgt := &ir.CallExpr{Callee: covIdent("getArr", sema.TVoid)}
	tgt.Typ = immutPtrT
	ie := &ir.IndexExpr{
		Target: tgt,
		Index:  covLitInt("0", sema.TSizeT),
	}
	ie.Typ = st
	var b strings.Builder
	_ = g.emitTiledFieldAccess(&b, ie, "x")
	if !strings.Contains(b.String(), "const ") {
		t.Fatalf("expected const qualifier preserved on tiled pointer temp, got:\n%s", b.String())
	}
}

func TestR7VerifyStackUsageLibMode(t *testing.T) {
	tmp := t.TempDir()
	cFile := filepath.Join(tmp, "lib.c")
	suFile := filepath.Join(tmp, "lib.su")
	if err := os.WriteFile(cFile, []byte("void foo(void) { bar(); }\nvoid bar(void) {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(suFile, []byte("lib.c:1:6:foo\t32\tstatic\nlib.c:2:6:bar\t48\tstatic\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := checkStackBudget(tmp, filepath.Join(tmp, "out"), []string{cFile}, 128); err != nil {
		t.Fatalf("expected lib mode stack usage within budget, got error: %v", err)
	}
	if err := checkStackBudget(tmp, filepath.Join(tmp, "out"), []string{cFile}, 64); err == nil {
		t.Fatalf("expected lib mode stack usage to fail when max 64 < 80")
	}
}
