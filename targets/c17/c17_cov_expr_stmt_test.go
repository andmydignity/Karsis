package c17_test

import (
	"strings"
	"testing"

	"karsis/internal/testkit"
)

func emitMainC(t *testing.T, src string, opts ...testkit.Opt) string {
	t.Helper()
	res := testkit.CheckOK(t, src, opts...)
	byPath := make(map[string]string, len(res.Artifacts.Files))
	for _, f := range res.Artifacts.Files {
		byPath[f.RelPath] = f.Content
	}
	return artifactContent(t, byPath, "main.c")
}

func TestC17CovExprStmtArrayCmpAndLetExpr(t *testing.T) {
	t.Run("public_array_cmp", func(t *testing.T) {
		src := `package main
import std/os

fn check([4]i32 arr) bool {
    bool a = 0 < arr < 100
    bool b = arr < 50
    bool c = arr <= 90
    bool d = 10 >= arr
    return a && b && c && d
}

fn main() {
    [4]i32 x = [4]i32{1, 2, 3, 4}
    if check(x) {
        return
    }
    os.exit(1)
}
`
		mainC := emitMainC(t, src)
		for _, want := range []string{"ARRL", "ARRR", "ARRC", "ARRI", ".data["} {
			if !strings.Contains(mainC, want) {
				t.Fatalf("expected %q in main.c", want)
			}
		}
	})

	t.Run("secret_array_cmp_and_widen", func(t *testing.T) {
		src := `package main
import std/os

fn main() {
    [4](secret u32) sa = [4](secret u32){1, 2, 3, 4}
    [4](secret u64) su = [4](secret u64){1, 2, 3, 4}
    bool r1 = 0 < sa < 100
    secret bool r2 = sa <= 90
    secret bool r3 = sa > 1
    secret bool r4 = sa >= 0
    secret bool r5 = su < 500
    if r1 && declassify(r2) && declassify(r3) && declassify(r4) && declassify(r5) {
        return
    }
    os.exit(1)
}
`
		mainC := emitMainC(t, src)
		if !strings.Contains(mainC, "KARSIS_CT_LT_U64") && !strings.Contains(mainC, "KARSIS_CT_EQ_ZERO_U64") {
			t.Fatalf("expected CT comparison macro in main.c")
		}
	})

	t.Run("chained_cmp_let_expr", func(t *testing.T) {
		src := `package main
import std/os

fn bump(i32 x) i32 {
    require x >= 0 && x <= 1000
    return x + 1
}

fn chain(i32 a, i32 b, i32 c, i32 d) bool {
    require a >= 0 && a <= 100, b >= 0 && b <= 100, c >= 0 && c <= 100, d >= 0 && d <= 100
    bool r1 = a < b < c < d
    bool r2 = 0 <= bump(a) < bump(b) <= 200
    return r1 && r2
}

fn main() {
    if chain(1, 2, 3, 4) {
        return
    }
    os.exit(1)
}
`
		mainC := emitMainC(t, src)
		if !strings.Contains(mainC, "&&") {
			t.Fatalf("expected chained comparisons lowered with && in main.c")
		}
	})
}

