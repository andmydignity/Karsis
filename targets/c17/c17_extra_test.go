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

// compileAndRunLibWithDriver emits --mode=lib artifacts for files, compiles them
// together with driverC (which #includes the generated public header) using gcc,
// executes the resulting binary, and returns stdout/stderr/exitCode/signaled.
func compileAndRunLibWithDriver(t *testing.T, files map[string]string, libName string, driverFn func(hdr string) string, opts ...testkit.Opt) (stdout, stderr string, exitCode int, signaled bool) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping GCC test in -short mode")
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc not available in PATH")
	}
	allOpts := append([]testkit.Opt{testkit.Mode("lib"), testkit.LibName(libName)}, opts...)
	res := testkit.CheckMultiOK(t, files, allOpts...)
	byPath := make(map[string]string)
	for _, f := range res.Artifacts.Files {
		byPath[f.RelPath] = f.Content
	}
	hdr := artifactContent(t, byPath, "include/karsis/"+libName+".h")
	driverC := driverFn(hdr)
	dir := t.TempDir()
	incDir := filepath.Join(dir, "include", "karsis")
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
	driverPath := filepath.Join(dir, "driver.c")
	if err := os.WriteFile(driverPath, []byte(driverC), 0o644); err != nil {
		t.Fatalf("write driver.c: %v", err)
	}
	bin := filepath.Join(dir, "libtest")
	args := []string{
		"-std=gnu17", "-O2",
		"-fno-delete-null-pointer-checks",
		"-DKARSIS_MAX_CPUS=4",
		"-DKARSIS_MAX_FDS=64",
		"-I" + incDir,
		driverPath,
	}
	args = append(args, cFiles...)
	args = append(args, "-pthread", "-lm", "-o", bin)
	cmd := exec.Command("gcc", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gcc lib build failed: %v\n%s", err, string(out))
	}
	return testkit.RunBinary(t, bin, 5*time.Second)
}

func TestStreamsProducersAndCancel(t *testing.T) {
	t.Run("producer_send_for_range_close_join", func(t *testing.T) {
		src := `package main
import std/os
fn genNums(i32 n) (stream[i32, 4] out) {
    require n >= 0 && n <= 100
    for i32 i = 1; i <= n; i += 1 {
        [4]i32 pkt = [4]i32{i, 0, 0, 0}
        out <- pkt
    }
    out.close()
}

fn main() {
    s := genNums(10)
    i32 sum = 0
    for pkt := range s {
        i32 v = pkt[0]
        if sum >= -100000 && sum <= 100000 && v >= -1000 && v <= 1000 {
            sum += v
        }
    }
    if sum != 55 {
        os.exit(1)
    }
    return
}
`
		_, stderr, code, sig := testkit.CompileAndRunC(t, src)
		if sig || code != 0 {
			t.Fatalf("expected exit 0, got code=%d sig=%v stderr=%q", code, sig, stderr)
		}
	})

	t.Run("chained_producer_and_early_break_return", func(t *testing.T) {
		src := `package main
import std/os
fn countUp(i32 n) (stream[i32, 4] out) {
    require n >= 0 && n <= 200
    for i32 i = 1; i <= n; i += 1 {
        [4]i32 pkt = [4]i32{i, 0, 0, 0}
        out <- pkt
    }
    out.close()
}

fn doubleEvens(stream[i32, 4] inp) (stream[i32, 4] out) {
    for pkt := range inp {
        i32 v = pkt[0]
        if v % 2 == 0 {
            i32 d = 0
            if v >= -1000 && v <= 1000 {
                d = v * 2
            }
            [4]i32 outPkt = [4]i32{d, 0, 0, 0}
            out <- outPkt
        }
    }
    out.close()
}

service fn takeFirstN(i32 limit) i32 {
    require limit >= 0 && limit <= 100
    s1 := countUp(100)
    s2 := doubleEvens(s1)
    i32 sum = 0
    i32 taken = 0
    for pkt := range s2 {
        i32 v = pkt[0]
        if sum >= -100000 && sum <= 100000 && v >= -10000 && v <= 10000 {
            sum += v
        }
        if taken < 1000 {
            taken += 1
        }
        if taken >= limit {
            break
        }
    }
    return sum
}

service fn earlyReturnFromStream() i32 {
    s := countUp(50)
    for pkt := range s {
        if pkt[0] == 3 {
            return pkt[0]
        }
    }
    return 0
}

fn main() {
    // first 3 evens doubled: 2*2 + 4*2 + 6*2 = 4 + 8 + 12 = 24
    if takeFirstN(3) != 24 {
        os.exit(1)
    }
    if earlyReturnFromStream() != 3 {
        os.exit(2)
    }
    return
}
`
		_, stderr, code, sig := testkit.CompileAndRunC(t, src)
		if sig || code != 0 {
			t.Fatalf("expected exit 0, got code=%d sig=%v stderr=%q", code, sig, stderr)
		}
	})

	t.Run("hardened_producer_require_fault_before_spawn", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping GCC test in -short mode")
		}
		src := `package main
import std/os
fn boundedGen(i32 n) (stream[i32, 4] out) {
    require n >= 1 && n <= 10
    for i32 i = 0; i < n; i += 1 {
        [4]i32 pkt = [4]i32{i, 0, 0, 0}
        out <- pkt
    }
    out.close()
}

fn main() {
    s := boundedGen(3)
    i32 sum = 0
    for pkt := range s {
        i32 v = pkt[0]
        if sum >= -100000 && sum <= 100000 && v >= -1000 && v <= 1000 {
            sum += v
        }
    }
    if sum != 3 {
        os.exit(1)
    }
    return
}
`
		res := testkit.CheckOK(t, src, testkit.Hardened())
		var mainC string
		for _, f := range res.Artifacts.Files {
			if f.RelPath == "main.c" {
				mainC = f.Content
				break
			}
		}
		m := regexp.MustCompile(`(KARSIS_STR_[A-Za-z0-9_]+)\s*\*\s*([A-Za-z0-9_]*boundedGen)\s*\(`).FindStringSubmatch(mainC)
		if len(m) < 3 {
			t.Fatalf("could not locate boundedGen symbol in main.c")
		}
		driver := `#include "karsis_runtime.h"
int main(void) {
    (void)` + m[2] + `(0);
    return 0;
}
`
		_, _, code, sig := buildAndRunWithDriver(t, src, driver, testkit.Hardened())
		if !sig && code == 0 {
			t.Fatalf("expected runtime trap for producer require violation before spawn, got exit 0")
		}
	})
}

