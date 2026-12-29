package c17

import (
	"strings"
	"testing"

	"karsis/sema"
)

func TestRuntimeCTAndIsX86ForExplicitTriples(t *testing.T) {
	cases := []struct {
		triple   string
		wantFile string
		wantX86  bool
	}{
		{"aarch64-linux-gnu", "karsis_ct_aarch64.S", false},
		{"riscv64-linux-gnu", "karsis_ct_riscv64.S", false},
		{"x86_64-linux-gnu", "karsis_ct_x86_64.S", true},
	}
	for _, tc := range cases {
		file, content := RuntimeCTForTarget(tc.triple)
		if file != tc.wantFile {
			t.Errorf("RuntimeCTForTarget(%q) file = %q, want %q", tc.triple, file, tc.wantFile)
		}
		if content == "" {
			t.Errorf("RuntimeCTForTarget(%q) returned empty content", tc.triple)
		}
		if got := isX86Target(tc.triple); got != tc.wantX86 {
			t.Errorf("isX86Target(%q) = %v, want %v", tc.triple, got, tc.wantX86)
		}
	}
}

func TestStackUsageMalformedAndDiamondMemo(t *testing.T) {
	su := strings.Join([]string{
		"",
		"onlytwo\t16",
		"nocolon\t32\tstatic",
		"trailingcolon:\t32\tstatic",
		"a.c:1:1:badbytes\tnotanumber\tstatic",
		"a.c:2:1:top\t16\tstatic",
		"a.c:3:1:left\t64\tstatic",
		"a.c:4:1:right\t32\tstatic",
		"a.c:5:1:leaf\t128\tstatic",
	}, "\n")

	frames := ParseStackUsage(su)
	if len(frames) != 4 {
		t.Fatalf("got %d valid frames, want 4: %+v", len(frames), frames)
	}

	// Diamond call graph: top -> {left, right}, both -> leaf.
	// Computing right->leaf hits memo[leaf].
	cg := map[string][]string{
		"top":   {"left", "right"},
		"left":  {"leaf"},
		"right": {"leaf"},
	}
	total, path, hasDyn := ComputeMaxStack("top", frames, cg)
	if hasDyn {
		t.Fatal("unexpected dynamic frame")
	}
	if total != 16+64+128 {
		t.Fatalf("total = %d, want %d", total, 16+64+128)
	}
	if got := strings.Join(path, "->"); got != "top->left->leaf" {
		t.Fatalf("path = %q, want top->left->leaf", got)
	}
}

func TestTiledHelpersUnit(t *testing.T) {
	if isColdField(nil, "x") {
		t.Error("expected false for nil type")
	}
	if isColdField(sema.TI32, "x") {
		t.Error("expected false for non-struct type")
	}
	emptyStruct := &sema.Type{
		Kind:       sema.Struct,
		Name:       "EmptyS",
		StructInfo: &sema.StructType{},
	}
	if isColdField(emptyStruct, "missing") {
		t.Error("expected false for missing field")
	}

	g := &generator{
		typeDefs: make(map[string]bool),
		opts:     Options{Hardened: true},
	}
	arrEmpty := &sema.Type{Kind: sema.Array, Elem: emptyStruct, Len: 0}
	var dst strings.Builder
	g.emitTiledArrayWrapper(&dst, arrEmpty)
	out := dst.String()
	if !strings.Contains(out, "uint8_t _empty;") {
		t.Errorf("expected empty struct marker in wrapper:\n%s", out)
	}
}
