package ts_test

import (
	"strings"
	"testing"

	"karsis/internal/testkit"
)

func TestTSVecAndSlotSetNotMangled(t *testing.T) {
	src := `package main
fn main() {
	vec[i32] v = vec[i32]{1, 2, 3}
	v.set(1, 99)
	slot[i32] s = slot[i32]{}
	h := s.insert(10)
	s.set(h, 20)
	_ = v[1]
	_ = s[h]
	return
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
import std/os
struct P {
	i32 x
}
fn takeInt(i32 v) i32 {
	return v
}
fn useOpt(i32? x, P? p) i32 {
	if x != nil && x < 1000 {
		i32 y = x + 1
		i32 z = x
		i32 w = takeInt(x)
		_ = y
		_ = z
		_ = w
		if p != nil {
			return p.x
		}
		return x
	}
	return 0
}
fn main() {
	i32? x = 41
	P? p = P{7}
	os.exit(useOpt(x, p))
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
