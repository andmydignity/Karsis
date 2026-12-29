package testkit

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"karsis/compiler"
	_ "karsis/targets/c17"
	_ "karsis/targets/ts"
)

type cfg struct {
	ext     string
	opts    compiler.Options
}

// Opt overrides default compilation options.
type Opt func(*cfg)

func Metal() Opt                  { return func(c *cfg) { c.opts.Metal = true } }
func Hardened() Opt               { return func(c *cfg) { c.opts.Hardened = true } }
func Karex() Opt                  { return func(c *cfg) { c.ext = ".krx" } }
func Backend(name string) Opt     { return func(c *cfg) { c.opts.BackendName = name } }
func Mode(m string) Opt           { return func(c *cfg) { c.opts.Mode = m } }
func Target(triple string) Opt    { return func(c *cfg) { c.opts.Target = triple } }
func MaxStreams(n int) Opt        { return func(c *cfg) { c.opts.MaxStreams = n } }
func LibName(name string) Opt     { return func(c *cfg) { c.opts.LibName = name } }
func SelfTest() Opt               { return func(c *cfg) { c.opts.SelfTest = true } }
func Verifier(v string) Opt       { return func(c *cfg) { c.opts.Verifier = v } }

func defaultCfg(t *testing.T, opts []Opt) cfg {
	c := cfg{
		ext: ".krs",
		opts: compiler.Options{
			Mode:        "single",
			BackendName: "c17",
			OutDir:      t.TempDir(),
			Target:      "x86_64-linux-gnu",
			Verifier:    "vra",
			PointerTags: "none",
			MaxStreams:  16,
			MaxCPUs:     4,
			MaxFDs:      64,
			EmitOnly:    true,
		},
	}
	for _, fn := range opts {
		fn(&c)
	}
	return c
}

// RunSingle writes src to a temp file and runs compiler.Run.
func RunSingle(t *testing.T, src string, opts ...Opt) (*compiler.Result, error) {
	t.Helper()
	c := defaultCfg(t, opts)
	in := filepath.Join(t.TempDir(), "main"+c.ext)
	if err := os.WriteFile(in, []byte(src), 0o644); err != nil {
		t.Fatalf("write input: %v", err)
	}
	c.opts.Input = in
	return compiler.Run(c.opts)
}

// CheckOK asserts src compiles cleanly with zero errors.
func CheckOK(t *testing.T, src string, opts ...Opt) *compiler.Result {
	t.Helper()
	res, err := RunSingle(t, src, opts...)
	if err != nil {
		t.Fatalf("expected OK, got error: %v\ndiags:\n%s\nsrc:\n%s", err, formatDiags(res), src)
	}
	if res != nil && res.DiagBag.HasErrors() {
		t.Fatalf("expected OK, got diagnostics:\n%s\nsrc:\n%s", formatDiags(res), src)
	}
	return res
}

// CheckErr asserts src fails to compile and that all wantSubstrs appear in the diagnostics/error.
func CheckErr(t *testing.T, src string, wantSubstrs ...string) {
	t.Helper()
	CheckErrOpts(t, src, nil, wantSubstrs...)
}

// CheckErrOpts is like CheckErr with custom options.
func CheckErrOpts(t *testing.T, src string, opts []Opt, wantSubstrs ...string) {
	t.Helper()
	res, err := RunSingle(t, src, opts...)
	assertFailedWith(t, res, err, src, wantSubstrs)
}

// RunMultiPkg writes files under a temp project root and runs compiler.Run.
func RunMultiPkg(t *testing.T, files map[string]string, opts ...Opt) (*compiler.Result, error) {
	t.Helper()
	c := defaultCfg(t, opts)
	if c.opts.Mode == "single" {
		c.opts.Mode = "app"
	}
	root := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(full), err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
	c.opts.Input = root
	return compiler.Run(c.opts)
}

// CheckMultiOK asserts a multi-package fixture compiles cleanly.
func CheckMultiOK(t *testing.T, files map[string]string, opts ...Opt) *compiler.Result {
	t.Helper()
	res, err := RunMultiPkg(t, files, opts...)
	if err != nil {
		t.Fatalf("expected multi-pkg OK, got error: %v\ndiags:\n%s", err, formatDiags(res))
	}
	if res != nil && res.DiagBag.HasErrors() {
		t.Fatalf("expected multi-pkg OK, got diagnostics:\n%s", formatDiags(res))
	}
	return res
}

