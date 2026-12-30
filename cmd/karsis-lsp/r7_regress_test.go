package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestR7CheckInMemoryIncludesSiblingFilesAndOpenBuffers(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.krs")
	helperPath := filepath.Join(dir, "helper.krs")

	mainSrc := `package main
fn main() i32 {
    return helper()
}
`
	helperDisk := `package main
fn helper() i32 {
    return 1
}
`
	helperBuf := `package main
fn helper() i32 {
    return 42
}
`
	if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(helperPath, []byte(helperDisk), 0o644); err != nil {
		t.Fatal(err)
	}

	s := newServer()
	s.docs["file://"+helperPath] = helperBuf

	prog, astFiles, diags := s.checkInMemory(mainPath, mainSrc, "main", "main", "app")
	if prog == nil {
		t.Fatalf("expected multi-file checkInMemory to succeed, got diags=%+v", diags)
	}
	for _, d := range diags {
		if d.Severity == 1 {
			t.Fatalf("unexpected error diagnostic: %+v", d)
		}
	}
	if len(astFiles) != 2 {
		t.Fatalf("expected 2 AST files in multi-file package, got %d", len(astFiles))
	}
}
