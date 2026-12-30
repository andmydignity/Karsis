package main

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"karsis/sema"
	"karsis/syntax"
)

func TestNegativeCharacterDoesNotPanic(t *testing.T) {
	src := "fn main() i32 {\n    foo.bar(1, 2)\n    return 0\n}\n"
	if q, n := wordBeforeDot(src, lspPosition{Line: 1, Character: -5}); q != "" || n != "" {
		t.Fatalf("unexpected wordBeforeDot result for negative col: (%q, %q)", q, n)
	}
	if _, _, _, _, ok := callContextAtPos(src, lspPosition{Line: 1, Character: -5}); ok {
		t.Fatalf("expected callContextAtPos ok=false for negative col")
	}
}

func TestReadMsgRejectsOversizedHeaderLine(t *testing.T) {
	huge := "X-Junk: " + strings.Repeat("a", maxHeaderLineLength+16) + "\r\n\r\n{}"
	srv := &server{
		in:   bufio.NewReader(strings.NewReader(huge)),
		out:  &bytes.Buffer{},
		docs: make(map[string]string),
		last: make(map[string]*sema.CheckedProgram),
		asts: make(map[string][]*syntax.File),
	}
	if _, err := srv.readMsg(); err == nil {
		t.Fatalf("expected readMsg to reject oversized header line")
	} else if !strings.Contains(err.Error(), "exceeds maximum") {
		t.Fatalf("expected exceeds maximum error, got: %v", err)
	}
}

func TestCheckInMemoryAndPublishSkipErrorBearingProgram(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.krs")
	uri := "file://" + path

	good := "package main\nfn main() i32 { return 0 }\n"
	bad := "package main\nfn main() i32 { return nope_undefined }\n"

	var out bytes.Buffer
	srv := &server{
		in:   bufio.NewReader(strings.NewReader("")),
		out:  &out,
		docs: map[string]string{uri: good},
		last: make(map[string]*sema.CheckedProgram),
		asts: make(map[string][]*syntax.File),
	}

	srv.checkAndPublish(uri)
	prev := srv.last[uri]
	if prev == nil {
		t.Fatalf("expected valid program to populate s.last[uri]")
	}

	_, _, diags := srv.checkInMemory(path, bad, "main", "main")
	if len(diags) == 0 {
		t.Fatalf("expected diagnostics for undefined identifier")
	}

	srv.docs[uri] = bad
	srv.checkAndPublish(uri)
	if srv.last[uri] != prev {
		t.Fatalf("expected s.last[uri] to NOT be overwritten by error-bearing program")
	}
}

func TestCheckAndPublishUsesUnsavedBufferWhenFileMissingOnDisk(t *testing.T) {
	projDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	missingPath := filepath.Join(projDir, "unsaved.krs")
	uri := "file://" + missingPath
	src := "package main\nfn main() i32 { return 0 }\n"

	var out bytes.Buffer
	srv := &server{
		in:   bufio.NewReader(strings.NewReader("")),
		out:  &out,
		docs: map[string]string{uri: src},
		last: make(map[string]*sema.CheckedProgram),
		asts: make(map[string][]*syntax.File),
	}
	srv.checkAndPublish(uri)
	if srv.last[uri] == nil {
		t.Fatalf("expected unsaved buffer missing on disk to be checked in memory and cached")
	}
	if strings.Contains(out.String(), "no such file") {
		t.Fatalf("expected no disk read error diagnostic, got: %s", out.String())
	}
}
