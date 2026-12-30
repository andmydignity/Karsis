package sema

import (
	"strings"
	"testing"
)

func checkSrc(t *testing.T, src string) (*CheckedProgram, []Error) {
	t.Helper()
	return semaCovCheck(t, src, Options{VRACheck: true})
}

func TestMathClampToI32(t *testing.T) {
	okSrc := `package main
import std/math

fn toByte(f32 x) u8 {
    i32 c = math.clampToI32(x, 0, 255)
    return u8(c)
}

fn main() {
    _ = toByte(12.7f)
}
`
	if _, ds := checkSrc(t, okSrc); len(ds) != 0 {
		t.Fatalf("expected clean check, got: %v", ds)
	}

	badRange := `package main
import std/math

fn main() {
    _ = math.clampToI32(1.0f, 10, 5)
}
`
	if _, ds := checkSrc(t, badRange); len(ds) == 0 || !strings.Contains(ds[0].Msg, "lo <= hi") {
		t.Fatalf("expected lo <= hi error, got: %v", ds)
	}

	badType := `package main
import std/math

fn main() {
    _ = math.clampToI32(i32(5), 0, 10)
}
`
	if _, ds := checkSrc(t, badType); len(ds) == 0 || !strings.Contains(ds[0].Msg, "floating-point") {
		t.Fatalf("expected floating-point type error, got: %v", ds)
	}
}

func TestStructFieldVRANarrowing(t *testing.T) {
	okSrc := `package main

struct Player {
    pub i32 hp
}

struct Engine {
    pub i32 w
    pub i32 h
    pub Player player

    pub fn getW() i32 immut {
        return this.w
    }

    pub fn reset() {
        this.w = 0
        this.player.hp = 0
    }
}

fn mutate(Engine* e) {
    e.w = -1
}

fn useEngine(immut Engine* eng, immut view[i32] buf) i32 {
    i32 acc = 0
    if eng.w > 0 && eng.h > 0 && eng.player.hp > 0 {
        // Division & immut call preserve narrowed field facts
        acc += 100 / eng.w
        acc += 100 / eng.h
        acc += 100 / eng.player.hp
        _ = eng.getW()
        acc += 100 / eng.w
    }
    if eng.w >= 0 && usize(eng.w) < buf.len {
        acc = buf[eng.w]
    }
    return acc
}

fn main() {
    Engine e = Engine{10, 20, Player{5}}
    [4]i32 buf = [4]i32{1, 2, 3, 4}
    _ = useEngine(&e, buf)
}
`
	if _, ds := checkSrc(t, okSrc); len(ds) != 0 {
		t.Fatalf("expected clean check for field narrowing, got: %v", ds)
	}

	// Soundness: direct assignment invalidates narrowed field
	badAssign := `package main
struct Ctx { pub i32 w }
fn f(Ctx* c, i32 next) i32 {
    if c.w > 0 {
        c.w = next
        return 100 / c.w
    }
    return 0
}
fn main() {
    Ctx c = Ctx{4}
    _ = f(&c, 0)
}
`
	if _, ds := checkSrc(t, badAssign); len(ds) == 0 {
		t.Fatalf("expected VRA division error after field reassignment")
	}

	// Soundness: mutating parent struct invalidates nested narrowed field
	badParentAssign := `package main
struct Player { pub i32 hp }
struct Engine { pub Player player }
fn f(Engine* e, Player np) i32 {
    if e.player.hp > 0 {
        e.player = np
        return 100 / e.player.hp
    }
    return 0
}
fn main() {
    Engine e = Engine{Player{5}}
    _ = f(&e, Player{0})
}
`
	if _, ds := checkSrc(t, badParentAssign); len(ds) == 0 {
		t.Fatalf("expected VRA division error after parent struct reassignment")
	}

	// Soundness: mutating call invalidates narrowed field
	badCall := `package main
struct Ctx { pub i32 w }
fn clobber(Ctx* c) { c.w = 0 }
fn f(Ctx* c) i32 {
    if c.w > 0 {
        clobber(c)
        return 100 / c.w
    }
    return 0
}
fn main() {
    Ctx c = Ctx{4}
    _ = f(&c)
}
`
	if _, ds := checkSrc(t, badCall); len(ds) == 0 {
		t.Fatalf("expected VRA division error after mutating call")
	}

	// Soundness: non-immut method call invalidates narrowed field
	badMethod := `package main
struct Ctx {
    pub i32 w
    pub fn reset() { this.w = 0 }
}
fn f(Ctx* c) i32 {
    if c.w > 0 {
        c.reset()
        return 100 / c.w
    }
    return 0
}
fn main() {
    Ctx c = Ctx{4}
    _ = f(&c)
}
`
	if _, ds := checkSrc(t, badMethod); len(ds) == 0 {
		t.Fatalf("expected VRA division error after non-immut method call")
	}
}
