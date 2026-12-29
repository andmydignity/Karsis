package compiler_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"karsis/compiler"
	"karsis/internal/testkit"
	_ "karsis/targets/c17"
)

func examplesRoot(t *testing.T) string {
	t.Helper()
	// compiler -> repo root is ..
	root, err := filepath.Abs(filepath.Join("..", "examples"))
	if err != nil {
		t.Fatalf("resolve examples root: %v", err)
	}
	return root
}

func compileExample(t *testing.T, name string, hardened bool) (bin string) {
	t.Helper()
	outDir := t.TempDir()
	bin = filepath.Join(t.TempDir(), name)
	input := filepath.Join(examplesRoot(t), name)
	if st, err := os.Stat(filepath.Join(input, "karsis", "code")); err == nil && st.IsDir() {
		input = filepath.Join(input, "karsis", "code")
	}
	opts := compiler.Options{
		Input:       input,
		Mode:        "app",
		BackendName: "c17",
		OutDir:      outDir,
		BuildBin:    bin,
		Target:      "x86_64-linux-gnu",
		Verifier:    "vra",
		PointerTags: "none",
		MaxStreams:  16,
		MaxCPUs:     4,
		MaxFDs:      64,
		Hardened:    hardened,
	}
	res, err := compiler.Run(opts)
	if err != nil {
		t.Fatalf("compile %s (hardened=%v) failed: %v\ndiags: %+v", name, hardened, err, diagItems(res))
	}
	return bin
}

func diagItems(res *compiler.Result) any {
	if res == nil {
		return nil
	}
	return res.DiagBag.Items
}

func TestExamples(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping GCC example tests in -short mode")
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc not available in PATH")
	}

	runHardened := []string{
		"karsis_crypto",
		"karsis_waldb",
		"karsis_vault",
		"karsis_mkernel",
	}
	for _, name := range runHardened {
		t.Run("run_"+name, func(t *testing.T) {
			bin := compileExample(t, name, true)
			_, stderr, exitCode, signaled := testkit.RunBinary(t, bin, 15*time.Second)
			if signaled || exitCode != 0 {
				t.Fatalf("%s failed: exit=%d signaled=%v stderr=%s", name, exitCode, signaled, stderr)
			}
		})
	}

	compileOnly := []string{
		"havayolu_krs",
		"karsis_rayvm",
	}
	for _, name := range compileOnly {
		t.Run("build_"+name, func(t *testing.T) {
			_ = compileExample(t, name, false)
		})
	}
}
