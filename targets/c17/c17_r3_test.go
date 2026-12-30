package c17_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"karsis/compiler"
	"karsis/internal/testkit"
)

func r3CompileAndRunStdin(t *testing.T, src, stdin string) (int, string, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping GCC test in -short mode")
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc not available in PATH")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "main.krs")
	bin := filepath.Join(dir, "prog")
	if err := os.WriteFile(in, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := compiler.Run(compiler.Options{
		Input:       in,
		BuildBin:    bin,
		OutDir:      t.TempDir(),
		Mode:        "single",
		Target:      "",
		PointerTags: "none",
		BackendName: "c17",
		MaxStreams:  16,
		MaxCPUs:     4,
		MaxFDs:      64,
	})
	if err != nil {
		t.Fatalf("compile/build failed: %v\nsrc:\n%s", err, src)
	}
	cmd := exec.Command(bin)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	exitCode := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			t.Fatalf("run failed: %v", err)
		}
	}
	return exitCode, stdout.String(), stderr.String()
}

func TestR3ParseStream(t *testing.T) {
	t.Run("emit_all_scalar_types", func(t *testing.T) {
		src := `package main
import std/io

fn main() {
    s1 := io.readStream[16]()
    p1 := io.parseStream[i32, 16](s1, '\n')
    _ = p1
    s2 := io.readStream[16]()
    p2 := io.parseStream[bool, 16](s2, '\n')
    _ = p2
    s3 := io.readStream[16]()
    p3 := io.parseStream[f32, 16](s3, '\n')
    _ = p3
    s4 := io.readStream[16]()
    p4 := io.parseStream[f64, 16](s4, '\n')
    _ = p4
    s5 := io.readStream[16]()
    p5 := io.parseStream[i8, 16](s5, '\n')
    _ = p5
    s6 := io.readStream[16]()
    p6 := io.parseStream[i16, 16](s6, '\n')
    _ = p6
    s7 := io.readStream[16]()
    p7 := io.parseStream[i64, 16](s7, '\n')
    _ = p7
    s8 := io.readStream[16]()
    p8 := io.parseStream[u8, 16](s8, '\n')
    _ = p8
    s9 := io.readStream[16]()
    p9 := io.parseStream[u16, 16](s9, '\n')
    _ = p9
    s10 := io.readStream[16]()
    p10 := io.parseStream[u32, 16](s10, '\n')
    _ = p10
    s11 := io.readStream[16]()
    p11 := io.parseStream[u64, 16](s11, '\n')
    _ = p11
    return
}
`
		res := testkit.CheckOK(t, src)
		code := res.Artifacts.Files[0].Content
		for _, want := range []string{
			"KARSIS_STD_io_parseStream_i32_16",
			"KARSIS_STD_io_parseStream_bool_16",
			"KARSIS_STD_io_parseStream_float_16",
			"KARSIS_STD_io_parseStream_double_16",
			"KARSIS_STD_io_parseStream_i8_16",
			"KARSIS_STD_io_parseStream_i16_16",
			"KARSIS_STD_io_parseStream_i64_16",
			"KARSIS_STD_io_parseStream_ui8_16",
			"KARSIS_STD_io_parseStream_ui16_16",
			"KARSIS_STD_io_parseStream_ui32_16",
			"KARSIS_STD_io_parseStream_ui64_16",
			"KARSIS_IO_PARSED_i32",
			"KARSIS_IO_PARSED_bool",
		} {
			if !strings.Contains(code, want) {
				t.Errorf("expected generated C to contain %q", want)
			}
		}
	})

	t.Run("run_i32_parse_stream", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping GCC execution in -short mode")
		}
		src := `package main
import std/io
import std/conv
import std/os

fn main() {
    raw := io.readStream[16]()
    parsed := io.parseStream[i32, 16](raw, '\n')
    i32 sum = 0
    i32 bad = 0
    for item := range parsed {
        el := item[0]
        if el.ioErr != io.Err.OK {
            os.exit(2)
        }
        if el.err == conv.Err.OK {
            i32 v = el.value
            if sum >= -1000 && sum <= 1000 && v >= -1000 && v <= 1000 {
                sum = sum + v
            }
        } else {
            if bad < 100 {
                bad = bad + 1
            }
        }
    }
    if bad != 1 { os.exit(3) }
    os.exit(sum)
}
`
		exitCode, _, stderr := r3CompileAndRunStdin(t, src, "10\n-3\nbad\n35\n")
		if exitCode != 42 {
			t.Fatalf("exitCode = %d, want 42 (stderr: %s)", exitCode, stderr)
		}
	})

	t.Run("reject_invalid_parse_stream_elem", func(t *testing.T) {
		src := `package main
import std/io
struct Pair { i32 a; i32 b }
fn main() {
    s := io.readStream[8]()
    _ = io.parseStream[Pair, 8](s, '\n')
    return
}
`
		testkit.CheckErr(t, src, "parseStream")
	})
}

