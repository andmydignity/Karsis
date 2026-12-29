package compiler

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Bug #1: Stale .karsis-stage-* / .karsis-bak-* dirs in deps/ do not break VerifyLockfile,
// and module paths starting with .karsis- are rejected.
func TestR2StaleStageAndBakDirsSkippedByVerifyLockfile(t *testing.T) {
	projDir := t.TempDir()
	mod := "github.com/a/b"
	depDir := filepath.Join(projDir, "deps", filepath.FromSlash(mod))
	if err := os.MkdirAll(depDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(depDir, "b.krs"), []byte("package b\npublic int f() { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Stale stage and backup directories containing .krs files.
	for _, prefix := range []string{".karsis-stage-123", ".karsis-bak-456"} {
		stale := filepath.Join(projDir, "deps", "github.com", "a", prefix)
		if err := os.MkdirAll(stale, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(stale, "old.krs"), []byte("package b\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sum, err := hashPackage(depDir, mod)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteLockfile(projDir, []LockEntry{{Module: mod, Version: "v0.1.0", Hash: sum}}); err != nil {
		t.Fatal(err)
	}
	if err := VerifyLockfile(projDir, map[string]string{mod: "v0.1.0"}); err != nil {
		t.Fatalf("expected VerifyLockfile to ignore stale .karsis-stage-*/.karsis-bak-* dirs, got: %v", err)
	}

	// Module paths with .karsis- prefix must be rejected.
	for _, bad := range []string{".karsis-stage-1", "github.com/a/.karsis-bak-2"} {
		if isValidModulePath(bad) {
			t.Errorf("expected isValidModulePath(%q) == false", bad)
		}
	}
}

// Bug #2: .git segment rejected in module paths.
func TestR2RejectGitSegmentInModulePath(t *testing.T) {
	for _, bad := range []string{".git", "github.com/.git/repo", "github.com/user/.git", "a/.git/b"} {
		if isValidModulePath(bad) {
			t.Errorf("expected isValidModulePath(%q) == false", bad)
		}
	}
}

// Bug #3: Tidy checks for symlinked ancestor directories under deps/.
func TestR2TidyRejectsSymlinkComponentInDeps(t *testing.T) {
	projDir := t.TempDir()
	outside := t.TempDir()
	mod := "github.com/a/b"
	outsidePkg := filepath.Join(outside, "a", "b")
	if err := os.MkdirAll(outsidePkg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outsidePkg, "b.krs"), []byte("package b\npublic int f() { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	depsDir := filepath.Join(projDir, "deps")
	if err := os.MkdirAll(depsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(depsDir, "github.com")); err != nil {
		t.Skipf("symlink creation not permitted: %v", err)
	}
	if err := WriteKarsisMod(projDir, KarsisMod{
		Name:     "app",
		Version:  "0.5",
		Requires: map[string]string{mod: "v0.1.0"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := Tidy(projDir); err == nil {
		t.Fatalf("expected Tidy to reject symlinked ancestor under deps/")
	} else if !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink error from Tidy, got: %v", err)
	}
}

// Bug #4: Importing via "deps/<mod>" is rejected.
func TestR2ResolveImportDirRejectsDepsPrefix(t *testing.T) {
	projDir := t.TempDir()
	depDir := filepath.Join(projDir, "deps", "github.com", "a", "b")
	if err := os.MkdirAll(depDir, 0o755); err != nil {
		t.Fatal(err)
	}
	loader := NewPkgLoader(projDir, "app", "", false, 0, false, true)
	for _, bad := range []string{"deps", "deps/github.com/a/b", "deps/foo"} {
		if _, err := loader.resolveImportDir(bad); err == nil {
			t.Errorf("expected resolveImportDir(%q) to fail", bad)
		} else if !strings.Contains(err.Error(), "deps/") {
			t.Errorf("expected deps/ error for %q, got: %v", bad, err)
		}
	}
}

// Bug #5: Root package impKey uses "main", avoiding false circular import with same-named subpackage.
func TestR2RootImpKeyNoFalseCircularImport(t *testing.T) {
	parent := t.TempDir()
	projDir := filepath.Join(parent, "util")
	subDir := filepath.Join(projDir, "util")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "util.krs"), []byte("package util\npublic int helper() { return 42 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "main.krs"), []byte("import util\nvoid main() { int x = util.helper()\n if x == 42 { return } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Run(Options{
		Input:       projDir,
		Mode:        "app",
		OutDir:      filepath.Join(t.TempDir(), "out"),
		MaxStreams:  16,
		MaxCPUs:     1,
		MaxFDs:      16,
		PointerTags: "none",
	})
	if err != nil {
		var diags any
		if res != nil {
			diags = res.DiagBag.Items
		}
		t.Fatalf("expected root package 'util' importing subpackage 'util' to succeed, got: %v (diags=%+v)", err, diags)
	}
	if res.PkgCount != 2 {
		t.Fatalf("expected 2 packages, got %d", res.PkgCount)
	}
}

// Bug #6: compiler.Run calls FindProjectRoot when invoked on a subdirectory.
func TestR2RunOnSubdirFindsProjectRootAndVerifiesLockfile(t *testing.T) {
	projDir := t.TempDir()
	subDir := filepath.Join(projDir, "subpkg")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\nrequire github.com/a/b v0.1.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "main.krs"), []byte("void main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Missing lockfile at project root should be caught even when running on subpkg.
	_, err := Run(Options{
		Input:       subDir,
		Mode:        "app",
		OutDir:      filepath.Join(t.TempDir(), "out"),
		MaxStreams:  16,
		MaxCPUs:     1,
		MaxFDs:      16,
		PointerTags: "none",
	})
	if err == nil {
		t.Fatalf("expected Run on subpkg to fail lockfile verification when root deps/karsis.lock are missing")
	}
	if !strings.Contains(err.Error(), "karsis.lock") {
		t.Fatalf("expected karsis.lock error, got: %v", err)
	}
}

// Bug #7: GetPackage restores backup destDir if WriteLockfile / readLockEntries fails after swap.
func TestR2GetPackageRestoresBackupOnLockfileFailure(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	repoDir, _ := initTestGitRepo(t, map[string]string{
		"hello.krs": "package hello\npublic int x() { return 2 }\n",
	}, "v0.2.0")

	projDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Malformed karsis.lock causes readLockEntries to fail after staging swap.
	if err := os.WriteFile(filepath.Join(projDir, "karsis.lock"), []byte("not a valid lock line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	modPath := "github.com/test/hello"
	existingDir := filepath.Join(projDir, "deps", filepath.FromSlash(modPath))
	if err := os.MkdirAll(existingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(existingDir, "sentinel.krs")
	if err := os.WriteFile(sentinel, []byte("package hello\npublic int old() { return 7 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := GetPackage(projDir, modPath+"@v0.2.0", GetOptions{RepoURL: "file://" + repoDir}); err == nil {
		t.Fatalf("expected GetPackage to fail on malformed karsis.lock")
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatalf("expected previous deps/%s/sentinel.krs to be restored after lockfile failure, got: %v", modPath, err)
	}
	if _, err := os.Stat(filepath.Join(existingDir, "hello.krs")); !os.IsNotExist(err) {
		t.Fatalf("expected new hello.krs not to remain after rollback")
	}
}

// Bug #8: VerifyLockfile rejects stray .krs/.krx files directly inside deps/.
func TestR2VerifyLockfileRejectsStraySourceInDepsRoot(t *testing.T) {
	for _, ext := range []string{".krs", ".krx"} {
		projDir := t.TempDir()
		depsDir := filepath.Join(projDir, "deps")
		if err := os.MkdirAll(depsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(depsDir, "stray"+ext), []byte("void main() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := VerifyLockfile(projDir, nil); err == nil {
			t.Fatalf("expected VerifyLockfile to reject stray deps/stray%s", ext)
		} else if !strings.Contains(err.Error(), "deps/stray"+ext) {
			t.Fatalf("unexpected error for deps/stray%s: %v", ext, err)
		}
	}
}

// Bug #9: isValidVersionRef rejects leading '+', leading '/', trailing '.', trailing '/', and git-invalid chars.
func TestR2IsValidVersionRefRejectsGitInvalidChars(t *testing.T) {
	for _, bad := range []string{
		"+v1.0.0",
		"/refs/heads/main",
		"v1.0.0.",
		"release/",
		"HEAD^1",
		"HEAD~2",
		"v1.*",
		"v1.?",
		"v1[0]",
	} {
		if isValidVersionRef(bad) {
			t.Errorf("expected isValidVersionRef(%q) == false", bad)
		}
	}
}
