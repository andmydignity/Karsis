package ts

import (
	"math"
	"math/big"
	"strings"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
	"karsis/targets/shared"
)

func newCovEmitter() *emitter {
	return &emitter{
		Writer:     shared.Writer{Unit: "  "},
		prog:       &sema.CheckedProgram{ExprTypes: map[syntax.Expr]*sema.Type{}},
		deferFlags: map[int]string{},
		asyncFuncs: map[string]bool{},
	}
}

func assertPanics(t *testing.T, name string, fn func()) {
	t.Helper()
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("%s: expected panic, got none", name)
		}
	}()
	fn()
}

func TestTSCovEmitSyntaxExpr(t *testing.T) {
	e := newCovEmitter()

	if got := e.emitSyntaxExpr(nil); got != "undefined" {
		t.Fatalf("nil = %q", got)
	}
	if got := e.emitSyntaxExpr(&syntax.IdentExpr{Name: "foo"}); got != "foo" {
		t.Fatalf("ident = %q", got)
	}
	if got := e.emitSyntaxExpr(&syntax.IdentExpr{Name: "class"}); got != "k_class" {
		t.Fatalf("reserved ident = %q", got)
	}
	if got := e.emitSyntaxExpr(&syntax.ThisExpr{}); got != "this" {
		t.Fatalf("this = %q", got)
	}
	if got := e.emitSyntaxExpr(&syntax.BoolLitExpr{Value: true}); got != "true" {
		t.Fatalf("bool true = %q", got)
	}
	if got := e.emitSyntaxExpr(&syntax.BoolLitExpr{Value: false}); got != "false" {
		t.Fatalf("bool false = %q", got)
	}

	intLit := &syntax.IntLitExpr{Lexeme: "1_000"}
	if got := e.emitSyntaxExpr(intLit); got != "1000" {
		t.Fatalf("int lit = %q", got)
	}
	bigLit := &syntax.IntLitExpr{Lexeme: "42_000"}
	e.prog.ExprTypes[bigLit] = sema.TI64
	if got := e.emitSyntaxExpr(bigLit); got != "42000n" {
		t.Fatalf("bigint lit = %q", got)
	}

	if got := e.emitSyntaxExpr(&syntax.FloatLitExpr{Lexeme: "3.14f"}); got != "3.14" {
		t.Fatalf("float lit f = %q", got)
	}
	if got := e.emitSyntaxExpr(&syntax.FloatLitExpr{Lexeme: "2.5"}); got != "2.5" {
		t.Fatalf("float lit = %q", got)
	}
	if got := e.emitSyntaxExpr(&syntax.CharLitExpr{Lexeme: "'a'"}); got != "('a').charCodeAt(0)" {
		t.Fatalf("char lit = %q", got)
	}
	if got := e.emitSyntaxExpr(&syntax.StringLitExpr{Lexeme: `"hi"`}); got != `"hi"` {
		t.Fatalf("string lit = %q", got)
	}

	nilUntyped := &syntax.NilExpr{}
	if got := e.emitSyntaxExpr(nilUntyped); got != "{ value: undefined as any, valid: false }" {
		t.Fatalf("untyped nil = %q", got)
	}
	nilOpt := &syntax.NilExpr{}
	e.prog.ExprTypes[nilOpt] = &sema.Type{Kind: sema.Nullable, Elem: sema.TI32}
	if got := e.emitSyntaxExpr(nilOpt); got != "rt.karsisNone(0)" {
		t.Fatalf("nullable nil = %q", got)
	}

	if got := e.emitSyntaxExpr(&syntax.TypeBoundExpr{Kind: syntax.KW_I8, Bound: "max"}); got != "127" {
		t.Fatalf("type bound = %q", got)
	}

	szExpr := &syntax.SizeAlignExpr{Op: syntax.SIZEOF}
	e.prog.ExprTypes[szExpr] = sema.TI32
	if got := e.emitSyntaxExpr(szExpr); got != "4" {
		t.Fatalf("sizeof = %q", got)
	}
	alExpr := &syntax.SizeAlignExpr{Op: syntax.ALIGNOF}
	e.prog.ExprTypes[alExpr] = sema.TI64
	if got := e.emitSyntaxExpr(alExpr); got != "8" {
		t.Fatalf("alignof = %q", got)
	}

	if got := e.emitSyntaxExpr(&syntax.DeclassifyExpr{Expr: &syntax.IdentExpr{Name: "sec"}}); got != "sec" {
		t.Fatalf("declassify = %q", got)
	}

	// ChainedCmpExpr: 2 operands
	cc2 := &syntax.ChainedCmpExpr{
		Operands: []syntax.Expr{&syntax.IdentExpr{Name: "a"}, &syntax.IdentExpr{Name: "b"}},
		Ops:      []syntax.Kind{syntax.LT},
	}
	if got := e.emitSyntaxExpr(cc2); got != "(a < b)" {
		t.Fatalf("chained cmp 2 = %q", got)
	}
	// ChainedCmpExpr: 3 operands
	cc3 := &syntax.ChainedCmpExpr{
		Operands: []syntax.Expr{
			&syntax.IdentExpr{Name: "a"},
			&syntax.IdentExpr{Name: "b"},
			&syntax.IdentExpr{Name: "c"},
		},
		Ops: []syntax.Kind{syntax.LT, syntax.LE},
	}
	if got := e.emitSyntaxExpr(cc3); !strings.Contains(got, "const _cmp") || !strings.Contains(got, "&&") {
		t.Fatalf("chained cmp 3 = %q", got)
	}

	// BinaryExpr
	bin := &syntax.BinaryExpr{
		Op:    syntax.PLUS,
		Left:  &syntax.IdentExpr{Name: "x"},
		Right: &syntax.IdentExpr{Name: "y"},
	}
	if got := e.emitSyntaxExpr(bin); got != "(x + y)" {
		t.Fatalf("binary = %q", got)
	}

	// MemberExpr (normal & pointer auto-deref)
	tgt := &syntax.IdentExpr{Name: "p"}
	mem := &syntax.MemberExpr{Target: tgt, Name: "x"}
	if got := e.emitSyntaxExpr(mem); got != "p.x" {
		t.Fatalf("member = %q", got)
	}
	e.prog.ExprTypes[tgt] = &sema.Type{Kind: sema.Pointer, Elem: sema.TI32}
	if got := e.emitSyntaxExpr(mem); got != "p.value.x" {
		t.Fatalf("member ptr = %q", got)
	}

	// UnaryExpr
	un := &syntax.UnaryExpr{Op: syntax.MINUS, Operand: &syntax.IdentExpr{Name: "x"}}
	if got := e.emitSyntaxExpr(un); got != "(-(x))" {
		t.Fatalf("unary = %q", got)
	}

	// IndexExpr
	idx := &syntax.IndexExpr{Target: &syntax.IdentExpr{Name: "arr"}, Index: &syntax.IdentExpr{Name: "i"}}
	if got := e.emitSyntaxExpr(idx); got != "arr[i]" {
		t.Fatalf("index = %q", got)
	}

	// CallExpr
	call := &syntax.CallExpr{
		Callee: &syntax.IdentExpr{Name: "fn"},
		Args: []syntax.CallArg{
			{Expr: &syntax.IdentExpr{Name: "a"}},
			{Expr: &syntax.IntLitExpr{Lexeme: "2"}},
		},
	}
	if got := e.emitSyntaxExpr(call); got != "fn(a, 2)" {
		t.Fatalf("call = %q", got)
	}

	// Panics for unknown SizeAlignExpr type and unsupported syntax.Expr
	assertPanics(t, "SizeAlignExpr unknown type", func() {
		e.emitSyntaxExpr(&syntax.SizeAlignExpr{Op: syntax.SIZEOF})
	})
	assertPanics(t, "unsupported syntax.Expr", func() {
		e.emitSyntaxExpr(&syntax.SliceExpr{Target: &syntax.IdentExpr{Name: "s"}})
	})
}

