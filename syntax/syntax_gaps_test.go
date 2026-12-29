package syntax

import (
	"slices"
	"strings"
	"testing"
)

func TestKeywordsAndFundamentalTypes(t *testing.T) {
	kws := Keywords()
	if len(kws) == 0 {
		t.Fatal("Keywords() returned empty slice")
	}
	if !slices.Contains(kws, "if") || !slices.Contains(kws, "struct") || !slices.Contains(kws, "i32") {
		t.Fatalf("Keywords() missing expected entries: %v", kws)
	}

	ft := FundamentalTypes()
	if len(ft) == 0 {
		t.Fatal("FundamentalTypes() returned empty slice")
	}
	if !slices.Contains(ft, "i32") || !slices.Contains(ft, "bool") || !slices.Contains(ft, "void") {
		t.Fatalf("FundamentalTypes() missing expected entries: %v", ft)
	}
	if slices.Contains(ft, "if") {
		t.Fatalf("FundamentalTypes() should not contain non-type keyword 'if': %v", ft)
	}
}

func TestWalkAndRewriteEdgeCases(t *testing.T) {
	id := func(name string) *IdentExpr { return &IdentExpr{Name: name} }
	makeWrappedType := func(leaf *IdentExpr) TypeExpr {
		arr := &ArrayType{Len: leaf, Elem: &FundamentalType{Kind: KW_I32}}
		return &PointerType{
			Elem: &NullableType{
				Elem: &SecretType{
					Elem: &ImmutType{
						Elem: &ViewType{
							Elem: &VecType{
								Elem: &SlotType{Elem: arr},
							},
						},
					},
				},
			},
		}
	}

	var walked []string
	walkTypeExpr(nil, func(e Expr) bool { return true })
	walkTypeExpr(makeWrappedType(id("wrapped")), func(e Expr) bool {
		if x, ok := e.(*IdentExpr); ok {
			walked = append(walked, x.Name)
		}
		return true
	})
	if !slices.Equal(walked, []string{"wrapped"}) {
		t.Fatalf("walkTypeExpr wrapped idents = %v, want [wrapped]", walked)
	}

	// WalkStmt(nil, fn) and early stop returning false.
	WalkStmt(nil, func(s Stmt) bool {
		t.Fatal("callback must not be called for nil Stmt")
		return true
	})
	visited := 0
	blk := &BlockStmt{Stmts: []Stmt{&ExprStmt{}, &ExprStmt{}}}
	WalkStmt(blk, func(s Stmt) bool {
		visited++
		return false
	})
	if visited != 1 {
		t.Fatalf("WalkStmt early stop visited %d nodes, want 1", visited)
	}

	// RewriteExpr edge cases: nil root and fn returning nil.
	if RewriteExpr(nil, func(e Expr) Expr { return e }) != nil {
		t.Fatal("RewriteExpr(nil) should return nil")
	}
	if RewriteExpr(id("drop"), func(e Expr) Expr { return nil }) != nil {
		t.Fatal("RewriteExpr with fn returning nil should return nil")
	}

	// RewriteExpr across remaining node kinds and wrapped type expressions.
	root := &CallExpr{
		Callee: id("callee"),
		TypeArgs: []TypeArg{
			{Type: makeWrappedType(id("wt"))},
			{Type: &BitsetType{Len: id("bs")}},
			{Type: &StreamType{Elem: &FundamentalType{Kind: KW_UI8}, Len: id("st")}},
			{Type: &NamedType{Name: "Box", TypeArgs: []TypeArg{{Expr: id("nta")}}}},
			{Type: &SlotHandleType{}},
			{Expr: id("cta")},
		},
		Args: []CallArg{
			{Expr: &SizeAlignExpr{Op: SIZEOF, Type: makeWrappedType(id("sa"))}},
			{Expr: &ConversionExpr{Type: &NamedType{Name: "T"}, Expr: id("cv")}},
			{Expr: &UnaryExpr{Op: MINUS, Operand: id("un")}},
			{Expr: &BinaryExpr{Op: PLUS, Left: id("bl"), Right: id("br")}},
			{Expr: &IndexExpr{Target: id("ixT"), Index: id("ixI")}},
			{Expr: &MemberExpr{Target: id("mem"), Name: "f"}},
			{Expr: &ThisExpr{}},
		},
	}

	rewriteTypeExpr(nil, func(e Expr) Expr { return e })
	rewritten := RewriteExpr(root, func(e Expr) Expr {
		if x, ok := e.(*IdentExpr); ok {
			return id(x.Name + "_r")
		}
		return e
	})

	var names []string
	WalkExpr(rewritten, func(e Expr) bool {
		if x, ok := e.(*IdentExpr); ok {
			names = append(names, x.Name)
		}
		return true
	})
	want := []string{
		"callee_r", "wt_r", "bs_r", "st_r", "nta_r", "cta_r",
		"sa_r", "cv_r", "un_r", "bl_r", "br_r", "ixT_r", "ixI_r", "mem_r",
	}
	if !slices.Equal(names, want) {
		t.Fatalf("RewriteExpr names = %v, want %v", names, want)
	}
}

