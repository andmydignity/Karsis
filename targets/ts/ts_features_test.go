package ts_test

import (
	"testing"

	"karsis/internal/testkit"
	"karsis/targets/ts"
)

func TestTSAtomicModuleSupported(t *testing.T) {
	b := &ts.Backend{}
	if !b.Stdlib().SupportsModule("atomic") {
		t.Fatal("expected ts backend to support atomic module")
	}
}

func TestTSLabeledLoopsAndTry(t *testing.T) {
	src := `package main

enum Err { OK, FAIL }

fn getVal(i32 x) (i32, Err) {
    return {x, Err.OK}
}

fn run(i32 n) (i32, Err) {
    i32 sum = 0
outer:
    for i := 0; i < n; i++ {
        for j := 0; j < n; j++ {
            if j == 1 {
                continue outer
            }
            v := try getVal(i)
            if v >= 0 && v < 100 && sum < 100 {
                sum += v
            }
            if sum > 10 {
                break outer
            }
        }
    }
    return {sum, Err.OK}
}

fn main() i32 {
    _, _ = run(5)
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"outer: for",
		"continue outer;",
		"break outer;",
		"!== 0",
	)
}

func TestTSTimeDeadlineAndAtomicBool(t *testing.T) {
	src := `package main
import "std/time"
import "std/atomic"

fn main() i32 {
    d0 := time.noDeadline()
    _ = d0.expired()
    _, _ = d0.remaining()
    d1 := time.after(time.from[time.MS](100))
    _ = d1.expired()

    atomic.Bool b = atomic.Bool(true)
    b.store(false)
    old := b.swap(true)
    cur := b.load()
    _ = old
    _ = cur
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"rt.karsisTimeNoDeadline()",
		"rt.karsisTimeAfter(",
		"rt.karsisDeadlineExpired(",
		"rt.karsisDeadlineRemaining(",
		"rt.KarsisAtomicBool",
		"rt.karsisAtomicBoolLoad(",
		"rt.karsisAtomicBoolStore(",
		"rt.karsisAtomicBoolSwap(",
	)
}
