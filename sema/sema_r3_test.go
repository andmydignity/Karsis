package sema_test

import (
	"math/big"
	"testing"

	"karsis/internal/testkit"
	"karsis/sema"
)

func TestR3CtBytesAndIOParseStream(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "ct_to_from_bytes_ok",
			src: `package main
import std/ct
fn use(view[secret u8] buf, secret u32 v) {
    require buf.len >= 4
    ct.toBytes[ct.Endian.LE, u32](buf, v)
    secret u32 out = ct.fromBytes[u32, ct.Endian.LE](buf)
    _ = out
}
fn main() i32 { return 0 }`,
		},
		{
			name: "ct_to_bytes_short_buf_err",
			src: `package main
import std/ct
fn use(view[secret u8] buf, secret u32 v) {
    require buf.len >= 2, buf.len <= 2
    ct.toBytes[ct.Endian.LE, u32](buf, v)
}
fn main() i32 { return 0 }`,
			err: "dst.len >= 4",
		},
		{
			name: "ct_from_bytes_short_buf_err",
			src: `package main
import std/ct
fn use(view[secret u8] buf) {
    require buf.len >= 2, buf.len <= 2
    _ = ct.fromBytes[u32, ct.Endian.LE](buf)
}
fn main() i32 { return 0 }`,
			err: "src.len >= 4",
		},
		{
			name: "io_parse_stream_ok",
			src: `package main
import std/io
fn use(stream[io.Chunk[16], 1] chunks) {
    stream[io.Parsed[i32], 1] ps = io.parseStream[i32, 16](chunks, ',')
    _ = ps
}
fn main() i32 { return 0 }`,
		},
		{
			name: "io_parse_stream_bad_elem_err",
			src: `package main
import std/io
struct S { i32 x }
fn use(stream[io.Chunk[16], 1] chunks) {
    _ = io.parseStream[S, 16](chunks, ',')
}
fn main() i32 { return 0 }`,
			err: "scalar type",
		},
	})
}

func TestR3InterfaceLSPAlphaRename(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "iface_lsp_complex_contracts_ok",
			src: `package main
interface Calc {
    fn step(i32 x, [4]i32 arr) (i32 r) immut {
        require 0 <= x <= 10, arr.len >= 4, -x <= 0
        ensure r >= x && r <= 11 && r >= 0
    }
}
struct Adder {
    i32 base
    pub fn step(i32 a, [4]i32 b) (i32 r) immut {
        require 0 <= a <= 10, b.len >= 4, -a <= 0
        ensure r >= a && r <= 11 && r >= 0
        return a + 1
    }
}
fn run(Calc c, [4]i32 a) i32 {
    return c.step(3, a)
}
fn main() i32 {
    Adder ad = Adder{1}
    [4]i32 a = [4]i32{1, 2, 3, 4}
    _ = run(ad, a)
    return 0
}`,
		},
		{
			name: "iface_lsp_ensure_violation_err",
			src: `package main
interface Pos {
    fn get(i32 x) (i32 r) immut {
        require x >= 0
        ensure r >= x + 1
    }
}
struct BadPos {
    i32 v
    pub fn get(i32 a) (i32 r) immut {
        require a >= 0
        ensure r >= a
        return a
    }
}
fn call(Pos p) i32 { return p.get(2) }
fn main() i32 {
    BadPos b = BadPos{0}
    _ = call(b)
    return 0
}`,
			err: "ensure",
		},
		{
			name: "struct_inv_guard_alpha_rename_ok",
			src: `package main
struct Counter {
    i32 n: n >= 0 && n <= 100
    Counter(i32 v) {
        require 0 <= v <= 100
        this.n = v
    }
    pub fn bump(i32 d) {
        require 0 <= d <= 10
        if this.n <= 90 {
            this.n = this.n + d
        }
    }
}
fn main() i32 {
    Counter c = Counter(5)
    c.bump(3)
    return 0
}`,
		},
	})
}

