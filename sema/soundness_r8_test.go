package sema

import (
	"strings"
	"testing"

	"karsis/syntax"
)

func expectR8Err(t *testing.T, name, src string, opts Options, substr string) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		semaCovExpectErr(t, src, opts, substr)
	})
}

func expectR8OK(t *testing.T, name, src string, opts Options) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		semaCovExpectOK(t, src, opts)
	})
}

// Bug 1: immut bypass via mutating method calls on nested struct fields.
func TestSoundnessR8ImmutNestedStructMethod(t *testing.T) {
	expectR8Err(t, "immut_param_nested_struct_mut_method", `package main
struct Inner {
    i32 x
    fn inc() { this.x += 1 }
}
struct Outer {
    Inner inner
}
fn bad(immut Outer o) {
    o.inner.inc()
}
fn main() i32 { return 0 }`, Options{}, "cannot call mutating method")

	expectR8Err(t, "immut_local_nested_struct_mut_method", `package main
struct Inner {
    i32 x
    fn inc() { this.x += 1 }
}
struct Outer {
    Inner inner
}
fn bad() {
    immut Outer o = Outer{Inner{1}}
    o.inner.inc()
}
fn main() i32 { return 0 }`, Options{}, "cannot call mutating method")

	expectR8Err(t, "immut_ptr_nested_struct_mut_method", `package main
struct Inner {
    i32 x
    fn inc() { this.x += 1 }
}
struct Outer {
    Inner inner
}
fn bad(immut Outer* p) {
    p.inner.inc()
}
fn main() i32 { return 0 }`, Options{}, "cannot call mutating method")

	expectR8Err(t, "immut_struct_ptr_field_mut_method", `package main
struct Inner {
    i32 x
    fn inc() { this.x += 1 }
}
struct Outer {
    Inner* p
}
fn bad(immut Outer o) {
    o.p.inc()
}
fn main() i32 { return 0 }`, Options{}, "cannot call mutating method")

	expectR8Err(t, "immut_method_recv_nested_struct_mut_method", `package main
struct Inner {
    i32 x
    fn inc() { this.x += 1 }
}
struct Outer {
    Inner inner
    fn bad() immut { this.inner.inc() }
}
fn main() i32 { return 0 }`, Options{}, "cannot call mutating method")

	expectR8OK(t, "immut_nested_struct_immut_method", `package main
struct Inner {
    i32 x
    fn get() i32 immut { return this.x }
}
struct Outer {
    Inner inner
}
fn ok(immut Outer o) i32 {
    return o.inner.get()
}
fn main() i32 { return 0 }`, Options{})

	expectR8OK(t, "value_copied_nested_struct_mut_method", `package main
struct Inner {
    i32 x
    fn inc() { this.x += 1 }
}
struct Outer {
    Inner inner
}
fn ok(immut Outer o) i32 {
    Inner copy = o.inner
    copy.inc()
    return copy.x
}
fn main() i32 { return 0 }`, Options{})
}

