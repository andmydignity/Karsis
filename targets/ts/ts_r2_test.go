package ts_test

import (
	"strings"
	"testing"

	"karsis/internal/testkit"
	"karsis/sema"
	"karsis/targets/ts"
)

func TestR2BytesConvSliceAndCT(t *testing.T) {
	src := `package main
import slice
import ct

secret ui64 useCTBytes(secret ui32 v32, secret ui64 v64, view[secret ui8] buf4, view[secret ui8] buf8, immut view[secret ui8] in4, immut view[secret ui8] in8) {
    require: buf4.len == 4 && buf8.len == 8 && in4.len == 4 && in8.len == 8
    ct.toBytes[slice.Endian.LE, ui32](buf4, v32)
    ct.toBytes[slice.Endian.BE, ui64](buf8, v64)
    secret ui32 r32 = ct.fromBytes[ui32, slice.Endian.LE](in4)
    secret ui64 r64 = ct.fromBytes[ui64, slice.Endian.BE](in8)
    _ = r32
    return r64
}

int main() {
    [4]ui8 b4 = [4]ui8{0, 0, 0, 0}
    [8]ui8 b8 = [8]ui8{0, 0, 0, 0, 0, 0, 0, 0}
    slice.toBytes[slice.Endian.LE, ui32](b4, ui32(0x12345678))
    slice.toBytes[slice.Endian.BE, ui32](b4, ui32(0x12345678))
    slice.toBytes[slice.Endian.LE, i64](b8, i64(42))
    slice.toBytes[slice.Endian.BE, ui64](b8, ui64(99))

    ui32 u32le = slice.fromBytes[ui32, slice.Endian.LE](b4)
    ui32 u32be = slice.fromBytes[ui32, slice.Endian.BE](b4)
    i32 s32le = slice.fromBytes[i32, slice.Endian.LE](b4)
    i64 s64le = slice.fromBytes[i64, slice.Endian.LE](b8)
    ui64 u64be = slice.fromBytes[ui64, slice.Endian.BE](b8)

    _ = u32le; _ = u32be; _ = s32le; _ = s64le; _ = u64be
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"rt.karsisToBytes(rt.karsisViewFromArray(b4), ((0x12345678) >>> 0), 4, false)",
		"rt.karsisToBytes(rt.karsisViewFromArray(b4), ((0x12345678) >>> 0), 4, true)",
		"rt.karsisToBytes(rt.karsisViewFromArray(b8), BigInt.asIntN(64, 42n), 8, false)",
		"rt.karsisToBytes(rt.karsisViewFromArray(b8), BigInt.asUintN(64, 99n), 8, true)",
		"rt.karsisFromBytes(rt.karsisViewFromArray(b4), 4, false, false)",
		"rt.karsisFromBytes(rt.karsisViewFromArray(b4), 4, true, false)",
		"rt.karsisFromBytes(rt.karsisViewFromArray(b4), 4, false, true)",
		"rt.karsisFromBytesBig(rt.karsisViewFromArray(b8), 8, false, true)",
		"rt.karsisFromBytesBig(rt.karsisViewFromArray(b8), 8, true, false)",
		"rt.karsisToBytes(buf4, v32, 4, false)",
		"rt.karsisToBytes(buf8, v64, 8, true)",
		"rt.karsisFromBytes(in4, 4, false, false)",
		"rt.karsisFromBytesBig(in8, 8, true, false)",
	)
}

func TestR2ExprsBoundsDeclassifyChainedAndSlices(t *testing.T) {
	src := `package main

secret ui32 hide(secret ui32 x) {
    return x
}

ui32 testDeclassify(secret ui32 s) {
    secret ui32 s2 = hide(s)
    return declassify(s2)
}

int main() {
    char ch = 'A'
    i8 lo8 = i8.min
    i8 hi8 = i8.max
    i32 hi32 = i32.max
    i64 lo64 = i64.min
    ui64 hi64 = ui64.max
    _ = ch; _ = lo8; _ = hi8; _ = hi32; _ = lo64; _ = hi64

    i32 x = 5
    bool mid = 0 < x < 10
    _ = mid

    i32 p = +x
    i64 b = 10
    i64 pb = +b
    i64 mb = -b
    i64 mix1 = b + x
    i64 mix2 = x + b
    i32 dv = x / 2
    i32 mul = x * 3
    _ = p; _ = pb; _ = mb; _ = mix1; _ = mix2; _ = dv; _ = mul

    [4]i32 arr = [4]i32{1, 2, 3, 4}
    size_t n = arr.len
    i32 e0 = arr[0]
    immut view[i32] v1 = arr[1:3]
    immut view[i32] v2 = v1[0:1]
    immut view[i32] v3 = v1[:]
    _ = n; _ = e0; _ = v2; _ = v3

    vc := vec[i32]{}
    _ = vc.push(1)
    _ = vc.push(2)
    immut view[i32] vv = vc[0:1]
    _ = vv

    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src, testkit.Karex())
	assertContainsAll(t, mainTS,
		"('A').charCodeAt(0)",
		"-128",
		"127",
		"2147483647",
		"-9223372036854775808n",
		"18446744073709551615n",
		"const _cmp_2 = x; return (0 < _cmp_2) && (_cmp_2 < 10);",
		"(+ (x))",
		"(b)",
		"BigInt.asIntN(64,",
		"Math.trunc((x) / (2))",
		"Math.imul(x, 3)",
		"arr.length",
		"arr[0]",
		"rt.karsisSubView(",
		"vc.slice(0, 1)",
	)
}

