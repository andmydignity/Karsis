package ts_test

import (
	"strings"
	"testing"

	"karsis/internal/testkit"
)

func TestR2BitsetWideIndexAssign(t *testing.T) {
	src := `package main

int main() {
    bitset[128] bs = bitset[128](0)
    bs[70] = true
    bs[100] = true
    bs[70] = false
    if bs[70] {
        return 1
    }
    if !bs[100] {
        return 2
    }
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	if !strings.Contains(mainTS, "BigInt.asUintN(128,") {
		t.Fatalf("expected BigInt.asUintN(128, ...) for bitset[128] index assign, got:\n%s", mainTS)
	}
	if strings.Contains(mainTS, "BigInt.asUintN(64,") {
		t.Fatalf("bitset[128] index assign must not truncate to 64 bits:\n%s", mainTS)
	}
}

func TestR2CompoundAssignFloatAndBitset(t *testing.T) {
	src := `package main

int main() {
    float f = 1.5
    f += 2.25
    bitset[8] b = bitset[8](0xF0)
    b >>= 4
    b |= bitset[8](0x01)
    _ = f
    _ = b
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"Math.fround(",
		">>>",
		"& 0xff",
	)
}

func TestR2ModuloDivByZeroChecks(t *testing.T) {
	src := `package main

int main() {
    i32 a = 17
    i32 b = 5
    i32 r = a % b
    r %= 3
    i64 c = i64(17)
    i64 d = i64(5)
    i64 r2 = c % d
    r2 %= i64(3)
    _ = r
    _ = r2
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"rt.karsisModInt(",
		"rt.karsisModBig(",
	)
}

func TestR2FloatMathAndConstFround(t *testing.T) {
	src := `package main
import math

const float PI_F = 3.14159265f

int main() {
    float x = PI_F
    float s = math.sqrt[float](x)
    float c = math.fclamp[float](s, 0.0f, 2.0f)
    _ = c
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"Math.fround(3.14159265)",
		"Math.fround(Math.sqrt(",
		"Math.fround(Math.min(Math.max(",
	)
}

func TestR2RuntimeCloneSlotAndModHelpers(t *testing.T) {
	src := `package main

int main() {
    return 0
}
`
	_, rtTS, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, rtTS,
		"if (v instanceof KarsisSlot)",
		"new KarsisSlot<unknown>()",
		"export function karsisModInt(",
		"export function karsisModBig(",
		`karsisFault("division by zero")`,
		"ArrayBuffer.isView(v)",
	)
}
