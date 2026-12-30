package sema_test

import (
	"testing"

	"karsis/internal/testkit"
)

func runExtraCases(t *testing.T, cases []vraCase) {
	t.Helper()
	runVRACases(t, cases)
}

// ---------------------------------------------------------------------------
// 1. Field invariants & havoc
// ---------------------------------------------------------------------------

func TestExtraFieldInvariantsAndHavoc(t *testing.T) {
	runExtraCases(t, []vraCase{
		{
			name: "scalar_inv_valid_write",
			src: `package main
struct Counter {
    i32 val: val >= 0
    Counter(i32 v) {
        require v >= 0
        this.val = v
    }
    pub fn bump() {
        if this.val < 100 {
            this.val += 1
        }
    }
}
fn main() i32 {
    c := Counter(0)
    c.bump()
    return 0
}`,
		},
		{
			name: "scalar_inv_invalid_write",
			src: `package main
struct Counter {
    i32 val: val >= 0
    Counter(i32 v) {
        require v >= 0
        this.val = v
    }
    pub fn breakIt() {
        this.val = -1
    }
}
fn main() i32 { return 0 }`,
			err: "invariant",
		},
		{
			name: "array_elem_inv_valid_write",
			src: `package main
struct Weights {
    [4]i32 arr: arr >= 0
    Weights() {
        this.arr = [4]i32{0, 1, 2, 3}
    }
    pub fn setPos(i32 i, i32 v) {
        require 0 <= i < 4, v >= 0
        this.arr[i] = v
    }
}
fn main() i32 { return 0 }`,
		},
		{
			name: "array_elem_inv_invalid_write",
			src: `package main
struct Weights {
    [4]i32 arr: arr >= 0
    Weights() {
        this.arr = [4]i32{0, 1, 2, 3}
    }
    pub fn setNeg(i32 i) {
        require 0 <= i < 4
        this.arr[i] = -5
    }
}
fn main() i32 { return 0 }`,
			err: "invariant",
		},
		{
			name: "generic_struct_inv_valid",
			src: `package main
struct Bounded[i32 N] {
    usize x: 0 <= x <= N
    Bounded(usize v) {
        require 0 <= v <= N
        this.x = v
    }
    pub fn get() usize immut { return this.x }
}
fn main() i32 {
    b := Bounded[10](5)
    _ = b.get()
    return 0
}`,
		},
		{
			name: "generic_struct_inv_invalid_ctor",
			src: `package main
struct Bounded[i32 N] {
    i32 x: 0 <= x <= N
    Bounded(i32 v) {
        this.x = v
    }
}
fn main() i32 {
    b := Bounded[10]{5}
    return b.get()
}`,
			err: "invariant",
		},
		{
			name: "havoc_across_mut_call",
			src: `package main
struct S {
    i32 x
    fn mutate() {
        this.x = 99
    }
    fn test() i32 {
        this.x = 1
        this.mutate()
        if this.x == 1 {
            return 1
        }
        return 0
    }
}
fn main() i32 { return 0 }`,
		},
		{
			name: "havoc_invalidates_tight_bound",
			src: `package main
struct S {
    i32 x
    fn mutate() {
        this.x = 100
    }
    fn test() i8 {
        this.x = 1
        this.mutate()
        return i8(this.x)
    }
}
fn main() i32 { return 0 }`,
			err: "lossless",
		},
	})
}

// ---------------------------------------------------------------------------
// 2. Contract modes / guarded-NIL / congruence / smashed arrays
// ---------------------------------------------------------------------------

func TestExtraContractsCongruenceSmashed(t *testing.T) {
	runExtraCases(t, []vraCase{
		{
			name: "guarded_nil_or_positive_ok",
			src: `package main
struct Holder { usize len }
fn use(Holder? x) usize {
    require x == nil || x.len > 0
    if x != nil {
        return x.len - 1
    }
    return 0
}
fn main() i32 { return 0 }`,
		},
		{
			name: "unguarded_or_fail",
			src: `package main
fn f(i32 a, i32 b) i32 {
    require a > 0 || b > 0
    return 100 / a
}
fn main() i32 { return 0 }`,
			err: "div",
		},
		{
			name: "nested_or_fail",
			src: `package main
fn f(i32? x, i32 a) i32 {
    require x == nil || (x > 0 || a > 0)
    if x != nil {
        return 100 / x
    }
    return 0
}
fn main() i32 { return 0 }`,
			err: "||",
		},
		{
			name: "unproved_nil_predicate_fail",
			src: `package main
struct Holder { usize len }
fn use(Holder? x) usize {
    if x != nil {
        return x.len - 1
    }
    return 0
}
fn main() i32 { return 0 }`,
			err: "overflow",
		},
		{
			name: "congruence_mod4_eq_zero_ok",
			src: `package main
fn f(i32 x) i32 {
    require 0 <= x <= 100, x % 4 == 0
    return x
}
fn main() i32 {
    return f(8)
}`,
		},
		{
			name: "congruence_mod4_eq_zero_fail",
			src: `package main
fn f(i32 x) i32 {
    require 0 <= x <= 100, x % 4 == 0
    return x
}
fn main() i32 {
    return f(7)
}`,
			err: "require",
		},
		{
			name: "congruence_mod4_ne_zero_ok",
			src: `package main
fn f(i32 x) i32 {
    require 0 <= x <= 100, x % 4 != 0
    return x
}
fn main() i32 {
    return f(5)
}`,
		},
		{
			name: "congruence_mod4_eq_one_neg_fail",
			src: `package main
fn f(i32 x) i32 {
    require -10 <= x <= 10, x % 4 == 1
    return x
}
fn main() i32 {
    return f(-3)
}`,
			err: "require",
		},
		{
			name: "smashed_array_after_bounded_fill_ok",
			src: `package main
fn sum(i32 i) i32 {
    require 0 <= i < 8
    [8]i32 arr = [8]i32{0, 0, 0, 0, 0, 0, 0, 0}
    for j := 0; j < 8; j++ {
        arr[j] = j
    }
    return arr[i]
}
fn main() i32 { return 0 }`,
		},
	})
}

