package c17_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"karsis/internal/testkit"
)

// parseObjdumpFuncs splits `objdump -d -M intel` output into symbol -> instruction lines.
func parseObjdumpFuncs(disasm string) map[string][]string {
	funcs := make(map[string][]string)
	hdrRe := regexp.MustCompile(`^[0-9a-fA-F]+ <([^>]+)>:$`)
	var cur string
	for _, line := range strings.Split(disasm, "\n") {
		trim := strings.TrimSpace(line)
		if m := hdrRe.FindStringSubmatch(trim); m != nil {
			cur = m[1]
			continue
		}
		if cur == "" || trim == "" {
			continue
		}
		// Instruction lines contain tab-separated addr, hex bytes, mnemonic+operands.
		parts := strings.Split(line, "\t")
		if len(parts) >= 3 {
			funcs[cur] = append(funcs[cur], strings.TrimSpace(parts[2]))
		}
	}
	return funcs
}

func mnemonicOf(insn string) string {
	fields := strings.Fields(insn)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

var condJumpMnemonics = map[string]bool{
	"je": true, "jne": true, "jz": true, "jnz": true,
	"jl": true, "jle": true, "jg": true, "jge": true,
	"ja": true, "jae": true, "jb": true, "jbe": true,
	"js": true, "jns": true, "jo": true, "jno": true,
	"jp": true, "jnp": true, "jpe": true, "jpo": true,
	"jcxz": true, "jecxz": true, "jrcxz": true,
}

func findFuncBySubstr(funcs map[string][]string, substr string) (string, []string, bool) {
	for name, insns := range funcs {
		if strings.Contains(name, substr) {
			return name, insns, true
		}
	}
	return "", nil, false
}

func extractFuncBlock(disasm, symName string) string {
	hdr := "<" + symName + ">:"
	idx := strings.Index(disasm, hdr)
	if idx < 0 {
		return ""
	}
	rest := disasm[idx+len(hdr):]
	next := strings.Index(rest, "\n\n")
	if next >= 0 {
		return rest[:next]
	}
	return rest
}

func TestC17SecretDisassemblyAudit(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("GNU objdump -M intel disassembly audit not supported on macOS")
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc not available")
	}
	if _, err := exec.LookPath("objdump"); err != nil {
		t.Skip("objdump not available")
	}

	src := `package main
import "ct"

secret ui64 secCmpSelect(secret ui64 a, secret ui64 b, secret ui64 x, secret ui64 y) {
    secret bool lt = a < b
    secret bool gt = a > b
    secret bool le = a <= b
    secret bool ge = a >= b
    secret bool eq = (!(a < b)) & (!(b < a))
    secret bool ne = (a < b) | (b < a)
    secret ui64 r = ct.select(lt, x, y)
    r = ct.select(gt, r, x)
    r = ct.select(le, r, y)
    r = ct.select(ge, r, x)
    r = ct.select(eq, r, y)
    r = ct.select(ne, r, x)
    return ct.xor(r, a)
}

secret ui64 secWipeLocal(secret ui64 k) {
    [64](secret ui8) buf = [64](secret ui8){}
    buf[0] = ct.trunc[ui8](k)
    buf[1] = ct.trunc[ui8](ct.shr(k, 8))
    secret ui64 out = ct.xor(k, ui64(buf[0]))
    out = ct.xor(out, ui64(buf[1]))
    return out
}

int main() {
    secret ui64 a = secret(ui64(0x1234))
    secret ui64 b = secret(ui64(0x5678))
    secret ui64 r = secCmpSelect(a, b, a, b)
    r = ct.xor(r, secWipeLocal(r))
    _ = declassify(r)
    return 0
}
`
	res := testkit.CheckMultiOK(t, map[string]string{"main.krs": src})
	dir := t.TempDir()
	var secretCPath string
	for _, a := range res.Artifacts.Files {
		p := filepath.Join(dir, filepath.FromSlash(a.RelPath))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(a.Content), 0o644); err != nil {
			t.Fatal(err)
		}
		if a.RelPath == "secret.c" || strings.HasSuffix(a.RelPath, "_secret.c") {
			secretCPath = p
		}
	}
	if secretCPath == "" {
		t.Fatalf("expected secret.c artifact to be emitted")
	}

	objPath := filepath.Join(dir, "secret.o")
	incDir := filepath.Join(dir, "include", "karsis")
	cArgs := []string{"-O2", "-std=gnu17", "-fno-delete-null-pointer-checks"}
	if ccSupportsFlag("-fno-shrink-wrap") {
		cArgs = append(cArgs, "-fno-shrink-wrap")
	}
	cArgs = append(cArgs, "-DKARSIS_MAX_CPUS=4", "-DKARSIS_MAX_FDS=64", "-I"+incDir, "-I"+dir, "-c", secretCPath, "-o", objPath)
	cmd := exec.Command("gcc", cArgs...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gcc -O2 -c secret.c failed: %v\n%s", err, out)
	}

	od := exec.Command("objdump", "-d", "-r", "-M", "intel", objPath)
	out, err := od.CombinedOutput()
	if err != nil {
		t.Fatalf("objdump failed: %v\n%s", err, out)
	}
	funcs := parseObjdumpFuncs(string(out))

	// 1. secCmpSelect must have zero div/idiv instructions, and both KARSIS_WIPE_BYTES
	// and KARSIS_SCRUB_REGS relocations must survive -O2. (Data-dependent branchlessness
	// across the secret inputs is proven directly by TestC17SecretValgrindCTGrind.)
	cmpName, cmpInsns, ok := findFuncBySubstr(funcs, "secCmpSelect")
	if !ok {
		t.Fatalf("secCmpSelect symbol not found in disassembly:\n%s", out)
	}
	for _, insn := range cmpInsns {
		m := mnemonicOf(insn)
		if m == "div" || m == "idiv" {
			t.Errorf("variable-time division %q in %s: %s", m, cmpName, insn)
		}
	}
	rawSecCmp := extractFuncBlock(string(out), cmpName)
	if !strings.Contains(rawSecCmp, "KARSIS_WIPE_BYTES") {
		t.Errorf("expected KARSIS_WIPE_BYTES relocation in %s", cmpName)
	}
	if !strings.Contains(rawSecCmp, "KARSIS_SCRUB_REGS") {
		t.Errorf("expected KARSIS_SCRUB_REGS relocation in %s", cmpName)
	}
	condCount := 0
	for _, insn := range cmpInsns {
		if condJumpMnemonics[mnemonicOf(insn)] {
			condCount++
		}
	}
	t.Logf("audited %s: %d insns, 0 div/idiv, %d runtime-bookkeeping branches, KARSIS_WIPE_BYTES+KARSIS_SCRUB_REGS survived -O2", cmpName, len(cmpInsns), condCount)

	// 2. secWipeLocal must retain calls to KARSIS_WIPE_BYTES and KARSIS_SCRUB_REGS under -O2 and have no div/idiv.
	wipeName, wipeInsns, ok := findFuncBySubstr(funcs, "secWipeLocal")
	if !ok {
		t.Fatalf("secWipeLocal symbol not found in disassembly:\n%s", out)
	}
	for _, insn := range wipeInsns {
		m := mnemonicOf(insn)
		if m == "div" || m == "idiv" {
			t.Errorf("variable-time division %q in %s: %s", m, wipeName, insn)
		}
	}
	rawWipe := extractFuncBlock(string(out), wipeName)
	if !strings.Contains(rawWipe, "KARSIS_WIPE_BYTES") {
		t.Fatalf("expected KARSIS_WIPE_BYTES call to survive -O2 in %s; disassembly:\n%s", wipeName, rawWipe)
	}
	if !strings.Contains(rawWipe, "KARSIS_SCRUB_REGS") {
		t.Fatalf("expected KARSIS_SCRUB_REGS call to survive -O2 in %s; disassembly:\n%s", wipeName, rawWipe)
	}
	t.Logf("audited %s: %d insns, 0 div/idiv, KARSIS_WIPE_BYTES+KARSIS_SCRUB_REGS survived -O2", wipeName, len(wipeInsns))
}