func TestR3MangleKeywords(t *testing.T) {
	src := `package main
import std/os

struct KwBox {
    pub i32 class
    pub i32 template
    pub i32 errno
    pub i32 major
}

fn compute(i32 self, i32 namespace, i32 new, i32 minor) i32 {
    require self >= 0, self <= 100, namespace >= 0, namespace <= 100, new >= 0, new <= 100, minor >= 0, minor <= 100
    KwBox b = KwBox{self, namespace, new, minor}
    i32 volatile = self + namespace + new + minor
    if b.class == self && b.template == namespace && b.errno == new && b.major == minor {
        return volatile
    }
    return 0
}

fn main() {
    os.exit(compute(10, 12, 8, 12))
}
`
	res := testkit.CheckOK(t, src)
	code := res.Artifacts.Files[0].Content
	for _, want := range []string{
		"KARSIS_F_class",
		"KARSIS_F_template",
		"KARSIS_F_errno",
		"KARSIS_F_major",
		"KARSIS_V_self",
		"KARSIS_V_namespace",
		"KARSIS_V_new",
		"KARSIS_V_minor",
		"KARSIS_V_volatile",
	} {
		if !strings.Contains(code, want) {
			t.Errorf("expected generated C to contain %q", want)
		}
	}
	if !testing.Short() {
		exitCode, _, stderr := r3CompileAndRunStdin(t, src, "")
		if exitCode != 42 {
			t.Fatalf("exitCode = %d, want 42 (stderr: %s)", exitCode, stderr)
		}
	}
}

func TestR3CTByteShiftAndViewCast(t *testing.T) {
	files := map[string]string{
		"karsis.mod": "name = \"ctlib\"\nkarsis = \"0.6\"\n",
		"main.krs": `package ctlib
import std/ct

pub fn roundtrip(view[secret u8] buf, secret u32 v) u32 {
    require buf.len >= 4
    ct.toBytes[ct.Endian.LE, u32](buf, v)
    secret u32 outLE = ct.fromBytes[u32, ct.Endian.LE](buf)
    ct.toBytes[ct.Endian.BE, u32](buf, outLE)
    secret u32 outBE = ct.fromBytes[u32, ct.Endian.BE](buf)
    return declassify(outBE)
}

pub fn viewLen() i32 {
    [4]u8 raw = [4]u8{65, 66, 67, 68}
    view[char] cv = view[char](raw[0:4])
    return i32(cv.len)
}
`,
	}
	res := testkit.CheckMultiOK(t, files, testkit.Mode("lib"), testkit.LibName("ctlib"))
	var all strings.Builder
	for _, f := range res.Artifacts.Files {
		all.WriteString(f.Content)
	}
	code := all.String()
	if !strings.Contains(code, "KARSIS_TBN - 1u - KARSIS_TBI") {
		t.Errorf("expected BE shift in ct.toBytes generated C")
	}
	if !strings.Contains(code, "KARSIS_TBI * 8u") {
		t.Errorf("expected LE shift in ct.toBytes generated C")
	}
	if !strings.Contains(code, "char *") {
		t.Errorf("expected view cast with char * in generated C")
	}
}

func TestR3CTCmp(t *testing.T) {
	src := `package main
import std/os

fn main() {
    secret u64 a = secret(u64(5))
    secret u64 b = secret(u64(10))
    secret u32 c = secret(u32(1))
    secret u32 d = secret(u32(7))

    i32 score = 0
    if declassify(a < b)  { score = score + 1 }
    if declassify(b > a)  { score = score + 1 }
    if declassify(a <= b) { score = score + 1 }
    if declassify(b >= a) { score = score + 1 }

    if declassify(c < d)  { score = score + 1 }
    if declassify(d > c)  { score = score + 1 }
    if declassify(c <= d) { score = score + 1 }
    if declassify(d >= c) { score = score + 1 }

    if score != 8 { os.exit(3) }
    return
}
`
	res := testkit.CheckOK(t, src)
	code := res.Artifacts.Files[0].Content
	if !strings.Contains(code, "KARSIS_CT_LT_U64") {
		t.Errorf("expected KARSIS_CT_LT_U64 in generated C")
	}
	if !testing.Short() {
		exitCode, _, stderr := r3CompileAndRunStdin(t, src, "")
		if exitCode != 0 {
			t.Fatalf("exitCode = %d, want 0 (stderr: %s)", exitCode, stderr)
		}
	}
}