// ---------------------------------------------------------------------------
// 3. Const/literal array envelopes
// ---------------------------------------------------------------------------

func TestExtraConstLitArrayEnvelopes(t *testing.T) {
	runExtraCases(t, []vraCase{
		{
			name: "const_1d_table_tight_ok",
			src: `package main
const [4]i32 TBL = [4]i32{1, 2, 3, 4}
fn pick(i32 i) i8 {
    require 0 <= i < 4
    return i8(TBL[i])
}
fn main() i32 { return 0 }`,
		},
		{
			name: "const_1d_table_oob_for_i8_fail",
			src: `package main
const [4]i32 TBL = [4]i32{1, 2, 200, 4}
fn pick(i32 i) i8 {
    require 0 <= i < 4
    return i8(TBL[i])
}
fn main() i32 { return 0 }`,
			err: "lossless",
		},
		{
			name: "const_2d_table_tight_ok",
			src: `package main
const [2][2]i32 MAT = [2][2]i32{[2]i32{1, 2}, [2]i32{3, 4}}
fn pick2(i32 r, i32 c) i8 {
    require 0 <= r < 2, 0 <= c < 2
    return i8(MAT[r][c])
}
fn main() i32 { return 0 }`,
		},
		{
			name: "lit_array_inline_tight_ok",
			src: `package main
fn dir(i32 i) i8 {
    require 0 <= i < 4
    return i8([4]i32{1, -1, 0, 0}[i])
}
fn main() i32 { return 0 }`,
		},
		{
			name: "lit_array_inline_overflow_fail",
			src: `package main
fn dir(i32 i) i8 {
    require 0 <= i < 4
    return i8([4]i32{1, -200, 0, 0}[i])
}
fn main() i32 { return 0 }`,
			err: "lossless",
		},
	})
}

// ---------------------------------------------------------------------------
// 4. propagateCallEnsure on renamed args
// ---------------------------------------------------------------------------

func TestExtraCallEnsurePropagation(t *testing.T) {
	runExtraCases(t, []vraCase{
		{
			name: "ensure_propagated_renamed_arg_ok",
			src: `package main
fn makePos(i32 x) (i32 result) {
    ensure result > 0, result <= 10
    if x > 0 && x <= 10 {
        return x
    }
    return 1
}
fn usePos(i32 a) i8 {
    i32 y = makePos(a)
    return i8(100 / y)
}
fn main() i32 { return 0 }`,
		},
		{
			name: "ensure_propagated_renamed_arg_fail",
			src: `package main
fn bound(i32 x) (i32 result) {
    ensure result >= 0, result <= 200
    if x >= 0 && x <= 200 {
        return x
    }
    return 0
}
fn useBound(i32 a) i8 {
    i32 y = bound(a)
    return i8(y)
}
fn main() i32 { return 0 }`,
			err: "lossless",
		},
		{
			name: "ensure_rel_param_renamed_ok",
			src: `package main
fn clampUpper(i32 v, i32 lim) (i32 result) {
    require 0 <= lim <= 100
    ensure result <= lim, result >= 0
    if v < 0 { return 0 }
    if v > lim { return lim }
    return v
}
fn caller(i32 q) i8 {
    i32 top = 50
    i32 r = clampUpper(q, top)
    return i8(r)
}
fn main() i32 { return 0 }`,
		},
	})
}

// ---------------------------------------------------------------------------
// 5. Terminator & narrowing casts
// ---------------------------------------------------------------------------

func TestExtraTerminatorAndCasts(t *testing.T) {
	runExtraCases(t, []vraCase{
		{
			name: "early_exit_terminator_ok",
			src: `package main
import std/os
fn safeDiv(i32 a, i32 b) i32 {
    if b <= 0 {
        os.exit(1)
    }
    return a / b
}
fn main() i32 { return 0 }`,
		},
		{
			name: "narrowing_cast_outside_interval_fail",
			src: `package main
fn badCast(i32 x) i8 {
    require 0 <= x <= 128
    return i8(x)
}
fn main() i32 { return 0 }`,
			err: "lossless",
		},
		{
			name: "narrowing_cast_inside_interval_ok",
			src: `package main
fn goodCast(i32 x) i8 {
    require -128 <= x <= 127
    return i8(x)
}
fn main() i32 { return 0 }`,
		},
	})
}

// ---------------------------------------------------------------------------
// 6. Stdlib require: checks
// ---------------------------------------------------------------------------