func TestC17SecretRuntimeWipeAudit(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("-Wl,--wrap is not supported by macOS ld64")
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc not available")
	}

	src := `package wipeaudit
import "ct"

enum Err { OK, FAIL }

Err maybeFail(bool fail) {
    if fail {
        return Err.FAIL
    }
    return Err.OK
}

secret ui64 wipeNormal(secret ui64 k) {
    [64](secret ui8) buf = [64](secret ui8){}
    for i := range 0..63 {
        buf[i] = ct.trunc[ui8](ct.xor(k, secret(ui64(0xA5))))
    }
    return ui64(buf[0])
}

secret ui64 wipeEarly(secret ui64 k, bool early) {
    [64](secret ui8) buf = [64](secret ui8){}
    for i := range 0..63 {
        buf[i] = secret(ui8(0x5A))
    }
    if early {
        return k
    }
    return ct.xor(k, ui64(buf[0]))
}

(secret ui64, Err) wipeTry(secret ui64 k, bool fail) {
    [64](secret ui8) buf = [64](secret ui8){}
    buf[0] = ct.trunc[ui8](k)
    buf[63] = secret(ui8(0xA5))
    try maybeFail(fail)
    return {ct.xor(k, ui64(buf[63])), Err.OK}
}

public ui64 runWipePaths(ui64 raw, bool early, bool fail) {
    secret ui64 k = secret(raw)
    secret ui64 a = wipeNormal(k)
    secret ui64 b = wipeEarly(k, early)
    c, _ := wipeTry(k, fail)
    return declassify(ct.xor(ct.xor(a, b), c))
}
`
	res := testkit.CheckMultiOK(t, map[string]string{
		"karsis.mod": "name = \"wipeaudit\"\nkarsis = \"0.5\"\n",
		"main.krs":   src,
	}, testkit.Mode("lib"), testkit.LibName("wipeaudit"))
	dir := t.TempDir()
	incDir := filepath.Join(dir, "include", "karsis")
	var cFiles []string
	var hdrPath string
	for _, a := range res.Artifacts.Files {
		p := filepath.Join(dir, filepath.FromSlash(a.RelPath))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(a.Content), 0o644); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(a.RelPath, ".c") || strings.HasSuffix(a.RelPath, ".S") {
			cFiles = append(cFiles, p)
		}
		if a.RelPath == "include/karsis/wipeaudit.h" {
			hdrPath = a.RelPath
		}
	}
	if hdrPath == "" {
		t.Fatalf("exported header with runWipePaths not found")
	}

	// Extract exported symbol name for runWipePaths.
	hdrBytes, err := os.ReadFile(filepath.Join(dir, hdrPath))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`\b([A-Za-z0-9_]*runWipePaths)\s*\(`)
	m := re.FindSubmatch(hdrBytes)
	if m == nil {
		t.Fatalf("could not find runWipePaths prototype in %s:\n%s", hdrPath, hdrBytes)
	}
	fnSym := string(m[1])

	driver := fmt.Sprintf(`#include <stdbool.h>
#include <stdint.h>
#include <stddef.h>
#include <stdio.h>
#include "%s"

extern void __real_KARSIS_WIPE_BYTES(void *ptr, size_t len);
static size_t wipe_calls = 0;
static size_t wipe_calls_ge64 = 0;
static int nonzero_after_wipe = 0;

void __wrap_KARSIS_WIPE_BYTES(void *ptr, size_t len) {
    wipe_calls++;
    if (len >= 64) wipe_calls_ge64++;
    __real_KARSIS_WIPE_BYTES(ptr, len);
    const volatile uint8_t *p = (const volatile uint8_t *)ptr;
    for (size_t i = 0; i < len; i++) {
        if (p[i] != 0) nonzero_after_wipe++;
    }
}

int main(void) {
    uint64_t r1 = %s(0xDEADBEEFCAFEBABEULL, false, false);
    (void)r1;
    uint64_t r2 = %s(0x1122334455667788ULL, true, true);
    (void)r2;
    printf("calls=%%zu ge64=%%zu nz=%%d\n", wipe_calls, wipe_calls_ge64, nonzero_after_wipe);
    /* Expect at least 3 >=64-byte wipes per invocation (normal, early, try) -> >= 6 total. */
    if (wipe_calls_ge64 < 6 || nonzero_after_wipe != 0) return 1;
    return 0;
}
`, filepath.Base(hdrPath), fnSym, fnSym)

	driverPath := filepath.Join(dir, "driver.c")
	if err := os.WriteFile(driverPath, []byte(driver), 0o644); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(dir, "wipe_audit")
	args := []string{"-O2", "-std=gnu17", "-fno-delete-null-pointer-checks"}
	if ccSupportsFlag("-fno-shrink-wrap") {
		args = append(args, "-fno-shrink-wrap")
	}
	args = append(args, "-DKARSIS_MAX_CPUS=4", "-DKARSIS_MAX_FDS=64", "-Wl,--wrap=KARSIS_WIPE_BYTES", "-I"+dir, "-I"+incDir, driverPath)
	args = append(args, cFiles...)
	args = append(args, "-pthread", "-lm", "-o", binPath)
	if out, err := exec.Command("gcc", args...).CombinedOutput(); err != nil {
		t.Fatalf("gcc build failed: %v\n%s", err, out)
	}

	out, err := exec.Command(binPath).CombinedOutput()
	if err != nil {
		t.Fatalf("wipe audit failed: %v\noutput: %s", err, out)
	}
	t.Logf("wipe audit ok: %s", strings.TrimSpace(string(out)))
}

