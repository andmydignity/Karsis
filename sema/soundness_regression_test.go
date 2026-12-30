package sema_test

import (
	"testing"

	"karsis/internal/testkit"
)

// Bug 1: Secret non-interference bypass on ordered comparisons of *secret T and [N]secret T.
func TestSoundnessSecretOrderedCompare(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "ptr_secret_lt_branch_err",
			src: `package main
fn leak(*secret u32 p, u32 pub) bool {
    if p < pub {
        return true
    }
    return false
}
fn main() i32 { return 0 }`,
			err: "secret",
		},
		{
			name: "array_secret_lt_assign_public_err",
			src: `package main
fn leak([4]secret u32 a, u32 pub) bool {
    b := a < pub
    return b
}
fn main() i32 { return 0 }`,
			err: "secret",
		},
		{
			name: "ptr_secret_le_assign_public_err",
			src: `package main
fn leak(*secret u32 p, u32 pub) bool {
    bool b = p <= pub
    return b
}
fn main() i32 { return 0 }`,
			err: "secret",
		},
	})
}

// Bug 2: tiled, vec, and slot element pointer and view escapes.
func TestSoundnessContainerElemEscape(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "tiled_nested_index_addr_err",
			src: `package main
struct Pair { [4]i32 data }
fn use(tiled [4]Pair arr) {
    p := &arr[0].data[1]
    _ = p
}
fn main() i32 { return 0 }`,
			err: "cannot take address",
		},
		{
			name: "tiled_slice_err",
			src: `package main
struct Pair { [4]i32 data }
fn use(tiled [4]Pair arr) {
    view[i32] v = arr[0].data[0:2]
    _ = v
}
fn main() i32 { return 0 }`,
			err: "cannot slice",
		},
		{
			name: "vec_nested_index_addr_err",
			src: `package main
struct Pair { [4]i32 data }
fn use(vec[Pair] v) {
    p := &v[0].data[1]
    _ = p
}
fn main() i32 { return 0 }`,
			err: "cannot take address",
		},
	})
}

// Bug 3: Infinite loops passing termination checking (bodyHasValidProgress).
func TestSoundnessBodyHasValidProgress(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "non_const_plus_eq_err",
			src: `package main
fn f(i32 n, i32 d) {
    i32 i = 0
    for i < n {
        i += d
    }
}
fn main() i32 { return 0 }`,
			err: "cannot prove loop termination",
		},
		{
			name: "break_inside_switch_err",
			src: `package main
fn f(i32 n, i32 x) {
    i32 i = 0
    for i < n {
        switch x {
        case 1 {
            break
        }
        default {
            break
        }
        }
    }
}
fn main() i32 { return 0 }`,
			err: "cannot prove loop termination",
		},
		{
			name: "non_const_bound_assign_err",
			src: `package main
fn f(i32 n, i32 m) {
    i32 i = 0
    for i < n {
        n = m
    }
}
fn main() i32 { return 0 }`,
			err: "cannot prove loop termination",
		},
	})
}

// Bug 4: Termination bypass on `for i := 0; i != 5; i += 2 {}`.
func TestSoundnessForNEPlusEqOvershoot(t *testing.T) {
	testkit.CheckErr(t, `package main
fn f() {
    for i32 i = 0; i != 5; i += 2 {
    }
}
fn main() i32 { return 0 }`, "may overshoot")
}

// Bug 6: checkForTermination accepts || in loop condition.
func TestSoundnessForOrCondition(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "for_or_with_post_err",
			src: `package main
fn f() {
    i32 j = 0
    for i32 i = 0; i < 10 || j < 10; i++ {
    }
}
fn main() i32 { return 0 }`,
			err: "disjunction",
		},
		{
			name: "for_or_without_post_err",
			src: `package main
fn f() {
    i32 i = 0
    i32 j = 0
    for i < 10 || j < 10 {
        i++
    }
}
fn main() i32 { return 0 }`,
			err: "disjunction",
		},
	})
}

// Bug 8: checkStdShiftReq omits lower-bound check.
func TestSoundnessStdShiftReqLowerBound(t *testing.T) {
	testkit.CheckErr(t, `package main
import std/ct
fn f(u32 x, i32 k) u32 {
    require k < 32
    return ct.shl(x, k)
}
fn main() i32 { return 0 }`, "0 <= shift count k < 32")
}

// Bug 9: collectCalledNamesWithSelf misses this.method() in generic struct recursion.
func TestSoundnessGenericThisMethodRecursion(t *testing.T) {
	testkit.CheckErr(t, `package main
struct Boxed[type T] {
    T val
    fn selfRec() {
        this.selfRec()
    }
}
fn main() i32 { return 0 }`, "recursion")
}

// Bug 10: checkForBodyContradiction misses i += 0 / i -= 0 and &i in other stmt kinds.
func TestSoundnessForBodyContradiction(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "plus_eq_zero_in_body_err",
			src: `package main
fn f() {
    for i32 i = 0; i < 10; i++ {
        i += 0
    }
}
fn main() i32 { return 0 }`,
			err: "reverses loop variable",
		},
		{
			name: "minus_eq_zero_in_body_err",
			src: `package main
fn f() {
    for i32 i = 0; i < 10; i++ {
        i -= 0
    }
}
fn main() i32 { return 0 }`,
			err: "reverses loop variable",
		},
		{
			name: "addr_in_return_stmt_err",
			src: `package main
fn check(i32* p) bool { return p != nil }
fn f() bool {
    for i32 i = 0; i < 10; i++ {
        return check(&i)
    }
    return false
}
fn main() i32 { return 0 }`,
			err: "takes address of loop variable",
		},
		{
			name: "addr_in_if_cond_err",
			src: `package main
fn check(i32* p) bool { return p != nil }
fn f() {
    for i32 i = 0; i < 10; i++ {
        if check(&i) {
        }
    }
}
fn main() i32 { return 0 }`,
			err: "takes address of loop variable",
		},
	})
}
