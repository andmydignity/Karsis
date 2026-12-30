package compiler_test

import (
	"os"
	"path/filepath"
	"testing"

	"karsis/compiler"
	_ "karsis/targets/c17"
)

func TestR4AppModeMainCollisionUsesRootKey(t *testing.T) {
	projDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(projDir, "main")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "helper.krs"), []byte("package main\n\npub fn helper() i32 {\n    return 9\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rootSrc := `package main

import "main" as m

fn main() i32 {
    return m.helper()
}
`
	rootFile := filepath.Join(projDir, "app.krs")
	if err := os.WriteFile(rootFile, []byte(rootSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := compiler.Run(compiler.Options{
		Input:       projDir,
		Mode:        "app",
		OutDir:      filepath.Join(projDir, "out"),
		MaxStreams:  16,
		MaxCPUs:     4,
		MaxFDs:      64,
		PointerTags: "none",
		EmitOnly:    true,
	})
	if err != nil {
		t.Fatalf("expected app build with main/ subpackage to succeed, got err: %v", err)
	}
	if res.PkgCount != 2 {
		t.Fatalf("expected 2 packages (root + main/ subpackage), got %d", res.PkgCount)
	}

	chkRes, chkErr := compiler.CheckPath(rootFile, false)
	if chkErr != nil || chkRes == nil || chkRes.Pkg == nil {
		t.Fatalf("CheckPath failed: res=%v err=%v", chkRes, chkErr)
	}
	if len(chkRes.Diags) != 0 {
		t.Fatalf("expected no diagnostics from CheckPath, got %+v", chkRes.Diags)
	}
	if chkRes.Pkg.Opts.PkgImport != "__root__" {
		t.Fatalf("expected root Opts.PkgImport \"__root__\", got %q", chkRes.Pkg.Opts.PkgImport)
	}
}

func TestR4LoaderDeduplicatesCanonicalDirs(t *testing.T) {
	projDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(projDir, "sub")
	utilDir := filepath.Join(subDir, "util")
	if err := os.MkdirAll(utilDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(utilDir, "util.krs"), []byte("package util\n\npub fn val() i32 {\n    return 5\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "a.krs"), []byte("package sub\n\nimport \"util\"\n\npub fn fromShort() i32 {\n    return util.val()\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "main.krs"), []byte("package main\n\nimport \"sub/util\"\nimport \"sub\"\n\nfn main() i32 {\n    _ = util.val()\n    _ = sub.fromShort()\n    return 0\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	loader := compiler.NewPkgLoader(projDir, "app", "", false, 0, false, true)
	loader.LocalRoot = subDir
	if err := loader.LoadDir(projDir, "main", "main"); err != nil {
		t.Fatalf("LoadDir failed: %v", err)
	}
	if len(loader.Order) != 3 {
		t.Fatalf("expected 3 unique packages in Order (util, sub, main), got %d", len(loader.Order))
	}
	pShort := loader.Checked["util"]
	pFull := loader.Checked["sub/util"]
	if pShort == nil || pFull == nil {
		t.Fatalf("expected both import keys to resolve in Checked (util=%v sub/util=%v)", pShort, pFull)
	}
	if pShort != pFull {
		t.Fatalf("expected both import keys to share the same *sema.CheckedProgram instance")
	}
}
