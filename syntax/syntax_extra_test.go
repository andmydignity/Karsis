package syntax_test

import (
	"slices"
	"strings"
	"testing"

	"karsis/syntax"
)

func mustParseOK(t *testing.T, src string) *syntax.File {
	t.Helper()
	f, lerrs, perrs := parseAll(src)
	if len(lerrs) > 0 {
		t.Fatalf("unexpected lex errors for %q: %v", src, lerrs)
	}
	if len(perrs) > 0 {
		t.Fatalf("unexpected parse errors for %q: %v", src, perrs)
	}
	return f
}

func mustParseErr(t *testing.T, src, want string) {
	t.Helper()
	_, lerrs, perrs := parseAll(src)
	if len(lerrs) > 0 {
		t.Fatalf("unexpected lex errors for %q: %v", src, lerrs)
	}
	if len(perrs) == 0 {
		t.Fatalf("expected parse error containing %q for %q, got none", want, src)
	}
	var msg strings.Builder
	for _, e := range perrs {
		msg.WriteString(e.Msg)
		msg.WriteByte('\n')
	}
	if !strings.Contains(strings.ToLower(msg.String()), strings.ToLower(want)) {
		t.Fatalf("parse errors %q do not contain %q", msg.String(), want)
	}
}

func mustLexErr(t *testing.T, src, want string) {
	t.Helper()
	_, lerrs := lexAll(src)
	if len(lerrs) == 0 {
		t.Fatalf("expected lex error containing %q for %q, got none", want, src)
	}
	var msg strings.Builder
	for _, e := range lerrs {
		msg.WriteString(e.Msg)
		msg.WriteByte('\n')
	}
	if !strings.Contains(strings.ToLower(msg.String()), strings.ToLower(want)) {
		t.Fatalf("lex errors %q do not contain %q", msg.String(), want)
	}
}

func TestParseRelationalChains(t *testing.T) {
	t.Run("valid_chains", func(t *testing.T) {
		f := mustParseOK(t, `
void f(i32 a, i32 b, i32 c) {
	_ = a < b < c
	_ = a <= b < c
	_ = a > b >= c
	_ = a < b
}
`)
		stmts := f.Decls[0].(*syntax.FuncDecl).Body.Stmts
		for i := 0; i < 3; i++ {
			as := stmts[i].(*syntax.AssignStmt)
			cc, ok := as.RHS.(*syntax.ChainedCmpExpr)
			if !ok || len(cc.Operands) != 3 || len(cc.Ops) != 2 {
				t.Fatalf("stmt[%d]: expected 3-operand ChainedCmpExpr, got %#v", i, as.RHS)
			}
		}
		if _, ok := stmts[3].(*syntax.AssignStmt).RHS.(*syntax.BinaryExpr); !ok {
			t.Fatalf("expected BinaryExpr for 2-operand relational")
		}
	})

	mixed := []struct {
		name string
		src  string
	}{
		{"lt_gt", "void f(i32 a, i32 b, i32 c) { _ = a < b > c }\n"},
		{"le_ge", "void f(i32 a, i32 b, i32 c) { _ = a <= b >= c }\n"},
		{"gt_lt", "void f(i32 a, i32 b, i32 c) { _ = a > b < c }\n"},
	}
	for _, tc := range mixed {
		t.Run(tc.name, func(t *testing.T) {
			mustParseErr(t, tc.src, "cannot mix ascending and descending")
		})
	}
}

