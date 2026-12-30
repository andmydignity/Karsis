package c17_test

import (
	"testing"

	"karsis/internal/testkit"
)

func TestContainerOperationGridC17(t *testing.T) {
	containers := []struct {
		name string
		src  string
	}{
		{
			name: "array",
			src: `package main

struct Elem {
    double x
    double alive
    double gen
    cold double tag
}

double sumElem(Elem e) {
    return e.x + e.alive + e.gen + e.tag
}

int main() {
    [4]Elem c = [4]Elem{}
    c[1] = Elem{10.0, 2.0, 3.0, 40.0}
    if c[1].x < 9.5 || c[1].x > 10.5 || c[1].alive < 1.5 || c[1].alive > 2.5 || c[1].gen < 2.5 || c[1].gen > 3.5 || c[1].tag < 39.5 || c[1].tag > 40.5 {
        return 1
    }
    c[1].x = 20.0
    c[1].alive = 5.0
    c[1].gen = 6.0
    c[1].tag = 50.0
    if c[1].x < 19.5 || c[1].x > 20.5 || c[1].alive < 4.5 || c[1].alive > 5.5 || c[1].gen < 5.5 || c[1].gen > 6.5 || c[1].tag < 49.5 || c[1].tag > 50.5 {
        return 2
    }
    c[1].x += 7.0
    c[1].alive += 1.0
    c[1].gen += 2.0
    c[1].tag += 10.0
    if c[1].x < 26.5 || c[1].x > 27.5 || c[1].alive < 5.5 || c[1].alive > 6.5 || c[1].gen < 7.5 || c[1].gen > 8.5 || c[1].tag < 59.5 || c[1].tag > 60.5 {
        return 3
    }
    double total = sumElem(c[1])
    if total < 100.5 || total > 101.5 {
        return 4
    }
    return 0
}
`,
		},
		{
			name: "vec",
			src: `package main

struct Elem {
    double x
    double alive
    double gen
    cold double tag
}

double sumElem(Elem e) {
    return e.x + e.alive + e.gen + e.tag
}

int main() {
    vec[Elem] c = vec[Elem]{}
    _ = c.push(Elem{1.0, 1.0, 1.0, 1.0})
    _ = c.push(Elem{10.0, 2.0, 3.0, 40.0})
    if c[1].x < 9.5 || c[1].x > 10.5 || c[1].alive < 1.5 || c[1].alive > 2.5 || c[1].gen < 2.5 || c[1].gen > 3.5 || c[1].tag < 39.5 || c[1].tag > 40.5 {
        return 1
    }
    c[1].x = 20.0
    c[1].alive = 5.0
    c[1].gen = 6.0
    c[1].tag = 50.0
    if c[1].x < 19.5 || c[1].x > 20.5 || c[1].alive < 4.5 || c[1].alive > 5.5 || c[1].gen < 5.5 || c[1].gen > 6.5 || c[1].tag < 49.5 || c[1].tag > 50.5 {
        return 2
    }
    c[1].x += 7.0
    c[1].alive += 1.0
    c[1].gen += 2.0
    c[1].tag += 10.0
    if c[1].x < 26.5 || c[1].x > 27.5 || c[1].alive < 5.5 || c[1].alive > 6.5 || c[1].gen < 7.5 || c[1].gen > 8.5 || c[1].tag < 59.5 || c[1].tag > 60.5 {
        return 3
    }
    double total = sumElem(c[1])
    if total < 100.5 || total > 101.5 {
        return 4
    }
    return 0
}
`,
		},
		{
			name: "slot",
			src: `package main

struct Elem {
    double x
    double alive
    double gen
    cold double tag
}

double sumElem(Elem e) {
    return e.x + e.alive + e.gen + e.tag
}

int main() {
    slot[Elem] c = slot[Elem]{}
    slot.Handle h = c.insert(Elem{10.0, 2.0, 3.0, 40.0})
    if c[h].x < 9.5 || c[h].x > 10.5 || c[h].alive < 1.5 || c[h].alive > 2.5 || c[h].gen < 2.5 || c[h].gen > 3.5 || c[h].tag < 39.5 || c[h].tag > 40.5 {
        return 1
    }
    c[h].x = 20.0
    c[h].alive = 5.0
    c[h].gen = 6.0
    c[h].tag = 50.0
    if c[h].x < 19.5 || c[h].x > 20.5 || c[h].alive < 4.5 || c[h].alive > 5.5 || c[h].gen < 5.5 || c[h].gen > 6.5 || c[h].tag < 49.5 || c[h].tag > 50.5 {
        return 2
    }
    c[h].x += 7.0
    c[h].alive += 1.0
    c[h].gen += 2.0
    c[h].tag += 10.0
    if c[h].x < 26.5 || c[h].x > 27.5 || c[h].alive < 5.5 || c[h].alive > 6.5 || c[h].gen < 7.5 || c[h].gen > 8.5 || c[h].tag < 59.5 || c[h].tag > 60.5 {
        return 3
    }
    double total = sumElem(c[h])
    if total < 100.5 || total > 101.5 {
        return 4
    }
    return 0
}
`,
		},
		{
			name: "tiled_array",
			src: `package main

struct Elem {
    double x
    double alive
    double gen
    cold double tag
}

double sumElem(Elem e) {
    return e.x + e.alive + e.gen + e.tag
}

int main() {
    tiled [4]Elem c = tiled [4]Elem{}
    c[1] = Elem{10.0, 2.0, 3.0, 40.0}
    if c[1].x < 9.5 || c[1].x > 10.5 || c[1].alive < 1.5 || c[1].alive > 2.5 || c[1].gen < 2.5 || c[1].gen > 3.5 || c[1].tag < 39.5 || c[1].tag > 40.5 {
        return 1
    }
    c[1].x = 20.0
    c[1].alive = 5.0
    c[1].gen = 6.0
    c[1].tag = 50.0
    if c[1].x < 19.5 || c[1].x > 20.5 || c[1].alive < 4.5 || c[1].alive > 5.5 || c[1].gen < 5.5 || c[1].gen > 6.5 || c[1].tag < 49.5 || c[1].tag > 50.5 {
        return 2
    }
    c[1].x += 7.0
    c[1].alive += 1.0
    c[1].gen += 2.0
    c[1].tag += 10.0
    if c[1].x < 26.5 || c[1].x > 27.5 || c[1].alive < 5.5 || c[1].alive > 6.5 || c[1].gen < 7.5 || c[1].gen > 8.5 || c[1].tag < 59.5 || c[1].tag > 60.5 {
        return 3
    }
    double total = sumElem(c[1])
    if total < 100.5 || total > 101.5 {
        return 4
    }
    return 0
}
`,
		},
		{
			name: "tiled_vec",
			src: `package main

struct Elem {
    double x
    double alive
    double gen
    cold double tag
}

double sumElem(Elem e) {
    return e.x + e.alive + e.gen + e.tag
}

int main() {
    tiled vec[Elem] c = tiled vec[Elem]{}
    _ = c.push(Elem{1.0, 1.0, 1.0, 1.0})
    _ = c.push(Elem{10.0, 2.0, 3.0, 40.0})
    if c[1].x < 9.5 || c[1].x > 10.5 || c[1].alive < 1.5 || c[1].alive > 2.5 || c[1].gen < 2.5 || c[1].gen > 3.5 || c[1].tag < 39.5 || c[1].tag > 40.5 {
        return 1
    }
    c[1].x = 20.0
    c[1].alive = 5.0
    c[1].gen = 6.0
    c[1].tag = 50.0
    if c[1].x < 19.5 || c[1].x > 20.5 || c[1].alive < 4.5 || c[1].alive > 5.5 || c[1].gen < 5.5 || c[1].gen > 6.5 || c[1].tag < 49.5 || c[1].tag > 50.5 {
        return 2
    }
    c[1].x += 7.0
    c[1].alive += 1.0
    c[1].gen += 2.0
    c[1].tag += 10.0
    if c[1].x < 26.5 || c[1].x > 27.5 || c[1].alive < 5.5 || c[1].alive > 6.5 || c[1].gen < 7.5 || c[1].gen > 8.5 || c[1].tag < 59.5 || c[1].tag > 60.5 {
        return 3
    }
    double total = sumElem(c[1])
    if total < 100.5 || total > 101.5 {
        return 4
    }
    return 0
}
`,
		},
		{
			name: "tiled_slot",
			src: `package main

struct Elem {
    double x
    double alive
    double gen
    cold double tag
}

double sumElem(Elem e) {
    return e.x + e.alive + e.gen + e.tag
}

int main() {
    tiled slot[Elem] c = tiled slot[Elem]{}
    slot.Handle h = c.insert(Elem{10.0, 2.0, 3.0, 40.0})
    if c[h].x < 9.5 || c[h].x > 10.5 || c[h].alive < 1.5 || c[h].alive > 2.5 || c[h].gen < 2.5 || c[h].gen > 3.5 || c[h].tag < 39.5 || c[h].tag > 40.5 {
        return 1
    }
    c[h].x = 20.0
    c[h].alive = 5.0
    c[h].gen = 6.0
    c[h].tag = 50.0
    if c[h].x < 19.5 || c[h].x > 20.5 || c[h].alive < 4.5 || c[h].alive > 5.5 || c[h].gen < 5.5 || c[h].gen > 6.5 || c[h].tag < 49.5 || c[h].tag > 50.5 {
        return 2
    }
    c[h].x += 7.0
    c[h].alive += 1.0
    c[h].gen += 2.0
    c[h].tag += 10.0
    if c[h].x < 26.5 || c[h].x > 27.5 || c[h].alive < 5.5 || c[h].alive > 6.5 || c[h].gen < 7.5 || c[h].gen > 8.5 || c[h].tag < 59.5 || c[h].tag > 60.5 {
        return 3
    }
    double total = sumElem(c[h])
    if total < 100.5 || total > 101.5 {
        return 4
    }
    i32 seen = 0
    for k, e := range c {
        if !c.contains(k) || e.x < 26.5 || e.x > 27.5 || e.alive < 5.5 || e.alive > 6.5 || e.gen < 7.5 || e.gen > 8.5 || e.tag < 59.5 || e.tag > 60.5 {
            return 5
        }
        seen = 1
    }
    if seen != 1 {
        return 6
    }
    return 0
}
`,
		},
	}

	modes := []struct {
		name string
		opts []testkit.Opt
	}{
		{name: "normal", opts: []testkit.Opt{testkit.Karex()}},
		{name: "hardened", opts: []testkit.Opt{testkit.Karex(), testkit.Hardened()}},
	}

	for _, c := range containers {
		for _, m := range modes {
			t.Run(c.name+"/"+m.name, func(t *testing.T) {
				_, stderr, code, sig := testkit.CompileAndRunC(t, c.src, m.opts...)
				if sig || code != 0 {
					t.Fatalf("expected exit 0, got code=%d sig=%v stderr=%q", code, sig, stderr)
				}
			})
		}
	}
}