func TestModeLibBoundaryChecksAndExportedStructs(t *testing.T) {
	files := map[string]string{
		"karsis.mod": "name = \"blib\"\nkarsis = \"0.6\"\n",
		"blib.krs": `package blib

pub enum Mode {
    ALPHA = 1,
    BETA = 2,
    NEG = -5
}

pub struct Counter {
    i32 val : val >= 0 && val <= 1000
    pub bool active

    Counter(i32 initVal) {
        require initVal >= 0 && initVal <= 100
        this.val = 0
        this.active = true
        this.add(initVal)
    }

    pub fn add(i32 d) {
        require d >= 0 && d <= 100
        if this.val >= 0 && this.val <= 900 {
            this.val += d
        }
    }

    pub fn get() i32 immut {
        return this.val
    }
}

pub fn sumViews(view[i32] dst, immut view[i32] src) i32 {
    require dst.len == src.len
    i32 total = 0
    for usize i = 0; i < dst.len; i += 1 {
        i32 v = src[i]
        dst[i] = v
        if total >= -100000 && total <= 100000 && v >= -1000 && v <= 1000 {
            total += v
        }
    }
    return total
}

pub fn sumMutViews(view[i32] a, view[i32] b) i32 {
    require a.len == b.len
    i32 total = 0
    for usize i = 0; i < a.len; i += 1 {
        i32 av = a[i]
        i32 bv = b[i]
        if total >= -100000 && total <= 100000 && av >= -1000 && av <= 1000 && bv >= -1000 && bv <= 1000 {
            total += av + bv
        }
    }
    return total
}

pub fn checkPtr(i32* p) i32 {
    return p
}

pub fn checkBool(bool flag) i32 {
    if flag { return 1 }
    return 0
}

pub fn checkEnum(Mode m) i32 {
    switch m {
    case Mode.ALPHA {
        return 10
    }
    case Mode.BETA {
        return 20
    }
    case Mode.NEG {
        return -5
    }
    default {
        return 0
    }
    }
}

pub fn checkOpt(i32? x) i32 {
    if x != nil {
        return i32(x)
    }
    return -1
}

pub fn checkInv(Counter c) i32 {
    return c.get()
}

pub fn checkRequire(i32 x) i32 {
    require x >= 10 && x <= 20
    return x
}
`,
	}

	_, stderr, code, sig := compileAndRunLibWithDriver(t, files, "blib", func(hdr string) string {
		if !strings.Contains(hdr, "CTOR") {
			t.Fatalf("expected exported Counter constructor in header:\n%s", hdr)
		}
		findSym := func(reStr string) string {
			m := regexp.MustCompile(reStr).FindStringSubmatch(hdr)
			if len(m) < 2 {
				t.Fatalf("symbol matching %s not found in header:\n%s", reStr, hdr)
			}
			return m[1]
		}

		symCtor := findSym(`void\s+(KARSIS_EXPORT_[A-Za-z0-9_]*Counter_CTOR)\s*\(`)
		symGet := findSym(`int32_t\s+(KARSIS_EXPORT_[A-Za-z0-9_]*Counter_[0-9]+get)\s*\(`)
		symSumViews := findSym(`int32_t\s+(KARSIS_EXPORT_[A-Za-z0-9_]*sumViews)\s*\(`)
		symSumMutViews := findSym(`int32_t\s+(KARSIS_EXPORT_[A-Za-z0-9_]*sumMutViews)\s*\(`)
		symCheckPtr := findSym(`int32_t\s+(KARSIS_EXPORT_[A-Za-z0-9_]*checkPtr)\s*\(`)
		symCheckBool := findSym(`int32_t\s+(KARSIS_EXPORT_[A-Za-z0-9_]*checkBool)\s*\(`)
		symCheckEnum := findSym(`int32_t\s+(KARSIS_EXPORT_[A-Za-z0-9_]*checkEnum)\s*\(`)
		symCheckOpt := findSym(`int32_t\s+(KARSIS_EXPORT_[A-Za-z0-9_]*checkOpt)\s*\(`)
		symCheckInv := findSym(`int32_t\s+(KARSIS_EXPORT_[A-Za-z0-9_]*checkInv)\s*\(`)
		symCheckReq := findSym(`int32_t\s+(KARSIS_EXPORT_[A-Za-z0-9_]*checkRequire)\s*\(`)

		enumMatch := regexp.MustCompile(`typedef int32_t\s+(KARSIS_E_[A-Za-z0-9_]*Mode)`).FindStringSubmatch(hdr)
		if len(enumMatch) < 2 {
			t.Fatalf("Mode enum typedef not found in header:\n%s", hdr)
		}
		counterMatch := regexp.MustCompile(`typedef struct\s+(KARSIS_[A-Za-z0-9_]*Counter)`).FindStringSubmatch(hdr)
		if len(counterMatch) < 2 {
			t.Fatalf("Counter struct typedef not found in header:\n%s", hdr)
		}
		enumType := enumMatch[1]
		counterType := counterMatch[1]

		return `#include "blib.h"
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/wait.h>
#include <unistd.h>

static int expect_trap(const char *name, void (*fn)(void)) {
    pid_t pid = fork();
    if (pid < 0) return 1;
    if (pid == 0) {
        fn();
        _exit(0);
    }
    int status = 0;
    if (waitpid(pid, &status, 0) != pid) return 1;
    if (WIFEXITED(status) && WEXITSTATUS(status) == 0) {
        fprintf(stderr, "FAIL: %s did not trap\n", name);
        return 1;
    }
    return 0;
}

static void trap_null_view(void) {
    int32_t buf[2] = {1, 2};
    KARSIS_VIEW_i32 dst = {NULL, 2};
    KARSIS_IMVIEW_i32 src = {buf, 2};
    (void)` + symSumViews + `(dst, src);
}

static void trap_unaligned_view(void) {
    _Alignas(8) uint8_t raw[32] = {0};
    int32_t src_data[2] = {1, 2};
    KARSIS_VIEW_i32 dst = {(int32_t *)(raw + 1), 2};
    KARSIS_IMVIEW_i32 src = {src_data, 2};
    (void)` + symSumViews + `(dst, src);
}

static void trap_overflow_view(void) {
    int32_t buf[2] = {1, 2};
    KARSIS_VIEW_i32 dst = {buf, SIZE_MAX / sizeof(int32_t) + 1};
    KARSIS_IMVIEW_i32 src = {buf, 2};
    (void)` + symSumViews + `(dst, src);
}

static void trap_overlap_mut_mut(void) {
    int32_t buf[4] = {1, 2, 3, 4};
    KARSIS_VIEW_i32 a = {buf, 2};
    KARSIS_VIEW_i32 b = {buf + 1, 2};
    (void)` + symSumMutViews + `(a, b);
}

static void trap_overlap_mut_immut(void) {
    int32_t buf[4] = {1, 2, 3, 4};
    KARSIS_VIEW_i32 dst = {buf, 2};
    KARSIS_IMVIEW_i32 src = {buf + 1, 2};
    (void)` + symSumViews + `(dst, src);
}

static void trap_null_ptr(void) {
    (void)` + symCheckPtr + `(NULL);
}

static void trap_bad_bool(void) {
    (void)` + symCheckBool + `(2);
}

static void trap_bad_enum(void) {
    ` + enumType + ` bad = (` + enumType + `)99;
    (void)` + symCheckEnum + `(bad);
}

static void trap_bad_opt(void) {
    KARSIS_OPT_i32 bad = {0, 2};
    (void)` + symCheckOpt + `(bad);
}

static void trap_bad_inv(void) {
    ` + counterType + ` c;
    memset(&c, 0, sizeof(c));
    c.val = 5000;
    c.active = 1;
    (void)` + symCheckInv + `(c);
}

static void trap_bad_require(void) {
    (void)` + symCheckReq + `(5);
}

int main(void) {
    /* Positive path checks */
    ` + counterType + ` c;
    ` + symCtor + `(&c, 10);
    if (` + symGet + `(&c) != 10) return 1;

    int32_t dst_data[3] = {0, 0, 0};
    int32_t src_data[3] = {3, 4, 5};
    KARSIS_VIEW_i32 dst = {dst_data, 3};
    KARSIS_IMVIEW_i32 src = {src_data, 3};
    if (` + symSumViews + `(dst, src) != 12) return 2;

    int32_t x = 7;
    if (` + symCheckPtr + `(&x) != 7) return 3;
    if (` + symCheckBool + `(1) != 1 || ` + symCheckBool + `(0) != 0) return 4;
    if (` + symCheckEnum + `((` + enumType + `)(-5)) != -5) return 5;
    KARSIS_OPT_i32 some = KARSIS_OPT_SOME(i32, 42);
    KARSIS_OPT_i32 none = KARSIS_OPT_NONE(i32);
    if (` + symCheckOpt + `(some) != 42 || ` + symCheckOpt + `(none) != -1) return 6;
    if (` + symCheckInv + `(c) != 10) return 7;
    if (` + symCheckReq + `(15) != 15) return 8;

    /* Negative boundary trap checks */
    int fails = 0;
    fails += expect_trap("null_view", trap_null_view);
    fails += expect_trap("unaligned_view", trap_unaligned_view);
    fails += expect_trap("overflow_view", trap_overflow_view);
    fails += expect_trap("overlap_mut_mut", trap_overlap_mut_mut);
    fails += expect_trap("overlap_mut_immut", trap_overlap_mut_immut);
    fails += expect_trap("null_ptr", trap_null_ptr);
    fails += expect_trap("bad_bool", trap_bad_bool);
    fails += expect_trap("bad_enum", trap_bad_enum);
    fails += expect_trap("bad_opt", trap_bad_opt);
    fails += expect_trap("bad_inv", trap_bad_inv);
    fails += expect_trap("bad_require", trap_bad_require);
    return fails == 0 ? 0 : 10 + fails;
}
`
	})
	if sig || code != 0 {
		t.Fatalf("lib boundary test failed: code=%d sig=%v stderr=%q", code, sig, stderr)
	}
}

