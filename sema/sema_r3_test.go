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
import "ct"
void use(view[secret ui8] buf, secret ui32 v) {
    require: buf.len >= 4
    ct.toBytes[ct.Endian.LE, ui32](buf, v)
    secret ui32 out = ct.fromBytes[ui32, ct.Endian.LE](buf)
    _ = out
}
int main() { return 0 }`,
		},
		{
			name: "ct_to_bytes_short_buf_err",
			src: `package main
import "ct"
void use(view[secret ui8] buf, secret ui32 v) {
    require: buf.len >= 2, buf.len <= 2
    ct.toBytes[ct.Endian.LE, ui32](buf, v)
}
int main() { return 0 }`,
			err: "dst.len >= 4",
		},
		{
			name: "ct_from_bytes_short_buf_err",
			src: `package main
import "ct"
void use(view[secret ui8] buf) {
    require: buf.len >= 2, buf.len <= 2
    _ = ct.fromBytes[ui32, ct.Endian.LE](buf)
}
int main() { return 0 }`,
			err: "src.len >= 4",
		},
		{
			name: "io_parse_stream_ok",
			src: `package main
import "io"
void use(stream[io.Chunk[16], 1] chunks) {
    stream[io.Parsed[i32], 1] ps = io.parseStream[i32, 16](chunks, ',')
    _ = ps
}
int main() { return 0 }`,
		},
		{
			name: "io_parse_stream_bad_elem_err",
			src: `package main