func TestR3ConstExprAndBoundaryChecks(t *testing.T) {
	files := map[string]string{
		"karsis.mod": "name = \"mylib\"\nkarsis = \"0.6\"\n",
		"main.krs": `package mylib

pub enum SignedKind {
    MIN = -2147483648,
    ZERO = 0,
    ONE = 1
}

pub struct Point {
    pub i32 x
    pub i32 y
}

const [3]i32 ARR = [3]i32{1, 2, 3}
const Point PT = Point{3, 4}
const bitset[8] BS8 = bitset[8]{}
const bitset[128] BS128 = bitset[128]{}
const SignedKind SK = SignedKind.ONE
const bool BT = true
const bool BF = false
const f64 FL = 1.5
const i64 I64_MIN = -9223372036854775808
const i32 I32_MIN = -2147483648
const u64 U64_BIG = 18446744073709551615

pub fn checkBoolView(view[bool] flags) i32 {
    if flags.len > 0 && flags[0] {
        return 1
    }
    return 0
}

pub fn checkEnumView(view[SignedKind] kinds) i32 {
    if kinds.len > 0 && kinds[0] == SignedKind.ONE {
        return 1
    }
    return 0
}

pub fn checkPointView(view[Point] pts) i32 {
    if pts.len > 0 {
        return pts[0].x
    }
    return 0
}

pub fn useConsts() i32 {
    if BT && !BF && SK == SignedKind.ONE && FL > 1.0 && U64_BIG > 0 && I64_MIN < 0 && I32_MIN < 0 {
        return ARR[0]
    }
    return 0
}
`,
	}
	res := testkit.CheckMultiOK(t, files, testkit.Mode("lib"), testkit.LibName("mylib"))
	var allSrc strings.Builder
	for _, f := range res.Artifacts.Files {
		allSrc.WriteString(f.Content)
	}
	cCode := allSrc.String()
	for _, want := range []string{
		"KARSIS_BOUNDARY_FAIL",
		"KARSIS_UNTAGGED_ADDR",
		"(-9223372036854775807LL - 1LL)",
		"(-2147483647 - 1)",
		"18446744073709551615ULL",
		"KARSIS_ENUM_",
	} {
		if !strings.Contains(cCode, want) {
			t.Errorf("expected lib C output to contain %q", want)
		}
	}
}

func TestR3MultiReturnDiscardAndSecretStmts(t *testing.T) {
	src := `package main
import std/conv
import std/os

fn pairSecret(i32 x) (secret u64, i32) {
    require x >= 0, x <= 100
    return {secret(u64(x)), x + 1}
}

struct Holder {
    pub i32 base

    pub fn touchSecret(i32 n) u64 {
        require n >= 0, n <= 10
        secret u64 acc = secret(u64(n))
        s := acc
        if n > 0 {
            acc = s
        } else {
            for i32 i = 0; i < 2; i = i + 1 {
                acc = secret(u64(i))
            }
        }
        return declassify(acc)
    }

    pub fn pairMethod() (i32, i32) {
        return {this.base, this.base}
    }
}

fn main() {
    _, b := pairSecret(10)
    if b != 11 { os.exit(1) }

    Holder h = Holder{5}
    _, m := h.pairMethod()
    if m != 5 { os.exit(2) }

    _, perr := conv.parse[i32]("123")
    if perr != conv.Err.OK { os.exit(3) }

    [16]char envBuf = [16]char{}
    _, _ = os.getenv("KARSIS_R3_UNSET_VAR_XYZ", envBuf[0:16])

    if h.touchSecret(2) != 2 { os.exit(4) }
    return
}
`
	res := testkit.CheckOK(t, src)
	code := res.Artifacts.Files[0].Content
	if !strings.Contains(code, "KARSIS_WIPE_BYTES") {
		t.Errorf("expected secret discard wipe in generated C")
	}
	if !testing.Short() {
		exitCode, _, stderr := r3CompileAndRunStdin(t, src, "")
		if exitCode != 0 {
			t.Fatalf("exitCode = %d, want 0 (stderr: %s)", exitCode, stderr)
		}
	}
}