func TestInspectorNamedTypeAndPointerType(t *testing.T) {
	id := &IdentExpr{Name: "N"}
	pt := &PointerType{
		Elem: &NamedType{
			Name:     "Arr",
			TypeArgs: []TypeArg{{Expr: id}},
		},
	}
	sa := &SizeAlignExpr{Op: SIZEOF, Type: pt}

	var found []string
	Walk(sa, func(n any) bool {
		if x, ok := n.(*IdentExpr); ok {
			found = append(found, x.Name)
		}
		return true
	})
	if !slices.Equal(found, []string{"N"}) {
		t.Fatalf("Walk(SizeAlignExpr(PointerType(NamedType))) idents = %v, want [N]", found)
	}
}

func TestLexerInvalidRadixIntNoDigits(t *testing.T) {
	for _, src := range []string{"0x", "0b", "0x ", "0b "} {
		_, errs := NewLexer("test.krs", src).Tokenize()
		if len(errs) == 0 {
			t.Fatalf("expected lex error for %q, got none", src)
		}
		if !strings.Contains(errs[0].Msg, "invalid") {
			t.Fatalf("unexpected error for %q: %s", src, errs[0].Msg)
		}
	}
}

func TestParseExprTiledAndPrimaryGaps(t *testing.T) {
	parseSrc := func(src string) (*File, []ParseError) {
		toks, lerrs := NewLexer("test.krs", src).Tokenize()
		if len(lerrs) > 0 {
			t.Fatalf("unexpected lex errors for %q: %v", src, lerrs)
		}
		return NewParser("test.krs", toks).ParseFile()
	}

	// Valid tiled vec[i32], tiled slot[i32], tiled [2]i32{1, 2}, and nil primary.
	f, errs := parseSrc(`
void f() {
	tiled vec[i32] v = tiled vec[i32]{}
	tiled slot[i32] s = tiled slot[i32]{}
	a := tiled [2]i32{1, 2}
	p := nil
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected parse errors: %v", errs)
	}
	if len(f.Decls) != 1 {
		t.Fatalf("expected 1 decl, got %d", len(f.Decls))
	}

	// Invalid tiled secret i32 and tiled i32.
	for _, src := range []string{
		"void f() { tiled secret i32 x = 0 }\n",
		"void f() { tiled i32 x = 0 }\n",
	} {
		_, perrs := parseSrc(src)
		if len(perrs) == 0 {
			t.Fatalf("expected parse error for %q, got none", src)
		}
		if !strings.Contains(perrs[0].Msg, "tiled") {
			t.Fatalf("expected tiled error for %q, got %s", src, perrs[0].Msg)
		}
	}

	// looksLikeTypeArg: vec[i32], known MyType, and T?
	for _, tc := range []struct {
		src   string
		extra []string
		want  bool
	}{
		{"vec[i32]", nil, true},
		{"MyType", []string{"MyType"}, true},
		{"T?", nil, true},
	} {
		toks, _ := NewLexer("t.krs", tc.src).Tokenize()
		p := NewParser("t.krs", toks, tc.extra...)
		if got := p.looksLikeTypeArg(); got != tc.want {
			t.Fatalf("looksLikeTypeArg(%q) = %v, want %v", tc.src, got, tc.want)
		}
	}

	// looksLikeCompositeLit edge cases: Pkg.{} and Type[T{}
	for _, tc := range []struct {
		src   string
		extra []string
		want  bool
	}{
		{"Pkg.{}", []string{"Pkg"}, false},
		{"Type[T{}", []string{"Type"}, false},
	} {
		toks, _ := NewLexer("t.krs", tc.src).Tokenize()
		p := NewParser("t.krs", toks, tc.extra...)
		if got := p.looksLikeCompositeLit(); got != tc.want {
			t.Fatalf("looksLikeCompositeLit(%q) = %v, want %v", tc.src, got, tc.want)
		}
	}
}

func TestParseStmtGaps(t *testing.T) {
	src := `
void f() {
	outer: for i := range 0..3 {
		continue outer
	}
	spin: loop {
		break spin
	}
	immut x := 1
}
`
	toks, lerrs := NewLexer("t.krs", src).Tokenize()
	if len(lerrs) > 0 {
		t.Fatalf("unexpected lex errors: %v", lerrs)
	}
	f, perrs := NewParser("t.krs", toks).ParseFile()
	if len(perrs) > 0 {
		t.Fatalf("unexpected parse errors: %v", perrs)
	}
	stmts := f.Decls[0].(*FuncDecl).Body.Stmts
	if fr, ok := stmts[0].(*ForRangeStmt); !ok || fr.Label != "outer" {
		t.Fatalf("expected labeled ForRangeStmt 'outer', got %#v", stmts[0])
	}
	if lp, ok := stmts[1].(*LoopStmt); !ok || lp.Label != "spin" {
		t.Fatalf("expected labeled LoopStmt 'spin', got %#v", stmts[1])
	}
	if sd, ok := stmts[2].(*ShortDeclStmt); !ok || !sd.IsImmut || len(sd.Names) != 1 || sd.Names[0] != "x" {
		t.Fatalf("expected immut ShortDeclStmt 'x', got %#v", stmts[2])
	}

	// `a, 1` is not a short decl.
	toks2, _ := NewLexer("t.krs", "a, 1").Tokenize()
	p2 := NewParser("t.krs", toks2)
	if p2.looksLikeShortDecl() {
		t.Fatal("expected looksLikeShortDecl('a, 1') to be false")
	}

	// hasCommaBeforeRParen: nested []/{} and EOF.
	for _, tc := range []struct {
		src  string
		want bool
	}{
		{"a[0, 1] {2, 3})", false},
		{"a[0], b)", true},
		{"a(b, c", false},
	} {
		toks, _ := NewLexer("t.krs", tc.src).Tokenize()
		p := NewParser("t.krs", toks)
		if got := p.hasCommaBeforeRParen(); got != tc.want {
			t.Fatalf("hasCommaBeforeRParen(%q) = %v, want %v", tc.src, got, tc.want)
		}
	}

	// looksLike3ClauseFor edge cases: ()/[] inside header, unclosed {, for cond {}, EOF.
	for _, tc := range []struct {
		src  string
		want bool
	}{
		{"f(a; b) {}", false},
		{"a[0] { x }", false},
		{"cond { x", false},
		{"cond {}", false},
		{"", false},
	} {
		toks, _ := NewLexer("t.krs", tc.src).Tokenize()
		p := NewParser("t.krs", toks)
		if got := p.looksLike3ClauseFor(); got != tc.want {
			t.Fatalf("looksLike3ClauseFor(%q) = %v, want %v", tc.src, got, tc.want)
		}
	}
}

func TestParserGaps(t *testing.T) {
	if got := lastPathSeg("plain"); got != "plain" {
		t.Fatalf("lastPathSeg('plain') = %q, want 'plain'", got)
	}
	if got := lastPathSeg("a/b/c"); got != "c" {
		t.Fatalf("lastPathSeg('a/b/c') = %q, want 'c'", got)
	}

	// NewParser with extraTypes + leading semicolon + generic parseFuncDecl.
	src := ";;\nT id[type T](T x) { return x }\n"
	toks, lerrs := NewLexer("t.krs", src).Tokenize()
	if len(lerrs) > 0 {
		t.Fatalf("unexpected lex errors: %v", lerrs)
	}
	p := NewParser("t.krs", toks, "ExtType")
	if !p.typeNames["ExtType"] {
		t.Fatal("expected ExtType in parser typeNames")
	}
	f, perrs := p.ParseFile()
	if len(perrs) > 0 {
		t.Fatalf("unexpected parse errors: %v", perrs)
	}
	fn, ok := f.Decls[0].(*FuncDecl)
	if !ok || fn.Name != "id" || len(fn.TypeParams) != 1 {
		t.Fatalf("expected generic FuncDecl 'id', got %#v", f.Decls[0])
	}

	// looksLikeFuncDecl with unclosed '(' and unclosed '['.
	for _, s := range []string{"(i32", "i32 f[type T"} {
		tk, _ := NewLexer("t.krs", s).Tokenize()
		pp := NewParser("t.krs", tk)
		if pp.looksLikeFuncDecl() {
			t.Fatalf("expected looksLikeFuncDecl(%q) to be false", s)
		}
	}
}
