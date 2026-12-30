package ts_test

import (
	"strings"
	"testing"

	"karsis/internal/testkit"
)

func TestR2BitsetWideIndexAssign(t *testing.T) {
	src := `package main
import std/os

fn main() {
    bitset[128] bs = bitset[128](0)
    bs[70] = true
    bs[100] = true
    bs[70] = false
    if bs[70] {
        os.exit(1)
    }
    if !bs[100] {
        os.exit(2)
    }
    return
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

fn main() {
    f32 f = 1.5
    f += 2.25
    bitset[8] b = bitset[8](0xF0)
    b >>= 4
    b |= bitset[8](0x01)
    _ = f
    _ = b
    return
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

fn main() {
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
    return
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
import std/math

const f32 PI_F = 3.14159265f

fn main() {
    f32 x = PI_F
    f32 s = math.sqrt[f32](x)
    f32 c = math.clamp[f32](s, 0.0f, 2.0f)
    _ = c
    return
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"Math.fround(3.14159265)",
		"Math.fround(Math.sqrt(",
		"Math.fround(rt.karsisFClamp(",
	)
}

func TestR2RuntimeCloneSlotAndModHelpers(t *testing.T) {
	src := `package main

fn main() {
    return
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

func TestTSPointerConversionUnwrapsValue(t *testing.T) {
	src := `package main

fn toU64(immut u32* ptr) u64 {
    return u64(ptr)
}

fn toU64Mut(u32* ptr) u64 {
    return u64(ptr)
}

fn main() {
    u32 x = 42
    u64 a = toU64(&x)
    u64 b = toU64Mut(&x)
    _ = a
    _ = b
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	if strings.Contains(mainTS, "BigInt(ptr)") {
		t.Fatalf("expected pointer unwrap before BigInt, got:\n%s", mainTS)
	}
	assertContainsAll(t, mainTS, "BigInt(((ptr).value))")
}

func TestTSMathClampToI32NoBigInt(t *testing.T) {
	src := `package main
import std/math

fn toByte(f32 x) u8 {
    return u8(math.clampToI32(x, 0, 255))
}

fn main() {
    _ = toByte(42.9f)
}
`
	mainTS, rtTS, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS, "rt.karsisMathClampToI32(")
	assertContainsAll(t, rtTS, "export function karsisMathClampToI32(")
}

func TestTSTypedCloneForValueStructs(t *testing.T) {
	src := `package main

struct Vec3 {
    pub f32 x
    pub f32 y
    pub f32 z
}

struct Vertex {
    pub Vec3 pos
    pub f32 u
}

fn copyVert(immut Vertex* v) Vertex {
    Vertex tmp = v
    return tmp
}

fn main() {
    Vec3 p = Vec3{1.0f, 2.0f, 3.0f}
    Vertex a = Vertex{p, 0.5f}
    Vertex b = copyVert(&a)
    _ = b
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	if strings.Contains(mainTS, "rt.karsisCloneValue(") {
		t.Fatalf("expected typed karsisClone() instead of generic karsisCloneValue, got:\n%s", mainTS)
	}
	assertContainsAll(t, mainTS,
		"karsisClone(): Vec3 {",
		"return new Vec3(this.x, this.y, this.z);",
		"karsisClone(): Vertex {",
		"return new Vertex(this.pos.karsisClone(), this.u);",
		"(p).karsisClone()",
	)
}