func TestBitsetShiftsAllTiers(t *testing.T) {
	t.Run("all_three_tiers_and_secret", func(t *testing.T) {
		src := `package main
import std/os
fn main() {
    // Tier 1: N <= 32
    bitset[16] b16 = bitset[16](0)
    b16[1] = true
    b16[15] = true
    b16 = b16 << 2
    b16 = b16 >> 1
    if !b16[2] { os.exit(1) }
    b16[2] = false
    if b16[2] { os.exit(2) }

    // Tier 2: 33..64
    bitset[48] b48 = bitset[48](0)
    b48[0] = true
    b48[35] = true
    b48 = b48 << 4
    b48 = b48 >> 2
    if !b48[2] || !b48[37] { os.exit(3) }
    b48[37] = false
    if b48[37] { os.exit(4) }

    // Tier 3: > 64
    bitset[128] b128 = bitset[128](0)
    b128[3] = true
    b128[70] = true
    b128 = b128 << 5
    if !b128[8] || !b128[75] { os.exit(5) }
    b128 = b128 >> 3
    if !b128[5] || !b128[72] { os.exit(6) }
    b128[72] = false
    if b128[72] { os.exit(7) }

    // Secret bitsets across tiers
    secret bitset[16] s16 = secret(bitset[16](0))
    secret bitset[48] s48 = secret(bitset[48](0))
    _ = s16
    _ = s48
    return
}
`
		_, stderr, code, sig := testkit.CompileAndRunC(t, src)
		if sig || code != 0 {
			t.Fatalf("bitset shifts test failed: code=%d sig=%v stderr=%q", code, sig, stderr)
		}
	})

	t.Run("hardened_shift_oob_32", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping GCC test in -short mode")
		}
		src := `package main
import std/os
fn shl16(bitset[16] b, usize n) bitset[16] {
    require n < 16
    return b << n
}
fn main() {
    bitset[16] b = bitset[16](1)
    b = shl16(b, 2)
    if !b[2] { os.exit(1) }
    return
}
`
		res := testkit.CheckOK(t, src, testkit.Hardened())
		var mainC string
		for _, f := range res.Artifacts.Files {
			if f.RelPath == "main.c" {
				mainC = f.Content
				break
			}
		}
		m := regexp.MustCompile(`uint(?:16|32)_t\s+([A-Za-z0-9_]*shl16)\s*\(`).FindStringSubmatch(mainC)
		if len(m) < 2 {
			t.Fatalf("could not locate shl16 in main.c")
		}
		driver := `#include <stdint.h>
#include <stddef.h>
uint16_t ` + m[1] + `(uint16_t b, size_t n);
int main(void) { return (int)` + m[1] + `(1u, 16u); }
`
		_, _, code, sig := buildAndRunWithDriver(t, src, driver, testkit.Hardened())
		if !sig && code == 0 {
			t.Fatalf("expected trap for bitset[16] shift >= 16")
		}
	})

	t.Run("hardened_shift_oob_64", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping GCC test in -short mode")
		}
		src := `package main
import std/os
fn shr48(bitset[48] b, usize n) bitset[48] {
    require n < 48
    return b >> n
}
fn main() {
    bitset[48] b = bitset[48](4)
    b = shr48(b, 2)
    if !b[0] { os.exit(1) }
    return
}
`
		res := testkit.CheckOK(t, src, testkit.Hardened())
		var mainC string
		for _, f := range res.Artifacts.Files {
			if f.RelPath == "main.c" {
				mainC = f.Content
				break
			}
		}
		m := regexp.MustCompile(`uint64_t\s+([A-Za-z0-9_]*shr48)\s*\(`).FindStringSubmatch(mainC)
		if len(m) < 2 {
			t.Fatalf("could not locate shr48 in main.c")
		}
		driver := `#include <stdint.h>
#include <stddef.h>
uint64_t ` + m[1] + `(uint64_t b, size_t n);
int main(void) { return (int)` + m[1] + `(4ULL, 48u); }
`
		_, _, code, sig := buildAndRunWithDriver(t, src, driver, testkit.Hardened())
		if !sig && code == 0 {
			t.Fatalf("expected trap for bitset[48] shift >= 48")
		}
	})
}