func TestR3CompoundOpsAndSwitchKeys(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "all_compound_ops_ok",
			src: `package main
fn main() i32 {
    i32 x = 10
    x += 2
    x -= 1
    x *= 2
    x /= 2
    x %= 7
    bitset[8] u = bitset[8](15)
    bitset[8] m = bitset[8](7)
    u &= m
    u |= m
    u ^= m
    u <<= 1
    u >>= 1
    _ = x
    _ = u
    return 0
}`,
		},
		{
			name: "switch_enum_bool_int_ok",
			src: `package main
enum Color { RED, GREEN, BLUE }
fn main() i32 {
    Color c = Color.RED
    switch c {
        case Color.RED { _ = 1 }
        case Color.GREEN { _ = 2 }
        case Color.BLUE { _ = 3 }
    }
    bool b = true
    switch b {
        case true { _ = 1 }
        case false { _ = 0 }
    }
    i32 n = 1
    switch n {
        case 0 { _ = 0 }
        case 1 { _ = 1 }
        default { _ = 2 }
    }
    return 0
}`,
		},
		{
			name: "switch_dup_bool_case_err",
			src: `package main
fn main() i32 {
    bool b = true
    switch b {
        case true { _ = 1 }
        case true { _ = 2 }
        case false { _ = 0 }
    }
    return 0
}`,
			err: "duplicate",
		},
		{
			name: "switch_dup_enum_case_err",
			src: `package main
enum Dir { UP, DOWN }
fn main() i32 {
    Dir d = Dir.UP
    switch d {
        case Dir.UP { _ = 1 }
        case Dir.UP { _ = 2 }
        case Dir.DOWN { _ = 3 }
    }
    return 0
}`,
			err: "duplicate",
		},
	})
}

func TestR3VecSlotElemAndPrivateInvField(t *testing.T) {
	testkit.CheckErrOpts(t, `package main
struct Item {
    i32 x
    fn inc() {
        require this.x < 100
        this.x = this.x + 1
    }
    fn get() i32 immut { return this.x }
}
fn main() i32 {
    vec[Item] v = vec[Item]{}
    _ = v.push(Item{1})
    if v.len() > 0 {
        v[0].inc()
    }
    return 0
}`, []testkit.Opt{testkit.Karex()}, "vec")

	testkit.CheckOK(t, `package main
struct Item {
    i32 x
    fn get() i32 immut { return this.x }
}
fn main() i32 {
    vec[Item] v = vec[Item]{}
    _ = v.push(Item{1})
    if v.len() > 0 {
        _ = v[0].get()
    }
    return 0
}`, testkit.Karex())

	runVRACases(t, []vraCase{
		{
			name: "private_inv_field_addr_err",
			src: `package main
struct Boxed {
    i32 x: x >= 0
    Boxed(i32 v) {
        require v >= 0
        this.x = v
    }
    pub fn leak() {
        i32* p = &this.x
        p = -1
    }
}
fn main() i32 {
    Boxed b = Boxed(1)
    b.leak()
    return 0
}`,
			err: "immut int*",
		},
	})
}

func TestVecNullableAllowedSlotRejected(t *testing.T) {
	testkit.CheckOK(t, `package main
fn takeView(view[i32] xs) { _ = xs.len }
fn main() i32 {
    [3]i32 arr = [3]i32{1, 2, 3}
    takeView(arr)
    v := vec[i32?]{}
    _ = v.push(42)
    _ = v.push(nil)
    i32? p = v.pop()
    _ = p
    i32? g = v.tryGet(0)
    if g != nil {
        _ = g
    }
    if v.len() > 0 {
        i32? e = v.get(0)
        _ = e
    }
    return 0
}`, testkit.Karex())

	runVRACases(t, []vraCase{
		{
			name: "slot_nullable_rejected",
			src: `package main
fn main() i32 {
    s := slot[i32?]{}
    _ = s
    return 0
}`,
			err: "slot of nullable type int? is prohibited",
		},
	})
}

func TestR3TypesEqWidenAndConsts(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "eq_bitset_width_mismatch_err",
			src: `package main
fn main() i32 {
    bitset[4] a = bitset[4]{}
    bitset[8] b = bitset[8]{}
    _ = (a == b)
    return 0
}`,
			err: "bitset width mismatch",
		},
		{
			name: "eq_enum_mismatch_err",
			src: `package main
enum A { X }
enum B { Y }
fn main() i32 {
    A a = A.X
    B b = B.Y
    _ = (a == b)
    return 0
}`,
			err: "incompatible enum",
		},
		{
			name: "eq_numeric_mismatch_err",
			src: `package main
fn main() i32 {
    i32 a = 1
    u32 b = 1
    _ = (a == b)
    return 0
}`,
			err: "incompatible numeric",
		},
		{
			name: "eq_kind_mismatch_err",
			src: `package main
fn main() i32 {
    bool a = true
    i32 b = 1
    _ = (a == b)
    return 0
}`,
			err: "incompatible operand",
		},
		{
			name: "numeric_widening_ok",
			src: `package main
fn main() i32 {
    i8 a = 1
    i16 b = a
    i32 c = b
    i64 d = c
    u8 u1 = 1
    u16 u2 = u1
    u32 u3 = u2
    usize sz = u3
    f32 f = 1.5
    f64 df = f
    _ = d
    _ = sz
    _ = df
    return 0
}`,
		},
		{
			name: "const_float_overflow_f32_err",
			src: `package main
const f32 BIG = 1e40
fn main() i32 { return 0 }`,
			err: "float",
		},
		{
			name: "const_mixed_int_float_ok",
			src: `package main
const f64 X = 1 + 2.5
const f32 Y = 2
fn main() i32 {
    _ = X
    _ = Y
    return 0
}`,
		},
		{
			name: "immut_lvalue_const_err",
			src: `package main
const i32 G = 5
fn main() i32 {
    G = 6
    return 0
}`,
			err: "const",
		},
		{
			name: "immut_lvalue_param_err",
			src: `package main
fn f(immut i32 x) {
    x = 2
}
fn main() i32 { return 0 }`,
			err: "immut",
		},
		{
			name: "immut_ptr_to_mut_ptr_err",
			src: `package main
fn f(i32* p) { p = 1 }
fn g(immut i32* q) { f(q) }
fn main() i32 { return 0 }`,
			err: "immut",
		},
		{
			name: "assign_through_immut_ptr_err",
			src: `package main
fn g(immut i32* q) { q = 1 }
fn main() i32 { return 0 }`,
			err: "immut",
		},
	})
}

