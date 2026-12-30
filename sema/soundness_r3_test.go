package sema

import (
	"strings"
	"testing"

	"karsis/syntax"
)

func expectR3Err(t *testing.T, name, src string, opts Options, substr string) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		semaCovExpectErr(t, src, opts, substr)
	})
}

func expectR3OK(t *testing.T, name, src string, opts Options) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		semaCovExpectOK(t, src, opts)
	})
}

// Bug 1: for loops with s.Post != nil must reject disjunction || anywhere in s.Cond.
func TestSoundnessR3ForPostDisjunction(t *testing.T) {
	expectR3Err(t, "for_post_right_side_or", `package main
fn f(bool flag) {
    for i32 i = 0; i < 10 && (flag || i < 5); i++ {
    }
}
fn main() i32 { return 0 }`, Options{}, "disjunction")

	expectR3Err(t, "for_post_nested_or", `package main
fn f(bool a, bool b) {
    for i32 i = 0; i < 10 && i >= 0 && (a || b); i++ {
    }
}
fn main() i32 { return 0 }`, Options{}, "disjunction")

	expectR3OK(t, "for_post_conjunction_ok", `package main
fn f(bool flag) {
    for i32 i = 0; i < 10 && flag; i++ {
    }
}
fn main() i32 { return 0 }`, Options{})
}

// Bug 2: midpoint progress checking must reject hi = mid for LE, GT, GE, and signed unknown lo.
func TestSoundnessR3MidpointProgress(t *testing.T) {
	// Direct helper tests
	midAssignBody := &syntax.BlockStmt{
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
				LHS: []syntax.Expr{&syntax.IdentExpr{Name: "hi"}},
				Op:  syntax.ASSIGN,
				RHS: &syntax.IdentExpr{Name: "mid"},
			},
		},
	}
	if bodyHasValidProgressWithMid(midAssignBody, "lo", "hi", syntax.LE, true) {
		t.Fatalf("hi = mid must be rejected for LE even when operands are non-negative")
	}
	if bodyHasValidProgressWithMid(midAssignBody, "lo", "hi", syntax.GT, true) {
		t.Fatalf("hi = mid must be rejected for GT")
	}
	if bodyHasValidProgressWithMid(midAssignBody, "lo", "hi", syntax.GE, true) {
		t.Fatalf("hi = mid must be rejected for GE")
	}
	if bodyHasValidProgressWithMid(midAssignBody, "lo", "hi", syntax.LT, false) {
		t.Fatalf("hi = mid must be rejected when allowMidBoundAssign is false")
	}
	if !bodyHasValidProgressWithMid(midAssignBody, "lo", "hi", syntax.LT, true) {
		t.Fatalf("hi = mid should be accepted for LT when operands are non-negative")
	}

	// End-to-end: LE with hi = mid must be rejected even for unsigned size_t.
	expectR3Err(t, "midpoint_le_unsigned_err", `package main
fn f(usize lo, usize hi, bool goRight) {
    for lo <= hi {
        usize mid = lo + (hi - lo) / 2
        if goRight {
            lo = mid + 1
        } else {
            hi = mid
        }
    }
}
fn main() i32 { return 0 }`, Options{}, "no progressing update")

	// End-to-end: LT with signed lo that may be negative must be rejected for hi = mid.
	expectR3Err(t, "midpoint_lt_signed_neg_err", `package main
fn f(i32 lo, i32 hi, bool goRight) {
    for lo < hi {
        i32 mid = lo + (hi - lo) / 2
        if goRight {
            lo = mid + 1
        } else {
            hi = mid
        }
    }
}
fn main() i32 { return 0 }`, Options{}, "no progressing update")

	// End-to-end: LT with signed lo provably >= 0 is accepted.
	expectR3OK(t, "midpoint_lt_signed_nonneg_ok", `package main
fn f(i32 hi, bool goRight) {
    i32 lo = 0
    for lo < hi {
        i32 mid = lo + (hi - lo) / 2
        if goRight {
            lo = mid + 1
        } else {
            hi = mid
        }
    }
}
fn main() i32 { return 0 }`, Options{})

	// End-to-end: LT with hi = mid - 1 is accepted even for signed lo.
	expectR3OK(t, "midpoint_lt_minus_one_ok", `package main
fn f(i32 lo, i32 hi, bool goRight) {
    for lo < hi {
        i32 mid = lo + (hi - lo) / 2
        if goRight {
            lo = mid + 1
        } else {
            hi = mid - 1
        }
    }
}
fn main() i32 { return 0 }`, Options{})
}

