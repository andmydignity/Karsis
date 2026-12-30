package c17_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"karsis/internal/testkit"
)

func artifactContent(t *testing.T, files map[string]string, suffix string) string {
	t.Helper()
	for name, content := range files {
		if strings.HasSuffix(name, suffix) {
			return content
		}
	}
	var names []string
	for name := range files {
		names = append(names, name)
	}
	t.Fatalf("artifact ending with %q not found; got %v", suffix, names)
	return ""
}

// buildAndRunWithDriver emits C17 artifacts for src (with opts), compiles them
// together with driverC (which calls the generated C functions directly) using
// gcc, executes the resulting binary, and returns stdout/stderr/exitCode/signaled.
func buildAndRunWithDriver(t *testing.T, src, driverC string, opts ...testkit.Opt) (stdout, stderr string, exitCode int, signaled bool) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping GCC test in -short mode")
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc not available in PATH")
	}
	res := testkit.CheckOK(t, src, opts...)
	dir := t.TempDir()
	var cFiles []string
	for _, f := range res.Artifacts.Files {
		full := filepath.Join(dir, filepath.FromSlash(f.RelPath))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(full), err)
		}
		if err := os.WriteFile(full, []byte(f.Content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
		if strings.HasSuffix(f.RelPath, ".c") || strings.HasSuffix(f.RelPath, ".S") {
			cFiles = append(cFiles, full)
		}
	}
	// Rename emitted main symbol and append driverC directly into main.c so
	// driverC can call static emitted helpers and use KARSIS_* typedefs.
	mainCPath := filepath.Join(dir, "main.c")
	mainCBytes, err := os.ReadFile(mainCPath)
	if err != nil {
		t.Fatalf("read main.c: %v", err)
	}
	combined := string(mainCBytes) + "\n#undef main\n" + driverC + "\n"
	if err := os.WriteFile(mainCPath, []byte(combined), 0o644); err != nil {
		t.Fatalf("rewrite main.c: %v", err)
	}
	bin := filepath.Join(dir, "prog")
	args := []string{
		"-std=gnu17", "-O2",
		"-fno-delete-null-pointer-checks",
		"-DKARSIS_MAX_CPUS=4",
		"-DKARSIS_MAX_FDS=64",
		"-Dmain=karsis_orig_main",
		"-I" + dir,
	}
	args = append(args, cFiles...)
	args = append(args, "-pthread", "-lm", "-o", bin)
	cmd := exec.Command("gcc", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gcc build failed: %v\n%s", err, string(out))
	}
	return testkit.RunBinary(t, bin, 5*time.Second)
}

func TestSingleFileCompileAndRun(t *testing.T) {
	t.Run("hello_exit0", func(t *testing.T) {
		src := `package main
import std/io
fn main() {
    _ = io.println("hello c23")
    return
}
`
		stdout, _, code, sig := testkit.CompileAndRunC(t, src)
		if sig || code != 0 {
			t.Fatalf("expected exit 0, got code=%d signaled=%v stdout=%q", code, sig, stdout)
		}
		if !strings.Contains(stdout, "hello c23") {
			t.Fatalf("unexpected stdout: %q", stdout)
		}
	})

	t.Run("arith_cf_struct_method_multiret", func(t *testing.T) {
		src := `package main
import std/io
import std/conv
import std/os

struct Acc {
    pub i32 base
    pub i32 count

    Acc() {
        this.base = 0
        this.count = 0
    }

    pub fn add(i32 x) {
        require x >= 0 && x <= 100
        if this.base <= 10000 && this.count < 1000 {
            this.base += x
            this.count += 1
        }
    }

    pub fn sum() i32 immut {
        return this.base
    }
}

fn divmod(i32 a, i32 b) (i32 q, i32 r) {
    require b > 0, a >= 0
    return {a / b, a % b}
}

fn main() {
    Acc a = Acc()
    for i32 i = 1; i <= 5; i += 1 {
        if i % 2 == 1 {
            a.add(i * 10)
        } else {
            a.add(i)
        }
    }
    i32 total = a.sum()
    if total < 0 {
        os.exit(1)
    }
    q, r := divmod(total, 10)
    conv.StrBuf[64] buf = conv.StrBuf[64]()
    buf.fmt(i64(q))
    buf.str(":")
    buf.fmt(i64(r))
    buf.str(":")
    buf.fmt(i64(a.count))
    _ = io.println(buf.raw()[:buf.len()])
    return
}
`
		// 10 + 2 + 30 + 4 + 50 = 96 -> q=9, r=6, count=5
		stdout, stderr, code, sig := testkit.CompileAndRunC(t, src)
		if sig || code != 0 {
			t.Fatalf("expected exit 0, got code=%d sig=%v stdout=%q stderr=%q", code, sig, stdout, stderr)
		}
		if strings.TrimSpace(stdout) != "9:6:5" {
			t.Fatalf("expected 9:6:5, got %q", stdout)
		}
	})
}

