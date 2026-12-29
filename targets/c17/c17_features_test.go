package c17_test

import (
	"testing"
)

func TestC17LabeledLoopsWithDefer(t *testing.T) {
	src := `package main
import "io"

void mark(int x) {
    if x == 1 {
        _ = io.print("D")
    } else if x == 2 {
        _ = io.print("B")
    }
}

int main() {
    int acc = 0
outer:
    for i := 0; i < 3; i++ {
        defer mark(1)
        for j := 0; j < 3; j++ {
            defer mark(2)
            if j == 1 && i < 2 {
                continue outer
            }
            if i == 2 && j == 0 {
                break outer
            }
            if acc < 10 {
                acc += 1
            }
        }
    }
    if acc != 2 {
        return 1
    }
    return 0
}
`
	code, stdout, stderr := r3CompileAndRunStdin(t, src, "")
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stdout=%q stderr=%q)", code, stdout, stderr)
	}
	// i=0,j=0: acc=1, B; i=0,j=1: continue outer -> B, D
	// i=1,j=0: acc=2, B; i=1,j=1: continue outer -> B, D
	// i=2,j=0: break outer -> B, D
	want := "BBDBBDBD"
	if stdout != want {
		t.Fatalf("expected stdout %q, got %q", want, stdout)
	}
}

func TestC17TryErrorPropagationWithDefer(t *testing.T) {
	src := `package main
import "io"

enum Err { OK, FAIL }

void logDefer() {
    _ = io.print("D")
}

(int, Err) maybe(int x) {
    require: x >= -100, x <= 100
    if x < 0 {
        return {0, Err.FAIL}
    }
    return {x * 2, Err.OK}
}

Err mustBePos(int x) {
    if x < 0 {
        return Err.FAIL
    }
    return Err.OK
}

(int, Err) run(int x) {
    require: x >= -100, x <= 100
    defer logDefer()
    try mustBePos(x)
    v := try maybe(x)
    if v < 1000 {
        return {v + 1, Err.OK}
    }
    return {v, Err.OK}
}

int main() {
    v1, e1 := run(5)
    if e1 != Err.OK || v1 != 11 {
        return 1
    }
    v2, e2 := run(-1)
    if e2 != Err.FAIL || v2 != 0 {
        return 2
    }
    return 0
}
`
	code, stdout, stderr := r3CompileAndRunStdin(t, src, "")
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stdout=%q stderr=%q)", code, stdout, stderr)
	}
	if stdout != "DD" {
		t.Fatalf("expected stdout %q, got %q", "DD", stdout)
	}
}

func TestC17TimeDeadlineAndAtomicBool(t *testing.T) {
	src := `package main
import "time"
import "atomic"

int main() {
    d0 := time.noDeadline()
    if d0.expired() {
        return 1
    }
    rem0, has0 := d0.remaining()
    if has0 || !rem0.isZero() {
        return 2
    }

    d1 := time.after(time.from[time.MS](500))
    if d1.expired() {
        return 3
    }
    rem1, has1 := d1.remaining()
    if !has1 || rem1.isZero() {
        return 4
    }

    atomic.Bool flag = atomic.Bool(false)
    if flag.load() {
        return 5
    }
    flag.store(true)
    if !flag.load() {
        return 6
    }
    old := flag.swap(false)
    if !old || flag.load() {
        return 7
    }
    return 0
}
`
	code, stdout, stderr := r3CompileAndRunStdin(t, src, "")
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stdout=%q stderr=%q)", code, stdout, stderr)
	}
}
