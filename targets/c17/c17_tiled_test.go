package c17_test

import (
	"strings"
	"testing"

	"karsis/internal/testkit"
)

func TestTiledArrayAndColdFieldsC17(t *testing.T) {
	src := `package main
import std/os

struct Particle {
    f32 x
    f32 y
    i32 id
    cold i32 tag
}

fn main() {
    tiled [16]Particle ps = tiled [16]Particle{}
    for i := 0; i < 16; i++ {
        ps[i].x = f32(i) * 2.0
        ps[i].y = f32(i) + 1.0
        ps[i].id = i
        ps[i].tag = i * 10
    }
    // Whole-element gather & scatter
    Particle p5 = ps[5]
    if p5.id != 5 || p5.tag != 50 {
        os.exit(1)
    }
    ps[0] = Particle{9.0, 8.0, 77, 999}
    if ps[0].id != 77 || ps[0].tag != 999 {
        os.exit(2)
    }
    i32 sumTags = 0
    for i := 1; i < 16; i++ {
        i32 tg = ps[i].tag
        if sumTags >= 0 && sumTags < 100000 && tg >= 0 && tg <= 1000 {
            sumTags = sumTags + tg
        }
    }
    // 10 + 20 + ... + 150 = 1200
    if sumTags != 1200 {
        os.exit(3)
    }
    return
}
`
	res := testkit.CheckOK(t, src)
	byPath := make(map[string]string)
	for _, f := range res.Artifacts.Files {
		byPath[f.RelPath] = f.Content
	}
	mainC := artifactContent(t, byPath, "main.c")
	for _, want := range []string{"_CHUNK", "_COLD", ".hot[", ".cold[", ">> 3", "& 7u"} {
		if !strings.Contains(mainC, want) {
			t.Fatalf("expected %q in generated tiled C output:\n%s", want, mainC)
		}
	}
	_, stderr, code, sig := testkit.CompileAndRunC(t, src)
	if sig || code != 0 {
		t.Fatalf("expected exit 0, got code=%d sig=%v stderr=%q", code, sig, stderr)
	}
}

func TestTiledVecAndSlotC17(t *testing.T) {
	src := `package main
import std/os

struct Entity {
    i32 hp
    i32 x
    cold i32 debugId
}

fn main() {
    tiled vec[Entity] v = tiled vec[Entity]{}
    _ = v.push(Entity{100, 1, 42})
    _ = v.push(Entity{50, 2, 99})
    v[0].hp = 80
    if v[0].hp != 80 || v[0].debugId != 42 {
        os.exit(1)
    }
    Entity? popped = v.pop()
    if popped == nil || popped.debugId != 99 {
        os.exit(2)
    }

    tiled slot[Entity] s = tiled slot[Entity]{}
    slot.Handle h = s.insert(Entity{10, 20, 7})
    if !s.contains(h) {
        os.exit(3)
    }
    Entity e = s.get(h)
    if e.x != 20 || e.debugId != 7 {
        os.exit(4)
    }
    s.set(h, Entity{30, 40, 8})
    if s.get(h).debugId != 8 {
        os.exit(5)
    }
    return
}
`
	_, stderr, code, sig := testkit.CompileAndRunC(t, src, testkit.Karex())
	if sig || code != 0 {
		t.Fatalf("expected exit 0, got code=%d sig=%v stderr=%q", code, sig, stderr)
	}
}

func TestTiledSemaRejections(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "primitive_elem",
			src:  "package main\nfn main() { tiled [8]i32 a = tiled [8]i32{}; return }",
			want: "flat struct",
		},
		{
			name: "secret_field",
			src:  "package main\nstruct S { secret u32 k }\nfn main() { tiled [8]S a = tiled [8]S{}; return }",
			want: "secret fields",
		},
		{
			name: "addr_of_elem",
			src:  "package main\nstruct P { i32 x }\nfn main() { tiled [8]P a = tiled [8]P{}; _ = &a[0]; return }",
			want: "cannot take address of element",
		},
		{
			name: "addr_of_field",
			src:  "package main\nstruct P { i32 x }\nfn main() { tiled [8]P a = tiled [8]P{}; _ = &a[0].x; return }",
			want: "cannot take address of field of tiled element",
		},
		{
			name: "no_view_coercion",
			src:  "package main\nstruct P { i32 x }\nfn f(view[P] v) {}\nfn main() { tiled [8]P a = tiled [8]P{}; f(a); return }",
			want: "cannot pass",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testkit.CheckErr(t, tc.src, tc.want)
		})
	}
}