func TestExtraStdlibRequires(t *testing.T) {
	runExtraCases(t, []vraCase{
		{
			name: "math_absInt_ok",
			src: `package main
import std/math
fn f(i8 x) i8 {
    require x > -128
    return math.abs[i8](x)
}
fn main() i32 { return 0 }`,
		},
		{
			name: "math_absInt_fail",
			src: `package main
import std/math
fn f(i8 x) i8 {
    return math.abs[i8](x)
}
fn main() i32 { return 0 }`,
			err: "abs",
		},
		{
			name: "math_clamp_ok",
			src: `package main
import std/math
fn f(i32 x) i32 {
    return math.clamp[i32](x, 0, 10)
}
fn main() i32 { return 0 }`,
		},
		{
			name: "math_clamp_fail",
			src: `package main
import std/math
fn f(i32 x) i32 {
    return math.clamp[i32](x, 10, 0)
}
fn main() i32 { return 0 }`,
			err: "clamp",
		},
		{
			name: "math_fclamp_ok",
			src: `package main
import std/math
fn f(f32 x) f32 {
    return math.clamp[f32](x, 0.0f, 1.0f)
}
fn main() i32 { return 0 }`,
		},
		{
			name: "math_fclamp_fail",
			src: `package main
import std/math
fn f(f32 x) f32 {
    return math.clamp[f32](x, 2.0f, 1.0f)
}
fn main() i32 { return 0 }`,
			err: "clamp",
		},
		{
			name: "slice_copy_ok",
			src: `package main
import std/slice
fn f() {
    [4]i32 dst = [4]i32{0,0,0,0}
    [4]i32 src = [4]i32{1,2,3,4}
    slice.copy[i32](dst[0:4], src[0:4])
}
fn main() i32 { return 0 }`,
		},
		{
			name: "slice_copy_short_dst_fail",
			src: `package main
import std/slice
fn f() {
    [2]i32 dst = [2]i32{0,0}
    [4]i32 src = [4]i32{1,2,3,4}
    slice.copy[i32](dst[0:2], src[0:4])
}
fn main() i32 { return 0 }`,
			err: "slice.copy",
		},
		{
			name: "slice_shiftLeft_ok",
			src: `package main
import std/slice
fn f() {
    [4]i32 buf = [4]i32{1,2,3,4}
    slice.shiftLeft[i32](buf[0:4], 2)
}
fn main() i32 { return 0 }`,
		},
		{
			name: "slice_shiftLeft_fail",
			src: `package main
import std/slice
fn f() {
    [4]i32 buf = [4]i32{1,2,3,4}
    slice.shiftLeft[i32](buf[0:4], 5)
}
fn main() i32 { return 0 }`,
			err: "shiftLeft",
		},
		{
			name: "slice_toBytes_fromBytes_ok",
			src: `package main
import std/binary
fn f() u32 {
    [4]u8 b = [4]u8{0,0,0,0}
    binary.toBytes[binary.Endian.LE, u32](b[0:4], 42)
    return binary.fromBytes[u32, binary.Endian.LE](b[0:4])
}
fn main() i32 { return 0 }`,
		},
		{
			name: "slice_toBytes_short_fail",
			src: `package main
import std/binary
fn f() {
    [2]u8 b = [2]u8{0,0}
    binary.toBytes[binary.Endian.LE, u32](b[0:2], 42)
}
fn main() i32 { return 0 }`,
			err: "toBytes",
		},
		{
			name: "slice_fromBytes_short_fail",
			src: `package main
import std/binary
fn f() u32 {
    [2]u8 b = [2]u8{0,0}
    return binary.fromBytes[u32, binary.Endian.LE](b[0:2])
}
fn main() i32 { return 0 }`,
			err: "fromBytes",
		},
		{
			name: "ct_trunc_ok",
			src: `package main
import std/ct
fn f(secret u32 x) secret u16 {
    return ct.trunc[u16, u32](x)
}
fn main() i32 { return 0 }`,
		},
		{
			name: "ct_trunc_widening_fail",
			src: `package main
import std/ct
fn f(secret u32 x) secret u64 {
    return ct.trunc[u64, u32](x)
}
fn main() i32 { return 0 }`,
			err: "ct.trunc",
		},
		{
			name: "ct_maskToBitset_ok",
			src: `package main
import std/ct
fn f(secret u8 x) secret bitset[8] {
    return ct.maskToBitset[8, u8](x)
}
fn main() i32 { return 0 }`,
		},
		{
			name: "ct_maskToBitset_oob_fail",
			src: `package main
import std/ct
fn f(secret u8 x) secret bitset[16] {
    return ct.maskToBitset[16, u8](x)
}
fn main() i32 { return 0 }`,
			err: "maskToBitset",
		},
		{
			name: "ct_declassifySlice_mismatch_fail",
			src: `package main
import std/ct
fn f(view[u8] dst, immut view[secret u8] src) {
    require dst.len == 2, src.len == 4
    ct.declassifySlice[u8](dst, src)
}
fn main() i32 { return 0 }`,
			err: "declassifySlice",
		},
		{
			name: "ct_xorSlice_mismatch_fail",
			src: `package main
import std/ct
fn f(view[secret u8] dst, immut view[secret u8] a, immut view[secret u8] b) {
    require dst.len == 4, a.len == 4, b.len == 2
    ct.xorSlice[u8](dst, a, b)
}
fn main() i32 { return 0 }`,
			err: "xorSlice",
		},
		{
			name: "ct_selectSlice_mismatch_fail",
			src: `package main
import std/ct
fn f(secret bool c, view[secret u8] dst, immut view[secret u8] a, immut view[secret u8] b) {
    require dst.len == 4, a.len == 4, b.len == 2
    ct.selectSlice[u8](c, dst, a, b)
}
fn main() i32 { return 0 }`,
			err: "selectSlice",
		},
		{
			name: "conv_parseRadix_ok",
			src: `package main
import std/conv
fn f() {
    [2]char s = [2]char{'F', 'F'}
    _, _ = conv.parseRadix(s[0:2], 16)
}
fn main() i32 { return 0 }`,
		},
		{
			name: "conv_parseRadix_bad_base_fail",
			src: `package main
import std/conv
fn f() {
    [2]char s = [2]char{'1', '0'}
    _, _ = conv.parseRadix(s[0:2], 1)
}
fn main() i32 { return 0 }`,
			err: "2 <= base <= 36",
		},
		{
			name: "conv_fmtRadix_bad_base_fail",
			src: `package main
import std/conv
fn f() {
    [16]char buf = [16]char{'0','0','0','0','0','0','0','0','0','0','0','0','0','0','0','0'}
    _, _ = conv.fmtRadix(42, 37, buf[0:16])
}
fn main() i32 { return 0 }`,
			err: "2 <= base <= 36",
		},
		{
			name: "conv_fmtFloat_float_ok",
			src: `package main
import std/conv
fn f(f32 x) {
    [32]char buf = [32]char{}
    _, _ = conv.fmtFloat[f32](x, 9, buf[0:32])
}
fn main() i32 { return 0 }`,
		},
		{
			name: "conv_fmtFloat_float_fail",
			src: `package main
import std/conv
fn f(f32 x) {
    [32]char buf = [32]char{}
    _, _ = conv.fmtFloat[f32](x, 10, buf[0:32])
}
fn main() i32 { return 0 }`,
			err: "precision <= 9",
		},
		{
			name: "conv_fmtFloat_double_fail",
			src: `package main
import std/conv
fn f(f64 x) {
    [32]char buf = [32]char{}
    _, _ = conv.fmtFloat[f64](x, 18, buf[0:32])
}
fn main() i32 { return 0 }`,
			err: "precision <= 17",
		},
		{
			name: "time_from_const_ok",
			src: `package main
import std/time
fn f() {
    _ = time.from[1000](5)
}
fn main() i32 { return 0 }`,
		},
		{
			name: "time_from_zero_unit_fail",
			src: `package main
import std/time
fn f() {
    _ = time.from[0](5)
}
fn main() i32 { return 0 }`,
			err: "Unit > 0",
		},
		{
			name: "time_from_vra_overflow_fail",
			src: `package main
import std/time
fn f(u64 n) {
    _ = time.from[1000](n)
}
fn main() i32 { return 0 }`,
			err: "time.from",
		},
	})
}

