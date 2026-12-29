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
i8 addOk(i8 a, i8 b) {
    require: 0 <= a <= 100, 0 <= b <= 27
    return a + b
}
int main() { return 0 }`,
		},
		{
			name: "i8_add_overflow",
			src: `package main
i8 addBad(i8 a, i8 b) {
    require: 0 <= a <= 100, 0 <= b <= 28
    return a + b
}
int main() { return 0 }`,
			err: "overflow",
		},
		// ui32 - underflow
		{
			name: "ui32_sub_guarded_ok",
			src: `package main
ui32 subOk(ui32 a, ui32 b) {
    require: a >= b
    return a - b
}
int main() { return 0 }`,
		},
		{
			name: "ui32_sub_unguarded_fail",
			src: `package main
ui32 subBad(ui32 a, ui32 b) {
    return a - b
}
int main() { return 0 }`,
			err: "overflow",
		},
		// i16 / i32 * overflow
		{
			name: "i16_mul_guarded_ok",
			src: `package main
i16 mul16Ok(i16 a, i16 b) {
    require: -100 <= a <= 100, -100 <= b <= 100
    return a * b
}
int main() { return 0 }`,
		},
		{
			name: "i16_mul_overflow",
			src: `package main
i16 mul16Bad(i16 a, i16 b) {
    require: 0 <= a <= 200, 0 <= b <= 200
    return a * b
}
int main() { return 0 }`,
			err: "overflow",
		},
		{
			name: "i32_mul_overflow",
			src: `package main
i32 mul32Bad(i32 a, i32 b) {
    require: 0 <= a <= 100000, 0 <= b <= 100000
    return a * b
}
int main() { return 0 }`,
			err: "overflow",
		},
		// unary - on i8
		{
			name: "i8_neg_guarded_ok",
			src: `package main
i8 negOk(i8 x) {
    require: x > -128
    return -x
}
int main() { return 0 }`,
		},
		{
			name: "i8_neg_unguarded_fail",
			src: `package main
i8 negBad(i8 x) {
    return -x
}
int main() { return 0 }`,
			err: "overflow",
		},
		// division / modulo: div-by-zero and MIN/-1
		{
			name: "div_by_zero_fail",
			src: `package main
i32 divBad(i32 a, i32 b) {
    return a / b
}
int main() { return 0 }`,
			err: "non-zero divisor",
		},
		{
			name: "mod_by_zero_fail",
			src: `package main
i32 modBad(i32 a, i32 b) {
    return a % b
}
int main() { return 0 }`,
			err: "non-zero divisor",
		},
		{
			name: "i8_div_min_neg1_fail",
			src: `package main
i8 divMinBad(i8 a, i8 b) {
    require: b != 0
    return a / b
}
int main() { return 0 }`,
			err: "MIN/-1",
		},
		{
			name: "i8_mod_min_neg1_fail",
			src: `package main
i8 modMinBad(i8 a, i8 b) {
    require: b != 0
    return a % b
}
int main() { return 0 }`,
			err: "MIN/-1",
		},
		{
			name: "i8_div_guarded_ok",
			src: `package main
i8 divOk(i8 a, i8 b) {
    require: b > 0
    return a / b
}
int main() { return 0 }`,
		},
		// casts
		{
			name: "cast_i32_to_ui8_guarded_ok",
			src: `package main
ui8 castOk(i32 x) {
    require: 0 <= x <= 255
    return ui8(x)
}
int main() { return 0 }`,
		},
		{
			name: "cast_i32_to_ui8_unguarded_fail",
			src: `package main
ui8 castBad(i32 x) {
    return ui8(x)
}
int main() { return 0 }`,
			err: "lossless",
		},
		{
			name: "cast_signed_to_bitset_fail",
			src: `package main
bitset[8] bsSigned(i8 x) {
    require: x >= 0
    return bitset[8](x)
}
int main() { return 0 }`,
			err: "unsigned",
		},
		{
			name: "cast_width_exceeding_to_bitset_fail",
			src: `package main
bitset[16] bsWide(ui8 x) {
    return bitset[16](x)
}
int main() { return 0 }`,
			err: "bit width",
		},
		{
			name: "cast_ui8_to_bitset8_ok",
			src: `package main
bitset[8] bsOk(ui8 x) {
    return bitset[8](x)
}
int main() { return 0 }`,
		},
	})
}

func TestVRABoundsAndSlices(t *testing.T) {
	runVRACases(t, []vraCase{
		// array indexing
		{
			name: "array_index_ok",
			src: `package main
