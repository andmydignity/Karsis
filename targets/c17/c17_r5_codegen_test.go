package c17

import (
	"strings"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func TestR5TiledArrayCompoundAssign(t *testing.T) {
	g := newCovEdgeGen(true)
	elemT := sema.TI32
	arrT := &sema.Type{Kind: sema.Array, Elem: elemT, Len: 8, Tiled: true}
	tgt := covIdent("arr", arrT)
	idx := covLitInt("2", sema.TSizeT)
	rhs := covLitInt("5", elemT)
	ie := &ir.IndexExpr{Target: tgt, Index: idx}
	ie.Typ = elemT

	var b strings.Builder
	g.emitAssignStmt(&b, &ir.AssignStmt{
		LHS: []ir.Expr{ie},
		Op:  syntax.PLUS_EQ,
		RHS: rhs,
	})
	out := b.String()
	for _, want := range []string{"_get(", "_set(", "KARSIS_FAULT_UNWIND()", "__builtin_add_overflow"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in tiled += C:\n%s", want, out)
		}
	}

	b.Reset()
	g.emitAssignStmt(&b, &ir.AssignStmt{
		LHS: []ir.Expr{ie},
		Op:  syntax.SLASH_EQ,
		RHS: rhs,
	})
	out = b.String()
	for _, want := range []string{"_get(", "_set(", "-2147483647 - 1", "KARSIS_FAULT_UNWIND()"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in tiled /= C:\n%s", want, out)
		}
	}
}

func TestR5LibModeSkipsSecretGlobals(t *testing.T) {
	g := newCovEdgeGen(false)
	g.opts.Mode = "lib"
	g.prog = &sema.CheckedProgram{
		PkgName:   "sec",
		PkgPath:   "3sec",
		LibPrefix: "3sec",
		Globals: []*sema.GlobalInstance{
			{
				Name: "PUB_VAL",
				Type: sema.TI32,
				Val:  &sema.ConstVal{},
				Decl: &syntax.GlobalDecl{Vis: syntax.VisPublic},
			},
			{
				Name: "SEC_KEY",
				Type: sema.MakeSecret(sema.TI32),
				Val:  &sema.ConstVal{},
				Decl: &syntax.GlobalDecl{Vis: syntax.VisPublic},
			},
		},
	}
	hdr := g.generateLib()
	if !strings.Contains(hdr, "PUB_VAL") {
		t.Fatalf("expected public non-secret global in lib header:\n%s", hdr)
	}
	if strings.Contains(hdr, "SEC_KEY") {
		t.Fatalf("secret global leaked into lib header:\n%s", hdr)
	}
	g.emitGlobals()
	body := g.bodyBuf.String()
	if !strings.Contains(body, "PUB_VAL") {
		t.Fatalf("expected public non-secret global in lib C body:\n%s", body)
	}
	if strings.Contains(body, "SEC_KEY") {
		t.Fatalf("secret global leaked into lib C body:\n%s", body)
	}
}

func TestR5ContainerIndexAssignDivAndCache(t *testing.T) {
	g := newCovEdgeGen(true)
	vecT := &sema.Type{Kind: sema.Vec, Elem: sema.TI32}
	tgt := covIdent("v", vecT)
	idx := covLitInt("0", sema.TSizeT)
	rhs := covLitInt("2", sema.TI32)
	ie := &ir.IndexExpr{Target: tgt, Index: idx}
	ie.Typ = sema.TI32

	var b strings.Builder
	g.emitContainerIndexAssign(&b, ie, syntax.SLASH_EQ, rhs)
	out := b.String()
	if !strings.Contains(out, "KARSIS_CSP_") {
		t.Fatalf("expected cached pointer temp CSP in container index assign:\n%s", out)
	}
	if !strings.Contains(out, "-2147483647 - 1") || !strings.Contains(out, "KARSIS_FAULT_UNWIND()") {
		t.Fatalf("expected hardened div check for SLASH_EQ:\n%s", out)
	}
	if strings.Count(out, "&(v)") != 1 {
		t.Fatalf("expected target evaluated once in container index assign, got:\n%s", out)
	}
}

func TestR5NullableNetFsReceiverHardenedCheck(t *testing.T) {
	g := newCovEdgeGen(true)
	fileT := &sema.Type{Kind: sema.Struct, PkgName: "fs", Name: "File"}
	nullFileT := sema.MakeNullable(fileT)
	recv := covIdent("f", nullFileT)
	ct := &sema.CallTarget{
		Kind:       sema.CallMethod,
		MethodName: "fs.File.close",
	}
	call := &ir.CallExpr{
		Target: ct,
		Callee: &ir.MemberExpr{Base: recv, Name: "close"},
	}
	var b strings.Builder
	out := g.emitBuiltinMethodCall(&b, call, ct)
	if !strings.Contains(b.String(), "->valid != 1u") || !strings.Contains(b.String(), "KARSIS_FAULT_UNWIND()") {
		t.Fatalf("expected hardened valid != 1u check for nullable fs.File.close:\n%s\nexpr: %s", b.String(), out)
	}
}

func TestR5LetExprSecretWipeAndMangle(t *testing.T) {
	g := newCovEdgeGen(false)
	secT := sema.MakeSecret(sema.TI32)
	val := covLitInt("42", secT)
	body := covIdent("s_key", secT)
	ex := &ir.LetExpr{
		Name:  "s_key",
		Value: val,
		Body:  body,
	}
	ex.Typ = secT

	var b strings.Builder
	res := g.emitLetExprC(&b, ex, secT)
	out := b.String()
	wantName := mangleVar("s_key")
	if !strings.Contains(out, wantName+" =") {
		t.Fatalf("expected mangled let var %q in:\n%s", wantName, out)
	}
	if !strings.Contains(out, "KARSIS_CLEANUP_NODE_T") || !strings.Contains(out, "KARSIS_CLEANUP_NODE_INIT_WIPE") {
		t.Fatalf("expected cleanup wipe node for secret let expr:\n%s", out)
	}
	if res != wantName {
		t.Fatalf("res = %q, want %q", res, wantName)
	}
}

func TestR5ParseStackUsageKeepsMaxBytesWithDynamic(t *testing.T) {
	su := "a.c:10:5:foo\t512\tstatic\na.c:20:5:foo\t64\tdynamic\n"
	frames := ParseStackUsage(su)
	fr, ok := frames["foo"]
	if !ok {
		t.Fatal("missing frame foo")
	}
	if fr.Bytes != 512 {
		t.Fatalf("Bytes = %d, want 512", fr.Bytes)
	}
	if !fr.Dynamic {
		t.Fatal("expected Dynamic = true")
	}
}

func TestR5TiledFieldAccessRvalueTemp(t *testing.T) {
	g := newCovEdgeGen(false)
	elemT := &sema.Type{
		Kind: sema.Struct,
		Name: "P",
	}
	arrT := &sema.Type{Kind: sema.Array, Elem: elemT, Len: 4, Tiled: true}
	rvalCall := &ir.CallExpr{Target: &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: &sema.FuncInstance{Name: "mk"}}}
	rvalCall.Typ = arrT
	idx := covLitInt("1", sema.TSizeT)
	ie := &ir.IndexExpr{Target: rvalCall, Index: idx}
	ie.Typ = elemT

	var b strings.Builder
	_ = g.emitTiledFieldAccess(&b, ie, "x")
	out := b.String()
	if !strings.Contains(out, "KARSIS_TVAL_") {
		t.Fatalf("expected value temporary TVAL for rvalue tiled field access:\n%s", out)
	}
}
