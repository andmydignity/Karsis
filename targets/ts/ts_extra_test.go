package ts_test

import (
	"path/filepath"
	"strings"
	"testing"

	"karsis/internal/testkit"
	"karsis/ir"
	"karsis/target"
	"karsis/targets/ts"
)

func assertContainsAll(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in emitted TS:\n%s", w, got)
		}
	}
}

func TestStdCallMath(t *testing.T) {
	src := `package main
import math

int main() {
    i32 a = 3
    i32 b = 7
    i32 mn = math.min[i32](a, b)
    i32 mx = math.max[i32](a, b)
    i32 ab = math.absInt[i32](-5)
    i32 cl = math.clamp[i32](5, 0, 10)

    i64 x = 10
    i64 y = 20
    i64 mn64 = math.min[i64](x, y)
    i64 mx64 = math.max[i64](x, y)
    i64 ab64 = math.absInt[i64](-5)
    i64 cl64 = math.clamp[i64](x, 0, y)

    ui64 ux = 1
    ui64 uy = 2
    ui64 umn = math.min[ui64](ux, uy)
    ui64 umx = math.max[ui64](ux, uy)
    ui64 ucl = math.clamp[ui64](ux, 0, uy)

    ca, ok1 := math.checkedAdd[i32](a, b)
    cs, ok2 := math.checkedSub[i32](a, b)
    cm, ok3 := math.checkedMul[i32](a, b)
    ca64, ok4 := math.checkedAdd[i64](x, y)

    double f = 1.5
    double sq = math.sqrt[double](f)
    double fa = math.abs[double](f)
    double fmn = math.fmin[double](f, 2.0)
    double fmx = math.fmax[double](f, 2.0)
    double fcl = math.fclamp[double](f, 0.0, 2.0)
    bool inf = math.isInf[double](f)
    bool nan = math.isNan[double](f)
    bool fin = math.isFinite[double](f)
    ti, ok5 := math.tryToI64[double](f)

    _ = mn; _ = mx; _ = ab; _ = cl
    _ = mn64; _ = mx64; _ = ab64; _ = cl64
    _ = umn; _ = umx; _ = ucl
    _ = ca; _ = ok1; _ = cs; _ = ok2; _ = cm; _ = ok3; _ = ca64; _ = ok4
    _ = sq; _ = fa; _ = fmn; _ = fmx; _ = fcl
    _ = inf; _ = nan; _ = fin; _ = ti; _ = ok5
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"Math.min(a, b)",
		"Math.max(a, b)",
		"Math.abs(",
		"Math.min(Math.max(",
		"rt.karsisMinBig(",
		"rt.karsisMaxBig(",
		"rt.karsisAbsBig(",
		"rt.karsisClampBig(",
		"rt.karsisMathCheckedAdd(a, b, -2147483648, 2147483647)",
		"rt.karsisMathCheckedSub(a, b, -2147483648, 2147483647)",
		"rt.karsisMathCheckedMul(a, b, -2147483648, 2147483647)",
		"rt.karsisMathCheckedAdd(x, y, -9223372036854775808n, 9223372036854775807n)",
		"Math.sqrt(f)",
		"Math.abs(f)",
		"Number.isNaN(f)",
		"Number.isFinite(f)",
		"(!Number.isFinite(f) && !Number.isNaN(f))",
		"rt.karsisMathTryToI64(f)",
	)
}

func TestStdCallSlice(t *testing.T) {
	src := `package main
import slice

int main() {
    i32 a = 1
    i32 b = 2
    slice.swap[i32](&a, &b)

    [4]ui8 dst = [4]ui8{0, 0, 0, 0}
    [4]ui8 src = [4]ui8{1, 2, 3, 4}
    slice.fill[ui8](dst, 7)
    slice.copy[ui8](dst, src)
    slice.shiftLeft[ui8](dst, 1)
    bool same = slice.eq[ui8](dst, src)
    bool sw = slice.startsWith[ui8](dst, src)
    bool ew = slice.endsWith[ui8](dst, src)
    f1 := slice.find[ui8](dst, 2)
    f2 := slice.findSub[ui8](dst, src)
    size_t cl = slice.cstrLen("hello")

    _ = same; _ = sw; _ = ew; _ = f1; _ = f2; _ = cl
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"([a, b] = [b, a])",
		"rt.karsisSliceFill(",
		"rt.karsisSliceCopy(",
		"rt.karsisSliceShiftLeft(",
		"rt.karsisSliceEq(",
		"rt.karsisSliceStartsWith(",
		"rt.karsisSliceEndsWith(",
		"rt.karsisSliceFind(",
		"rt.karsisSliceFindSub(",
		"rt.karsisSliceCStrLen(",
	)
}

