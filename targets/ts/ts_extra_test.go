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
import std/math

fn main() i32 {
    i32 a = 3
    i32 b = 7
    i32 mn = math.min[i32](a, b)
    i32 mx = math.max[i32](a, b)
    i32 ab = math.abs[i32](-5)
    i32 cl = math.clamp[i32](5, 0, 10)

    i64 x = 10
    i64 y = 20
    i64 mn64 = math.min[i64](x, y)
    i64 mx64 = math.max[i64](x, y)
    i64 ab64 = math.abs[i64](-5)
    i64 cl64 = math.clamp[i64](x, 0, y)

    u64 ux = 1
    u64 uy = 2
    u64 umn = math.min[u64](ux, uy)
    u64 umx = math.max[u64](ux, uy)
    u64 ucl = math.clamp[u64](ux, 0, uy)

    ca, ok1 := math.checkedAdd[i32](a, b)
    cs, ok2 := math.checkedSub[i32](a, b)
    cm, ok3 := math.checkedMul[i32](a, b)
    ca64, ok4 := math.checkedAdd[i64](x, y)

    f64 f = 1.5
    f64 sq = math.sqrt[f64](f)
    f64 fa = math.abs[f64](f)
    f64 fmn = math.min[f64](f, 2.0)
    f64 fmx = math.max[f64](f, 2.0)
    f64 fcl = math.clamp[f64](f, 0.0, 2.0)
    bool inf = math.isInf[f64](f)
    bool nan = math.isNan[f64](f)
    bool fin = math.isFinite[f64](f)
    ti, ok5 := math.tryToI64[f64](f)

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
import std/slice

fn main() i32 {
    i32 a = 1
    i32 b = 2
    slice.swap[i32](&a, &b)

    [4]u8 dst = [4]u8{0, 0, 0, 0}
    [4]u8 src = [4]u8{1, 2, 3, 4}
    slice.fill[u8](dst, 7)
    slice.copy[u8](dst, src)
    slice.shiftLeft[u8](dst, 1)
    bool same = slice.eq[u8](dst, src)
    bool sw = slice.startsWith[u8](dst, src)
    bool ew = slice.endsWith[u8](dst, src)
    f1 := slice.find[u8](dst, 2)
    f2 := slice.findSub[u8](dst, src)
    usize cl = slice.cstrLen("hello")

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
import std/ct

fn useCT(secret bool cond, secret u32 a, secret u32 b, secret u64 x, secret u64 y, immut view[secret u8] b1, immut view[secret u8] b2, view[secret u8] out, view[u8] plain) secret u64 {
    require b1.len == 8 && b2.len == 8 && out.len == 8 && plain.len == 8
    secret u32 sel = ct.select[u32](cond, a, b)
    secret u32 rl = ct.rotl[u32](sel, 3)
    secret u32 rr = ct.rotr[u32](rl, 5)
    secret u32 ao = ct.and[u32](rr, b)
    secret u32 oo = ct.or[u32](ao, a)
    secret u32 xo = ct.xor[u32](oo, b)
    secret u32 no = ct.not[u32](xo)
    secret u32 wa = ct.wrapAdd[u32](no, a)
    secret u32 ws = ct.wrapSub[u32](wa, b)
    secret u32 wm = ct.wrapMul[u32](ws, a)

    secret u64 wm64 = ct.wrapMul[u64](x, y)
    sum, carry := ct.addCarry[u64](x, y, cond)
    diff, borrow := ct.subBorrow[u64](x, y, carry)
    lo, hi := ct.wideningMul[u64](sum, diff)
    secret u16 tr = ct.trunc[u16, u64](lo)

    secret bitset[16] m16 = ct.maskToBitset[16, u32](wm)
    secret bitset[32] m32 = ct.maskToBitset[32, u32](wm)
    secret bitset[64] m64 = ct.maskToBitset[64, u64](hi)
    _ = borrow; _ = tr; _ = m16; _ = m32; _ = m64

    secret bool eq = ct.eq[u8](b1, b2)
    secret bool iz = ct.isZero[u8](b1)
    ct.selectSlice[u8](eq, out, b1, b2)
    ct.xorSlice[u8](out, b1, b2)
    ct.wipe[u8](out)
    ct.cswap[u64](iz, &x, &y)
    ct.declassifySlice[u8](plain, out)
    return wm64
}

fn main() i32 {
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
		"x = _swpC_",
		"y = _swpC_",
		")(iz);",
		"rt.karsisCTDeclassifySlice(",
	)
}

func TestStdCallConvIOAndTime(t *testing.T) {
	src := `package main
import std/conv
import std/io
import std/time

fn main() i32 {
    v, e1 := conv.parse[i32]("42")
    v64, e2 := conv.parse[i64]("42")
    vb, e3 := conv.parse[bool]("true")
    vf, e4 := conv.parse[f64]("3.14")
    vr, e5 := conv.parseRadix("ff", 16)

    [32]char buf = [32]char{}
    n1, e6 := conv.fmt[i32](v, buf)
    n2, e7 := conv.fmtRadix(vr, 16, buf)
    n3, e8 := conv.fmtFloat[f64](vf, 2, buf)

    conv.StrBuf[32] sb = conv.StrBuf[32]()
    _ = sb.len()

    _ = io.print("a")
    _ = io.println("b")
    _ = io.eprint("c")
    _ = io.eprintln("d")
    _ = io.flush()

    time.Duration d = time.from[time.MS](10)
    time.sleep(d)
    u64 dns = d.to[time.NS]()
    u64 dus = d.to[time.US]()
    u64 dms = d.to[time.MS]()
    u64 dsec = d.to[time.SEC]()
    bool dz = d.isZero()
    time.SystemTime st = time.unixNow()
    i64 secs = st.asSecs()
    u32 sn = st.subsecNanos()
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
    i32 val
}

fn gen(i32 n) (stream[i32, 4] out) {
    require n >= 0 && n <= 10
    defer {
        i32 done = 1
        _ = done
    }
    for i32 i = 0; i < n; i += 1 {
        out <- [4]i32{i, 0, 0, 0}
        if i == 2 {
            return
        }
    }
    out.close()
}

fn checked(i32 x) (i32 res) {
    require x >= 0 && x < 100
    ensure res >= 0
    res = x + 1
}

fn main() i32 {
    i32 acc = 0
    for i32 i = 0; i < 5; i++ {
        if acc < 1000 {
            acc += i
        }
    }
    for i32 i = 0; i < 3; i += 1 {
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

    [3]i32 arr = [3]i32{1, 2, 3}
    for i, val := range arr {
        _ = i
        _ = val
    }
    for i := range arr {
        _ = i
    }

    v := vec[i32]{}
    _ = v.push(10)
    for i, val := range v {
        _ = i
        _ = val
    }
    for i := range v {
        _ = i
    }

    immut view[i32] vw = arr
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
        case 0 {
            acc = 1
        }
        case 1, 2 {
            acc = 2
        }
        default {
            acc = 3
        }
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
    i32 x
    i32 y
}

struct Counter {
    i32 n

    Counter(i32 init) {
        this.n = init
    }

    fn bump(i32 d) i32 {
        require d >= 0 && d < 10
        if this.n >= 0 && this.n < 100 {
            this.n += d
        }
        return this.n
    }
}

fn main() i32 {
    Point pt = Point{1, 2}
    Point* pp = &pt
    pp.x = 10
    pp.y = 5

    Counter c = Counter(3)
    i32 cn = c.bump(4)
    _ = cn

    i32 x = 5
    i32* px = &x
    _ = px

    i8 a8 = 1
    a8 += 1; a8 -= 1; a8 *= 2; a8 /= 2; a8 %= 2

    u8 v8 = 1
    v8 += 1; v8 -= 1; v8 *= 2; v8 /= 2; v8 %= 2

    i32 a32 = 1
    a32 += 1; a32 -= 1; a32 *= 2; a32 /= 2; a32 %= 2

    u32 v32 = 1
    v32 += 1; v32 -= 1; v32 *= 2; v32 /= 2; v32 %= 2

    i64 a64 = 1
    a64 += 1; a64 -= 1; a64 *= 2; a64 /= 2; a64 %= 2

    u64 v64 = 1
    v64 += 1; v64 -= 1; v64 *= 2; v64 /= 2; v64 %= 2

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

    _ = a8; _ = v8; _ = a32; _ = v32; _ = a64; _ = v64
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
const [2]i32 PAIR_C = [2]i32{1, 2}

fn singleNamed(i32 x) (i32 res) {
    require x >= 0 && x < 100
    res = x + 1
}

fn multiNamed(i32 x) (i32 a, i32 b) {
    require x >= 0 && x < 100
    ensure a >= 0 && b >= 0
    if x < 0 {
        return {0, 0}
    }
    a = x
    b = x + 1
}

fn main() i32 {
    i32 s = singleNamed(1)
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
pub fn addOne(i32 x) i32 {
    require x >= 0 && x < 100
    return x + 1
}
`,
			"main.krs": `package main
import util

fn main() i32 {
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