func TestTSCovStdHelpers(t *testing.T) {
	e := newCovEmitter()

	// stdTypeArg
	arg := &ir.IdentExpr{Name: "x"}
	arg.Typ = sema.TUI16
	call := &ir.CallExpr{Args: []ir.Expr{arg}}

	ctTypeArg := &sema.CallTarget{
		TypeArgs: []sema.GenArg{{IsType: true, Type: sema.TI64}},
	}
	if got := e.stdTypeArg(call, ctTypeArg, 0); got != sema.TI64 {
		t.Fatalf("stdTypeArg TypeArgs = %v", got)
	}
	if got := e.stdTypeArg(call, nil, 0); got != sema.TUI16 {
		t.Fatalf("stdTypeArg arg fallback = %v", got)
	}
	if got := e.stdTypeArg(call, nil, 5); got != nil {
		t.Fatalf("stdTypeArg out of range = %v", got)
	}
	if got := e.stdTypeArg(nil, nil, 0); got != nil {
		t.Fatalf("stdTypeArg nil = %v", got)
	}

	// stdBitWidth
	if got := e.stdBitWidth(call, ctTypeArg); got != 64 {
		t.Fatalf("stdBitWidth 64 = %d", got)
	}
	if got := e.stdBitWidth(call, nil); got != 16 {
		t.Fatalf("stdBitWidth 16 = %d", got)
	}
	if got := e.stdBitWidth(nil, nil); got != 32 {
		t.Fatalf("stdBitWidth default = %d", got)
	}

	// isUnsigned32OrLess
	cases := []struct {
		typ  *sema.Type
		want bool
	}{
		{nil, false},
		{sema.TUI8, true},
		{sema.TUI16, true},
		{sema.TUI32, true},
		{sema.TChar, true},
		{sema.TSizeT, true},
		{&sema.Type{Kind: sema.Bitset, Len: 16}, true},
		{&sema.Type{Kind: sema.Bitset, Len: 64}, false},
		{sema.TI32, false},
		{sema.TUI64, false},
	}
	for _, tc := range cases {
		if got := isUnsigned32OrLess(tc.typ); got != tc.want {
			t.Errorf("isUnsigned32OrLess(%v) = %v, want %v", tc.typ, got, tc.want)
		}
	}
}