func TestStdCallCT(t *testing.T) {
	src := `package main
import ct

secret ui64 useCT(secret bool cond, secret ui32 a, secret ui32 b, secret ui64 x, secret ui64 y, immut view[secret ui8] b1, immut view[secret ui8] b2, view[secret ui8] out, view[ui8] plain) {
    require: b1.len == 8 && b2.len == 8 && out.len == 8 && plain.len == 8
    secret ui32 sel = ct.select[ui32](cond, a, b)
    secret ui32 rl = ct.rotl[ui32](sel, 3)
    secret ui32 rr = ct.rotr[ui32](rl, 5)
    secret ui32 ao = ct.and[ui32](rr, b)
    secret ui32 oo = ct.or[ui32](ao, a)
    secret ui32 xo = ct.xor[ui32](oo, b)
    secret ui32 no = ct.not[ui32](xo)
    secret ui32 wa = ct.wrapAdd[ui32](no, a)
    secret ui32 ws = ct.wrapSub[ui32](wa, b)
    secret ui32 wm = ct.wrapMul[ui32](ws, a)

    secret ui64 wm64 = ct.wrapMul[ui64](x, y)
    sum, carry := ct.addCarry[ui64](x, y, cond)
    diff, borrow := ct.subBorrow[ui64](x, y, carry)
    lo, hi := ct.wideningMul[ui64](sum, diff)
    secret ui16 tr = ct.trunc[ui16, ui64](lo)

    secret bitset[16] m16 = ct.maskToBitset[16, ui32](wm)
    secret bitset[32] m32 = ct.maskToBitset[32, ui32](wm)
    secret bitset[64] m64 = ct.maskToBitset[64, ui64](hi)
    _ = borrow; _ = tr; _ = m16; _ = m32; _ = m64

    secret bool eq = ct.eq[ui8](b1, b2)
    secret bool iz = ct.isZero[ui8](b1)
    ct.selectSlice[ui8](eq, out, b1, b2)
    ct.xorSlice[ui8](out, b1, b2)
    ct.wipe[ui8](out)
    ct.cswap[ui64](iz, &x, &y)
    ct.declassifySlice[ui8](plain, out)
    return wm64
}

int main() {
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"(cond ? a : b)",
		"rt.karsisCTRotl(",
		"rt.karsisCTRotr(",
		"Math.imul(",
		"BigInt.asUintN(64, (x) * (y))",
		"rt.karsisCTAddCarry(",
		"rt.karsisCTSubBorrow(",
		"rt.karsisCTWideningMul(",
		"Number(BigInt.asUintN(16, lo))",
		"((Number(wm) & ((1 << 16) - 1)) >>> 0)",
		"(Number(wm) >>> 0)",
		"(BigInt(hi) & ((1n << 64n) - 1n))",
		"rt.karsisCTEq(",
		"rt.karsisCTIsZero(",
		"rt.karsisCTSelectSlice(",
		"rt.karsisCTXorSlice(",
		"rt.karsisCTWipe(",
		"((iz) ? ([x, y] = [y, x]) : undefined)",
		"rt.karsisCTDeclassifySlice(",
	)
}

func TestStdCallConvIOAndTime(t *testing.T) {
	src := `package main
import conv
import io
import time

int main() {
    v, e1 := conv.parse[i32]("42")
    v64, e2 := conv.parse[i64]("42")
    vb, e3 := conv.parse[bool]("true")
    vf, e4 := conv.parse[double]("3.14")
    vr, e5 := conv.parseRadix("ff", 16)

    [32]char buf = [32]char{}
    n1, e6 := conv.fmt[i32](v, buf)
    n2, e7 := conv.fmtRadix(vr, 16, buf)
    n3, e8 := conv.fmtFloat[double](vf, 2, buf)

    conv.StrBuf[32] sb = conv.StrBuf[32]()
    _ = sb.len()

    _ = io.print("a")
    _ = io.println("b")
    _ = io.eprint("c")
    _ = io.eprintln("d")
    _ = io.flush()

    time.Duration d = time.from[time.MS](10)
    time.sleep(d)
    ui64 dns = d.to[time.NS]()
    ui64 dus = d.to[time.US]()
    ui64 dms = d.to[time.MS]()
    ui64 dsec = d.to[time.SEC]()
    bool dz = d.isZero()
    time.SystemTime st = time.unixNow()
    i64 secs = st.asSecs()
    ui32 sn = st.subsecNanos()
    time.DateTime dt = st.toUTC()
    time.SystemTime rtSt = dt.toSystemTime()
    i32 yr = dt.year
    _ = rtSt; _ = yr

    _ = v64; _ = vb; _ = e1; _ = e2; _ = e3; _ = e4; _ = e5
    _ = n1; _ = e6; _ = n2; _ = e7; _ = n3; _ = e8
    _ = dns; _ = dus; _ = dms; _ = dsec; _ = dz; _ = secs; _ = sn
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"rt.karsisConvParse(",
		"rt.karsisConvParseRadix(",
		"rt.karsisConvFmt(",
		"rt.karsisConvFmtRadix(",
		"rt.karsisConvFmtFloat(",
		"new rt.KarsisStrBuf(32)",
		"rt.karsisPrint(",
		", false, false)",
		", true, false)",
		", false, true)",
		", true, true)",
		"rt.karsisTimeFrom(10n, 1000000n)",
		"rt.karsisTimeSleep(d)",
		"rt.karsisDurationTo(d, 1n)",
		"rt.karsisDurationTo(d, 1000n)",
		"rt.karsisDurationTo(d, 1000000n)",
		"rt.karsisDurationTo(d, 1000000000n)",
		"rt.karsisDurationIsZero(d)",
		"rt.karsisTimeUnixNow()",
		"rt.karsisSystemTimeAsSecs(st)",
		"rt.karsisSystemTimeSubsecNanos(st)",
		"rt.karsisSystemTimeToUTC(st)",
		"rt.karsisDateTimeToSystemTime(dt)",
	)
}