func TestContainerFieldWriteFaultsC17(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "vec_oob_field_write",
			src: `package main
struct Elem { i32 x }
int main() {
    vec[Elem] v = vec[Elem]{}
    _ = v.push(Elem{1})
    v[5].x = 2
    return 0
}`,
		},
		{
			name: "slot_stale_handle_field_write",
			src: `package main
struct Elem { i32 x }
int main() {
    slot[Elem] s = slot[Elem]{}
    slot.Handle h = s.insert(Elem{1})
    _ = s.remove(h)
    s[h].x = 2
    return 0
}`,
		},
		{
			name: "tiled_slot_stale_handle_field_write",
			src: `package main
struct Elem { i32 x; i32 alive; i32 gen; cold i32 tag }
int main() {
    tiled slot[Elem] s = tiled slot[Elem]{}
    slot.Handle h = s.insert(Elem{1, 2, 3, 4})
    _ = s.remove(h)
    s[h].x = 9
    return 0
}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, code, sig := testkit.CompileAndRunC(t, tc.src, testkit.Karex(), testkit.Hardened())
			if !sig && code == 0 {
				t.Fatalf("expected fault/non-zero exit for %s, got clean exit 0", tc.name)
			}
		})
	}
}

func TestNarrowedNullableValuePositionsC17(t *testing.T) {
	src := `package main

struct P {
    int x
}

int takeInt(int v) {
    return v
}

int useOpt(int? x) {
    if x != NIL && x >= -100 && x <= 100 {
        int y = x
        int z = x + 1
        int w = 1 + x
        int neg = -x
        if y + z + w + neg != 2 * x + 2 {
            return -999
        }
        return takeInt(x)
    }
    return 0
}

int main() {
    int? a = 41
    if useOpt(a) != 41 {
        return 1
    }
    if useOpt(NIL) != 0 {
        return 2
    }
    P? p = P{17}
    if p != NIL {
        if p.x != 17 {
            return 3
        }
    }
    bool? b = false
    if b != NIL {
        if !b {
            return 0
        }
    }
    return 4
}
`
	for _, tc := range []struct {
		name string
		opts []testkit.Opt
	}{
		{name: "normal"},
		{name: "hardened", opts: []testkit.Opt{testkit.Hardened()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr, code, sig := testkit.CompileAndRunC(t, src, tc.opts...)
			if sig || code != 0 {
				t.Fatalf("expected exit 0, got code=%d sig=%v stderr=%q", code, sig, stderr)
			}
		})
	}
}
