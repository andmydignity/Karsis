package sema_test

import (
	"testing"

	"karsis/internal/testkit"
)

type vraCase struct {
	name string
	src  string
	err  string // empty => expect OK; non-empty => expect error containing substring
	skip string // non-empty => t.Skip with known bug description
}

func runVRACases(t *testing.T, cases []vraCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.skip != "" {
				t.Skip(tc.skip)
			}
			if tc.err == "" {
				testkit.CheckOK(t, tc.src)
			} else {
				testkit.CheckErr(t, tc.src, tc.err)
			}
		})
	}
}

func TestVRAArithmetic(t *testing.T) {
	runVRACases(t, []vraCase{
		// i8 + overflow
		{
			name: "i8_add_ok",
			src: `package main
fn addOk(i8 a, i8 b) i8 {
    require 0 <= a <= 100, 0 <= b <= 27
    return a + b
}
fn main() i32 { return 0 }`,
		},
		{
			name: "i8_add_overflow",
			src: `package main
fn addBad(i8 a, i8 b) i8 {
    require 0 <= a <= 100, 0 <= b <= 28
    return a + b
}
fn main() i32 { return 0 }`,
			err: "overflow",
		},
		// ui32 - underflow
		{
			name: "ui32_sub_guarded_ok",
			src: `package main
fn subOk(u32 a, u32 b) u32 {
    require a >= b
    return a - b
}
fn main() i32 { return 0 }`,
		},
		{
			name: "ui32_sub_unguarded_fail",
			src: `package main
fn subBad(u32 a, u32 b) u32 {
    return a - b
}
fn main() i32 { return 0 }`,
			err: "overflow",
		},
		// i16 / i32 * overflow
		{
			name: "i16_mul_guarded_ok",
			src: `package main
fn mul16Ok(i16 a, i16 b) i16 {
    require -100 <= a <= 100, -100 <= b <= 100
    return a * b
}
fn main() i32 { return 0 }`,
		},
		{
			name: "i16_mul_overflow",
			src: `package main
fn mul16Bad(i16 a, i16 b) i16 {
    require 0 <= a <= 200, 0 <= b <= 200
    return a * b
}
fn main() i32 { return 0 }`,
			err: "overflow",
		},
		{
			name: "i32_mul_overflow",
			src: `package main
fn mul32Bad(i32 a, i32 b) i32 {
    require 0 <= a <= 100000, 0 <= b <= 100000
    return a * b
}
fn main() i32 { return 0 }`,
			err: "overflow",
		},
		// unary - on i8
		{
			name: "i8_neg_guarded_ok",
			src: `package main
fn negOk(i8 x) i8 {
    require x > -128
    return -x
}
fn main() i32 { return 0 }`,
		},
		{
			name: "i8_neg_unguarded_fail",
			src: `package main
fn negBad(i8 x) i8 {
    return -x
}
fn main() i32 { return 0 }`,
			err: "overflow",
		},
		// division / modulo: div-by-zero and MIN/-1
		{
			name: "div_by_zero_fail",
			src: `package main
fn divBad(i32 a, i32 b) i32 {
    return a / b
}
fn main() i32 { return 0 }`,
			err: "non-zero divisor",
		},
		{
			name: "mod_by_zero_fail",
			src: `package main
fn modBad(i32 a, i32 b) i32 {
    return a % b
}
fn main() i32 { return 0 }`,
			err: "non-zero divisor",
		},
		{
			name: "i8_div_min_neg1_fail",
			src: `package main
fn divMinBad(i8 a, i8 b) i8 {
    require b != 0
    return a / b
}
fn main() i32 { return 0 }`,
			err: "MIN/-1",
		},
		{
			name: "i8_mod_min_neg1_fail",
			src: `package main
fn modMinBad(i8 a, i8 b) i8 {
    require b != 0
    return a % b
}
fn main() i32 { return 0 }`,
			err: "MIN/-1",
		},
		{
			name: "i8_div_guarded_ok",
			src: `package main
fn divOk(i8 a, i8 b) i8 {
    require b > 0
    return a / b
}
fn main() i32 { return 0 }`,
		},
		// casts
		{
			name: "cast_i32_to_ui8_guarded_ok",
			src: `package main
fn castOk(i32 x) u8 {
    require 0 <= x <= 255
    return u8(x)
}
fn main() i32 { return 0 }`,
		},
		{
			name: "cast_i32_to_ui8_unguarded_fail",
			src: `package main
fn castBad(i32 x) u8 {
    return u8(x)
}
fn main() i32 { return 0 }`,
			err: "lossless",
		},
		{
			name: "cast_signed_to_bitset_fail",
			src: `package main
fn bsSigned(i8 x) bitset[8] {
    require x >= 0
    return bitset[8](x)
}
fn main() i32 { return 0 }`,
			err: "unsigned",
		},
		{
			name: "cast_width_exceeding_to_bitset_fail",
			src: `package main
fn bsWide(u8 x) bitset[16] {
    return bitset[16](x)
}
fn main() i32 { return 0 }`,
			err: "bit width",
		},
		{
			name: "cast_ui8_to_bitset8_ok",
			src: `package main
fn bsOk(u8 x) bitset[8] {
    return bitset[8](x)
}
fn main() i32 { return 0 }`,
		},
	})
}

