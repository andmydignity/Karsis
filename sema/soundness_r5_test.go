package sema

import (
	"strings"
	"testing"

	"karsis/syntax"
)

func expectR5Err(t *testing.T, name, src string, opts Options, substr string) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		semaCovExpectErr(t, src, opts, substr)
	})
}

func expectR5OK(t *testing.T, name, src string, opts Options) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		semaCovExpectOK(t, src, opts)
	})
}

// Bug 1: IncDecStmt and multi-assign AssignStmt on `this.<field>` in non-ctor
// methods must update/clear `this.<field>` in vraState (including DBM edges).
func TestSoundnessR5ThisFieldIncDecAndMultiAssign(t *testing.T) {
	expectR5Err(t, "inc_invalidates_this_field_lt_bound", `package main
struct Box {
    i32 n
    fn bad(i32 limit) {
        if this.n < limit {
            this.n++
            i32 d = limit - this.n
            // After this.n++, limit - this.n may be 0, not > 0.
            i32 x = 10 / d
            _ = x
        }
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove non-zero divisor")

	expectR5Err(t, "multi_assign_invalidates_this_field", `package main
fn pair() (i32 x, i32 y) {
    x = 0
    y = 0
    return
}
struct Box {
    i32 n
    fn bad() {
        if this.n > 0 {
            i32 a = 0
            this.n, a = pair()
            i32 x = 10 / this.n
            _ = x
            _ = a
        }
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove non-zero divisor")

	expectR5Err(t, "inc_invalidates_this_field_not_zero", `package main
struct Box {
    i32 n
    fn bad() {
        if this.n == -1 {
            this.n++
            i32 x = 10 / this.n
            _ = x
        }
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove non-zero divisor")
}

// Bug 2: Stale GuardPred on guarded-NIL variables after `this.<field>` mutation,
// and exprRefsVar matching MemberExpr{Target: ThisExpr, Name: f} and `<x>.len`.
func TestSoundnessR5ExprRefsVarAndGuardPred(t *testing.T) {
	thisF := &syntax.MemberExpr{Target: &syntax.ThisExpr{}, Name: "f"}
	if !exprRefsVar(thisF, "this.f") {
		t.Fatalf("expected exprRefsVar(this.f, \"this.f\") to be true")
	}
	if exprRefsVar(thisF, "this.g") {
		t.Fatalf("expected exprRefsVar(this.f, \"this.g\") to be false")
	}
	xLen := &syntax.MemberExpr{Target: &syntax.IdentExpr{Name: "x"}, Name: "len"}
	if !exprRefsVar(xLen, "x.len") {
		t.Fatalf("expected exprRefsVar(x.len, \"x.len\") to be true")
	}
	if exprRefsVar(xLen, "y.len") {
		t.Fatalf("expected exprRefsVar(x.len, \"y.len\") to be false")
	}
	thisFLen := &syntax.MemberExpr{Target: thisF, Name: "len"}
	if !exprRefsVar(thisFLen, "this.f.len") {
		t.Fatalf("expected exprRefsVar(this.f.len, \"this.f.len\") to be true")
	}
	if !exprRefsVar(thisFLen, "this.f") {
		t.Fatalf("expected exprRefsVar(this.f.len, \"this.f\") to be true")
	}

	st := NewState()
	st.Vars["p"] = VarState{
		Iv:        TopInterval(),
		Cong:      TopCong(),
		MaybeNil:  true,
		GuardPred: thisF,
	}
	ClearGuardPredsReferencing(st, "this.f")
	if st.Vars["p"].GuardPred != nil {
		t.Fatalf("expected GuardPred referencing this.f to be cleared")
	}

	st2 := NewState()
	st2.Vars["p"] = VarState{
		Iv:        TopInterval(),
		Cong:      TopCong(),
		MaybeNil:  true,
		GuardPred: xLen,
	}
	ClearGuardPredsReferencing(st2, "x.len")
	if st2.Vars["p"].GuardPred != nil {
		t.Fatalf("expected GuardPred referencing x.len to be cleared")
	}
}

// Bug 3: checkStdQualifiedCall missing NotNil check when unwrapping nullable stdlib structs.
func TestSoundnessR5StdStructUnwrapNotNil(t *testing.T) {
	expectR5Err(t, "unchecked_nullable_std_struct_unwrap", `package main
import std/net
fn f(net.TcpConn? opt) {
    net.TcpConn c = net.TcpConn(opt)
    _ = c
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "requires proving")

	expectR5OK(t, "checked_nullable_std_struct_unwrap_ok", `package main
import std/net
fn f(net.TcpConn? opt) {
    if opt != nil {
        net.TcpConn c = net.TcpConn(opt)
        _ = c
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true})
}

// Bug 4: Nullable unwrap casts must not strip IsImmut on view[T] or *T.
func TestSoundnessR5NullableUnwrapImmut(t *testing.T) {
	t.Run("unwrap_immut_view_to_mut_view", func(t *testing.T) {
		c := newTestChecker(Options{VRACheck: true})
		sc := &scope{vars: map[string]*varBinding{}}
		immutView := MakeView(TUI8, true)
		sc.vars["v"] = &varBinding{Name: "v", Type: MakeNullable(immutView)}
		c.vraState = NewState()
		c.vraState.Vars["v"] = VarState{Iv: TopInterval(), Cong: TopCong(), NotNil: true}
		conv := &syntax.ConversionExpr{
			Type: &syntax.ViewType{Elem: &syntax.FundamentalType{Kind: syntax.KW_U8}},
			Expr: &syntax.IdentExpr{Name: "v"},
		}
		c.checkConversionExpr(conv, sc, nil)
		if len(c.errors) == 0 {
			t.Fatalf("expected error rejecting immut view unwrap cast to mutable view")
		}
		if !strings.Contains(c.errors[0].Error(), "immut") {
			t.Fatalf("expected immut error, got: %v", c.errors[0])
		}
	})

	t.Run("unwrap_immut_ptr_to_mut_ptr", func(t *testing.T) {
		c := newTestChecker(Options{VRACheck: true})
		sc := &scope{vars: map[string]*varBinding{}}
		immutPtr := MakePointer(TI32, true)
		sc.vars["p"] = &varBinding{Name: "p", Type: MakeNullable(immutPtr)}
		c.vraState = NewState()
		c.vraState.Vars["p"] = VarState{Iv: TopInterval(), Cong: TopCong(), NotNil: true}
		conv := &syntax.ConversionExpr{
			Type: &syntax.PointerType{Elem: &syntax.FundamentalType{Kind: syntax.KW_I32}},
			Expr: &syntax.IdentExpr{Name: "p"},
		}
		c.checkConversionExpr(conv, sc, nil)
		if len(c.errors) == 0 {
			t.Fatalf("expected error rejecting immut ptr unwrap cast to mutable ptr")
		}
		if !strings.Contains(c.errors[0].Error(), "immut") {
			t.Fatalf("expected immut error, got: %v", c.errors[0])
		}
	})
}

// Bug 5: vraCheckCast must check Bitset sources so lossy Bitset -> int casts are rejected.
func TestSoundnessR5BitsetCastLossy(t *testing.T) {
	expectR5Err(t, "bitset16_to_ui8_rejected", `package main
fn f(bitset[16] b) {
    u8 x = u8(b)
    _ = x
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot be proved lossless")

	expectR5OK(t, "bitset8_to_ui8_ok", `package main
fn f(bitset[8] b) {
    u8 x = u8(b)
    _ = x
}
fn main() i32 { return 0 }`, Options{VRACheck: true})

	expectR5OK(t, "bitset16_to_ui16_ok", `package main
fn f(bitset[16] b) {
    u16 x = u16(b)
    _ = x
}
fn main() i32 { return 0 }`, Options{VRACheck: true})
}

// Bug 6: Loop termination checker bypasses for s.Post == nil (NE non-unit steps &
// oscillating i++/i--) and s.Post != nil (compound ops, multi-assign, bound-advancing posts).
func TestSoundnessR5LoopTerminationBypasses(t *testing.T) {
	// s.Post == nil: NE non-unit step and oscillating branches
	expectR5Err(t, "ne_non_unit_plus_eq", `package main
fn f(i32 n) {
    i32 i = 0
    for i != n {
        i += 2
    }
}
fn main() i32 { return 0 }`, Options{}, "cannot prove loop termination")

	expectR5Err(t, "ne_non_unit_assign_add", `package main
fn f(i32 n) {
    i32 i = 0
    for i != n {
        i = i + 2
    }
}
fn main() i32 { return 0 }`, Options{}, "cannot prove loop termination")

	expectR5Err(t, "ne_oscillating_branches", `package main
fn f(i32 n, bool cond) {
    i32 i = 0
    for i != n {
        if cond {
            i++
        } else {
            i--
        }
    }
}
fn main() i32 { return 0 }`, Options{}, "cannot prove loop termination")

	expectR5OK(t, "ne_unit_step_ok", `package main
fn f(i32 n) {
    i32 i = 0
    for i != n {
        i++
    }
}
fn main() i32 { return 0 }`, Options{})

	// s.Post != nil: compound ops, multi-assign, bound-advancing posts
	expectR5Err(t, "post_mul_eq", `package main
fn f(i32 n) {
    for i32 i = 1; i < n; i *= 1 {
    }
}
fn main() i32 { return 0 }`, Options{}, "cannot prove loop termination")

	expectR5Err(t, "post_div_eq", `package main
fn f(i32 n) {
    for i32 i = 10; i > n; i /= 2 {
    }
}
fn main() i32 { return 0 }`, Options{}, "cannot prove loop termination")

	expectR5Err(t, "post_mod_eq", `package main
fn f(i32 n) {
    for i32 i = 1; i < n; i %= 10 {
    }
}
fn main() i32 { return 0 }`, Options{}, "cannot prove loop termination")

	expectR5Err(t, "post_multi_assign_loop_var", `package main
fn pair() (i32 x, i32 y) {
    x = 0
    y = 0
    return
}
fn f(i32 n) {
    i32 a = 0
    for i32 i = 0; i < n; i, a = pair() {
    }
    _ = a
}
fn main() i32 { return 0 }`, Options{}, "cannot prove loop termination")

	expectR5Err(t, "post_bound_advancing_inc", `package main
fn f(i32 x) {
    for i32 i = 0; i < x; x++ {
        _ = i
    }
}
fn main() i32 { return 0 }`, Options{}, "cannot prove loop termination")

	expectR5Err(t, "post_bound_advancing_plus_eq", `package main
fn f(i32 x) {
    for i32 i = 0; i < x; x += 1 {
        _ = i
    }
}
fn main() i32 { return 0 }`, Options{}, "cannot prove loop termination")
}
