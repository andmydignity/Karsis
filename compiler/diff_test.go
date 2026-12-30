package compiler_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"karsis/internal/testkit"
)

func findTSRunner() (bin string, args []string, ok bool) {
	if p, err := exec.LookPath("bun"); err == nil {
		return p, []string{"run"}, true
	}
	if p, err := exec.LookPath("deno"); err == nil {
		return p, []string{"run", "--quiet", "--no-check"}, true
	}
	if p, err := exec.LookPath("node"); err == nil {
		return p, []string{"--no-warnings"}, true
	}
	return "", nil, false
}

func runC23Program(t *testing.T, src string, opts ...testkit.Opt) (stdout string, exitCode int) {
	t.Helper()
	res := testkit.CheckOK(t, src, opts...)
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
	binPath := filepath.Join(dir, "prog")
	args := []string{
		"-std=gnu17", "-O2",
		"-fno-delete-null-pointer-checks",
		"-DKARSIS_MAX_CPUS=4",
		"-DKARSIS_MAX_FDS=64",
		"-I" + incDir,
	}
	args = append(args, cFiles...)
	args = append(args, "-pthread", "-lm", "-o", binPath)
	if out, err := exec.Command("gcc", args...).CombinedOutput(); err != nil {
		t.Fatalf("gcc build failed: %v\n%s", err, out)
	}
	var outBuf, errBuf bytes.Buffer
	cmd := exec.Command(binPath)
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("run c23 binary failed: %v", err)
		}
	}
	return outBuf.String(), code
}

func runTSProgram(t *testing.T, src, runner string, runnerArgs []string, opts ...testkit.Opt) (stdout string, exitCode int) {
	t.Helper()
	mainTS, runtimeTS, _ := testkit.EmitTS(t, src, opts...)
	dir := t.TempDir()
	rtPath := filepath.Join(dir, "karsis_runtime.ts")
	mainPath := filepath.Join(dir, "main.ts")
	if err := os.WriteFile(rtPath, []byte(runtimeTS), 0o644); err != nil {
		t.Fatalf("write karsis_runtime.ts: %v", err)
	}
	if err := os.WriteFile(mainPath, []byte(mainTS), 0o644); err != nil {
		t.Fatalf("write main.ts: %v", err)
	}
	args := append(append([]string(nil), runnerArgs...), mainPath)
	var outBuf, errBuf bytes.Buffer
	cmd := exec.Command(runner, args...)
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("run ts failed: %v\nstderr: %s", err, errBuf.String())
		}
	}
	if code != 0 && errBuf.Len() > 0 {
		t.Logf("ts stderr:\n%s", errBuf.String())
	}
	return outBuf.String(), code
}

