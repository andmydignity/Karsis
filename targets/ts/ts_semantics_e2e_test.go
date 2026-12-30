package ts_test

import (
	"strings"
	"testing"

	"karsis/internal/testkit"
	"karsis/targets/ts"
)

func TestFloat32PrecisionAndConvParse(t *testing.T) {
	src := `package main
import std/conv

fn main() i32 {
    f32 a = f32(1.1)
    f32 b = f32(2.2)
    f32 c = a + b
    f32 d = a - b
    f32 e = a * b
    f32 f = a / b
    f64 g = 1.1
    f64 h = g + 2.2
    f32 fromD = f32(h)
    p1, err1 := conv.parse[f32]("1e39")
    p2, err2 := conv.parse[f64]("1e39")
    _ = c; _ = d; _ = e; _ = f; _ = fromD; _ = p1; _ = err1; _ = p2; _ = err2
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src, testkit.Karex())
	assertContainsAll(t, mainTS,
		"Math.fround((a + b))",
		"Math.fround((a - b))",
		"Math.fround((a * b))",
		"Math.fround((a / b))",
		"Math.fround(h)",
		"rt.karsisConvParse(rt.karsisViewFromString(\"1e39\"), false, true, false, -3.4028234663852886e+38, 3.4028234663852886e+38)",
		"rt.karsisConvParse(rt.karsisViewFromString(\"1e39\"), false, true, false)",
	)
	if strings.Contains(mainTS, "Math.fround((g + 2.2))") {
		t.Fatalf("double arithmetic should not be wrapped in Math.fround:\n%s", mainTS)
	}
	if !strings.Contains(ts.RuntimeTS, "Math.abs(v) > Number(hi)") {
		t.Fatalf("expected FLT_MAX overflow check in karsisConvParse")
	}
	if !strings.Contains(ts.RuntimeTS, "return [Math.fround(v), 0];") {
		t.Fatalf("expected Math.fround return for float parse in karsisConvParse")
	}
}

func TestIntegerDivisionMaskingAndDivByZero(t *testing.T) {
	src := `package main

fn main() i32 {
    i32 a = 10
    i32 b = 2
    i32 c = a / b
    a /= b
    i64 x = 10
    i64 y = 2
    i64 z = x / y
    x /= y
    _ = c; _ = z
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src, testkit.Karex())
	assertContainsAll(t, mainTS,
		"((rt.karsisDivInt(a, b)) | 0)",
		"BigInt.asIntN(64, rt.karsisDivBig(x, y))",
	)
	if !strings.Contains(ts.RuntimeTS, "karsisFault(\"division by zero\")") {
		t.Fatalf("missing division by zero fault in RuntimeTS")
	}
}
