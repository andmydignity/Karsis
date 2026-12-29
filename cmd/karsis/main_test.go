package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func buildKarsis(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "karsis")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build karsis failed: %v\n%s", err, out)
	}
	return bin
}

func TestKarsisCLI(t *testing.T) {
	bin := buildKarsis(t)

	t.Run("help", func(t *testing.T) {
		cmd := exec.Command(bin, "--help")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("expected --help exit 0, got %v\n%s", err, out)
		}
		if !strings.Contains(string(out), "-backend") {
			t.Fatalf("expected flag list in --help output, got %s", out)
		}
	})

	t.Run("no_args_usage", func(t *testing.T) {
		cmd := exec.Command(bin)
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit with no args, got output: %s", out)
		}
		if !strings.Contains(string(out), "usage: karsis") {
			t.Fatalf("expected usage message, got %s", out)
		}
	})

	t.Run("invalid_flags", func(t *testing.T) {
		for _, flag := range []string{"--mode=app", "--self-test=maybe"} {
			cmd := exec.Command(bin, flag, "dummy.krs")
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("expected error for %s, got output: %s", flag, out)
			}
		}
	})

	t.Run("emit_single_ok", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "main.krs")
		if err := os.WriteFile(src, []byte("void main() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		outDir := filepath.Join(dir, "out")
		cmd := exec.Command(bin, "--hardened-checks", "--emit-c", "--out-dir", outDir, src)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("expected success, got %v\n%s", err, out)
		}
		if !strings.Contains(string(out), "transpiled 1 file(s)") {
			t.Fatalf("unexpected stdout: %s", out)
		}
	})
}
