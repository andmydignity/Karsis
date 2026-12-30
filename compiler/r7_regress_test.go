package compiler

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestR7GetPackageRejectsOverlappingNestedModules(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	// Case 1: installing parent when nested child is already required.
	proj1 := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj1, "karsis.mod"), []byte(
		"name = \"app\"\nkarsis = \"0.5\"\n\nrequire github.com/a/b v1.0.0\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := GetPackage(proj1, "github.com/a@v1.0.0", GetOptions{RepoURL: "file:///nonexistent"})
	if err == nil || !strings.Contains(err.Error(), "overlaps") {
		t.Fatalf("expected overlap error when installing parent over nested module, got: %v", err)
	}

	// Case 2: installing nested child when parent is already required.
	proj2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj2, "karsis.mod"), []byte(
		"name = \"app\"\nkarsis = \"0.5\"\n\nrequire github.com/a v1.0.0\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = GetPackage(proj2, "github.com/a/b@v1.0.0", GetOptions{RepoURL: "file:///nonexistent"})
	if err == nil || !strings.Contains(err.Error(), "nested inside") {
		t.Fatalf("expected nested error when installing child under required parent module, got: %v", err)
	}
}

func TestR7VerifyLockfileChecksNestedStageAndBakDirs(t *testing.T) {
	projDir := t.TempDir()
	modDir := filepath.Join(projDir, "deps", "example.com", "mod")
	if err := os.MkdirAll(modDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modDir, "lib.krs"), []byte("package mod\npub fn ok() i32 { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n\nrequire example.com/mod v1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Tidy(projDir); err != nil {
		t.Fatalf("Tidy failed: %v", err)
	}

	// Nested .karsis-stage-* inside mod/sub/ MUST NOT be skipped by VerifyLockfile.
	nested := filepath.Join(modDir, "sub", ".karsis-stage-999")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "evil.krs"), []byte("package mod\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyLockfile(projDir, map[string]string{"example.com/mod": "v1.0.0"}); err == nil {
		t.Fatalf("expected VerifyLockfile to detect extra file in nested sub/.karsis-stage-999")
	}
	if err := os.RemoveAll(filepath.Join(modDir, "sub")); err != nil {
		t.Fatal(err)
	}

	// Nested symlink inside mod/sub/.karsis-bak-999 MUST also be detected.
	nestedBak := filepath.Join(modDir, "sub", ".karsis-bak-999")
	if err := os.MkdirAll(nestedBak, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(modDir, "lib.krs"), filepath.Join(nestedBak, "link.krs")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	err := VerifyLockfile(projDir, map[string]string{"example.com/mod": "v1.0.0"})
	if err == nil || !strings.Contains(err.Error(), "symlink prohibited") {
		t.Fatalf("expected symlink prohibited error in nested sub/.karsis-bak-999, got: %v", err)
	}
}

func TestR7LoadDirDeduplicatesInternalSymlink(t *testing.T) {
	projDir := t.TempDir()
	realPkg := filepath.Join(projDir, "realpkg")
	if err := os.MkdirAll(realPkg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realPkg, "a.krs"), []byte("package realpkg\npub fn val() i32 { return 42 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	aliasPkg := filepath.Join(projDir, "aliaspkg")
	if err := os.Symlink(realPkg, aliasPkg); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	loader := NewPkgLoader(projDir, "app", "", false, 0, false, true)
	if err := loader.LoadDir(realPkg, "realpkg", "realpkg"); err != nil {
		t.Fatalf("LoadDir(realpkg) failed: %v", err)
	}
	if err := loader.LoadDir(aliasPkg, "aliaspkg", "aliaspkg"); err != nil {
		t.Fatalf("LoadDir(aliaspkg) failed: %v", err)
	}
	if loader.Checked["realpkg"] != loader.Checked["aliaspkg"] {
		t.Fatalf("expected internal symlink aliaspkg to deduplicate to realpkg CheckedProgram")
	}
}

func TestR7ReadLockEntriesValidation(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantErr string
	}{
		{
			name:    "invalid module path",
			content: "../evil v1.0.0 sha256:0000000000000000000000000000000000000000000000000000000000000000\n",
			wantErr: "invalid module path",
		},
		{
			name:    "invalid version ref",
			content: "example.com/a -bad sha256:0000000000000000000000000000000000000000000000000000000000000000\n",
			wantErr: "invalid version ref",
		},
		{
			name: "duplicate entry",
			content: "example.com/a v1.0.0 sha256:0000000000000000000000000000000000000000000000000000000000000000\n" +
				"example.com/a v1.0.0 sha256:1111111111111111111111111111111111111111111111111111111111111111\n",
			wantErr: "duplicate entry",
		},
	}

	for _, tc := range cases {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "karsis.lock"), []byte(tc.content), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := readLockEntries(dir)
		if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%s: expected error containing %q, got: %v", tc.name, tc.wantErr, err)
		}
	}
}
