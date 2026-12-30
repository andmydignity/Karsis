package sema

import (
	"math/big"
	"testing"

	"karsis/syntax"
)

func expectR4Err(t *testing.T, name, src string, opts Options, substr string) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		semaCovExpectErr(t, src, opts, substr)
	})
}

func expectR4OK(t *testing.T, name, src string, opts Options) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		semaCovExpectOK(t, src, opts)
	})
}

// Bug 1: bodyHasValidProgressWithMid must scan all statements in a block (not
// short-circuit on the first progressing statement) and must clear shadowed
// midpointVars entries on redeclaration with a non-midpoint value.
func TestSoundnessR4LoopBodyProgress(t *testing.T) {
	expectR4Err(t, "inc_then_dec", `package main
fn f(i32 n) {
    i32 i = 0
    for i < n {
        i++
        i--
    }
}
fn main() i32 { return 0 }`, Options{}, "cannot prove loop termination")

	expectR4Err(t, "inc_then_reset_zero", `package main
fn f(i32 n) {
    i32 i = 0
    for i < n {
        i++
        i = 0
    }
}
fn main() i32 { return 0 }`, Options{}, "cannot prove loop termination")

	expectR4Err(t, "inc_then_if_reset_zero", `package main
fn f(i32 n, bool cond) {
    i32 i = 0
    for i < n {
        i++
        if cond {
            i = 0
        }
    }
}
fn main() i32 { return 0 }`, Options{}, "cannot prove loop termination")

	expectR4Err(t, "shadowed_midpoint_var", `package main
fn f(u32 n) {
    u32 i = 0
    for i < n {
        u32 mid = (i + n) / 2
        {
            u32 mid = i
            i = mid + 1
            _ = mid
        }
        _ = mid
    }
}
fn main() i32 { return 0 }`, Options{}, "cannot prove loop termination")

	expectR4OK(t, "inc_and_unrelated_assign_ok", `package main
fn f(i32 n) {
    i32 i = 0
    i32 j = 0
    for i < n {
        i++
        j = 0
    }
    _ = j
}
fn main() i32 { return 0 }`, Options{})
}

// Bug 2: hasDisjunctionInCond must recurse into UnaryExpr{!} with De Morgan
// polarity, and checkForTermination with s.Post == nil must unwrap ! so
// wrong-direction/zero-step updates inside !(...) are rejected.
func TestSoundnessR4NegatedLoopCond(t *testing.T) {
	expectR4Err(t, "negated_and_is_disjunction", `package main
fn f(i32 i, i32 n, bool flag) {
    for !(i < n && flag) {
        i++
    }
}
fn main() i32 { return 0 }`, Options{}, "disjunction")

	expectR4Err(t, "double_negated_or_is_disjunction", `package main
fn f(i32 i, i32 n, bool flag) {
    for !(!(i < n || flag)) {
        i++
    }
}
fn main() i32 { return 0 }`, Options{}, "disjunction")

	expectR4Err(t, "negated_ge_wrong_direction", `package main
fn f(i32 n) {
    i32 i = 0
    for !(i >= n) {
        i--
    }
}
fn main() i32 { return 0 }`, Options{}, "cannot prove loop termination")

	expectR4Err(t, "negated_ge_zero_step", `package main
fn f(i32 n) {
    i32 i = 0
    for !(i >= n) {
        i += 0
    }
}
fn main() i32 { return 0 }`, Options{}, "cannot prove loop termination")

	expectR4OK(t, "negated_ge_progress_ok", `package main
fn f(i32 n) {
    i32 i = 0
    for !(i >= n) {
        i++
    }
}
fn main() i32 { return 0 }`, Options{})
}