func TestTSCovStructInstNameAndAsyncFuncs(t *testing.T) {
	if got := structInstName(nil); got != "" {
		t.Fatalf("nil structInstName = %q", got)
	}
	if got := structInstName(&sema.StructInstance{Type: &sema.Type{Name: "TName"}, Decl: &syntax.StructDecl{Name: "DName"}, CName: "CName"}); got != "TName" {
		t.Fatalf("Type.Name structInstName = %q", got)
	}
	if got := structInstName(&sema.StructInstance{Decl: &syntax.StructDecl{Name: "DName"}, CName: "CName"}); got != "DName" {
		t.Fatalf("Decl.Name structInstName = %q", got)
	}
	if got := structInstName(&sema.StructInstance{CName: "CName"}); got != "CName" {
		t.Fatalf("CName structInstName = %q", got)
	}

	owner := &sema.StructInstance{Type: &sema.Type{Name: "Worker"}}
	irProg := &ir.Program{
		Funcs: []*ir.Func{
			{Name: "syncFn", IsAsync: false},
			{Name: "asyncFn", Symbol: "sym_asyncFn", IsAsync: true, IsProducer: false},
			{Name: "prodFn", Symbol: "sym_prodFn", IsAsync: true, IsProducer: true},
		},
		Methods: []*ir.Func{
			{Name: "run", Symbol: "sym_Worker_run", IsAsync: true, Owner: owner},
			{Name: "syncRun", IsAsync: false, Owner: owner},
		},
	}
	got := asyncFuncsFromIR(irProg)
	for _, key := range []string{"asyncFn", "sym_asyncFn", "Worker.run", "sym_Worker_run"} {
		if !got[key] {
			t.Errorf("expected asyncFuncs[%q] = true", key)
		}
	}
	for _, key := range []string{"syncFn", "prodFn", "sym_prodFn", "Worker.syncRun"} {
		if got[key] {
			t.Errorf("expected asyncFuncs[%q] = false", key)
		}
	}
}