func TestParseTypeArgsAndGenericCalls(t *testing.T) {
	f := mustParseOK(t, `
import pkg
struct Pair[type T, i32 N] { T val }
void f([4]i32 arr, i32 lo, i32 hi, i32 x) {
	_ = foo[ui64](x)
	_ = foo[ui64.max](x)
	_ = foo[T*](x)
	_ = foo[T**](x)
	_ = foo[T*?](x)
	_ = foo[N * 2](x)
	_ = foo[pkg.Type](x)
	_ = foo[pkg.Enum.Member](x)
	_ = arr[lo:hi]
	_ = arr[:hi]
	_ = arr[lo:]
	_ = arr[lo]
	f2(arr...)
}
`)
	stmts := f.Decls[1].(*syntax.FuncDecl).Body.Stmts

	checkArg := func(idx int, wantType bool) {
		t.Helper()
		ce, ok := stmts[idx].(*syntax.AssignStmt).RHS.(*syntax.CallExpr)
		if !ok || len(ce.TypeArgs) != 1 {
			t.Fatalf("stmt[%d]: expected CallExpr with 1 type arg, got %#v", idx, stmts[idx])
		}
		if wantType && ce.TypeArgs[0].Type == nil {
			t.Fatalf("stmt[%d]: expected TypeArg.Type, got Expr %#v", idx, ce.TypeArgs[0].Expr)
		}
		if !wantType && ce.TypeArgs[0].Expr == nil {
			t.Fatalf("stmt[%d]: expected TypeArg.Expr, got Type %#v", idx, ce.TypeArgs[0].Type)
		}
	}

	checkArg(0, true)  // ui64
	checkArg(1, false) // ui64.max
	checkArg(2, true)  // T*
	checkArg(3, true)  // T**
	checkArg(4, true)  // T*?
	checkArg(5, false) // N * 2
	checkArg(6, true)  // pkg.Type
	checkArg(7, false) // pkg.Enum.Member

	for i := 8; i <= 10; i++ {
		if _, ok := stmts[i].(*syntax.AssignStmt).RHS.(*syntax.SliceExpr); !ok {
			t.Fatalf("stmt[%d]: expected SliceExpr, got %#v", i, stmts[i])
		}
	}
	if _, ok := stmts[11].(*syntax.AssignStmt).RHS.(*syntax.IndexExpr); !ok {
		t.Fatalf("stmt[11]: expected IndexExpr, got %#v", stmts[11])
	}
	varCall := stmts[12].(*syntax.ExprStmt).Expr.(*syntax.CallExpr)
	if len(varCall.Args) != 1 || !varCall.Args[0].Ellipsis {
		t.Fatalf("expected variadic CallArg, got %#v", varCall.Args)
	}
}

func TestParseCompositeLitBody(t *testing.T) {
	f := mustParseOK(t, `
struct S { i32 a; i32 b }
void f() {
	_ = [4]i32{0..3}
	_ = S{1, 2,}
}
`)
	stmts := f.Decls[1].(*syntax.FuncDecl).Body.Stmts
	cl0 := stmts[0].(*syntax.AssignStmt).RHS.(*syntax.CompositeLitExpr)
	if len(cl0.Elems) != 1 {
		t.Fatalf("expected 1 range elem, got %d", len(cl0.Elems))
	}
	if _, ok := cl0.Elems[0].(*syntax.RangeExpr); !ok {
		t.Fatalf("expected RangeExpr, got %T", cl0.Elems[0])
	}
	cl1 := stmts[1].(*syntax.AssignStmt).RHS.(*syntax.CompositeLitExpr)
	if len(cl1.Elems) != 2 {
		t.Fatalf("expected 2 elems with trailing comma, got %d", len(cl1.Elems))
	}

	mustParseErr(t, "void f() { _ = [4]i32{0..3, 9} }\n", "range initializer cannot be combined")
}

func TestParsePrimaryForms(t *testing.T) {
	f := mustParseOK(t, `
void f(i32 e, slot.Handle h) {
	_ = secret(e)
	_ = sizeof(i32)
	_ = alignof(i64)
	_ = declassify(e)
	_ = i32.min
	_ = i32.max
	_ = h
}
`)
	stmts := f.Decls[0].(*syntax.FuncDecl).Body.Stmts
	if ce, ok := stmts[0].(*syntax.AssignStmt).RHS.(*syntax.ConversionExpr); !ok || !ce.IsSecret {
		t.Fatalf("expected secret ConversionExpr, got %#v", stmts[0])
	}
	if sa, ok := stmts[1].(*syntax.AssignStmt).RHS.(*syntax.SizeAlignExpr); !ok || sa.Op != syntax.SIZEOF {
		t.Fatalf("expected SIZEOF SizeAlignExpr, got %#v", stmts[1])
	}
	if sa, ok := stmts[2].(*syntax.AssignStmt).RHS.(*syntax.SizeAlignExpr); !ok || sa.Op != syntax.ALIGNOF {
		t.Fatalf("expected ALIGNOF SizeAlignExpr, got %#v", stmts[2])
	}
	if _, ok := stmts[3].(*syntax.AssignStmt).RHS.(*syntax.DeclassifyExpr); !ok {
		t.Fatalf("expected DeclassifyExpr, got %#v", stmts[3])
	}
	if tb, ok := stmts[4].(*syntax.AssignStmt).RHS.(*syntax.TypeBoundExpr); !ok || tb.Bound != "min" {
		t.Fatalf("expected i32.min TypeBoundExpr, got %#v", stmts[4])
	}
	if tb, ok := stmts[5].(*syntax.AssignStmt).RHS.(*syntax.TypeBoundExpr); !ok || tb.Bound != "max" {
		t.Fatalf("expected i32.max TypeBoundExpr, got %#v", stmts[5])
	}
	paramTy := f.Decls[0].(*syntax.FuncDecl).Params[1].Type
	if _, ok := paramTy.(*syntax.SlotHandleType); !ok {
		t.Fatalf("expected SlotHandleType, got %T", paramTy)
	}

	mustParseErr(t, "void f() { if [2]i32{1, 2} == [2]i32{1, 2} {} }\n", "unparenthesized composite literal")
	mustParseErr(t, "void f(slot.Other h) {}\n", "expected 'Handle'")
}

