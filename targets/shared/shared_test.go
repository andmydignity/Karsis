package shared

import (
	"math/big"
	"testing"

	"karsis/sema"
	"karsis/syntax"
)

func TestWriter(t *testing.T) {
	var w Writer
	w.Line("fn main() {")
	w.Indent++
	w.Line("x := %d;", 42)
	w.WriteString("        raw\n")
	w.Indent--
	w.Line("}")

	want := "fn main() {\n    x := 42;\n        raw\n}\n"
	if got := w.String(); got != want {
		t.Fatalf("Writer output mismatch:\ngot:\n%q\nwant:\n%q", got, want)
	}

	if a, b := w.NextTmp("T"), w.NextTmp("T"); a != "T_1" || b != "T_2" {
		t.Fatalf("NextTmp mismatch: got %q, %q", a, b)
	}

	var tw Writer
	tw.Unit = "  "
	tw.Indent = 2
	tw.Line("ok;")
	if got := tw.String(); got != "    ok;\n" {
		t.Fatalf("custom Unit mismatch: got %q", got)
	}
}

func TestIsBigEndianArg(t *testing.T) {
	cases := []struct {
		name string
		arg  sema.GenArg
		want bool
	}{
		{"enum BE", sema.GenArg{EnumM: "BE"}, true},
		{"enum LE", sema.GenArg{EnumM: "LE"}, false},
		{"int 1", sema.GenArg{HasInt: true, IntVal: big.NewInt(1)}, true},
		{"int 0", sema.GenArg{HasInt: true, IntVal: big.NewInt(0)}, false},
		{"empty", sema.GenArg{}, false},
	}
	for _, tc := range cases {
		if got := IsBigEndianArg(tc.arg); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestTimeUnitNanos(t *testing.T) {
	makeCall := func(name string) *syntax.CallExpr {
		return &syntax.CallExpr{
			TypeArgs: []syntax.TypeArg{
				{Type: &syntax.NamedType{Name: name}},
			},
		}
	}
	cases := []struct {
		name   string
		call   *syntax.CallExpr
		want   int64
		wantOK bool
	}{
		{"nil", nil, 1, false},
		{"empty", &syntax.CallExpr{}, 1, false},
		{"NS", makeCall("NS"), 1, true},
		{"US", makeCall("US"), 1000, true},
		{"MS", makeCall("MS"), 1000000, true},
		{"SEC", makeCall("SEC"), 1000000000, true},
		{"unknown", makeCall("DAYS"), 1, false},
		{"non-named type", &syntax.CallExpr{
			TypeArgs: []syntax.TypeArg{
				{Type: &syntax.ArrayType{Elem: &syntax.NamedType{Name: "u8"}}},
			},
		}, 1, false},
	}
	for _, tc := range cases {
		got, ok := TimeUnitNanos(tc.call)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("%s: got (%d, %v), want (%d, %v)", tc.name, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestEnumOkValue(t *testing.T) {
	if v, ok := EnumOkValue(nil); v != 0 || ok {
		t.Fatalf("nil enum: got (%d, %v), want (0, false)", v, ok)
	}
	typ := &sema.Type{
		Kind: sema.Enum,
		EnumInfo: &sema.EnumType{
			Members: []sema.EnumMemberInfo{
				{Name: "ERR", Value: 1},
				{Name: "OK", Value: 7},
			},
		},
	}
	if v, ok := EnumOkValue(typ); v != 7 || !ok {
		t.Fatalf("OK enum: got (%d, %v), want (7, true)", v, ok)
	}
	noOk := &sema.Type{
		Kind:     sema.Enum,
		EnumInfo: &sema.EnumType{Members: []sema.EnumMemberInfo{{Name: "ERR", Value: 1}}},
	}
	if v, ok := EnumOkValue(noOk); v != 0 || ok {
		t.Fatalf("missing OK: got (%d, %v), want (0, false)", v, ok)
	}
}

func TestDecodePkgRelPath(t *testing.T) {
	cases := []struct {
		enc, fb, want string
	}{
		{"", "fallback", "fallback"},
		{"bad", "fallback", "fallback"},
		{"2_1a_4util", "fallback", "a/util"},
		{"1_4main", "fallback", "main"},
		{"2_1a_9util", "fallback", "fallback"},
		{"1_4mainextra", "fallback", "fallback"},
		{"0_", "fallback", "fallback"},
		{"2_1a1b", "fallback", "fallback"},
		{"1_abc", "fallback", "fallback"},
	}
	for _, tc := range cases {
		if got := DecodePkgRelPath(tc.enc, tc.fb); got != tc.want {
			t.Errorf("DecodePkgRelPath(%q, %q) = %q, want %q", tc.enc, tc.fb, got, tc.want)
		}
	}
}
