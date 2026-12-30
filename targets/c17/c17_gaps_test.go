package c17_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"karsis/internal/testkit"
	"karsis/target"
	"karsis/targets/c17"
)

func TestBuildWithMaxStackPassAndFail(t *testing.T) {
	src := `package main
import std/os

fn main() {
    [256]usize buf = [256]usize{}
    usize n = os.argc()
    if n < 256 {
        buf[n] = n
        if buf[0] == 999 {
            os.exit(1)
        }
    }
    return
}
`
	res := testkit.CheckOK(t, src)
	dir := t.TempDir()
	for _, f := range res.Artifacts.Files {
		full := filepath.Join(dir, filepath.FromSlash(f.RelPath))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(f.Content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	b := &c17.Backend{}
	outBin := filepath.Join(dir, "prog")
	optsPass := target.EmitOptions{MaxCPUs: 4, MaxFDs: 64, MaxStack: 1 << 20}
	if err := b.Build(res.Artifacts, dir, outBin, optsPass, false); err != nil {
		t.Fatalf("Build with generous MaxStack failed: %v", err)
	}

	optsFail := target.EmitOptions{MaxCPUs: 4, MaxFDs: 64, MaxStack: 1}
	err := b.Build(res.Artifacts, dir, outBin, optsFail, false)
	if err == nil || !strings.Contains(err.Error(), "stack budget exceeded") {
		t.Fatalf("expected stack budget exceeded error, got: %v", err)
	}
}

func TestEmitCallVariadicExitSleepMaskToBitset128(t *testing.T) {
	src := `package main
import std/ct
import std/os
import std/time

fn sumAll(i32 ...xs) i32 {
    i32 s = 0
    for usize i = 0; i < xs.len; i++ {
        v := xs[i]
        if s < 1000000 && s > -1000000 && v < 1000000 && v > -1000000 {
            s = s + v
        }
    }
    return s
}

fn makeMask(secret u64 m) secret bitset[64] {
    return ct.maskToBitset[64, u64](m)
}

fn main() {
    [3]i32 a = [3]i32{1, 2, 3}
    view[i32] v = a[0:3]
    i32 total = sumAll(v...)
    secret u64 m = secret u64(0xFF)
    secret bitset[64] bs = makeMask(m)
    _ = bs
    if total < 0 {
        time.sleep(time.from[time.NS](1))
        os.exit(total)
    }
    return
}
`
	res := testkit.CheckOK(t, src)
	mainC := ""
	secretC := ""
	for _, f := range res.Artifacts.Files {
		switch f.RelPath {
		case "main.c":
			mainC = f.Content
		case "secret.c":
			secretC = f.Content
		}
	}
	if !strings.Contains(mainC, "KARSIS_STD_os_exit(") {
		t.Errorf("expected KARSIS_STD_os_exit in main.c")
	}
	if !strings.Contains(mainC, "KARSIS_STD_time_sleep(") {
		t.Errorf("expected KARSIS_STD_time_sleep in main.c")
	}
	if !strings.Contains(secretC, "KARSIS_SECRET_BARRIER_U64(") && !strings.Contains(mainC, "KARSIS_SECRET_BARRIER_U64(") {
		t.Errorf("expected maskToBitset barrier")
	}
}

func TestEmitExprBitsetAndPointerIndexingAndSlicing(t *testing.T) {
	src := `package main

fn readSecBitset16(secret bitset[16] b16, i32 i) secret bool {
    require i >= 0 && i < 16
    return b16[i]
}

fn readSecBitset48(secret bitset[48] b48, i32 i) secret bool {
    require i >= 0 && i < 48
    return b48[i]
}

fn readWideBitset(bitset[128] b128, i32 i) bool {
    require i >= 0 && i < 128
    return b128[i]
}

fn main() {
    [4]i32 arr = [4]i32{1, 2, 3, 4}
    pm := &arr
    i32 b = pm[2]
    view[i32] s1 = pm[0:2]
    bitset[128] bw = bitset[128]{}
    bool w = readWideBitset(bw, 5)
    secret bitset[16] b16 = secret bitset[16]{}
    secret bitset[48] b48 = secret bitset[48]{}
    secret bool sb1 = readSecBitset16(b16, 2)
    secret bool sb2 = readSecBitset48(b48, 2)
    _ = b
    _ = s1
    _ = w
    _ = sb1
    _ = sb2
    return
}
`
	resH := testkit.CheckOK(t, src, testkit.Hardened())
	var mainH, secretH string
	for _, f := range resH.Artifacts.Files {
		switch f.RelPath {
		case "main.c":
			mainH = f.Content
		case "secret.c":
			secretH = f.Content
		}
	}
	if !strings.Contains(secretH, "KARSIS_SECRET_BARRIER_U32(") || !strings.Contains(secretH, "KARSIS_SECRET_BARRIER_U64(") {
		t.Errorf("expected secret bitset barriers in secret.c:\n%s", secretH)
	}
	if !strings.Contains(mainH, "KARSIS_FAULT_UNWIND()") {
		t.Errorf("expected hardened bounds check in main.c")
	}

	resNH := testkit.CheckOK(t, src)
	var mainNH string
	for _, f := range resNH.Artifacts.Files {
		if f.RelPath == "main.c" {
			mainNH = f.Content
		}
	}
	if !strings.Contains(mainNH, "->data[") {
		t.Errorf("expected non-hardened pointer index in main.c")
	}
}

func TestEmitStmtMultiReturnVarDeclWithTry(t *testing.T) {
	src := `package main
import std/os

enum Err {
    OK = 0
    FAIL = 1
}

fn pairOrErr(i32 x) (i32, i32, Err) {
    if x < 0 {
        return {0, 0, Err.FAIL}
    }
    return {x, 1, Err.OK}
}

fn run(i32 x) (i32, Err) {
    a, b := try pairOrErr(x)
    if a == 10 && b == 1 {
        return {0, Err.OK}
    }
    return {1, Err.OK}
}

fn main() {
    v, err := run(10)
    if err != Err.OK || v != 0 {
        os.exit(1)
    }
    return
}
`
	_, stderr, code, sig := testkit.CompileAndRunC(t, src)
	if sig || code != 0 {
		t.Fatalf("expected exit 0, got code=%d sig=%v stderr=%q", code, sig, stderr)
	}
}

func TestLibExportArrayNeedingBoundaryCheck(t *testing.T) {
	files := map[string]string{
		"karsis.mod": "name = \"mylib\"\nkarsis = \"0.6\"\n",
		"main.krs": `package mylib

pub enum Mode {
    A = 0
    B = 1
}

pub fn checkModes([3]Mode ms) i32 {
    if ms[0] == Mode.B {
        return 1
    }
    return 0
}
`,
	}
	res := testkit.CheckMultiOK(t, files, testkit.Mode("lib"), testkit.LibName("mylib"))
	var libC string
	for _, f := range res.Artifacts.Files {
		if strings.HasSuffix(f.RelPath, "mylib.c") {
			libC = f.Content
		}
	}
	if !strings.Contains(libC, "KARSIS_EXPORT_") {
		t.Fatalf("expected exported boundary wrapper in mylib.c:\n%s", libC)
	}
	if !strings.Contains(libC, "KARSIS_BOUNDARY_FAIL()") {
		t.Fatalf("expected boundary validation for array of enum in mylib.c:\n%s", libC)
	}
}

func TestTiledPointerAndHardenedFieldAccess(t *testing.T) {
	src := `package main
import std/os

struct Pt {
    i32 x
    cold i32 tag
}

fn main() {
    tiled [16]Pt arr = tiled [16]Pt{}
    arr[0] = Pt{3, 4}
    pa := &arr
    tiled vec[Pt] v = tiled vec[Pt]{}
    _ = v.push(Pt{5, 6})
    i32 a = pa[0].x
    i32 b = pa[0].tag
    i32 c = v[0].x
    i32 d = v[0].tag
    if a != 3 || b != 4 || c != 5 || d != 6 {
        os.exit(1)
    }
    return
}
`
	res := testkit.CheckOK(t, src, testkit.Karex(), testkit.Hardened())
	var mainC string
	for _, f := range res.Artifacts.Files {
		if f.RelPath == "main.c" {
			mainC = f.Content
		}
	}
	if !strings.Contains(mainC, "->hot[") || !strings.Contains(mainC, "->cold[") {
		t.Fatalf("expected pointer tiled hot/cold access in main.c:\n%s", mainC)
	}
	if !strings.Contains(mainC, ">= 16ULL") || !strings.Contains(mainC, ".len") {
		t.Fatalf("expected hardened tiled array and vec bounds checks in main.c:\n%s", mainC)
	}
}
