package ir

import (
	"math/big"
	"testing"

	"karsis/sema"
	"karsis/syntax"
)

func TestR4ConstIntUint64AboveMaxInt64(t *testing.T) {
	l := &lowerer{prog: &sema.CheckedProgram{}}

	cases := []struct {
		lexeme string
		want   string
	}{
		{"18446744073709551615", "18446744073709551615"},
		{"0xFFFFFFFFFFFFFFFF", "18446744073709551615"},
		{"9223372036854775808", "9223372036854775808"},
		{"0xFF_FF_FF_FF_FF_FF_FF_FF", "18446744073709551615"},
	}

	for _, tc := range cases {
		want, ok := new(big.Int).SetString(tc.want, 10)
		if !ok {
			t.Fatalf("bad want %q", tc.want)
		}
		got, ok := l.constInt(&syntax.IntLitExpr{Lexeme: tc.lexeme})
		if !ok {
			t.Fatalf("constInt(%q) returned ok=false, want %s", tc.lexeme, want)
		}
		if got.Cmp(want) != 0 {
			t.Fatalf("constInt(%q) = %s, want %s", tc.lexeme, got, want)
		}
	}
}
