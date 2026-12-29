package c17

import (
	"strings"
	"testing"
)

func TestParseAndComputeMaxStack(t *testing.T) {
	su := `main.c:10:5:main	32	static
main.c:20:5:a	128	static
main.c:30:5:b	64	static
main.c:40:5:deep	1024	static
main.c:50:5:dyn	256	dynamic
`
	frames := ParseStackUsage(su)
	if len(frames) != 5 {
		t.Fatalf("got %d frames, want 5", len(frames))
	}
	if frames["deep"].Bytes != 1024 || frames["deep"].Dynamic {
		t.Fatalf("unexpected deep frame: %+v", frames["deep"])
	}
	if !frames["dyn"].Dynamic {
		t.Fatal("expected dyn frame to be marked dynamic")
	}

	cg := map[string][]string{
		"main": {"a", "b"},
		"a":    {"deep"},
		"b":    {},
	}
	total, path, hasDyn := ComputeMaxStack("main", frames, cg)
	if hasDyn {
		t.Fatal("did not expect dynamic frame on main path")
	}
	if total != 32+128+1024 {
		t.Fatalf("total = %d, want %d", total, 32+128+1024)
	}
	if got := strings.Join(path, "->"); got != "main->a->deep" {
		t.Fatalf("path = %q, want main->a->deep", got)
	}
}
