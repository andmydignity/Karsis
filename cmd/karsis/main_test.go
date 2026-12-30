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

	t.Run("flags_after_positional_hardened", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "main.krs")
		code := "int inc(int x) {\n    require: x >= 0 && x <= 100\n    return x + 1\n}\nvoid main() { _ = inc(1) }\n"
		if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
			t.Fatal(err)
		}
		outDir := filepath.Join(dir, "out")
		cmd := exec.Command(bin, src, "--hardened-checks", "--emit-c", "--out-dir", outDir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("expected success, got %v\n%s", err, out)
		}
		if !strings.Contains(string(out), "transpiled 1 file(s)") {
			t.Fatalf("unexpected stdout: %s", out)
		}
		entries, err := os.ReadDir(outDir)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".c") {
				data, err := os.ReadFile(filepath.Join(outDir, e.Name()))
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(data), "KARSIS_UNLIKELY") {
					found = true
					break
				}
			}
		}
		if !found {
			t.Fatalf("expected generated C in %s to contain KARSIS_UNLIKELY when --hardened-checks follows positional arg", outDir)
		}
	})

	t.Run("rejects_extra_positional_and_unknown_trailing_flag", func(t *testing.T) {
		cmd := exec.Command(bin, "main.krs", "extra.krs")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit for extra positional arg, got output: %s", out)
		}
		if !strings.Contains(string(out), "expected exactly 1 input") {
			t.Fatalf("unexpected error for extra positional arg: %s", out)
		}

		cmd = exec.Command(bin, "main.krs", "--unknown-flag")
		out, err = cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit for trailing unknown flag, got output: %s", out)
		}
		if !strings.Contains(string(out), "flag provided but not defined") {
			t.Fatalf("unexpected error for trailing unknown flag: %s", out)
		}
	})

	t.Run("lib_and_dir_input", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "karsis.mod"), []byte("name = \"mylib\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "lib.krs"), []byte("package mylib\npublic int answer() { return 42 }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		outDir := filepath.Join(dir, "out")
		cmd := exec.Command(bin, "--lib", "--emit-c", "--out-dir", outDir, dir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("expected --lib dir success, got %v\n%s", err, out)
		}
		if !strings.Contains(string(out), "transpiled 1 package(s)") || !strings.Contains(string(out), "mode=lib") {
			t.Fatalf("unexpected stdout: %s", out)
		}
	})

	t.Run("error_with_diagnostics", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "bad.krs")
		if err := os.WriteFile(src, []byte("void main() { i32 x = \"oops\" }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "--emit-c", "--out-dir", filepath.Join(dir, "out"), src)
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit for type error, got output: %s", out)
		}
		if !strings.Contains(string(out), "error:") {
			t.Fatalf("expected error diagnostic in output, got %s", out)
		}
	})

	t.Run("get_and_tidy", func(t *testing.T) {
		noModDir := t.TempDir()

		// karsis get without karsis.mod
		cmd := exec.Command(bin, "get", "github.com/a/b")
		cmd.Dir = noModDir
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "no karsis.mod") {
			t.Fatalf("expected no karsis.mod error for get, got err=%v out=%s", err, out)
		}

		// karsis tidy without karsis.mod
		cmd = exec.Command(bin, "tidy")
		cmd.Dir = noModDir
		out, err = cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "no karsis.mod") {
			t.Fatalf("expected no karsis.mod error for tidy, got err=%v out=%s", err, out)
		}

		// Valid project with karsis.mod
		projDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		// karsis get with wrong arg count
		cmd = exec.Command(bin, "get")
		cmd.Dir = projDir
		out, err = cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "usage: karsis get") {
			t.Fatalf("expected usage error for get with no args, got err=%v out=%s", err, out)
		}

		// karsis get with invalid module path
		cmd = exec.Command(bin, "get", "../bad")
		cmd.Dir = projDir
		out, err = cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "invalid module path") {
			t.Fatalf("expected invalid module path error, got err=%v out=%s", err, out)
		}

		// karsis tidy with extra args
		cmd = exec.Command(bin, "tidy", "extra")
		cmd.Dir = projDir
		out, err = cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "usage: karsis tidy") {
			t.Fatalf("expected usage error for tidy with extra args, got err=%v out=%s", err, out)
		}

		// karsis tidy with missing module in deps/
		if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n\nrequire github.com/a/b v0.1.0\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd = exec.Command(bin, "tidy")
		cmd.Dir = projDir
		out, err = cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "missing from deps/") {
			t.Fatalf("expected missing from deps/ error for tidy, got err=%v out=%s", err, out)
		}

		// karsis tidy with vendored module in deps/
		depDir := filepath.Join(projDir, "deps", "github.com", "a", "b")
		if err := os.MkdirAll(depDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(depDir, "b.krs"), []byte("package b\npublic int f() { return 1 }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd = exec.Command(bin, "tidy")
		cmd.Dir = projDir
		out, err = cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("expected tidy success, got err=%v out=%s", err, out)
		}
		if !strings.Contains(string(out), "updated karsis.lock (1 module(s))") {
			t.Fatalf("unexpected tidy stdout: %s", out)
		}
	})
}
