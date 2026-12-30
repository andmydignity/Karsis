package sema

import (
	"testing"

	"karsis/syntax"
)

func expectR2Err(t *testing.T, name, src string, opts Options, substr string) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		semaCovExpectErr(t, src, opts, substr)
	})
}

func expectR2OK(t *testing.T, name, src string, opts Options) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		semaCovExpectOK(t, src, opts)
	})
}

// Bug 1: checkScopeDefers must propagate defer VRA mutations (applyState = true).
func TestSoundnessR2DeferVRAMutations(t *testing.T) {
	expectR2Err(t, "fallthrough_defer_violates_ensure", `package main
fn f() (i32 r) {
    ensure r > 0
    r = 1
    defer { r = 0 }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "ensure")

	expectR2Err(t, "block_defer_sets_zero_div", `package main
fn main() i32 {
    i32 d = 1
    {
        defer { d = 0 }
    }
    i32 x = 10 / d
    return x
}`, Options{VRACheck: true}, "cannot prove non-zero divisor")

	expectR2Err(t, "switch_arm_defer_sets_zero_div", `package main
fn main() i32 {
    i32 d = 1
    i32 tag = 1
    switch tag {
    case 1 {
        defer { d = 0 }
    }
    default {
        d = 2
    }
    }
    i32 x = 10 / d
    return x
}`, Options{VRACheck: true}, "cannot prove non-zero divisor")

	expectR2Err(t, "break_defer_sets_zero_div", `package main
fn main() i32 {
    i32 d = 1
    for i32 i = 0; i < 3; i += 1 {
        defer { d = 0 }
        break
    }
    i32 x = 10 / d
    return x
}`, Options{VRACheck: true}, "cannot prove non-zero divisor")

	expectR2Err(t, "defer_lifo_continue_div_zero", `package main
fn main() i32 {
    i32 d = 1
    for i32 i = 0; i < 3; i += 1 {
        defer { _ = 10 / d }
        defer { d = 0 }
        continue
    }
    return 0
}`, Options{VRACheck: true}, "cannot prove non-zero divisor")

	expectR2Err(t, "try_early_return_defer_violates_ensure", `package main
enum Err { Fail }
fn helper() (i32, Err) { return {0, Err.Fail} }
fn f() (i32 r, Err e) {
    ensure r > 0
    r = 1
    defer { r = 0 }
    _ = try helper()
    return {r, Err.Fail}
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "ensure")
}

// Bug 2: substType preserves Tiled on Array, Vec, Slot.
func TestSoundnessR2SubstTypePreservesTiled(t *testing.T) {
	gp := &Type{Kind: GenericParam, Name: "T"}
	env := map[string]*Type{"T": TI32}

	arr := MakeArray(gp, 4)
	arr.Tiled = true
	if got := substType(arr, env); got.Kind != Array || !got.Tiled || got.Elem != TI32 || got.Len != 4 {
		t.Fatalf("substType(tiled [4]T) = %+v, want tiled [4]i32", got)
	}

	vec := MakeVec(gp, true)
	vec.Tiled = true
	if got := substType(vec, env); got.Kind != Vec || !got.Tiled || got.Elem != TI32 || !got.IsImmut {
		t.Fatalf("substType(tiled immut vec[T]) = %+v, want tiled immut vec[i32]", got)
	}

	slot := MakeSlot(gp, false)
	slot.Tiled = true
	if got := substType(slot, env); got.Kind != Slot || !got.Tiled || got.Elem != TI32 || got.IsImmut {
		t.Fatalf("substType(tiled slot[T]) = %+v, want tiled slot[i32]", got)
	}
}

// Bug 3: bodyHasValidProgress requires midpointVars[rid.Name] when rid.Name != loopVar.
func TestSoundnessR2BodyHasValidProgress(t *testing.T) {
	bad := &syntax.AssignStmt{
		LHS: []syntax.Expr{&syntax.IdentExpr{Name: "i"}},
		Op:  syntax.ASSIGN,
		RHS: &syntax.BinaryExpr{
			Op:    syntax.PLUS,
			Left:  &syntax.IdentExpr{Name: "other"},
			Right: &syntax.IntLitExpr{Lexeme: "1"},
		},
	}
	if bodyHasValidProgress(bad, "i", "n", syntax.LT) {
		t.Fatalf("expected `i = other + 1` NOT to count as valid progress")
	}

	midBody := &syntax.BlockStmt{
		Stmts: []syntax.Stmt{
			&syntax.ShortDeclStmt{
				Names: []string{"mid"},
				Init: &syntax.BinaryExpr{
					Op: syntax.SLASH,
					Left: &syntax.BinaryExpr{
						Op:    syntax.PLUS,
						Left:  &syntax.IdentExpr{Name: "lo"},
						Right: &syntax.IdentExpr{Name: "hi"},
					},
					Right: &syntax.IntLitExpr{Lexeme: "2"},
				},
			},
			&syntax.AssignStmt{
				LHS: []syntax.Expr{&syntax.IdentExpr{Name: "lo"}},
				Op:  syntax.ASSIGN,
				RHS: &syntax.BinaryExpr{
					Op:    syntax.PLUS,
					Left:  &syntax.IdentExpr{Name: "mid"},
					Right: &syntax.IntLitExpr{Lexeme: "1"},
				},
			},
		},
	}
	if !bodyHasValidProgress(midBody, "lo", "hi", syntax.LT) {
		t.Fatalf("expected `lo = mid + 1` with midpoint var to count as valid progress")
	}
}

// Bug 4: Mutating method calls on tiled elements must be rejected.
func TestSoundnessR2TiledMutatingMethod(t *testing.T) {
	expectR2Err(t, "tiled_mutating_method_err", `package main
struct Counter {
    i32 n
    fn inc() { this.n += 1 }
}
fn f(tiled [4]Counter arr) {
    arr[0].inc()
}
fn main() i32 { return 0 }`, Options{}, "cannot call mutating method")

	expectR2OK(t, "tiled_immut_method_ok", `package main
struct Counter {
    i32 n
    fn get() i32 { return this.n }
}
fn f(tiled [4]Counter arr) i32 {
    return arr[0].n
}
fn main() i32 { return 0 }`, Options{})
}

// Bug 5: checkWithLike must validate that slot handle argument has type slotHandle.
func TestSoundnessR2WithSlotHandleType(t *testing.T) {
	expectR2Err(t, "with_non_handle_int_err", `package main
struct Node { i32 v }
fn f(slot[Node] s, i32 bad) {
    s.with(bad, p) {
        _ = p.v
    }
}
fn main() i32 { return 0 }`, Options{IsKarex: true}, "slotHandle")

	expectR2OK(t, "with_valid_handle_ok", `package main
struct Node { i32 v }
fn f(slot[Node] s, slot.Handle h) {
    s.with(h, p) {
        _ = p.v
    }
}
fn main() i32 { return 0 }`, Options{IsKarex: true})
}

// Bug 6: checkForTermination must detect || nested under && when s.Post == nil.
func TestSoundnessR2ForTerminationDisjunction(t *testing.T) {
	expectR2Err(t, "cond_disjunction_under_conjunction_err", `package main
fn f() i32 {
    i32 i = 0
    i32 j = 0
    for i < 10 && (j < 5 || i < 20) {
        i += 1
    }
    return i
}
fn main() i32 { return f() }`, Options{VRACheck: true}, "disjunction")

	expectR2Err(t, "cond_disjunction_left_of_conjunction_err", `package main
fn f() i32 {
    i32 i = 0
    i32 j = 0
    for (i < 10 || j < 5) && i < 20 {
        i += 1
    }
    return i
}
fn main() i32 { return f() }`, Options{VRACheck: true}, "disjunction")
}

// Bug 7: collectStmtModifiedVars must record this and this.<field> for IncDecStmt.
func TestSoundnessR2CollectModifiedVarsThisIncDec(t *testing.T) {
	st := &syntax.IncDecStmt{
		Op: syntax.INC,
		Target: &syntax.MemberExpr{
			Target: &syntax.ThisExpr{},
			Name:   "count",
		},
	}
	mod := collectStmtModifiedVars(st)
	if !mod["this"] || !mod["this.count"] {
		t.Fatalf("expected this and this.count in modified vars, got %v", mod)
	}
}

// Bug 8: with / tryWith element pointer *T must not escape its guard scope.
func TestSoundnessR2WithPtrEscape(t *testing.T) {
	expectR2Err(t, "with_ptr_assign_outer_err", `package main
struct Node { i32 v }
fn f(slot[Node] s, slot.Handle h) {
    Node dummy = Node{0}
    saved := &dummy
    s.with(h, p) {
        saved = p
    }
    _ = saved
}
fn main() i32 { return 0 }`, Options{IsKarex: true}, "cannot escape")

	expectR2Err(t, "with_ptr_alias_escape_err", `package main
struct Node { i32 v }
fn f(slot[Node] s, slot.Handle h) {
    Node dummy = Node{0}
    saved := &dummy
    s.with(h, p) {
        q := p
        saved = q
    }
    _ = saved
}
fn main() i32 { return 0 }`, Options{IsKarex: true}, "cannot escape")

	expectR2Err(t, "with_field_addr_escape_err", `package main
struct Node { i32 v }
fn f(slot[Node] s, slot.Handle h) {
    i32 dummy = 0
    saved := &dummy
    s.with(h, p) {
        saved = &p.v
    }
    _ = saved
}
fn main() i32 { return 0 }`, Options{IsKarex: true}, "cannot escape")

	expectR2OK(t, "with_copy_value_out_ok", `package main
struct Node { i32 v }
fn f(slot[Node] s, slot.Handle h) i32 {
    i32 out = 0
    s.with(h, p) {
        out = p.v
    }
    return out
}
fn main() i32 { return 0 }`, Options{IsKarex: true})
}
