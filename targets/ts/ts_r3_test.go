package ts_test

import (
	"testing"

	"karsis/internal/testkit"
)

func TestR3CompoundAssignAndBindLHS(t *testing.T) {
	src := `package main

struct Counter {
    ui32 val
    bitset[32] flags
}

void bumpView(view[bitset[32]] v) {
    require: v.len > 0
    v[0] ^= bitset[32](3)
    v[0] >>= 1
}

int main() {
    bitset[32] b = bitset[32](ui32(0x80000000))
    bitset[32] br = b >> 1
    b &= bitset[32](0xff)
    b |= bitset[32](0x01)
    b ^= bitset[32](0x02)
    b <<= 1
    b >>= 1

    [2]bitset[32] arr = [2]bitset[32]{bitset[32](10), bitset[32](20)}
    arr[0] |= bitset[32](5)
    arr[1] >>= 1
    bumpView(arr)

    Counter c = Counter{8, bitset[32](ui32(0x80000000))}
    Counter* cp = &c
    cp.flags ^= bitset[32](2)
    cp.flags >>= 1

    _ = br
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src, testkit.Karex())
	assertContainsAll(t, mainTS,
		">>> 1",
		"rt.karsisRef(",
		".value",
	)
}

func TestR3Bitset64XorshiftAndMasking(t *testing.T) {
	src := `package main

bitset[64] xorshift64(bitset[64] x) {
    x ^= x << 13
    x ^= x >> 7
    x ^= x << 17
    return x
}

bitset[32] mix32(bitset[32] x) {
    x ^= x << 13
    x ^= x >> 17
    x ^= x << 5
    return x
}

bitset[16] mix16(bitset[16] x) {
    x ^= x << 3
    x ^= x >> 5
    return x
}

int main() {
    bitset[64] s64 = bitset[64](ui64(88172645463325252))
    bitset[64] r64 = xorshift64(s64)
    bitset[64] inv64 = ~r64
    bitset[32] s32 = bitset[32](ui32(2463534242))
    bitset[32] r32 = mix32(s32)
    bitset[16] s16 = bitset[16](ui16(0x1234))
    bitset[16] r16 = mix16(s16)
    _ = inv64; _ = r32; _ = r16
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"BigInt.asUintN(64,",
		">>> 0)",
		">>> 17",
		"0xffff",
	)
}

func TestR3OSArgsAndCKeywords(t *testing.T) {
	src := `package main
import os
import io

int main() {
    size_t n = os.argc()
    if n > 0 {
        buf := [64]char{}
        got, err := os.argv(0, buf)
        if err == io.Err.OK {
            _ = got
        }
    }
    int template = 1
    int namespace = 2
    int virtual = 3
    int class = 4
    int delete = 5
    int new = 6
    _ = template; _ = namespace; _ = virtual; _ = class; _ = delete; _ = new
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"rt.karsisOSArgc()",
		"rt.karsisOSArgv(0, rt.karsisViewFromArray(buf))",
		"let k_class:",
		"let k_delete:",
		"let k_new:",
	)
}

func TestR3NullableNilEquality(t *testing.T) {
	src := `package main

i32 check(i32? opt) {
    if opt == NIL {
        return -1
    }
    if opt != NIL {
        return 1
    }
    if NIL == opt {
        return -2
    }
    if NIL != opt {
        return 2
    }
    return 0
}

int main() {
    i32? a = NIL
    i32 r = check(a)
    _ = r
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"(!(opt).valid)",
		"((opt).valid)",
	)
}

func TestR3Bitset64ZeroAndTimeUnits(t *testing.T) {
	src := `package main
import time

int main() {
    bitset[64] flags = bitset[64](0)
    time.Instant ts = time.now()
    ui64 ns = ts.elapsed().to[time.NS]()
    ui64 us = ts.elapsed().to[time.US]()
    ui64 ms = ts.elapsed().to[time.MS]()
    ui64 sec = ts.elapsed().to[time.SEC]()
    _ = flags; _ = ns; _ = us; _ = ms; _ = sec
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	assertContainsAll(t, mainTS,
		"BigInt.asUintN(64, 0n)",
		", 1n)",
		", 1000n)",
		", 1000000n)",
		", 1000000000n)",
	)
}