func TestVRABoundsAndSlices(t *testing.T) {
	runVRACases(t, []vraCase{
		// array indexing
		{
			name: "array_index_ok",
			src: `package main
fn getOk([4]i32 a, i32 i) i32 {
    require 0 <= i < 4
    return a[i]
}
fn main() i32 { return 0 }`,
		},
		{
			name: "array_index_eq_len_fail",
			src: `package main
fn getBad([4]i32 a, i32 i) i32 {
    require 0 <= i <= 4
    return a[i]
}
fn main() i32 { return 0 }`,
			err: "out of bounds",
		},
		{
			name: "array_index_signed_neg_fail",
			src: `package main
fn getNeg([4]i32 a, i32 i) i32 {
    require i < 4
    return a[i]
}
fn main() i32 { return 0 }`,
			err: "negative",
		},
		// view indexing
		{
			name: "view_index_ok",
			src: `package main
fn vgetOk(immut view[u8] v, usize i) u8 {
    require i < v.len
    return v[i]
}
fn main() i32 { return 0 }`,
		},
		{
			name: "view_index_unguarded_fail",
			src: `package main
fn vgetBad(immut view[u8] v, usize i) u8 {
    return v[i]
}
fn main() i32 { return 0 }`,
			err: "bounds",
		},
		// slices
		{
			name: "slice_ok",
			src: `package main
fn slOk(immut view[u8] v, usize lo, usize hi) {
    require lo <= hi, hi <= v.len
    immut view[u8] s = v[lo:hi]
    _ = s
}
fn main() i32 { return 0 }`,
		},
		{
			name: "slice_missing_lo_le_hi_fail",
			src: `package main
fn slBad(immut view[u8] v, usize lo, usize hi) {
    require lo <= v.len, hi <= v.len
    immut view[u8] s = v[lo:hi]
    _ = s
}
fn main() i32 { return 0 }`,
			err: "lower bound",
		},
		{
			name: "slice_len_minus_1_ok",
			src: `package main
fn trimOk(immut view[u8] body) {
    require body.len > 0
    immut view[u8] s = body[0:body.len-1]
    _ = s
}
fn main() i32 { return 0 }`,
		},
		{
			name: "slice_len_minus_1_unguarded_fail",
			src: `package main
fn trimBad(immut view[u8] body) {
    immut view[u8] s = body[0:body.len-1]
    _ = s
}
fn main() i32 { return 0 }`,
			err: "overflow",
		},
		// additive offsets
		{
			name: "additive_offset_ok",
			src: `package main
fn offOk(immut view[u8] buf, usize off) u8 {
    require off <= 1000, off + 3 < buf.len
    return buf[off + 3]
}
fn main() i32 { return 0 }`,
		},
		{
			name: "additive_offset_if_guard_ok",
			src: `package main
fn offIfOk(immut view[u8] buf, usize off) u8 {
    if off <= 1000 {
        if off + 3 < buf.len {
            return buf[off + 3]
        }
    }
    return 0
}
fn main() i32 { return 0 }`,
		},
		{
			name: "additive_offset_short_fail",
			src: `package main
fn offBad(immut view[u8] buf, usize off) u8 {
    require off <= 1000, off + 2 < buf.len
    return buf[off + 3]
}
fn main() i32 { return 0 }`,
			err: "bounds",
		},
		// bitset[N] shift bounds
		{
			name: "bitset_shift_ok",
			src: `package main
fn shOk(bitset[8] b, u8 k) bitset[8] {
    require k < 8
    return b << k
}
fn main() i32 { return 0 }`,
		},
		{
			name: "bitset_shift_eq_n_fail",
			src: `package main
fn shEqBad(bitset[8] b, u8 k) bitset[8] {
    require k == 8
    return b << k
}
fn main() i32 { return 0 }`,
			err: "shift",
		},
		{
			name: "bitset_shift_unguarded_fail",
			src: `package main
fn shBad(bitset[8] b, u8 k) bitset[8] {
    return b << k
}
fn main() i32 { return 0 }`,
			err: "shift",
		},
	})
}