func TestR2ConversionsAndMasks(t *testing.T) {
	src := `package main

int main() {
    bool fl = true
    i32 i = 5
    i64 s64 = 10
    ui64 u64 = 20

    i64 b2s = i64(fl)
    ui64 i2u = ui64(i)
    i64 i2s = i64(i)
    ui64 s2u = ui64(s64)
    i64 u2s = i64(u64)

    bool s2b = bool(s64)
    bool i2b = bool(i)
    double s2f = double(s64)
    double b2f = double(fl)
    double i2f = double(i)

    i8 s2i8 = i8(s64)
    ui8 s2u8 = ui8(s64)
    i16 s2i16 = i16(s64)
    ui16 s2u16 = ui16(s64)
    i32 s2i32 = i32(s64)
    ui32 s2u32 = ui32(s64)

    i32 b2i = i32(fl)
    i16 i2i16 = i16(i)
    ui16 i2u16 = ui16(i)

    i32? opt = i
    [3]i32 arr = [3]i32{1, 2, 3}
    immut view[i32] vw = view[i32](arr)

    _ = b2s; _ = i2u; _ = i2s; _ = s2u; _ = u2s
    _ = s2b; _ = i2b; _ = s2f; _ = b2f; _ = i2f
    _ = s2i8; _ = s2u8; _ = s2i16; _ = s2u16; _ = s2i32; _ = s2u32
    _ = b2i; _ = i2i16; _ = i2u16; _ = opt; _ = vw
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"(fl ? 1n : 0n)",
		"BigInt.asUintN(64, BigInt(i))",
		"BigInt.asIntN(64, BigInt(i))",
		"BigInt.asUintN(64, s64)",
		"BigInt.asIntN(64, u64)",
		"((s64) !== 0n)",
		"Boolean(i)",
		"Number(s64)",
		"(fl ? 1 : 0)",
		"Number(BigInt.asIntN(8, s64))",
		"Number(BigInt.asUintN(8, s64))",
		"Number(BigInt.asIntN(16, s64))",
		"Number(BigInt.asUintN(16, s64))",
		"Number(BigInt.asIntN(32, s64))",
		"Number(BigInt.asUintN(32, s64))",
		"<< 16) >> 16)",
		"& 0xffff)",
		"rt.karsisSome(i)",
		"rt.karsisViewFromArray(arr)",
	)
}

func TestR2StmtsAssignmentsTryWithAndControl(t *testing.T) {
	src := `package main

struct Box {
    double val
}

(i32, i32) pair() {
    return {1, 2}
}

void bumpBox(Box* pb) {
    pb.val += 1.0
    pb.val++
}

void bareVoid(i32 x) {
    if x == 0 {
        return
    }
}

(i32 res) bareNamed(i32 x) {
    res = x
    if x == 0 {
        return
    }
}

(i32 a, i32 b) bareMulti(i32 x) {
    a = x
    b = x
    if x == 0 {
        return
    }
}

int main() {
    const i32 c = 42
    _ = c
    c2 := 10
    _ = c2

    p1, _ := pair()
    _ = p1

    i32 a = 1
    i32 b = 2
    a, b = pair()
    _ = a; _ = b

    i32 x = 10

    [3]double arr = [3]double{1.0, 2.0, 3.0}
    arr[0] += 1.0
    Box bx = Box{1.0}
    Box* pbx = &bx
    pbx.val += 2.0
    bumpBox(pbx)

    double f = 1.0
    f += 2.0
    f++
    f--

    bitset[32] bs32 = bitset[32](0)
    bool flag = true
    bs32[1] = flag
    bitset[64] bs64 = bitset[64](0)
    bs64[1] = flag

    v := vec[double]{}
    _ = v.push(1.0)
    v[0] += 2.0
    v[0]++
    v[0]--

    if x == 1 {
        x = 2
    } else if x == 2 {
        x = 3
    } else {
        x = 4
    }

    bareVoid(0)
    _ = bareNamed(1)
    ma, mb := bareMulti(1)
    _ = ma; _ = mb; _ = f
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src, testkit.Karex())
	assertContainsAll(t, mainTS,
		"const c: number = 42;",
		"const _mv_",
		"let p1 = _mv_",
		"pb.value.val",
		"f += 2.0;",
		"f++;",
		"f--;",
		"const _bmask_",
		"if ((x == 2)) {",
		"} else {",
		"return [a, b];",
	)
}