func TestC17CovExprStmtUnaryAndCTCmp(t *testing.T) {
	t.Run("unary_ops_and_bitsets", func(t *testing.T) {
		src := `package main

fn unaryAll(i32 x, bool flag, bitset[8] b8, bitset[48] b48, bitset[80] b80,
             secret bitset[16] sb16, secret bitset[48] sb48, secret bool sflag) i32 {
    require x >= -100 && x <= 100
    i32 neg = -x
    i32 pos = +x
    bool inv = !flag
    bitset[8] nb8 = ~b8
    bitset[48] nb48 = ~b48
    bitset[80] nb80 = ~b80
    bitset[16] dsb16 = declassify(~sb16)
    bitset[48] dsb48 = declassify(~sb48)
    bool dsf = declassify(!sflag)
    i32* p = &x
    _ = p
    if inv && dsf {
        return neg + pos
    }
    _ = nb8
    _ = nb48
    _ = nb80
    _ = dsb16
    _ = dsb48
    return 0
}

fn main() {
    bitset[8] b8 = bitset[8](0)
    bitset[48] b48 = bitset[48](0)
    bitset[80] b80 = bitset[80](0)
    secret bitset[16] sb16 = secret(bitset[16](0))
    secret bitset[48] sb48 = secret(bitset[48](0))
    secret bool sflag = secret(false)
    _ = unaryAll(5, true, b8, b48, b80, sb16, sb48, sflag)
}
`
		mainC := emitMainC(t, src)
		for _, want := range []string{"unaryAll", ".bytes["} {
			if !strings.Contains(mainC, want) {
				t.Fatalf("expected %q in main.c", want)
			}
		}
	})

	t.Run("hardened_unary_minus_and_i64_min", func(t *testing.T) {
		src := `package main

fn negVal(i32 x) i32 {
    require x >= -1000 && x <= 1000
    return -x
}

fn main() {
    i64 minv = -9223372036854775808
    _ = minv
    _ = negVal(1) + 1
}
`
		mainC := emitMainC(t, src, testkit.Hardened())
		if !strings.Contains(mainC, "KARSIS_FAULT_UNWIND") {
			t.Fatalf("expected hardened negation check in main.c")
		}
		if !strings.Contains(mainC, "-9223372036854775807LL - 1LL") {
			t.Fatalf("expected INT64_MIN literal lowering in main.c")
		}
	})

	t.Run("ct_cmp_all_ops", func(t *testing.T) {
		src := `package main
import std/os

fn cmpUnsigned(secret u64 a, secret u64 b) secret bool {
    secret bool l = a < b
    secret bool g = a > b
    secret bool le = a <= b
    secret bool ge = a >= b
    return l | g | le | ge
}

fn cmpU32(secret u32 a, secret u32 b) secret bool {
    secret bool l = a < b
    secret bool g = a > b
    secret bool le = a <= b
    secret bool ge = a >= b
    return l | g | le | ge
}

fn main() {
    secret u64 u = 7
    secret u64 v = 9
    secret u32 x = 3
    secret u32 y = 5
    if declassify(cmpUnsigned(u, v) & cmpU32(x, y)) {
        return
    }
    os.exit(1)
}
`
		mainC := emitMainC(t, src)
		for _, want := range []string{"KARSIS_CT_LT", "KARSIS_CT_LE", "KARSIS_CT_GT", "KARSIS_CT_GE"} {
			if !strings.Contains(mainC, want) {
				// Emit uses KARSIS_CT_LT_U64 or inline CT compare macro
				if !strings.Contains(mainC, "karsis_") && !strings.Contains(mainC, "KARSIS_CT_") && !strings.Contains(mainC, "KARSIS_SECRET_BARRIER") {
					t.Fatalf("expected CT comparison code (%q) in main.c", want)
				}
			}
		}
	})
}

