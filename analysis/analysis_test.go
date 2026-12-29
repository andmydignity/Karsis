package analysis_test

import (
	"strings"
	"testing"

	"karsis/analysis"
	"karsis/diag"
	"karsis/syntax"
)

func TestNamingCheck(t *testing.T) {
	files := []*syntax.File{
		{
			Decls: []syntax.Decl{
				&syntax.StructDecl{Pos: diag.Pos{File: "a.krs", Line: 1, Column: 1}, Name: "lowercase"},
				&syntax.StructDecl{Pos: diag.Pos{File: "a.krs", Line: 2, Column: 1}, Name: "PascalCase"},
				&syntax.FuncDecl{Pos: diag.Pos{File: "a.krs", Line: 3, Column: 1}, Name: "UpperFunc"},
				&syntax.FuncDecl{Pos: diag.Pos{File: "a.krs", Line: 4, Column: 1}, Name: "camelFunc"},
				&syntax.FuncDecl{Pos: diag.Pos{File: "a.krs", Line: 5, Column: 1}, Name: "main"},
			},
		},
	}

	diags := analysis.RunAll(nil, files)
	if len(diags) != 2 {
		t.Fatalf("expected 2 diagnostics, got %d: %+v", len(diags), diags)
	}
	if diags[0].Code != "LINT-NAMING01" || diags[0].Severity != diag.Warning || !strings.Contains(diags[0].Message, "lowercase") {
		t.Fatalf("unexpected first diagnostic: %+v", diags[0])
	}
	if diags[1].Code != "LINT-NAMING01" || diags[1].Severity != diag.Warning || !strings.Contains(diags[1].Message, "UpperFunc") {
		t.Fatalf("unexpected second diagnostic: %+v", diags[1])
	}
}

func TestNamingCheckExtended(t *testing.T) {
	files := []*syntax.File{
		{
			Decls: []syntax.Decl{
				&syntax.StructDecl{
					Pos:  diag.Pos{File: "b.krs", Line: 1, Column: 1},
					Name: "",
					Methods: []syntax.MethodDecl{
						{Pos: diag.Pos{File: "b.krs", Line: 2, Column: 1}, Name: "BadMethod"},
						{Pos: diag.Pos{File: "b.krs", Line: 3, Column: 1}, Name: "goodMethod"},
						{Pos: diag.Pos{File: "b.krs", Line: 4, Column: 1}, Name: ""},
					},
				},
				&syntax.EnumDecl{Pos: diag.Pos{File: "b.krs", Line: 5, Column: 1}, Name: "badEnum"},
				&syntax.EnumDecl{Pos: diag.Pos{File: "b.krs", Line: 6, Column: 1}, Name: "GoodEnum"},
				&syntax.EnumDecl{Pos: diag.Pos{File: "b.krs", Line: 7, Column: 1}, Name: ""},
				&syntax.InterfaceDecl{Pos: diag.Pos{File: "b.krs", Line: 8, Column: 1}, Name: "badIface"},
				&syntax.InterfaceDecl{Pos: diag.Pos{File: "b.krs", Line: 9, Column: 1}, Name: "GoodIface"},
				&syntax.InterfaceDecl{Pos: diag.Pos{File: "b.krs", Line: 10, Column: 1}, Name: ""},
				&syntax.TypeAliasDecl{Pos: diag.Pos{File: "b.krs", Line: 11, Column: 1}, Name: "badAlias"},
				&syntax.TypeAliasDecl{Pos: diag.Pos{File: "b.krs", Line: 12, Column: 1}, Name: "GoodAlias"},
				&syntax.TypeAliasDecl{Pos: diag.Pos{File: "b.krs", Line: 13, Column: 1}, Name: ""},
				&syntax.StructDecl{Pos: diag.Pos{File: "b.krs", Line: 14, Column: 1}, Name: "ölçü"},
				&syntax.StructDecl{Pos: diag.Pos{File: "b.krs", Line: 15, Column: 1}, Name: "Ölçü"},
				&syntax.FuncDecl{Pos: diag.Pos{File: "b.krs", Line: 16, Column: 1}, Name: "Üst"},
				&syntax.FuncDecl{Pos: diag.Pos{File: "b.krs", Line: 17, Column: 1}, Name: "üst"},
				&syntax.FuncDecl{Pos: diag.Pos{File: "b.krs", Line: 18, Column: 1}, Name: ""},
			},
		},
	}

	diags := analysis.RunAll(nil, files)
	want := []string{"BadMethod", "badEnum", "badIface", "badAlias", "ölçü", "Üst"}
	if len(diags) != len(want) {
		t.Fatalf("expected %d diagnostics, got %d: %+v", len(want), len(diags), diags)
	}
	for i, w := range want {
		if diags[i].Code != "LINT-NAMING01" || diags[i].Severity != diag.Warning || !strings.Contains(diags[i].Message, w) {
			t.Fatalf("diag[%d]: expected message containing %q, got %+v", i, w, diags[i])
		}
	}
}

func TestRunAllEmpty(t *testing.T) {
	if diags := analysis.RunAll(nil, nil); len(diags) != 0 {
		t.Fatalf("expected no diagnostics for empty input, got %+v", diags)
	}
}
