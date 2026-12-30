package main

import (
	"bufio"
	"strings"
	"testing"

	"karsis/sema"
)

func TestR5ReadMsgCapsHeaderLines(t *testing.T) {
	var b strings.Builder
	for i := 0; i < maxHeaderLines+5; i++ {
		b.WriteString("X-Pad: a\r\n")
	}
	b.WriteString("Content-Length: 2\r\n\r\n{}")

	s := newServer()
	s.in = bufio.NewReader(strings.NewReader(b.String()))
	if _, err := s.readMsg(); err == nil {
		t.Fatalf("expected readMsg to reject more than %d header lines", maxHeaderLines)
	} else if !strings.Contains(err.Error(), "too many LSP header lines") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestR5CheckInMemoryDoesNotLeakOtherDirCache(t *testing.T) {
	s := newServer()

	// Populate cache with a program in dirA that defines custom struct Widget.
	dirA := t.TempDir()
	s.last["file://"+dirA+"/a.krs"] = &sema.CheckedProgram{
		PkgName: "main",
		Structs: []*sema.StructInstance{
			{Type: &sema.Type{Kind: sema.Struct, Name: "Widget"}},
		},
	}

	// In dirB (unrelated directory), Widget must NOT be pulled into extraTypes from dirA's cache,
	// so parsing "Widget w" fails as a syntax error instead of recognizing Widget as a type.
	dirB := t.TempDir()
	srcB := `package main
fn main() i32 {
    Widget w = Widget{}
    return 0
}
`
	_, _, diagsB := s.checkInMemory(dirB+"/b.krs", srcB, "main", "main")
	hasSyntaxErr := false
	for _, d := range diagsB {
		if d.Category == "syntax" {
			hasSyntaxErr = true
			break
		}
	}
	if !hasSyntaxErr {
		t.Fatalf("expected syntax error in unrelated dirB because dirA's Widget must not leak, got diags=%+v", diagsB)
	}

	// In the SAME dirA, Widget IS pulled into extraTypes so parsing succeeds past the syntax stage.
	_, _, diagsA := s.checkInMemory(dirA+"/b.krs", srcB, "main", "main")
	for _, d := range diagsA {
		if d.Category == "syntax" {
			t.Fatalf("expected same-dir cache to provide Widget extraType without syntax error, got diags=%+v", diagsA)
		}
	}
}