func TestTSCovEmitBindLHS(t *testing.T) {
	e := newCovEmitter()

	// Ident plain and pointer
	id := &ir.IdentExpr{Name: "x"}
	id.Typ = sema.TI32
	if got := e.emitBindLHS(id); got != "x" {
		t.Fatalf("ident = %q", got)
	}
	idPtr := &ir.IdentExpr{Name: "px"}
	idPtr.Typ = &sema.Type{Kind: sema.Pointer, Elem: sema.TI32}
	if got := e.emitBindLHS(idPtr); got != "px.value" {
		t.Fatalf("ident ptr = %q", got)
	}

	// IndexExpr array vs view
	arr := &ir.IdentExpr{Name: "arr"}
	arr.Typ = &sema.Type{Kind: sema.Array, Elem: sema.TI32, Len: 4}
	idxVal := &ir.IdentExpr{Name: "i"}
	idxArr := &ir.IndexExpr{Target: arr, Index: idxVal}
	idxArr.Typ = sema.TI32
	if got := e.emitBindLHS(idxArr); !strings.Contains(got, "[") {
		t.Fatalf("index arr = %q", got)
	}
	view := &ir.IdentExpr{Name: "vw"}
	view.Typ = &sema.Type{Kind: sema.View, Elem: sema.TI32}
	idxView := &ir.IndexExpr{Target: view, Index: idxVal}
	idxView.Typ = &sema.Type{Kind: sema.Pointer, Elem: sema.TI32}
	if got := e.emitBindLHS(idxView); !strings.Contains(got, ".data[") || !strings.HasSuffix(got, ".value") {
		t.Fatalf("index view ptr = %q", got)
	}

	// MemberExpr with AutoDeref
	base := &ir.IdentExpr{Name: "s"}
	mem := &ir.MemberExpr{Base: base, Name: "f", AutoDeref: true}
	mem.Typ = sema.TI32
	if got := e.emitBindLHS(mem); !strings.Contains(got, ".value.f") {
		t.Fatalf("member autoderef = %q", got)
	}

	// DerefExpr
	deref := &ir.DerefExpr{Operand: idPtr}
	if got := e.emitBindLHS(deref); !strings.HasSuffix(got, ".value") {
		t.Fatalf("deref = %q", got)
	}
}

func TestTSCovEmitExprAs(t *testing.T) {
	e := newCovEmitter()

	id := &ir.IdentExpr{Name: "v"}
	if got := e.emitExprAs(nil, sema.TI32); got != "undefined" {
		t.Fatalf("nil expr = %q", got)
	}
	if got := e.emitExprAs(id, nil); got != "v" {
		t.Fatalf("nil dst = %q", got)
	}
	if got := e.emitExprAs(id, sema.TI32); got != "v" {
		t.Fatalf("nil src = %q", got)
	}

	// Pointer -> value
	ptr := &ir.IdentExpr{Name: "p"}
	ptr.Typ = &sema.Type{Kind: sema.Pointer, Elem: sema.TI32}
	if got := e.emitExprAs(ptr, sema.TI32); got != "(p.value)" {
		t.Fatalf("ptr->val = %q", got)
	}

	// Array/Vec -> View
	arrT := &sema.Type{Kind: sema.Array, Elem: sema.TI32, Len: 3}
	arr := &ir.IdentExpr{Name: "a"}
	arr.Typ = arrT
	viewT := &sema.Type{Kind: sema.View, Elem: sema.TI32}
	if got := e.emitExprAs(arr, viewT); got != "rt.karsisViewFromArray(a)" {
		t.Fatalf("arr->view = %q", got)
	}

	// Non-nullable -> Nullable
	optT := &sema.Type{Kind: sema.Nullable, Elem: sema.TI32}
	num := &ir.IdentExpr{Name: "n"}
	num.Typ = sema.TI32
	if got := e.emitExprAs(num, optT); got != "rt.karsisSome(n)" {
		t.Fatalf("i32->opt = %q", got)
	}

	// 1D and 2D array clone vs literal
	if got := e.emitExprAs(arr, arrT); got != "[...a]" {
		t.Fatalf("arr1d clone = %q", got)
	}
	arr2T := &sema.Type{Kind: sema.Array, Elem: arrT, Len: 2}
	arr2 := &ir.IdentExpr{Name: "a2"}
	arr2.Typ = arr2T
	if got := e.emitExprAs(arr2, arr2T); got != "rt.karsisCloneArray(a2)" {
		t.Fatalf("arr2d clone = %q", got)
	}
	lit := &ir.CompositeLitExpr{}
	lit.Typ = arrT
	if got := e.emitExprAs(lit, arrT); !strings.HasPrefix(got, "Array.from") {
		t.Fatalf("arr lit = %q", got)
	}

	// Struct clone vs excluded packages
	sT := &sema.Type{Kind: sema.Struct, PkgName: "main", Name: "Pt"}
	s := &ir.IdentExpr{Name: "pt"}
	s.Typ = sT
	if got := e.emitExprAs(s, sT); got != "rt.karsisCloneValue(pt)" {
		t.Fatalf("struct clone = %q", got)
	}
	timeT := &sema.Type{Kind: sema.Struct, PkgName: "time", Name: "Instant"}
	tm := &ir.IdentExpr{Name: "tm"}
	tm.Typ = timeT
	if got := e.emitExprAs(tm, timeT); got != "tm" {
		t.Fatalf("time struct no clone = %q", got)
	}
}