// Bug 3: NoEscape bypasses via composite literals, slice/conversion/deref, and multi-assign.
func TestSoundnessR3NoEscapeBypasses(t *testing.T) {
	expectR3Err(t, "return_struct_wrapping_noescape_ptr", `package main
struct Node { i32 v }
struct Holder { Node* p }
fn f(slot[Node] s, slot.Handle h) Holder {
    Node dummy = Node{0}
    s.with(h, p) {
        return Holder{p}
    }
    return Holder{&dummy}
}
fn main() i32 { return 0 }`, Options{IsKarex: true}, "cannot escape")

	expectR3Err(t, "return_array_wrapping_noescape_ptr", `package main
struct Node { i32 v }
struct Holder { Node* p }
fn f(slot[Node] s, slot.Handle h) {
    Node dummy = Node{0}
    [1]Holder arr = [1]Holder{Holder{&dummy}}
    s.with(h, p) {
        arr = [1]Holder{Holder{p}}
    }
    _ = arr
}
fn main() i32 { return 0 }`, Options{IsKarex: true}, "cannot escape")

	expectR3Err(t, "assign_outer_struct_wrapping_noescape_ptr", `package main
struct Node { i32 v }
struct Holder { Node* p }
fn f(slot[Node] s, slot.Handle h) {
    Node dummy = Node{0}
    Holder outer = Holder{&dummy}
    s.with(h, p) {
        outer = Holder{p}
    }
    _ = outer
}
fn main() i32 { return 0 }`, Options{IsKarex: true}, "cannot escape")

	expectR3Err(t, "var_alias_struct_then_return", `package main
struct Node { i32 v }
struct Holder { Node* p }
fn f(slot[Node] s, slot.Handle h) Holder {
    Node dummy = Node{0}
    s.with(h, p) {
        Holder holder = Holder{p}
        return holder
    }
    return Holder{&dummy}
}
fn main() i32 { return 0 }`, Options{IsKarex: true}, "cannot escape")

	// Direct unit test for SliceExpr, ConversionExpr, UnaryExpr{STAR}, CompositeLitExpr unwrapping.
	sc := &scope{vars: map[string]*varBinding{
		"p": {Name: "p", NoEscape: true},
	}}
	if name, ok := isNoEscapePtrExpr(&syntax.SliceExpr{Target: &syntax.IdentExpr{Name: "p"}}, sc); !ok || name != "p" {
		t.Fatalf("expected SliceExpr of noescape var to be detected")
	}
	if name, ok := isNoEscapePtrExpr(&syntax.ConversionExpr{Expr: &syntax.IdentExpr{Name: "p"}}, sc); !ok || name != "p" {
		t.Fatalf("expected ConversionExpr of noescape var to be detected")
	}
	if name, ok := isNoEscapePtrExpr(&syntax.UnaryExpr{Op: syntax.STAR, Operand: &syntax.IdentExpr{Name: "p"}}, sc); !ok || name != "p" {
		t.Fatalf("expected UnaryExpr{STAR} of noescape var to be detected")
	}
	if name, ok := isNoEscapePtrExpr(&syntax.CompositeLitExpr{Elems: []syntax.Expr{&syntax.IdentExpr{Name: "p"}}}, sc); !ok || name != "p" {
		t.Fatalf("expected CompositeLitExpr of noescape var to be detected")
	}
}

// Bug 4: checkSubstTiled must recurse into wrapped types, and isDisallowedTiledFieldType must recurse into Nullable.
func TestSoundnessR3TiledValidation(t *testing.T) {
	c := &Checker{prog: &CheckedProgram{Opts: Options{IsKarex: true}}}
	badElem := &Type{
		Kind: Struct,
		Name: "Bad",
		StructInfo: &StructType{
			Fields: []StructField{
				{Name: "p", Type: MakeNullable(MakePointer(TI32, false))},
			},
		},
	}
	if !isDisallowedTiledFieldType(MakeNullable(MakePointer(TI32, false))) {
		t.Fatalf("expected ?*i32 to be disallowed in tiled struct fields")
	}
	if !isDisallowedTiledFieldType(MakeNullable(MakeVec(TI32, false))) {
		t.Fatalf("expected ?vec[i32] to be disallowed in tiled struct fields")
	}
	if isDisallowedTiledFieldType(MakeNullable(TI32)) {
		t.Fatalf("expected ?i32 to be allowed in tiled struct fields")
	}
	// Wrapped tiled array inside a pointer/view/nullable must be validated by checkSubstTiled.
	tiledArr := MakeArray(badElem, 4)
	tiledArr.Tiled = true
	wrapped := MakeNullable(MakeView(tiledArr, false))
	c.checkSubstTiled(syntax.Pos{Line: 1}, wrapped)
	found := false
	for _, err := range c.errors {
		if strings.Contains(err.Msg, "unsupported type") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected checkSubstTiled to report unsupported field type for wrapped tiled array, got: %v", c.errors)
	}
}

// Bug 5: ContinueStmt must guard nil/Bot vraState and propagate post-defer state to loop back-edge.
func TestSoundnessR3ContinueDefers(t *testing.T) {
	// Must not panic when continue runs after an unreachable/return statement (Bot vraState).
	expectR3OK(t, "continue_after_unreachable_no_panic", `package main
fn f() {
    for i32 i = 0; i < 5; i++ {
        if i == 2 {
            return
            continue
        }
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true})

	// Defer on continue must be joined into the next loop iteration's VRA state.
	expectR3Err(t, "continue_defer_sets_zero_div", `package main
fn f() {
    i32 d = 1
    for i32 i = 0; i < 5; i++ {
        defer { d = 0 }
        if i == 0 {
            continue
        }
        i32 x = 10 / d
        _ = x
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove non-zero divisor")
}
