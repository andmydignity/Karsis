package syntax_test

import (
	"testing"

	"karsis/syntax"
)

func TestLabeledLoopsAndTrySyntax(t *testing.T) {
	src := `package main

enum Err { OK, FAIL }

fn helper(i32 x) (i32, Err) {
    return {x, Err.OK}
}

fn run() Err {
    a := try helper(1)
    try helper(a)
outer:
    for i := 0; i < 3; i++ {
        for j := 0; j < 3; j++ {
            if j == 1 {
                continue outer
            }
            if i == 2 {
                break outer
            }
        }
    }
    return Err.OK
}
`
	f, lerrs, perrs := parseAll(src)
	if len(lerrs) != 0 || len(perrs) != 0 {
		t.Fatalf("unexpected parse errors: lex=%v parse=%v", lerrs, perrs)
	}
	var sawLabel, sawBreakLabel, sawContLabel, sawTry bool
	syntax.Walk(f, func(n any) bool {
		switch x := n.(type) {
		case *syntax.ForStmt:
			if x.Label == "outer" {
				sawLabel = true
			}
		case *syntax.BreakStmt:
			if x.Label == "outer" {
				sawBreakLabel = true
			}
		case *syntax.ContinueStmt:
			if x.Label == "outer" {
				sawContLabel = true
			}
		case *syntax.TryExpr:
			sawTry = true
		}
		return true
	})
	if !sawLabel || !sawBreakLabel || !sawContLabel || !sawTry {
		t.Fatalf("missing AST nodes: label=%v break=%v cont=%v try=%v", sawLabel, sawBreakLabel, sawContLabel, sawTry)
	}
}