func TestVRADBMFloatIsolationAndNegatedArrayCmp(t *testing.T) {
	runVRACases(t, []vraCase{
		// DBM transitivity
		{
			name: "dbm_transitivity_ok",
			src: `package main
fn transOk(immut view[i32] arr, usize i, usize j, usize n) i32 {
    require i < j, j < n, n <= arr.len
    i32 a = arr[i]
    i32 b = arr[j]
    _ = a
    return b
}
fn main() i32 { return 0 }`,
		},
		// DBM invalidation on mutation of j
		{
			name: "dbm_invalidation_on_mutation_fail",
			src: `package main
fn mutBad(immut view[i32] arr, usize i, usize j, usize n) i32 {
    require i < j, j < n, n <= arr.len
    j = n
    return arr[j]
}
fn main() i32 { return 0 }`,
			err: "bounds",
		},
		// Sub-alias rem := n - i
		{
			name: "dbm_sub_alias_ok",
			src: `package main
fn subAliasOk(usize i, usize n) usize {
    require i <= n
    usize rem = n - i
    if rem > 0 {
        return rem - 1
    }
    return 0
}
fn main() i32 { return 0 }`,
		},
		// Float-vs-int DBM isolation
		{
			name: "float_dbm_isolation_must_not_prove_int_sub",
			src: `package main
fn floatIsoBad(u32 a, u32 b) u32 {
    if f64(a) <= f64(b) {
        return b - a
    }
    return 0
}
fn main() i32 { return 0 }`,
			err: "overflow",
		},
		// Negated element-wise array comparison
		{
			name: "negated_array_cmp_must_not_prove_elem_ge",
			src: `package main
fn arrCmpBad([2]i32 arr) {
    if arr < 10 {
        return
    } else {
        i32 x = arr[0]
        if x < 10 {
            i32 bad = 1 / (x - x)
            _ = bad
        }
    }
}
fn main() i32 { return 0 }`,
			err: "non-zero divisor",
		},
	})
}

func TestVRACongruence(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "cong_4_implies_2_ok",
			src: `package main
fn aligned(u32 x) (u32 r) {
    require x % 4 == 0
    ensure r % 2 == 0
    return x
}
fn main() i32 { return 0 }`,
		},
		{
			name: "cong_4_eq_4_unsat_fail",
			src: `package main
fn badMod(u32 x) u32 {
    require x % 4 == 4
    return x
}
fn main() i32 {
    _ = badMod(4)
    return 0
}`,
			err: "congruence",
		},
		{
			name: "cong_4_eq_1_implies_ne_0_ok",
			src: `package main
fn oddish(u32 x) (u32 r) {
    require x % 4 == 1
    ensure r % 4 != 0
    return x
}
fn main() i32 { return 0 }`,
		},
	})
}

