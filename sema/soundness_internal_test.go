package sema

import (
	"testing"

	"karsis/syntax"
)

func TestExtractBorrowRefPtrDeref(t *testing.T) {
	c := &Checker{prog: &CheckedProgram{ExprTypes: map[syntax.Expr]*Type{}}}
	sc := &scope{vars: map[string]*varBinding{}}

	// *p -> root="p", path=""
	derefP := &syntax.UnaryExpr{Op: syntax.STAR, Operand: &syntax.IdentExpr{Name: "p"}}
	ref, ok := c.extractBorrowRef(derefP, sc)
	if !ok || ref.root != "p" || ref.path != "" {
		t.Fatalf("extractBorrowRef(*p) = (%+v, %v), want (root=p, path=\"\", ok=true)", ref, ok)
	}

	// &(*p).f -> root="p", path=".f", isMut=true
	addrDerefField := &syntax.UnaryExpr{
		Op: syntax.AMP,
		Operand: &syntax.MemberExpr{
			Target: &syntax.UnaryExpr{Op: syntax.STAR, Operand: &syntax.IdentExpr{Name: "p"}},
			Name:   "f",
		},
	}
	ref, ok = c.extractBorrowRef(addrDerefField, sc)
	if !ok || ref.root != "p" || ref.path != ".f" || !ref.isMut {
		t.Fatalf("extractBorrowRef(&(*p).f) = (%+v, %v), want (root=p, path=.f, isMut=true, ok=true)", ref, ok)
	}
}

func TestBodyHasValidProgressMultiAssign(t *testing.T) {
	body := &syntax.BlockStmt{
		Stmts: []syntax.Stmt{
			&syntax.AssignStmt{
				Op: syntax.ASSIGN,
				LHS: []syntax.Expr{
					&syntax.IdentExpr{Name: "i"},
					&syntax.IdentExpr{Name: "j"},
				},
				RHS: &syntax.CallExpr{Callee: &syntax.IdentExpr{Name: "pair"}},
			},
		},
	}
	if bodyHasValidProgress(body, "i", "n", syntax.LT) {
		t.Fatalf("bodyHasValidProgress should reject multi-assignment containing loopVar")
	}
}

func TestCollectStmtModifiedVarsAddrTakenAndThis(t *testing.T) {
	body := &syntax.BlockStmt{
		Stmts: []syntax.Stmt{
			&syntax.ShortDeclStmt{
				Names: []string{"p"},
				Init:  &syntax.UnaryExpr{Op: syntax.AMP, Operand: &syntax.IdentExpr{Name: "x"}},
			},
			&syntax.VarDeclStmt{
				Name: "q",
				Init: &syntax.UnaryExpr{Op: syntax.AMP, Operand: &syntax.IdentExpr{Name: "y"}},
			},
			&syntax.ReturnStmt{
				Values: []syntax.Expr{
					&syntax.UnaryExpr{Op: syntax.AMP, Operand: &syntax.IdentExpr{Name: "z"}},
				},
			},
			&syntax.AssignStmt{
				Op:  syntax.ASSIGN,
				LHS: []syntax.Expr{&syntax.MemberExpr{Target: &syntax.ThisExpr{}, Name: "count"}},
				RHS: &syntax.IntLitExpr{Lexeme: "1"},
			},
			&syntax.AssignStmt{
				Op:  syntax.ASSIGN,
				LHS: []syntax.Expr{&syntax.UnaryExpr{Op: syntax.STAR, Operand: &syntax.IdentExpr{Name: "ptr"}}},
				RHS: &syntax.IntLitExpr{Lexeme: "2"},
			},
		},
	}
	mod := collectStmtModifiedVars(body)
	for _, want := range []string{"x", "y", "z", "this", "this.count", "ptr"} {
		if !mod[want] {
			t.Fatalf("collectStmtModifiedVars missing %q; got %v", want, mod)
		}
	}
}