func TestTSCovEmitTryExpr(t *testing.T) {
	// Void try with single return caller
	e1 := newCovEmitter()
	e1.retTypes = []*sema.Type{sema.TI32}
	call1 := &ir.CallExpr{Callee: &ir.IdentExpr{Name: "f"}}
	txVoid := &ir.TryExpr{Call: call1, OkValue: 1, HasOkValue: true}
	txVoid.Typ = sema.TVoid
	if got := e1.emitTryExpr(txVoid); got != "undefined" {
		t.Fatalf("void try = %q", got)
	}
	out1 := e1.String()
	if !strings.Contains(out1, "!== 1") || !strings.Contains(out1, "return _try_1;") {
		t.Fatalf("void try output:\n%s", out1)
	}

	// Non-void try with multi return caller
	e2 := newCovEmitter()
	e2.retTypes = []*sema.Type{sema.TI32, sema.TI32}
	txVal := &ir.TryExpr{Call: call1}
	txVal.Typ = sema.TI32
	if got := e2.emitTryExpr(txVal); !strings.HasSuffix(got, "[0]") {
		t.Fatalf("val try = %q", got)
	}
	out2 := e2.String()
	if !strings.Contains(out2, "[1] !== 0") || !strings.Contains(out2, "return [0, _try_1[1]];") {
		t.Fatalf("val try output:\n%s", out2)
	}
}

