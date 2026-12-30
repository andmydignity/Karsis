package ts_test

import (
	"strings"
	"testing"

	"karsis/internal/testkit"
)

func TestTSExprGapsEndToEnd(t *testing.T) {
	src := `package main
import std/time

struct Pair {
    i32 a
    i32 b
}

fn main() {
    // pointer auto-deref
    i32 v = 10
    i32* p = &v
    i32 dv = v
    _ = p

    // arr[:n]
    [4]i32 arr = [4]i32{1, 2, 3, 4}
    view[i32] sl = arr[:2]

    // Nullable / Bitset composite lit
    i32? opt = i32?{}
    bitset[16] bs = bitset[16]{}
    _ = opt
    _ = bs

    // sizeof / alignof
    usize sz = sizeof(i32)
    usize al = alignof(i64)
    _ = sz
    _ = al

    // default struct lit
    Pair pr = Pair{1, 2}
    _ = pr

    // CallConv bigint lit (-/+ and non-lit)
    i64 neg = i64(-5)
    u64 pos = u64(+7)
    i64 nonLit = i64(dv)
    _ = neg
    _ = pos
    _ = nonLit

    // AutoDeref builtin method
    time.Duration d = time.from[time.NS](0)
    time.Duration* pd = &d
    bool z = pd.isZero()
    _ = z

    _ = sl
    return
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	for _, want := range []string{
		"offset: 0",
		"karsisNone(",
		"new Pair(1, 2)",
		"BigInt.asIntN(64, -5n)",
		"BigInt.asUintN(64, 7n)",
		"karsisDurationIsZero(",
	} {
		if !strings.Contains(mainTS, want) {
			t.Errorf("expected %q in main.ts:\n%s", want, mainTS)
		}
	}
}

func TestTSStmtGapsEndToEnd(t *testing.T) {
	src := `package main
import std/os

fn pair() (i32, i32) {
    return {1, 2}
}

fn retWithEnsure(i32 x) (i32 res) {
    require x >= 0
    ensure res >= 0
    i32 touched = 0
    defer {
        touched = 1
    }
    _ = touched
    return x
}

fn main() {
    // multi-return assign into Vec/Slot index
    vec[i32] v = vec[i32]{0, 0}
    slot[i32] s = slot[i32]{}
    h := s.insert(0)
    v[0], s[h] = pair()

    // for i in lo..hi mixed bigint/non-bigint bounds
    i64 sum = 0
    for i := range 0..i64(4) {
        if sum < 1000 {
            sum += i
        }
    }
    _ = sum

    i32 r = retWithEnsure(3)
    if r != 3 {
        os.exit(1)
    }
    return
}
`
	mainTS, _, _ := testkit.EmitTS(t, src, testkit.Karex())
	for _, want := range []string{
		".set(",
		"BigInt(0)",
		"ensure contract violated",
	} {
		if !strings.Contains(mainTS, want) {
			t.Errorf("expected %q in main.ts:\n%s", want, mainTS)
		}
	}
}
