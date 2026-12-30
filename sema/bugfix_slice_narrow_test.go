package sema

import (
	"testing"
)

func TestSliceTiledContainerRejected(t *testing.T) {
	semaCovExpectErr(t, `package main
struct P {
	i32 x
	i32 y
}
fn main() i32 {
	tiled [4]P a = [4]P{}
	_ = a[0:2]
	return 0
}`, Options{}, "cannot slice tiled container")

	semaCovExpectErr(t, `package main
struct P {
	i32 x
	i32 y
}
fn main() i32 {
	tiled vec[P] v = vec[P]{}
	_ = v[0:1]
	return 0
}`, Options{}, "cannot slice tiled container")

	semaCovExpectErr(t, `package main
fn main() i32 {
	tiled [4]i32 a = [4]i32{1, 2, 3, 4}
	_ = a[0:4]
	return 0
}`, Options{}, "cannot slice tiled container")

	semaCovExpectErr(t, `package main
fn main() i32 {
	tiled vec[i32] v = vec[i32]{}
	_ = v[0:2]
	return 0
}`, Options{}, "cannot slice tiled container")
}

func TestNullableNarrowingInValuePositions(t *testing.T) {
	// GUIDE.md useOpt pattern
	semaCovExpectOK(t, `package main
fn useOpt(i32? x) {
	if x != nil {
		i32 y = x + 1
		_ = y
	}
}
fn main() i32 {
	i32? v = 42
	useOpt(v)
	return 0
}`, Options{})

	// Value positions: init, assign, call arg, return, arithmetic, unary, comparisons, field access
	semaCovExpectOK(t, `package main
struct P {
	i32 x
}
fn takeInt(i32 v) i32 {
	return v
}
fn useAll(i32? x, i32? y, P? p, bool? b) i32 {
	i32? opt2 = 5
	if x != nil {
		i32 a = x
		i32 b2 = 1 + x
		i32 c = -x
		i32 d = takeInt(x)
		i32? keep = x
		bool lt = x < 10
		bool cc = 0 < x < 10
		bool eq = x == 5
		_ = a
		_ = b2
		_ = c
		_ = d
		_ = keep
		_ = lt
		_ = cc
		_ = eq
		x = nil
		x = opt2
		if y != nil && x != nil {
			i32 e = x + y
			_ = e
		}
		if p != nil {
			i32 px = p.x
			_ = px
		}
		if b != nil {
			bool nb = !b
			_ = nb
		}
		if x != nil {
			return x
		}
	}
	if x != nil {
		i32 explicit = i32(x)
		return explicit
	}
	return 0
}
fn main() i32 {
	i32? a = 1
	i32? b = 2
	P? p = P{3}
	bool? ok = true
	_ = useAll(a, b, p, ok)
	return 0
}`, Options{})

	// Unnarrowed T? must still be rejected in value positions
	semaCovExpectErr(t, `package main
fn f(i32? x) {
	i32 y = x + 1
	_ = y
}
fn main() i32 { return 0 }`, Options{}, "incompatible operand types")

	semaCovExpectErr(t, `package main
fn f(i32? x) {
	i32 y = x
	_ = y
}
fn main() i32 { return 0 }`, Options{}, "cannot initialize variable")

	semaCovExpectErr(t, `package main
fn take(i32 v) { _ = v }
fn f(i32? x) {
	take(x)
}
fn main() i32 { return 0 }`, Options{}, "cannot pass")

	// Taking address of narrowed T? must still be prohibited
	semaCovExpectErr(t, `package main
fn f(i32? x) {
	if x != nil {
		_ = &x
	}
}
fn main() i32 { return 0 }`, Options{}, "taking the address of nullable type")
}
