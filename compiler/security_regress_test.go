package compiler

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsValidVersionRefAndGetPackageRejection(t *testing.T) {
	valid := []string{"v0.1.0", "main", "release/1.0", "abc123def456", "v1.0.0-rc.1+build.1"}
	for _, v := range valid {
		if !isValidVersionRef(v) {
			t.Errorf("expected isValidVersionRef(%q) == true", v)
		}
	}
	invalid := []string{
		"",
		"-u",
		"--upload-pack=evil",
		"v1.0 --evil",
		"v1.0\n--evil",
		"v1.0\t--evil",
		"v1.0\x00evil",
		`v1.0\evil`,
		"ref:name",
		"a..b",
		"HEAD@{0}",
	}
	for _, v := range invalid {
		if isValidVersionRef(v) {
			t.Errorf("expected isValidVersionRef(%q) == false", v)
		}
	}

	projDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, spec := range []string{
		"--upload-pack=evil/repo",
		"-github.com/a/b",
		"github.com/a/b@",
		"github.com/a/b@--upload-pack=evil",
		"github.com/a/b@v1.0\nfoo",
		"github.com/a/b@a..b",
		"github.com/a/b@HEAD@{0}",
	} {
		if _, err := GetPackage(projDir, spec); err == nil {
			t.Errorf("expected GetPackage(%q) to fail", spec)
		}
	}
}

func TestParseKarsisModRejectsInvalidVersionRef(t *testing.T) {
	projDir := t.TempDir()
	content := "name = \"app\"\nrequire github.com/a/b --upload-pack=evil\n"
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ParseKarsisMod(projDir); err == nil {
		t.Fatalf("expected ParseKarsisMod to reject leading-dash version ref")
	}
}

func TestParseLockfileRejectsDuplicatesAndInvalidVersion(t *testing.T) {
	dup := strings.Join([]string{
		"github.com/a/b v1.0.0 sha256:0000000000000000000000000000000000000000000000000000000000000000",
		"github.com/a/b v1.0.0 sha256:1111111111111111111111111111111111111111111111111111111111111111",
	}, "\n")
	if _, err := parseLockfile([]byte(dup), nil); err == nil {
		t.Fatalf("expected parseLockfile to reject duplicate module entry")
	} else if !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate error message, got: %v", err)
	}

	badVer := "github.com/a/b --evil sha256:0000000000000000000000000000000000000000000000000000000000000000\n"
	if _, err := parseLockfile([]byte(badVer), nil); err == nil {
		t.Fatalf("expected parseLockfile to reject invalid version ref")
	}
}

func TestResolveImportDirRejectsTraversal(t *testing.T) {
	projDir := t.TempDir()
	loader := NewPkgLoader(projDir, "app", "", false, 0, false, true)
	for _, bad := range []string{"../evil", "a/../../evil", "/abs/path", `a\b`, "a:b", ""} {
		if _, err := loader.resolveImportDir(bad); err == nil {
			t.Errorf("expected resolveImportDir(%q) to fail", bad)
		}
	}
}

func TestGetPackagePreservesExistingDestOnSymlinkFailure(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	repoDir, _ := initTestGitRepo(t, map[string]string{
		"hello.krs": "package hello\npublic int x() { return 1 }\n",
	}, "v0.1.0")

	projDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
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

	// Add a symlink to the remote repo and commit it as v0.2.0.
	if err := os.Symlink("/etc/passwd", filepath.Join(repoDir, "evil_link.krs")); err != nil {
		t.Skipf("symlink creation not permitted: %v", err)
	}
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
	runGit("add", "evil_link.krs")
	runGit("commit", "-m", "add symlink")
	runGit("tag", "v0.2.0")

	if _, err := GetPackage(projDir, modPath+"@v0.2.0", GetOptions{RepoURL: "file://" + repoDir}); err == nil {
		t.Fatalf("expected GetPackage to fail when fetched repo contains symlink")
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatalf("expected existing deps/%s to be preserved after failed copy, got: %v", modPath, err)
	}
}

func TestGetPackageRejectsSymlinkComponentInDeps(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	repoDir, _ := initTestGitRepo(t, map[string]string{
		"hello.krs": "package hello\npublic int x() { return 1 }\n",
	}, "v0.1.0")

	projDir := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(projDir, "deps")); err != nil {
		t.Skipf("symlink creation not permitted: %v", err)
	}

	if _, err := GetPackage(projDir, "github.com/test/hello@v0.1.0", GetOptions{RepoURL: "file://" + repoDir}); err == nil {
		t.Fatalf("expected GetPackage to reject symlinked deps/ directory")
	} else if !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink error, got: %v", err)
	}
}