func TestTSCovEmitStmt(t *testing.T) {
	e := newCovEmitter()
	e.retTypes = []*sema.Type{sema.TI32}

	e.emitStmt(nil)
	e.emitStmt(&ir.RawStmt{Raw: nil})
	e.emitStmt(&ir.RawStmt{Raw: &syntax.LocalTypeAliasStmt{}})
	e.emitStmt(&ir.RawStmt{Raw: &syntax.ConstRequireStmt{}})

	// VarDeclStmt: discard, single, multi, multi with TryExpr
	e.emitStmt(&ir.VarDeclStmt{Names: []string{"_"}, Init: &ir.IdentExpr{Name: "x"}})
	e.emitStmt(&ir.VarDeclStmt{Names: []string{"a"}, IsConst: true, Init: &ir.IdentExpr{Name: "x"}, Types: []*sema.Type{sema.TI32}})
	e.emitStmt(&ir.VarDeclStmt{Names: []string{"m1", "_"}, Init: &ir.IdentExpr{Name: "pair"}})
	e.emitStmt(&ir.VarDeclStmt{
		Names: []string{"tv", "te"},
		Init:  &ir.TryExpr{Call: &ir.CallExpr{Callee: &ir.IdentExpr{Name: "g"}}},
	})

	// AssignStmt: discard, multi, bitset bool/expr, vec/slot assign & compound
	e.emitStmt(&ir.AssignStmt{Op: syntax.ASSIGN, LHS: []ir.Expr{&ir.IdentExpr{Name: "_"}}, RHS: &ir.IdentExpr{Name: "x"}})
	e.emitStmt(&ir.AssignStmt{
		Op:  syntax.ASSIGN,
		LHS: []ir.Expr{&ir.IdentExpr{Name: "_"}, &ir.IdentExpr{Name: "b"}},
		RHS: &ir.IdentExpr{Name: "pair"},
	})
	bsT := &sema.Type{Kind: sema.Bitset, Len: 64}
	bs := &ir.IdentExpr{Name: "bs"}
	bs.Typ = bsT
	e.emitStmt(&ir.AssignStmt{
		Op:  syntax.ASSIGN,
		LHS: []ir.Expr{&ir.IndexExpr{Target: bs, Index: &ir.IdentExpr{Name: "k"}, IsBitset: true}},
		RHS: &ir.LitExpr{Kind: ir.LitBool, BoolVal: true},
	})

	// WithStmt without and with Handle
	e.emitStmt(&ir.WithStmt{Body: []ir.Stmt{&ir.ExprStmt{Expr: &ir.IdentExpr{Name: "noop"}}}})
	e.emitStmt(&ir.WithStmt{
		Receiver: &ir.IdentExpr{Name: "slot"},
		Handle:   &ir.IdentExpr{Name: "h"},
		VarName:  "v",
		Body:     []ir.Stmt{&ir.ExprStmt{Expr: &ir.IdentExpr{Name: "noop"}}},
	})

	// TryWithStmt nullable, non-nullable, discard, else
	optRecv := &ir.IdentExpr{Name: "opt"}
	optRecv.Typ = &sema.Type{Kind: sema.Nullable, Elem: sema.TI32}
	e.emitStmt(&ir.TryWithStmt{
		Receiver: optRecv,
		VarName:  "val",
		Body:     []ir.Stmt{&ir.ExprStmt{Expr: &ir.IdentExpr{Name: "use"}}},
		Else:     []ir.Stmt{&ir.ExprStmt{Expr: &ir.IdentExpr{Name: "alt"}}},
	})
	e.emitStmt(&ir.TryWithStmt{
		Receiver: &ir.IdentExpr{Name: "rawOpt"},
		VarName:  "rv",
		Body:     []ir.Stmt{&ir.ExprStmt{Expr: &ir.IdentExpr{Name: "use"}}},
	})

	// BlockStmt with DeferStmt, JumpStmt, StreamSendStmt, ForStmt, ReturnStmt
	e.emitStmt(&ir.BlockStmt{
		Stmts: []ir.Stmt{
			&ir.DeferStmt{Body: []ir.Stmt{&ir.ExprStmt{Expr: &ir.IdentExpr{Name: "cleanup"}}}},
			&ir.ForStmt{Body: []ir.Stmt{
				&ir.JumpStmt{Kind: ir.JumpContinue},
				&ir.JumpStmt{Kind: ir.JumpBreak},
			}},
			&ir.StreamSendStmt{Value: &ir.IdentExpr{Name: "item"}},
		},
	})
	e.emitStmt(&ir.ReturnStmt{Values: []ir.Expr{&ir.IdentExpr{Name: "res"}}})

	out := e.String()
	for _, want := range []string{
		"const a: number = x;",
		"let m1 = _mv_",
		"let tv = _try_",
		"BigInt.asUintN(64,",
		"rt.karsisRef(_recv",
		"const val: number = _tw",
		"const rv = _tw",
		"for (; true; )",
		"continue;",
		"break;",
		"yield item;",
		"cleanup;",
		"return res;",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("emitStmt output missing %q\nfull output:\n%s", want, out)
		}
	}
}

