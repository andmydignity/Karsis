package compiler_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"karsis/compiler"
	"karsis/internal/testkit"
	"karsis/sema"
	_ "karsis/targets/c17"
)

func TestEncodePkgPathSanitizesHostAndHyphens(t *testing.T) {
	got := sema.EncodePkgPath("github.com/andmydignity/my-lib")
	for _, c := range got {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_') {
			t.Fatalf("EncodePkgPath produced non-identifier character %q in %q", c, got)
		}
	}
	if gotSimple := sema.EncodePkgPath("std/io"); gotSimple != "2_3std_2io" {
		t.Fatalf("expected simple path encoding unchanged, got %q", gotSimple)
	}
}

func TestGetPackageAndForeignImportEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	// Create a fake remote git repo with tag v0.1.0.
	repoDir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-b", "main")
	libSrc := `package hello

pub fn answer() i32 {
    return 42
}
`
	if err := os.WriteFile(filepath.Join(repoDir, "hello.krs"), []byte(libSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "hello.krs")
	runGit("commit", "-m", "initial")
	runGit("tag", "v0.1.0")

	// Create consumer project with karsis.mod.
	projDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	appSrc := `package main

import "github.com/test/hello"
import "std/os"

fn main() {
    if hello.answer() != 42 {
        os.exit(1)
    }
    return
}
`
	if err := os.WriteFile(filepath.Join(projDir, "main.krs"), []byte(appSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	// Fetch remote package into deps/github.com/test/hello using file:// URL.
	entry, err := compiler.GetPackage(projDir, "github.com/test/hello@v0.1.0", compiler.GetOptions{
		RepoURL: "file://" + repoDir,
	})
	if err != nil {
		t.Fatalf("GetPackage failed: %v", err)
	}
	if entry.Module != "github.com/test/hello" || entry.Version != "v0.1.0" || len(entry.Hash) != 64 {
		t.Fatalf("unexpected lock entry: %+v", entry)
	}
	if _, err := os.Stat(filepath.Join(projDir, "deps", "github.com", "test", "hello", ".git")); !os.IsNotExist(err) {
		t.Fatalf("expected .git to be stripped from deps/")
	}

	// Verify lockfile passes for nested module path.
	mod, found, err := compiler.ParseKarsisMod(projDir)
	if err != nil || !found {
		t.Fatalf("ParseKarsisMod failed: found=%v err=%v", found, err)
	}
	if err := compiler.VerifyLockfile(projDir, mod.Requires); err != nil {
		t.Fatalf("VerifyLockfile failed: %v", err)
	}

	// Compile and run the consumer app if gcc is available.
	if _, err := exec.LookPath("gcc"); err == nil {
		outDir := t.TempDir()
		bin := filepath.Join(t.TempDir(), "app")
		res, err := compiler.Run(compiler.Options{
			Input:       projDir,
			Mode:        "app",
			BackendName: "c17",
			OutDir:      outDir,
			BuildBin:    bin,
			PointerTags: "none",
			MaxStreams:  16,
			MaxCPUs:     1,
			MaxFDs:      16,
		})
		if err != nil {
			t.Fatalf("compile failed: %v\ndiags=%+v", err, diagItems(res))
		}
		_, stderr, code, sig := testkit.RunBinary(t, bin, 10*time.Second)
		if sig || code != 0 {
			t.Fatalf("app failed: exit=%d sig=%v stderr=%s", code, sig, stderr)
		}
	}

	// Tampering with vendored source must fail VerifyLockfile.
	libFile := filepath.Join(projDir, "deps", "github.com", "test", "hello", "hello.krs")
	if err := os.WriteFile(libFile, []byte(strings.ReplaceAll(libSrc, "42", "99")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := compiler.VerifyLockfile(projDir, mod.Requires); err == nil {
		t.Fatalf("expected VerifyLockfile to reject tampered module")
	}

	// Tidy updates karsis.lock to match the updated deps/.
	entries, err := compiler.Tidy(projDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("Tidy failed: entries=%+v err=%v", entries, err)
	}
	if err := compiler.VerifyLockfile(projDir, mod.Requires); err != nil {
		t.Fatalf("VerifyLockfile after Tidy failed: %v", err)
	}
}

func TestGetPackageRejectsInvalidPaths(t *testing.T) {
	projDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../evil", "github.com/../evil", "/abs/path", "nohost"} {
		if _, err := compiler.GetPackage(projDir, bad); err == nil {
			t.Errorf("expected GetPackage(%q) to fail", bad)
		}
	}
}