func TestCTComparisonsAndDeclassify(t *testing.T) {
	src := `package main
import std/ct
import std/os

fn compareUnsigned(secret u64 a, secret u64 b) secret bool {
    secret bool lt = (a < b)
    secret bool gt = (a > b)
    secret bool le = (a <= b)
    secret bool ge = (a >= b)
    return ct.and(gt, ct.and(ge, ct.and(ct.not(lt), ct.not(le))))
}

fn main() {
    secret u64 u1 = secret(u64(99))
    secret u64 u2 = secret(u64(42))
    if !declassify(compareUnsigned(u1, u2)) { os.exit(1) }

    // Declassify secret scalar
    secret u64 s = secret(u64(0x1234))
    if declassify(s) != 0x1234 { os.exit(2) }

    // for range over plain array & view into secret accumulator
    [4]u8 a = [4]u8{1, 2, 3, 4}
    secret u64 acc = secret(u64(0))
    for _, v := range a {
        acc = ct.xor(acc, secret(u64(v)))
    }
    if declassify(acc) != 4 { os.exit(3) }

    view[u8] av = a[:]
    secret u64 acc2 = secret(u64(0))
    for _, v := range av {
        acc2 = ct.xor(acc2, secret(u64(v)))
    }
    if declassify(acc2) != 4 { os.exit(4) }

    return
}
`
	_, stderr, code, sig := testkit.CompileAndRunC(t, src)
	if sig || code != 0 {
		t.Fatalf("CT comparison/declassify test failed: code=%d sig=%v stderr=%q", code, sig, stderr)
	}
}

