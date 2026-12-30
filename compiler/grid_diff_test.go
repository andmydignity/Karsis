package compiler_test

import (
	"os/exec"
	"testing"

	"karsis/internal/testkit"
)

func TestDifferentialContainerOperationGrid(t *testing.T) {
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc not available")
	}
	runner, runnerArgs, ok := findTSRunner()
	if !ok {
		t.Skip("no JS/TS runner (bun/deno/node) available")
	}

	cases := []struct {
		name string
		src  string
	}{
		{
			name: "plain_array",
			src: `package main
import std/io
struct Elem {
    f64 x
    f64 alive
    f64 gen
    cold f64 tag
}
fn sumElem(Elem e) f64 { return e.x + e.alive + e.gen + e.tag }
fn main() i32 {
    [4]Elem c = [4]Elem{Elem{10.0, 2.0, 3.0, 40.0}, Elem{1.0, 1.0, 1.0, 1.0}, Elem{0.0, 0.0, 0.0, 0.0}, Elem{0.0, 0.0, 0.0, 0.0}}
    c[0].x = 20.0
    c[0].alive = 5.0
    c[0].gen = 6.0
    c[0].tag = 50.0
    c[0].x += 7.0
    c[0].alive += 1.0
    c[0].gen += 2.0
    c[0].tag += 10.0
    f64 total = sumElem(c[0])
    if total > 100.5 && total < 101.5 { _ = io.print("OK") } else { _ = io.print("BAD") }
    return 0
}
`,
		},
		{
			name: "tiled_array",
			src: `package main
import std/io
struct Elem {
    f64 x
    f64 alive
    f64 gen
    cold f64 tag
}
fn sumElem(Elem e) f64 { return e.x + e.alive + e.gen + e.tag }
fn main() i32 {
    tiled [4]Elem c = tiled [4]Elem{Elem{10.0, 2.0, 3.0, 40.0}, Elem{1.0, 1.0, 1.0, 1.0}, Elem{0.0, 0.0, 0.0, 0.0}, Elem{0.0, 0.0, 0.0, 0.0}}
    c[0].x = 20.0
    c[0].alive = 5.0
    c[0].gen = 6.0
    c[0].tag = 50.0
    c[0].x += 7.0
    c[0].alive += 1.0
    c[0].gen += 2.0
    c[0].tag += 10.0
    f64 total = sumElem(c[0])
    if total > 100.5 && total < 101.5 { _ = io.print("OK") } else { _ = io.print("BAD") }
    return 0
}
`,
		},
		{
			name: "plain_vec",
			src: `package main
import std/io
struct Elem {
    f64 x
    f64 alive
    f64 gen
    cold f64 tag
}
fn sumElem(Elem e) f64 { return e.x + e.alive + e.gen + e.tag }
fn main() i32 {
    vec[Elem] c = vec[Elem]{}
    _ = c.push(Elem{10.0, 2.0, 3.0, 40.0})
    c[0].x = 20.0
    c[0].alive = 5.0
    c[0].gen = 6.0
    c[0].tag = 50.0
    c[0].x += 7.0
    c[0].alive += 1.0
    c[0].gen += 2.0
    c[0].tag += 10.0
    f64 total = sumElem(c[0])
    if total > 100.5 && total < 101.5 { _ = io.print("OK") } else { _ = io.print("BAD") }
    return 0
}
`,
		},
		{
			name: "tiled_vec",
			src: `package main
import std/io
struct Elem {
    f64 x
    f64 alive
    f64 gen
    cold f64 tag
}
fn sumElem(Elem e) f64 { return e.x + e.alive + e.gen + e.tag }
fn main() i32 {
    tiled vec[Elem] c = tiled vec[Elem]{}
    _ = c.push(Elem{10.0, 2.0, 3.0, 40.0})
    c[0].x = 20.0
    c[0].alive = 5.0
    c[0].gen = 6.0
    c[0].tag = 50.0
    c[0].x += 7.0
    c[0].alive += 1.0
    c[0].gen += 2.0
    c[0].tag += 10.0
    f64 total = sumElem(c[0])
    if total > 100.5 && total < 101.5 { _ = io.print("OK") } else { _ = io.print("BAD") }
    return 0
}
`,
		},
		{
			name: "plain_slot_and_handle_eq",
			src: `package main
import std/io
struct Elem {
    f64 x
    f64 alive
    f64 gen
    cold f64 tag
}
fn sumElem(Elem e) f64 { return e.x + e.alive + e.gen + e.tag }
fn main() i32 {
    slot[Elem] c = slot[Elem]{}
    slot.Handle h = c.insert(Elem{10.0, 2.0, 3.0, 40.0})
    slot.Handle h2 = c.insert(Elem{1.0, 1.0, 1.0, 1.0})
    if h == h && h != h2 { _ = io.print("EQ:") } else { _ = io.print("BAD:") }
    c[h].x = 20.0
    c[h].alive = 5.0
    c[h].gen = 6.0
    c[h].tag = 50.0
    c[h].x += 7.0
    c[h].alive += 1.0
    c[h].gen += 2.0
    c[h].tag += 10.0
    f64 total = sumElem(c[h])
    if total > 100.5 && total < 101.5 { _ = io.print("OK") } else { _ = io.print("BAD") }
    return 0
}
`,
		},
		{
			name: "tiled_slot_and_handle_eq",
			src: `package main
import std/io
struct Elem {
    f64 x
    f64 alive
    f64 gen
    cold f64 tag
}
fn sumElem(Elem e) f64 { return e.x + e.alive + e.gen + e.tag }
fn main() i32 {
    tiled slot[Elem] c = tiled slot[Elem]{}
    slot.Handle h = c.insert(Elem{10.0, 2.0, 3.0, 40.0})
    slot.Handle h2 = c.insert(Elem{1.0, 1.0, 1.0, 1.0})
    if h == h && h != h2 { _ = io.print("EQ:") } else { _ = io.print("BAD:") }
    c[h].x = 20.0
    c[h].alive = 5.0
    c[h].gen = 6.0
    c[h].tag = 50.0
    c[h].x += 7.0
    c[h].alive += 1.0
    c[h].gen += 2.0
    c[h].tag += 10.0
    f64 total = sumElem(c[h])
    if total > 100.5 && total < 101.5 { _ = io.print("OK") } else { _ = io.print("BAD") }
    return 0
}
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cOut, cCode := runC23Program(t, tc.src, testkit.Karex())
			tsOut, tsCode := runTSProgram(t, tc.src, runner, runnerArgs, testkit.Karex())
			if cCode != 0 || tsCode != 0 || cOut != tsOut {
				t.Fatalf("grid mismatch for %s:\n  c17: code=%d stdout=%q\n  ts : code=%d stdout=%q", tc.name, cCode, cOut, tsCode, tsOut)
			}
		})
	}
}