func TestControlFlowResourcesAndDefer(t *testing.T) {
	src := `package main

struct Item {
    int val
}

(stream[int, 4] out) gen(int n) {
    require: n >= 0 && n <= 10
    defer {
        int done = 1
        _ = done
    }
    for int i = 0; i < n; i += 1 {
        out <- [4]int{i, 0, 0, 0}
        if i == 2 {
            return
        }
    }
    out.close()
}

(int res) checked(int x) {
    require: x >= 0 && x < 100
    ensure: res >= 0
    res = x + 1
}

int main() {
    int acc = 0
    for int i = 0; i < 5; i++ {
        if acc < 1000 {
            acc += i
        }
    }
    for int i = 0; i < 3; i += 1 {
        if acc < 1000 {
            acc += i
        }
    }

    for k := range 0..3 {
        if acc < 1000 && k < 100 {
            acc += k
        }
    }
    for k := range 3..0 {
        if acc < 1000 && k < 100 {
            acc += k
        }
    }
    i64 lo = 0
    i64 hi = 2
    for k := range lo..hi {
        _ = k
    }

    [3]int arr = [3]int{1, 2, 3}
    for i, val := range arr {
        _ = i
        _ = val
    }
    for i := range arr {
        _ = i
    }

    v := vec[int]{}
    _ = v.push(10)
    for i, val := range v {
        _ = i
        _ = val
    }
    for i := range v {
        _ = i
    }

    immut view[int] vw = arr
    for i, val := range vw {
        _ = i
        _ = val
    }

    sl := slot[Item]{}
    h := sl.insert(Item{5})
    sl.with(h, p) {
        defer {
            p.val = 10
        }
        p.val = 9
    }
    for k, it := range sl {
        _ = k
        _ = it.val
    }
    for k := range sl {
        _ = k
    }

    loop {
        defer {
            acc = 1
        }
        if acc >= 0 {
            break
        }
        continue
    }

    switch acc {
        case 0:
            acc = 1
        case 1, 2:
            acc = 2
        default:
            acc = 3
    }

    for chunk := range gen(3) {
        _ = chunk
    }

    _ = checked(1)
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src, testkit.Karex())
	assertContainsAll(t, mainTS,
		"export async function* gen(",
		"export async function main()",
		"for await (const chunk of ",
		"rt.karsisFault(",
		"} finally {",
		"while (true) {",
		"switch (acc) {",
		"default: {",
		"rt.karsisRef(",
		".set(",
		".entries()",
		".items",
		"1n",
		"-1n",
		"break;",
		"continue;",
	)
}

func TestStructsPointersCompoundOpsAndContainers(t *testing.T) {
	src := `package main

struct Point {
    int x
    int y
}

struct Counter {
    int n

    Counter(int init) {
        this.n = init
    }

    int bump(int d) {
        require: d >= 0 && d < 10
        if this.n >= 0 && this.n < 100 {
            this.n += d
        }
        return this.n
    }
}

int main() {
    Point pt = Point{1, 2}
    Point* pp = &pt
    pp.x = 10
    pp.y = 5

    Counter c = Counter(3)
    int cn = c.bump(4)
    _ = cn

    i32 x = 5
    i32* px = &x
    _ = px

    i8 a8 = 1
    a8 += 1; a8 -= 1; a8 *= 2; a8 /= 2; a8 %= 2

    ui8 u8 = 1
    u8 += 1; u8 -= 1; u8 *= 2; u8 /= 2; u8 %= 2

    i32 a32 = 1
    a32 += 1; a32 -= 1; a32 *= 2; a32 /= 2; a32 %= 2

    ui32 u32 = 1
    u32 += 1; u32 -= 1; u32 *= 2; u32 /= 2; u32 %= 2

    i64 a64 = 1
    a64 += 1; a64 -= 1; a64 *= 2; a64 /= 2; a64 %= 2

    ui64 u64 = 1
    u64 += 1; u64 -= 1; u64 *= 2; u64 /= 2; u64 %= 2

    bitset[32] bs32 = bitset[32](0)
    bs32[1] = true
    bs32[1] = false
    bool b32 = bs32[1]
    _ = b32

    bitset[64] bs64 = bitset[64](0)
    bs64[2] = true
    bs64[2] = false
    bool b64 = bs64[2]
    _ = b64

    v := vec[i32]{}
    _ = v.push(10)
    i32 ve = v[0]
    if ve >= 0 && ve < 100 {
        ve++
        ve--
        v[0] = ve
    }

    _ = a8; _ = u8; _ = a32; _ = u32; _ = a64; _ = u64
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src, testkit.Karex())
	assertContainsAll(t, mainTS,
		"export class Point {",
		"export class Counter {",
		"constructor(init: number) {",
		"bump(d: number): number {",
		"rt.karsisRef(pt)",
		".value.x = 10;",
		".value.y = 5;",
		"rt.karsisRef(x)",
		"Math.imul(",
		"rt.karsisDivInt(",
		"rt.karsisDivBig(",
		"BigInt(",
		"BigInt.asIntN(64,",
		"BigInt.asUintN(64,",
		"<< 24) >> 24)",
		"& 0xff)",
		"v.get(0)",
		"v.set(0,",
	)
}

