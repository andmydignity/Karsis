package c17

import (
	"strings"
	"testing"
)

func TestR4ComputeMaxStackPreservesDynamicFlag(t *testing.T) {
	frames := map[string]StackFrame{
		"main": {Bytes: 32, Dynamic: false},
		"dyn":  {Bytes: 64, Dynamic: true},
		"big":  {Bytes: 1024, Dynamic: false},
	}

	// Dynamic callee followed by a larger static callee must keep hasDyn=true
	// and preserve the dynamic path while reporting the max byte total.
	cgDynFirst := map[string][]string{
		"main": {"dyn", "big"},
		"dyn":  {},
		"big":  {},
	}
	total, path, hasDyn := ComputeMaxStack("main", frames, cgDynFirst)
	if !hasDyn {
		t.Fatal("expected hasDyn=true when dynamic callee precedes larger static callee")
	}
	if total != 32+1024 {
		t.Fatalf("total = %d, want %d", total, 32+1024)
	}
	if got := strings.Join(path, "->"); got != "main->dyn" {
		t.Fatalf("path = %q, want main->dyn", got)
	}

	// Larger static callee followed by a smaller dynamic callee must also keep max bytes.
	cgStaticFirst := map[string][]string{
		"main": {"big", "dyn"},
		"dyn":  {},
		"big":  {},
	}
	total, path, hasDyn = ComputeMaxStack("main", frames, cgStaticFirst)
	if !hasDyn {
		t.Fatal("expected hasDyn=true when dynamic callee follows larger static callee")
	}
	if total != 32+1024 {
		t.Fatalf("total = %d, want %d", total, 32+1024)
	}
	if got := strings.Join(path, "->"); got != "main->dyn" {
		t.Fatalf("path = %q, want main->dyn", got)
	}

	// Recursive cycle followed by a larger static sibling must keep hasDyn=true and cycle path.
	cgCycle := map[string][]string{
		"main": {"rec", "big"},
		"rec":  {"rec"},
		"big":  {},
	}
	framesCycle := map[string]StackFrame{
		"main": {Bytes: 32, Dynamic: false},
		"rec":  {Bytes: 16, Dynamic: false},
		"big":  {Bytes: 1024, Dynamic: false},
	}
	total, path, hasDyn = ComputeMaxStack("main", framesCycle, cgCycle)
	if !hasDyn {
		t.Fatal("expected hasDyn=true when recursive cycle precedes larger static sibling")
	}
	if total != 32+1024 {
		t.Fatalf("total = %d, want %d", total, 32+1024)
	}
	if got := strings.Join(path, "->"); got != "main->rec->rec" {
		t.Fatalf("path = %q, want main->rec->rec", got)
	}
}