func TestVecSlotWithTryWithAndDefer(t *testing.T) {
	t.Run("vec_slot_with_tryWith_and_lifo_defer", func(t *testing.T) {
		src := `package main
import std/os

struct Item {
    pub i32 id
    pub i32 val
}

fn testDeferControlFlow() i32 {
    i32 trace = 0
    defer {
        if trace >= 0 && trace <= 1000000 {
            trace = trace * 10 + 1
        }
    }
    for i32 i = 0; i < 4; i += 1 {
        defer {
            if trace >= 0 && trace <= 1000000 {
                trace = trace * 10 + 2
            }
        }
        if i == 0 {
            continue
        }
        if i == 2 {
            break
        }
        if trace >= 0 && trace <= 1000000 {
            trace = trace * 10 + 9
        }
    }
    return trace
}

fn testEarlyReturnDefer() i32 {
    i32 out = 0
    defer { out += 100 }
    {
        defer { out += 20 }
        return out
    }
    return 0
}

fn main() {
    // vec push/pop/index/slice/for range
    v := vec[i32]{}
    v.reserve(8)
    _ = v.push(10)
    _ = v.push(20)
    _ = v.push(30)
    _ = v.push(40)
    p := v.pop()
    if p == nil || i32(p) != 40 { os.exit(1) }
    if v.len() != 3 { os.exit(2) }
    i32 vsum = 0
    for x := range v[0:3] {
        if x <= 1000 && vsum >= -10000 && vsum <= 10000 {
            vsum += i32(x)
        }
    }
    if vsum != 3 { os.exit(3) }

    // slot insert / for range handle+val / with
    arena := slot[Item]{}
    h1 := arena.insert(Item{1, 10})
    h2 := arena.insert(Item{2, 20})
    arena.with(h1, it) {
        i32 iv = it.val
        if iv >= -1000 && iv <= 1000 {
            it.val = iv + 5
        }
    }
    _ = arena.remove(h2)
    i32 total = 0
    for h, it := range arena {
        i32 iv = it.val
        if arena.contains(h) && total >= -10000 && total <= 10000 && iv >= -1000 && iv <= 1000 {
            total += iv
        }
    }
    if total != 15 { os.exit(8) }

    // defer control flow:
    // i=0: defer(2) runs on continue -> trace=2
    // i=1: trace=29, defer(2) runs -> trace=292
    // i=2: defer(2) runs on break -> trace=2922
    // return evaluates trace (2922) before func-exit defer(1) runs on local copy
    if testDeferControlFlow() != 2922 { os.exit(9) }
    _ = testEarlyReturnDefer()

    return
}
`
		_, stderr, code, sig := testkit.CompileAndRunC(t, src, testkit.Karex())
		if sig || code != 0 {
			t.Fatalf("vec/slot/tryWith/defer test failed: code=%d sig=%v stderr=%q", code, sig, stderr)
		}
	})

	t.Run("stale_slot_handle_trap", func(t *testing.T) {
		src := `package main
struct Entry {
    pub i32 x
}
fn main() {
    arena := slot[Entry]{}
    h := arena.insert(Entry{7})
    _ = arena.remove(h)
    arena.with(h, e) {
        e.x = 9
    }
    return
}
`
		_, _, code, sig := testkit.CompileAndRunC(t, src, testkit.Karex())
		if !sig && code == 0 {
			t.Fatalf("expected runtime trap on stale slot handle access via with")
		}
	})
}

