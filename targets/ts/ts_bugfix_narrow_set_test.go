package ts_test

import (
	"strings"
	"testing"

	"karsis/internal/testkit"
)

func TestTSVecAndSlotSetNotMangled(t *testing.T) {
	src := `package main
int main() {
	vec[int] v = vec[int]{1, 2, 3}
	v.set(1, 99)
	slot[int] s = slot[int]{}
	h := s.insert(10)
	s.set(h, 20)
	_ = v[1]
	_ = s[h]
	return 0
}
`
	out, _, _ := testkit.EmitTS(t, src, testkit.Karex())
	if strings.Contains(out, ".k_set(") {
		t.Fatalf("expected .set( instead of .k_set( in TS output:\n%s", out)
	}
	if count := strings.Count(out, ".set("); count < 2 {
		t.Fatalf("expected at least 2 .set( calls (vec and slot), got %d in TS output:\n%s", count, out)
	}
}

func TestTSNarrowedNullableUnwrap(t *testing.T) {
	src := `package main
struct P {
	int x
}
int takeInt(int v) {
	return v
}
int useOpt(int? x, P? p) {
	if x != NIL && x < 1000 {
		int y = x + 1
		int z = x
		int w = takeInt(x)
		_ = y
		_ = z
		_ = w
		if p != NIL {
			return p.x
		}
		return x
	}
	return 0
}
int main() {
	int? x = 41
	P? p = P{7}
	return useOpt(x, p)
}
`
	out, _, _ := testkit.EmitTS(t, src, testkit.Karex())
	if !strings.Contains(out, ".value.x") {
		t.Fatalf("expected narrowed p.x to unwrap to .value.x in TS output:\n%s", out)
	}
	if !strings.Contains(out, "((x).value)") {
		t.Fatalf("expected narrowed x in binary expr to unwrap to ((x).value) in TS output:\n%s", out)
	}
	if !strings.Contains(out, "takeInt((x.value))") {
		t.Fatalf("expected narrowed x passed as int to unwrap to (x.value) in TS output:\n%s", out)
	}
	if !strings.Contains(out, "let z: number = (x.value);") {
		t.Fatalf("expected narrowed x assigned to int to unwrap to (x.value) in TS output:\n%s", out)
	}
}