func TestTSCovTypesConstAndIdent(t *testing.T) {
	if got := tsIdent("_"); got != "_" {
		t.Fatalf("tsIdent _ = %q", got)
	}
	if got := tsIdent("class"); got != "k_class" {
		t.Fatalf("tsIdent class = %q", got)
	}
	if got := tsIdent("ok"); got != "ok" {
		t.Fatalf("tsIdent ok = %q", got)
	}

	zeros := []struct {
		typ  *sema.Type
		want string
	}{
		{nil, "undefined"},
		{sema.TBool, "false"},
		{&sema.Type{Kind: sema.Bitset, Len: 8}, "0"},
		{&sema.Type{Kind: sema.Bitset, Len: 64}, "0n"},
		{sema.TI32, "0"},
		{sema.TI64, "0n"},
		{&sema.Type{Kind: sema.Array, Elem: sema.TI32, Len: 3}, "Array.from({ length: 3 }, () => 0)"},
		{&sema.Type{Kind: sema.Nullable, Elem: sema.TI32}, "rt.karsisNone(0)"},
		{&sema.Type{Kind: sema.Vec, Elem: sema.TI32}, "new rt.KarsisVec()"},
		{&sema.Type{Kind: sema.Slot, Elem: sema.TI32}, "new rt.KarsisSlot()"},
		{&sema.Type{Kind: sema.SlotHandle}, "{ idx: 0, gen: 0, instanceId: 0 }"},
		{&sema.Type{Kind: sema.Struct, PkgName: "conv", Name: "StrBuf", Len: 16}, "new rt.KarsisStrBuf(16)"},
		{&sema.Type{Kind: sema.Struct, PkgName: "io", Name: "Chunk", Len: 8}, "{ data: Array.from({ length: 8 }, () => 0), count: 0, code: 0 }"},
		{&sema.Type{Kind: sema.Struct, PkgName: "time", Name: "Instant"}, "{ monoNs: 0n }"},
		{&sema.Type{Kind: sema.Struct, PkgName: "main", Name: "MyStruct"}, "new MyStruct()"},
		{&sema.Type{Kind: sema.Pointer, Elem: sema.TI32}, "undefined as any"},
	}
	for _, tc := range zeros {
		if got := tsZeroExpr(tc.typ); got != tc.want {
			t.Errorf("tsZeroExpr(%v) = %q, want %q", tc.typ, got, tc.want)
		}
	}

	e := newCovEmitter()
	consts := []struct {
		cv   *sema.ConstVal
		want string
	}{
		{nil, "undefined"},
		{&sema.ConstVal{EnumMem: "Red", Type: &sema.Type{Kind: sema.Enum, PkgName: "main", Name: "Color"}}, "Color.Red"},
		{&sema.ConstVal{IntVal: big.NewInt(7), Type: sema.TI32}, "7"},
		{&sema.ConstVal{IntVal: big.NewInt(9), Type: sema.TI64}, "9n"},
		{&sema.ConstVal{BoolVal: true, Type: sema.TBool}, "true"},
		{&sema.ConstVal{BoolVal: false, Type: sema.TBool}, "false"},
		{&sema.ConstVal{FloatVal: math.Inf(1), Type: sema.TDouble}, "Infinity"},
		{&sema.ConstVal{FloatVal: math.Inf(-1), Type: sema.TDouble}, "-Infinity"},
		{&sema.ConstVal{FloatVal: math.NaN(), Type: sema.TDouble}, "NaN"},
		{&sema.ConstVal{FloatVal: 1.5, Type: sema.TDouble}, "1.5"},
		{&sema.ConstVal{StrVal: "hi", Type: &sema.Type{Kind: sema.UntypedString}}, `rt.karsisViewFromString("hi")`},
		{&sema.ConstVal{IsComp: true, Elems: []*sema.ConstVal{{IntVal: big.NewInt(1), Type: sema.TI32}, {IntVal: big.NewInt(2), Type: sema.TI32}}}, "[1, 2]"},
		{&sema.ConstVal{}, "0"},
	}
	for _, tc := range consts {
		if got := e.constVal(tc.cv); got != tc.want {
			t.Errorf("constVal(%+v) = %q, want %q", tc.cv, got, tc.want)
		}
	}
}