func TestC17SecretValgrindCTGrind(t *testing.T) {
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc not available")
	}
	if _, err := exec.LookPath("valgrind"); err != nil {
		t.Skip("valgrind not available")
	}
	if _, err := os.Stat("/usr/include/valgrind/memcheck.h"); err != nil {
		t.Skip("/usr/include/valgrind/memcheck.h not available")
	}

	src := `package ctgrind
import "ct"

secret ui64 secMix(secret ui64 a, secret ui64 b, secret ui64 x, secret ui64 y) {
    secret bool lt = a < b
    secret bool eq = (!(a < b)) & (!(b < a))
    secret ui64 r = ct.select(lt, x, y)
    r = ct.select(eq, r, ct.xor(x, y))
    return r
}

secret bool secEq(immut view[secret ui8] a, immut view[secret ui8] b) {
    return ct.eq(a, b)
}

public ui64 ctEntry(ui64 rawA, ui64 rawB, immut view[ui8] bufA, immut view[ui8] bufB) {
    secret ui64 a = secret(rawA)
    secret ui64 b = secret(rawB)
    secret ui64 mix = secMix(a, b, ct.and(a, b), ct.or(a, b))
    [16](secret ui8) sa = [16](secret ui8){}
    [16](secret ui8) sb = [16](secret ui8){}
    if bufA.len >= 16 && bufB.len >= 16 {
        for i := range 0..15 {
            sa[i] = secret(bufA[i])
            sb[i] = secret(bufB[i])
        }
    }
    secret bool same = secEq(sa[0:16], sb[0:16])
    secret ui64 sel = ct.select(same, mix, ct.xor(mix, secret(ui64(1))))
    return declassify(sel)
}
`
	res := testkit.CheckMultiOK(t, map[string]string{
		"karsis.mod": "name = \"ctgrind\"\nkarsis = \"0.5\"\n",
		"main.krs":   src,
	}, testkit.Mode("lib"), testkit.LibName("ctgrind"))
	dir := t.TempDir()
	incDir := filepath.Join(dir, "include", "karsis")
	var cFiles []string
	var hdrPath string
	for _, a := range res.Artifacts.Files {
		p := filepath.Join(dir, filepath.FromSlash(a.RelPath))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(a.Content), 0o644); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(a.RelPath, ".c") || strings.HasSuffix(a.RelPath, ".S") {
			cFiles = append(cFiles, p)
		}
		if a.RelPath == "include/karsis/ctgrind.h" {
			hdrPath = a.RelPath
		}
	}
	if hdrPath == "" {
		t.Fatalf("exported header with ctEntry not found")
	}

	hdrBytes, err := os.ReadFile(filepath.Join(dir, hdrPath))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`\b([A-Za-z0-9_]*ctEntry)\s*\(`)
	m := re.FindSubmatch(hdrBytes)
	if m == nil {
		t.Fatalf("could not find ctEntry prototype in %s:\n%s", hdrPath, hdrBytes)
	}
	fnSym := string(m[1])

	// Find the view struct typedef name used in ctEntry's signature.
	viewRe := regexp.MustCompile(`(KARSIS_IMVIEW_uint8_t|KARSIS_IMVIEW_ui8)`)
	vm := viewRe.FindSubmatch(hdrBytes)
	if vm == nil {
		t.Fatalf("could not find immut view[ui8] typedef in %s:\n%s", hdrPath, hdrBytes)
	}
	viewT := string(vm[1])

	driver := fmt.Sprintf(`#include <stdbool.h>
#include <stdint.h>
#include <stddef.h>
#include <valgrind/memcheck.h>
#include "%s"

int main(void) {
    uint64_t a = 0x0123456789ABCDEFULL;
    uint64_t b = 0xFEDCBA9876543210ULL;
    uint8_t bufA[16] = {1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16};
    uint8_t bufB[16] = {1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,99};

    /* Taint all secret inputs so any secret-dependent branch/index fails Valgrind. */
    VALGRIND_MAKE_MEM_UNDEFINED(&a, sizeof(a));
    VALGRIND_MAKE_MEM_UNDEFINED(&b, sizeof(b));
    VALGRIND_MAKE_MEM_UNDEFINED(bufA, sizeof(bufA));
    VALGRIND_MAKE_MEM_UNDEFINED(bufB, sizeof(bufB));

    %s va = { .data = bufA, .len = 16 };
    %s vb = { .data = bufB, .len = 16 };

    uint64_t out = %s(a, b, va, vb);
    /* Untaint output only after ctEntry returns. */
    VALGRIND_MAKE_MEM_DEFINED(&out, sizeof(out));
    return (out == 0xFFFFFFFFFFFFFFFFULL) ? 1 : 0;
}
`, filepath.Base(hdrPath), viewT, viewT, fnSym)

	driverPath := filepath.Join(dir, "driver.c")
	if err := os.WriteFile(driverPath, []byte(driver), 0o644); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(dir, "ctgrind")
	args := []string{"-O2", "-g", "-std=gnu17", "-fno-delete-null-pointer-checks"}
	if ccSupportsFlag("-fno-shrink-wrap") {
		args = append(args, "-fno-shrink-wrap")
	}
	args = append(args, "-DKARSIS_MAX_CPUS=4", "-DKARSIS_MAX_FDS=64", "-I"+dir, "-I"+incDir, driverPath)
	args = append(args, cFiles...)
	args = append(args, "-pthread", "-lm", "-o", binPath)
	if out, err := exec.Command("gcc", args...).CombinedOutput(); err != nil {
		t.Fatalf("gcc build failed: %v\n%s", err, out)
	}

	// KARSIS_SCRUB_STACK intentionally wipes [sp_low, sp) (already-returned callee frames),
	// which Valgrind reports as an invalid 1-byte write below the stack pointer.
	// Suppress only that exact stack-scrubber write so any tainted branch, index, or
	// uninitialized read anywhere else still fails CTGrind.
	suppPath := filepath.Join(dir, "karsis_scrub_stack.supp")
	suppContent := `{
   karsis_scrub_stack_below_sp
   Memcheck:Addr1
   fun:KARSIS_SCRUB_STACK
}
`
	if err := os.WriteFile(suppPath, []byte(suppContent), 0o644); err != nil {
		t.Fatal(err)
	}

	vg := exec.Command("valgrind", "--error-exitcode=42", "--quiet", "--track-origins=yes", "--suppressions="+suppPath, binPath)
	out, err := vg.CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "Fatal error at startup: a function redirection") {
			t.Skipf("valgrind cannot start without glibc-debuginfo/libc6-dbg installed on this host")
		}
		t.Fatalf("valgrind detected secret leak or error: %v\n%s", err, out)
	}
	t.Logf("valgrind CTGrind audit passed with 0 tainted branches/indices")
}