// ---------------------------------------------------------------------------
// 7. metal.*, stream adapters & stream methods
// ---------------------------------------------------------------------------

func TestExtraMetalAndStreams(t *testing.T) {
	t.Run("metal_irqEnable_in_with_banned", func(t *testing.T) {
		testkit.CheckErrOpts(t, `package main
import std/metal
fn f() {
    metal.SpinLock[i32] lk = metal.SpinLock[i32]{}
    lk.with(p) {
        metal.irqEnable()
    }
}
fn main() i32 { return 0 }`, []testkit.Opt{testkit.Metal()}, "with")
	})

	t.Run("metal_waitForInterrupt_in_tryWith_banned", func(t *testing.T) {
		testkit.CheckErrOpts(t, `package main
import std/metal
fn f() {
    metal.SpinLock[i32] lk = metal.SpinLock[i32]{}
    lk.try with(p) {
        metal.waitForInterrupt()
    }
}
fn main() i32 { return 0 }`, []testkit.Opt{testkit.Metal()}, "with")
	})

	t.Run("metal_switchContext_in_with_banned", func(t *testing.T) {
		testkit.CheckErrOpts(t, `package main
import std/metal
fn f(metal.Context a, immut metal.Context b) {
    metal.SpinLock[i32] lk = metal.SpinLock[i32]{}
    lk.with(p) {
        metal.switchContext(a, b)
    }
}
fn main() i32 { return 0 }`, []testkit.Opt{testkit.Metal()}, "with")
	})

	t.Run("io_readStream_ok", func(t *testing.T) {
		testkit.CheckOK(t, `package main
import std/io
fn f() {
    s := io.readStream[64]()
    _ = s.isClosed()
    s.close()
}
fn main() i32 { return 0 }`)
	})

	t.Run("io_readStream_zero_fail", func(t *testing.T) {
		testkit.CheckErr(t, `package main
import std/io
fn f() {
    _ = io.readStream[0]()
}
fn main() i32 { return 0 }`, "N > 0")
	})

	t.Run("stream_wrong_arity_fail", func(t *testing.T) {
		testkit.CheckErr(t, `package main
import std/io
fn f() {
    s := io.readStream[64]()
    s.close(1)
}
fn main() i32 { return 0 }`, "expects 0 argument")
	})

	t.Run("stream_unknown_method_fail", func(t *testing.T) {
		testkit.CheckErr(t, `package main
import std/io
fn f() {
    s := io.readStream[64]()
    s.bogus()
}
fn main() i32 { return 0 }`, "no method")
	})
}

// ---------------------------------------------------------------------------
// 8. Generic type-arg deduction & unification + mutating builtin on immut
// ---------------------------------------------------------------------------

func TestExtraGenericsDeduction(t *testing.T) {
	runExtraCases(t, []vraCase{
		{
			name: "deduce_func_type_args_ok",
			src: `package main
fn id[type T](T x) T { return x }
fn main() i32 {
    return id(42)
}`,
		},
		{
			name: "deduce_conflicting_args_fail",
			src: `package main
fn same[type T](T a, T b) T { return a }
fn main() i32 {
    i32 x = 1
    i64 y = 2
    _ = same(x, y)
    return 0
}`,
			err: "deduc",
		},
		{
			name: "deduce_undeducible_fail",
			src: `package main
fn zero[type T]() T {
    T v = T{}
    return v
}
fn main() i32 {
    _ = zero()
    return 0
}`,
			err: "deduc",
		},
	})

	t.Run("vec_mutating_on_immut_fail", func(t *testing.T) {
		testkit.CheckErrOpts(t, `package main
fn f(immut vec[i32]* v) {
    v.push(1)
}
fn main() i32 { return 0 }`, []testkit.Opt{testkit.Karex()}, "immut")
	})
}

// ---------------------------------------------------------------------------
// 9. with / tryWith
// ---------------------------------------------------------------------------