// CheckMultiErr asserts a multi-package fixture fails with all wantSubstrs.
func CheckMultiErr(t *testing.T, files map[string]string, opts []Opt, wantSubstrs ...string) {
	t.Helper()
	res, err := RunMultiPkg(t, files, opts...)
	assertFailedWith(t, res, err, "<multi-pkg>", wantSubstrs)
}

// EmitTS emits TypeScript artifacts for src and returns main.ts and karsis_runtime.ts.
func EmitTS(t *testing.T, src string, opts ...Opt) (mainTS, runtimeTS string, res *compiler.Result) {
	t.Helper()
	allOpts := append([]Opt{Backend("ts")}, opts...)
	res = CheckOK(t, src, allOpts...)
	for _, f := range res.Artifacts.Files {
		switch filepath.Base(f.RelPath) {
		case "main.ts":
			mainTS = f.Content
		case "karsis_runtime.ts":
			runtimeTS = f.Content
		}
	}
	if mainTS == "" {
		t.Fatalf("missing main.ts in TS artifacts")
	}
	return mainTS, runtimeTS, res
}

// CompileAndRunC transpiles, compiles via GCC, executes the binary, and returns stdout/exit/signaled.
// Skipped under testing.Short() or if gcc is not in PATH.
func CompileAndRunC(t *testing.T, src string, opts ...Opt) (stdout, stderr string, exitCode int, signaled bool) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping GCC test in -short mode")
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc not available in PATH")
	}
	c := defaultCfg(t, opts)
	bin := filepath.Join(t.TempDir(), "prog")
	c.opts.EmitOnly = false
	c.opts.BuildBin = bin
	in := filepath.Join(t.TempDir(), "main"+c.ext)
	if err := os.WriteFile(in, []byte(src), 0o644); err != nil {
		t.Fatalf("write input: %v", err)
	}
	c.opts.Input = in
	res, err := compiler.Run(c.opts)
	if err != nil {
		t.Fatalf("compile/build failed: %v\ndiags:\n%s\nsrc:\n%s", err, formatDiags(res), src)
	}
	return RunBinary(t, bin, 5*time.Second)
}

// RunBinary executes bin with a timeout and reports stdout, stderr, exit code, and signal termination.
func RunBinary(t *testing.T, bin string, timeout time.Duration) (stdout, stderr string, exitCode int, signaled bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("binary %s timed out after %v", bin, timeout)
	}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				return outBuf.String(), errBuf.String(), -1, true
			}
			return outBuf.String(), errBuf.String(), ee.ExitCode(), false
		}
		t.Fatalf("exec %s: %v", bin, err)
	}
	return outBuf.String(), errBuf.String(), 0, false
}

func assertFailedWith(t *testing.T, res *compiler.Result, err error, src string, wantSubstrs []string) {
	t.Helper()
	hasDiagErr := res != nil && res.DiagBag.HasErrors()
	if err == nil && !hasDiagErr {
		t.Fatalf("expected error matching %v, but compilation succeeded\nsrc:\n%s", wantSubstrs, src)
	}
	var parts []string
	if err != nil {
		parts = append(parts, err.Error())
	}
	if res != nil {
		for _, d := range res.DiagBag.Items {
			parts = append(parts, d.Message)
		}
	}
	joined := strings.ToLower(strings.Join(parts, "\n"))
	for _, want := range wantSubstrs {
		if !strings.Contains(joined, strings.ToLower(want)) {
			t.Fatalf("missing expected error substring %q\nall errors:\n%s\nsrc:\n%s", want, strings.Join(parts, "\n"), src)
		}
	}
}

func formatDiags(res *compiler.Result) string {
	if res == nil || len(res.DiagBag.Items) == 0 {
		return "(none)"
	}
	var b strings.Builder
	for _, d := range res.DiagBag.Items {
		b.WriteString(d.Error())
		b.WriteByte('\n')
	}
	return b.String()
}