func TestStdlibRuntimeBridges(t *testing.T) {
	t.Run("conv_slice_io_fs_time_math_os", func(t *testing.T) {
		tmpFile := filepath.Join(t.TempDir(), "karsis_fs_test.txt")
		src := `package main
import std/conv
import std/binary
import std/slice
import std/io
import std/fs
import std/time
import std/math
import std/os

fn main() {
    // conv: parse, parseRadix, fmtFloat, StrBuf, negative invalid/overflow
    v1, e1 := conv.parse[i32]("123")
    if e1 != conv.Err.OK || v1 != 123 { os.exit(1) }
    v2, e2 := conv.parseRadix("ff", u8(16))
    if e2 != conv.Err.OK || v2 != 255 { os.exit(2) }
    _, eBad := conv.parse[i32]("not_a_num")
    if eBad == conv.Err.OK { os.exit(3) }
    _, eOv := conv.parse[u8]("999")
    if eOv == conv.Err.OK { os.exit(4) }

    conv.StrBuf[64] sb = conv.StrBuf[64]()
    sb.str("v=")
    sb.fmt(i64(42))
    sb.fmtFloat(3.5, u8(1))
    if sb.len() == 0 { os.exit(5) }

    // slice: copy, fill, eq, find, binary: toBytes/fromBytes LE/BE
    [4]u8 a = [4]u8{}
    [4]u8 b = [4]u8{}
    slice.fill(a[:], u8(7))
    slice.copy(b[:], a[:])
    if !slice.eq(a[:], b[:]) { os.exit(6) }
    idx := slice.find(a[:], u8(7))
    if idx == nil || usize(idx) != 0 { os.exit(7) }
    [4]u8 le = [4]u8{}
    binary.toBytes[0, u32](le[0:4], u32(0x11223344))
    if binary.fromBytes[u32, 0](le[0:4]) != 0x11223344 { os.exit(8) }
    [4]u8 be = [4]u8{}
    binary.toBytes[1, u32](be[0:4], u32(0x11223344))
    if binary.fromBytes[u32, 1](be[0:4]) != 0x11223344 { os.exit(9) }

    // io: write
    _, ioErr := io.write("ok\n")
    _ = ioErr

    // fs: open/write/read/seek/stat/close + invalid path
    badF, badErr := fs.open("/nonexistent/karsis/does_not_exist_12345.tmp", fs.OpenMode.READ)
    if badErr == io.Err.OK || badF != nil {
        os.exit(10)
    }
    fOpt, fErr := fs.open("` + filepath.ToSlash(tmpFile) + `", fs.OpenMode.WRITE_TRUNC)
    if fErr != io.Err.OK || fOpt == nil { os.exit(11) }
    f := fs.File(fOpt)
    wn, wErr := f.write("hello")
    if wErr != io.Err.OK || wn != 5 {
        _ = f.close()
        os.exit(12)
    }
    _ = f.close()
    rOpt, rOpenErr := fs.open("` + filepath.ToSlash(tmpFile) + `", fs.OpenMode.READ)
    if rOpenErr != io.Err.OK || rOpt == nil { os.exit(13) }
    rf := fs.File(rOpt)
    _, _ = rf.seek(0, fs.SeekOrigin.START)
    [8]u8 rbuf = [8]u8{}
    rn, rErr := rf.read(rbuf[:5])
    if rErr != io.Err.OK || rn != 5 {
        _ = rf.close()
        os.exit(14)
    }
    st, stErr := rf.stat()
    _ = st
    if stErr != io.Err.OK {
        _ = rf.close()
        os.exit(15)
    }
    _ = rf.close()

    // time: now / elapsed / to[MS/US/NS/SEC]
    t0 := time.now()
    el := t0.elapsed()
    _ = el.to[time.MS]()
    _ = el.to[time.US]()
    _ = el.to[time.NS]()
    _ = el.to[time.SEC]()

    // math: checkedAdd/Sub/Mul, tryToI64, clamp
    sa, ovA := math.checkedAdd(i64(10), i64(5))
    if ovA || sa != 15 { os.exit(16) }
    ss, ovS := math.checkedSub(i64(10), i64(5))
    if ovS || ss != 5 { os.exit(17) }
    sm, ovM := math.checkedMul(i64(6), i64(7))
    if ovM || sm != 42 { os.exit(18) }
    ti, tiOk := math.tryToI64(u64(99))
    if !tiOk || ti != 99 { os.exit(19) }
    if math.clamp(15, 0, 10) != 10 { os.exit(20) }

    // os.randomBytes
    [16]u8 rnd = [16]u8{}
    if os.randomBytes(rnd[:]) != io.Err.OK { os.exit(21) }

    return
}
`
		_, stderr, code, sig := testkit.CompileAndRunC(t, src)
		if sig || code != 0 {
			t.Fatalf("stdlib bridge test failed: code=%d sig=%v stderr=%q", code, sig, stderr)
		}
	})
}