func TestExtraWithAndTryWith(t *testing.T) {
	t.Run("slot_with_handle_ok", func(t *testing.T) {
		testkit.CheckOK(t, `package main
fn main() i32 {
    slot[i32] s = slot[i32]{}
    h := s.insert(7)
    s.with(h, p) {
        i32 q = p
        _ = q
    }
    return 0
}`, testkit.Karex())
	})

	t.Run("slot_tryWith_fail", func(t *testing.T) {
		testkit.CheckErrOpts(t, `package main
fn main() i32 {
    slot[i32] s = slot[i32]{}
    s.try with(p) {
        p = 8
    }
    return 0
}`, []testkit.Opt{testkit.Karex()}, "try with")
	})

	t.Run("slot_with_missing_handle_fail", func(t *testing.T) {
		testkit.CheckErrOpts(t, `package main
fn main() i32 {
    slot[i32] s = slot[i32]{}
    s.with(p) {
        p = 8
    }
    return 0
}`, []testkit.Opt{testkit.Karex()}, "slotHandle")
	})

	t.Run("with_invalid_receiver_fail", func(t *testing.T) {
		testkit.CheckErr(t, `package main
fn main() i32 {
    i32 x = 1
    x.with(p) {
        _ = p
    }
    return 0
}`, "receiver")
	})

	t.Run("with_shadowing_fail", func(t *testing.T) {
		testkit.CheckErrOpts(t, `package main
fn main() i32 {
    slot[i32] s = slot[i32]{}
    h := s.insert(1)
    p := 0
    _ = p
    s.with(h, p) {
        p = 2
    }
    return 0
}`, []testkit.Opt{testkit.Karex()}, "shadow")
	})

	t.Run("tryWith_spinlock_else_vra_join_ok", func(t *testing.T) {
		testkit.CheckOK(t, `package main
import std/metal
fn f() i8 {
    metal.SpinLock[i32] lk = metal.SpinLock[i32]{}
    i32 out = 0
    lk.try with(p) {
        out = 10
    } else {
        out = 20
    }
    return i8(out)
}
fn main() i32 { return 0 }`, testkit.Metal())
	})
}

// ---------------------------------------------------------------------------
// 10. defer
// ---------------------------------------------------------------------------

func TestExtraDefer(t *testing.T) {
	runExtraCases(t, []vraCase{
		{
			name: "defer_multiple_lifo_ok",
			src: `package main
fn f() i32 {
    i32 x = 1
    defer { x = 2 }
    defer { x = 3 }
    return x
}
fn main() i32 { return f() }`,
		},
		{
			name: "defer_vra_error_at_return_fail",
			src: `package main
fn f(i32 d) i32 {
    defer {
        _ = 10 / d
    }
    return 0
}
fn main() i32 { return 0 }`,
			err: "div",
		},
		{
			name: "defer_mutates_named_ret_violates_ensure_fail",
			src: `package main
fn f() (i32 r) {
    ensure 0 <= r <= 3
    defer {
        r = 100
    }
    r = 1
    return
}
fn main() i32 {
    [4]i32 a = [4]i32{}
    return a[f()]
}`,
			err: "ensure",
		},
		{
			name: "defer_mutates_named_ret_after_return_val_fail",
			src: `package main
fn f() (i32 r) {
    ensure 0 <= r <= 3
    defer {
        r = 100
    }
    return 1
}
fn main() i32 {
    return f()
}`,
			err: "ensure",
		},
		{
			name: "defer_mutates_named_ret_satisfies_ensure_ok",
			src: `package main
fn f() (i32 r) {
    ensure 0 <= r <= 3
    defer {
        r = 2
    }
    r = 100
    return
}
fn main() i32 {
    [4]i32 a = [4]i32{}
    return a[f()]
}`,
		},
		{
			name: "defer_break_escape_fail",
			src: `package main
fn f() {
    for i := 0; i < 3; i++ {
        defer { break }
    }
}
fn main() i32 { return 0 }`,
			err: "break",
		},
		{
			name: "defer_continue_escape_fail",
			src: `package main
fn f() {
    for i := 0; i < 3; i++ {
        defer { continue }
    }
}
fn main() i32 { return 0 }`,
			err: "continue",
		},
	})
}

// ---------------------------------------------------------------------------
// 11. Loop termination & contradiction
// ---------------------------------------------------------------------------

func TestExtraLoopTermination(t *testing.T) {
	runExtraCases(t, []vraCase{
		{
			name: "count_up_ok",
			src: `package main
fn f(i32 n) {
    require 0 <= n <= 10
    for i := 0; i < n; i++ {
    }
}
fn main() i32 { return 0 }`,
		},
		{
			name: "count_down_ok",
			src: `package main
fn f(i32 n) {
    require 0 <= n <= 10
    for i := n; i > 0; i-- {
    }
}
fn main() i32 { return 0 }`,
		},
		{
			name: "flipped_cond_ok",
			src: `package main
fn f(i32 n) {
    require 0 <= n <= 10
    for i := 0; n > i; i++ {
    }
}
fn main() i32 { return 0 }`,
		},
		{
			name: "constant_cond_fail",
			src: `package main
fn f() {
    for true {
    }
}
fn main() i32 { return 0 }`,
			err: "terminat",
		},
		{
			name: "step_zero_fail",
			src: `package main
fn f(i32 n) {
    require 0 <= n <= 10
    for i := 0; i < n; i += 0 {
    }
}
fn main() i32 { return 0 }`,
			err: "step",
		},
		{
			name: "wrong_way_inc_lt_dec_fail",
			src: `package main
fn f(i32 n) {
    require 0 <= n <= 10
    for i := 0; i < n; i-- {
    }
}
fn main() i32 { return 0 }`,
			err: "terminat",
		},
		{
			name: "wrong_way_gt_inc_fail",
			src: `package main
fn f(i32 n) {
    require 0 <= n <= 10
    for i := n; i > 0; i++ {
    }
}
fn main() i32 { return 0 }`,
			err: "terminat",
		},
		{
			name: "ne_step2_fail",
			src: `package main
fn f(i32 n) {
    require 0 <= n <= 10
    for i := 0; i != n; i += 2 {
    }
}
fn main() i32 { return 0 }`,
			err: "overflow",
		},
		{
			name: "body_resets_loop_var_fail",
			src: `package main
fn f(i32 n) {
    require 0 <= n <= 10
    for i := 0; i < n; i++ {
        i = 0
    }
}
fn main() i32 { return 0 }`,
			err: "loop variable",
		},
		{
			name: "body_mutates_bound_fail",
			src: `package main
fn f(i32 n) {
    require 0 <= n <= 10
    for i := 0; i < n; i++ {
        n += 1
    }
}
fn main() i32 { return 0 }`,
			err: "bound",
		},
		{
			name: "body_takes_addr_of_loop_var_fail",
			src: `package main
fn touch(i32* p) { p = 0 }
fn f(i32 n) {
    require 0 <= n <= 10
    for i := 0; i < n; i++ {
        touch(&i)
    }
}
fn main() i32 { return 0 }`,
			err: "address",
		},
	})
}

