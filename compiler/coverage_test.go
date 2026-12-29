package compiler

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"karsis/diag"
	"karsis/syntax"
	_ "karsis/targets/c17"
)

func initTestGitRepo(t *testing.T, files map[string]string, tag string) (repoDir string, headSHA string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	repoDir = t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-b", "main")
	for name, content := range files {
		full := filepath.Join(repoDir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit("add", ".")
	runGit("commit", "-m", "initial")
	headSHA = runGit("rev-parse", "HEAD")
	if tag != "" {
		runGit("tag", tag)
	}
	return repoDir, headSHA
}

func TestFindProjectRoot(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(nested, "main.krs")
	if err := os.WriteFile(file, []byte("void main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Absent before karsis.mod exists.
	if _, ok := FindProjectRoot(nested); ok {
		t.Fatalf("expected FindProjectRoot to return false when karsis.mod is absent")
	}

	if err := os.WriteFile(filepath.Join(root, "karsis.mod"), []byte("name = \"p\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]string{"root": root, "nested": nested, "file": file} {
		got, ok := FindProjectRoot(p)
		if !ok || got != root {
			t.Fatalf("FindProjectRoot(%s) = (%q, %v), want (%q, true)", name, got, ok, root)
		}
	}
}

func TestCheckPathCases(t *testing.T) {
	dir := t.TempDir()

	// Valid single file.
	okFile := filepath.Join(dir, "ok.krs")
	if err := os.WriteFile(okFile, []byte("void main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := CheckPath(okFile, false)
	if err != nil || res == nil || res.Pkg == nil || len(res.Diags) != 0 {
		t.Fatalf("expected clean CheckPath, got res=%+v err=%v", res, err)
	}

	// VRA error.
	vraFile := filepath.Join(dir, "vra.krs")
	if err := os.WriteFile(vraFile, []byte("int main() {\n i32 a = 1\n i32 b = 0\n return a / b\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = CheckPath(vraFile, false)
	if res == nil {
		t.Fatalf("expected non-nil CheckResult for VRA file, got err=%v", err)
	}
	hasVRA := false
	for _, d := range res.Diags {
		if d.Category == "vra" || strings.HasPrefix(d.Message, "VRA:") {
			hasVRA = true
		}
	}
	if !hasVRA {
		t.Fatalf("expected VRA diagnostic, got %+v (err=%v)", res.Diags, err)
	}

	// Syntax error.
	synFile := filepath.Join(dir, "syn.krs")
	if err := os.WriteFile(synFile, []byte("void main( {\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res, err := CheckPath(synFile, false); err == nil || res == nil || len(res.Diags) == 0 {
		t.Fatalf("expected syntax error diags, got res=%+v err=%v", res, err)
	}

	// Nonexistent path.
	if _, err := CheckPath(filepath.Join(dir, "nope.krs"), false); err == nil {
		t.Fatalf("expected error for nonexistent path")
	}

	// karsis.mod project root & nested subpkg.
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, "karsis.mod"), []byte("name = \"app\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(proj, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "sub.krs"), []byte("package sub\npublic int v() { return 7 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainSrc := filepath.Join(proj, "main.krs")
	if err := os.WriteFile(mainSrc, []byte("package main\nimport \"sub\"\nint main() { _ = sub.v(); return 0 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res, err := CheckPath(proj, false); err != nil || res == nil || res.PkgName != "main" {
		t.Fatalf("project root CheckPath failed: res=%+v err=%v", res, err)
	}
	if res, err := CheckPath(sub, false); err != nil || res == nil || res.PkgName != "sub" {
		t.Fatalf("nested subpkg CheckPath failed: res=%+v err=%v", res, err)
	}

	// Unresolvable import with zero diagnostics.
	badImp := filepath.Join(proj, "badimp.krs")
	badProj := t.TempDir()
	if err := os.WriteFile(filepath.Join(badProj, "karsis.mod"), []byte("name = \"bad\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	badImp = filepath.Join(badProj, "main.krs")
	if err := os.WriteFile(badImp, []byte("package main\nimport \"missing/pkg\"\nvoid main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res, err := CheckPath(badImp, false); err == nil || res == nil || len(res.Diags) != 0 {
		t.Fatalf("expected unresolvable import error with zero diags, got res=%+v err=%v", res, err)
	}
}

func TestLoaderHelpers(t *testing.T) {
	// reportErr with nil bag must not panic.
	reportErr(nil, "syntax", syntax.Pos{File: "a.krs", Line: 1, Column: 1}, "ignored")

	// resolveImportDir on std module returns ("", nil).
	loader := NewPkgLoader(t.TempDir(), "app", "", false, 0, false, true)
	if dir, err := loader.resolveImportDir("io"); err != nil || dir != "" {
		t.Fatalf("resolveImportDir(io) = (%q, %v), want (\"\", nil)", dir, err)
	}

	// LoadDir with Files == nil and DiagBag == nil, plus VRA category.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ok.krs"), []byte("void main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lNil := NewPkgLoader(dir, "app", "", false, 0, false, true)
	lNil.Files = nil
	lNil.DiagBag = nil
	if err := lNil.LoadDir(dir, "main", "main"); err != nil {
		t.Fatalf("LoadDir with nil Files/DiagBag failed: %v", err)
	}
	if len(lNil.Files["main"]) != 1 {
		t.Fatalf("expected cached AST files in lNil.Files")
	}

	vraDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(vraDir, "vra.krs"), []byte("int main() {\n i32 a = 1\n i32 b = 0\n return a / b\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var bag diag.Bag
	lVra := NewPkgLoader(vraDir, "app", "", false, 0, false, true)
	lVra.DiagBag = &bag
	if err := lVra.LoadDir(vraDir, "main", "main"); err == nil {
		t.Fatalf("expected VRA error from LoadDir")
	}
	foundVraCat := false
	for _, d := range bag.Items {
		if d.Category == "vra" {
			foundVraCat = true
		}
	}
	if !foundVraCat {
		t.Fatalf("expected vra category in bag, got %+v", bag.Items)
	}

	// ParseFiles ReadFile error.
	if _, err := ParseFiles([]string{filepath.Join(t.TempDir(), "missing.krs")}); err == nil {
		t.Fatalf("expected ReadFile error from ParseFiles")
	}
}

func TestGetPackageAndLockHelpers(t *testing.T) {
	// Missing karsis.mod.
	emptyProj := t.TempDir()
	if _, err := GetPackage(emptyProj, "github.com/a/b"); err == nil {
		t.Fatalf("expected GetPackage error without karsis.mod")
	}
	if _, err := Tidy(emptyProj); err == nil {
		t.Fatalf("expected Tidy error without karsis.mod")
	}

	// readLockEntries: comment, blank, valid, malformed.
	lockDir := t.TempDir()
	validLock := "# comment\n\ngithub.com/a/b v1.0.0 sha256:abcdef\n"
	if err := os.WriteFile(filepath.Join(lockDir, "karsis.lock"), []byte(validLock), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := readLockEntries(lockDir)
	if err != nil || len(entries) != 1 || entries[0].Module != "github.com/a/b" || entries[0].Hash != "abcdef" {
		t.Fatalf("readLockEntries valid failed: entries=%+v err=%v", entries, err)
	}
	if err := os.WriteFile(filepath.Join(lockDir, "karsis.lock"), []byte("bad line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readLockEntries(lockDir); err == nil {
		t.Fatalf("expected malformed karsis.lock error")
	}

	// copyDirNoSymlinks rejects symlink.
	srcDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(srcDir, "real.krs"), []byte("void f() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(srcDir, "real.krs"), filepath.Join(srcDir, "link.krs")); err != nil {
		t.Fatal(err)
	}
	if err := copyDirNoSymlinks(srcDir, t.TempDir(), "github.com/a/b"); err == nil {
		t.Fatalf("expected copyDirNoSymlinks to reject symlink")
	}

	// Git-based tests: unversioned HEAD (12-char SHA), commit-SHA fallback, clone failure, update+prune karsis.lock.
	repo1, sha1 := initTestGitRepo(t, map[string]string{"a.krs": "package a\npublic int a() { return 1 }\n"}, "")
	repo2, _ := initTestGitRepo(t, map[string]string{"b.krs": "package b\npublic int b() { return 2 }\n"}, "v0.1.0")

	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, "karsis.mod"), []byte("name = \"app\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Clone failure with bogus RepoURL.
	if _, err := GetPackage(proj, "github.com/t/bad", GetOptions{RepoURL: "file://" + filepath.Join(t.TempDir(), "no-such-repo")}); err == nil {
		t.Fatalf("expected clone failure for bogus RepoURL")
	}

	// Unversioned HEAD clone returns 12-char SHA.
	e1, err := GetPackage(proj, "github.com/t/a", GetOptions{RepoURL: "file://" + repo1})
	if err != nil {
		t.Fatalf("unversioned GetPackage failed: %v", err)
	}
	if len(e1.Version) != 12 || !strings.HasPrefix(sha1, e1.Version) {
		t.Fatalf("expected 12-char HEAD SHA prefix of %s, got %q", sha1, e1.Version)
	}

	// Seed a stale lock entry to verify pruning when adding a second module.
	stale := []LockEntry{
		e1,
		{Module: "github.com/t/removed", Version: "v0.0.1", Hash: strings.Repeat("0", 64)},
	}
	if err := WriteLockfile(proj, stale); err != nil {
		t.Fatal(err)
	}

	// Add second module.
	if _, err := GetPackage(proj, "github.com/t/b@v0.1.0", GetOptions{RepoURL: "file://" + repo2}); err != nil {
		t.Fatalf("second GetPackage failed: %v", err)
	}
	gotLock, err := readLockEntries(proj)
	if err != nil {
		t.Fatalf("readLockEntries after second get failed: %v", err)
	}
	if len(gotLock) != 2 {
		t.Fatalf("expected stale entry pruned leaving 2 entries, got %+v", gotLock)
	}

	// Commit-SHA fallback.
	projSHA := t.TempDir()
	if err := os.WriteFile(filepath.Join(projSHA, "karsis.mod"), []byte("name = \"shaapp\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	eSHA, err := GetPackage(projSHA, "github.com/t/a@"+sha1, GetOptions{RepoURL: "file://" + repo1})
	if err != nil {
		t.Fatalf("commit-SHA fallback GetPackage failed: %v", err)
	}
	if eSHA.Version != sha1 {
		t.Fatalf("expected version %q, got %q", sha1, eSHA.Version)
	}

	// Tidy missing required module in deps/.
	tidyProj := t.TempDir()
	if err := os.WriteFile(filepath.Join(tidyProj, "karsis.mod"), []byte("name = \"t\"\nrequire github.com/t/missing v1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Tidy(tidyProj); err == nil {
		t.Fatalf("expected Tidy error when required module is missing from deps/")
	}
}

func TestModHelpersAndVerifyLockfile(t *testing.T) {
	// isValidModulePath edge cases.
	for _, bad := range []string{"a b", "a:b", "a\\b", "a!b", "a\tb", "", "/lead", "trail/", "a//b", "a/../b"} {
		if isValidModulePath(bad) {
			t.Errorf("expected isValidModulePath(%q) == false", bad)
		}
	}
	for _, good := range []string{"crypto", "github.com/user/my-lib_v2"} {
		if !isValidModulePath(good) {
			t.Errorf("expected isValidModulePath(%q) == true", good)
		}
	}

	// hashPackage skips .git and rejects symlinks.
	pkgDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pkgDir, "lib.krs"), []byte("void f() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h1, err := hashPackage(pkgDir, "lib")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pkgDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, ".git", "junk.krs"), []byte("ignored"), 0o644); err != nil {
		t.Fatal(err)
	}
	h2, err := hashPackage(pkgDir, "lib")
	if err != nil || h1 != h2 {
		t.Fatalf("expected .git to be skipped in hashPackage: h1=%s h2=%s err=%v", h1, h2, err)
	}
	if err := os.Symlink(filepath.Join(pkgDir, "lib.krs"), filepath.Join(pkgDir, "sym.krs")); err != nil {
		t.Fatal(err)
	}
	if _, err := hashPackage(pkgDir, "lib"); err == nil {
		t.Fatalf("expected hashPackage to reject symlink")
	}

	// VerifyLockfile: symlink at deps/.
	pSym := t.TempDir()
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(pSym, "deps")); err != nil {
		t.Fatal(err)
	}
	if err := VerifyLockfile(pSym, nil); err == nil {
		t.Fatalf("expected VerifyLockfile to reject symlink at deps/")
	}

	// VerifyLockfile: .git dir inside deps/ is skipped cleanly.
	pGit := t.TempDir()
	if err := os.MkdirAll(filepath.Join(pGit, "deps", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := VerifyLockfile(pGit, nil); err != nil {
		t.Fatalf("expected VerifyLockfile to skip .git in deps/, got: %v", err)
	}

	// VerifyLockfile: invalid mod path in karsis.lock.
	pBadLock := t.TempDir()
	if err := os.WriteFile(filepath.Join(pBadLock, "karsis.lock"), []byte("bad!mod v1 sha256:abc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyLockfile(pBadLock, nil); err == nil {
		t.Fatalf("expected VerifyLockfile to reject invalid module path in karsis.lock")
	}

	// VerifyLockfile: invalid mod path in requires.
	pBadReq := t.TempDir()
	if err := os.WriteFile(filepath.Join(pBadReq, "karsis.lock"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyLockfile(pBadReq, map[string]string{"bad!mod": "v1"}); err == nil {
		t.Fatalf("expected VerifyLockfile to reject invalid module path in karsis.mod requires")
	}

	// VerifyLockfile: required module missing from karsis.lock.
	pMissLock := t.TempDir()
	if err := os.MkdirAll(filepath.Join(pMissLock, "deps", "foo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pMissLock, "karsis.lock"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyLockfile(pMissLock, map[string]string{"foo": "v1"}); err == nil {
		t.Fatalf("expected VerifyLockfile to reject required module missing from karsis.lock")
	}

	// WriteLockfile sorts >=2 entries.
	pSort := t.TempDir()
	if err := WriteLockfile(pSort, []LockEntry{
		{Module: "z/mod", Version: "v2", Hash: "222"},
		{Module: "a/mod", Version: "v1", Hash: "111"},
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(pSort, "karsis.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "a/mod v1 sha256:111\nz/mod v2 sha256:222\n" {
		t.Fatalf("unexpected sorted lockfile:\n%s", data)
	}
}

func TestCompilerRunModes(t *testing.T) {
	// Mode: "" on directory -> app.
	appDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(appDir, "main.krs"), []byte("void main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Run(Options{
		Input:       appDir,
		Mode:        "",
		BackendName: "c17",
		OutDir:      filepath.Join(t.TempDir(), "out"),
		PointerTags: "none",
		MaxStreams:  16,
		MaxCPUs:     1,
		MaxFDs:      16,
		EmitOnly:    true,
	})
	if err != nil || res == nil || res.Mode != "app" {
		t.Fatalf("expected mode=app for dir input, got res=%+v err=%v", res, err)
	}

	// Mode: "" on file -> single.
	fileDir := t.TempDir()
	src := filepath.Join(fileDir, "main.krs")
	if err := os.WriteFile(src, []byte("void main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = Run(Options{
		Input:       src,
		Mode:        "",
		BackendName: "c17",
		OutDir:      filepath.Join(t.TempDir(), "out"),
		PointerTags: "none",
		MaxStreams:  16,
		MaxCPUs:     1,
		MaxFDs:      16,
		EmitOnly:    true,
	})
	if err != nil || res == nil || res.Mode != "single" {
		t.Fatalf("expected mode=single for file input, got res=%+v err=%v", res, err)
	}

	// Mode: "single" on .krx with Metal: true must fail.
	krx := filepath.Join(t.TempDir(), "app.krx")
	if err := os.WriteFile(krx, []byte("void main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(Options{
		Input:       krx,
		Mode:        "single",
		BackendName: "c17",
		Metal:       true,
		PointerTags: "none",
		MaxStreams:  16,
		MaxCPUs:     1,
		MaxFDs:      16,
		EmitOnly:    true,
	}); err == nil {
		t.Fatalf("expected error for .krx in metal mode")
	}

	// Verify typo fix in --mode=lib error message (no stray ')').
	noMod := t.TempDir()
	if err := os.WriteFile(filepath.Join(noMod, "lib.krs"), []byte("package lib\npublic int x() { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(Options{
		Input:       noMod,
		Mode:        "lib",
		BackendName: "c17",
		PointerTags: "none",
		MaxStreams:  16,
		MaxCPUs:     1,
		MaxFDs:      16,
		EmitOnly:    true,
	}); err == nil || strings.Contains(err.Error(), "directive)") {
		t.Fatalf("expected --mode=lib error without stray ')', got: %v", err)
	}
}