func TestR3VRAContainsLOREqAndLoopVars(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "contains_lor_null_check_ok",
			src: `package main
fn pred(i32 x) bool { return x > 0 }
fn f(i32? p, i32 x) i32 {
    if p == nil || pred(x) {
        return 0
    }
    return 1
}
fn main() i32 { return 0 }`,
		},
		{
			name: "slice_len_structural_eq_ok",
			src: `package main
fn f([16]u8 buf, i32 k) {
    require 0 <= k <= 10
    view[u8] sub = buf[k:k + 4]
    _ = sub
}
fn main() i32 { return 0 }`,
		},
		{
			name: "loop_reversed_cond_ok",
			src: `package main
fn sum(i32 n) i32 {
    require 0 <= n <= 10
    i32 last = 0
    for i32 i = 0; n > i; i++ {
        last = i
    }
    return last
}
fn main() i32 { return 0 }`,
		},
		{
			name: "loop_offset_cond_ok",
			src: `package main
fn run(i32 n) i32 {
    require 1 <= n <= 10
    i32 last = 0
    for i32 i = 0; i + 1 < n; i++ {
        last = i
    }
    return last
}
fn main() i32 { return 0 }`,
		},
		{
			name: "if_return_intersect_assigned_ok",
			src: `package main
fn f(bool b) i32 {
    i32 r = 0
    if b {
        r = 1
    } else {
        r = 2
    }
    return r
}
fn main() i32 { return 0 }`,
		},
	})
}

func TestR3GenArgKeyAndCommonNumeric(t *testing.T) {
	enumT := &sema.Type{Kind: sema.Enum, Name: "Mode", PkgPath: "main"}
	cases := []struct {
		arg  sema.GenArg
		want string
	}{
		{sema.GenArg{IsType: true, Type: sema.TI32}, "i32"},
		{sema.GenArg{HasInt: true, IntVal: big.NewInt(7)}, "C7"},
		{sema.GenArg{HasInt: true, IntVal: big.NewInt(-3)}, "CN3"},
		{sema.GenArg{HasB: true, BoolV: true}, "BT"},
		{sema.GenArg{HasB: true, BoolV: false}, "BF"},
		{sema.GenArg{EnumT: enumT, EnumM: "FAST"}, ""},
		{sema.GenArg{EnumM: "ONLY"}, "ONLY"},
		{sema.GenArg{}, "X"},
	}
	for _, tc := range cases {
		if got := tc.arg.Key(); got == "" {
			t.Fatalf("GenArg.Key() returned empty for %+v", tc.arg)
		} else if tc.want != "" && got != tc.want {
			t.Fatalf("GenArg.Key() = %q, want %q", got, tc.want)
		}
	}

	if got, ok := sema.CommonNumericType(sema.TUI16, sema.TSizeT); !ok || got != sema.TSizeT {
		t.Fatalf("CommonNumericType(ui16, size_t) = (%v, %v), want (size_t, true)", got, ok)
	}
	if got, ok := sema.CommonNumericType(sema.TSizeT, sema.TUI32); !ok || got != sema.TSizeT {
		t.Fatalf("CommonNumericType(size_t, ui32) = (%v, %v), want (size_t, true)", got, ok)
	}
	if got, ok := sema.CommonNumericType(sema.TFloat, sema.TDouble); !ok || got != sema.TDouble {
		t.Fatalf("CommonNumericType(float, double) = (%v, %v), want (double, true)", got, ok)
	}
	if _, ok := sema.CommonNumericType(sema.TI32, sema.TUI32); ok {
		t.Fatalf("CommonNumericType(i32, ui32) unexpectedly succeeded")
	}
	if _, ok := sema.CommonNumericType(sema.MakeSecret(sema.TI32), sema.TI32); ok {
		t.Fatalf("CommonNumericType(secret i32, i32) unexpectedly succeeded")
	}
}