func TestParseSwitchIfDefer(t *testing.T) {
	f := mustParseOK(t, `
void f(i32 x) {
	switch x {
	case 1, 2:
		break
	default:
		break
	}
	if x < 0 {
		x = 0
	} else if x > 10 {
		x = 10
	} else {
		x = 5
	}
	defer f(x)
	defer { x = 1 }
}
`)
	stmts := f.Decls[0].(*syntax.FuncDecl).Body.Stmts
	sw := stmts[0].(*syntax.SwitchStmt)
	if len(sw.Cases) != 1 || len(sw.Cases[0].Exprs) != 2 || sw.Default == nil {
		t.Fatalf("unexpected SwitchStmt: %#v", sw)
	}
	ifStmt := stmts[1].(*syntax.IfStmt)
	if _, ok := ifStmt.Else.(*syntax.IfStmt); !ok {
		t.Fatalf("expected else-if chain, got %T", ifStmt.Else)
	}
	if _, ok := stmts[2].(*syntax.DeferStmt); !ok {
		t.Fatalf("expected DeferStmt (call), got %T", stmts[2])
	}
	if _, ok := stmts[3].(*syntax.DeferStmt); !ok {
		t.Fatalf("expected DeferStmt (block), got %T", stmts[3])
	}

	mustParseErr(t, "void f(i32 x) { switch x { default: break; case 1: break } }\n", "must be the last clause")
	mustParseErr(t, "void f(i32 x) { switch x { default: break; default: break } }\n", "duplicate 'default'")
	mustParseErr(t, "void f(i32 x) { defer x.with(h) {} }\n", "cannot wrap .with or .tryWith")
	mustParseErr(t, "void f(i32 x) { defer x.tryWith(h) {} }\n", "cannot wrap .with or .tryWith")
}

func TestParseWithStreamAssignForReturn(t *testing.T) {
	f := mustParseOK(t, `
struct S { i32 v; bool ok }
(i32 a, i32 b) pair(i32 x, i32 y) {
	return {x, y}
}
void f(i32 x, i32 a, i32 b) {
	x.with(f(a, b), v) { _ = v }
	x <- 42
	a += 1
	a, b = pair(a, b)
	for s := S{0, true}; s.ok; s.v++ {}
	for x < 10 { x++ }
	return
}
`)
	stmts := f.Decls[2].(*syntax.FuncDecl).Body.Stmts
	ws, ok := stmts[0].(*syntax.WithStmt)
	if !ok || ws.Handle == nil || ws.VarName != "v" {
		t.Fatalf("expected WithStmt with handle expression, got %#v", stmts[0])
	}
	if _, ok := stmts[1].(*syntax.StreamSendStmt); !ok {
		t.Fatalf("expected StreamSendStmt, got %T", stmts[1])
	}
	if as, ok := stmts[2].(*syntax.AssignStmt); !ok || as.Op != syntax.PLUS_EQ {
		t.Fatalf("expected += AssignStmt, got %#v", stmts[2])
	}
	if as, ok := stmts[3].(*syntax.AssignStmt); !ok || len(as.LHS) != 2 {
		t.Fatalf("expected multi-LHS AssignStmt, got %#v", stmts[3])
	}
	if fs, ok := stmts[4].(*syntax.ForStmt); !ok || fs.Init == nil || fs.Cond == nil || fs.Post == nil {
		t.Fatalf("expected 3-clause ForStmt with composite lit init, got %#v", stmts[4])
	}
	if fs, ok := stmts[5].(*syntax.ForStmt); !ok || fs.Init != nil || fs.Cond == nil {
		t.Fatalf("expected condition-only ForStmt, got %#v", stmts[5])
	}
	if rs, ok := stmts[6].(*syntax.ReturnStmt); !ok || len(rs.Values) != 0 {
		t.Fatalf("expected bare ReturnStmt, got %#v", stmts[6])
	}
	retPair := f.Decls[1].(*syntax.FuncDecl).Body.Stmts[0].(*syntax.ReturnStmt)
	if !retPair.Braced || len(retPair.Values) != 2 {
		t.Fatalf("expected braced ReturnStmt with 2 values, got %#v", retPair)
	}

	mustParseErr(t, "(void, i32) bad() {}\n", "void cannot be used inside a tuple return type")
	mustParseErr(t, "() bad() {}\n", "empty return type tuple")
	mustParseErr(t, "(i32) bad() {}\n", "single unnamed parenthesized return type")
}