func TestR2TypesZeroExprConstValAndIO(t *testing.T) {
	src := `package main
import io
import time

enum Color {
    Red = 0
}

struct Sub {
    i32 n
}

struct AllFields {
    bool b
    i64 i
    bitset[64] bs
    Color c
    [2]i32 arr
    i32? opt
    Sub sub
    time.Instant inst
    time.Duration dur
    time.SystemTime sys
}

const bool CT = true
const bool CF = false
const double CPI = 3.14

(stream[ui8, 4] out) bytesGen() {
    out <- [4]ui8{1, 2, 3, 4}
    out.close()
}

int main() {
    AllFields af = AllFields{}
    _ = af.b; _ = af.i; _ = af.bs; _ = af.c; _ = af.arr
    _ = af.opt; _ = af.sub; _ = af.inst; _ = af.dur; _ = af.sys
    _ = CT; _ = CF; _ = CPI

    [4]ui8 buf = [4]ui8{1, 2, 3, 4}
    _ = io.write(buf)
    _ = io.ewrite(buf)
    _ = io.readStream[4]()
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"export class AllFields {",
		"b: boolean = false;",
		"i: bigint = 0n;",
		"bs: bigint = 0n;",
		"c: Color = 0;",
		"arr: number[] = Array.from({ length: 2 }, () => 0);",
		"opt: rt.KarsisOpt<number> = rt.karsisNone(0);",
		"sub: Sub = new Sub();",
		"inst: rt.KarsisTimeInstant = { monoNs: 0n };",
		"dur: rt.KarsisTimeDuration = { nanos: 0n };",
		"sys: rt.KarsisTimeSystemTime = { secs: 0n, nanos: 0 };",
		"export const CT: boolean = true;",
		"export const CF: boolean = false;",
		"export const CPI: number = 3.14;",
		"rt.karsisIOWrite(rt.karsisViewFromArray(buf), false)",
		"rt.karsisIOWrite(rt.karsisViewFromArray(buf), true)",
		"rt.karsisIOReadStream()",
	)
}

func TestR2ServiceAndAsyncPropagation(t *testing.T) {
	src := `package main

(stream[i32, 4] out) gen() {
    out <- [4]i32{1, 0, 0, 0}
    out.close()
}

service void worker() {
    for ch := range gen() {
        _ = ch[0]
    }
}

int main() {
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"export async function worker(",
		"for await (const ch of ",
	)
	if strings.Contains(mainTS, "let _faults = 0;") || strings.Contains(mainTS, "catch (_err)") {
		t.Fatalf("expected service function without fault-recovery loop in emitted TS:\n%s", mainTS)
	}
}

func TestR2CoreDefsTypeName(t *testing.T) {
	b := &ts.Backend{}
	cd := b.CoreDefs()
	cases := []struct {
		t    *sema.Type
		want string
	}{
		{nil, "void"},
		{sema.TVoid, "void"},
		{&sema.Type{Kind: sema.UntypedInt}, "number"},
		{&sema.Type{Kind: sema.UntypedFloat}, "number"},
		{&sema.Type{Kind: sema.UntypedNil}, "null"},
		{&sema.Type{Kind: sema.UntypedString}, "rt.KarsisView<number>"},
		{&sema.Type{Kind: sema.Struct, PkgName: "other", Name: "Foo"}, "other.Foo"},
		{&sema.Type{Kind: sema.Struct, PkgName: "io", Name: "Chunk", Len: 8}, "{ data: number[]; count: number; code: number }"},
		{sema.TInvalid, "any"},
	}
	for _, tc := range cases {
		if got := cd.TypeName(tc.t); got != tc.want {
			t.Errorf("TypeName(%v) = %q, want %q", tc.t, got, tc.want)
		}
	}
}