func TestSelfTestAndMetal(t *testing.T) {
	t.Run("self_test_on_exit0", func(t *testing.T) {
		src := `package main
fn main() {
    return
}
`
		_, stderr, code, sig := testkit.CompileAndRunC(t, src, testkit.SelfTest())
		if sig || code != 0 {
			t.Fatalf("expected --self-test=on exit 0, got code=%d sig=%v stderr=%q", code, sig, stderr)
		}
	})

	t.Run("metal_emit_guards", func(t *testing.T) {
		src := `package main
fn add(i32 a, i32 b) i32 {
    require a >= 0 && a <= 10 && b >= 0 && b <= 10
    return a + b
}
fn main() {
    _ = add(1, 2)
}
`
		res := testkit.CheckOK(t, src, testkit.Metal())
		var rtH, rtC string
		for _, f := range res.Artifacts.Files {
			switch f.RelPath {
			case "karsis_runtime.h":
				rtH = f.Content
			case "karsis_runtime.c":
				rtC = f.Content
			}
		}
		if !strings.Contains(rtH, "KARSIS_METAL") || !strings.Contains(rtC, "KARSIS_METAL") {
			t.Fatalf("expected KARSIS_METAL guards in emitted runtime header/source")
		}
	})
}

func TestControlFlowAndMisc(t *testing.T) {
	src := `package main
import std/os

enum SignedCode {
    MIN = -2147483648,
    NEG = -1,
    ZERO = 0,
    POS = 1
}

struct Counter {
    pub i32 n
}

fn pair(i32 x) (i32 a, i32 b) {
    require x >= -1000 && x <= 1000
    return {x + 1, x + 2}
}

fn classify(SignedCode c) i32 {
    switch c {
    case SignedCode.MIN, SignedCode.NEG {
        return -10
    }
    case SignedCode.ZERO {
        return 0
    }
    default {
        return 10
    }
    }
}

fn main() {
    // Tagged switch with multi-expr case + default + INT32_MIN enum
    if classify(SignedCode.MIN) != -10 { os.exit(1) }
    if classify(SignedCode.NEG) != -10 { os.exit(2) }
    if classify(SignedCode.ZERO) != 0 { os.exit(3) }
    if classify(SignedCode.POS) != 10 { os.exit(4) }

    // IncDecStmt on local, struct field, and pointer
    i32 x = 10
    x++
    x--
    x++
    if x != 11 { os.exit(6) }

    Counter c = Counter{5}
    i32 cn = c.n
    if cn >= 0 && cn < 100 {
        c.n = cn + 1
    }
    if c.n != 6 { os.exit(7) }

    i32* p = &x
    if p >= -1000 && p < 1000 {
        p++
    }
    if x != 12 { os.exit(8) }

    // multi-return with _ discard
    _, second := pair(10)
    if second != 12 { os.exit(9) }

    return
}
`
	_, stderr, code, sig := testkit.CompileAndRunC(t, src)
	if sig || code != 0 {
		t.Fatalf("control flow/misc test failed: code=%d sig=%v stderr=%q", code, sig, stderr)
	}
}

