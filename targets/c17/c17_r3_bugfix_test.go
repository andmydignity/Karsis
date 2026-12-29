package c17

import (
	"reflect"
	"strings"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func TestR3DirectSelfRecursionRecordedAndDetected(t *testing.T) {
	cSrc := `static int fact(int n) {
    if (n <= 1) return 1;
    return n * fact(n - 1);
}
`
	frames := map[string]StackFrame{
		"fact": {Bytes: 32, Dynamic: false},
	}
	cg := ExtractCCallGraph(cSrc, frames)
	if got := cg["fact"]; !reflect.DeepEqual(got, []string{"fact"}) {
		t.Fatalf("ExtractCCallGraph(fact) = %v, want [fact]", got)
	}
	_, _, hasDyn := ComputeMaxStack("fact", frames, cg)
	if !hasDyn {
		t.Fatalf("expected ComputeMaxStack to detect direct self-recursion cycle as dynamic")
	}
}

func TestR3ExtractCCallGraphSkipsCommentsAndLiterals(t *testing.T) {
	cSrc := `static int tricky(int x) {
    const char *s = "} fake_in_str(1); {";
    char c = '}';
    char q = '\'';
    // } fake_in_line_comment(2);
    /* } fake_in_block_comment(3); { */
    (void)s; (void)c; (void)q;
    if (x > 0) {
        return real_callee(x - 1);
    }
    return after_str_brace(0);
}
`
	cg := ExtractCCallGraph(cSrc, nil)
	want := []string{"real_callee", "after_str_brace"}
	if got := cg["tricky"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("ExtractCCallGraph(tricky) = %v, want %v", got, want)
	}
}

func TestR3BoundaryChecksNestedPointerAndViewAndCycles(t *testing.T) {
	ptrFieldT := sema.MakePointer(sema.TBool, false)
	viewFieldT := sema.MakeView(sema.TI32, false)
	structInfo := &sema.StructType{
		Fields: []sema.StructField{
			{Name: "p", Type: ptrFieldT},
			{Name: "v", Type: viewFieldT},
		},
	}
	holderT := &sema.Type{Kind: sema.Struct, Name: "Holder", StructInfo: structInfo}

	if !needsBoundaryCheck(holderT) {
		t.Fatalf("expected needsBoundaryCheck(Holder) == true for struct with Pointer/View fields")
	}

	g := newCovEdgeGen(false)
	g.emitBoundaryValueCheck(holderT, "*self")
	out := g.bodyBuf.String()
	for _, want := range []string{
		"KARSIS_UNTAGGED_ADDR(",
		"KARSIS_ALIGNOF(",
		"UINTPTR_MAX - sizeof(",
		"UINTPTR_MAX / sizeof(",
		"KARSIS_BOUNDARY_FAIL()",
		"> 1u",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("emitBoundaryValueCheck(Holder) missing %q in:\n%s", want, out)
		}
	}
	// Must not mutate a potentially const self field when checking nested views.
	if strings.Contains(out, "->data = NULL") {
		t.Errorf("emitBoundaryValueCheck(Holder) must not mutate nested view through pointer:\n%s", out)
	}

	// Cyclic struct: Node { next: *Node, children: view[Node], flag: bool }
	nodeInfo := &sema.StructType{}
	nodeT := &sema.Type{Kind: sema.Struct, Name: "Node", StructInfo: nodeInfo}
	nodeInfo.Fields = []sema.StructField{
		{Name: "next", Type: sema.MakePointer(nodeT, true)},
		{Name: "children", Type: sema.MakeView(nodeT, true)},
		{Name: "flag", Type: sema.TBool},
	}
	if !needsBoundaryCheck(nodeT) {
		t.Fatalf("expected needsBoundaryCheck(Node) == true")
	}
	g2 := newCovEdgeGen(false)
	g2.emitBoundaryValueCheck(nodeT, "*self")
	out2 := g2.bodyBuf.String()
	if !strings.Contains(out2, "KARSIS_UNTAGGED_ADDR(") || !strings.Contains(out2, "KARSIS_BOUNDARY_FAIL()") {
		t.Fatalf("expected cyclic Node boundary checks to be emitted, got:\n%s", out2)
	}
}