func TestDifferentialC23VsTS(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping differential C23 vs TS tests in -short mode")
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc not available")
	}
	tsRunner, tsArgs, ok := findTSRunner()
	if !ok {
		t.Skip("no JS/TS runtime (bun/deno/node) available")
	}

	cases := []struct {
		name  string
		karex bool
		src   string
	}{
		{
			name: "arith_divmod_and_math",
			src: `package main
import "std/io"
import "std/math"

fn emitDigit(i32 x) {
    require x >= 0, x <= 9
    if x == 0 {
        _ = io.print("0")
    } else if x == 1 {
        _ = io.print("1")
    } else if x == 2 {
        _ = io.print("2")
    } else if x == 3 {
        _ = io.print("3")
    } else if x == 4 {
        _ = io.print("4")
    } else if x == 5 {
        _ = io.print("5")
    } else if x == 6 {
        _ = io.print("6")
    } else if x == 7 {
        _ = io.print("7")
    } else if x == 8 {
        _ = io.print("8")
    } else {
        _ = io.print("9")
    }
}

fn emitSigned(i32 x) {
    require x >= -9, x <= 9
    if x < 0 {
        _ = io.print("-")
        emitDigit(-x)
    } else {
        emitDigit(x)
    }
    _ = io.print(",")
}

fn main() i32 {
    i32 a = -7
    i32 b = 3
    emitSigned(a / b)
    emitSigned(a % b)
    emitSigned(7 / -3)
    emitSigned(7 % -3)
    emitSigned(math.clamp(-10, -5, 5))
    emitSigned(math.clamp(12, -5, 5))
    emitSigned(math.min(4, 9))
    emitSigned(math.max(-2, 6))
    return 0
}
`,
		},
		{
			name: "bitset_shifts_32_and_64",
			src: `package main
import "std/io"

fn emitBit(bool b) {
    if b { _ = io.print("1") } else { _ = io.print("0") }
}

fn main() i32 {
    bitset[16] b16 = bitset[16](0x1234)
    b16 = b16 << u32(4)
    b16 = b16 >> u32(2)
    b16[0] = true
    b16[15] = true
    emitBit(b16[0])
    emitBit(b16[15])
    emitBit(b16[1])

    bitset[64] b64 = bitset[64](1)
    b64 = b64 << u32(63)
    emitBit(b64[63])
    b64 = b64 << u32(1)
    emitBit(b64[63])
    emitBit(b64[0])

    bitset[64] x = bitset[64](0x0123456789ABCDEF)
    x = x ^ (x << u32(13))
    x = x ^ (x >> u32(7))
    x = x ^ (x << u32(17))
    emitBit(x[0])
    emitBit(x[31])
    emitBit(x[63])
    return 0
}
`,
		},
		{
			name: "labeled_loops_and_defer",
			src: `package main
import "std/io"

fn mark(i32 x) {
    if x == 1 {
        _ = io.print("D")
    } else if x == 2 {
        _ = io.print("B")
    }
}

fn main() i32 {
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
    if acc == 2 { _ = io.print("OK") } else { _ = io.print("BAD") }
    return 0
}
`,
		},
		{
			name: "try_error_prop_and_defer",
			src: `package main
import "std/io"

enum Err { OK, FAIL }

fn logD() { _ = io.print("D") }

fn maybe(i32 x) (i32, Err) {
    require x >= -100, x <= 100
    if x < 0 { return {0, Err.FAIL} }
    return {x * 2, Err.OK}
}

fn checkPos(i32 x) Err {
    if x < 0 { return Err.FAIL }
    return Err.OK
}

fn run(i32 x) (i32, Err) {
    require x >= -100, x <= 100
    defer logD()
    try checkPos(x)
    v := try maybe(x)
    if v < 1000 { return {v + 1, Err.OK} }
    return {v, Err.OK}
}

fn main() i32 {
    v1, e1 := run(5)
    if e1 == Err.OK && v1 == 11 { _ = io.print("1") } else { _ = io.print("0") }
    _, e2 := run(-1)
    if e2 == Err.FAIL { _ = io.print("F") } else { _ = io.print("X") }
    return 0
}
`,
		},
		{
			name: "structs_methods_and_slices",
			src: `package main
import "std/io"

struct Acc {
    i32 total
    fn add(i32 x) {
        require x >= -100, x <= 100
        if this.total >= -1000 && this.total <= 1000 {
            this.total = this.total + x
        }
    }
    fn get() i32 immut { return this.total }
}

fn sumSlice(immut view[i32] xs) i32 {
    require xs.len <= 16
    Acc a = Acc{}
    for _, v := range xs {
        i32 val = v
        if val >= -100 && val <= 100 {
            a.add(val)
        }
    }
    return a.get()
}

fn main() i32 {
    [4]i32 arr = [4]i32{1, 2, 3, 4}
    i32 s = sumSlice(arr[0:4])
    if s == 10 { _ = io.print("S10") } else { _ = io.print("BAD") }
    return 0
}
`,
		},
		{
			name: "atomic_bool_core",
			src: `package main
import "std/atomic"
import "std/io"

fn main() i32 {
    atomic.Bool flag = atomic.Bool(false)
    flag.store(true)
    bool prev = flag.swap(false)
    bool cur = flag.load()
    if prev && !cur { _ = io.print("ATOK") } else { _ = io.print("BAD") }
    return 0
}
`,
		},
		{
			name: "int_widths_casts_divmod_and_checked_math",
			src: `package main
import "std/binary"
import "std/conv"
import "std/ct"
import "std/io"
import "std/math"

fn emitU64(u64 v) {
    [24]char buf = [24]char{}
    n, err := conv.fmtRadix(v, u8(16), buf[0:24])
    if err == conv.Err.OK {
        _ = io.print(buf[0:n])
    } else {
        _ = io.print("ERR")
    }
    _ = io.print(",")
}

fn emitI64(i64 v) {
    [24]char buf = [24]char{}
    n, err := conv.fmt(v, buf[0:24])
    if err == conv.Err.OK {
        _ = io.print(buf[0:n])
    } else {
        _ = io.print("ERR")
    }
    _ = io.print(",")
}

fn emitBool(bool b) {
    if b { _ = io.print("1") } else { _ = io.print("0") }
}

fn main() i32 {
    // Narrowing / truncation via ct.trunc (unsigned) + sign/zero extension
    secret u32 umax = secret(u32(0xFFFFFFFF))
    emitU64(u64(declassify(ct.trunc[u8, u32](umax))))
    emitU64(u64(declassify(ct.trunc[u16, u32](umax))))
    emitU64(u64(declassify(ct.trunc[u32, u64](secret(u64(0x123456789ABCDEF0))))))
    emitU64(u64(declassify(ct.trunc[u8, u32](secret(u32(0x1234))))))
    emitU64(u64(declassify(ct.trunc[u16, u32](secret(u32(0x12345))))))

    // Negative / high-bit reinterpretation via binary.toBytes / fromBytes
    [8]u8 raw = [8]u8{0xFE, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}
    emitI64(i64(binary.fromBytes[i8, binary.Endian.LE](raw[0:1])))
    emitI64(i64(binary.fromBytes[i16, binary.Endian.LE](raw[0:2])))
    emitI64(i64(binary.fromBytes[i32, binary.Endian.LE](raw[0:4])))
    emitI64(binary.fromBytes[i64, binary.Endian.LE](raw[0:8]))
    emitU64(binary.fromBytes[u64, binary.Endian.LE](raw[0:8]))

    // Signed division & modulo edge cases
    i8 a8 = -13
    i8 b8 = 4
    emitI64(i64(a8 / b8))
    emitI64(i64(a8 % b8))
    i64 a64 = -1000000000007
    i64 b64 = 1000000000000
    emitI64(a64 / b64)
    emitI64(a64 % b64)
    emitI64(i64(7) / i64(-3))
    emitI64(i64(7) % i64(-3))

    // math.abs
    emitI64(i64(math.abs(i8(-12))))
    emitI64(i64(math.abs(i32(-98765))))
    emitI64(math.abs(i64(-9007199254740993)))

    // math.checkedAdd / checkedSub / checkedMul
    v1, o1 := math.checkedAdd(i8(120), i8(10))
    emitBool(o1)
    emitI64(i64(v1))
    v2, o2 := math.checkedAdd(i8(100), i8(20))
    emitBool(o2)
    emitI64(i64(v2))
    v3, o3 := math.checkedSub(u8(3), u8(5))
    emitBool(o3)
    emitU64(u64(v3))
    v4, o4 := math.checkedMul(i16(200), i16(200))
    emitBool(o4)
    emitI64(i64(v4))
    v5, o5 := math.checkedAdd(i64(9223372036854775800), i64(10))
    emitBool(o5)
    emitI64(v5)
    v6, o6 := math.checkedSub(i64(-9223372036854775800), i64(10))
    emitBool(o6)
    emitI64(v6)
    v7, o7 := math.checkedMul(u64(0x100000000), u64(0x100000000))
    emitBool(o7)
    emitU64(v7)
    v8, o8 := math.checkedMul(i64(1000000000), i64(1000000000))
    emitBool(o8)
    emitI64(v8)
    return 0
}
`,
		},
		{
			name: "bitset_widths_not_tail_mask_and_big_consts",
			src: `package main
import "std/conv"
import "std/io"

fn emitBit(bool b) {
    if b { _ = io.print("1") } else { _ = io.print("0") }
}

fn emitU64Hex(u64 v) {
    [24]char buf = [24]char{}
    n, err := conv.fmtRadix(v, u8(16), buf[0:24])
    if err == conv.Err.OK {
        _ = io.print(buf[0:n])
    } else {
        _ = io.print("ERR")
    }
    _ = io.print(",")
}

fn main() i32 {
    // bitset[8]
    bitset[8] b8 = bitset[8](0xA5)
    bitset[8] nb8 = ~b8
    emitU64Hex(u64(nb8))
    b8 = (b8 << u32(4)) | bitset[8](0x03)
    emitU64Hex(u64(b8))
    b8 = b8 >> u32(2)
    b8 = b8 ^ bitset[8](0x0F)
    b8 = b8 & bitset[8](0x3F)
    b8[7] = true
    b8[0] = false
    emitBit(b8[7])
    emitBit(b8[0])
    emitU64Hex(u64(b8))

    // bitset[16]
    bitset[16] b16 = bitset[16](0x1234)
    emitU64Hex(u64(~b16))
    b16 = ((b16 << u32(4)) ^ bitset[16](0xFFFF)) >> u32(3)
    b16[15] = true
    emitU64Hex(u64(b16))

    // bitset[32]
    bitset[32] b32 = bitset[32](0x89ABCDEF)
    emitU64Hex(u64(~b32))
    b32 = (b32 >> u32(1)) & bitset[32](0x7FFFFFFF)
    b32 = b32 | (bitset[32](1) << u32(31))
    b32 = b32 ^ bitset[32](0x00FF00FF)
    emitU64Hex(u64(b32))

    // bitset[64] with constants > 2^53
    bitset[64] b64 = bitset[64](0xFEDCBA9876543210)
    bitset[64] m64 = bitset[64](0x0123456789ABCDEF)
    emitU64Hex(u64(~b64))
    emitU64Hex(u64(b64 ^ m64))
    emitU64Hex(u64(b64 & m64))
    emitU64Hex(u64(b64 | m64))
    bitset[64] s64 = (b64 << u32(7)) ^ (m64 >> u32(11))
    s64[0] = true
    s64[54] = true
    s64[63] = false
    emitBit(s64[0])
    emitBit(s64[54])
    emitBit(s64[63])
    emitU64Hex(u64(s64))

    // tail-bit masking on non-byte-multiple or <64 bitset
    bitset[12] b12 = bitset[12](0x123)
    bitset[12] nb12 = ~b12
    emitU64Hex(u64(nb12))
    bitset[40] b40 = bitset[40](0x123456789A)
    bitset[40] nb40 = ~b40
    emitU64Hex(u64(nb40))
    return 0
}
`,
		},
		{
			name: "control_flow_switch_loops_and_nested_defer",
			src: `package main
import "std/io"

enum Err { OK, FAIL }

fn tag(i32 k) {
    if k == 1 {
        _ = io.print("1")
    } else if k == 2 {
        _ = io.print("2")
    } else if k == 3 {
        _ = io.print("3")
    } else if k == 4 {
        _ = io.print("4")
    } else if k == 5 {
        _ = io.print("5")
    } else {
        _ = io.print("?")
    }
}

fn switchTest(i32 x) {
    switch x {
    case 0, 1 {
        _ = io.print("A")
    }
    case 2, 3, 4 {
        _ = io.print("B")
    }
    default {
        _ = io.print("C")
    }
    }
}

fn failIfZero(i32 x) Err {
    if x == 0 { return Err.FAIL }
    return Err.OK
}

fn deferOrder(i32 mode) Err {
    defer tag(1)
    defer tag(2)
    if mode == 0 {
        defer tag(3)
        try failIfZero(0)
        defer tag(4)
    }
    if mode == 1 {
        defer tag(5)
        return Err.OK
    }
    return Err.OK
}

fn main() i32 {
    switchTest(0)
    switchTest(1)
    switchTest(3)
    switchTest(9)
    _ = io.print("|")

    // 3-clause for loop
    i32 s1 = 0
    for i := 0; i < 5; i++ {
        if s1 < 100 { s1 += i }
    }
    if s1 == 10 { _ = io.print("F1") } else { _ = io.print("X1") }

    // condition for loop
    i32 c = 0
    for c < 4 {
        c += 1
    }
    if c == 4 { _ = io.print("F2") } else { _ = io.print("X2") }

    // range ascending & descending
    i32 asc = 0
    for v := range 0..4 {
        if asc < 100 { asc += v }
    }
    i32 desc = 0
    for v := range 4..0 {
        if desc < 10000 { desc = desc * 10 + v }
    }
    if asc == 10 && desc == 43210 { _ = io.print("R1") } else { _ = io.print("XR") }

    // loop with labeled break/continue and defers
    _ = io.print("|")
    i32 n = 0
outer:
    loop {
        defer tag(1)
        n += 1
        if n == 2 {
            defer tag(2)
            continue outer
        }
        if n == 3 {
            defer tag(3)
            break outer
        }
    }
    _ = io.print("|")

    // defer LIFO across try & return
    _ = deferOrder(0)
    _ = io.print("|")
    _ = deferOrder(1)
    return 0
}
`,
		},
		{
			name: "types_enum_nullable_array_copy_slice_and_bytes",
			src: `package main
import "std/binary"
import "std/conv"
import "std/io"
import "std/slice"

enum Code {
    ZERO = 0,
    TEN = 10,
    NEG = -3,
}

fn emitCode(Code c) {
    switch c {
    case Code.ZERO {
        _ = io.print("Z")
    }
    case Code.TEN {
        _ = io.print("T")
    }
    case Code.NEG {
        _ = io.print("N")
    }
    }
}

fn emitOpt(i32? o) {
    if o == nil {
        _ = io.print("nil,")
        return
    }
    [16]char buf = [16]char{}
    n, err := conv.fmt(i32(o), buf[0:16])
    if err == conv.Err.OK { _ = io.print(buf[0:n]) }
    _ = io.print(",")
}

fn emitHex(u64 v) {
    [24]char buf = [24]char{}
    n, err := conv.fmtRadix(v, u8(16), buf[0:24])
    if err == conv.Err.OK { _ = io.print(buf[0:n]) }
    _ = io.print(",")
}

fn mutateLocal([3]i32 a) {
    a[0] = 99
    if a[0] == 99 { _ = io.print("M") }
}

fn main() i32 {
    emitCode(Code.ZERO)
    emitCode(Code.TEN)
    emitCode(Code.NEG)
    _ = io.print("|")

    // Nullable
    i32? oa = nil
    i32? ob = i32(42)
    emitOpt(oa)
    emitOpt(ob)
    _ = io.print("|")

    // Fixed array value copy semantics vs mutation
    [3]i32 arr = [3]i32{1, 2, 3}
    mutateLocal(arr)
    [3]i32 copyArr = arr
    copyArr[1] = 77
    if arr[0] == 1 && arr[1] == 2 && copyArr[1] == 77 {
        _ = io.print("VAL")
    } else {
        _ = io.print("REF")
    }
    _ = io.print("|")

    // view slicing, slice.fill, slice.copy, slice.eq
    [6]u8 src = [6]u8{1, 2, 3, 4, 5, 6}
    [6]u8 dst = [6]u8{}
    slice.fill(dst[0:6], u8(0xAA))
    slice.copy(dst[1:4], src[2:5])
    if slice.eq(dst[1:4], src[2:5]) && dst[0] == u8(0xAA) && dst[4] == u8(0xAA) {
        _ = io.print("SL")
    } else {
        _ = io.print("XS")
    }
    _ = io.print("|")

    // binary.toBytes / fromBytes LE & BE for u16, u32, u64
    [8]u8 b = [8]u8{}
    binary.toBytes[binary.Endian.LE, u16](b[0:2], u16(0x1234))
    emitHex(u64(binary.fromBytes[u16, binary.Endian.LE](b[0:2])))
    emitHex(u64(binary.fromBytes[u16, binary.Endian.BE](b[0:2])))

    binary.toBytes[binary.Endian.BE, u16](b[0:2], u16(0xBEEF))
    emitHex(u64(binary.fromBytes[u16, binary.Endian.BE](b[0:2])))
    emitHex(u64(binary.fromBytes[u16, binary.Endian.LE](b[0:2])))

    binary.toBytes[binary.Endian.LE, u32](b[0:4], u32(0x12345678))
    emitHex(u64(binary.fromBytes[u32, binary.Endian.LE](b[0:4])))
    emitHex(u64(binary.fromBytes[u32, binary.Endian.BE](b[0:4])))

    binary.toBytes[binary.Endian.BE, u32](b[0:4], u32(0x89ABCDEF))
    emitHex(u64(binary.fromBytes[u32, binary.Endian.BE](b[0:4])))
    emitHex(u64(binary.fromBytes[u32, binary.Endian.LE](b[0:4])))

    binary.toBytes[binary.Endian.LE, u64](b[0:8], u64(0x0123456789ABCDEF))
    emitHex(binary.fromBytes[u64, binary.Endian.LE](b[0:8]))
    emitHex(binary.fromBytes[u64, binary.Endian.BE](b[0:8]))

    binary.toBytes[binary.Endian.BE, u64](b[0:8], u64(0xFEDCBA9876543210))
    emitHex(binary.fromBytes[u64, binary.Endian.BE](b[0:8]))
    emitHex(binary.fromBytes[u64, binary.Endian.LE](b[0:8]))
    return 0
}
`,
		},
		{
			name: "multi_return_call_chain_and_methods",
			src: `package main
import "std/conv"
import "std/io"

struct Counter {
    i32 n
    fn bump(i32 d) {
        require d >= -100, d <= 100
        if this.n >= -1000 && this.n <= 1000 {
            this.n = this.n + d
        }
    }
    fn val() i32 immut { return this.n }
}

fn triple(i32 x) (i32, i32, i32) {
    require x >= -100, x <= 100
    return {x + 1, x * 2, x - 3}
}

fn step2(i32 x) i32 {
    require x >= -100, x <= 100
    _, mid, _ := triple(x)
    return mid
}

fn step1(i32 x) i32 {
    require x >= -100, x <= 100
    a, _, c := triple(x)
    if a >= -50 && a <= 50 && c >= -50 && c <= 50 {
        return step2(a + c)
    }
    return 0
}

fn emitInt(i32 v) {
    [16]char buf = [16]char{}
    n, err := conv.fmt(v, buf[0:16])
    if err == conv.Err.OK { _ = io.print(buf[0:n]) }
    _ = io.print(",")
}

fn main() i32 {
    emitInt(step1(10))
    a, b, _ := triple(5)
    emitInt(a)
    emitInt(b)

    Counter c = Counter{3}
    c.bump(7)
    c.bump(-2)
    emitInt(c.val())
    return 0
}
`,
		},
		{
			name: "secret_ct_ops_and_bytes",
			src: `package main
import "std/conv"
import "std/ct"
import "std/io"

fn emitHex(u64 v) {
    [24]char buf = [24]char{}
    n, err := conv.fmtRadix(v, u8(16), buf[0:24])
    if err == conv.Err.OK { _ = io.print(buf[0:n]) }
    _ = io.print(",")
}

fn emitBool(bool b) {
    if b { _ = io.print("1") } else { _ = io.print("0") }
}

fn main() i32 {
    secret u32 a = secret(u32(0x12345678))
    secret u32 b = secret(u32(0xF0F00F0F))
    emitHex(u64(declassify(ct.xor(a, b))))
    emitHex(u64(declassify(ct.and(a, b))))
    emitHex(u64(declassify(ct.or(a, b))))

    secret bool condT = true
    secret bool condF = false
    emitHex(u64(declassify(ct.select(condT, a, b))))
    emitHex(u64(declassify(ct.select(condF, a, b))))

    [4](secret u8) bufA = [4](secret u8){}
    [4](secret u8) bufB = [4](secret u8){}
    ct.toBytes[ct.Endian.LE, u32](bufA[0:4], a)
    ct.toBytes[ct.Endian.LE, u32](bufB[0:4], a)
    emitBool(declassify(ct.eq(bufA[0:4], bufB[0:4])))
    emitHex(u64(declassify(ct.fromBytes[u32, ct.Endian.LE](bufA[0:4]))))
    emitHex(u64(declassify(ct.fromBytes[u32, ct.Endian.BE](bufA[0:4]))))

    ct.toBytes[ct.Endian.BE, u32](bufB[0:4], b)
    emitBool(declassify(ct.eq(bufA[0:4], bufB[0:4])))
    emitHex(u64(declassify(ct.fromBytes[u32, ct.Endian.BE](bufB[0:4]))))
    emitHex(u64(declassify(ct.fromBytes[u32, ct.Endian.LE](bufB[0:4]))))

    [8](secret u8) buf64 = [8](secret u8){}
    secret u64 s64 = secret(u64(0x0123456789ABCDEF))
    ct.toBytes[ct.Endian.LE, u64](buf64[0:8], s64)
    emitHex(declassify(ct.fromBytes[u64, ct.Endian.LE](buf64[0:8])))
    emitHex(declassify(ct.fromBytes[u64, ct.Endian.BE](buf64[0:8])))
    ct.toBytes[ct.Endian.BE, u64](buf64[0:8], s64)
    emitHex(declassify(ct.fromBytes[u64, ct.Endian.BE](buf64[0:8])))
    emitHex(declassify(ct.fromBytes[u64, ct.Endian.LE](buf64[0:8])))
    return 0
}
`,
		},
		{
			name: "conv_parse_fmt_and_strbuf",
			src: `package main
import "std/conv"
import "std/io"

fn emitI64(i64 v) {
    [24]char buf = [24]char{}
    n, err := conv.fmt(v, buf[0:24])
    if err == conv.Err.OK { _ = io.print(buf[0:n]) } else { _ = io.print("E") }
    _ = io.print(",")
}

fn emitU64(u64 v) {
    [24]char buf = [24]char{}
    n, err := conv.fmt(v, buf[0:24])
    if err == conv.Err.OK { _ = io.print(buf[0:n]) } else { _ = io.print("E") }
    _ = io.print(",")
}

fn emitErr(conv.Err e) {
    switch e {
    case conv.Err.OK {
        _ = io.print("OK,")
    }
    case conv.Err.EMPTY {
        _ = io.print("EM,")
    }
    case conv.Err.INVALID_SYNTAX {
        _ = io.print("IS,")
    }
    case conv.Err.OVERFLOW {
        _ = io.print("OV,")
    }
    case conv.Err.BUFFER_TOO_SMALL {
        _ = io.print("BS,")
    }
    }
}

fn emitBool(bool b) {
    if b { _ = io.print("1,") } else { _ = io.print("0,") }
}

fn main() i32 {
    // Integer parse: valid, bounds, errors
    vi1, ei1 := conv.parse[i8]("-128")
    emitErr(ei1)
    emitI64(i64(vi1))
    _, ei2 := conv.parse[i8]("128")
    emitErr(ei2)
    _, ei3 := conv.parse[i8]("+5")
    emitErr(ei3)
    _, ei4 := conv.parse[u32]("-1")
    emitErr(ei4)
    _, ei5 := conv.parse[u64]("-1")
    emitErr(ei5)
    _, ei6 := conv.parse[i32]("")
    emitErr(ei6)
    vu64, eu64 := conv.parse[u64]("18446744073709551615")
    emitErr(eu64)
    emitU64(vu64)
    _, euov := conv.parse[u64]("18446744073709551616")
    emitErr(euov)

    // Bool parse
    vb1, eb1 := conv.parse[bool]("true")
    emitErr(eb1)
    emitBool(vb1)
    _, eb2 := conv.parse[bool]("TRUE")
    emitErr(eb2)

    // Float parse: strict syntax and overflow
    vf1, ef1 := conv.parse[f64]("-3.25")
    emitErr(ef1)
    [32]char fbuf = [32]char{}
    fn1, fe1 := conv.fmtFloat(vf1, u8(2), fbuf[0:32])
    emitErr(fe1)
    if fe1 == conv.Err.OK { _ = io.print(fbuf[0:fn1]) }
    _ = io.print(",")
    _, ef2 := conv.parse[f64]("+1.5")
    emitErr(ef2)
    _, ef3 := conv.parse[f64](".5")
    emitErr(ef3)
    _, ef4 := conv.parse[f64]("1.")
    emitErr(ef4)
    _, ef5 := conv.parse[f64]("1e500")
    emitErr(ef5)

    // parseRadix
    vr1, er1 := conv.parseRadix("1aF", u8(16))
    emitErr(er1)
    emitU64(vr1)
    vr2, er2 := conv.parseRadix("10110", u8(2))
    emitErr(er2)
    emitU64(vr2)
    _, er5 := conv.parseRadix("", u8(16))
    emitErr(er5)
    _, er6 := conv.parseRadix("10000000000000000", u8(16))
    emitErr(er6)

    // fmtRadix buffer too small & fmt bool
    [4]char sbuf = [4]char{}
    _, fr3 := conv.fmtRadix(u64(65536), u8(16), sbuf[0:4])
    emitErr(fr3)
    fn2, fe2 := conv.fmt(true, sbuf[0:4])
    emitErr(fe2)
    if fe2 == conv.Err.OK { _ = io.print(sbuf[0:fn2]) }
    _ = io.print("|")

    // StrBuf
    conv.StrBuf[16] sb = conv.StrBuf[16]()
    sb.str("a=")
    sb.fmt(i64(-42))
    sb.ch(':')
    sb.fmtRadix(u64(255), u8(16))
    emitErr(sb.err())
    emitI64(i64(sb.len()))
    _ = io.print(sb.raw()[0:sb.len()])
    _ = io.print(",")
    sb.str("123456789012345")
    emitErr(sb.err())
    sb.reset()
    sb.fmtFloat(1.5, u8(1))
    emitErr(sb.err())
    _ = io.print(sb.raw()[0:sb.len()])
    return 0
}
`,
		},
		{
			name: "slice_ops_overlap_and_search",
			src: `package main
import "std/conv"
import "std/io"
import "std/slice"

fn emitU8s(immut view[u8] xs) {
    [8]char buf = [8]char{}
    for _, v := range xs {
        n, err := conv.fmt(u64(v), buf[0:8])
        if err == conv.Err.OK { _ = io.print(buf[0:n]) }
        _ = io.print(".")
    }
    _ = io.print("|")
}

fn emitOptIdx(usize? o) {
    if o == nil {
        _ = io.print("N,")
        return
    }
    [16]char buf = [16]char{}
    n, err := conv.fmt(u64(usize(o)), buf[0:16])
    if err == conv.Err.OK { _ = io.print(buf[0:n]) }
    _ = io.print(",")
}

fn emitBool(bool b) {
    if b { _ = io.print("1,") } else { _ = io.print("0,") }
}

fn main() i32 {
    // non-aliasing slice.copy
    [6]u8 a = [6]u8{1, 2, 3, 4, 5, 6}
    [4]u8 dstA = [4]u8{}
    slice.copy(dstA[0:4], a[2:6])
    emitU8s(dstA[0:4])

    // shiftLeft: 0, partial, full
    [5]u8 c = [5]u8{10, 20, 30, 40, 50}
    slice.shiftLeft(c[0:5], usize(0))
    emitU8s(c[0:5])
    slice.shiftLeft(c[0:5], usize(2))
    emitU8s(c[0:5])
    slice.shiftLeft(c[0:5], usize(5))
    emitU8s(c[0:5])

    // Search & prefix/suffix & cstrLen
    immut view[char] s = "abracadabra"
    emitOptIdx(slice.find(s, 'r'))
    emitOptIdx(slice.find(s, 'z'))
    emitOptIdx(slice.findSub(s, ""))
    emitOptIdx(slice.findSub(s, "cada"))
    emitOptIdx(slice.findSub(s, "bra"))
    emitOptIdx(slice.findSub(s, "xyz"))
    emitBool(slice.startsWith(s, "abra"))
    emitBool(slice.startsWith(s, "bra"))
    emitBool(slice.endsWith(s, "bra"))
    emitBool(slice.endsWith(s, "abra"))

    [6]char cs = [6]char{'h', 'i', '!', '\0', 'x', 'y'}
    usize? c1 = slice.cstrLen(cs[0:6])
    usize? c2 = slice.cstrLen("abc")
    emitOptIdx(c1)
    emitOptIdx(c2)

    // swap
    u8 x = u8(11)
    u8 y = u8(99)
    slice.swap(&x, &y)
    if x == u8(99) && y == u8(11) { _ = io.print("SW") } else { _ = io.print("XS") }
    return 0
}
`,
		},
		{
			name: "ct_extended_ops_and_widths",
			src: `package main
import "std/conv"
import "std/ct"
import "std/io"

fn emitHex(u64 v) {
    [24]char buf = [24]char{}
    n, err := conv.fmtRadix(v, u8(16), buf[0:24])
    if err == conv.Err.OK { _ = io.print(buf[0:n]) }
    _ = io.print(",")
}

fn emitBool(bool b) {
    if b { _ = io.print("1,") } else { _ = io.print("0,") }
}

fn main() i32 {
    // not / wrapAdd / wrapSub / wrapMul
    emitHex(u64(declassify(ct.not(secret(u8(0x0F))))))
    emitHex(u64(declassify(ct.wrapAdd(secret(u8(250)), secret(u8(10))))))
    emitHex(u64(declassify(ct.wrapSub(secret(u8(3)), secret(u8(5))))))
    emitHex(u64(declassify(ct.wrapMul(secret(u8(20)), secret(u8(20))))))

    emitHex(u64(declassify(ct.wrapAdd(secret(u32(0xFFFFFFFF)), secret(u32(5))))))
    emitHex(u64(declassify(ct.wrapSub(secret(u32(0)), secret(u32(1))))))
    emitHex(u64(declassify(ct.wrapMul(secret(u32(0x10001)), secret(u32(0x10001))))))

    emitHex(declassify(ct.wrapAdd(secret(u64(0xFFFFFFFFFFFFFFFF)), secret(u64(3)))))
    emitHex(declassify(ct.wrapSub(secret(u64(0)), secret(u64(2)))))
    emitHex(declassify(ct.wrapMul(secret(u64(0x100000001)), secret(u64(0x100000001)))))

    // rotl / rotr including k=0, k=bits, k>bits
    emitHex(u64(declassify(ct.rotl(secret(u8(0x81)), u8(0)))))
    emitHex(u64(declassify(ct.rotl(secret(u8(0x81)), u8(1)))))
    emitHex(u64(declassify(ct.rotl(secret(u8(0x81)), u8(7)))))
    emitHex(u64(declassify(ct.rotr(secret(u8(0x81)), u8(1)))))
    emitHex(u64(declassify(ct.rotl(secret(u32(0x12345678)), u8(8)))))
    emitHex(u64(declassify(ct.rotr(secret(u32(0x12345678)), u8(8)))))
    emitHex(declassify(ct.rotl(secret(u64(0x0123456789ABCDEF)), u8(16))))
    emitHex(declassify(ct.rotr(secret(u64(0x0123456789ABCDEF)), u8(16))))

    // shl / shr
    emitHex(u64(declassify(ct.shl(secret(u8(0xA5)), u8(3)))))
    emitHex(u64(declassify(ct.shr(secret(u8(0xA5)), u8(3)))))
    emitHex(u64(declassify(ct.shl(secret(u32(0x12345678)), u8(4)))))
    emitHex(u64(declassify(ct.shr(secret(u32(0x80000000)), u8(31)))))
    emitHex(declassify(ct.shl(secret(u64(0x1)), u8(63))))
    emitHex(declassify(ct.shr(secret(u64(0x8000000000000000)), u8(63))))

    // addCarry / subBorrow / wideningMul
    ac8, c8 := ct.addCarry(secret(u8(200)), secret(u8(100)), secret(true))
    emitHex(u64(declassify(ac8)))
    emitBool(declassify(c8))
    sb8, b8 := ct.subBorrow(secret(u8(5)), secret(u8(5)), secret(true))
    emitHex(u64(declassify(sb8)))
    emitBool(declassify(b8))
    lo32, hi32 := ct.wideningMul(secret(u32(0xFFFFFFFF)), secret(u32(0xFFFFFFFF)))
    emitHex(u64(declassify(lo32)))
    emitHex(u64(declassify(hi32)))
    lo64, hi64 := ct.wideningMul(secret(u64(0xFFFFFFFFFFFFFFFF)), secret(u64(2)))
    emitHex(declassify(lo64))
    emitHex(declassify(hi64))

    // isZero / wipe / selectSlice / xorSlice / cswap / declassifySlice
    [4](secret u8) za = [4](secret u8){secret(u8(0)), secret(u8(0)), secret(u8(0)), secret(u8(0))}
    [4](secret u8) zb = [4](secret u8){secret(u8(0xAA)), secret(u8(0x55)), secret(u8(0x0F)), secret(u8(0xF0))}
    [4](secret u8) zd = [4](secret u8){}
    [4]u8 pubBuf = [4]u8{}
    emitBool(declassify(ct.isZero(za[0:4])))
    emitBool(declassify(ct.isZero(zb[0:4])))
    ct.selectSlice(secret(true), zd[0:4], zb[0:4], za[0:4])
    ct.declassifySlice(pubBuf[0:4], zd[0:4])
    emitHex(u64(pubBuf[0]))
    ct.xorSlice(zd[0:4], zb[0:4], zb[0:4])
    emitBool(declassify(ct.isZero(zd[0:4])))
    ct.wipe(zb[0:4])
    emitBool(declassify(ct.isZero(zb[0:4])))

    secret u32 s1 = secret(u32(0x1111))
    secret u32 s2 = secret(u32(0x2222))
    ct.cswap(secret(true), &s1, &s2)
    emitHex(u64(declassify(s1)))
    emitHex(u64(declassify(s2)))
    return 0
}
`,
		},
		{
			name: "math_float_edge_cases_and_try_to_i64",
			src: `package main
import "std/conv"
import "std/io"
import "std/math"

fn emitBool(bool b) {
    if b { _ = io.print("1,") } else { _ = io.print("0,") }
}

fn emitI64(i64 v) {
    [24]char buf = [24]char{}
    n, err := conv.fmt(v, buf[0:24])
    if err == conv.Err.OK { _ = io.print(buf[0:n]) }
    _ = io.print(",")
}

fn emitF1(f64 v) {
    if math.isNan(v) {
        _ = io.print("NaN,")
        return
    }
    if math.isInf(v) {
        _ = io.print("Inf,")
        return
    }
    [32]char buf = [32]char{}
    n, err := conv.fmtFloat(v, u8(1), buf[0:32])
    if err == conv.Err.OK { _ = io.print(buf[0:n]) }
    _ = io.print(",")
}

fn main() i32 {
    f64 z = 0.0
    f64 nan = z / z
    f64 posInf = 1.0 / z
    emitBool(math.isNan(nan))
    emitBool(math.isNan(1.0))
    emitBool(math.isInf(posInf))
    emitBool(math.isInf(1.0))
    emitBool(math.isFinite(1.0))
    emitBool(math.isFinite(posInf))
    emitBool(math.isFinite(nan))

    emitF1(math.min(2.5, -1.5))
    emitF1(math.max(2.5, -1.5))
    emitF1(math.clamp(10.0, 0.0, 5.0))
    emitF1(math.clamp(-3.0, 0.0, 5.0))
    emitF1(math.clamp(3.0, 0.0, 5.0))
    emitF1(math.clamp(nan, 0.0, 5.0))
    emitF1(math.floor(-1.2))
    emitF1(math.ceil(-1.2))
    emitF1(math.round(2.6))
    emitF1(math.abs(-4.5))

    // tryToI64
    t1, ok1 := math.tryToI64(-42.9)
    emitBool(ok1)
    emitI64(t1)
    _, ok2 := math.tryToI64(nan)
    emitBool(ok2)
    _, ok3 := math.tryToI64(posInf)
    emitBool(ok3)
    _, ok4 := math.tryToI64(1e30)
    emitBool(ok4)

    // 64-bit min/max/clamp/abs
    emitI64(math.min(i64(-9007199254740993), i64(-9007199254740992)))
    emitI64(math.max(i64(9007199254740992), i64(9007199254740993)))
    emitI64(math.clamp(i64(9007199254740995), i64(-10), i64(9007199254740993)))
    emitI64(math.abs(i64(-9007199254740993)))
    return 0
}
`,
		},
		{
			name: "struct_value_copy_semantics",
			src: `package main
import "std/conv"
import "std/io"

struct Point {
    i32 x
    i32 y
}

fn mutatePoint(Point p) {
    p.x = 77
    p.y = 88
    if p.x == 77 { _ = io.print("MP,") }
}

fn emitInt(i32 v) {
    [16]char buf = [16]char{}
    n, err := conv.fmt(v, buf[0:16])
    if err == conv.Err.OK { _ = io.print(buf[0:n]) }
    _ = io.print(",")
}

fn main() i32 {
    Point a = Point{1, 2}
    Point b = a
    b.x = 99
    mutatePoint(a)
    emitInt(a.x)
    emitInt(a.y)
    emitInt(b.x)
    emitInt(b.y)

    // Nested fixed array value copy
    [2][2]i32 m1 = [2][2]i32{[2]i32{1, 2}, [2]i32{3, 4}}
    [2][2]i32 m2 = m1
    m2[0][1] = 55
    emitInt(m1[0][1])
    emitInt(m2[0][1])
    return 0
}
`,
		},
		{
			name:  "vec_slot_with_and_try_with",
			karex: true,
			src: `package main
import "std/conv"
import "std/io"

fn emitU64(u64 v) {
    [24]char buf = [24]char{}
    n, err := conv.fmt(v, buf[0:24])
    if err == conv.Err.OK { _ = io.print(buf[0:n]) }
    _ = io.print(",")
}

fn emitInt(i32 v) {
    [16]char buf = [16]char{}
    n, err := conv.fmt(v, buf[0:16])
    if err == conv.Err.OK { _ = io.print(buf[0:n]) }
    _ = io.print(",")
}

fn emitBool(bool b) {
    if b { _ = io.print("1,") } else { _ = io.print("0,") }
}

fn emitOpt(i32? o) {
    if o != nil {
        emitInt(i32(o))
    } else {
        _ = io.print("nil,")
    }
}

fn main() i32 {
    vec[i32] v = vec[i32]{}
    emitBool(v.isEmpty())
    _ = v.push(10)
    _ = v.push(20)
    _ = v.push(30)
    v[1] = 25
    emitU64(u64(v.len()))
    emitOpt(v.tryGet(usize(1)))
    emitOpt(v.tryGet(usize(9)))
    emitOpt(v.pop())
    emitU64(u64(v.len()))
    v.clear()
    emitBool(v.isEmpty())
    emitOpt(v.pop())
    _ = io.print("|")

    slot[i32] s = slot[i32]{}
    h1 := s.insert(100)
    h2 := s.insert(200)
    emitU64(u64(s.liveCount()))
    s.with(h1, p) {
        i32 pv = p
        if pv >= -1000 && pv <= 1000 {
            emitInt(pv)
        }
    }
    emitOpt(s.tryGet(h1))
    emitBool(s.remove(h1))
    emitBool(s.contains(h1))
    emitBool(s.contains(h2))
    emitOpt(s.tryGet(h1))
    emitU64(u64(s.liveCount()))
    i32 sum = 0
    for _, val := range s {
        i32 vv = val
        if sum >= -1000 && sum < 1000 && vv >= -1000 && vv <= 1000 {
            sum += vv
        }
    }
    emitInt(sum)
    s.clear()
    emitBool(s.isEmpty())
    return 0
}
`,
		},
		{
			name: "switch_chained_cmp_and_bounds",
			src: `package main
import "std/conv"
import "std/io"

struct Box {
    i32 counter
    fn bump(i32 v) i32 {
        require v >= -100, v <= 100
        if this.counter < 100 {
            this.counter += 1
        }
        return v
    }
}

fn emitTag(i32 k) {
    if k == 1 {
        _ = io.print("1")
    } else if k == 2 {
        _ = io.print("2")
    } else {
        _ = io.print("3")
    }
}

fn emitInt(i32 v) {
    [16]char buf = [16]char{}
    n, err := conv.fmt(v, buf[0:16])
    if err == conv.Err.OK { _ = io.print(buf[0:n]) }
    _ = io.print(",")
}

fn classify(i32 x) {
    switch x {
    case -5 {
        _ = io.print("N,")
    }
    case 0 {
        defer emitTag(1)
        _ = io.print("Z")
        break
    }
    default {
        _ = io.print("P,")
    }
    }
}

fn emitBit(bool b) {
    if b { _ = io.print("1") } else { _ = io.print("0") }
}

fn main() i32 {
    classify(-5)
    classify(0)
    _ = io.print(",")
    classify(7)

    // Chained comparison: middle operand should be evaluated once
    Box bx = Box{0}
    bool ok = 1 < bx.bump(5) < 10
    if ok { _ = io.print("C1,") } else { _ = io.print("C0,") }
    emitInt(bx.counter)

    // Unsigned descending range down to 0
    i32 uacc = 0
    for i := range u8(3)..u8(0) {
        if uacc < 10000 { uacc = uacc * 10 + i32(i) }
    }
    emitInt(uacc)

    // Signed ascending range up to i8 max (127)
    i32 sacc = 0
    for i := range i8(125)..i8(127) {
        if sacc < 1000 { sacc += i32(i) }
    }
    emitInt(sacc)

    // Bitset dynamic bool write
    bitset[64] bs = bitset[64](0)
    bool t = true
    bool f = false
    bs[0] = t
    bs[63] = t
    bs[0] = f
    emitBit(bs[0])
    emitBit(bs[63])
    return 0
}
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var opts []testkit.Opt
			if tc.karex {
				opts = append(opts, testkit.Karex())
			}
			cOut, cCode := runC23Program(t, tc.src, opts...)
			tOut, tCode := runTSProgram(t, tc.src, tsRunner, tsArgs, opts...)
			if cCode != tCode || cOut != tOut {
				t.Fatalf("backend mismatch!\n  c23: code=%d stdout=%q\n  ts : code=%d stdout=%q",
					cCode, cOut, tCode, tOut)
			}
			t.Logf("match: code=%d stdout=%q (runner=%s)", cCode, cOut, filepath.Base(tsRunner))
		})
	}
}