i32 getOk([4]i32 a, i32 i) {
    require: 0 <= i < 4
    return a[i]
}
int main() { return 0 }`,
		},
		{
			name: "array_index_eq_len_fail",
			src: `package main
i32 getBad([4]i32 a, i32 i) {
    require: 0 <= i <= 4
    return a[i]
}
int main() { return 0 }`,
			err: "out of bounds",
		},
		{
			name: "array_index_signed_neg_fail",
			src: `package main
i32 getNeg([4]i32 a, i32 i) {
    require: i < 4
    return a[i]
}
int main() { return 0 }`,
			err: "negative",
		},
		// view indexing
		{
			name: "view_index_ok",
			src: `package main
ui8 vgetOk(immut view[ui8] v, size_t i) {
    require: i < v.len
    return v[i]
}
int main() { return 0 }`,
		},
		{
			name: "view_index_unguarded_fail",
			src: `package main
ui8 vgetBad(immut view[ui8] v, size_t i) {
    return v[i]
}
int main() { return 0 }`,
			err: "bounds",
		},
		// slices
		{
			name: "slice_ok",
			src: `package main
void slOk(immut view[ui8] v, size_t lo, size_t hi) {
    require: lo <= hi, hi <= v.len
    immut view[ui8] s = v[lo:hi]
    _ = s
}
int main() { return 0 }`,
		},
		{
			name: "slice_missing_lo_le_hi_fail",
			src: `package main
void slBad(immut view[ui8] v, size_t lo, size_t hi) {
    require: lo <= v.len, hi <= v.len
    immut view[ui8] s = v[lo:hi]
    _ = s
}
int main() { return 0 }`,
			err: "lower bound",
		},
		{
			name: "slice_len_minus_1_ok",
			src: `package main
void trimOk(immut view[ui8] body) {
    require: body.len > 0
    immut view[ui8] s = body[0:body.len-1]
    _ = s
}
int main() { return 0 }`,
		},
		{
			name: "slice_len_minus_1_unguarded_fail",
			src: `package main
void trimBad(immut view[ui8] body) {
    immut view[ui8] s = body[0:body.len-1]
    _ = s
}
int main() { return 0 }`,
			err: "overflow",
		},
		// additive offsets
		{
			name: "additive_offset_ok",
			src: `package main
ui8 offOk(immut view[ui8] buf, size_t off) {
    require: off <= 1000, off + 3 < buf.len
    return buf[off + 3]
}
int main() { return 0 }`,
		},
		{
			name: "additive_offset_if_guard_ok",
			src: `package main
ui8 offIfOk(immut view[ui8] buf, size_t off) {
    if off <= 1000 {
        if off + 3 < buf.len {
            return buf[off + 3]
        }
    }
    return 0
}
int main() { return 0 }`,
		},
		{
			name: "additive_offset_short_fail",
			src: `package main
ui8 offBad(immut view[ui8] buf, size_t off) {
    require: off <= 1000, off + 2 < buf.len
    return buf[off + 3]
}
int main() { return 0 }`,
			err: "bounds",
		},
		// bitset[N] shift bounds
		{
			name: "bitset_shift_ok",
			src: `package main
bitset[8] shOk(bitset[8] b, ui8 k) {
    require: k < 8
    return b << k
}
int main() { return 0 }`,
		},
		{
			name: "bitset_shift_eq_n_fail",
			src: `package main
bitset[8] shEqBad(bitset[8] b, ui8 k) {
    require: k == 8
    return b << k
}
int main() { return 0 }`,
			err: "shift",
		},
		{
			name: "bitset_shift_unguarded_fail",
			src: `package main
bitset[8] shBad(bitset[8] b, ui8 k) {
    return b << k
}
int main() { return 0 }`,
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
i32 transOk(immut view[i32] arr, size_t i, size_t j, size_t n) {
    require: i < j, j < n, n <= arr.len
    i32 a = arr[i]
    i32 b = arr[j]
    _ = a
    return b
}
int main() { return 0 }`,
		},
		// DBM invalidation on mutation of j
		{
			name: "dbm_invalidation_on_mutation_fail",
			src: `package main
i32 mutBad(immut view[i32] arr, size_t i, size_t j, size_t n) {
    require: i < j, j < n, n <= arr.len
    j = n
    return arr[j]
}
int main() { return 0 }`,
			err: "bounds",
		},
		// Sub-alias rem := n - i
		{
			name: "dbm_sub_alias_ok",
			src: `package main
size_t subAliasOk(size_t i, size_t n) {
    require: i <= n
    size_t rem = n - i
    if rem > 0 {
        return rem - 1
    }
    return 0
}
int main() { return 0 }`,
		},
		// Float-vs-int DBM isolation
		{
			name: "float_dbm_isolation_must_not_prove_int_sub",
			src: `package main
ui32 floatIsoBad(ui32 a, ui32 b) {
    if double(a) <= double(b) {
        return b - a
    }
    return 0
}
int main() { return 0 }`,
			err: "overflow",
		},
		// Negated element-wise array comparison
		{
			name: "negated_array_cmp_must_not_prove_elem_ge",
			src: `package main
void arrCmpBad([2]i32 arr) {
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
int main() { return 0 }`,
			err: "non-zero divisor",
		},
	})
}