func TestHardenedRuntimeTraps(t *testing.T) {
	// Each Karsis function passes VRA via narrow `require:` contracts; the C
	// driver calls the emitted hardened function directly with violating inputs
	// so we exercise the real C17 runtime trap emitted under --hardened-checks=on.
	cases := []struct {
		name   string
		src    string
		fnRe   string
		driver func(sym string) string
	}{
		{
			name: "array_oob",
			src: `package main
fn getAt(i32 i) i32 {
    require i >= 0 && i < 4
    [4]i32 a = [4]i32{1, 2, 3, 4}
    return a[i]
}
fn main() { _ = getAt(0) }
`,
			fnRe: `int32_t\s+([A-Za-z0-9_]*getAt)\s*\(`,
			driver: func(sym string) string {
				return `#include <stdint.h>
int32_t ` + sym + `(int32_t i);
int main(void) { return (int)` + sym + `(5); }
`
			},
		},
		{
			name: "view_oob",
			src: `package main
fn readAt(view[i32] v, usize i) i32 {
    require i < v.len
    return v[i]
}
fn main() {
    [3]i32 a = [3]i32{10, 20, 30}
    _ = readAt(a[:], 0)
}
`,
			fnRe: `int32_t\s+([A-Za-z0-9_]*readAt)\s*\(`,
			driver: func(sym string) string {
				return `#include "karsis_runtime.h"
int32_t ` + sym + `(KARSIS_VIEW_i32 v, size_t i);
int main(void) {
    int32_t data[3] = {10, 20, 30};
    KARSIS_VIEW_i32 v = {data, 3};
    return (int)` + sym + `(v, 4);
}
`
			},
		},
		{
			name: "int_add_overflow",
			src: `package main
fn addSafe(i32 a, i32 b) i32 {
    require a >= 0 && a <= 1000 && b >= 0 && b <= 1000
    return a + b
}
fn main() { _ = addSafe(1, 2) }
`,
			fnRe: `int32_t\s+([A-Za-z0-9_]*addSafe)\s*\(`,
			driver: func(sym string) string {
				return `#include <stdint.h>
int32_t ` + sym + `(int32_t a, int32_t b);
int main(void) { return (int)` + sym + `(2147483647, 1); }
`
			},
		},
		{
			name: "int_sub_overflow",
			src: `package main
fn subSafe(i32 a, i32 b) i32 {
    require a >= -1000 && a <= 1000 && b >= -1000 && b <= 1000
    return a - b
}
fn main() { _ = subSafe(1, 2) }
`,
			fnRe: `int32_t\s+([A-Za-z0-9_]*subSafe)\s*\(`,
			driver: func(sym string) string {
				return `#include <stdint.h>
int32_t ` + sym + `(int32_t a, int32_t b);
int main(void) { return (int)` + sym + `(-2147483648, 1); }
`
			},
		},
		{
			name: "int_mul_overflow",
			src: `package main
fn mulSafe(i32 a, i32 b) i32 {
    require a >= -1000 && a <= 1000 && b >= -1000 && b <= 1000
    return a * b
}
fn main() { _ = mulSafe(2, 3) }
`,
			fnRe: `int32_t\s+([A-Za-z0-9_]*mulSafe)\s*\(`,
			driver: func(sym string) string {
				return `#include <stdint.h>
int32_t ` + sym + `(int32_t a, int32_t b);
int main(void) { return (int)` + sym + `(100000, 100000); }
`
			},
		},
		{
			name: "div_by_zero",
			src: `package main
fn divSafe(i32 a, i32 b) i32 {
    require b > 0
    return a / b
}
fn main() { _ = divSafe(10, 2) }
`,
			fnRe: `int32_t\s+([A-Za-z0-9_]*divSafe)\s*\(`,
			driver: func(sym string) string {
				return `#include <stdint.h>
int32_t ` + sym + `(int32_t a, int32_t b);
int main(void) { return (int)` + sym + `(10, 0); }
`
			},
		},
		{
			name: "null_unwrap",
			src: `package main
import std/os
fn unwrapOpt(i32? x) i32 {
    require x != nil
    return i32(x)
}
fn main() {
    i32? v = nil
    if v != nil {
        os.exit(unwrapOpt(v))
    }
    return
}
`,
			fnRe: `int32_t\s+([A-Za-z0-9_]*unwrapOpt)\s*\(`,
			driver: func(sym string) string {
				return `#include "karsis_runtime.h"
int32_t ` + sym + `(KARSIS_OPT_i32 x);
int main(void) {
    KARSIS_OPT_i32 n = {0, 0};
    return (int)` + sym + `(n);
}
`
			},
		},
		{
			name: "bitset_shift_oob",
			src: `package main
import std/os
fn readBit(bitset[64] b, usize i) bool {
    require i < 64
    return b[i]
}
fn main() {
    bitset[64] b = bitset[64](0)
    if readBit(b, 0) { os.exit(1) }
    return
}
`,
			fnRe: `uint8_t\s+([A-Za-z0-9_]*readBit)\s*\(`,
			driver: func(sym string) string {
				return `#include <stdint.h>
#include <stddef.h>
uint8_t ` + sym + `(uint64_t b, size_t i);
int main(void) { return (int)` + sym + `(0ULL, 64u); }
`
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if testing.Short() {
				t.Skip("skipping GCC test in -short mode")
			}
			res := testkit.CheckOK(t, tc.src, testkit.Hardened())
			var mainC string
			for _, f := range res.Artifacts.Files {
				if f.RelPath == "main.c" {
					mainC = f.Content
					break
				}
			}
			m := regexp.MustCompile(tc.fnRe).FindStringSubmatch(mainC)
			if len(m) < 2 {
				t.Fatalf("could not locate function matching %s in main.c", tc.fnRe)
			}
			_, _, code, sig := buildAndRunWithDriver(t, tc.src, tc.driver(m[1]), testkit.Hardened())
			if !sig && code == 0 {
				t.Fatalf("expected runtime trap (signaled or non-zero exit) for %s, got code=0 signaled=false", tc.name)
			}
		})
	}
}

