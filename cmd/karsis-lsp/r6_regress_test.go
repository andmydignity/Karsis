package main

import (
	"testing"
)

func TestR6CallContextAtPosEscapedBackslash(t *testing.T) {
	// Line: foo("a\\", 1)
	// Backslash before the closing quote is itself escaped, so the quote closes the string.
	src := "foo(\"a\\\\\", 1)"
	_, name, activeParam, _, ok := callContextAtPos(src, lspPosition{Line: 0, Character: 12})
	if !ok {
		t.Fatalf("expected callContextAtPos to find call context for %q", src)
	}
	if name != "foo" {
		t.Fatalf("expected callee name foo, got %q", name)
	}
	if activeParam != 1 {
		t.Fatalf("expected activeParam=1 after closed string with escaped backslash, got %d", activeParam)
	}

	// Single escaped quote inside a closed string must NOT close the string early.
	// Line: foo("a\",b", 1)
	src2 := "foo(\"a\\\",b\", 1)"
	_, name2, activeParam2, _, ok2 := callContextAtPos(src2, lspPosition{Line: 0, Character: 14})
	if !ok2 || name2 != "foo" || activeParam2 != 1 {
		t.Fatalf("expected activeParam=1 after closed string with escaped quote, got ok=%v name=%q param=%d", ok2, name2, activeParam2)
	}
}

func TestR6CheckInMemoryAcceptsSingleMode(t *testing.T) {
	s := newServer()
	src := `package main
fn main() i32 {
    return 0
}
`
	prog, _, diags := s.checkInMemory("/tmp/standalone.krs", src, "main", "main", "single")
	if prog == nil {
		t.Fatalf("expected checkInMemory with mode=single to succeed, got diags=%+v", diags)
	}
	for _, d := range diags {
		if d.Severity == 1 {
			t.Fatalf("unexpected error diagnostic in single mode: %+v", d)
		}
	}
}