// ---------------------------------------------------------------------------
// 12. switch exhaustiveness & named returns
// ---------------------------------------------------------------------------

func TestExtraSwitchAndNamedReturns(t *testing.T) {
	runExtraCases(t, []vraCase{
		{
			name: "exhaustive_enum_switch_ok",
			src: `package main
enum Color { Red, Green, Blue }
fn code(Color c) i32 {
    switch c {
    case Color.Red {
        return 1
    }
    case Color.Green {
        return 2
    }
    case Color.Blue {
        return 3
    }
    }
}
fn main() i32 { return 0 }`,
		},
		{
			name: "non_exhaustive_enum_switch_fail",
			src: `package main
enum Color { Red, Green, Blue }
fn code(Color c) i32 {
    switch c {
    case Color.Red {
        return 1
    }
    case Color.Green {
        return 2
    }
    }
}
fn main() i32 { return 0 }`,
			err: "exhaustive",
		},
		{
			name: "duplicate_case_fail",
			src: `package main
fn f(i32 x) i32 {
    switch x {
    case 1 {
        return 10
    }
    case 1 {
        return 20
    }
    default {
        return 0
    }
    }
}
fn main() i32 { return 0 }`,
			err: "duplicate",
		},
		{
			name: "named_return_missing_branch_fail",
			src: `package main
fn f(bool b) (i32 r) {
    if b {
        r = 1
    }
    return
}
fn main() i32 { return 0 }`,
			err: "not assigned",
		},
	})
}

// ---------------------------------------------------------------------------
// 13. Disjoint borrow paths
// ---------------------------------------------------------------------------

func TestExtraDisjointBorrowPaths(t *testing.T) {
	runExtraCases(t, []vraCase{
		{
			name: "disjoint_const_array_indices_ok",
			src: `package main
fn touch(i32* a, i32* b) {
    _ = a
    _ = b
}
fn main() i32 {
    [4]i32 a = [4]i32{1,2,3,4}
    touch(&a[0], &a[1])
    return 0
}`,
		},
		{
			name: "disjoint_vra_proved_indices_ok",
			src: `package main
fn touch(i32* a, i32* b) {
    _ = a
    _ = b
}
fn f(i32 i, i32 j) {
    require 0 <= i < 4, 0 <= j < 4, i < j
    [4]i32 a = [4]i32{1,2,3,4}
    touch(&a[i], &a[j])
}
fn main() i32 { return 0 }`,
		},
		{
			name: "unproved_array_indices_fail",
			src: `package main
fn touch(i32* a, i32* b) {
    _ = a
    _ = b
}
fn f(i32 i, i32 j) {
    require 0 <= i < 4, 0 <= j < 4
    [4]i32 a = [4]i32{1,2,3,4}
    touch(&a[i], &a[j])
}
fn main() i32 { return 0 }`,
			err: "alias",
		},
		{
			name: "disjoint_slices_ok",
			src: `package main
fn copyPair(view[i32] a, view[i32] b) {
    _ = a
    _ = b
}
fn main() i32 {
    [4]i32 a = [4]i32{1,2,3,4}
    copyPair(a[0:2], a[2:4])
    return 0
}`,
		},
		{
			name: "overlapping_slices_fail",
			src: `package main
fn copyPair(view[i32] a, view[i32] b) {
    _ = a
    _ = b
}
fn main() i32 {
    [4]i32 a = [4]i32{1,2,3,4}
    copyPair(a[0:3], a[2:4])
    return 0
}`,
			err: "alias",
		},
		{
			name: "sibling_mut_and_read_conflict_fail",
			src: `package main
fn bump(i32* a) i32 {
    _ = a
    return 1
}
fn main() i32 {
    i32 x = 1
    x = bump(&x)
    return x
}`,
			err: "conflict",
		},
	})
}

// ---------------------------------------------------------------------------
// 14. Interfaces, globals & service access
// ---------------------------------------------------------------------------

func TestExtraInterfacesGlobalsService(t *testing.T) {
	runExtraCases(t, []vraCase{
		{
			name: "local_interface_impl_ok",
			src: `package main
interface Adder {
    fn add(i32 x) i32 immut {
        require -100 <= x <= 100
    }
}
struct MyAdd {
    i32 base: -100 <= base <= 100
    MyAdd(i32 b) {
        require -100 <= b <= 100
        this.base = b
    }
    pub fn add(i32 x) i32 immut {
        require -100 <= x <= 100
        return this.base + x
    }
}
fn run(Adder a) i32 { return a.add(5) }
fn main() i32 {
    m := MyAdd(1)
    return run(m)
}`,
		},
		{
			name: "non_struct_interface_fail",
			src: `package main
interface Adder {
    fn add(i32 x) i32 immut
}
fn run(Adder a) i32 { return a.add(5) }
fn main() i32 {
    return run(123)
}`,
			err: "interface",
		},
		{
			name: "global_secret_fail",
			src: `package main
secret i32 G = 1
fn main() i32 { return 0 }`,
			err: "secret",
		},
		{
			name: "global_non_const_fail",
			src: `package main
fn helper() i32 { return 1 }
const i32 G = helper()
fn main() i32 { return 0 }`,
			err: "const",
		},
		{
			name: "global_cyclic_fail",
			src: `package main
const i32 A = B + 1
const i32 B = A + 1
fn main() i32 { return 0 }`,
			err: "cycl",
		},
		{
			name: "service_from_non_main_fail",
			src: `package main
service fn srv() { return }
fn helper() { srv() }
fn main() i32 { return 0 }`,
			err: "service",
		},
		{
			name: "service_from_main_with_secret_local_fail",
			src: `package main
service fn srv() { return }
fn main() i32 {
    secret i32 key = 42
    _ = key
    srv()
    return 0
}`,
			err: "secret",
		},
	})

	t.Run("imported_pub_interface_ok", func(t *testing.T) {
		testkit.CheckMultiOK(t, map[string]string{
			"lib/lib.krs": `package lib
pub interface Reader {
    fn read(i32 n) i32 immut {
        require -100 <= n <= 100
    }
}
`,
			"main.krs": `package main
import "lib"
struct Mem {
    i32 val: -100 <= val <= 100
    Mem(i32 v) {
        require -100 <= v <= 100
        this.val = v
    }
    pub fn read(i32 n) i32 immut {
        require -100 <= n <= 100
        return this.val + n
    }
}
fn pull(lib.Reader r) i32 { return r.read(1) }
fn main() i32 {
    m := Mem(10)
    return pull(m)
}
`,
		})
	})
}

