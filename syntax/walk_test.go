package syntax_test

import (
	"fmt"
	"slices"
	"testing"

	"karsis/syntax"
)

func TestWalkExprAllNodes(t *testing.T) {
	id := func(name string) *syntax.IdentExpr { return &syntax.IdentExpr{Name: name} }
	root := &syntax.CallExpr{
		Callee: id("callee"),
		TypeArgs: []syntax.TypeArg{
			{Type: &syntax.ArrayType{Len: id("arrLen"), Elem: &syntax.FundamentalType{Kind: syntax.KW_I32}}},
			{Expr: id("typeArgExpr")},
		},
		Args: []syntax.CallArg{
			{Expr: &syntax.TryExpr{Expr: id("tryInner")}},
			{Expr: &syntax.DeclassifyExpr{Expr: id("declInner")}},
			{Expr: &syntax.SliceExpr{Target: id("sliceT"), Low: id("sliceLo"), High: id("sliceHi")}},
			{Expr: &syntax.CompositeLitExpr{
				Type:  &syntax.BitsetType{Len: id("bsLen")},
				Elems: []syntax.Expr{&syntax.RangeExpr{Low: id("rLo"), High: id("rHi")}},
			}},
			{Expr: &syntax.ChainedCmpExpr{
				Operands: []syntax.Expr{id("c1"), id("c2"), id("c3")},
				Ops:      []syntax.Kind{syntax.LT, syntax.LE},
			}},
			{Expr: &syntax.SizeAlignExpr{
				Op:   syntax.SIZEOF,
				Type: &syntax.StreamType{Elem: &syntax.FundamentalType{Kind: syntax.KW_UI8}, Len: id("stLen")},
			}},
			{Expr: &syntax.ConversionExpr{
				Type: &syntax.NamedType{Name: "Box", TypeArgs: []syntax.TypeArg{{Expr: id("convArg")}}},
				Expr: &syntax.UnaryExpr{Op: syntax.MINUS, Operand: &syntax.BinaryExpr{Op: syntax.PLUS, Left: id("bL"), Right: id("bR")}},
			}},
			{Expr: &syntax.IndexExpr{Target: &syntax.MemberExpr{Target: id("memT"), Name: "f"}, Index: id("idx")}},
			{Expr: &syntax.ThisExpr{}},
			{Expr: &syntax.NilExpr{}},
			{Expr: &syntax.BoolLitExpr{Value: true}},
			{Expr: &syntax.IntLitExpr{Lexeme: "42"}},
			{Expr: &syntax.FloatLitExpr{Lexeme: "3.14"}},
			{Expr: &syntax.CharLitExpr{Lexeme: "'a'"}},
			{Expr: &syntax.StringLitExpr{Lexeme: `"hi"`}},
			{Expr: &syntax.TypeBoundExpr{Kind: syntax.KW_I32, Bound: "max"}},
		},
	}

	var idents []string
	syntax.WalkExpr(root, func(e syntax.Expr) bool {
		if id, ok := e.(*syntax.IdentExpr); ok {
			idents = append(idents, id.Name)
		}
		return true
	})

	want := []string{
		"callee", "arrLen", "typeArgExpr", "tryInner", "declInner",
		"sliceT", "sliceLo", "sliceHi", "bsLen", "rLo", "rHi",
		"c1", "c2", "c3", "stLen", "convArg", "bL", "bR", "memT", "idx",
	}
	if !slices.Equal(idents, want) {
		t.Fatalf("WalkExpr idents = %v, want %v", idents, want)
	}

	// Verify early prune when callback returns false.
	visited := 0
	syntax.WalkExpr(root, func(e syntax.Expr) bool {
		visited++
		return false
	})
	if visited != 1 {
		t.Fatalf("WalkExpr prune visited %d nodes, want 1", visited)
	}
}