func TestVRANullableAndGuardedNIL(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "nil_guard_return_narrow_ok",
			src: `package main
fn getOrZero(i32? p) i32 {
    if p == nil {
        return 0
    }
    return i32(p)
}
fn main() i32 { return 0 }`,
		},
		{
			name: "nullable_view_prohibited_fail",
			src: `package main
fn badNullableView(immut view[u8]? p) u8 {
    return 0
}
fn main() i32 { return 0 }`,
			err: "second-class",
		},
		{
			name: "canonical_guarded_nil_ok",
			src: `package main
struct Box { usize len }
fn acceptOpt(Box? p) {
    require p == nil || p.len > 0
    if p != nil {
        usize x = p.len - 1
        _ = x
    }
}
fn main() i32 { return 0 }`,
		},
		{
			name: "conjunction_of_two_guarded_nil_ok",
			src: `package main
struct Box { usize len }
fn acceptTwo(Box? a, Box? b) {
    require a == nil || a.len > 0, b == nil || b.len > 0
    if a != nil && b != nil {
        usize x = a.len - 1
        usize y = b.len - 1
        _ = x
        _ = y
    }
}
fn main() i32 { return 0 }`,
		},
		{
			name: "reversed_guarded_nil_fail",
			src: `package main
struct Box { i32 len }
fn revBad(Box? p) {
    require p.len > 0 || p == nil
}
fn main() i32 { return 0 }`,
			err: "||",
		},
		{
			name: "general_or_fail",
			src: `package main
fn genOrBad(i32 a, i32 b) {
    require a > 0 || b > 0
}
fn main() i32 { return 0 }`,
			err: "||",
		},
		{
			name: "nested_or_fail",
			src: `package main
struct Box { i32 len }
fn nestOrBad(Box? p) {
    require p == nil || (p.len == 0 || p.len == 1)
}
fn main() i32 { return 0 }`,
			err: "||",
		},
	})
}

func TestVRAMidpointAndLoops(t *testing.T) {
	runVRACases(t, []vraCase{
		// midpoint overflow-safe binary search
		{
			name: "midpoint_safe_ok",
			src: `package main
fn bsearch(immut view[i32] a, i32 target) usize? {
    if a.len == 0 {
        return nil
    }
    usize lo = 0
    usize hi = a.len
    for lo < hi {
        usize mid = lo + (hi - lo) / 2
        i32 val = a[mid]
        if val == target {
            return mid
        } else if val < target {
            lo = mid + 1
        } else {
            hi = mid
        }
    }
    return nil
}
fn main() i32 { return 0 }`,
		},
		{
			name: "midpoint_unsafe_overflow_fail",
			src: `package main
fn midBad(usize lo, usize hi) usize {
    require lo <= hi
    return (lo + hi) / 2
}
fn main() i32 { return 0 }`,
			err: "overflow",
		},
		// monotonic loop ok
		{
			name: "monotonic_loop_ok",
			src: `package main
fn sumArr(immut view[i32] a) i32 {
    usize i = 0
    i32 acc = 0
    for i < a.len {
        i = i + 1
    }
    return acc
}
fn main() i32 { return 0 }`,
		},
		// non-monotonic / invalid loop forms
		{
			name: "loop_self_assign_fail",
			src: `package main
fn badSelf() {
    usize i = 0
    for i < 10 {
        i = i
    }
}
fn main() i32 { return 0 }`,
			err: "loop",
		},
		{
			name: "loop_reset_zero_fail",
			src: `package main
fn badReset() {
    usize i = 0
    for i < 10 {
        i = 0
    }
}
fn main() i32 { return 0 }`,
			err: "loop",
		},
		{
			name: "loop_reversed_step_fail",
			src: `package main
fn badRev() {
    i32 i = 0
    for i < 10 {
        i = i - 1
    }
}
fn main() i32 { return 0 }`,
			err: "loop",
		},
		{
			name: "loop_addr_taken_var_fail",
			src: `package main
fn touch(i32* p) {
    _ = p
}
fn badAddr() {
    i32 i = 0
    for i < 10 {
        touch(&i)
        i = i + 1
    }
}
fn main() i32 { return 0 }`,
			err: "overflow",
		},
		// loop widening soundness: adding unboundedly in a loop overflows i8
		{
			name: "loop_widening_i8_overflow_fail",
			src: `package main
fn widenBad() i8 {
    i8 acc = 0
    usize i = 0
    for i < 1000 {
        acc = acc + 1
        i = i + 1
    }
    return acc
}
fn main() i32 { return 0 }`,
			err: "overflow",
		},
		// typed for range
		{
			name: "for_range_size_t_ok",
			src: `package main
fn rangeOk() {
    [8]i32 arr = [8]i32{}
    for usize i := range 0..7 {
        arr[i] = 1
    }
}
fn main() i32 { return 0 }`,
		},
		{
			name: "for_range_ui8_overflow_fail",
			src: `package main
fn rangeBad() {
    for u8 x := range 0..300 {
        _ = x
    }
}
fn main() i32 { return 0 }`,
			err: "overflow",
		},
	})
}