// Bug 2: Unsound DBM corruption on named multi-return swap.
func TestSoundnessR8NamedMultiReturnSwap(t *testing.T) {
	expectR8Err(t, "swap_must_not_prove_b_eq_a", `package main
fn swap(i32 x, i32 y) (i32 a, i32 b) {
    require x < y
    ensure b == a
    a = x
    b = y
    return {b, a}
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "ensure postcondition")

	expectR8OK(t, "disjoint_named_multi_return_keeps_diff", `package main
fn pair(i32 x, i32 y) (i32 a, i32 b) {
    require x < y
    ensure a == x
    ensure b == y
    return {x, y}
}
fn main() i32 { return 0 }`, Options{VRACheck: true})
}

// Bug 3: Termination check hole for conjunction loop conditions with s.Post != nil.
func TestSoundnessR8ConjunctionPostTermination(t *testing.T) {
	expectR8Err(t, "conjunction_post_wrong_direction_second", `package main
fn bad(i32 n, i32 j) {
    i32 i = 0
    for ; i < n && j > 0; j++ {
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove loop termination")

	expectR8Err(t, "conjunction_post_wrong_direction_first", `package main
fn bad(i32 n, i32 j) {
    i32 i = 0
    for ; i < n && j > 0; i-- {
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove loop termination")

	expectR8OK(t, "conjunction_post_right_direction", `package main
fn ok(i32 n, i32 j) {
    require j >= 0
    i32 i = 0
    for ; i < n && j > 0; j-- {
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true})
}

// Bug 4: Termination check bypass for conjunction & chained-comparison loop conditions.
func TestSoundnessR8ChainedAndConjunctionTermination(t *testing.T) {
	expectR8Err(t, "conjunction_no_post_wrong_direction", `package main
fn bad(i32 n, i32 m) {
    i32 i = 0
    i32 j = 0
    for i < n && j < m {
        i--
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove loop termination")

	expectR8Err(t, "chained_cmp_no_post_self_assign", `package main
fn bad(i32 n) {
    i32 i = 0
    for 0 <= i < n {
        i = i
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove loop termination")

	expectR8Err(t, "chained_cmp_post_wrong_direction", `package main
fn bad(i32 n) {
    i32 i = 0
    for ; 0 <= i < n; i-- {
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true}, "cannot prove loop termination")

	expectR8OK(t, "chained_cmp_no_post_progresses", `package main
fn ok(i32 n) {
    i32 i = 0
    for 0 <= i < n {
        i++
    }
}
fn main() i32 { return 0 }`, Options{VRACheck: true})
}

// Bug 5: Borrow-freeze and transitive no-aliasing bypass for box constructed via constructor call.
func TestSoundnessR8BoxCtorBorrowFreeze(t *testing.T) {
	expectR8Err(t, "box_lit_freezes_borrowed_var", `package main
box Holder {
    i32* p
}
fn bad() {
    i32 x = 1
    Holder h = Holder{&x}
    x = 2
}
fn main() i32 { return 0 }`, Options{}, "borrow-freeze violation")

	expectR8Err(t, "box_lit_transitive_no_aliasing", `package main
box Holder {
    i32* p
}
fn take(Holder h, i32* q) {
}
fn bad() {
    i32 x = 1
    Holder h = Holder{&x}
    take(h, &x)
}
fn main() i32 { return 0 }`, Options{}, "alias")

	t.Run("box_ctor_records_borrow_and_freezes", func(t *testing.T) {
		pType := MakePointer(TI32, false)
		boxST := &StructType{
			IsBox:  true,
			Fields: []StructField{{Name: "p", Type: pType}},
		}
		boxT := &Type{Kind: Box, Name: "Holder", StructInfo: boxST}
		si := &StructInstance{
			Type: boxT,
			Decl: &syntax.StructDecl{
				Name:  "Holder",
				IsBox: true,
				Ctor: &syntax.CtorDecl{
					Params: []syntax.Param{{Name: "p"}},
				},
			},
			CtorParams: []ParamInfo{
				{Name: "p", Type: pType},
			},
		}
		prog := &CheckedProgram{
			ExprTypes:   map[syntax.Expr]*Type{},
			CallTargets: map[*syntax.CallExpr]*CallTarget{},
		}
		c := &Checker{prog: prog}
		arg := &syntax.UnaryExpr{Op: syntax.AMP, Operand: &syntax.IdentExpr{Name: "x"}}
		call := &syntax.CallExpr{
			Callee: &syntax.IdentExpr{Name: "Holder"},
			Args:   []syntax.CallArg{{Expr: arg}},
		}
		prog.CallTargets[call] = &CallTarget{Kind: CallCtor, StructInst: si}
		sc := &scope{vars: map[string]*varBinding{
			"x": {Name: "x", Type: TI32},
		}}

		c.recordBorrow("h", call, boxT, false, syntax.Pos{}, sc)
		if len(sc.borrows) != 1 || sc.borrows[0].holder != "h" || sc.borrows[0].root != "x" || !sc.borrows[0].isMut {
			t.Fatalf("expected mutable borrow of x by h from CallCtor, got %+v", sc.borrows)
		}
		c.checkBorrowFreeze(syntax.Pos{}, borrowRef{root: "x"}, true, true, sc)
		found := false
		for _, err := range c.errors {
			if strings.Contains(err.Msg, "borrow-freeze violation") {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected borrow-freeze violation after CallCtor borrow, got %+v", c.errors)
		}
	})
}

// Bug 6: Constructor definite-assignment check skips ForStmt.Init and ForStmt.Post.
func TestSoundnessR8CtorForInitPostDefAssign(t *testing.T) {
	expectR8Err(t, "ctor_for_init_reads_unassigned", `package main
struct S {
    i32 x
    S() {
        for i32 i = this.x; i < 3; i++ {
        }
        this.x = 1
    }
}
fn main() i32 { return 0 }`, Options{}, "before it is definitely assigned")

	expectR8Err(t, "ctor_for_post_reads_unassigned", `package main
struct S {
    i32 x
    S() {
        for i32 i = 0; i < 3; i += this.x {
        }
        this.x = 1
    }
}
fn main() i32 { return 0 }`, Options{}, "before it is definitely assigned")

	expectR8OK(t, "ctor_for_init_assigns_before_use", `package main
struct S {
    i32 x
    S(i32 n) {
        for this.x = 0; n > 0; n-- {
        }
    }
}
fn main() i32 { return 0 }`, Options{})
}