func TestR3ArrayRangeLitEvaluatesBoundsOnce(t *testing.T) {
	arrT := sema.MakeArray(sema.TI32, 4)
	callLo := covCall(covIdent("get_lo", sema.TI32), &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: &sema.FuncInstance{CName: "get_lo"}}, sema.TI32)
	callHi := covCall(covIdent("get_hi", sema.TI32), &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: &sema.FuncInstance{CName: "get_hi"}}, sema.TI32)
	rng := &ir.RangeExpr{Low: callLo, High: callHi}
	rng.Typ = arrT
	lit := &ir.CompositeLitExpr{Elems: []ir.Expr{rng}}
	lit.Typ = arrT

	g := newCovEdgeGen(false)
	var b strings.Builder
	g.emitCompositeLitExprC(&b, lit)
	code := b.String()

	if got := strings.Count(code, "get_lo("); got != 1 {
		t.Fatalf("expected get_lo() to be emitted once, got %d in:\n%s", got, code)
	}
	if got := strings.Count(code, "get_hi("); got != 1 {
		t.Fatalf("expected get_hi() to be emitted once, got %d in:\n%s", got, code)
	}
	if !strings.Contains(code, "KARSIS_RLO_") || !strings.Contains(code, "KARSIS_RHI_") {
		t.Fatalf("expected range bounds cached in RLO/RHI temporaries, got:\n%s", code)
	}
}

func TestR3ArrayCmpSecretWipesTemps(t *testing.T) {
	secElem := sema.MakeSecret(sema.TUI8)
	arrT := sema.MakeArray(secElem, 8)
	g := newCovEdgeGen(false)
	var b strings.Builder
	res := g.emitArrayCmpC(&b, syntax.EQ, arrT, arrT, "a", "b")
	code := b.String()
	if res == "" {
		t.Fatalf("expected non-empty result tmp")
	}
	if got := strings.Count(code, "KARSIS_WIPE_BYTES(&KARSIS_ARR"); got != 2 {
		t.Fatalf("expected both lTmp and rTmp wiped via KARSIS_WIPE_BYTES, got %d in:\n%s", got, code)
	}
}

func TestR3TiledSlotWithCachesReceiverPtr(t *testing.T) {
	slotT := sema.MakeSlot(sema.TI32, false)
	slotT.Tiled = true
	slotPtrT := sema.MakePointer(slotT, false)
	callRecv := covCall(covIdent("get_slot", slotPtrT), &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: &sema.FuncInstance{CName: "get_slot"}}, slotPtrT)
	recv := covDeref(callRecv, slotT)
	handle := covIdent("h", sema.TSlotHandle)
	stmt := &ir.WithStmt{
		Receiver: recv,
		Handle:   handle,
		VarName:  "elem",
		Body:     nil,
	}

	g := newCovEdgeGen(false)
	var b strings.Builder
	g.emitWithStmt(&b, stmt)
	code := b.String()

	if got := strings.Count(code, "get_slot("); got != 1 {
		t.Fatalf("expected receiver get_slot() evaluated once, got %d in:\n%s", got, code)
	}
	if !strings.Contains(code, "KARSIS_WS_") {
		t.Fatalf("expected receiver pointer cached in KARSIS_WS_ temporary, got:\n%s", code)
	}
	if !strings.Contains(code, "_contains(KARSIS_WS_") || !strings.Contains(code, "_get(KARSIS_WS_") || !strings.Contains(code, "_set(KARSIS_WS_") {
		t.Fatalf("expected _contains, _get, and _set to use cached KARSIS_WS_ pointer, got:\n%s", code)
	}
}