func TestVRAContractsPurityInvariantsAndInferredRet(t *testing.T) {
	runVRACases(t, []vraCase{
		// require/ensure pass & fail
		{
			name: "contract_ok",
			src: `package main
fn inc(i32 x) (i32 r) {
    require 0 <= x < 100
    ensure 1 <= r <= 100
    return x + 1
}
fn main() i32 { return 0 }`,
		},
		{
			name: "contract_ensure_fail",
			src: `package main
fn incBad(i32 x) (i32 r) {
    require 0 <= x < 100
    ensure r >= 2
    return x + 1
}
fn main() i32 { return 0 }`,
			err: "ensure",
		},
		{
			name: "contract_caller_require_fail",
			src: `package main
fn needPos(i32 x) i32 {
    require x > 0
    return x
}
fn main() i32 {
    _ = needPos(0)
    return 0
}`,
			err: "require",
		},
		// const require over unbounded Z
		{
			name: "const_require_unbounded_z_ok",
			src: `package main
const i8 A = 100
const i8 B = 100
const require A + B == 200
fn main() i32 { return 0 }`,
		},
		// purity rejections
		{
			name: "purity_call_in_contract_fail",
			src: `package main
fn helper() i32 { return 1 }
fn f(i32 x) {
    require x > helper()
}
fn main() i32 { return 0 }`,
			err: "calls are prohibited",
		},
		{
			name: "purity_float_in_contract_fail",
			src: `package main
fn f(f64 x) {
    require x > 0.0
}
fn main() i32 { return 0 }`,
			err: "floating-point",
		},
		{
			name: "purity_secret_in_contract_fail",
			src: `package main
fn f(secret u32 s) {
    require s > 0
}
fn main() i32 { return 0 }`,
			err: "secret",
		},
		{
			name: "purity_declassify_in_contract_fail",
			src: `package main
fn f(secret u32 s) {
    require declassify(s) > 0
}
fn main() i32 { return 0 }`,
			err: "declassify",
		},
		{
			name: "purity_ptr_deref_in_contract_fail",
			src: `package main
fn f(i32* p) {
    require p != nil && p[0] > 0
}
fn main() i32 { return 0 }`,
			err: "prohibited",
		},
		// zero-init violating private field invariant
		{
			name: "zero_init_violates_private_field_invariant_fail",
			src: `package main
struct Pos {
    i32 x: x > 0
}
fn main() i32 {
    Pos p = Pos{}
    _ = p
    return 0
}`,
			err: "invariant",
		},
		// empty enum init without 0 enumerator
		{
			name: "empty_enum_init_no_zero_fail",
			src: `package main
enum Status {
    OK = 1,
    ERR = 2,
}
fn main() i32 {
    Status s = Status{}
    _ = s
    return 0
}`,
			err: "0",
		},
		// InferredRet: private helper vs public function without ensure
		{
			name: "inferred_ret_private_helper_ok",
			src: `package main
fn privHelper() i32 {
    return 10
}
fn main() i32 {
    i32 v = privHelper()
    u8 b = u8(v)
    _ = b
    return 0
}`,
		},
		{
			name: "inferred_ret_public_no_ensure_must_not_leak_fail",
			src: `package main
pub fn pubHelper() i32 {
    return 10
}
fn main() i32 {
    i32 v = pubHelper()
    u8 b = u8(v)
    _ = b
    return 0
}`,
			err: "lossless",
		},
	})
}

func TestVRAStdlibPreconditions(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "time_from_unguarded_fail",
			src: `package main
import std/time
fn f(u64 val) {
    _ = time.from[time.SEC](val)
}
fn main() i32 { return 0 }`,
			err: "time.from",
		},
		{
			name: "io_parseStream_non_scalar_fail",
			src: `package main
import std/io
struct Pair { i32 a; i32 b }
fn f(stream[u8, 1] s) {
    _ = io.parseStream[Pair, 4](s, '\n')
}
fn main() i32 { return 0 }`,
			err: "scalar",
		},
		{
			name: "ct_trunc_wider_dst_fail",
			src: `package main
import std/ct
fn f(secret u32 s) secret u64 {
    return ct.trunc[u64](s)
}
fn main() i32 { return 0 }`,
			err: "ct.trunc",
		},
	})
}