func TestParseDeclsStructEnumInterfaceImportGlobal(t *testing.T) {
	f := mustParseOK(t, `
package demo
import "a/b/c" as my_c
const i32 MAX = 10
immut THRESH := 5
struct Widget[type T, i32 N] {
public:
	i32 x: x >= 0
private:
	T item
public:
	Widget(i32 v) { this.x = v }
}
enum Mode { Idle = 0, Run = 1 }
interface Runner {
	void run(i32 n) {
		require: n > 0
		ensure: n > 0
	}
}
`)
	if f.Package != "demo" || len(f.Imports) != 1 || f.Imports[0].Alias != "my_c" || !f.Imports[0].IsStr {
		t.Fatalf("unexpected file header: pkg=%q imports=%+v", f.Package, f.Imports)
	}
	g0 := f.Decls[0].(*syntax.GlobalDecl)
	g1 := f.Decls[1].(*syntax.GlobalDecl)
	if !g0.IsConst || g0.Name != "MAX" || g1.IsConst || g1.Name != "THRESH" {
		t.Fatalf("unexpected globals: %+v %+v", g0, g1)
	}
	sd := f.Decls[2].(*syntax.StructDecl)
	if len(sd.TypeParams) != 2 || sd.Ctor == nil || len(sd.Fields) != 2 {
		t.Fatalf("unexpected StructDecl: %#v", sd)
	}
	if sd.Fields[0].Vis != syntax.VisPublic || len(sd.Fields[0].Invariants) != 1 || sd.Fields[1].Vis != syntax.VisPrivate {
		t.Fatalf("unexpected field visibility/invariants: %#v", sd.Fields)
	}
	ed := f.Decls[3].(*syntax.EnumDecl)
	if len(ed.Members) != 2 || ed.Members[0].Value == nil {
		t.Fatalf("unexpected EnumDecl: %#v", ed)
	}
	id := f.Decls[4].(*syntax.InterfaceDecl)
	if len(id.Methods) != 1 || len(id.Methods[0].Contracts) != 2 {
		t.Fatalf("unexpected InterfaceDecl: %#v", id)
	}

	mustParseErr(t, "struct S { S() {} S() {} }\n", "duplicate constructor")
	mustParseErr(t, "box B { B() {} }\n", "expected type")
	mustParseErr(t, "enum E {}\n", "at least one enumerator")
	mustParseErr(t, "interface I { void f() { i32 x = 1 } }\n", "expected require or ensure")
}

