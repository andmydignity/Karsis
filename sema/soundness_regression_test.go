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
bool leak(*secret ui32 p, ui32 pub) {
    if p < pub {
        return true
    }
    return false
}
int main() { return 0 }`,
			err: "secret",
		},
		{
			name: "array_secret_lt_assign_public_err",
			src: `package main
bool leak([4]secret ui32 a, ui32 pub) {
    b := a < pub
    return b
}
int main() { return 0 }`,
			err: "secret",
		},
		{
			name: "ptr_secret_le_assign_public_err",
			src: `package main
bool leak(*secret ui32 p, ui32 pub) {
    bool b = p <= pub
    return b
}
int main() { return 0 }`,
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
void use(tiled [4]Pair arr) {
    p := &arr[0].data[1]
    _ = p
}
int main() { return 0 }`,
			err: "cannot take address",
		},
		{
			name: "tiled_slice_err",
			src: `package main
struct Pair { [4]i32 data }
void use(tiled [4]Pair arr) {
    view[i32] v = arr[0].data[0:2]
    _ = v
}
int main() { return 0 }`,
			err: "cannot slice",
		},
		{
			name: "vec_nested_index_addr_err",
			src: `package main
struct Pair { [4]i32 data }
void use(vec[Pair] v) {
    p := &v[0].data[1]
    _ = p
}
int main() { return 0 }`,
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
void f(i32 n, i32 d) {
    i32 i = 0
    for i < n {
        i += d
    }
}
int main() { return 0 }`,
			err: "cannot prove loop termination",
		},
		{
			name: "break_inside_switch_err",
			src: `package main
void f(i32 n, i32 x) {
    i32 i = 0
    for i < n {
        switch x {
        case 1:
            break
        default:
            break
        }
    }
}
int main() { return 0 }`,
			err: "cannot prove loop termination",
		},
		{
			name: "non_const_bound_assign_err",
			src: `package main
void f(i32 n, i32 m) {
    i32 i = 0
    for i < n {
        n = m
    }
}
int main() { return 0 }`,
			err: "cannot prove loop termination",
		},
	})
}

// Bug 4: Termination bypass on `for i := 0; i != 5; i += 2 {}`.
func TestSoundnessForNEPlusEqOvershoot(t *testing.T) {
	testkit.CheckErr(t, `package main
void f() {
    for i32 i = 0; i != 5; i += 2 {
    }
}
int main() { return 0 }`, "may overshoot")
}

// Bug 6: checkForTermination accepts || in loop condition.
func TestSoundnessForOrCondition(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "for_or_with_post_err",
			src: `package main
void f() {
    i32 j = 0
    for i32 i = 0; i < 10 || j < 10; i++ {
    }
}
int main() { return 0 }`,
			err: "disjunction",
		},
		{
			name: "for_or_without_post_err",
			src: `package main
void f() {
    i32 i = 0
    i32 j = 0
    for i < 10 || j < 10 {
        i++
    }
}
int main() { return 0 }`,
			err: "disjunction",
		},
	})
}

// Bug 8: checkStdShiftReq omits lower-bound check.
func TestSoundnessStdShiftReqLowerBound(t *testing.T) {
	testkit.CheckErr(t, `package main
import "ct"
ui32 f(ui32 x, i32 k) {
    require: k < 32
    return ct.shl(x, k)
}
int main() { return 0 }`, "0 <= shift count k < 32")
}

// Bug 9: collectCalledNamesWithSelf misses this.method() in generic struct recursion.
func TestSoundnessGenericThisMethodRecursion(t *testing.T) {
	testkit.CheckErr(t, `package main
struct Boxed[type T] {
    T val
    void selfRec() {
        this.selfRec()
    }
}
int main() { return 0 }`, "recursion")
}

// Bug 10: checkForBodyContradiction misses i += 0 / i -= 0 and &i in other stmt kinds.
func TestSoundnessForBodyContradiction(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "plus_eq_zero_in_body_err",
			src: `package main
void f() {
    for i32 i = 0; i < 10; i++ {
        i += 0
    }
}
int main() { return 0 }`,
			err: "reverses loop variable",
		},
		{
			name: "minus_eq_zero_in_body_err",
			src: `package main
void f() {
    for i32 i = 0; i < 10; i++ {
        i -= 0
    }
}
int main() { return 0 }`,
			err: "reverses loop variable",
		},
		{
			name: "addr_in_return_stmt_err",
			src: `package main
bool check(i32* p) { return p != NIL }
bool f() {
    for i32 i = 0; i < 10; i++ {
        return check(&i)
    }
    return false
}
int main() { return 0 }`,
			err: "takes address of loop variable",
		},
		{
			name: "addr_in_if_cond_err",
			src: `package main
bool check(i32* p) { return p != NIL }
void f() {
    for i32 i = 0; i < 10; i++ {
        if check(&i) {
        }
    }
}
int main() { return 0 }`,
			err: "takes address of loop variable",
		},
	})
}
