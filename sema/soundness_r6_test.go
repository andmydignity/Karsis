package sema

import (
	"testing"

	"karsis/syntax"
)

func expectR6Err(t *testing.T, name, src string, opts Options, substr string) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		semaCovExpectErr(t, src, opts, substr)
	})
}

func expectR6OK(t *testing.T, name, src string, opts Options) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		semaCovExpectOK(t, src, opts)
	})
}

// Bug 1: && / || must not discard RHS mutable-borrow widening of VRA state.
func TestSoundnessR6ShortCircuitBorrowWidening(t *testing.T) {
	expectR6Err(t, "and_rhs_mut_borrow_widens", `package main
fn clobber(i32* p) bool {
    p = 0
    return true
}
fn bad(bool flag) {
    i32 x = 5
    if flag && clobber(&x) {
        i32 y = 10 / x
        _ = y
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove non-zero divisor")

	expectR6Err(t, "or_rhs_mut_borrow_widens", `package main
fn clobber(i32* p) bool {
    p = 0
    return true
}
fn bad(bool flag) {
    i32 x = 5
    bool r = flag || clobber(&x)
    _ = r
    i32 y = 10 / x
    _ = y
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove non-zero divisor")

	expectR6OK(t, "and_rhs_no_borrow_keeps_precision", `package main
fn ok(bool flag) {
    i32 x = 5
    if flag && (x > 0) {
        i32 y = 10 / x
        _ = y
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true})
}

// Bug 2: (*p)++ and (*p)-- must be rejected on immut T*.
func TestSoundnessR6IncDecImmutPtr(t *testing.T) {
	t.Run("isImmutLValue_unary_star", func(t *testing.T) {
		c := &Checker{
			prog: &CheckedProgram{
				ExprTypes: map[syntax.Expr]*Type{},
			},
		}
		sc := &scope{vars: map[string]*varBinding{}}
		pImmut := &syntax.IdentExpr{Name: "p"}
		c.prog.ExprTypes[pImmut] = MakePointer(TI32, true)
		derefImmut := &syntax.UnaryExpr{Op: syntax.STAR, Operand: pImmut}
		if immut, _ := c.isImmutLValue(derefImmut, sc); !immut {
			t.Fatalf("expected (*p) on immut i32* to be reported immutable")
		}

		pMut := &syntax.IdentExpr{Name: "q"}
		c.prog.ExprTypes[pMut] = MakePointer(TI32, false)
		derefMut := &syntax.UnaryExpr{Op: syntax.STAR, Operand: pMut}
		if immut, _ := c.isImmutLValue(derefMut, sc); immut {
			t.Fatalf("expected (*q) on mutable i32* to be reported mutable")
		}
	})

	expectR6Err(t, "inc_immut_ptr", `package main
fn bad(immut i32* p) {
    p++
}
fn main() i32 { return 0 }`, Options{}, "cannot modify")

	expectR6Err(t, "dec_immut_ptr", `package main
fn bad(immut i32* p) {
    p--
}
fn main() i32 { return 0 }`, Options{}, "cannot modify")

	expectR6OK(t, "inc_mut_ptr", `package main
fn ok(i32* p) {
    p++
}
fn main() i32 {
    i32 x = 1
    ok(&x)
    return 0
}`, Options{})
}

// Bug 3: checkForBodyContradiction must reject non-additive compound assignments
// (*=, /=, %=) on the loop variable.
func TestSoundnessR6ForBodyNonAdditiveCompoundAssign(t *testing.T) {
	expectR6Err(t, "mul_eq_zero", `package main
fn bad(i32 n) {
    for i32 i = 0; i < n; i++ {
        i *= 0
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "non-additive operator")

	expectR6Err(t, "div_eq_two", `package main
fn bad(i32 n) {
    for i32 i = 0; i < n; i++ {
        i /= 2
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "non-additive operator")

	expectR6Err(t, "mod_eq_ten", `package main
fn bad(i32 n) {
    for i32 i = 0; i < n; i++ {
        i %= 10
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "non-additive operator")
}

// Bug 4: checkForTermination must strip leading '!' and negate the relational
// operator on the s.Post != nil branch too.
func TestSoundnessR6ForTerminationNegatedCondWithPost(t *testing.T) {
	expectR6Err(t, "negated_ge_with_dec", `package main
fn bad() {
    for i32 i = 0; !(i >= 10); i-- {
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove loop termination")

	expectR6Err(t, "negated_ge_with_body_reset", `package main
fn bad() {
    for i32 i = 0; !(i >= 10); i++ {
        i = 0
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "loop body resets loop variable")

	expectR6Err(t, "negated_conj_is_disj", `package main
fn bad(i32 n) {
    for i32 i = 0; !(i >= 10 && i >= n); i++ {
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "disjunction")

	expectR6OK(t, "negated_ge_with_inc", `package main
fn ok() {
    for i32 i = 0; !(i >= 10); i++ {
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true})
}

// Bug 5: switch arms in bodyHasValidProgressWithMid must all be evaluated
// without short-circuiting so hasBadUpdate is always set.
func TestSoundnessR6SwitchArmNoShortCircuit(t *testing.T) {
	expectR6Err(t, "bad_update_in_later_case_after_no_progress_default", `package main
fn bad(i32 k, i32 n) {
    for i32 i = 0; i < n; {
        switch k {
        case 1 {
            i--
        }
        default {
            _ = k
        }
        }
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove loop termination")

	expectR6Err(t, "bad_update_in_case_without_default", `package main
fn bad(i32 k, i32 n) {
    for i32 i = 0; i < n; {
        switch k {
        case 1 {
            i++
        }
        case 2 {
            i--
        }
        }
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove loop termination")

	expectR6OK(t, "all_switch_arms_progress", `package main
fn ok(i32 k) {
    for i32 i = 0; i < 10; {
        switch k {
        case 1 {
            i++
        }
        default {
            i += 2
        }
        }
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true})
}

// Bug 6: resolveIfaceType must preserve IsImmut on PointerType.
func TestSoundnessR6ResolveIfaceTypePointerImmut(t *testing.T) {
	ifaceProg, ierrs := semaCovCheck(t, `package iface
pub interface Reader {
    fn read(immut i32* p)
}`, Options{})
	if len(ierrs) > 0 {
		t.Fatalf("unexpected iface errors: %v", ierrs)
	}
	opts := Options{ImportedPkgs: map[string]*CheckedProgram{"iface": ifaceProg}}

	// Mutable pointer method must NOT satisfy interface expecting immut i32*.
	expectR6Err(t, "mut_ptr_impl_rejected_for_immut_ptr_iface", `package main
import "iface"
struct BadImpl {
    pub fn read(i32* p) {
        p++
    }
}
fn use(iface.Reader r, immut i32* p) {
    r.read(p)
}
fn main() i32 {
    BadImpl b = BadImpl{}
    i32 x = 1
    use(b, &x)
    return 0
}`, opts, "interface Reader.read expects immut i32*")

	// Matching immut pointer method MUST satisfy interface expecting immut i32*.
	expectR6OK(t, "immut_ptr_impl_accepted", `package main
import "iface"
struct GoodImpl {
    pub fn read(immut i32* p) {
        _ = p
    }
}
fn use(iface.Reader r, immut i32* p) {
    r.read(p)
}
fn main() i32 {
    GoodImpl g = GoodImpl{}
    i32 x = 1
    use(g, &x)
    return 0
}`, opts)
}