func TestEnumsGlobalsNamedReturnsAndEmitPackage(t *testing.T) {
	src := `package main

enum Reserved {
    in = 0
    function = 1
    let = 2
}

const i64 BIG_C = 100
const Reserved DEF_R = Reserved.in
const [2]int PAIR_C = [2]int{1, 2}

(int res) singleNamed(int x) {
    require: x >= 0 && x < 100
    res = x + 1
}

(int a, int b) multiNamed(int x) {
    require: x >= 0 && x < 100
    ensure: a >= 0 && b >= 0
    if x < 0 {
        return {0, 0}
    }
    a = x
    b = x + 1
}

int main() {
    int s = singleNamed(1)
    a, b := multiNamed(2)
    Reserved r = Reserved.function
    _ = s; _ = a; _ = b; _ = r
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"export enum Reserved {",
		"k_in = 0,",
		"k_function = 1,",
		"k_let = 2,",
		"export const BIG_C: bigint = 100n;",
		"export const DEF_R: Reserved = Reserved.k_in;",
		"export const PAIR_C: number[] = [1, 2];",
		"return res;",
		"return [a, b];",
		"rt.karsisFault(",
	)

	t.Run("emit_package_multipkg", func(t *testing.T) {
		files := map[string]string{
			"util/util.krs": `package util
public int addOne(int x) {
    require: x >= 0 && x < 100
    return x + 1
}
`,
			"main.krs": `package main
import util

int main() {
    return util.addOne(41)
}
`,
		}
		res := testkit.CheckMultiOK(t, files, testkit.Backend("ts"))
		foundUtil := false
		foundMain := false
		for _, f := range res.Artifacts.Files {
			base := filepath.Base(f.RelPath)
			if base == "util.ts" {
				foundUtil = true
				assertContainsAll(t, f.Content, "export function addOne(")
			}
			if base == "main.ts" {
				foundMain = true
				assertContainsAll(t, f.Content, `import * as util from "./util.js";`, "util.addOne(41)")
			}
		}
		if !foundUtil || !foundMain {
			t.Fatalf("expected both util.ts and main.ts in artifacts, got: %+v", res.Artifacts.Files)
		}
	})
}

func TestBackendNegativeCases(t *testing.T) {
	b := &ts.Backend{}

	if _, err := b.EmitSingle(nil, target.EmitOptions{}); err == nil {
		t.Fatalf("expected error from EmitSingle(nil)")
	}
	if _, err := b.EmitSingle(&ir.Program{}, target.EmitOptions{}); err == nil {
		t.Fatalf("expected error from EmitSingle with nil Checked")
	}
	if _, err := b.EmitPackage(nil, target.EmitOptions{}); err == nil {
		t.Fatalf("expected error from EmitPackage(nil)")
	}
	if _, err := b.EmitPackage(&ir.Program{}, target.EmitOptions{}); err == nil {
		t.Fatalf("expected error from EmitPackage with nil Checked")
	}

	ds := b.Validate(&ir.Program{HasSecret: true}, target.EmitOptions{Metal: true})
	var sawMetal, sawSecret bool
	for _, d := range ds {
		if d.Code == "TS-METAL" {
			sawMetal = true
		}
		if d.Code == "TS-SECRET-CT" {
			sawSecret = true
		}
	}
	if !sawMetal || !sawSecret {
		t.Fatalf("expected TS-METAL and TS-SECRET-CT, got %+v", ds)
	}

	stdlib := b.Stdlib()
	for _, mod := range []string{"io", "conv", "math", "slice", "ct", "time", "os"} {
		if !stdlib.SupportsModule(mod) {
			t.Errorf("expected SupportsModule(%q) == true", mod)
		}
	}
	if stdlib.SupportsModule("metal") {
		t.Errorf("expected SupportsModule(%q) == false", "metal")
	}
	if stdlib.BridgeArtifacts([]string{"io"}, target.EmitOptions{}) != nil {
		t.Errorf("expected nil BridgeArtifacts for ts backend")
	}
}
