package sema

import (
	"testing"
)

func TestSliceTiledContainerRejected(t *testing.T) {
	semaCovExpectErr(t, `package main
struct P {
	int x
	int y
}
int main() {
	tiled [4]P a = [4]P{}
	_ = a[0:2]
	return 0
}`, Options{}, "cannot slice tiled container")

	semaCovExpectErr(t, `package main
struct P {
	int x
	int y
}
int main() {
	tiled vec[P] v = vec[P]{}
	_ = v[0:1]
	return 0
}`, Options{}, "cannot slice tiled container")

	semaCovExpectErr(t, `package main
int main() {
	tiled [4]i32 a = [4]i32{1, 2, 3, 4}
	_ = a[0:4]
	return 0
}`, Options{}, "cannot slice tiled container")

	semaCovExpectErr(t, `package main
int main() {
	tiled vec[i32] v = vec[i32]{}
	_ = v[0:2]
	return 0
}`, Options{}, "cannot slice tiled container")
}

func TestNullableNarrowingInValuePositions(t *testing.T) {
	// GUIDE.md useOpt pattern
	semaCovExpectOK(t, `package main
void useOpt(int? x) {
	if x != NIL {
		int y = x + 1
		_ = y
	}
}
int main() {
	int? v = 42
	useOpt(v)
	return 0
}`, Options{})

	// Value positions: init, assign, call arg, return, arithmetic, unary, comparisons, field access
	semaCovExpectOK(t, `package main
struct P {
	int x
}
int takeInt(int v) {
	return v
}
int useAll(int? x, int? y, P? p, bool? b) {
	int? opt2 = 5
	if x != NIL {
		int a = x
		int b2 = 1 + x
		int c = -x
		int d = takeInt(x)
		int? keep = x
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
		x = NIL
		x = opt2
		if y != NIL && x != NIL {
			int e = x + y
			_ = e
		}
		if p != NIL {
			int px = p.x
			_ = px
		}
		if b != NIL {
			bool nb = !b
			_ = nb
		}
		if x != NIL {
			return x
		}
	}
	if x != NIL {
		int explicit = int(x)
		return explicit
	}
	return 0
}
int main() {
	int? a = 1
	int? b = 2
	P? p = P{3}
	bool? ok = true
	_ = useAll(a, b, p, ok)
	return 0
}`, Options{})

	// Unnarrowed T? must still be rejected in value positions
	semaCovExpectErr(t, `package main
void f(int? x) {
	int y = x + 1
	_ = y
}
int main() { return 0 }`, Options{}, "incompatible operand types")

	semaCovExpectErr(t, `package main
void f(int? x) {
	int y = x
	_ = y
}
int main() { return 0 }`, Options{}, "cannot initialize variable")

	semaCovExpectErr(t, `package main
void take(int v) { _ = v }
void f(int? x) {
	take(x)
}
int main() { return 0 }`, Options{}, "cannot pass")

	// Taking address of narrowed T? must still be prohibited
	semaCovExpectErr(t, `package main
void f(int? x) {
	if x != NIL {
		_ = &x
	}
}
int main() { return 0 }`, Options{}, "taking the address of nullable type")
}
