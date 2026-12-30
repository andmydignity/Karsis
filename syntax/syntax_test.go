package syntax_test

import (
	"slices"
	"strings"
	"testing"

	"karsis/syntax"
)

func lexAll(src string) ([]syntax.Token, []syntax.LexError) {
	return syntax.NewLexer("test.krs", src).Tokenize()
}

func parseAll(src string) (*syntax.File, []syntax.LexError, []syntax.ParseError) {
	toks, lerrs := lexAll(src)
	f, perrs := syntax.NewParser("test.krs", toks).ParseFile()
	return f, lerrs, perrs
}

func kinds(toks []syntax.Token) []syntax.Kind {
	out := make([]syntax.Kind, len(toks))
	for i, t := range toks {
		out[i] = t.Kind
	}
	return out
}

func TestLexerPositive(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []syntax.Kind
		lex  []string
	}{
		{"hex_int", "0xdead", []syntax.Kind{syntax.INT, syntax.SEMI, syntax.EOF}, []string{"0xdead"}},
		{"hex_float", "0x1.8p+2", []syntax.Kind{syntax.FLOAT, syntax.SEMI, syntax.EOF}, []string{"0x1.8p+2"}},
		{"hex_float_f", "0x1.0p-1f", []syntax.Kind{syntax.FLOAT, syntax.SEMI, syntax.EOF}, []string{"0x1.0p-1f"}},
		{"oct_int", "0o755", []syntax.Kind{syntax.INT, syntax.SEMI, syntax.EOF}, []string{"0o755"}},
		{"bin_int", "0b1010", []syntax.Kind{syntax.INT, syntax.SEMI, syntax.EOF}, []string{"0b1010"}},
		{"range_no_float", "1..10", []syntax.Kind{syntax.INT, syntax.DOTDOT, syntax.INT, syntax.SEMI, syntax.EOF}, []string{"1", "..", "10"}},
		{"escapes_str", `"\n\x41\0"`, []syntax.Kind{syntax.STRING, syntax.SEMI, syntax.EOF}, []string{`"\n\x41\0"`}},
		{"escapes_char", `'\n' '\x41' '\0'`, []syntax.Kind{syntax.CHAR, syntax.CHAR, syntax.CHAR, syntax.SEMI, syntax.EOF}, []string{`'\n'`, `'\x41'`, `'\0'`}},
		{"asi_newline", "x\ny", []syntax.Kind{syntax.IDENT, syntax.SEMI, syntax.IDENT, syntax.SEMI, syntax.EOF}, nil},
		{"asi_suppressed_parens", "f(\na,\nb\n)", []syntax.Kind{syntax.IDENT, syntax.LPAREN, syntax.IDENT, syntax.COMMA, syntax.IDENT, syntax.RPAREN, syntax.SEMI, syntax.EOF}, nil},
		{"ccpp_kw_after_dot", "x.class", []syntax.Kind{syntax.IDENT, syntax.DOT, syntax.IDENT, syntax.SEMI, syntax.EOF}, []string{"x", ".", "class"}},
		{"ccpp_while_after_dot", "obj.while", []syntax.Kind{syntax.IDENT, syntax.DOT, syntax.IDENT, syntax.SEMI, syntax.EOF}, []string{"obj", ".", "while"}},
		{"ccpp_kw_standalone_allowed", "class while nullptr", []syntax.Kind{syntax.IDENT, syntax.IDENT, syntax.IDENT, syntax.SEMI, syntax.EOF}, []string{"class", "while", "nullptr"}},
		{"blank_ident", "_", []syntax.Kind{syntax.IDENT, syntax.SEMI, syntax.EOF}, []string{"_"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			toks, errs := lexAll(tc.src)
			if len(errs) > 0 {
				t.Fatalf("unexpected lex errors: %v", errs)
			}
			got := kinds(toks)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("kinds mismatch\ngot:  %v\nwant: %v", got, tc.want)
			}
			for i, w := range tc.lex {
				if toks[i].Lexeme != w {
					t.Fatalf("tok[%d].Lexeme = %q, want %q", i, toks[i].Lexeme, w)
				}
			}
		})
	}
	t.Run("asi_inserted_flag", func(t *testing.T) {
		toks, errs := lexAll("x\n")
		if len(errs) > 0 {
			t.Fatalf("unexpected lex errors: %v", errs)
		}
		if len(toks) < 2 || toks[1].Kind != syntax.SEMI || !toks[1].Inserted {
			t.Fatalf("expected inserted SEMI, got %+v", toks)
		}
	})
}

func TestLexerNegative(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"invalid_bin", "0b2", "binary"},
		{"invalid_oct", "0o8", "octal"},
		{"hex_float_no_p", "0x1.8", "exponent"},
		{"c_suffix_u", "1u", "suffix"},
		{"c_suffix_LL", "2LL", "suffix"},
		{"leading_zero_dec", "0755", "leading zero"},
		{"ident_leading_underscore", "_foo", "begin with '_'"},
		{"ident_trailing_underscore", "foo_", "end with '_'"},
		{"ident_double_underscore", "foo__bar", "'__'"},
		{"ident_karsis", "myKARSISid", "KARSIS"},
		{"unterminated_block_comment", "/* open", "unterminated block comment"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, errs := lexAll(tc.src)
			if len(errs) == 0 {
				t.Fatalf("expected lex error containing %q for %q, got none", tc.want, tc.src)
			}
			var msg strings.Builder
			for _, e := range errs {
				msg.WriteString(e.Msg)
				msg.WriteByte('\n')
			}
			if !strings.Contains(strings.ToLower(msg.String()), strings.ToLower(tc.want)) {
				t.Fatalf("lex errors %q do not contain %q", msg.String(), tc.want)
			}
		})
	}
}

