package analysis

import (
	"fmt"
	"unicode"
	"unicode/utf8"

	"karsis/diag"
	"karsis/sema"
	"karsis/syntax"
)

// Check is a single lint or static-analysis pass over a checked program and its parsed files.
type Check func(prog *sema.CheckedProgram, files []*syntax.File) []diag.Diagnostic

// Checks lists the built-in analysis checks executed by RunAll.
var Checks = []Check{
	NamingCheck,
}

func checkPascalCase(name string, pos syntax.Pos, kind string) (diag.Diagnostic, bool) {
	if name == "" {
		return diag.Diagnostic{}, false
	}
	r, _ := utf8.DecodeRuneInString(name)
	if !unicode.IsUpper(r) {
		return diag.Diagnostic{
			Code:     "LINT-NAMING01",
			Category: "style",
			Severity: diag.Warning,
			Pos:      diag.Pos{File: pos.File, Line: pos.Line, Column: pos.Column, Offset: pos.Offset},
			Message:  fmt.Sprintf("%s %q should use PascalCase", kind, name),
		}, true
	}
	return diag.Diagnostic{}, false
}

func checkCamelCase(name string, pos syntax.Pos, kind string) (diag.Diagnostic, bool) {
	if name == "" {
		return diag.Diagnostic{}, false
	}
	r, _ := utf8.DecodeRuneInString(name)
	if !unicode.IsLower(r) {
		return diag.Diagnostic{
			Code:     "LINT-NAMING01",
			Category: "style",
			Severity: diag.Warning,
			Pos:      diag.Pos{File: pos.File, Line: pos.Line, Column: pos.Column, Offset: pos.Offset},
			Message:  fmt.Sprintf("%s %q should use camelCase", kind, name),
		}, true
	}
	return diag.Diagnostic{}, false
}

// NamingCheck enforces PascalCase type and camelCase function/method naming conventions.
func NamingCheck(_ *sema.CheckedProgram, files []*syntax.File) []diag.Diagnostic {
	var out []diag.Diagnostic
	for _, f := range files {
		for _, d := range f.Decls {
			switch decl := d.(type) {
			case *syntax.StructDecl:
				if dg, ok := checkPascalCase(decl.Name, decl.Pos, "type"); ok {
					out = append(out, dg)
				}
				for _, m := range decl.Methods {
					if dg, ok := checkCamelCase(m.Name, m.Pos, "method"); ok {
						out = append(out, dg)
					}
				}
			case *syntax.EnumDecl:
				if dg, ok := checkPascalCase(decl.Name, decl.Pos, "enum"); ok {
					out = append(out, dg)
				}
			case *syntax.InterfaceDecl:
				if dg, ok := checkPascalCase(decl.Name, decl.Pos, "interface"); ok {
					out = append(out, dg)
				}
			case *syntax.TypeAliasDecl:
				if dg, ok := checkPascalCase(decl.Name, decl.Pos, "type alias"); ok {
					out = append(out, dg)
				}
			case *syntax.FuncDecl:
				if decl.Name != "main" {
					if dg, ok := checkCamelCase(decl.Name, decl.Pos, "function"); ok {
						out = append(out, dg)
					}
				}
			}
		}
	}
	return out
}

// RunAll executes all built-in analysis checks and returns their combined diagnostics.
func RunAll(prog *sema.CheckedProgram, files []*syntax.File) []diag.Diagnostic {
	var out []diag.Diagnostic
	for _, check := range Checks {
		out = append(out, check(prog, files)...)
	}
	return out
}
