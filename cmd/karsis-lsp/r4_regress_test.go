package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestR4CheckInMemorySetsIsKarex(t *testing.T) {
	s := newServer()
	src := `package main
fn main() i32 {
    return 0
}
`
	progKrx, _, diags := s.checkInMemory("/tmp/test.krx", src, "main", "main")
	if progKrx == nil || len(diags) != 0 {
		t.Fatalf("expected clean .krx check, got prog=%v diags=%+v", progKrx, diags)
	}
	if !progKrx.Opts.IsKarex {
		t.Fatalf("expected IsKarex=true for .krx file in checkInMemory")
	}

	progKrs, _, diags := s.checkInMemory("/tmp/test.krs", src, "main", "main")
	if progKrs == nil || len(diags) != 0 {
		t.Fatalf("expected clean .krs check, got prog=%v diags=%+v", progKrs, diags)
	}
	if progKrs.Opts.IsKarex {
		t.Fatalf("expected IsKarex=false for .krs file in checkInMemory")
	}
}

func TestR4CheckAndPublishMainCollisionUsesRootKey(t *testing.T) {
	projDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(projDir, "main")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "helper.krs"), []byte("package main\n\npub fn helper() i32 {\n    return 3\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rootFile := filepath.Join(projDir, "app.krs")
	rootSrc := "package main\n\nimport \"main\" as m\n\nfn main() i32 {\n    return m.helper()\n}\n"
	if err := os.WriteFile(rootFile, []byte(rootSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	s := newServer()
	uri := "file://" + rootFile
	// Prime cache from disk check first.
	s.checkAndPublish(uri)
	if s.last[uri] == nil {
		t.Fatalf("expected cached program after disk checkAndPublish")
	}
	if s.last[uri].Opts.PkgImport != "__root__" {
		t.Fatalf("expected disk checkAndPublish Opts.PkgImport \"__root__\", got %q", s.last[uri].Opts.PkgImport)
	}

	// Now simulate an unsaved edit to exercise the in-memory branch in checkAndPublish.
	s.docs[uri] = rootSrc + "\n"
	s.checkAndPublish(uri)
	if s.last[uri] == nil {
		t.Fatalf("expected cached program after in-memory checkAndPublish")
	}
	if s.last[uri].Opts.PkgImport != "__root__" {
		t.Fatalf("expected in-memory checkAndPublish Opts.PkgImport \"__root__\", got %q", s.last[uri].Opts.PkgImport)
	}
}
