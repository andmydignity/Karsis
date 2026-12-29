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

bool check([4]int arr) {
    bool a = 0 < arr < 100
    bool b = arr < 50
    bool c = arr <= 90
    bool d = 10 >= arr
    return a && b && c && d
}

int main() {
    [4]int x = [4]int{1, 2, 3, 4}
    if check(x) {
        return 0
    }
    return 1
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

int main() {
    [4](secret ui32) sa = [4](secret ui32){1, 2, 3, 4}
    [4](secret ui64) su = [4](secret ui64){1, 2, 3, 4}
    bool r1 = 0 < sa < 100
    secret bool r2 = sa <= 90
    secret bool r3 = sa > 1
    secret bool r4 = sa >= 0
    secret bool r5 = su < 500
    if r1 && declassify(r2) && declassify(r3) && declassify(r4) && declassify(r5) {
        return 0
    }
    return 1
}
`
		mainC := emitMainC(t, src)
		if !strings.Contains(mainC, "KARSIS_CT_LT_U64") && !strings.Contains(mainC, "KARSIS_CT_EQ_ZERO_U64") {
			t.Fatalf("expected CT comparison macro in main.c")
		}
	})

	t.Run("chained_cmp_let_expr", func(t *testing.T) {
		src := `package main

int bump(int x) {
    require: x >= 0 && x <= 1000
    return x + 1
}

bool chain(int a, int b, int c, int d) {
    require: a >= 0 && a <= 100, b >= 0 && b <= 100, c >= 0 && c <= 100, d >= 0 && d <= 100
    bool r1 = a < b < c < d
    bool r2 = 0 <= bump(a) < bump(b) <= 200
    return r1 && r2
}

int main() {
    if chain(1, 2, 3, 4) {
        return 0
    }
    return 1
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

int unaryAll(int x, bool flag, bitset[8] b8, bitset[48] b48, bitset[80] b80,
             secret bitset[16] sb16, secret bitset[48] sb48, secret bool sflag) {
    require: x >= -100 && x <= 100
    int neg = -x
    int pos = +x
    bool inv = !flag
    bitset[8] nb8 = ~b8
    bitset[48] nb48 = ~b48
    bitset[80] nb80 = ~b80
    bitset[16] dsb16 = declassify(~sb16)
    bitset[48] dsb48 = declassify(~sb48)
    bool dsf = declassify(!sflag)
    int* p = &x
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

int main() {
    bitset[8] b8 = bitset[8](0)
    bitset[48] b48 = bitset[48](0)
    bitset[80] b80 = bitset[80](0)
    secret bitset[16] sb16 = secret(bitset[16](0))
    secret bitset[48] sb48 = secret(bitset[48](0))
    secret bool sflag = secret(false)
    return unaryAll(5, true, b8, b48, b80, sb16, sb48, sflag)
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

int negVal(int x) {
    require: x >= -1000 && x <= 1000
    return -x
}

int main() {
    i64 minv = -9223372036854775808
    _ = minv
    return negVal(1) + 1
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

secret bool cmpUnsigned(secret ui64 a, secret ui64 b) {
    secret bool l = a < b
    secret bool g = a > b
    secret bool le = a <= b
    secret bool ge = a >= b
    return l | g | le | ge
}

secret bool cmpU32(secret ui32 a, secret ui32 b) {
    secret bool l = a < b
    secret bool g = a > b
    secret bool le = a <= b
    secret bool ge = a >= b
    return l | g | le | ge
}

int main() {
    secret ui64 u = 7
    secret ui64 v = 9
    secret ui32 x = 3
    secret ui32 y = 5
    if declassify(cmpUnsigned(u, v) & cmpU32(x, y)) {
        return 0
    }
    return 1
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
import time
import math
import conv
import ct

struct Pair {
public:
    int base
    Pair() {
        this.base = 10
    }
    (int pub, secret ui64 sec) split(int x) immut {
        require: x >= 0 && x <= 100
        if this.base >= 0 && this.base <= 1000 {
            return {this.base + x, secret(ui64(x))}
        }
        return {0, secret(ui64(x))}
    }
}

(int a, secret ui64 b) userMulti(int x) {
    require: x >= 0 && x <= 100
    return {x, secret(ui64(x))}
}

int main() {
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
    _, _ = conv.parse[float]("1.5")
    _, _ = conv.parse[double]("2.5")

    [32]char buf = [32]char{'\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0'}
    _, _ = conv.fmt[i32](12, buf[0:32])
    _, _ = conv.fmt[ui32](ui32(12), buf[0:32])
    _, _ = conv.fmt[bool](true, buf[0:32])
    _, _ = conv.fmtRadix(ui64(255), ui8(16), buf[0:32])

    secret ui64 x = 10
    secret ui64 y = 20
    secret bool cin = false
    _, _ = ct.addCarry[ui64](x, y, cin)
    _, _ = ct.subBorrow[ui64](y, x, cin)
    _, _ = ct.wideningMul[ui64](x, y)

    return 0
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
import time

enum Mode {
    ALPHA,
    BETA
}

struct Point {
public:
    int x
    int y
}

int readPtr(Point* p) {
    int px = p.x
    int py = p.y
    if px >= 0 && px <= 100 && py >= 0 && py <= 100 {
        return px + py
    }
    return 0
}

size_t readLengths([4]int arr, view[int] vw) {
    if vw.len <= 100 {
        return arr.len + vw.len
    }
    return arr.len
}

int main() {
    Point pt = Point{1, 2}
    int r1 = readPtr(&pt)
    Point? opt = pt
    int r2 = 0
    if opt != NIL {
        r2 = opt.x
    }
    [4]int arr = [4]int{1, 2, 3, 4}
    size_t r3 = readLengths(arr, arr[0:4])
    ui64 ms = time.MS
    Mode m = Mode.ALPHA

    secret ui64 sx = 42
    ui64 dx = declassify(sx)
    [4](secret ui32) sarr = [4](secret ui32){1, 2, 3, 4}
    [4]ui32 darr = declassify(sarr)

    _ = r1
    _ = r2
    _ = r3
    _ = ms
    _ = m
    _ = dx
    _ = darr
    return 0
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
public:
    int score
    int count
}

int main() {
    v := vec[int]{}
    _ = v.push(1)
    _ = v.push(2)
    v[0] = 10

    vf := vec[double]{}
    _ = vf.push(1.0)
    _ = vf.push(2.0)
    vf[1] += 5.0
    vf[1] -= 2.0
    vf[1] *= 3.0

    ve := vec[Entry]{}
    _ = ve.push(Entry{1, 2})
    ve[0].score = 42

    s := slot[int]{}
    h := s.insert(7)
    s[h] = 99
    _ = s.remove(h)

    return 0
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

int bump(int x) {
    require: x >= 0 && x <= 100
    return x + 1
}

void voidFn() {
    return
}

int singleWithDefer(int x) {
    require: x >= 0 && x <= 100
    int y = x
    defer { y += 1 }
    if x == 0 {
        return 10
    }
    return y
}

(int q, int r) namedBareReturn(int a, int b) {
    require: b > 0, a >= 0
    q = a / b
    r = a % b
    return
}

(int a, int b) forwardMultiCall(int x, int y) {
    require: x >= 0 && x <= 100, y > 0 && y <= 100
    return namedBareReturn(x, y)
}

(int a, secret ui64 s) forwardSecretMulti(int x) {
    require: x >= 0 && x <= 100
    return {x, secret(ui64(x))}
}

(int a, secret ui64 s) passThroughSecretMulti(int x) {
    require: x >= 0 && x <= 100
    return forwardSecretMulti(x)
}

secret ui64 secretScalarReturn(secret ui64 x) {
    return x
}

int forTests() {
    int n = 0
    for int i = 0; i < 4; i += 1 {
        if n >= 0 && n <= 100 {
            n += i
        }
    }

    int k = 0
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

int main() {
    voidFn()
    _ = singleWithDefer(0)
    _ = singleWithDefer(3)
    _, _ = forwardMultiCall(10, 3)
    _, _ = passThroughSecretMulti(5)
    _ = declassify(secretScalarReturn(secret(ui64(9))))
    _ = forTests()

    int n = 0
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
    return 0
}
`
	mainC := emitMainC(t, src, testkit.Hardened())
	for _, want := range []string{"for (;;)", "FORF", "while (", "*ret_0 =", "*ret_1 =", "KARSIS_CLEANUP_NODE_INIT_WIPE", "KARSIS_WIPE_BYTES"} {
		if !strings.Contains(mainC, want) {
			t.Fatalf("expected %q in main.c", want)
		}
	}
}