func TestIsValidIdentAndLexerNegatives(t *testing.T) {
	if !syntax.IsValidIdent("valid_name1") {
		t.Fatal("expected valid_name1 to be valid")
	}
	for _, bad := range []string{"", "_a", "a_", "a__b", "myKARSIS", "1abc", "a-b"} {
		if syntax.IsValidIdent(bad) {
			t.Fatalf("expected IsValidIdent(%q) == false", bad)
		}
	}

	// scanChar negatives
	mustLexErr(t, "''", "empty character literal")
	mustLexErr(t, "'a", "unterminated character literal")
	mustLexErr(t, "'é'", "multi-byte UTF-8")
	mustLexErr(t, `'\na'`, "multi-character")

	// scanEscape negatives
	mustLexErr(t, `"\x"`, "invalid hexadecimal escape")
	mustLexErr(t, `"\400"`, "octal escape sequence out of range")
	mustLexErr(t, `"\q"`, "invalid escape sequence")

	// scanString unterminated
	mustLexErr(t, `"unterminated`, "unterminated string literal")

	// scanNumber negatives & C encoding prefix
	mustLexErr(t, "0x", "invalid hexadecimal literal")
	mustLexErr(t, "1f", "requires a decimal point or exponent")
	mustLexErr(t, "1e", "invalid floating-point exponent")
	mustLexErr(t, `u8"hi"`, "C encoding prefix")

	// Multi-line block comment triggers ASI.
	toks, lerrs := lexAll("x /* line1\nline2 */ y")
	if len(lerrs) > 0 {
		t.Fatalf("unexpected lex errors: %v", lerrs)
	}
	want := []syntax.Kind{syntax.IDENT, syntax.SEMI, syntax.IDENT, syntax.SEMI, syntax.EOF}
	if !slices.Equal(kinds(toks), want) || !toks[1].Inserted {
		t.Fatalf("expected ASI SEMI after multi-line block comment, got %+v", toks)
	}
}

func TestWalkDFSAndPrune(t *testing.T) {
	f := mustParseOK(t, `
void main() {
	if true {
		_ = 1
	} else {
		_ = 2
	}
}
`)
	var visitedAll []string
	syntax.Walk(f, func(n any) bool {
		switch n.(type) {
		case *syntax.File:
			visitedAll = append(visitedAll, "File")
		case *syntax.FuncDecl:
			visitedAll = append(visitedAll, "FuncDecl")
		case *syntax.FnBlock:
			visitedAll = append(visitedAll, "FnBlock")
		case *syntax.IfStmt:
			visitedAll = append(visitedAll, "IfStmt")
		case *syntax.BoolLitExpr:
			visitedAll = append(visitedAll, "BoolLit")
		case *syntax.BlockStmt:
			visitedAll = append(visitedAll, "BlockStmt")
		case *syntax.AssignStmt:
			visitedAll = append(visitedAll, "AssignStmt")
		}
		return true
	})
	wantAll := []string{"File", "FuncDecl", "FnBlock", "IfStmt", "BoolLit", "BlockStmt", "AssignStmt", "BlockStmt", "AssignStmt"}
	if !slices.Equal(visitedAll, wantAll) {
		t.Fatalf("DFS order = %v, want %v", visitedAll, wantAll)
	}

	var pruned []string
	syntax.Walk(f, func(n any) bool {
		switch n.(type) {
		case *syntax.File:
			pruned = append(pruned, "File")
		case *syntax.FuncDecl:
			pruned = append(pruned, "FuncDecl")
		case *syntax.IfStmt:
			pruned = append(pruned, "IfStmt")
			return false
		case *syntax.AssignStmt:
			pruned = append(pruned, "AssignStmt")
		}
		return true
	})
	wantPruned := []string{"File", "FuncDecl", "IfStmt"}
	if !slices.Equal(pruned, wantPruned) {
		t.Fatalf("pruned order = %v, want %v", pruned, wantPruned)
	}
}

