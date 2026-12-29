package sema_test

import (
	"testing"
)

func TestFeaturesLabeledLoops(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "labeled_for_break_continue_ok",
			src: `package main
int main() {
    int sum = 0
outer:
    for i := 0; i < 4; i++ {
        for j := 0; j < 4; j++ {
            if j == 2 {
                continue outer
            }
            sum += i + j
            if sum > 10 {
                break outer
            }
        }
    }
    _ = sum
    return 0
}`,
		},
		{
			name: "labeled_loop_break_ok",
			src: `package main
int main() {
    int n = 0
outer:
    loop {
        for i := 0; i < 3; i++ {
            if n < 10 {
                n += 1
            }
            if i == 1 {
                break outer
            }
        }
    }
    _ = n
    return 0
}`,
		},
		{
			name: "labeled_unknown_label_err",
			src: `package main
int main() {
    for i := 0; i < 3; i++ {
        break missing
    }
    return 0
}`,
			err: "unknown loop label",
		},
		{
			name: "labeled_duplicate_active_label_err",
			src: `package main
int main() {
dup:
    for i := 0; i < 2; i++ {
    dup:
        for j := 0; j < 2; j++ {
            break dup
        }
    }
    return 0
}`,
			err: "duplicate active loop label",
		},
		{
			name: "labeled_continue_exit_defer_err",
			src: `package main
void nop() {}
int main() {
outer:
    for i := 0; i < 2; i++ {
        defer nop()
        for j := 0; j < 2; j++ {
            defer {
                continue outer
            }
        }
    }
    return 0
}`,
			err: "cannot exit defer block",
		},
	})
}

func TestFeaturesTryPropagation(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "try_single_and_multi_ok",
			src: `package main
enum Err { OK, BAD }
Err step() { return Err.OK }
(int, Err) getVal(int x) { return {x, Err.OK} }
(int, Err) run(int x) {
    try step()
    v := try getVal(x)
    return {v, Err.OK}
}
int main() {
    _, _ = run(5)
    return 0
}`,
		},
		{
			name: "try_mismatched_enum_err",
			src: `package main
enum ErrA { OK, A }
enum ErrB { OK, B }
(int, ErrA) fa() { return {1, ErrA.OK} }
ErrB fb() {
    _ = try fa()
    return ErrB.OK
}
int main() {
    _ = fb()
    return 0
}`,
			err: "does not match enclosing function return error type",
		},
		{
			name: "try_enum_without_ok_err",
			src: `package main
enum Color { RED, BLUE }
Color fc() { return Color.RED }
Color g() {
    try fc()
    return Color.BLUE
}
int main() {
    _ = g()
    return 0
}`,
			err: "OK enumerator",
		},
		{
			name: "try_inside_defer_err",
			src: `package main
enum Err { OK, FAIL }
Err step() { return Err.OK }
Err f() {
    defer {
        try step()
    }
    return Err.OK
}
int main() {
    _ = f()
    return 0
}`,
			err: "prohibited inside defer",
		},
		{
			name: "try_inside_contract_err",
			src: `package main
enum Err { OK, FAIL }
(bool, Err) check() { return {true, Err.OK} }
Err f(int x) {
    require: try check()
    _ = x
    return Err.OK
}
int main() {
    _ = f(1)
    return 0
}`,
			err: "prohibited inside contracts",
		},
		{
			name: "try_inside_short_circuit_and_err",
			src: `package main
enum Err { OK, FAIL }
(bool, Err) check() { return {true, Err.OK} }
Err f(bool cond) {
    if cond && try check() {
        return Err.OK
    }
    return Err.OK
}
int main() {
    _ = f(false)
    return 0
}`,
			err: "prohibited inside right-hand side of &&",
		},
		{
			name: "try_inside_short_circuit_or_err",
			src: `package main
enum Err { OK, FAIL }
(bool, Err) check() { return {true, Err.OK} }
Err f(bool cond) {
    if cond || try check() {
        return Err.OK
    }
    return Err.OK
}
int main() {
    _ = f(true)
    return 0
}`,
			err: "prohibited inside right-hand side of ||",
		},
		{
			name: "try_inside_else_if_cond_err",
			src: `package main
enum Err { OK, FAIL }
(bool, Err) check() { return {true, Err.OK} }
Err f(bool cond) {
    if cond {
        return Err.OK
    } else if try check() {
        return Err.OK
    }
    return Err.OK
}
int main() {
    _ = f(true)
    return 0
}`,
			err: "prohibited inside else if condition",
		},
		{
			name: "try_inside_for_cond_err",
			src: `package main
enum Err { OK, FAIL }
(bool, Err) check() { return {false, Err.OK} }
Err f() {
    for try check() {
        break
    }
    return Err.OK
}
int main() {
    _ = f()
    return 0
}`,
			err: "prohibited inside for loop condition",
		},
	})
}

func TestFeaturesTimeDeadlineAndAtomicBool(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "time_deadline_ok",
			src: `package main
import "time"
int main() {
    d0 := time.noDeadline()
    _ = d0.expired()
    _, _ = d0.remaining()
    d1 := time.after(time.from[time.MS](100))
    _ = d1.expired()
    rem, has := d1.remaining()
    _ = rem
    _ = has
    return 0
}`,
		},
		{
			name: "atomic_bool_ok",
			src: `package main
import "atomic"
int main() {
    atomic.Bool flag = atomic.Bool(false)
    flag.store(true)
    old := flag.swap(false)
    cur := flag.load()
    _ = old
    _ = cur
    return 0
}`,
		},
		{
			name: "atomic_bool_immut_store_err",
			src: `package main
import "atomic"
void bad(immut atomic.Bool b) {
    b.store(true)
}
int main() {
    atomic.Bool b = atomic.Bool(false)
    bad(b)
    return 0
}`,
			err: "immut value",
		},
	})
}