func TestVRACongruence(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "cong_4_implies_2_ok",
			src: `package main
(ui32 r) aligned(ui32 x) {
    require: x % 4 == 0
    ensure: r % 2 == 0
    return x
}
int main() { return 0 }`,
		},
		{
			name: "cong_4_eq_4_unsat_fail",
			src: `package main
ui32 badMod(ui32 x) {
    require: x % 4 == 4
    return x
}
int main() {
    _ = badMod(4)
    return 0
}`,
			err: "congruence",
		},
		{
			name: "cong_4_eq_1_implies_ne_0_ok",
			src: `package main
(ui32 r) oddish(ui32 x) {
    require: x % 4 == 1
    ensure: r % 4 != 0
    return x
}
int main() { return 0 }`,
		},
	})
}

func TestVRANullableAndGuardedNIL(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "nil_guard_return_narrow_ok",
			src: `package main
i32 getOrZero(i32? p) {
    if p == NIL {
        return 0
    }
    return i32(p)
}
int main() { return 0 }`,
		},
		{
			name: "nullable_view_prohibited_fail",
			src: `package main
ui8 badNullableView(immut view[ui8]? p) {
    return 0
}
int main() { return 0 }`,
			err: "second-class",
		},
		{
			name: "canonical_guarded_nil_ok",
			src: `package main
struct Box { size_t len }
void acceptOpt(Box? p) {
    require: p == NIL || p.len > 0
    if p != NIL {
        size_t x = p.len - 1
        _ = x
    }
}
int main() { return 0 }`,
		},
		{
			name: "conjunction_of_two_guarded_nil_ok",
			src: `package main
struct Box { size_t len }
void acceptTwo(Box? a, Box? b) {
    require: a == NIL || a.len > 0, b == NIL || b.len > 0
    if a != NIL && b != NIL {
        size_t x = a.len - 1
        size_t y = b.len - 1
        _ = x
        _ = y
    }
}
int main() { return 0 }`,
		},
		{
			name: "reversed_guarded_nil_fail",
			src: `package main
struct Box { i32 len }
void revBad(Box? p) {
    require: p.len > 0 || p == NIL
}
int main() { return 0 }`,
			err: "||",
		},
		{
			name: "general_or_fail",
			src: `package main
void genOrBad(i32 a, i32 b) {
    require: a > 0 || b > 0
}
int main() { return 0 }`,
			err: "||",
		},
		{
			name: "nested_or_fail",
			src: `package main
struct Box { i32 len }
void nestOrBad(Box? p) {
    require: p == NIL || (p.len == 0 || p.len == 1)
}
int main() { return 0 }`,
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
size_t? bsearch(immut view[i32] a, i32 target) {
    if a.len == 0 {
        return NIL
    }
    size_t lo = 0
    size_t hi = a.len
    for lo < hi {
        size_t mid = lo + (hi - lo) / 2
        i32 val = a[mid]
        if val == target {
            return mid
        } else if val < target {
            lo = mid + 1
        } else {
            hi = mid
        }
    }
    return NIL
}
int main() { return 0 }`,
		},
		{
			name: "midpoint_unsafe_overflow_fail",
			src: `package main
size_t midBad(size_t lo, size_t hi) {
    require: lo <= hi
    return (lo + hi) / 2
}
int main() { return 0 }`,
			err: "overflow",
		},
		// monotonic loop ok
		{
			name: "monotonic_loop_ok",
			src: `package main
i32 sumArr(immut view[i32] a) {
    size_t i = 0
    i32 acc = 0
    for i < a.len {
        i = i + 1
    }
    return acc
}
int main() { return 0 }`,
		},
		// non-monotonic / invalid loop forms
		{
			name: "loop_self_assign_fail",
			src: `package main
void badSelf() {
    size_t i = 0
    for i < 10 {
        i = i
    }
}
int main() { return 0 }`,
			err: "loop",
		},
		{
			name: "loop_reset_zero_fail",
			src: `package main
void badReset() {
    size_t i = 0
    for i < 10 {
        i = 0
    }
}
int main() { return 0 }`,
			err: "loop",
		},
		{
			name: "loop_reversed_step_fail",
			src: `package main
void badRev() {
    i32 i = 0
    for i < 10 {
        i = i - 1
    }
}
int main() { return 0 }`,
			err: "loop",
		},
		{
			name: "loop_addr_taken_var_fail",
			src: `package main
void touch(i32* p) {
    _ = p
}
void badAddr() {
    i32 i = 0
    for i < 10 {
        touch(&i)
        i = i + 1
    }
}
int main() { return 0 }`,
			err: "overflow",
		},
		// loop widening soundness: adding unboundedly in a loop overflows i8
		{
			name: "loop_widening_i8_overflow_fail",
			src: `package main
i8 widenBad() {
    i8 acc = 0
    size_t i = 0
    for i < 1000 {
        acc = acc + 1
        i = i + 1
    }
    return acc
}
int main() { return 0 }`,
			err: "overflow",
		},
		// typed for range
		{
			name: "for_range_size_t_ok",
			src: `package main
void rangeOk() {
    [8]i32 arr = [8]i32{}
    for size_t i := range 0..7 {
        arr[i] = 1
    }
}
int main() { return 0 }`,
		},
		{
			name: "for_range_ui8_overflow_fail",
			src: `package main
void rangeBad() {
    for ui8 x := range 0..300 {
        _ = x
    }
}
int main() { return 0 }`,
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
(i32 r) inc(i32 x) {
    require: 0 <= x < 100
    ensure: 1 <= r <= 100
    return x + 1
}
int main() { return 0 }`,
		},
		{
			name: "contract_ensure_fail",
			src: `package main
(i32 r) incBad(i32 x) {
    require: 0 <= x < 100
    ensure: r >= 2
    return x + 1
}
int main() { return 0 }`,
			err: "ensure",
		},
		{
			name: "contract_caller_require_fail",
			src: `package main
i32 needPos(i32 x) {
    require: x > 0
    return x
}
int main() {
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
const require: A + B == 200
int main() { return 0 }`,
		},
		// purity rejections
		{
			name: "purity_call_in_contract_fail",
			src: `package main
i32 helper() { return 1 }
void f(i32 x) {
    require: x > helper()
}
int main() { return 0 }`,
			err: "calls are prohibited",
		},
		{
			name: "purity_float_in_contract_fail",
			src: `package main
void f(double x) {
    require: x > 0.0
}
int main() { return 0 }`,
			err: "floating-point",
		},
		{
			name: "purity_secret_in_contract_fail",
			src: `package main
void f(secret ui32 s) {
    require: s > 0
}
int main() { return 0 }`,
			err: "secret",
		},
		{
			name: "purity_declassify_in_contract_fail",
			src: `package main
void f(secret ui32 s) {
    require: declassify(s) > 0
}
int main() { return 0 }`,
			err: "declassify",
		},
		{
			name: "purity_ptr_deref_in_contract_fail",
			src: `package main
void f(i32* p) {
    require: p != NIL && p[0] > 0
}
int main() { return 0 }`,
			err: "prohibited",
		},
		// zero-init violating private field invariant
		{
			name: "zero_init_violates_private_field_invariant_fail",
			src: `package main
struct Pos {
private:
    i32 x: x > 0
}
int main() {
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
int main() {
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
i32 privHelper() {
    return 10
}
int main() {
    i32 v = privHelper()
    ui8 b = ui8(v)
    _ = b
    return 0
}`,
		},
		{
			name: "inferred_ret_public_no_ensure_must_not_leak_fail",
			src: `package main
public i32 pubHelper() {
    return 10
}
int main() {
    i32 v = pubHelper()
    ui8 b = ui8(v)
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
import time
void f(ui64 val) {
    _ = time.from[time.SEC](val)
}
int main() { return 0 }`,
			err: "time.from",
		},
		{
			name: "io_parseStream_non_scalar_fail",
			src: `package main
import io
struct Pair { i32 a; i32 b }
void f(stream[ui8, 1] s) {
    _ = io.parseStream[Pair, 4](s, '\n')
}
int main() { return 0 }`,
			err: "scalar",
		},
		{
			name: "ct_trunc_wider_dst_fail",
			src: `package main
import ct
secret ui64 f(secret ui32 s) {
    return ct.trunc[ui64](s)
}
int main() { return 0 }`,
			err: "ct.trunc",
		},
	})
}
