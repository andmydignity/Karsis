package ts

import (
	"testing"

	"karsis/ir"
	"karsis/sema"
)

func TestR4ArrayCloneDeepElements(t *testing.T) {
	e := newCovEmitter()

	cases := []struct {
		name string
		elem *sema.Type
		want string
	}{
		{"i32", sema.TI32, "[...a]"},
		{"bool", sema.TBool, "[...a]"},
		{"bitset_32", &sema.Type{Kind: sema.Bitset, Len: 32}, "[...a]"},
		{"bitset_64", &sema.Type{Kind: sema.Bitset, Len: 64}, "[...a]"},
		{"bitset_128", &sema.Type{Kind: sema.Bitset, Len: 128}, "rt.karsisCloneArray(a)"},
		{"struct", &sema.Type{Kind: sema.Struct, PkgName: "main", Name: "Pt"}, "rt.karsisCloneArray(a)"},
		{"box", &sema.Type{Kind: sema.Box, PkgName: "main", Name: "Node"}, "rt.karsisCloneArray(a)"},
		{"vec", &sema.Type{Kind: sema.Vec, Elem: sema.TI32}, "rt.karsisCloneArray(a)"},
		{"slot", &sema.Type{Kind: sema.Slot, Elem: sema.TI32}, "rt.karsisCloneArray(a)"},
		{"array", &sema.Type{Kind: sema.Array, Elem: sema.TI32, Len: 2}, "rt.karsisCloneArray(a)"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			arrT := &sema.Type{Kind: sema.Array, Elem: tc.elem, Len: 3}
			id := &ir.IdentExpr{Name: "a"}
			id.Typ = arrT
			if got := e.emitExprAs(id, arrT); got != tc.want {
				t.Fatalf("emitExprAs(%s[]) = %q, want %q", tc.name, got, tc.want)
			}
		})
	}
}