func TestParseTypeLitOrConvAndLocalAliases(t *testing.T) {
	f := mustParseOK(t, `
import pkg
immut view[char] as Str
const require: { 1 == 1, 2 == 2 }
struct S {
	i32 v
	S(i32 x) { this.v = x }
	i32 get() { return this.v }
}
service void serve() {
	require: { 1 == 1 }
	i32 as MyInt
	immut ui64 as MyU64
	const i32 C = 1
	immut i32 I = 2
	const D := 3
	immut E := 4
	MyInt x = MyInt(C)
	y := i32(x)
	_ = y
	_ = bitset[8]{0}
	_ = view[i32]{}
	_ = vec[i32]{1, 2}
	_ = stream[i32, 4]{}
	_ = slot[i32]{}
	_ = i32?{1}
	_ = secret i32(x)
	_ = secret S{1}
	_ = +x
	_ = -x
	_ = &x
	_ = !false
	_ = ~x
	_ = 1.5f
	_ = 2.5F
	_ = 'a'
	_ = "hi"
	_ = nil
	_ = pkg.Item[i32]?{1}
	for range 0..3 {}
	for i := range 0..3 {}
	for i, v := range (vec[i32]{1}) { _ = i; _ = v }
	for size_t i := range 0..3 { _ = i }
	for pkg.Idx i := range 0..3 { _ = i }
	for ; x < 5; x++ { continue }
	loop { break }
	x.tryWith(v) { _ = v } else { _ = 0 }
	{ _ = 1 }
	const require: 1 == 1
	_ = x == 1 || x != 2 && x <= 3 && x >= 0
	x -= 1; x *= 2; x /= 2; x %= 3; x &= 1; x |= 2; x ^= 1; x <<= 1; x >>= 1
	_ = (x << 1) >> 1
}
`)
	if len(f.Decls) < 4 {
		t.Fatalf("expected >=4 top-level decls, got %d", len(f.Decls))
	}

	// Verify Walk hits all node kinds including nil.
	syntax.Walk(nil, func(any) bool { return true })
	seen := map[string]bool{}
	syntax.Walk(f, func(n any) bool {
		switch n.(type) {
		case *syntax.StructDecl:
			seen["StructDecl"] = true
		case *syntax.LoopStmt:
			seen["LoopStmt"] = true
		case *syntax.ForRangeStmt:
			seen["ForRangeStmt"] = true
		case *syntax.ForStmt:
			seen["ForStmt"] = true
		case *syntax.TryWithStmt:
			seen["TryWithStmt"] = true
		case *syntax.VarDeclStmt:
			seen["VarDeclStmt"] = true
		case *syntax.ShortDeclStmt:
			seen["ShortDeclStmt"] = true
		case *syntax.IncDecStmt:
			seen["IncDecStmt"] = true
		case *syntax.ReturnStmt:
			seen["ReturnStmt"] = true
		case *syntax.UnaryExpr:
			seen["UnaryExpr"] = true
		case *syntax.BinaryExpr:
			seen["BinaryExpr"] = true
		case *syntax.ConversionExpr:
			seen["ConversionExpr"] = true
		case *syntax.CompositeLitExpr:
			seen["CompositeLitExpr"] = true
		case *syntax.RangeExpr:
			seen["RangeExpr"] = true
		}
		return true
	})
	for _, k := range []string{
		"StructDecl", "LoopStmt", "ForRangeStmt", "ForStmt", "TryWithStmt",
		"VarDeclStmt", "ShortDeclStmt", "IncDecStmt", "ReturnStmt",
		"UnaryExpr", "BinaryExpr", "ConversionExpr", "CompositeLitExpr", "RangeExpr",
	} {
		if !seen[k] {
			t.Errorf("Walk did not visit %s", k)
		}
	}

	// Walk remaining node types: SwitchStmt, WithStmt, DeferStmt, StreamSendStmt, ChainedCmpExpr, CallExpr, IndexExpr, SliceExpr, MemberExpr, DeclassifyExpr.
	f2 := mustParseOK(t, `
void g([4]i32 a, i32 x) {
	switch x {
	case 1:
		a[0] = 1
	default:
		_ = a[0:2]
	}
	x.with(h, v) { _ = declassify(v) }
	defer g(a, x)
	x <- 1
	_ = 1 < 2 < 3
	_ = a[0]
	_ = x.m
}
`)
	seen2 := map[string]bool{}
	syntax.Walk(f2, func(n any) bool {
		switch n.(type) {
		case *syntax.SwitchStmt:
			seen2["SwitchStmt"] = true
		case *syntax.WithStmt:
			seen2["WithStmt"] = true
		case *syntax.DeferStmt:
			seen2["DeferStmt"] = true
		case *syntax.StreamSendStmt:
			seen2["StreamSendStmt"] = true
		case *syntax.ChainedCmpExpr:
			seen2["ChainedCmpExpr"] = true
		case *syntax.CallExpr:
			seen2["CallExpr"] = true
		case *syntax.IndexExpr:
			seen2["IndexExpr"] = true
		case *syntax.SliceExpr:
			seen2["SliceExpr"] = true
		case *syntax.MemberExpr:
			seen2["MemberExpr"] = true
		case *syntax.DeclassifyExpr:
			seen2["DeclassifyExpr"] = true
		case *syntax.ExprStmt:
			seen2["ExprStmt"] = true
		}
		return true
	})
	for _, k := range []string{
		"SwitchStmt", "WithStmt", "DeferStmt", "StreamSendStmt",
		"ChainedCmpExpr", "CallExpr", "IndexExpr", "SliceExpr",
		"MemberExpr", "DeclassifyExpr", "ExprStmt",
	} {
		if !seen2[k] {
			t.Errorf("Walk did not visit %s", k)
		}
	}
}