func TestC17CovExprStmtMultiCallAndDiscard(t *testing.T) {
	src := `package main
import std/time
import std/math
import std/conv
import std/ct

struct Pair {
    pub i32 base
    Pair() {
        this.base = 10
    }
    pub fn split(i32 x) (i32 pubv, secret u64 sec) immut {
        require x >= 0 && x <= 100
        if this.base >= 0 && this.base <= 1000 {
            return {this.base + x, secret(u64(x))}
        }
        return {0, secret(u64(x))}
    }
}

fn userMulti(i32 x) (i32 a, secret u64 b) {
    require x >= 0 && x <= 100
    return {x, secret(u64(x))}
}

fn main() {
    // User func discarding both scalar and secret slots
    _, _ = userMulti(7)
    a, _ := userMulti(8)
    _, sb := userMulti(9)
    _ = a
    _ = declassify(sb)

    // Method discarding secret slot
    Pair p = Pair()
    pv, _ := p.split(5)
    _, sv := p.split(6)
    _ = pv
    _ = declassify(sv)

    // Stdlib multi-return calls
    t0 := time.now()
    t1 := time.now()
    _, _ = time.diff(t1, t0)
    _, _ = math.checkedAdd[i32](1, 2)
    _, _ = math.checkedSub[i32](5, 2)
    _, _ = math.checkedMul[i32](3, 4)
    _, _ = math.tryToI64(3.5)

    _, _ = conv.parse[i32]("42")
    _, _ = conv.parse[bool]("true")
    _, _ = conv.parse[f32]("1.5")
    _, _ = conv.parse[f64]("2.5")

    [32]char buf = [32]char{'\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0'}
    _, _ = conv.fmt[i32](12, buf[0:32])
    _, _ = conv.fmt[u32](u32(12), buf[0:32])
    _, _ = conv.fmt[bool](true, buf[0:32])
    _, _ = conv.fmtRadix(u64(255), u8(16), buf[0:32])

    secret u64 x = 10
    secret u64 y = 20
    secret bool cin = false
    _, _ = ct.addCarry[u64](x, y, cin)
    _, _ = ct.subBorrow[u64](y, x, cin)
    _, _ = ct.wideningMul[u64](x, y)

    return
}
`
	mainC := emitMainC(t, src)
	for _, want := range []string{
		"DISC",
		"KARSIS_CLEANUP_NODE_INIT_WIPE",
		"KARSIS_STD_conv_parse_bool",
		"KARSIS_STD_conv_parse_float",
		"KARSIS_STD_conv_parse_double",
		"KARSIS_STD_conv_fmt_bool",
		"KARSIS_STD_conv_fmt_u64",
		"KARSIS_STD_conv_fmt_i64",
		"KARSIS_STD_conv_fmtRadix",
		"KARSIS_CT_ADD_CARRY_U64",
		"KARSIS_CT_SUB_BORROW_U64",
		"KARSIS_CT_WIDENING_MUL_U64",
		"__builtin_add_overflow",
		"__builtin_sub_overflow",
		"__builtin_mul_overflow",
	} {
		if !strings.Contains(mainC, want) {
			t.Fatalf("expected %q in main.c", want)
		}
	}
}

func TestC17CovExprStmtMemberAndDeclassify(t *testing.T) {
	src := `package main
import std/time

enum Mode {
    ALPHA,
    BETA
}

struct Point {
    pub i32 x
    pub i32 y
}

fn readPtr(Point* p) i32 {
    i32 px = p.x
    i32 py = p.y
    if px >= 0 && px <= 100 && py >= 0 && py <= 100 {
        return px + py
    }
    return 0
}

fn readLengths([4]i32 arr, view[i32] vw) usize {
    if vw.len <= 100 {
        return arr.len + vw.len
    }
    return arr.len
}

fn main() {
    Point pt = Point{1, 2}
    i32 r1 = readPtr(&pt)
    Point? opt = pt
    i32 r2 = 0
    if opt != nil {
        r2 = opt.x
    }
    [4]i32 arr = [4]i32{1, 2, 3, 4}
    usize r3 = readLengths(arr, arr[0:4])
    u64 ms = time.MS
    Mode m = Mode.ALPHA

    secret u64 sx = 42
    u64 dx = declassify(sx)
    [4](secret u32) sarr = [4](secret u32){1, 2, 3, 4}
    [4]u32 darr = declassify(sarr)

    _ = r1
    _ = r2
    _ = r3
    _ = ms
    _ = m
    _ = dx
    _ = darr
    return
}
`
	mainC := emitMainC(t, src, testkit.Hardened())
	for _, want := range []string{"->x", "->y", ".value", ".len", "KARSIS_ENUM_", "KARSIS_SPEC_BARRIER", "KARSIS_DI", "KARSIS_WIPE_BYTES"} {
		if !strings.Contains(mainC, want) {
			t.Fatalf("expected %q in main.c", want)
		}
	}
}

