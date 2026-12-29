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
		Target:      "x86_64-linux-gnu",
		Verifier:    "vra",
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
import io

int main() {
    s1 := io.readStream[16]()
    p1 := io.parseStream[i32, 16](s1, '\n')
    _ = p1
    s2 := io.readStream[16]()
    p2 := io.parseStream[bool, 16](s2, '\n')
    _ = p2
    s3 := io.readStream[16]()
    p3 := io.parseStream[float, 16](s3, '\n')
    _ = p3
    s4 := io.readStream[16]()
    p4 := io.parseStream[double, 16](s4, '\n')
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
    p8 := io.parseStream[ui8, 16](s8, '\n')
    _ = p8
    s9 := io.readStream[16]()
    p9 := io.parseStream[ui16, 16](s9, '\n')
    _ = p9
    s10 := io.readStream[16]()
    p10 := io.parseStream[ui32, 16](s10, '\n')
    _ = p10
    s11 := io.readStream[16]()
    p11 := io.parseStream[ui64, 16](s11, '\n')
    _ = p11
    return 0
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
import io
import conv

int main() {
    raw := io.readStream[16]()
    parsed := io.parseStream[i32, 16](raw, '\n')
    i32 sum = 0
    i32 bad = 0
    for item := range parsed {
        el := item[0]
        if el.ioErr != io.Err.OK {
            return 2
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
    if bad != 1 { return 3 }
    return sum
}
`
		exitCode, _, stderr := r3CompileAndRunStdin(t, src, "10\n-3\nbad\n35\n")
		if exitCode != 42 {
			t.Fatalf("exitCode = %d, want 42 (stderr: %s)", exitCode, stderr)
		}
	})

	t.Run("reject_invalid_parse_stream_elem", func(t *testing.T) {
		src := `package main
import io
struct Pair { i32 a; i32 b }
int main() {
    s := io.readStream[8]()
    _ = io.parseStream[Pair, 8](s, '\n')
    return 0
}
`
		testkit.CheckErr(t, src, "parseStream")
	})
}

func TestR3MangleKeywords(t *testing.T) {
	src := `package main

struct KwBox {
public:
    i32 class
    i32 template
    i32 errno
    i32 major
}

i32 compute(i32 self, i32 namespace, i32 new, i32 minor) {
    require: self >= 0, self <= 100, namespace >= 0, namespace <= 100, new >= 0, new <= 100, minor >= 0, minor <= 100
    KwBox b = KwBox{self, namespace, new, minor}
    i32 volatile = self + namespace + new + minor
    if b.class == self && b.template == namespace && b.errno == new && b.major == minor {
        return volatile
    }
    return 0
}

int main() {
    return compute(10, 12, 8, 12)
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
		"karsis.mod": "name = \"ctlib\"\nkarsis = \"0.5\"\n",
		"main.krs": `package ctlib
import ct

public ui32 roundtrip(view[secret ui8] buf, secret ui32 v) {
    require: buf.len >= 4
    ct.toBytes[ct.Endian.LE, ui32](buf, v)
    secret ui32 outLE = ct.fromBytes[ui32, ct.Endian.LE](buf)
    ct.toBytes[ct.Endian.BE, ui32](buf, outLE)
    secret ui32 outBE = ct.fromBytes[ui32, ct.Endian.BE](buf)
    return declassify(outBE)
}

public int viewLen() {
    [4]ui8 raw = [4]ui8{65, 66, 67, 68}
    view[char] cv = view[char](raw[0:4])
    return int(cv.len)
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

int main() {
    secret ui64 a = secret(ui64(5))
    secret ui64 b = secret(ui64(10))
    secret ui32 c = secret(ui32(1))
    secret ui32 d = secret(ui32(7))

    i32 score = 0
    if declassify(a < b)  { score = score + 1 }
    if declassify(b > a)  { score = score + 1 }
    if declassify(a <= b) { score = score + 1 }
    if declassify(b >= a) { score = score + 1 }

    if declassify(c < d)  { score = score + 1 }
    if declassify(d > c)  { score = score + 1 }
    if declassify(c <= d) { score = score + 1 }
    if declassify(d >= c) { score = score + 1 }

    if score != 8 { return 3 }
    return 0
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
		"karsis.mod": "name = \"mylib\"\nkarsis = \"0.5\"\n",
		"main.krs": `package mylib

public enum SignedKind {
    MIN = -2147483648,
    ZERO = 0,
    ONE = 1
}

public struct Point {
public:
    i32 x
    i32 y
}

const [3]i32 ARR = [3]i32{1, 2, 3}
const Point PT = Point{3, 4}
const bitset[8] BS8 = bitset[8]{}
const bitset[128] BS128 = bitset[128]{}
const SignedKind SK = SignedKind.ONE
const bool BT = true
const bool BF = false
const double FL = 1.5
const i64 I64_MIN = -9223372036854775808
const i32 I32_MIN = -2147483648
const ui64 U64_BIG = 18446744073709551615

public i32 checkBoolView(view[bool] flags) {
    if flags.len > 0 && flags[0] {
        return 1
    }
    return 0
}

public i32 checkEnumView(view[SignedKind] kinds) {
    if kinds.len > 0 && kinds[0] == SignedKind.ONE {
        return 1
    }
    return 0
}

public i32 checkPointView(view[Point] pts) {
    if pts.len > 0 {
        return pts[0].x
    }
    return 0
}

public i32 useConsts() {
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
import conv
import os

(secret ui64, i32) pairSecret(i32 x) {
    require: x >= 0, x <= 100
    return {secret(ui64(x)), x + 1}
}

struct Holder {
public:
    i32 base

    ui64 touchSecret(i32 n) {
        require: n >= 0, n <= 10
        secret ui64 acc = secret(ui64(n))
        s := acc
        if n > 0 {
            acc = s
        } else {
            for i32 i = 0; i < 2; i = i + 1 {
                acc = secret(ui64(i))
            }
        }
        return declassify(acc)
    }

    (i32, i32) pairMethod() {
        return {this.base, this.base}
    }
}

int main() {
    _, b := pairSecret(10)
    if b != 11 { return 1 }

    Holder h = Holder{5}
    _, m := h.pairMethod()
    if m != 5 { return 2 }

    _, perr := conv.parse[i32]("123")
    if perr != conv.Err.OK { return 3 }

    [16]char envBuf = [16]char{}
    _, _ = os.getenv("KARSIS_R3_UNSET_VAR_XYZ", envBuf[0:16])

    if h.touchSecret(2) != 2 { return 4 }
    return 0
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