// Bug 3: Borrow index intervals must be snapshotted at borrow time so mutating
// the index variable after borrowing arr[i] cannot bypass borrow-freeze checks.
func TestSoundnessR4BorrowIndexSnapshot(t *testing.T) {
	expectR4Err(t, "mutate_index_after_borrow_same_elem", `package main
fn f() {
    [4][4]i32 arr = [4][4]i32{}
    i32 i = 0
    i32 j = 0
    view[i32] p = arr[i][0:4]
    i = 2
    arr[j][0] = 99
    _ = p
}
fn main() i32 { return 0 }`, Options{}, "borrow-freeze violation")

	expectR4Err(t, "mutate_index_after_borrow_overlapping_interval", `package main
fn f(i32 a, i32 b) {
    if a < 0 || a > 2 || b < 0 || b > 2 {
        return
    }
    [4][4]i32 arr = [4][4]i32{}
    view[i32] p = arr[a][0:4]
    a = 3
    arr[b][0] = 99
    _ = p
}
fn main() i32 { return 0 }`, Options{}, "borrow-freeze violation")

	expectR4Err(t, "mutate_index_after_borrow_diff_constraint", `package main
fn f(i32 a, i32 b) {
    if a < 0 || a > 3 || b < 0 || b > 3 {
        return
    }
    [4][4]i32 arr = [4][4]i32{}
    view[i32] p = arr[a][0:4]
    if b < a {
        arr[b][0] = 99
    }
    _ = p
}
fn main() i32 { return 0 }`, Options{}, "borrow-freeze violation")

	// Karsis 0.6 uses whole-root + immut/mutable borrow-freeze (Clause 8.1):
	// borrowing arr[i][0:4] mutably freezes all of arr until p exits scope.
	expectR4Err(t, "mutate_index_after_borrow_disjoint_elem", `package main
fn f() {
    [4][4]i32 arr = [4][4]i32{}
    i32 i = 0
    view[i32] p = arr[i][0:4]
    i = 2
    arr[i][0] = 99
    _ = p
}
fn main() i32 { return 0 }`, Options{}, "borrow-freeze violation")

	// Direct check that extractBorrowRef snapshots index intervals and
	// indexSegsDisjointWith ignores current c.vraState when useCurrentVRA=false.
	t.Run("extractBorrowRef_snapshot_and_no_current_vra", func(t *testing.T) {
		c := newCovTypesChecker(Options{})
		c.vraState = NewState()
		c.vraState.Vars["i"] = VarState{Iv: Interval{Lo: big.NewInt(0), Hi: big.NewInt(0)}}
		arrExpr := &syntax.IdentExpr{Name: "arr"}
		idxI := &syntax.IndexExpr{Target: arrExpr, Index: &syntax.IdentExpr{Name: "i"}}
		addrI := &syntax.UnaryExpr{Op: syntax.AMP, Operand: idxI}
		active, ok := c.extractBorrowRef(addrI, nil)
		if !ok {
			t.Fatalf("extractBorrowRef failed")
		}
		if active.path != "[0]" {
			t.Fatalf("expected snapshotted constant path [0], got %q", active.path)
		}
		// Mutate i to 2 after borrow; j is 0.
		c.vraState.Vars["i"] = VarState{Iv: Interval{Lo: big.NewInt(2), Hi: big.NewInt(2)}}
		c.vraState.Vars["j"] = VarState{Iv: Interval{Lo: big.NewInt(0), Hi: big.NewInt(0)}}
		idxJ := &syntax.IndexExpr{Target: arrExpr, Index: &syntax.IdentExpr{Name: "j"}}
		refJ, ok := c.extractBorrowRef(idxJ, nil)
		if !ok {
			t.Fatalf("extractBorrowRef(j) failed")
		}
		if !c.borrowsOverlapWith(active, refJ, false) {
			t.Fatalf("expected active arr[i] (snapshotted [0]) to overlap arr[j] ([0]) even after i=2")
		}

		c.vraState = NewState()
		c.vraState.Vars["i"] = VarState{Iv: Interval{Lo: big.NewInt(0), Hi: big.NewInt(1)}}
		c.vraState.Vars["j"] = VarState{Iv: Interval{Lo: big.NewInt(2), Hi: big.NewInt(3)}}
		c.vraState.AddDiff("i", "j", big.NewInt(-1))
		if c.indexSegsDisjointWith("i", "j", nil, nil, false) {
			t.Fatalf("expected non-disjoint when useCurrentVRA=false and no snapshots provided")
		}
		if !c.indexSegsDisjointWith("i", "j", nil, nil, true) {
			t.Fatalf("expected disjoint when useCurrentVRA=true")
		}
	})
}

// Bug 4: iterLockRoot must unwrap IndexExpr and ConversionExpr so &arr[0] and
// arr[0][..] are caught by sc.isIterLocked(root).
func TestSoundnessR4IterLockRoot(t *testing.T) {
	t.Run("unit_unwrap_index_and_conversion", func(t *testing.T) {
		arrIdent := &syntax.IdentExpr{Name: "arr"}
		idxExpr := &syntax.IndexExpr{Target: arrIdent, Index: &syntax.IdentExpr{Name: "i"}}
		addrIdx := &syntax.UnaryExpr{Op: syntax.AMP, Operand: idxExpr}
		if got := iterLockRoot(addrIdx); got != "arr" {
			t.Fatalf("iterLockRoot(&arr[0]) = %q, want %q", got, "arr")
		}
		sliceIdx := &syntax.SliceExpr{Target: idxExpr}
		if got := iterLockRoot(sliceIdx); got != "arr" {
			t.Fatalf("iterLockRoot(arr[0][..]) = %q, want %q", got, "arr")
		}
		convExpr := &syntax.ConversionExpr{Expr: addrIdx}
		if got := iterLockRoot(convExpr); got != "arr" {
			t.Fatalf("iterLockRoot(conv(&arr[0])) = %q, want %q", got, "arr")
		}
	})

	expectR4Err(t, "for_range_pass_addr_elem", `package main
fn mutate(i32* p) { _ = p }
fn f() {
    [4]i32 arr = [4]i32{1, 2, 3, 4}
    for _, v := range arr {
        mutate(&arr[0])
        _ = v
    }
}
fn main() i32 { return 0 }`, Options{}, "cannot")
}

// Bug 5: ContinueStmt must set c.vraState to Bot after appending the post-defer
// clone to continueStates so unreachable code after continue cannot pollute joins.
func TestSoundnessR4ContinueBotState(t *testing.T) {
	expectR4OK(t, "unreachable_after_continue_does_not_pollute_join", `package main
fn f(i32 n) {
    i32 x = 1
    for i32 i = 0; i < n; i++ {
        if i == 0 {
            continue
            x = 0
        }
        i32 y = 10 / x
        _ = y
    }
}
fn main() i32 { return 0 }`, Options{})

	expectR4OK(t, "unreachable_after_labeled_continue_does_not_pollute_join", `package main
fn f(i32 n) {
    i32 x = 1
outer:
    for i32 i = 0; i < n; i++ {
        if i == 0 {
            continue outer
            x = 0
        }
        i32 y = 10 / x
        _ = y
    }
}
fn main() i32 { return 0 }`, Options{})
}