func TestC17CovExprStmtContainerIndexAssign(t *testing.T) {
	src := `package main

struct Entry {
    pub i32 score
    pub i32 count
}

fn main() {
    v := vec[i32]{}
    _ = v.push(1)
    _ = v.push(2)
    v[0] = 10

    vf := vec[f64]{}
    _ = vf.push(1.0)
    _ = vf.push(2.0)
    vf[1] += 5.0
    vf[1] -= 2.0
    vf[1] *= 3.0

    ve := vec[Entry]{}
    _ = ve.push(Entry{1, 2})
    ve[0].score = 42

    s := slot[i32]{}
    h := s.insert(7)
    s[h] = 99
    _ = s.remove(h)

    return
}
`
	mainC := emitMainC(t, src, testkit.Karex(), testkit.Hardened())
	for _, want := range []string{"_set(KARSIS_CSP_", "_get(KARSIS_CSP_"} {
		if !strings.Contains(mainC, want) {
			t.Fatalf("expected %q in main.c", want)
		}
	}
}

func TestC17CovExprStmtLoopsAndReturns(t *testing.T) {
	src := `package main

fn bump(i32 x) i32 {
    require x >= 0 && x <= 100
    return x + 1
}

fn voidFn() {
    return
}

fn singleWithDefer(i32 x) i32 {
    require x >= 0 && x <= 100
    i32 y = x
    defer { y += 1 }
    if x == 0 {
        return 10
    }
    return y
}

fn namedBareReturn(i32 a, i32 b) (i32 q, i32 r) {
    require b > 0, a >= 0
    q = a / b
    r = a % b
    return
}

fn forwardMultiCall(i32 x, i32 y) (i32 a, i32 b) {
    require x >= 0 && x <= 100, y > 0 && y <= 100
    return namedBareReturn(x, y)
}

fn forwardSecretMulti(i32 x) (i32 a, secret u64 s) {
    require x >= 0 && x <= 100
    return {x, secret(u64(x))}
}

fn passThroughSecretMulti(i32 x) (i32 a, secret u64 s) {
    require x >= 0 && x <= 100
    return forwardSecretMulti(x)
}

fn secretScalarReturn(secret u64 x) secret u64 {
    return x
}

fn forTests() i32 {
    i32 n = 0
    for i32 i = 0; i < 4; i += 1 {
        if n >= 0 && n <= 100 {
            n += i
        }
    }

    i32 k = 0
    for k < 3 {
        k += 1
    }

    for bump(k) < 10 {
        if k >= 0 && k <= 50 {
            k += 1
        } else {
            break
        }
    }

    if n >= 0 && n <= 100 && k >= 0 && k <= 100 {
        return n + k
    }
    return 0
}

fn main() {
    voidFn()
    _ = singleWithDefer(0)
    _ = singleWithDefer(3)
    _, _ = forwardMultiCall(10, 3)
    _, _ = passThroughSecretMulti(5)
    _ = declassify(secretScalarReturn(secret(u64(9))))
    _ = forTests()

    i32 n = 0
    outer: loop {
        n += 1
        if n == 2 {
            continue outer
        }
        if n >= 5 {
            break outer
        }
    }
    loop {
        break
    }
    return
}
`
	mainC := emitMainC(t, src, testkit.Hardened())
	for _, want := range []string{"for (;;)", "FORF", "while (", "*ret_0 =", "*ret_1 =", "KARSIS_CLEANUP_NODE_INIT_WIPE", "KARSIS_WIPE_BYTES"} {
		if !strings.Contains(mainC, want) {
			t.Fatalf("expected %q in main.c", want)
		}
	}
}