func TestHardenedArrayFieldWritePersistence(t *testing.T) {
	src := `package main
import std/os
struct Boxed {
    pub [4]i32 arr

    Boxed() {
        this.arr = [4]i32{}
    }

    pub fn set(usize i, i32 v) {
        require i < 4
        this.arr[i] = v
    }

    pub fn get(usize i) i32 immut {
        require i < 4
        return this.arr[i]
    }
}

fn main() {
    Boxed b = Boxed()
    b.set(2, 77)
    b.set(0, 13)
    if b.get(2) != 77 {
        os.exit(1)
    }
    if b.get(0) != 13 {
        os.exit(2)
    }
    return
}
`
	_, stderr, code, sig := testkit.CompileAndRunC(t, src, testkit.Hardened())
	if sig || code != 0 {
		t.Fatalf("array-field write did not persist: code=%d sig=%v stderr=%q", code, sig, stderr)
	}
}

func TestHardenedSingleEvalSideEffects(t *testing.T) {
	src := `package main
import std/os
struct State {
    pub i32 calls

    State() {
        this.calls = 0
    }

    pub fn idx() usize {
        if this.calls < 100 {
            this.calls += 1
        }
        return 1
    }
}

fn main() {
    State s = State()
    [4]f64 arr = [4]f64{10.0, 20.0, 30.0, 40.0}
    arr[s.idx() % 4]++
    if s.calls != 1 {
        os.exit(10)
    }
    if arr[1] < 20.5 || arr[1] > 21.5 {
        os.exit(11)
    }
    arr[s.idx() % 4] += 1.0
    if s.calls != 2 {
        os.exit(20)
    }
    if arr[1] < 21.5 || arr[1] > 22.5 {
        os.exit(21)
    }
    return
}
`
	_, stderr, code, sig := testkit.CompileAndRunC(t, src, testkit.Hardened())
	if sig || code != 0 {
		t.Fatalf("single-eval check failed: code=%d sig=%v stderr=%q", code, sig, stderr)
	}
}