func TestLexerAndParserErrorFormatting(t *testing.T) {
	// Non-printable byte and printable unexpected character.
	_, lerrs := lexAll("\x01 @")
	if len(lerrs) < 2 {
		t.Fatalf("expected >=2 lex errors, got %v", lerrs)
	}
	if !strings.Contains(lerrs[0].Error(), "0x01") || !strings.Contains(lerrs[1].Error(), "@") {
		t.Fatalf("unexpected LexError.Error(): %q, %q", lerrs[0].Error(), lerrs[1].Error())
	}

	// ParseError.Error() and syncDecl recovery.
	_, _, perrs := parseAll("public const require: 1 == 1\n???\nstruct OK { i32 x }\n")
	if len(perrs) < 2 {
		t.Fatalf("expected >=2 parse errors, got %v", perrs)
	}
	if !strings.Contains(perrs[0].Error(), "const require") {
		t.Fatalf("unexpected ParseError.Error(): %q", perrs[0].Error())
	}

	// Unknown Kind.String()
	if got := syntax.Kind(9999).String(); got == "" {
		t.Fatal("expected non-empty string for unknown Kind")
	}

	// Negative cases for uncovered parser branches.
	mustParseErr(t, "void f() { for range x {} }\n", "requires a range expression")
	mustParseErr(t, "void f() { for i := 0; i < 3; j := 1 {} }\n", "cannot be a declaration")
	mustParseErr(t, "void f() { for i := 0; i < 3; f() {} }\n", "must be an assignment or increment/decrement")
	mustParseErr(t, "void f() { _ = [4]i32 }\n", "expected '{'")
	mustParseErr(t, "void f() { _ = : }\n", "unexpected token")
	mustParseErr(t, "void f() { x := 1; _ = x[0 }\n", "expected ]")
	mustParseErr(t, "void f() { require: { 1 == 1 2 == 2 } }\n", "expected ',' or ';' or '}'")
	mustParseErr(t, "void f() { switch 1 { foo } }\n", "expected 'case' or 'default'")
}

func TestRound3SyntaxBranches(t *testing.T) {
	// Line comment collection & decrement operator.
	lx := syntax.NewLexer("c.krs", "// hello comment\nx--")
	toks, lerrs := lx.Tokenize()
	if len(lerrs) != 0 {
		t.Fatalf("unexpected lex errors: %v", lerrs)
	}
	if len(lx.Comments) != 1 || lx.Comments[0].Text != "// hello comment" {
		t.Fatalf("unexpected comments: %+v", lx.Comments)
	}
	foundDec := false
	for _, tok := range toks {
		if tok.Kind == syntax.DEC {
			foundDec = true
		}
	}
	if !foundDec {
		t.Fatalf("expected DEC token, got %v", toks)
	}

	// Lexer literal edge errors.
	for _, tc := range []struct {
		src  string
		want string
	}{
		{"0x", "invalid hexadecimal literal"},
		{"'", "unterminated character literal"},
		{"'\\", "unterminated character literal"},
		{"\"abc\\", "unterminated string literal"},
		{"\"abc\n", "unterminated string literal"},
	} {
		_, errs := lexAll(tc.src)
		if len(errs) == 0 || !strings.Contains(errs[0].Error(), tc.want) {
			t.Errorf("lexAll(%q) = %v, want %q", tc.src, errs, tc.want)
		}
	}

	// Parser branches: slash import, private decl, const require in struct,
	// generic method, secret/secret* unqual type, nil expr, multi-name short decl.
	f, lerrs, perrs := parseAll(`import "a/b/pkg"
private i32 helper() { return 0 }
struct Boxed {
	const require: 1 == 1
	i32 x
	T id[type T](T v) { return v }
}
void f() {
	_ = sizeof(secret i32)
	_ = sizeof(secret i32*)
	i32* p = nil
	_ = p
	a, b := pair()
	_ = a + b
	const c := 1
	_ = c
}
`)
	if len(lerrs) != 0 || len(perrs) != 0 {
		t.Fatalf("unexpected errors: lex=%v parse=%v", lerrs, perrs)
	}
	if len(f.Imports) != 1 || f.Imports[0].Path != "a/b/pkg" {
		t.Fatalf("unexpected imports: %+v", f.Imports)
	}
}
