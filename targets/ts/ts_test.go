package ts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"karsis/internal/testkit"
)

func TestBitset64Emission(t *testing.T) {
	src := `package main
fn main() i32 {
    bitset[64] b = bitset[64](0)
    b[3] = true
    b[3] = false
    bool set = b[3]
    if set {
        return 1
    }
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	if !strings.Contains(mainTS, "BigInt.asUintN(64, 0n)") {
		t.Fatalf("expected BigInt.asUintN(64, 0n) in main.ts:\n%s", mainTS)
	}
	if !strings.Contains(mainTS, "| 1n") && !strings.Contains(mainTS, "| (1n <<") {
		t.Fatalf("expected bitwise set in main.ts:\n%s", mainTS)
	}
	if !strings.Contains(mainTS, "& ~") {
		t.Fatalf("expected bitwise clear in main.ts:\n%s", mainTS)
	}
	if !strings.Contains(mainTS, ">> BigInt(") && !strings.Contains(mainTS, ">> 3n") {
		t.Fatalf("expected shift read in main.ts:\n%s", mainTS)
	}
}

func TestRuntimeErrEnumsAndEmission(t *testing.T) {
	src := `package main
import std/conv
import std/io

fn main() i32 {
    conv.Err ce = conv.Err.OK
    io.Err ie = io.Err.OK
    if ce == conv.Err.OK && ie == io.Err.OK {
        return 0
    }
    return 1
}
`
	mainTS, runtimeTS, _ := testkit.EmitTS(t, src)
	if !strings.Contains(runtimeTS, "export const KarsisConvErr") {
		t.Fatalf("missing KarsisConvErr export in karsis_runtime.ts")
	}
	if !strings.Contains(runtimeTS, "export const KarsisIOErr") {
		t.Fatalf("missing KarsisIOErr export in karsis_runtime.ts")
	}
	if !strings.Contains(mainTS, "rt.KarsisConvErr.OK") {
		t.Fatalf("expected rt.KarsisConvErr.OK in main.ts:\n%s", mainTS)
	}
	if !strings.Contains(mainTS, "rt.KarsisIOErr.OK") {
		t.Fatalf("expected rt.KarsisIOErr.OK in main.ts:\n%s", mainTS)
	}
}

func TestTimeElapsedDurationTo(t *testing.T) {
	src := `package main
import std/time

fn main() i32 {
    time.Instant t0 = time.now()
    u64 ms = t0.elapsed().to[time.MS]()
    _ = ms
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	if !strings.Contains(mainTS, "rt.karsisDurationTo(rt.karsisInstantElapsed(") {
		t.Fatalf("expected rt.karsisDurationTo(rt.karsisInstantElapsed(...)) in main.ts:\n%s", mainTS)
	}
	// Verify Duration.to[time.MS]() emits the millisecond divisor 1000000n.
	if !strings.Contains(mainTS, ", 1000000n)") {
		t.Fatalf("expected millisecond divisor 1000000n in main.ts:\n%s", mainTS)
	}
}

func TestViewWrappingFromArrayAndVec(t *testing.T) {
	src := `package main
fn sum(immut view[i32] v) i32 {
    i32 total = 0
    for usize i = 0; i < v.len; i += 1 {
        i32 elem = v[i]
        if total < 100000 && total > -100000 && elem < 1000 && elem > -1000 {
            total += elem
        }
    }
    return total
}

fn main() i32 {
    [3]i32 a = [3]i32{1, 2, 3}
    v := vec[i32]{}
    _ = v.push(4)
    i32 s1 = sum(a)
    i32 s2 = sum(v[:])
    if s1 < 1000 && s1 > -1000 && s2 < 1000 && s2 > -1000 {
        return s1 + s2
    }
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src, testkit.Karex())
	if !strings.Contains(mainTS, "rt.karsisViewFromArray(") {
		t.Fatalf("expected rt.karsisViewFromArray(...) in main.ts:\n%s", mainTS)
	}
}

func TestProducerAsyncGenerator(t *testing.T) {
	src := `package main
fn countTo(i32 n) (stream[i32, 4] out) {
    require n >= 0 && n <= 10
    for i32 i = 0; i < n; i += 1 {
        out <- [4]i32{i, 0, 0, 0}
    }
    out.close()
}

fn main() i32 {
    return 0
}
`
	mainTS, _, _ := testkit.EmitTS(t, src)
	if !strings.Contains(mainTS, "export async function* countTo(") {
		t.Fatalf("expected 'export async function* countTo(' in main.ts:\n%s", mainTS)
	}
	if !strings.Contains(mainTS, "AsyncGenerator<") {
		t.Fatalf("expected AsyncGenerator<...> return type in main.ts:\n%s", mainTS)
	}
}

func TestRuntimeUTF8Helpers(t *testing.T) {
	_, runtimeTS, _ := testkit.EmitTS(t, `package main
fn main() i32 { return 0 }
`)
	if !strings.Contains(runtimeTS, "TextEncoder") || !strings.Contains(runtimeTS, "TextDecoder") {
		t.Fatalf("expected TextEncoder and TextDecoder in karsis_runtime.ts")
	}
}

func TestValidateDiagnostics(t *testing.T) {
	t.Run("metal_error", func(t *testing.T) {
		res, err := testkit.RunSingle(t, `package main
fn main() i32 { return 0 }
`, testkit.Backend("ts"), testkit.Metal())
		if err == nil && (res == nil || !res.DiagBag.HasErrors()) {
			t.Fatalf("expected TS-METAL error for --metal with ts backend")
		}
		found := false
		if res != nil {
			for _, d := range res.DiagBag.Items {
				if d.Code == "TS-METAL" {
					found = true
					break
				}
			}
		}
		if !found {
			t.Fatalf("expected diagnostic code TS-METAL, got err=%v diags=%+v", err, res.DiagBag.Items)
		}
	})

	t.Run("secret_warning", func(t *testing.T) {
		res := testkit.CheckOK(t, `package main
fn leak(secret u64 x) secret u64 {
    return x
}
fn main() i32 {
    secret u64 k = 1
    _ = leak(k)
    return 0
}
`, testkit.Backend("ts"))
		found := false
		for _, d := range res.DiagBag.Items {
			if d.Code == "TS-SECRET-CT" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected TS-SECRET-CT warning, got diagnostics: %+v", res.DiagBag.Items)
		}
	})
}

func TestOptionalTSRuntimeExecution(t *testing.T) {
	if _, err := exec.LookPath("tsx"); err != nil {
		if _, err2 := exec.LookPath("tsc"); err2 != nil {
			t.Skip("neither tsx nor tsc available in PATH")
		}
		t.Skip("tsx not available in PATH")
	}
	mainTS, runtimeTS, _ := testkit.EmitTS(t, `package main
fn main() i32 { return 0 }
`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "karsis_runtime.ts"), []byte(runtimeTS), 0o644); err != nil {
		t.Fatalf("write runtime: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.ts"), []byte(mainTS), 0o644); err != nil {
		t.Fatalf("write main: %v", err)
	}
	cmd := exec.Command("tsx", filepath.Join(dir, "main.ts"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("tsx execution failed: %v\n%s", err, string(out))
	}
}