func TestParserPositive(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"bare_for_range", "fn f() {\n\tfor range 0..5 {\n\t}\n}\n"},
		{"typed_for_range", "fn f() {\n\tfor usize i := range 0..5 {\n\t\t_ = i\n\t}\n}\n"},
		{"three_clause_for", "fn f() {\n\tfor i := 0; i < 5; i++ {\n\t\t_ = i\n\t}\n}\n"},
		{"try_with", "fn f(i32 x) {\n\tx.try with(h) {\n\t\t_ = h\n\t} else {\n\t}\n}\n"},
		{"try_with_typed", "fn f(i32 x) {\n\tx.try with(i32 h) {\n\t\t_ = h\n\t}\n}\n"},
		{"type_alias", "type Str = immut view[char]\ntype MyInt = i32\n"},
		{"contracts_all", `const require 1 == 1
fn f(i32 x) i32 {
	const require sizeof(i32) >= 4
	require x > 0
	ensure x > 0
	return x
}
`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, lerrs, perrs := parseAll(tc.src)
			if len(lerrs) > 0 {
				t.Fatalf("unexpected lex errors: %v", lerrs)
			}
			if len(perrs) > 0 {
				t.Fatalf("unexpected parse errors: %v", perrs)
			}
			if f == nil || len(f.Decls) == 0 {
				t.Fatalf("expected non-empty parsed file")
			}
		})
	}

	t.Run("ast_shapes", func(t *testing.T) {
		f, lerrs, perrs := parseAll(`
type Str = immut view[char]
fn f(i32 x) {
	for range 0..5 {}
	for usize i := range 0..5 { _ = i }
	for j := 0; j < 5; j++ { _ = j }
	x.try with(h) { _ = h } else {}
}
`)
		if len(lerrs) > 0 || len(perrs) > 0 {
			t.Fatalf("lex=%v parse=%v", lerrs, perrs)
		}
		if _, ok := f.Decls[0].(*syntax.TypeAliasDecl); !ok {
			t.Fatalf("expected TypeAliasDecl, got %T", f.Decls[0])
		}
		fn := f.Decls[1].(*syntax.FuncDecl)
		if fr, ok := fn.Body.Stmts[0].(*syntax.ForRangeStmt); !ok || fr.Key != "_" {
			t.Fatalf("expected bare ForRangeStmt with Key='_', got %#v", fn.Body.Stmts[0])
		}
		if fr, ok := fn.Body.Stmts[1].(*syntax.ForRangeStmt); !ok || fr.Key != "i" || fr.KeyType == nil {
			t.Fatalf("expected typed ForRangeStmt, got %#v", fn.Body.Stmts[1])
		}
		if fs, ok := fn.Body.Stmts[2].(*syntax.ForStmt); !ok || fs.Init == nil || fs.Cond == nil || fs.Post == nil {
			t.Fatalf("expected 3-clause ForStmt, got %#v", fn.Body.Stmts[2])
		}
		if tw, ok := fn.Body.Stmts[3].(*syntax.TryWithStmt); !ok || tw.VarName != "h" || tw.Else == nil {
			t.Fatalf("expected TryWithStmt with Else, got %#v", fn.Body.Stmts[3])
		}
	})

	t.Run("prescan_file", func(t *testing.T) {
		src := `
import "a/b/foo"
import bar as baz
struct Alpha { i32 x }
box Beta { i32* p }
enum Color { Red, Blue }
interface Reader { fn read() i32 immut }
type Num = i32
fn ignore() { struct Inside { i32 z } }
`
		toks, lerrs := lexAll(src)
		if len(lerrs) > 0 {
			t.Fatalf("unexpected lex errors: %v", lerrs)
		}
		types, pkgs := syntax.PrescanFile(toks)
		wantTypes := []string{"Alpha", "Beta", "Color", "Reader", "Num"}
		wantPkgs := []string{"foo", "baz"}
		if !slices.Equal(types, wantTypes) {
			t.Fatalf("types = %v, want %v", types, wantTypes)
		}
		if !slices.Equal(pkgs, wantPkgs) {
			t.Fatalf("pkgs = %v, want %v", pkgs, wantPkgs)
		}
	})
}

func TestParserNegative(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"for_post_decl", "fn f() {\n\tfor i := 0; i < 5; j := 1 {\n\t}\n}\n", "post clause cannot be a declaration"},
		{"for_post_typed_decl", "fn f() {\n\tfor i := 0; i < 5; i32 j = 1 {\n\t}\n}\n", "post clause cannot be a declaration"},
		{"bare_for_range_non_range", "fn f(i32[4] a) {\n\tfor range a {\n\t}\n}\n", "range expression"},
		{"try_with_missing_var", "fn f(i32 x) {\n\tx.try with() {\n\t}\n}\n", "expected IDENT"},
		{"try_with_missing_paren", "fn f(i32 x) {\n\tx.try with h {\n\t}\n}\n", "expected ident"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, lerrs, perrs := parseAll(tc.src)
			if len(lerrs) > 0 {
				t.Fatalf("unexpected lex errors: %v", lerrs)
			}
			if len(perrs) == 0 {
				t.Fatalf("expected parse error containing %q, got none", tc.want)
			}
			var msg strings.Builder
			for _, e := range perrs {
				msg.WriteString(e.Msg)
				msg.WriteByte('\n')
			}
			if !strings.Contains(strings.ToLower(msg.String()), strings.ToLower(tc.want)) {
				t.Fatalf("parse errors %q do not contain %q", msg.String(), tc.want)
			}
		})
	}
}
