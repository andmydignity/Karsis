package compiler_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"karsis/compiler"
)

func TestR5SymlinkEscapeRejected(t *testing.T) {
	outsideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(outsideDir, "secret.krs"), []byte("package evil\npub fn x() i32 { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	projDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(projDir, "evil")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "main.krs"), []byte("package main\nimport \"evil\"\nfn main() i32 { return evil.x() }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	loader := compiler.NewPkgLoader(projDir, "app", "", false, 0, false, true)
	err := loader.LoadDir(projDir, "main", "main")
	if err == nil {
		t.Fatalf("expected symlink escaping project root to be rejected")
	}
	if !strings.Contains(err.Error(), "escapes project root") {
		t.Fatalf("expected 'escapes project root' error, got: %v", err)
	}
}

func TestR5HashPackageSkipsStageAndBakDirs(t *testing.T) {
	projDir := t.TempDir()
	pkgDir := filepath.Join(projDir, "deps", "example.com", "mod")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "lib.krs"), []byte("package mod\npub fn ok() i32 { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n\nrequire example.com/mod v1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	entries, err := compiler.Tidy(projDir)
	if err != nil {
		t.Fatalf("Tidy failed: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 lock entry, got %d", len(entries))
	}

	// Sibling .karsis-stage- and .karsis-bak- dirs in filepath.Dir(pkgDir) (where GetPackage creates them)
	// must be ignored by VerifyLockfile.
	sibStageDir := filepath.Join(filepath.Dir(pkgDir), ".karsis-stage-sib")
	sibBakDir := filepath.Join(filepath.Dir(pkgDir), ".karsis-bak-sib")
	if err := os.MkdirAll(sibStageDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sibBakDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sibStageDir, "tmp.krs"), []byte("package mod\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sibBakDir, "old.krs"), []byte("package mod\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := compiler.VerifyLockfile(projDir, map[string]string{"example.com/mod": "v1.0.0"}); err != nil {
		t.Fatalf("VerifyLockfile failed with sibling stage/bak dirs present: %v", err)
	}

	// .karsis-stage- and .karsis-bak- dirs INSIDE a locked module must NOT be skipped.
	stageDir := filepath.Join(pkgDir, ".karsis-stage-123")
	bakDir := filepath.Join(pkgDir, ".karsis-bak-456")
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bakDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stageDir, "tmp.krs"), []byte("package mod\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bakDir, "old.krs"), []byte("package mod\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := compiler.VerifyLockfile(projDir, map[string]string{"example.com/mod": "v1.0.0"}); err == nil {
		t.Fatalf("expected VerifyLockfile to fail when stage/bak dirs with .krs files are added inside locked module")
	}
}

func TestR5WriteModAndLockAtomic(t *testing.T) {
	projDir := t.TempDir()
	m := compiler.KarsisMod{
		Name:     "app",
		Version:  "0.5",
		Requires: map[string]string{"example.com/a": "v1.0.0"},
	}
	if err := compiler.WriteKarsisMod(projDir, m); err != nil {
		t.Fatalf("WriteKarsisMod failed: %v", err)
	}
	if err := compiler.WriteLockfile(projDir, []compiler.LockEntry{
		{Module: "example.com/a", Version: "v1.0.0", Hash: "deadbeef"},
	}); err != nil {
		t.Fatalf("WriteLockfile failed: %v", err)
	}
	entries, err := os.ReadDir(projDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("leftover temp file found: %s", e.Name())
		}
	}
}

func TestR5GetPackageDropsStaleLockVersion(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	srcDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(srcDir, "pkg.krs"), []byte("package pkg\npub fn val() i32 { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, srcDir, "init")
	runGit(t, srcDir, "config", "user.email", "test@example.com")
	runGit(t, srcDir, "config", "user.name", "Test")
	runGit(t, srcDir, "add", ".")
	runGit(t, srcDir, "commit", "-m", "v1")
	runGit(t, srcDir, "tag", "v1.0.0")

	projDir := t.TempDir()
	// karsis.mod requires stale@v2.0.0 while karsis.lock has stale@v1.0.0.
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte(
		"name = \"app\"\nkarsis = \"0.5\"\n\nrequire stale.example/pkg v2.0.0\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "karsis.lock"), []byte(
		"stale.example/pkg v1.0.0 sha256:0000000000000000000000000000000000000000000000000000000000000000\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := compiler.GetPackage(projDir, "example.com/pkg@v1.0.0", compiler.GetOptions{
		RepoURL: "file://" + srcDir,
	})
	if err == nil {
		t.Fatalf("expected GetPackage to reject drifted karsis.mod vs karsis.lock entry")
	}
	if !strings.Contains(err.Error(), "does not match karsis.mod require") {
		t.Fatalf("expected version mismatch error, got: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(projDir, "karsis.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "stale.example/pkg v1.0.0") {
		t.Fatalf("expected karsis.lock to be preserved on error, got:\n%s", string(data))
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}
