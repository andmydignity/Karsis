package c17_test

import (
	"testing"
)

func TestC17LabeledLoopsWithDefer(t *testing.T) {
	src := `package main
import "std/io"
import "std/os"

fn mark(i32 x) {
    if x == 1 {
        _ = io.print("D")
    } else if x == 2 {
        _ = io.print("B")
    }
}

fn main() {
    i32 acc = 0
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
        os.exit(1)
    }
    return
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
import "std/io"
import "std/os"

enum Err { OK, FAIL }

fn logDefer() {
    _ = io.print("D")
}

fn maybe(i32 x) (i32, Err) {
    require x >= -100, x <= 100
    if x < 0 {
        return {0, Err.FAIL}
    }
    return {x * 2, Err.OK}
}

fn mustBePos(i32 x) Err {
    if x < 0 {
        return Err.FAIL
    }
    return Err.OK
}

fn run(i32 x) (i32, Err) {
    require x >= -100, x <= 100
    defer logDefer()
    try mustBePos(x)
    v := try maybe(x)
    if v < 1000 {
        return {v + 1, Err.OK}
    }
    return {v, Err.OK}
}

fn main() {
    v1, e1 := run(5)
    if e1 != Err.OK || v1 != 11 {
        os.exit(1)
    }
    v2, e2 := run(-1)
    if e2 != Err.FAIL || v2 != 0 {
        os.exit(2)
    }
    return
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
import "std/time"
import "std/atomic"
import "std/os"

fn main() {
    d0 := time.noDeadline()
    if d0.expired() {
        os.exit(1)
    }
    rem0, has0 := d0.remaining()
    if has0 || !rem0.isZero() {
        os.exit(2)
    }

    d1 := time.after(time.from[time.MS](500))
    if d1.expired() {
        os.exit(3)
    }
    rem1, has1 := d1.remaining()
    if !has1 || rem1.isZero() {
        os.exit(4)
    }

    atomic.Bool flag = atomic.Bool(false)
    if flag.load() {
        os.exit(5)
    }
    flag.store(true)
    if !flag.load() {
        os.exit(6)
    }
    old := flag.swap(false)
    if !old || flag.load() {
        os.exit(7)
    }

    c0 := time.cancelNone()
    if c0.cancelled() || c0.expired() || c0.done() {
        os.exit(8)
    }
    crem0, chas0 := c0.remaining()
    if chas0 || !crem0.isZero() {
        os.exit(9)
    }

    c1 := time.cancelWithDeadline(d1)
    if c1.cancelled() || c1.expired() || c1.done() {
        os.exit(10)
    }
    crem1, chas1 := c1.remaining()
    if !chas1 || crem1.isZero() {
        os.exit(11)
    }

    c2 := time.cancelWithFlag(d1, &flag)
    if c2.done() {
        os.exit(12)
    }
    flag.store(true)
    if !c2.cancelled() || !c2.done() {
        os.exit(13)
    }
    crem2, chas2 := c2.remaining()
    if chas2 || !crem2.isZero() {
        os.exit(14)
    }
    return
}
`
	code, stdout, stderr := r3CompileAndRunStdin(t, src, "")
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stdout=%q stderr=%q)", code, stdout, stderr)
	}
}