import "io"
struct S { i32 x }
void use(stream[io.Chunk[16], 1] chunks) {
    _ = io.parseStream[S, 16](chunks, ',')
}
int main() { return 0 }`,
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
    (i32 r) step(i32 x, [4]i32 arr) immut {
        require: 0 <= x <= 10, arr.len >= 4, -x <= 0
        ensure: r >= x && r <= 11 && r >= 0
    }
}
struct Adder {
    i32 base
public:
    (i32 r) step(i32 a, [4]i32 b) immut {
        require: 0 <= a <= 10, b.len >= 4, -a <= 0
        ensure: r >= a && r <= 11 && r >= 0
        return a + 1
    }
}
i32 run(Calc c, [4]i32 a) {
    return c.step(3, a)
}
int main() {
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
    (i32 r) get(i32 x) immut {
        require: x >= 0
        ensure: r >= x + 1
    }
}
struct BadPos {
    i32 v
public:
    (i32 r) get(i32 a) immut {
        require: a >= 0
        ensure: r >= a
        return a
    }
}
i32 call(Pos p) { return p.get(2) }
int main() {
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
private:
    i32 n: n >= 0 && n <= 100
public:
    Counter(i32 v) {
        require: 0 <= v <= 100
        this.n = v
    }
    void bump(i32 d) {
        require: 0 <= d <= 10
        if this.n <= 90 {
            this.n = this.n + d
        }
    }
}
int main() {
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
int main() {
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
int main() {
    Color c = Color.RED
    switch c {
        case Color.RED: _ = 1
        case Color.GREEN: _ = 2
        case Color.BLUE: _ = 3
    }
    bool b = true
    switch b {
        case true: _ = 1
        case false: _ = 0
    }
    i32 n = 1
    switch n {
        case 0: _ = 0
        case 1: _ = 1
        default: _ = 2
    }
    return 0
}`,
		},
		{
			name: "switch_dup_bool_case_err",
			src: `package main
int main() {
    bool b = true
    switch b {
        case true: _ = 1
        case true: _ = 2
        case false: _ = 0
    }
    return 0
}`,
			err: "duplicate",
		},
		{
			name: "switch_dup_enum_case_err",
			src: `package main
enum Dir { UP, DOWN }
int main() {
    Dir d = Dir.UP
    switch d {
        case Dir.UP: _ = 1
        case Dir.UP: _ = 2
        case Dir.DOWN: _ = 3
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
    void inc() {
        require: this.x < 100
        this.x = this.x + 1
    }
    i32 get() immut { return this.x }
}
int main() {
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
    i32 get() immut { return this.x }
}
int main() {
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
private:
    i32 x: x >= 0
public:
    Boxed(i32 v) {
        require: v >= 0
        this.x = v
    }
    void leak() {
        i32* p = &this.x
        p = -1
    }
}
int main() {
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
void takeView(view[i32] xs) { _ = xs.len }
int main() {
    [3]i32 arr = [3]i32{1, 2, 3}
    takeView(arr)
    v := vec[i32?]{}
    _ = v.push(42)
    _ = v.push(NIL)
    i32? p = v.pop()
    _ = p
    i32? g = v.tryGet(0)
    if g != NIL {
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
int main() {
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
int main() {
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
int main() {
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
int main() {
    i32 a = 1
    ui32 b = 1
    _ = (a == b)
    return 0
}`,
			err: "incompatible numeric",
		},
		{
			name: "eq_kind_mismatch_err",
			src: `package main
int main() {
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
int main() {
    i8 a = 1
    i16 b = a
    i32 c = b
    i64 d = c
    ui8 u1 = 1
    ui16 u2 = u1
    ui32 u3 = u2
    size_t sz = u3
    float f = 1.5
    double df = f
    _ = d
    _ = sz
    _ = df
    return 0
}`,
		},
		{
			name: "const_float_overflow_f32_err",
			src: `package main
const float BIG = 1e40
int main() { return 0 }`,
			err: "float",
		},
		{
			name: "const_mixed_int_float_ok",
			src: `package main
const double X = 1 + 2.5
const float Y = 2
int main() {
    _ = X
    _ = Y
    return 0
}`,
		},
		{
			name: "immut_lvalue_const_err",
			src: `package main
const i32 G = 5
int main() {
    G = 6
    return 0
}`,
			err: "const",
		},
		{
			name: "immut_lvalue_param_err",
			src: `package main
void f(immut i32 x) {
    x = 2
}
int main() { return 0 }`,
			err: "immut",
		},
		{
			name: "immut_ptr_to_mut_ptr_err",
			src: `package main
void f(i32* p) { p = 1 }
void g(immut i32* q) { f(q) }
int main() { return 0 }`,
			err: "immut",
		},
		{
			name: "assign_through_immut_ptr_err",
			src: `package main
void g(immut i32* q) { q = 1 }
int main() { return 0 }`,
			err: "immut",
		},
	})
}

func TestR3VRAContainsLOREqAndLoopVars(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "contains_lor_null_check_ok",
			src: `package main
bool pred(i32 x) { return x > 0 }
i32 f(i32? p, i32 x) {
    if p == NIL || pred(x) {
        return 0
    }
    return 1
}
int main() { return 0 }`,
		},
		{
			name: "slice_len_structural_eq_ok",
			src: `package main
void f([16]ui8 buf, i32 k) {
    require: 0 <= k <= 10
    view[ui8] sub = buf[k:k + 4]
    _ = sub
}
int main() { return 0 }`,
		},
		{
			name: "loop_reversed_cond_ok",
			src: `package main
i32 sum(i32 n) {
    require: 0 <= n <= 10
    i32 last = 0
    for i32 i = 0; n > i; i++ {
        last = i
    }
    return last
}
int main() { return 0 }`,
		},
		{
			name: "loop_offset_cond_ok",
			src: `package main
i32 run(i32 n) {
    require: 1 <= n <= 10
    i32 last = 0
    for i32 i = 0; i + 1 < n; i++ {
        last = i
    }
    return last
}
int main() { return 0 }`,
		},
		{
			name: "if_return_intersect_assigned_ok",
			src: `package main
i32 f(bool b) {
    i32 r = 0
    if b {
        r = 1
    } else {
        r = 2
    }
    return r
}
int main() { return 0 }`,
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