func TestTimeDateTimeRoundTrip(t *testing.T) {
	src := `package main
import "std/time"
import "std/os"

fn main() {
    // Epoch: 1970-01-01T00:00:00.123Z
    time.DateTime epoch = time.DateTime{1970, 1, 1, 0, 0, 0, 123}
    time.SystemTime stEpoch = epoch.toSystemTime()
    if stEpoch.asSecs() != 0 { os.exit(1) }
    if stEpoch.subsecNanos() != 123 { os.exit(2) }
    time.DateTime backEpoch = stEpoch.toUTC()
    if backEpoch.year != 1970 || backEpoch.month != 1 || backEpoch.day != 1 || backEpoch.nanos != 123 { os.exit(3) }

    // Leap day: 2000-02-29T23:59:59Z
    time.DateTime leap = time.DateTime{2000, 2, 29, 23, 59, 59, 456}
    time.SystemTime stLeap = leap.toSystemTime()
    time.DateTime backLeap = stLeap.toUTC()
    if backLeap.year != 2000 || backLeap.month != 2 || backLeap.day != 29 || backLeap.hour != 23 || backLeap.min != 59 || backLeap.sec != 59 || backLeap.nanos != 456 { os.exit(4) }

    // Pre-epoch: 1969-12-31T23:59:59Z (-1 sec)
    time.DateTime pre = time.DateTime{1969, 12, 31, 23, 59, 59, 0}
    time.SystemTime stPre = pre.toSystemTime()
    if stPre.asSecs() != -1 { os.exit(5) }
    time.DateTime backPre = stPre.toUTC()
    if backPre.year != 1969 || backPre.month != 12 || backPre.day != 31 || backPre.hour != 23 || backPre.min != 59 || backPre.sec != 59 { os.exit(6) }

    // unixNow().toUTC() and utcNow() sanity
    time.DateTime now = time.unixNow().toUTC()
    if now.year < 2024 || now.month < 1 || now.month > 12 || now.day < 1 || now.day > 31 { os.exit(7) }
    time.DateTime unow = time.utcNow()
    if unow.year < 2024 || unow.month < 1 || unow.month > 12 || unow.day < 1 || unow.day > 31 { os.exit(8) }

    return
}
`
	_, stderr, code, sig := testkit.CompileAndRunC(t, src)
	if sig || code != 0 {
		t.Fatalf("time.DateTime round-trip failed: code=%d sig=%v stderr=%q", code, sig, stderr)
	}
}