func TestVRAStrengthUpgrades(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "untyped_int_cast_overflow_rejected",
			src: `package main
fn main() i32 {
    i32 x = i32(10000000000)
    _ = x
    return 0
}`,
			err: "cannot be proved lossless",
		},
		{
			name: "disjunction_and_negated_conjunction_refine",
			src: `package main
fn f(i32 x) i32 {
    if x == 0 || x == 1 {
        return 10 / (x + 1)
    }
    if !(x != 2 && x != 3) {
        return 10 / x
    }
    return 0
}
fn main() i32 {
    return f(2)
}`,
		},
		{
			name: "boundary_ne_div_by_zero_proved",
			src: `package main
fn safeDiv(u32 x) u32 {
    if x == 0 {
        return 0
    } else {
        return 100 / x
    }
}
fn main() i32 {
    _ = safeDiv(5)
    return 0
}`,
		},
		{
			name: "defer_oob_rejected",
			src: `package main
fn main() i32 {
    [4]i32 arr = [4]i32{}
    defer {
        _ = arr[10]
    }
    return 0
}`,
			err: "out of bounds",
		},
		{
			name: "loop_counter_guarded_threshold_ok",
			src: `package main
fn count() i32 {
    i32 n = 0
    for i := range 0..7 {
        if 0 <= n && n < 32 {
            n = n + 1
        }
    }
    return n - 4
}
fn main() i32 {
    return count() % 2
}`,
		},
	})
}

