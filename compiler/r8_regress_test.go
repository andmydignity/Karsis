package compiler

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"karsis/diag"
	_ "karsis/targets/c17"
)

func TestR8HashPackageAndCopyDirKeepStageAndBakDirs(t *testing.T) {
	// copyDirNoSymlinks must NOT skip .karsis-stage-* or .karsis-bak-* inside fetched repos.
	src := t.TempDir()
	dst := t.TempDir()
	nested := filepath.Join(src, ".karsis-stage-evil")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "payload.krs"), []byte("package mod\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyDirNoSymlinks(src, dst, "example.com/mod"); err != nil {
		t.Fatalf("copyDirNoSymlinks failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, ".karsis-stage-evil", "payload.krs")); err != nil {
		t.Fatalf("expected .karsis-stage-evil/payload.krs to be copied, got err=%v", err)
	}

	// hashPackage must change when a .krs file is added inside pkgRoot/.karsis-stage-*.
	hBefore, err := hashPackage(src, "example.com/mod")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "payload2.krs"), []byte("package mod\nfn x() i32 { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hAfter, err := hashPackage(src, "example.com/mod")
	if err != nil {
		t.Fatal(err)
	}
	if hBefore == hAfter {
		t.Fatalf("expected hashPackage to change when file added inside .karsis-stage-* subdir")
	}
}

func TestR8VerifyLockfileNonENOENTReadError(t *testing.T) {
	projDir := t.TempDir()
	// Make karsis.lock a directory so os.ReadFile fails with EISDIR (non-ENOENT).
	if err := os.Mkdir(filepath.Join(projDir, "karsis.lock"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := VerifyLockfile(projDir, nil)
	if err == nil {
		t.Fatalf("expected VerifyLockfile to fail when karsis.lock is unreadable")
	}
	if strings.Contains(err.Error(), "is missing") {
		t.Fatalf("expected non-ENOENT error, got missing message: %v", err)
	}
	if !strings.Contains(err.Error(), "reading karsis.lock") {
		t.Fatalf("expected 'reading karsis.lock' error, got: %v", err)
	}
}

func TestR8GetPackageRejectsMissingOtherRequiredLockEntry(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	srcDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(srcDir, "pkg.krs"), []byte("package pkg\npub fn val() i32 { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = srcDir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	cmd("init")
	cmd("config", "user.email", "test@example.com")
	cmd("config", "user.name", "Test")
	cmd("add", ".")
	cmd("commit", "-m", "v1")
	cmd("tag", "v1.0.0")

	projDir := t.TempDir()
	origMod := "name = \"app\"\nkarsis = \"0.5\"\n\nrequire other.example/lib v1.0.0\n"
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte(origMod), 0o644); err != nil {
		t.Fatal(err)
	}
	// karsis.lock exists but omits other.example/lib.
	if err := os.WriteFile(filepath.Join(projDir, "karsis.lock"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := GetPackage(projDir, "example.com/pkg@v1.0.0", GetOptions{
		RepoURL: "file://" + srcDir,
	})
	if err == nil {
		t.Fatalf("expected GetPackage to fail when another required module is absent from karsis.lock")
	}
	if !strings.Contains(err.Error(), "other.example/lib") || !strings.Contains(err.Error(), "missing from karsis.lock") {
		t.Fatalf("unexpected error message: %v", err)
	}
	gotMod, err := os.ReadFile(filepath.Join(projDir, "karsis.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotMod) != origMod {
		t.Fatalf("expected karsis.mod to be rolled back on error, got:\n%s", string(gotMod))
	}
}

func TestR8SingleModeCategorizesVRAError(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "bad_vra.krs")
	code := `package main
fn f(i32 x) i32 {
    return 1 / x
}
fn main() i32 {
    return f(0)
}
`
	if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Run(Options{
		Input:       src,
		Mode:        "single",
		MaxStreams:  64,
		MaxCPUs:     1,
		MaxFDs:      256,
		PointerTags: "none",
		EmitOnly:    true,
	})
	if err == nil {
		t.Fatalf("expected division by zero VRA error")
	}
	if res == nil {
		t.Fatalf("expected Result with DiagBag")
	}
	foundVRA := false
	for _, d := range res.DiagBag.Items {
		if d.Severity == diag.Error && strings.HasPrefix(d.Message, "VRA:") {
			foundVRA = true
			if d.Category != "vra" {
				t.Fatalf("expected VRA diagnostic category 'vra', got %q (msg=%q)", d.Category, d.Message)
			}
		}
	}
	if !foundVRA {
		t.Fatalf("expected at least one VRA error diagnostic, got %+v", res.DiagBag.Items)
	}
}

func TestR8RelativeProjectRootNormalized(t *testing.T) {
	projDir := t.TempDir()
	subDir := filepath.Join(projDir, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "main.krs"), []byte("package sub\nfn main() i32 { return 0 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(projDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	res, err := Run(Options{
		Input:       "./sub",
		Mode:        "app",
		MaxStreams:  64,
		MaxCPUs:     1,
		MaxFDs:      256,
		PointerTags: "none",
		EmitOnly:    true,
	})
	if err != nil {
		t.Fatalf("expected relative project root app compile to succeed, got: %v", err)
	}
	if res.PkgCount != 1 || len(res.IRPrograms) != 1 {
		t.Fatalf("expected 1 package, got PkgCount=%d IRPrograms=%d", res.PkgCount, len(res.IRPrograms))
	}
	if res.IRPrograms[0].PkgName != "sub" {
		t.Fatalf("expected normalized PkgName 'sub', got %q", res.IRPrograms[0].PkgName)
	}
}
