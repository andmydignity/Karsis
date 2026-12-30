package c17_test

import (
	"testing"

	"karsis/internal/testkit"
)

func TestMathClampToI32Runtime(t *testing.T) {
	src := `package main
import std/math
import std/os

fn main() {
    f32 nan = 0.0f / 0.0f
    f32 pInf = 1.0f / 0.0f
    f32 nInf = -1.0f / 0.0f
    if math.clampToI32(nan, 5, 255) != 5 { os.exit(1) }
    if math.clampToI32(nInf, 5, 255) != 5 { os.exit(2) }
    if math.clampToI32(pInf, 5, 255) != 255 { os.exit(3) }
    if math.clampToI32(-10.5f, 0, 255) != 0 { os.exit(4) }
    if math.clampToI32(300.9f, 0, 255) != 255 { os.exit(5) }
    if math.clampToI32(12.9f, 0, 255) != 12 { os.exit(6) }
    if math.clampToI32(-3.9, -10, 10) != -3 { os.exit(7) }
    u8 b = u8(math.clampToI32(42.7, 0, 255))
    if b != 42 { os.exit(8) }
}
`
	_, stderr, code, sig := testkit.CompileAndRunC(t, src)
	if sig || code != 0 {
		t.Fatalf("expected exit 0, got code=%d sig=%v stderr=%q", code, sig, stderr)
	}
}