func TestRewriteExprAllNodes(t *testing.T) {
	expr := &syntax.CompositeLitExpr{
		Type: &syntax.ArrayType{Len: &syntax.IdentExpr{Name: "N"}, Elem: &syntax.FundamentalType{Kind: syntax.KW_I32}},
		Elems: []syntax.Expr{
			&syntax.TryExpr{Expr: &syntax.IdentExpr{Name: "x"}},
			&syntax.DeclassifyExpr{Expr: &syntax.IdentExpr{Name: "y"}},
			&syntax.SliceExpr{Target: &syntax.IdentExpr{Name: "s"}, Low: &syntax.IdentExpr{Name: "a"}, High: &syntax.IdentExpr{Name: "b"}},
			&syntax.RangeExpr{Low: &syntax.IdentExpr{Name: "lo"}, High: &syntax.IdentExpr{Name: "hi"}},
			&syntax.ChainedCmpExpr{Operands: []syntax.Expr{&syntax.IdentExpr{Name: "p"}, &syntax.IdentExpr{Name: "q"}}},
		},
	}

	rewritten := syntax.RewriteExpr(expr, func(e syntax.Expr) syntax.Expr {
		if id, ok := e.(*syntax.IdentExpr); ok {
			return &syntax.IdentExpr{Name: id.Name + "_rw"}
		}
		return e
	})

	var names []string
	syntax.WalkExpr(rewritten, func(e syntax.Expr) bool {
		if id, ok := e.(*syntax.IdentExpr); ok {
			names = append(names, id.Name)
		}
		return true
	})
	want := []string{"N_rw", "x_rw", "y_rw", "s_rw", "a_rw", "b_rw", "lo_rw", "hi_rw", "p_rw", "q_rw"}
	if !slices.Equal(names, want) {
		t.Fatalf("RewriteExpr names = %v, want %v", names, want)
	}
}

func TestWalkStmtAllNodes(t *testing.T) {
	root := &syntax.BlockStmt{
		Stmts: []syntax.Stmt{
			&syntax.LocalTypeAliasStmt{Name: "A"},
			&syntax.ConstRequireStmt{},
			&syntax.VarDeclStmt{Name: "v"},
			&syntax.ShortDeclStmt{Names: []string{"s"}},
			&syntax.AssignStmt{},
			&syntax.IncDecStmt{},
			&syntax.StreamSendStmt{},
			&syntax.IfStmt{
				Then: &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.BreakStmt{}}},
				Else: &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.ContinueStmt{}}},
			},
			&syntax.SwitchStmt{
				Cases:   []syntax.CaseClause{{Stmts: []syntax.Stmt{&syntax.ExprStmt{}}}},
				Default: &syntax.CaseClause{Stmts: []syntax.Stmt{&syntax.ReturnStmt{}}},
			},
			&syntax.ForStmt{
				Init: &syntax.ShortDeclStmt{Names: []string{"i"}},
				Post: &syntax.IncDecStmt{},
				Body: &syntax.BlockStmt{Stmts: []syntax.Stmt{&syntax.LoopStmt{Body: &syntax.BlockStmt{}}}},
			},
			&syntax.ForRangeStmt{Body: &syntax.BlockStmt{}},
			&syntax.WithStmt{Body: &syntax.BlockStmt{}},
			&syntax.TryWithStmt{Body: &syntax.BlockStmt{}, Else: &syntax.BlockStmt{}},
			&syntax.DeferStmt{Body: &syntax.ExprStmt{}},
		},
	}

	var kinds []string
	syntax.WalkStmt(root, func(s syntax.Stmt) bool {
		kinds = append(kinds, fmt.Sprintf("%T", s))
		return true
	})

	if len(kinds) != 31 {
		t.Fatalf("WalkStmt visited %d statements (want 31): %v", len(kinds), kinds)
	}
}

