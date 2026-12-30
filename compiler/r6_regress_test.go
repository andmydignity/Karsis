package compiler

import (
	"os"
	"path/filepath"
	"testing"
)

func TestR6HashPackageDoesNotSkipNestedGitOrStageDirs(t *testing.T) {
	pkgRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(pkgRoot, "lib.krs"), []byte("package mod\npublic int ok() { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	baseHash, err := hashPackage(pkgRoot, "example.com/mod")
	if err != nil {
		t.Fatal(err)
	}

	// Root-level .git is skipped.
	rootGit := filepath.Join(pkgRoot, ".git")
	if err := os.MkdirAll(rootGit, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootGit, "ignored.krs"), []byte("package git\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := hashPackage(pkgRoot, "example.com/mod")
	if err != nil {
		t.Fatal(err)
	}
	if got != baseHash {
		t.Fatalf("expected root .git to be skipped in hashPackage")
	}

	// Nested .git, .karsis-stage-*, and .karsis-bak-* inside a subdirectory must NOT be skipped.
	for _, name := range []string{".git", ".karsis-stage-1", ".karsis-bak-1"} {
		dir := filepath.Join(pkgRoot, "sub", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "extra.krs")
		if err := os.WriteFile(file, []byte("package sub\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		h, err := hashPackage(pkgRoot, "example.com/mod")
		if err != nil {
			t.Fatalf("hashPackage failed for nested %s: %v", name, err)
		}
		if h == baseHash {
			t.Fatalf("expected nested %s/extra.krs to affect hashPackage", name)
		}
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
	}
}

func TestR6CopyDirNoSymlinksSkipsStageAndBakDirs(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()

	if err := os.WriteFile(filepath.Join(src, "lib.krs"), []byte("package mod\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, skip := range []string{".git", ".karsis-stage-1", ".karsis-bak-2"} {
		dir := filepath.Join(src, skip)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tmp.krs"), []byte("package ignored\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := copyDirNoSymlinks(src, dst, "example.com/mod"); err != nil {
		t.Fatalf("copyDirNoSymlinks failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "lib.krs")); err != nil {
		t.Fatalf("expected lib.krs to be copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, ".git")); !os.IsNotExist(err) {
		t.Fatalf("expected .git to be skipped by copyDirNoSymlinks")
	}
	for _, keep := range []string{".karsis-stage-1", ".karsis-bak-2"} {
		if _, err := os.Stat(filepath.Join(dst, keep, "tmp.krs")); err != nil {
			t.Fatalf("expected %s/tmp.krs to be copied (not skipped) by copyDirNoSymlinks: %v", keep, err)
		}
	}
}
