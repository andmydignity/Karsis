package sema

import (
	"math/big"
	"testing"

	"karsis/syntax"
)

func expectR7Err(t *testing.T, name, src string, opts Options, substr string) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		semaCovExpectErr(t, src, opts, substr)
	})
}

func expectR7OK(t *testing.T, name, src string, opts Options) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		semaCovExpectOK(t, src, opts)
	})
}

// Bug 1: ForStmt authoritative pass must keep continueStates and join them
// into c.vraState before checking s.Post (including labeled continue).
func TestSoundnessR7ForAuthoritativeContinueStates(t *testing.T) {
	expectR7Err(t, "unconditional_continue_before_post_div_zero", `package main
fn bad() {
    i32 d = 0
    for i32 i = 0; i < 10; i += 10 / d {
        continue
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove non-zero divisor")

	expectR7Err(t, "conditional_continue_carries_zero_to_post", `package main
fn bad(bool flag) {
    i32 d = 1
    for i32 i = 0; i < 10; i += 10 / d {
        if flag {
            d = 0
            continue
        }
        d = 2
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove non-zero divisor")

	expectR7Err(t, "labeled_continue_carries_zero_to_outer_post", `package main
fn bad(bool flag) {
    i32 d = 1
    outer: for i32 i = 0; i < 5; i += 10 / d {
        for i32 j = 0; j < 3; j++ {
            if flag {
                d = 0
                continue outer
            }
        }
        d = 2
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove non-zero divisor")

	expectR7OK(t, "continue_with_nonzero_divisor_ok", `package main
fn ok(bool flag) {
    i32 d = 2
    for i32 i = 0; i < 10; i += 10 / d {
        if flag {
            d = 5
            continue
        }
        d = 1
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true})
}

// Bug 2: extractBorrowRef must unwrap nested SliceExprs and handle SliceExpr
// inside the path-unwrapping loop so arr[0:2][0:1], arr[:][:], arr[0:2][0],
// and &arr[0:2][0] are all tracked.
func TestSoundnessR7ExtractBorrowRefNestedSlices(t *testing.T) {
	t.Run("ast_unit", func(t *testing.T) {
		c := &Checker{
			prog: &CheckedProgram{
				ExprTypes: map[syntax.Expr]*Type{},
				ConstVals: map[syntax.Expr]*ConstVal{},
			},
		}
		arr := &syntax.IdentExpr{Name: "arr"}
		c.prog.ExprTypes[arr] = MakeArray(TI32, 4)

		intLit := func(s string) *syntax.IntLitExpr {
			return &syntax.IntLitExpr{Lexeme: s}
		}

		// arr[1:3][0:1] -> root=arr, path="", hasSpan=true, lo=1, hi=2
		inner := &syntax.SliceExpr{Target: arr, Low: intLit("1"), High: intLit("3")}
		outer := &syntax.SliceExpr{Target: inner, Low: intLit("0"), High: intLit("1")}
		ref, ok := c.extractBorrowRef(outer, nil)
		if !ok || ref.root != "arr" || !ref.hasSpan || ref.lo == nil || ref.hi == nil ||
			ref.lo.Cmp(big.NewInt(1)) != 0 || ref.hi.Cmp(big.NewInt(2)) != 0 {
			t.Fatalf("extractBorrowRef(arr[1:3][0:1]) = (%+v, %v), want root=arr hasSpan=true [1,2)", ref, ok)
		}

		// arr[:][:] -> root=arr, path="", hasSpan=true, lo=0, hi=4
		s1 := &syntax.SliceExpr{Target: arr}
		s2 := &syntax.SliceExpr{Target: s1}
		ref, ok = c.extractBorrowRef(s2, nil)
		if !ok || ref.root != "arr" || !ref.hasSpan || ref.lo == nil || ref.hi == nil ||
			ref.lo.Cmp(big.NewInt(0)) != 0 || ref.hi.Cmp(big.NewInt(4)) != 0 {
			t.Fatalf("extractBorrowRef(arr[:][:]) = (%+v, %v), want root=arr hasSpan=true [0,4)", ref, ok)
		}

		// arr[0:2][0] -> root=arr, path="", hasSpan=false
		sl02 := &syntax.SliceExpr{Target: arr, Low: intLit("0"), High: intLit("2")}
		idx0 := &syntax.IndexExpr{Target: sl02, Index: intLit("0")}
		ref, ok = c.extractBorrowRef(idx0, nil)
		if !ok || ref.root != "arr" || ref.path != "" || ref.hasSpan {
			t.Fatalf("extractBorrowRef(arr[0:2][0]) = (%+v, %v), want root=arr path=\"\" hasSpan=false", ref, ok)
		}

		// &arr[0:2][0] -> root=arr, path="", hasSpan=false, isMut=true
		addr := &syntax.UnaryExpr{Op: syntax.AMP, Operand: idx0}
		ref, ok = c.extractBorrowRef(addr, nil)
		if !ok || ref.root != "arr" || ref.path != "" || ref.hasSpan || !ref.isMut {
			t.Fatalf("extractBorrowRef(&arr[0:2][0]) = (%+v, %v), want root=arr path=\"\" hasSpan=false isMut=true", ref, ok)
		}
	})

	expectR7Err(t, "aliasing_nested_slice_and_index", `package main
fn take(i32* a, i32* b) {
    _ = a
    _ = b
}
fn bad() {
    [4]i32 arr = [4]i32{1, 2, 3, 4}
    take(&arr[0:2][0], &arr[0])
}
fn main() i32 { return 0 }`, Options{}, "alias")

	expectR7Err(t, "aliasing_nested_slice_reslice", `package main
fn take(view[i32] a, view[i32] b) {
    _ = a
    _ = b
}
fn bad() {
    [4]i32 arr = [4]i32{1, 2, 3, 4}
    take(arr[1:3][0:1], arr[1:2])
}
fn main() i32 { return 0 }`, Options{}, "alias")

	expectR7OK(t, "disjoint_nested_slices_ok", `package main
fn take(view[i32] a, view[i32] b) {
    _ = a
    _ = b
}
fn ok() {
    [4]i32 arr = [4]i32{1, 2, 3, 4}
    take(arr[0:2][0:1], arr[2:4][0:1])
}
fn main() i32 { return 0 }`, Options{})
}

// Bug 3: if cond { continue } before progress update must be rejected in
// bodyHasValidProgressWithMid.
func TestSoundnessR7ForProgressContinueBypass(t *testing.T) {
	expectR7Err(t, "if_continue_before_inc", `package main
fn bad(bool cond) {
    for i32 i = 0; i < 10; {
        if cond {
            continue
        }
        i++
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove loop termination")

	expectR7Err(t, "if_else_continue_before_inc", `package main
fn bad(bool cond) {
    for i32 i = 0; i < 10; {
        if cond {
            continue
        } else {
            i++
        }
        i++
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove loop termination")

	expectR7Err(t, "switch_continue_before_inc", `package main
fn bad(i32 k) {
    for i32 i = 0; i < 10; {
        switch k {
        case 1 {
            continue
        }
        default {
            _ = k
        }
        }
        i++
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove loop termination")

	expectR7OK(t, "continue_after_branch_progress_ok", `package main
fn ok(bool cond) {
    for i32 i = 0; i < 10; {
        if cond {
            i++
            continue
        }
        i += 2
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true})

	expectR7OK(t, "continue_after_loop_progress_ok", `package main
fn ok(bool cond) {
    for i32 i = 0; i < 10; {
        i++
        if cond {
            continue
        }
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true})
}

// Bug 4: checkForBodyContradiction must check VRA interval/sign for non-constant
// i += d / i -= d and reject when d could be zero or oppose loop progress.
func TestSoundnessR7ForBodyNonConstCompoundAssign(t *testing.T) {
	expectR7Err(t, "plus_eq_unknown_delta", `package main
fn bad(i32 n, i32 d) {
    for i32 i = 0; i < n; i++ {
        i += d
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "may reverse or stall loop variable")

	expectR7Err(t, "minus_eq_unknown_delta", `package main
fn bad(i32 n, i32 d) {
    for i32 i = 0; i < n; i++ {
        i -= d
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "may reverse or stall loop variable")

	expectR7Err(t, "plus_eq_nonneg_including_zero", `package main
fn bad(i32 n, i32 d) {
    if d >= 0 {
        for i32 i = 0; i < n; i++ {
            i += d
        }
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "may reverse or stall loop variable")

	expectR7Err(t, "minus_eq_positive_in_lt_loop", `package main
fn bad(i32 n, i32 d) {
    if d > 0 {
        for i32 i = 0; i < n; i++ {
            i -= d
        }
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "may reverse or stall loop variable")

	expectR7OK(t, "plus_eq_strictly_positive_in_lt_loop", `package main
fn ok(i32 n, i32 d) {
    if n >= 0 && n <= 100 && d > 0 && d <= 10 {
        for i32 i = 0; i < n; i++ {
            i += d
        }
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true})

	expectR7OK(t, "minus_eq_strictly_positive_in_gt_loop", `package main
fn ok(i32 n, i32 d) {
    if n >= 0 && n <= 100 && d > 0 && d <= 10 {
        for i32 i = n; i > 0; i-- {
            i -= d
        }
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true})
}
