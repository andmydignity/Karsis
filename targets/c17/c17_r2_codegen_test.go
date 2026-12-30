package c17_test

import (
	"strings"
	"testing"

	"karsis/internal/testkit"
)

func TestR2TiledSlotWithAndForRangeC17(t *testing.T) {
	src := `package main
import std/os

struct Item {
    i32 val
    cold i32 tag
}

fn main() {
    tiled slot[Item] s = tiled slot[Item]{}
    h1 := s.insert(Item{10, 100})
    h2 := s.insert(Item{20, 200})
    s.with(h1, elem) {
        elem.val = 15
        elem.tag = 150
    }
    i32 sumVal = 0
    i32 sumTag = 0
    for h, it := range s {
        i32 iv = it.val
        i32 tg = it.tag
        if s.contains(h) && sumVal >= -10000 && sumVal <= 10000 && iv >= -1000 && iv <= 1000 {
            sumVal = sumVal + iv
        }
        if s.contains(h) && sumTag >= -10000 && sumTag <= 10000 && tg >= -1000 && tg <= 1000 {
            sumTag = sumTag + tg
        }
    }
    _ = h2
    if sumVal != 35 || sumTag != 350 {
        os.exit(1)
    }
    return
}
`
	_, stderr, code, sig := testkit.CompileAndRunC(t, src, testkit.Karex())
	if sig || code != 0 {
		t.Fatalf("expected exit 0, got code=%d sig=%v stderr=%q", code, sig, stderr)
	}
}

func TestR2TiledArrayLitCmpForRangeAndHardenedBoundsC17(t *testing.T) {
	src := `package main
import std/os

struct Pair {
    i32 a
    cold i32 b
}

fn main() {
    tiled [4]Pair arr = tiled [4]Pair{Pair{1, 2}, Pair{3, 4}, Pair{5, 6}, Pair{7, 8}}
    tiled [4]Pair arr2 = tiled [4]Pair{Pair{1, 2}, Pair{3, 4}, Pair{5, 6}, Pair{7, 8}}
    _ = arr2
    i32 sum = 0
    for _, p := range arr {
        i32 pa = p.a
        i32 pb = p.b
        if sum >= -10000 && sum <= 10000 && pa >= -1000 && pa <= 1000 {
            sum = sum + pa
        }
        if sum >= -10000 && sum <= 10000 && pb >= -1000 && pb <= 1000 {
            sum = sum + pb
        }
    }
    if sum != 36 {
        os.exit(1)
    }
    tiled vec[Pair] v = tiled vec[Pair]{}
    _ = v.push(Pair{11, 22})
    for _, p := range v {
        i32 pa = p.a
        i32 pb = p.b
        if sum >= -10000 && sum <= 10000 && pa >= -1000 && pa <= 1000 {
            sum = sum + pa
        }
        if sum >= -10000 && sum <= 10000 && pb >= -1000 && pb <= 1000 {
            sum = sum + pb
        }
    }
    if sum != 69 {
        os.exit(2)
    }
    return
}
`
	_, stderr, code, sig := testkit.CompileAndRunC(t, src, testkit.Karex())
	if sig || code != 0 {
		t.Fatalf("expected exit 0, got code=%d sig=%v stderr=%q", code, sig, stderr)
	}

	res := testkit.CheckOK(t, src, testkit.Karex(), testkit.Hardened())
	byPath := make(map[string]string)
	for _, f := range res.Artifacts.Files {
		byPath[f.RelPath] = f.Content
	}
	mainC := artifactContent(t, byPath, "main.c")
	if !strings.Contains(mainC, "_set(&") || !strings.Contains(mainC, "_get(&") {
		t.Fatalf("expected tiled _set/_get helpers in generated C:\n%s", mainC)
	}
}

func TestR2SecretTempWipesC17(t *testing.T) {
	src := `package main
import std/ct

fn useSecret(secret u32 x) secret u32 {
    secret u32 r = ct.rotl[u32](x, u8(3))
    secret u32 r2 = ct.rotr[u32](r, u8(3))
    return r2
}

fn main() {
    secret u32 res = useSecret(secret u32(0x12345678))
    _ = res
    return
}
`
	res := testkit.CheckOK(t, src)
	byPath := make(map[string]string)
	for _, f := range res.Artifacts.Files {
		byPath[f.RelPath] = f.Content
	}
	secC := artifactContent(t, byPath, "secret.c")
	for _, want := range []string{"KARSIS_WIPE_BYTES(&KARSIS_ROTX_", "KARSIS_WIPE_BYTES(&KARSIS_ROTK_"} {
		if !strings.Contains(secC, want) {
			t.Fatalf("expected %q in generated C:\n%s", want, secC)
		}
	}
}
