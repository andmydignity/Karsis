package compiler_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"karsis/compiler"
	_ "karsis/targets/c17"
)

func TestR3GetRestoresModOnLockFailure(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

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
	if err := os.WriteFile(filepath.Join(repoDir, "hello.krs"), []byte("package hello\npub fn answer() i32 { return 42 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "hello.krs")
	runGit("commit", "-m", "initial")
	runGit("tag", "v0.1.0")

	projDir := t.TempDir()
	origMod := "name = \"app\"\nkarsis = \"0.5\"\n"
	modPath := filepath.Join(projDir, "karsis.mod")
	if err := os.WriteFile(modPath, []byte(origMod), 0o644); err != nil {
		t.Fatal(err)
	}
	// Make karsis.lock a directory so readLockEntries/WriteLockfile fails after WriteKarsisMod.
	if err := os.Mkdir(filepath.Join(projDir, "karsis.lock"), 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := compiler.GetPackage(projDir, "github.com/test/hello@v0.1.0", compiler.GetOptions{RepoURL: repoDir})
	if err == nil {
		t.Fatal("expected compiler.GetPackage to fail when karsis.lock cannot be read/written")
	}

	if _, statErr := os.Stat(filepath.Join(projDir, "deps", "github.com", "test", "hello")); !os.IsNotExist(statErr) {
		t.Fatalf("expected deps/github.com/test/hello to be rolled back on failure, stat err: %v", statErr)
	}

	gotMod, err := os.ReadFile(modPath)
	if err != nil {
		t.Fatalf("reading karsis.mod after rollback: %v", err)
	}
	if string(gotMod) != origMod {
		t.Fatalf("karsis.mod was not restored on failure:\ngot:\n%s\nwant:\n%s", gotMod, origMod)
	}
}

func TestR3LibModeNameCollisionWithSubpackage(t *testing.T) {
	projDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"mylib\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(projDir, "mylib")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "sub.krs"), []byte("package mylib\n\npub fn helper() i32 {\n    return 7\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rootSrc := `package mylib

import "mylib"

pub fn answer() i32 {
    return mylib.helper()
}
`
	if err := os.WriteFile(filepath.Join(projDir, "lib.krs"), []byte(rootSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := compiler.Run(compiler.Options{
		Input:       projDir,
		Mode:        "lib",
		OutDir:      filepath.Join(projDir, "out"),
		MaxStreams:  16,
		MaxCPUs:     4,
		MaxFDs:      64,
		PointerTags: "none",
		EmitOnly:    true,
	})
	if err != nil {
		t.Fatalf("expected lib build with same-named subpackage to succeed, got err: %v (diags: %v)", err, res)
	}
	if res.PkgCount != 2 {
		t.Fatalf("expected 2 packages (root + subpackage), got %d", res.PkgCount)
	}
}

func TestR3CheckPathSetsLocalRoot(t *testing.T) {
	projDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgDir := filepath.Join(projDir, "sub")
	helperDir := filepath.Join(pkgDir, "helper")
	if err := os.MkdirAll(helperDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(helperDir, "helper.krs"), []byte("package helper\n\npub fn val() i32 {\n    return 5\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainSrc := `package main

import "helper"

fn main() i32 {
    return helper.val()
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "main.krs"), []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := compiler.CheckPath(pkgDir, false)
	if err != nil {
		t.Fatalf("CheckPath failed: %v", err)
	}
	if len(res.Diags) != 0 {
		t.Fatalf("expected 0 diagnostics when LocalRoot is set, got %v", res.Diags)
	}
}