func TestWalkInspectorCompleteness(t *testing.T) {
	file := &syntax.File{
		Decls: []syntax.Decl{
			&syntax.TypeAliasDecl{Type: &syntax.ArrayType{Len: &syntax.IdentExpr{Name: "taLen"}, Elem: &syntax.FundamentalType{Kind: syntax.KW_I32}}, Name: "Alias"},
			&syntax.GlobalDecl{Name: "g", Init: &syntax.IdentExpr{Name: "gInit"}},
			&syntax.EnumDecl{Name: "E", Members: []syntax.EnumMember{{Name: "A", Value: &syntax.IdentExpr{Name: "eVal"}}}},
			&syntax.InterfaceDecl{
				Name: "I",
				Methods: []syntax.IfaceMethod{{
					Name:      "m",
					Contracts: []syntax.ContractClause{{Kind: syntax.REQUIRE, Clauses: []syntax.Expr{&syntax.IdentExpr{Name: "ifReq"}}}},
				}},
			},
			&syntax.ConstRequireDecl{Clauses: []syntax.Expr{&syntax.IdentExpr{Name: "crTop"}}},
			&syntax.StructDecl{
				Name:          "S",
				ConstRequires: []syntax.ConstRequireDecl{{Clauses: []syntax.Expr{&syntax.IdentExpr{Name: "crStruct"}}}},
				Fields:        []syntax.FieldDecl{{Name: "f", Invariants: []syntax.Expr{&syntax.IdentExpr{Name: "fInv"}}}},
			},
			&syntax.FuncDecl{
				Name: "fn",
				Body: syntax.FnBlock{
					ConstRequires: []syntax.ConstRequireDecl{{Clauses: []syntax.Expr{&syntax.IdentExpr{Name: "crFn"}}}},
					Contracts:     []syntax.ContractClause{{Kind: syntax.ENSURE, Clauses: []syntax.Expr{&syntax.IdentExpr{Name: "cFn"}}}},
					Stmts: []syntax.Stmt{
						&syntax.ConstRequireStmt{Clauses: []syntax.Expr{&syntax.IdentExpr{Name: "crStmt"}}},
						&syntax.LocalTypeAliasStmt{Type: &syntax.BitsetType{Len: &syntax.IdentExpr{Name: "ltaLen"}}, Name: "LA"},
						&syntax.WithStmt{Receiver: &syntax.IdentExpr{Name: "wRecv"}, Handle: &syntax.IdentExpr{Name: "wHandle"}},
						&syntax.SwitchStmt{
							Tag:   &syntax.IdentExpr{Name: "swTag"},
							Cases: []syntax.CaseClause{{Exprs: []syntax.Expr{&syntax.IdentExpr{Name: "swCase"}}}},
						},
						&syntax.ExprStmt{Expr: &syntax.CallExpr{
							Callee:   &syntax.IdentExpr{Name: "callFn"},
							TypeArgs: []syntax.TypeArg{{Expr: &syntax.IdentExpr{Name: "callTA"}}},
						}},
						&syntax.ExprStmt{Expr: &syntax.CompositeLitExpr{
							Type: &syntax.ArrayType{Len: &syntax.IdentExpr{Name: "clLen"}, Elem: &syntax.FundamentalType{Kind: syntax.KW_I32}},
						}},
						&syntax.ExprStmt{Expr: &syntax.SizeAlignExpr{
							Op:   syntax.SIZEOF,
							Type: &syntax.ArrayType{Len: &syntax.IdentExpr{Name: "saLen"}, Elem: &syntax.FundamentalType{Kind: syntax.KW_I32}},
						}},
					},
				},
			},
		},
	}

	var idents []string
	syntax.Walk(file, func(n any) bool {
		if id, ok := n.(*syntax.IdentExpr); ok {
			idents = append(idents, id.Name)
		}
		return true
	})

	want := []string{
		"taLen", "gInit", "eVal", "ifReq", "crTop", "crStruct", "fInv",
		"crFn", "cFn", "crStmt", "ltaLen", "wRecv", "wHandle", "swTag",
		"swCase", "callFn", "callTA", "clLen", "saLen",
	}
	if !slices.Equal(idents, want) {
		t.Fatalf("Walk(file) idents = %v, want %v", idents, want)
	}
}
