package syntax

import "testing"

func TestR8IsValidIdentRejectsNonASCII(t *testing.T) {
	for _, s := range []string{"foo", "Bar1", "a_b_c", "x9"} {
		if !IsValidIdent(s) {
			t.Errorf("expected IsValidIdent(%q) == true", s)
		}
	}
	for _, s := range []string{"café", "αβγ", "foo٢", "aü", "Über"} {
		if IsValidIdent(s) {
			t.Errorf("expected IsValidIdent(%q) == false (non-ASCII)", s)
		}
	}
}

func TestR8TiledCompositeLitInHeaderReportsError(t *testing.T) {
	src := `package main
fn main() i32 {
    if tiled[4] i32{1, 2, 3, 4}[0] == 1 {
        return 1
    }
    return 0
}
`
	lx := NewLexer("test.krs", src)
	toks, lerrs := lx.Tokenize()
	if len(lerrs) != 0 {
		t.Fatalf("unexpected lex errors: %v", lerrs)
	}
	p := NewParser("test.krs", toks)
	_, perrs := p.ParseFile()
	if len(perrs) == 0 {
		t.Fatalf("expected parse error for unparenthesized tiled composite literal in if header")
	}
	found := false
	for _, pe := range perrs {
		if pe.Msg == "unparenthesized composite literal in control-flow header" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected unparenthesized composite literal diagnostic, got %v", perrs)
	}
}
