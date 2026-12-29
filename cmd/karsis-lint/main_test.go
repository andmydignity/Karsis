package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func buildKarsisLint(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "karsis-lint")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build karsis-lint failed: %v\n%s", err, out)
	}
	return bin
}

func TestKarsisLintCLI(t *testing.T) {
	bin := buildKarsisLint(t)

	t.Run("help", func(t *testing.T) {
		cmd := exec.Command(bin, "--help")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("expected --help exit 0, got %v\n%s", err, out)
		}
		s := string(out)
		for _, want := range []string{"-backend", "c17", "-target", "-fail-on-warning"} {
			if !strings.Contains(s, want) {
				t.Fatalf("expected %q in --help output, got %s", want, s)
			}
		}
	})

	t.Run("no_args_usage", func(t *testing.T) {
		cmd := exec.Command(bin)
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit with no args, got output: %s", out)
		}
		if !strings.Contains(string(out), "usage: karsis-lint") {
			t.Fatalf("expected usage message, got %s", out)
		}
	})

	t.Run("unknown_backend", func(t *testing.T) {
		cmd := exec.Command(bin, "--backend", "nope", "dummy.krs")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected error for unknown backend, got output: %s", out)
		}
	})

	t.Run("lint_naming_warnings", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "bad.krs")
		code := "struct lowercase_type { i32 x }\nvoid UpperFunc() {}\nvoid main() {}\n"
		if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, src)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("expected exit 0 with lint warnings, got %v\n%s", err, out)
		}
		s := string(out)
		if !strings.Contains(s, "lowercase_type") || !strings.Contains(s, "UpperFunc") {
			t.Fatalf("expected naming warnings for lowercase_type and UpperFunc, got %s", s)
		}
	})

	t.Run("json_output", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "bad.krs")
		code := "struct lowercase_type { i32 x }\nvoid main() {}\n"
		if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "--json", src)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("expected exit 0 with --json warnings, got %v\n%s", err, out)
		}
		var parsed []map[string]any
		if err := json.Unmarshal(out, &parsed); err != nil {
			t.Fatalf("expected valid JSON array, got %v\n%s", err, out)
		}
		if len(parsed) != 1 {
			t.Fatalf("expected 1 JSON diagnostic, got %d: %s", len(parsed), out)
		}
		if _, hasClause := parsed[0]["clause"]; hasClause {
			t.Fatalf("expected no clause field in JSON diagnostic, got %v", parsed[0])
		}
		if parsed[0]["code"] != "LINT-NAMING01" {
			t.Fatalf("expected LINT-NAMING01 code, got %v", parsed[0])
		}
	})

	t.Run("metal_error", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "ok.krs")
		code := "void main() {}\n"
		if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "--backend", "ts", "--metal", src)
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit for --backend ts --metal, got output: %s", out)
		}
		if !strings.Contains(string(out), "TS-METAL") {
			t.Fatalf("expected TS-METAL diagnostic, got %s", out)
		}
	})

	t.Run("target_validation", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "ok.krs")
		code := "void main() {}\n"
		if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
			t.Fatal(err)
		}
		cmdBad := exec.Command(bin, "--backend", "c17", "--target", "mips64-linux-gnu", src)
		outBad, err := cmdBad.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit for unsupported target triple, got output: %s", outBad)
		}
		if !strings.Contains(string(outBad), "unsupported target triple") {
			t.Fatalf("expected unsupported target triple diagnostic, got %s", outBad)
		}

		cmdGood := exec.Command(bin, "--backend", "c17", "--target", "x86_64-linux-gnu", src)
		outGood, err := cmdGood.CombinedOutput()
		if err != nil {
			t.Fatalf("expected exit 0 for x86_64-linux-gnu, got %v\n%s", err, outGood)
		}
	})

	t.Run("fail_on_warning", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "warn.krs")
		code := "struct lowercase_type { i32 x }\nvoid main() {}\n"
		if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "--fail-on-warning", src)
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit with --fail-on-warning, got output: %s", out)
		}
		if !strings.Contains(string(out), "lowercase_type") {
			t.Fatalf("expected naming warning in output, got %s", out)
		}
	})

	t.Run("multiple_args", func(t *testing.T) {
		dir := t.TempDir()
		src1 := filepath.Join(dir, "one.krs")
		src2 := filepath.Join(dir, "two.krs")
		if err := os.WriteFile(src1, []byte("struct first_bad { i32 x }\nvoid main() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(src2, []byte("struct second_bad { i32 x }\nvoid main() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, src1, src2)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("expected exit 0 with multiple warning files, got %v\n%s", err, out)
		}
		s := string(out)
		if !strings.Contains(s, "first_bad") || !strings.Contains(s, "second_bad") {
			t.Fatalf("expected warnings from both files, got %s", s)
		}
	})

	t.Run("nonexistent_file", func(t *testing.T) {
		cmd := exec.Command(bin, filepath.Join(t.TempDir(), "does_not_exist.krs"))
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit for nonexistent file, got output: %s", out)
		}
		if !strings.Contains(string(out), "does_not_exist.krs") {
			t.Fatalf("expected file path in error output, got %s", out)
		}
	})

	t.Run("vra_category_json", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "vra.krs")
		code := "int main() {\n    i32 a = 1\n    i32 b = 0\n    return a / b\n}\n"
		if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "--json", src)
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit for VRA error, got output: %s", out)
		}
		var parsed []map[string]any
		if err := json.Unmarshal(out, &parsed); err != nil {
			t.Fatalf("expected valid JSON array, got %v\n%s", err, out)
		}
		foundVRA := false
		for _, d := range parsed {
			if d["category"] == "vra" {
				foundVRA = true
				break
			}
		}
		if !foundVRA {
			t.Fatalf("expected diagnostic with category \"vra\", got %s", out)
		}
	})
}