func TestHardenedImmutConstCleanCompile(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping GCC -Werror test in -short mode")
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc not available in PATH")
	}
	src := `package main
import std/os
struct Table {
    pub [4]i32 vals

    Table() {
        this.vals = [4]i32{5, 6, 7, 8}
    }

    pub fn read(usize i) i32 immut {
        require i < 4
        return this.vals[i]
    }
}

fn main() {
    Table t = Table()
    if t.read(3) != 8 {
        os.exit(1)
    }
    return
}
`
	res := testkit.CheckOK(t, src, testkit.Hardened())
	dir := t.TempDir()
	for _, f := range res.Artifacts.Files {
		full := filepath.Join(dir, filepath.FromSlash(f.RelPath))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, []byte(f.Content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
	discardFlag := "-Wdiscarded-qualifiers"
	if !ccSupportsFlag(discardFlag) {
		discardFlag = "-Wincompatible-pointer-types-discards-qualifiers"
	}
	cmd := exec.Command(
		"gcc", "-std=gnu17", "-O2",
		"-Wall", discardFlag, "-Werror",
		"-Wno-unused-function", "-Wno-unused-parameter", "-Wno-unused-variable",
		"-I"+dir,
		"-c", filepath.Join(dir, "main.c"),
		"-o", filepath.Join(dir, "main.o"),
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("const-clean compile failed: %v\noutput:\n%s", err, string(out))
	}
}

func ccSupportsFlag(flag string) bool {
	cmd := exec.Command("gcc", flag, "-Werror", "-x", "c", "-c", "-", "-o", os.DevNull)
	cmd.Stdin = strings.NewReader("int karsis_flag_probe(void){return 0;}\n")
	return cmd.Run() == nil
}

func TestModeLibExportsAndSecretCompanionLink(t *testing.T) {
	files := map[string]string{
		"karsis.mod": "name = \"klib\"\nkarsis = \"0.6\"\n",
		"klib.krs": `package klib
import std/ct

pub const i32 MAGIC = 42

fn privateMix(i32 x) i32 {
    require x >= 0 && x <= 100
    return x + MAGIC
}

pub fn publicEntry(i32 x) i32 {
    require x >= 0 && x <= 100
    return privateMix(x)
}

pub fn secretEntry(secret u64 k) secret u64 {
    u64 m = u64(privateMix(1))
    return ct.xor(k, secret(m))
}
`,
	}
	res := testkit.CheckMultiOK(t, files, testkit.Mode("lib"), testkit.LibName("klib"))
	byPath := make(map[string]string)
	for _, f := range res.Artifacts.Files {
		byPath[f.RelPath] = f.Content
	}

	hdr := artifactContent(t, byPath, "include/karsis/klib.h")
	if !strings.Contains(hdr, "KARSIS_") {
		t.Fatalf("expected KARSIS_ prefix in exported header:\n%s", hdr)
	}
	reBadConst := regexp.MustCompile(`extern const [^\n]*\b\d[A-Za-z0-9_]*\s*;`)
	if reBadConst.MatchString(hdr) {
		t.Fatalf("exported header has constant starting with a digit:\n%s", hdr)
	}
	if !regexp.MustCompile(`extern const [^\n]*KARSIS_[^\n]*MAGIC`).MatchString(hdr) {
		t.Fatalf("expected exported MAGIC const with KARSIS_ prefix:\n%s", hdr)
	}
	if strings.Contains(hdr, "privateMix") {
		t.Fatalf("exported header must exclude private helper privateMix:\n%s", hdr)
	}
	if strings.Contains(hdr, "secretEntry") {
		t.Fatalf("exported header must exclude secret helper secretEntry:\n%s", hdr)
	}

	secC := artifactContent(t, byPath, "_secret.c")
	if !strings.Contains(secC, "privateMix") {
		t.Fatalf("expected companion _secret.c to call privateMix:\n%s", secC)
	}

	if testing.Short() {
		return
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc not available in PATH")
	}
	dir := t.TempDir()
	var objs []string
	incDir := filepath.Join(dir, "include", "karsis")
	for _, f := range res.Artifacts.Files {
		full := filepath.Join(dir, filepath.FromSlash(f.RelPath))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, []byte(f.Content), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	for _, f := range res.Artifacts.Files {
		if !strings.HasSuffix(f.RelPath, ".c") && !strings.HasSuffix(f.RelPath, ".S") {
			continue
		}
		full := filepath.Join(dir, filepath.FromSlash(f.RelPath))
		obj := full + ".o"
		cmd := exec.Command("gcc", "-std=gnu17", "-O2", "-I"+incDir, "-c", full, "-o", obj)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("compile %s failed: %v\n%s", f.RelPath, err, string(out))
		}
		objs = append(objs, obj)
	}
	if len(objs) == 0 {
		t.Fatalf("no object files produced for lib link check")
	}
	linkArgs := append([]string{"-r"}, objs...)
	linkArgs = append(linkArgs, "-o", filepath.Join(dir, "klib.o"))
	cmd := exec.Command("ld", linkArgs...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("linking lib objects failed: %v\n%s", err, string(out))
	}
}

func TestSecretIsolationAndCTOps(t *testing.T) {
	src := `package main
import std/ct

fn useKey(secret u64 a, secret u64 b, secret bool pick) secret u64 {
    secret u64 k0 = a
    secret u64 k1 = b
    return ct.select(pick, k0, k1)
}

fn main() {
    secret u64 x = 10
    secret u64 y = 20
    secret bool p = secret(true)
    secret u64 z = useKey(x, y, p)
    _ = z
    return
}
`
	res := testkit.CheckOK(t, src)
	var secretC string
	for _, f := range res.Artifacts.Files {
		if f.RelPath == "secret.c" || strings.HasSuffix(f.RelPath, "_secret.c") {
			secretC = f.Content
			break
		}
	}
	if secretC == "" {
		t.Fatalf("expected separate secret.c artifact to be emitted")
	}
	if !strings.Contains(secretC, "WIPE") && !strings.Contains(secretC, "wipe") && !strings.Contains(secretC, "CLEANUP") {
		t.Fatalf("expected wipe cleanup node in secret.c for local struct containing secret:\n%s", secretC)
	}

	_, stderr, code, sig := testkit.CompileAndRunC(t, src)
	if sig || code != 0 {
		t.Fatalf("secret/ct program failed: code=%d sig=%v stderr=%q", code, sig, stderr)
	}
}

func TestServiceEmitsNoRecoveryStub(t *testing.T) {
	src := `package main
import std/os
service fn worker() i32 {
    return 0
}

fn main() {
    os.exit(worker())
}
`
	res := testkit.CheckOK(t, src)
	var mainC string
	for _, f := range res.Artifacts.Files {
		if f.RelPath == "main.c" {
			mainC = f.Content
			break
		}
	}
	if mainC == "" {
		t.Fatalf("missing main.c")
	}
	if strings.Contains(mainC, "setjmp(") || strings.Contains(mainC, "KARSIS_FAULT_RING_T") || strings.Contains(mainC, "KARSIS_SERVICE_BODY_") {
		t.Fatalf("expected service function to emit without recovery stub, got:\n%s", mainC)
	}
}