func TestVRAAuditUpgrades(t *testing.T) {
	runVRACases(t, []vraCase{
		// 1. switch arm refinement (positive & negative)
		{
			name: "switch_case_and_default_refine_pos",
			src: `package main
fn f(i32 x) i32 {
    require 0 <= x <= 2
    switch x {
    case 0 {
        return 10 / (x + 1)
    }
    case 1, 2 {
        return 10 / x
    }
    default {
        return 0
    }
    }
}
fn g(i32 x) i32 {
    require 0 <= x <= 5
    switch x {
    case 0 {
        return 0
    }
    default {
        return 10 / x
    }
    }
}
fn main() i32 {
    _ = f(1)
    _ = g(2)
    return 0
}`,
		},
		{
			name: "switch_default_still_zero_neg",
			src: `package main
fn g(i32 x) i32 {
    require 0 <= x <= 5
    switch x {
    case 1 {
        return 1
    }
    default {
        return 10 / x
    }
    }
}
fn main() i32 { return g(0) }`,
			err: "non-zero divisor",
		},
		// 2. recordCallBounds DBM edges for math.min / math.max (positive & negative)
		{
			name: "math_min_max_dbm_pos",
			src: `package main
import std/math
fn clampIdx(immut view[i32] a, usize x) i32 {
    require a.len > 0
    m := math.min(x, a.len - 1)
    return a[m]
}
fn maxBound(i32 a, i32 b) i32 {
    require 0 <= a <= 100, 0 <= b <= 100
    m := math.max(a, b)
    ensure_helper(m, a, b)
    return m
}
fn ensure_helper(i32 m, i32 a, i32 b) {
    require m >= a, m >= b
}
fn main() i32 {
    [4]i32 arr = [4]i32{1, 2, 3, 4}
    _ = clampIdx(arr[:], 2)
    _ = maxBound(1, 2)
    return 0
}`,
		},
		{
			name: "math_min_not_ge_neg",
			src: `package main
import std/math
fn needGe(i32 m, i32 a) { require m >= a }
fn main() i32 {
    i32 a = 5
    i32 b = 1
    m := math.min(a, b)
    needGe(m, a)
    return 0
}`,
			err: "require precondition",
		},
		// 3. seedViewLenInto relational DBM edges (positive & negative)
		{
			name: "subslice_and_view_copy_dbm_pos",
			src: `package main
fn needSame(immut view[i32] a, immut view[i32] b) { require a.len == b.len }
fn needLe(immut view[i32] a, immut view[i32] b) { require a.len <= b.len }
fn test(immut view[i32] src, usize n) {
    require n <= src.len
    dup := src[:]
    needSame(dup, src)
    cp := src
    needSame(cp, src)
    pre := src[:n]
    needLe(pre, src)
    suf := src[n:]
    needLe(suf, src)
}
fn main() i32 {
    [4]i32 arr = [4]i32{1, 2, 3, 4}
    test(arr[:], 2)
    return 0
}`,
		},
		{
			name: "subslice_not_same_len_neg",
			src: `package main
fn needSame(immut view[i32] a, immut view[i32] b) { require a.len == b.len }
fn test(immut view[i32] src, i32 n) {
    require 0 <= n <= src.len
    pre := src[:n]
    needSame(pre, src)
}
fn main() i32 {
    [4]i32 arr = [4]i32{1, 2, 3, 4}
    test(arr[:], 2)
    return 0
}`,
			err: "require precondition",
		},
		// 4 & 5. additive-offset DBM in ==, both-sides, x - c >= bound, and contracts
		{
			name: "additive_offset_dbm_and_contract_pos",
			src: `package main
fn needOff4(immut view[u8] buf, usize off) {
    require off <= 1000, off + 4 <= buf.len
}
fn test(immut view[u8] buf, usize off, i32 x, i32 y) {
    require off <= 1000, 0 <= x <= 100, 0 <= y <= 100
    if off + 8 <= buf.len {
        needOff4(buf, off)
    }
    if x + 2 == y + 5 {
        checkEqDiff(x, y)
    }
    if x - 3 >= 5 {
        _ = 10 / (x - 7)
    }
}
fn checkEqDiff(i32 x, i32 y) {
    require 0 <= x <= 100, 0 <= y <= 100, x + 2 == y + 5
}
fn main() i32 {
    [16]u8 b = [16]u8{}
    test(b[:], 0, 5, 2)
    return 0
}`,
		},
		{
			name: "additive_offset_contract_too_tight_neg",
			src: `package main
fn needOff9(immut view[u8] buf, usize off) {
    require off <= 1000, off + 9 <= buf.len
}
fn test(immut view[u8] buf, usize off) {
    require off <= 1000
    if off + 8 <= buf.len {
        needOff9(buf, off)
    }
}
fn main() i32 {
    [16]u8 b = [16]u8{}
    test(b[:], 0)
    return 0
}`,
			err: "require precondition",
		},
		// 6. ShiftDBM for i++ / i-- / i += c / i -= c (positive & negative)
		{
			name: "shift_dbm_inc_dec_compound_pos",
			src: `package main
fn needLe(i32 a, i32 b) { require a <= b }
fn test(i32 i, i32 n) {
    require 0 <= i, i < n, n <= 100
    i++
    needLe(i, n)
    i--
    needLe(i, n)
}
fn testCompound(i32 i, i32 n) {
    require 0 <= i <= 100, i + 4 <= n, n <= 100
    i += 4
    needLe(i, n)
    i -= 2
    needLe(i, n)
}
fn main() i32 {
    test(0, 10)
    testCompound(0, 10)
    return 0
}`,
		},
		{
			name: "shift_dbm_inc_breaks_strict_lt_neg",
			src: `package main
fn needLt(i32 a, i32 b) { require a < b }
fn test(i32 i, i32 n) {
    require 0 <= i, i < n, n <= 100
    i++
    needLt(i, n)
}
fn main() i32 {
    test(0, 10)
    return 0
}`,
			err: "require precondition",
		},
		// 7. for i := range lo..hi DBM edges (positive & negative)
		{
			name: "for_range_dbm_pos",
			src: `package main
fn sum(immut view[i32] arr) {
    require arr.len > 0, arr.len <= 100
    i32 last = 0
    for i := range 0..arr.len - 1 {
        last = arr[i]
    }
    _ = last
}
fn main() i32 {
    [4]i32 a = [4]i32{1, 2, 3, 4}
    sum(a[:])
    return 0
}`,
		},
		{
			name: "for_range_dbm_oob_neg",
			src: `package main
fn bad(immut view[i32] arr) {
    require arr.len > 0, arr.len <= 100
    for i := range 0..arr.len {
        _ = arr[i]
    }
}
fn main() i32 {
    [4]i32 a = [4]i32{1, 2, 3, 4}
    bad(a[:])
    return 0
}`,
			err: "out of bounds",
		},
		// 8. Unary - congruence (positive & negative)
		{
			name: "unary_minus_cong_pos",
			src: `package main
fn needMod4Zero(i32 v) { require v % 4 == 0 }
fn test(i32 x) {
    require -100 <= x <= 100, x % 4 == 0
    y := -x
    needMod4Zero(y)
}
fn main() i32 {
    test(8)
    return 0
}`,
		},
		{
			name: "unary_minus_cong_neg",
			src: `package main
fn needMod4One(i32 v) { require v >= 0, v % 4 == 1 }
fn test(i32 x) {
    require 0 <= x <= 100, x % 4 == 1
    y := -x
    needMod4One(y)
}
fn main() i32 {
    test(5)
    return 0
}`,
			err: "congruence",
		},
		// 9. y = x / k DBM bound (positive & negative)
		{
			name: "div_const_dbm_pos",
			src: `package main
fn needLe(i32 a, i32 b) { require a <= b }
fn test(i32 x) {
    require 0 <= x <= 100
    y := x / 2
    needLe(y, x)
}
fn main() i32 {
    test(10)
    return 0
}`,
		},
		{
			name: "div_const_dbm_negative_x_neg",
			src: `package main
fn needLe(i32 a, i32 b) { require a <= b }
fn test(i32 x) {
    require -100 <= x <= -1
    y := x / 2
    needLe(y, x)
}
fn main() i32 {
    test(-3)
    return 0
}`,
			err: "require precondition",
		},
		// 10. Negated ChainedCmpExpr (positive & negative)
		{
			name: "negated_chained_cmp_pos",
			src: `package main
fn f(i32 x) i32 {
    require 0 <= x <= 20
    if 0 <= x < 10 {
        return 0
    }
    return 100 / x
}
fn main() i32 {
    return f(12)
}`,
		},
		{
			name: "negated_chained_cmp_neg",
			src: `package main
fn f(i32 x) i32 {
    require -5 <= x <= 20
    if 0 <= x < 10 {
        return 0
    }
    return 100 / x
}
fn main() i32 {
    return f(12)
}`,
			err: "non-zero divisor",
		},
	})
}
