package sema_test

import (
	"testing"

	"karsis/internal/testkit"
	"karsis/sema"
)

// ---------------------------------------------------------------------------
// 1. Stdlib handle methods: "conv", "io", "net", "fs", "time", "metal"
// ---------------------------------------------------------------------------

func TestR2StdlibConvStrBuf(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "strbuf_all_methods_ok",
			src: `package main
import std/conv
fn main() i32 {
    conv.StrBuf[64] b = conv.StrBuf[64]()
    b.reset()
    b.str("hello")
    b.ch('!')
    b.fmt(42)
    b.fmt(true)
    b.fmtRadix(255, 16)
    b.fmtFloat(3.14, 2)
    _ = b.len()
    _ = b.err()
    _ = b.raw()
    return 0
}`,
		},
		{
			name: "strbuf_zero_len_err",
			src: `package main
import std/conv
fn main() i32 {
    _ = conv.StrBuf[0]()
    return 0
}`,
			err: "const N > 0",
		},
		{
			name: "strbuf_immut_reset_err",
			src: `package main
import std/conv
fn f(immut conv.StrBuf[16] b) {
    b.reset()
}
fn main() i32 { return 0 }`,
			err: "immut",
		},
		{
			name: "strbuf_immut_fmt_err",
			src: `package main
import std/conv
fn f(immut conv.StrBuf[16] b) {
    b.fmt(1)
}
fn main() i32 { return 0 }`,
			err: "immut",
		},
		{
			name: "strbuf_fmt_bad_argc",
			src: `package main
import std/conv
fn main() i32 {
    b := conv.StrBuf[16]()
    b.fmt()
    return 0
}`,
			err: "expects 1 argument",
		},
		{
			name: "strbuf_fmt_secret_err",
			src: `package main
import std/conv
fn f(secret i32 s) {
    b := conv.StrBuf[16]()
    b.fmt(s)
}
fn main() i32 { return 0 }`,
			err: "secret",
		},
		{
			name: "strbuf_fmt_bad_type_err",
			src: `package main
import std/conv
fn main() i32 {
    b := conv.StrBuf[16]()
    b.fmt(1.5)
    return 0
}`,
			err: "does not support",
		},
		{
			name: "strbuf_fmt_radix_bad_base",
			src: `package main
import std/conv
fn main() i32 {
    b := conv.StrBuf[16]()
    b.fmtRadix(10, 40)
    return 0
}`,
			err: "base",
		},
		{
			name: "strbuf_fmt_radix_bad_argc",
			src: `package main
import std/conv
fn main() i32 {
    b := conv.StrBuf[16]()
    b.fmtRadix(10)
    return 0
}`,
			err: "expects 2 arguments",
		},
		{
			name: "strbuf_immut_fmt_float_err",
			src: `package main
import std/conv
fn f(immut conv.StrBuf[16] b) {
    b.fmtFloat(1.0, 2)
}
fn main() i32 { return 0 }`,
			err: "immut",
		},
		{
			name: "strbuf_fmt_float_bad_argc",
			src: `package main
import std/conv
fn main() i32 {
    b := conv.StrBuf[16]()
    b.fmtFloat(1.0)
    return 0
}`,
			err: "expects 2 arguments",
		},
		{
			name: "strbuf_fmt_float_bad_type",
			src: `package main
import std/conv
fn main() i32 {
    b := conv.StrBuf[16]()
    b.fmtFloat(42, 2)
    return 0
}`,
			err: "float or double",
		},
		{
			name: "strbuf_fmt_float_bad_prec_type",
			src: `package main
import std/conv
fn main() i32 {
    b := conv.StrBuf[16]()
    b.fmtFloat(1.5, true)
    return 0
}`,
			err: "cannot pass",
		},
		{
			name: "strbuf_str_bad_arg",
			src: `package main
import std/conv
fn main() i32 {
    b := conv.StrBuf[16]()
    b.str(123)
    return 0
}`,
			err: "cannot pass",
		},
	})
}

func TestR2StdlibNetFsTimeIO(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "net_tcp_conn_methods_ok",
			src: `package main
import std/net
import std/time
fn useConn(net.TcpConn c, immut view[u8] wbuf, view[u8] rbuf) {
    _, _ = c.read(rbuf)
    _, _ = c.write(wbuf)
    _, _ = c.peerAddr()
    _ = c.setTimeout(time.from[time.MS](100))
    _ = c.shutdownWrite()
    _ = c.close()
}
fn main() i32 { return 0 }`,
		},
		{
			name: "net_listener_udp_methods_ok",
			src: `package main
import std/net
fn useOther(net.TcpListener l, net.UdpSocket u, view[u8] buf, net.SocketAddr addr) {
    _, _, _ = l.accept()
    _, _ = l.localAddr()
    _ = l.close()
    _, _, _ = u.recvFrom(buf)
    _, _ = u.sendTo(buf, addr)
    _ = u.close()
}
fn main() i32 { return 0 }`,
		},
		{
			name: "net_immut_recv_err",
			src: `package main
import std/net
fn bad(immut net.TcpConn c) {
    _ = c.close()
}
fn main() i32 { return 0 }`,
			err: "cannot call mutating method net.TcpConn.close on immut",
		},
		{
			name: "net_bad_argc_err",
			src: `package main
import std/net
fn bad(net.TcpConn c) {
    _, _ = c.read()
}
fn main() i32 { return 0 }`,
			err: "expects 1 argument",
		},
		{
			name: "fs_file_dir_methods_ok",
			src: `package main
import std/fs
fn useFS(fs.File f, fs.Dir d, view[u8] buf, view[secret u8] sbuf, view[char] name) {
    _, _ = f.read(buf)
    _, _ = f.readSecret(sbuf)
    _, _ = f.write(buf)
    _, _ = f.seek(0, fs.SeekOrigin.START)
    _, _ = f.stat()
    _ = f.flush()
    _ = f.close()
    _, _, _ = d.next(name)
    _ = d.close()
}
fn main() i32 { return 0 }`,
		},
		{
			name: "time_duration_to_ok",
			src: `package main
import std/time
fn main() i32 {
    d := time.from[time.MS](50)
    _ = d.to[time.MS]()
    return 0
}`,
		},
		{
			name: "time_duration_to_bad_unit",
			src: `package main
import std/time
fn main() i32 {
    d := time.from[time.MS](50)
    _ = d.to[0]()
    return 0
}`,
			err: "Unit > 0",
		},
		{
			name: "time_duration_to_bad_argc",
			src: `package main
import std/time
fn main() i32 {
    d := time.from[time.MS](50)
    _ = d.to[time.MS](1)
    return 0
}`,
			err: "expects 0 argument",
		},
		{
			name: "io_chunk_methods_ok",
			src: `package main
import std/io
fn useChunk(io.Chunk[16] ch) {
    _ = ch.len()
    _ = ch.err()
    _ = ch.raw()
}
fn main() i32 { return 0 }`,
		},
		{
			name: "stdlib_unknown_func_err",
			src: `package main
import std/conv
fn main() i32 {
    _ = conv.doesNotExist()
    return 0
}`,
			err: "no function",
		},
		{
			name: "stdlib_struct_ctor_bad_arg",
			src: `package main
import std/metal
fn main() i32 {
    _ = metal.PhysAddr(true)
    return 0
}`,
			err: "cannot construct",
		},
		{
			name: "stdlib_enum_bad_member",
			src: `package main
import std/conv
fn main() i32 {
    _ = conv.Err.NoSuch
    return 0
}`,
			err: "no member",
		},
	})
}

func TestR2StdlibMetalExtra(t *testing.T) {
	sema.SetMetalMaxCPUs(4)
	sema.SetMetalMaxCPUs(1)
	defer sema.SetMetalMaxCPUs(1)

	testkit.CheckOK(t, `package main
import std/metal
fn main() i32 {
    pa := metal.PhysAddr(0x1000)
    _ = pa.value()
    pf := pa.toPageFrame()
    if pf != nil {
        _ = pf.value()
        _ = pf.toPhysAddr()
    }
    va := metal.VirtAddr(0x2000)
    _ = va.value()
    _ = va.isPageAligned()
    return 0
}`, testkit.Metal())
}

// ---------------------------------------------------------------------------
// 2. Multi-package imports (public/private funcs, structs, globals, enums, ifaces)
// ---------------------------------------------------------------------------

func TestR2MultiPackage(t *testing.T) {
	t.Run("public_api_ok", func(t *testing.T) {
		testkit.CheckMultiOK(t, map[string]string{
			"lib/lib.krs": `package lib
pub const i32 Magic = 7
pub enum Color { Red, Green }
pub struct Point {
    pub i32 x
    pub i32 y
    Point(i32 x, i32 y) {
        this.x = x
        this.y = y
    }
    pub fn sum() i32 immut {
        return this.x
    }
}
pub interface HasSum {
    fn sum() i32 immut
}
pub fn addOne(i32 v) i32 {
    require 0 <= v < 1000
    return v + 1
}
`,
			"main.krs": `package main
import "lib"
fn main() i32 {
    _ = lib.Magic
    _ = lib.Color.Red
    p := lib.Point(1, 2)
    _ = p.sum()
    _ = lib.addOne(10)
    return 0
}`,
		})
	})

	t.Run("private_func_err", func(t *testing.T) {
		testkit.CheckMultiErr(t, map[string]string{
			"lib/lib.krs": `package lib
fn hidden() i32 { return 1 }
`,
			"main.krs": `package main
import "lib"
fn main() i32 {
    _ = lib.hidden()
    return 0
}`,
		}, nil, "private")
	})

	t.Run("private_struct_err", func(t *testing.T) {
		testkit.CheckMultiErr(t, map[string]string{
			"lib/lib.krs": `package lib
struct Secret { pub i32 x }
`,
			"main.krs": `package main
import "lib"
fn main() i32 {
    _ = lib.Secret()
    return 0
}`,
		}, nil, "private")
	})

	t.Run("private_global_err", func(t *testing.T) {
		testkit.CheckMultiErr(t, map[string]string{
			"lib/lib.krs": `package lib
const i32 privConst = 1
`,
			"main.krs": `package main
import "lib"
fn main() i32 {
    _ = lib.privConst
    return 0
}`,
		}, nil, "private")
	})

	t.Run("private_enum_err", func(t *testing.T) {
		testkit.CheckMultiErr(t, map[string]string{
			"lib/lib.krs": `package lib
enum PrivE { A }
`,
			"main.krs": `package main
import "lib"
fn main() i32 {
    _ = lib.PrivE.A
    return 0
}`,
		}, nil, "private")
	})

	t.Run("missing_exported_member_err", func(t *testing.T) {
		testkit.CheckMultiErr(t, map[string]string{
			"lib/lib.krs": `package lib
pub const i32 X = 1
`,
			"main.krs": `package main
import "lib"
fn main() i32 {
    _ = lib.Nope
    return 0
}`,
		}, nil, "no exported member")
	})

	t.Run("missing_exported_func_err", func(t *testing.T) {
		testkit.CheckMultiErr(t, map[string]string{
			"lib/lib.krs": `package lib
pub const i32 X = 1
`,
			"main.krs": `package main
import "lib"
fn main() i32 {
    _ = lib.Nope()
    return 0
}`,
		}, nil, "no exported function")
	})

	t.Run("private_enum_member_lookup_err", func(t *testing.T) {
		testkit.CheckMultiErr(t, map[string]string{
			"lib/lib.krs": `package lib
pub enum PubE { A }
`,
			"main.krs": `package main
import "lib"
fn main() i32 {
    _ = lib.PubE.Missing
    return 0
}`,
		}, nil, "no member")
	})

	t.Run("private_struct_field_err", func(t *testing.T) {
		testkit.CheckMultiErr(t, map[string]string{
			"lib/lib.krs": `package lib
pub struct Boxed {
    i32 v
    Boxed(i32 v) { this.v = v }
}
`,
			"main.krs": `package main
import "lib"
fn main() i32 {
    b := lib.Boxed(1)
    _ = b.v
    return 0
}`,
		}, nil, "private")
	})

	t.Run("private_struct_method_err", func(t *testing.T) {
		testkit.CheckMultiErr(t, map[string]string{
			"lib/lib.krs": `package lib
pub struct Boxed {
    pub i32 v
    Boxed(i32 v) { this.v = v }
    fn hidden() i32 immut { return this.v }
}
`,
			"main.krs": `package main
import "lib"
fn main() i32 {
    b := lib.Boxed(1)
    _ = b.hidden()
    return 0
}`,
		}, nil, "private")
	})
}

// ---------------------------------------------------------------------------
// 3. evalConst: bitsets, floats, bools, chained cmp, size/align, type bounds
// ---------------------------------------------------------------------------

func TestR2EvalConst(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "const_all_ops_ok",
			src: `package main
const i32 A = 10
const i32 B = -A
const i32 C = +A
const i32 D = A + 5
const i32 E = A - 3
const i32 F = A * 2
const i32 G = A / 2
const i32 H = A % 3
const bool P = (A < 20) && (A <= 10) && (A > 5) && (A >= 10) && (A == 10) && (A != 9)
const bool Q = !(false || false) && (true == true) && (true != false)
const bool R = 1 < 2 <= 2 < 5
const bool S = 5 > 4 >= 4 > 1
const f64 X = 1.5 + 2.5 - 0.5 * 2.0 / 2.0
const bool FX = (1.5 < 2.5) && (1.5 <= 1.5) && (2.5 > 1.5) && (2.5 >= 2.5)
const i32 CV1 = i32(10)
const f64 CV2 = f64(10)
const f64 CV3 = f64(1.5)
const bool CV4 = bool(true)
const i32 IMIN = i32.min
const i32 IMAX = i32.max
const usize SZ = sizeof(i64)
const usize AL = alignof(i64)
const [4]i32 ARR = [4]i32{1..4}
const [4]i32 ARR0 = [4]i32{}
const bitset[8] BS0 = bitset[8]{}
const bitset[8] BS1 = bitset[8](3)
const bitset[8] BS2 = ~BS1
const bitset[8] BS3 = BS1 & BS2
const bitset[8] BS4 = BS1 | BS2
const bitset[8] BS5 = BS1 ^ BS2
const bitset[8] BS6 = BS1 << 1
const bitset[8] BS7 = BS1 >> 1
fn main() i32 { return 0 }`,
		},
		{
			name: "const_div_by_zero_err",
			src: `package main
const i32 Z = 10 / 0
fn main() i32 { return 0 }`,
			err: "constant",
		},
		{
			name: "const_mod_by_zero_err",
			src: `package main
const i32 Z = 10 % 0
fn main() i32 { return 0 }`,
			err: "constant",
		},
		{
			name: "const_float_div_by_zero_err",
			src: `package main
const f64 Z = 1.0 / 0.0
fn main() i32 { return 0 }`,
			err: "constant",
		},
		{
			name: "const_bitset_shift_oob_err",
			src: `package main
const bitset[8] B = bitset[8](1) << 9
fn main() i32 { return 0 }`,
			err: "constant",
		},
		{
			name: "const_bitset_overflow_err",
			src: `package main
const bitset[4] B = bitset[4](99)
fn main() i32 { return 0 }`,
			err: "constant",
		},
		{
			name: "const_unsigned_neg_err",
			src: `package main
const u32 U = -u32(1)
fn main() i32 { return 0 }`,
			err: "constant",
		},
		{
			name: "const_int_conv_overflow_err",
			src: `package main
const i8 O = i8(200)
fn main() i32 { return 0 }`,
			err: "constant",
		},
	})
}

// ---------------------------------------------------------------------------
// 4. Generic methods, unifyTypeExpr, variadic calls & checkCallArgs
// ---------------------------------------------------------------------------

func TestR2GenericsAndVariadics(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "generic_method_explicit_and_deduced",
			src: `package main
struct Holder {
    pub i32 base
    Holder(i32 b) { this.base = b }
    pub fn echo[type T](T v) T immut { return v }
}
fn main() i32 {
    h := Holder(1)
    _ = h.echo[i32](5)
    _ = h.echo(true)
    return 0
}`,
		},
		{
			name: "generic_method_too_many_targs",
			src: `package main
struct Holder {
    pub i32 base
    Holder(i32 b) { this.base = b }
    pub fn echo[type T](T v) T immut { return v }
}
fn main() i32 {
    h := Holder(1)
    _ = h.echo[i32, bool](5)
    return 0
}`,
			err: "expects 1 type argument",
		},
		{
			name: "generic_method_mut_on_immut_err",
			src: `package main
struct Holder {
    pub i32 base
    Holder(i32 b) { this.base = b }
    pub fn bump[type T](T v) T { this.base = 2; return v }
}
fn f(immut Holder h) {
    _ = h.bump(1)
}
fn main() i32 { return 0 }`,
			err: "immut",
		},
		{
			name: "unify_pointer_view_array_secret_nullable_bitset",
			src: `package main
fn deref[type T](immut T* p) T { return p }
fn vlen[type T](view[T] v) usize { return v.len }
fn alen[type T, usize N]([N]T a) usize { return N }
fn unsec[type T](secret T s) T { return declassify(s) }
fn isNil[type T](T? x) bool { return x == nil }
fn blen[usize N](bitset[N] b) usize { return N }
struct Pair[type A, type B] { pub A a; pub B b; Pair(A a, B b) { this.a = a; this.b = b } }
fn first[type A, type B](Pair[A, B] p) A { return p.a }
fn main() i32 {
    i32 x = 5
    _ = deref(&x)
    [3]i32 arr = [3]i32{1, 2, 3}
    _ = vlen(arr[0:2])
    _ = alen(arr)
    u8 raw = 7
    secret u8 sx = secret(raw)
    _ = unsec(sx)
    i32? opt = nil
    _ = isNil(opt)
    bitset[8] bs = bitset[8]{}
    _ = blen(bs)
    p := Pair[i32, bool](1, true)
    _ = first(p)
    return 0
}`,
		},
		{
			name: "unify_conflicting_const_array_len_err",
			src: `package main
fn sameLen[usize N]([N]i32 a, [N]i32 b) usize { return N }
fn main() i32 {
    [2]i32 a = [2]i32{1, 2}
    [3]i32 b = [3]i32{1, 2, 3}
    _ = sameLen(a, b)
    return 0
}`,
			err: "conflicting",
		},
		{
			name: "unify_conflicting_type_err",
			src: `package main
fn same[type T](T a, T b) T { return a }
fn main() i32 {
    i32 x = 1
    bool y = true
    _ = same(x, y)
    return 0
}`,
			err: "conflicting",
		},
		{
			name: "unify_cannot_deduce_err",
			src: `package main
fn makeZero[type T]() T { return 0 }
fn main() i32 {
    _ = makeZero()
    return 0
}`,
			err: "cannot deduce",
		},
		{
			name: "variadic_calls_ok_and_errs",
			src: `package main
fn sumAll(i32 head, i32... rest) i32 {
    i32 s = 0
    for i, v := range rest {
        _ = i
        _ = v
        s = head
    }
    return s
}
fn main() i32 {
    [2]i32 more = [2]i32{3, 4}
    _ = sumAll(1)
    _ = sumAll(1, 2)
    _ = sumAll(1, more...)
    return 0
}`,
		},
		{
			name: "variadic_too_few_args_err",
			src: `package main
fn vf(i32 a, i32... rest) {}
fn main() i32 { vf(); return 0 }`,
			err: "at least 1 argument",
		},
		{
			name: "variadic_ellipsis_not_last_err",
			src: `package main
fn vf(i32 a, i32... rest) {}
fn main() i32 {
    [2]i32 more = [2]i32{1, 2}
    vf(1, more..., 3)
    return 0
}`,
			err: "last argument",
		},
		{
			name: "non_variadic_ellipsis_err",
			src: `package main
fn nf(view[i32] a) {}
fn main() i32 {
    [2]i32 more = [2]i32{1, 2}
    nf(more...)
    return 0
}`,
			err: "non-variadic",
		},
	})
}

// ---------------------------------------------------------------------------
// 5. Constructor definite assignment (checkCtorStmts)
// ---------------------------------------------------------------------------

func TestR2CtorDefiniteAssignment(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "ctor_if_else_both_assign_ok",
			src: `package main
struct S {
    pub i32 x
    S(bool b) {
        if b {
            this.x = 1
        } else {
            this.x = 2
        }
    }
}
fn main() i32 { return 0 }`,
		},
		{
			name: "ctor_switch_default_all_assign_ok",
			src: `package main
struct S {
    pub i32 x
    S(i32 k) {
        switch k {
        case 1 {
            this.x = 10
        }
        case 2 {
            this.x = 20
        }
        default {
            this.x = 30
        }
        }
    }
}
fn main() i32 { return 0 }`,
		},
		{
			name: "ctor_early_return_unassigned_err",
			src: `package main
struct S {
    pub i32 x
    S(bool b) {
        if b {
            return
        }
        this.x = 1
    }
}
fn main() i32 { return 0 }`,
			err: "without definitely assigning",
		},
		{
			name: "ctor_read_before_assign_err",
			src: `package main
struct S {
    pub i32 x
    S() {
        i32 y = this.x
        this.x = y
    }
}
fn main() i32 { return 0 }`,
			err: "before it is definitely assigned",
		},
		{
			name: "ctor_addr_before_assign_err",
			src: `package main
struct S {
    pub i32 x
    S() {
        _ = &this.x
        this.x = 0
    }
}
fn main() i32 { return 0 }`,
			err: "cannot take address",
		},
		{
			name: "ctor_call_method_before_assign_err",
			src: `package main
struct S {
    pub i32 x
    S() {
        _ = this.get()
        this.x = 0
    }
    pub fn get() i32 immut { return this.x }
}
fn main() i32 { return 0 }`,
			err: "cannot call method",
		},
		{
			name: "ctor_partial_array_write_before_assign_err",
			src: `package main
struct S {
    pub [3]i32 a
    S() {
        this.a[0] = 1
    }
}
fn main() i32 { return 0 }`,
			err: "partial write",
		},
		{
			name: "ctor_compound_assign_before_assign_err",
			src: `package main
struct S {
    pub i32 x
    S() {
        this.x += 1
    }
}
fn main() i32 { return 0 }`,
			err: "before it is definitely assigned",
		},
	})
}

// ---------------------------------------------------------------------------
// 6. Loop termination, contradictions & progress (check_graphs.go)
// ---------------------------------------------------------------------------

func TestR2LoopContradictionsAndProgress(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "loop_body_reverses_var_dec_err",
			src: `package main
fn f() {
    for i32 i = 0; i < 10; i++ {
        i--
    }
}
fn main() i32 { return 0 }`,
			err: "reverses",
		},
		{
			name: "loop_body_mutates_bound_err",
			src: `package main
fn f(i32 n) {
    require 0 <= n <= 10
    for i32 i = 0; i < n; i++ {
        n++
    }
}
fn main() i32 { return 0 }`,
			err: "mutates loop bound",
		},
		{
			name: "loop_body_resets_var_err",
			src: `package main
fn f() {
    for i32 i = 0; i < 10; i++ {
        i = 0
    }
}
fn main() i32 { return 0 }`,
			err: "resets loop variable",
		},
		{
			name: "loop_body_addr_of_var_err",
			src: `package main
fn f() {
    for i32 i = 0; i < 10; i++ {
        _ = &i
    }
}
fn main() i32 { return 0 }`,
			err: "takes address of loop variable",
		},
		{
			name: "loop_body_addr_of_bound_err",
			src: `package main
fn f(i32 n) {
    require 0 <= n <= 10
    for i32 i = 0; i < n; i++ {
        _ = &n
    }
}
fn main() i32 { return 0 }`,
			err: "takes address of loop bound",
		},
		{
			name: "loop_no_post_wrong_direction_err",
			src: `package main
fn f() {
    i32 i = 0
    for i < 10 {
        i -= 1
    }
}
fn main() i32 { return 0 }`,
			err: "progress",
		},
		{
			name: "loop_no_post_zero_step_err",
			src: `package main
fn f() {
    i32 i = 0
    for i < 10 {
        i += 0
    }
}
fn main() i32 { return 0 }`,
			err: "progress",
		},
		{
			name: "loop_no_post_assign_const_err",
			src: `package main
fn f() {
    i32 i = 0
    for i < 10 {
        i = 5
    }
}
fn main() i32 { return 0 }`,
			err: "only assigned constants",
		},
		{
			name: "loop_no_post_assign_step_ok",
			src: `package main
fn f() {
    i32 i = 0
    for i < 10 {
        i = i + 1
    }
}
fn main() i32 { return 0 }`,
		},
		{
			name: "loop_reversed_cond_ok",
			src: `package main
fn f(i32 n) {
    require 0 <= n <= 10
    i32 i = 0
    for n > i {
        i++
    }
}
fn main() i32 { return 0 }`,
		},
		{
			name: "infinite_loop_in_non_main_err",
			src: `package main
fn f() {
    loop {
        break
    }
}
fn main() i32 { return 0 }`,
			err: "infinite loop",
		},
		{
			name: "infinite_loop_in_main_with_break_ok",
			src: `package main
fn main() i32 {
    loop {
        break
    }
    return 0
}`,
		},
	})
}

// ---------------------------------------------------------------------------
// 7. Array range literals, for-range & second-class rules (check_stmt.go)
// ---------------------------------------------------------------------------

func TestR2StmtsAndRanges(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "array_range_lit_ok",
			src: `package main
fn main() i32 {
    [4]i32 a = [4]i32{1..4}
    _ = a
    return 0
}`,
		},
		{
			name: "array_range_lit_wrong_len_err",
			src: `package main
fn main() i32 {
    [4]i32 a = [4]i32{1..3}
    _ = a
    return 0
}`,
			err: "produces 3 element",
		},
		{
			name: "array_range_lit_non_const_err",
			src: `package main
fn f(i32 n) {
    [4]i32 a = [4]i32{1..n}
    _ = a
}
fn main() i32 { return 0 }`,
			err: "compile-time constants",
		},
		{
			name: "array_lit_single_elem_wrong_len_err",
			src: `package main
fn main() i32 {
    [3]i32 a = [3]i32{1}
    _ = a
    return 0
}`,
			err: "has 1 element, expected 3",
		},
		{
			name: "array_lit_range_mixed_err",
			src: `package main
fn main() i32 {
    [4]i32 a = [4]i32{1..2, 3}
    _ = a
    return 0
}`,
			err: "range initializer cannot be combined",
		},
		{
			name: "for_range_invalid_type_err",
			src: `package main
fn main() i32 {
    for _, v := range 42 {
        _ = v
    }
    return 0
}`,
			err: "cannot range over",
		},
		{
			name: "for_range_shadow_key_err",
			src: `package main
fn main() i32 {
    i32 i = 0
    [2]i32 a = [2]i32{1, 2}
    for i, _ := range a {
        _ = i
    }
    return 0
}`,
			err: "shadows",
		},
		{
			name: "for_range_shadow_val_err",
			src: `package main
fn main() i32 {
    i32 v = 0
    [2]i32 a = [2]i32{1, 2}
    for _, v := range a {
        _ = v
    }
    return 0
}`,
			err: "shadows",
		},
		{
			name: "for_range_dup_vars_err",
			src: `package main
fn main() i32 {
    [2]i32 a = [2]i32{1, 2}
    for k, k := range a {
        _ = k
    }
    return 0
}`,
			err: "redeclared",
		},
		{
			name: "for_range_box_array_err",
			src: `package main
box B { pub i32 x }
fn main() i32 {
    [2]B arr = [2]B{}
    for _, v := range arr {
        _ = v
    }
    return 0
}`,
			err: "non-copyable box",
		},
	})
	testkit.CheckOK(t, `package main
fn main() i32 {
    vec[i32] v = vec[i32]{}
    for i, x := range v {
        _ = i
        _ = x
    }
    slot[i32] s = slot[i32]{}
    for h, x := range s {
        _ = h
        _ = x
    }
    return 0
}`, testkit.Karex())
}

// ---------------------------------------------------------------------------
// 8. Contracts: guarded NIL, non-guarded ||, congruence, DBM, sibling conflict
// ---------------------------------------------------------------------------

func TestR2ContractsAndSiblingBorrows(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "guarded_nil_disjunction_ok",
			src: `package main
struct Boxed { pub i32 v }
fn checkOpt(Boxed? p) {
    require p == nil || p.v >= 0
}
fn main() i32 {
    Boxed? q = nil
    checkOpt(q)
    return 0
}`,
		},
		{
			name: "non_guarded_or_contract_err",
			src: `package main
fn bad(i32 x) {
    require x < 0 || x > 10
}
fn main() i32 { return 0 }`,
			err: "||",
		},
		{
			name: "congruence_contract_ok",
			src: `package main
fn needEven(i32 x) {
    require x % 2 == 0
}
fn caller(i32 n) {
    require 0 <= n <= 100
    needEven(n * 2)
}
fn main() i32 { return 0 }`,
		},
		{
			name: "congruence_contract_ne_zero_ok",
			src: `package main
fn needOdd(i32 x) {
    require x % 2 != 0
}
fn caller(i32 n) {
    require 0 <= n <= 100
    needOdd(n * 2 + 1)
}
fn main() i32 { return 0 }`,
		},
		{
			name: "congruence_contract_fail",
			src: `package main
fn needEven(i32 x) {
    require x % 2 == 0
}
fn caller(i32 n) {
    require 0 <= n <= 100
    needEven(n * 2 + 1)
}
fn main() i32 { return 0 }`,
			err: "congruence",
		},
		{
			name: "dbm_contract_eq_ne_ok",
			src: `package main
fn needEq(i32 a, i32 b) {
    require a == b
}
fn needNe(i32 a, i32 b) {
    require a != b
}
fn caller(i32 x, i32 y) {
    require x == y
    needEq(x, y)
    if x < 10 {
        i32 z = x + 1
        needNe(x, z)
    }
}
fn main() i32 { return 0 }`,
		},
		{
			name: "sibling_conflict_mut_borrow_err",
			src: `package main
fn inc(i32* p) i32 { p += 1; return p }
fn main() i32 {
    i32 x = 0
    _ = inc(&x) + inc(&x)
    return 0
}`,
			err: "conflict",
		},
	})
	testkit.CheckErrOpts(t, `package main
fn main() i32 {
    vec[i32] v = vec[i32]{}
    _ = v.push(1) == v.pop()
    return 0
}`, []testkit.Opt{testkit.Karex()}, "conflict")
}

// ---------------------------------------------------------------------------
// 9. Exhaustive interface conformance checks (checkStructImplementsInterface)
// ---------------------------------------------------------------------------

func TestR2InterfacesExhaustive(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "iface_non_struct_err",
			src: `package main
interface I { fn m() i32 immut }
fn f(I x) {}
fn main() i32 { f(42); return 0 }`,
			err: "only structs",
		},
		{
			name: "iface_missing_method_err",
			src: `package main
interface I { fn m() i32 immut }
struct S { pub i32 x }
fn f(I x) {}
fn main() i32 { S s = S{}; f(s); return 0 }`,
			err: "does not implement",
		},
		{
			name: "iface_private_method_err",
			src: `package main
interface I { fn m() i32 immut }
struct S { fn m() i32 immut { return 1 } }
fn f(I x) {}
fn main() i32 { S s = S{}; f(s); return 0 }`,
			err: "must be public",
		},
		{
			name: "iface_generic_method_err",
			src: `package main
interface I { fn m() i32 immut }
struct S { pub fn m[type T]() i32 immut { return 1 } }
fn f(I x) {}
fn main() i32 { S s = S{}; f(s); return 0 }`,
			err: "does not implement interface I method",
		},
		{
			name: "iface_immut_mismatch_err",
			src: `package main
interface I { fn m() i32 immut }
struct S { pub fn m() i32 { return 1 } }
fn f(I x) {}
fn main() i32 { S s = S{}; f(s); return 0 }`,
			err: "must be immut",
		},
		{
			name: "iface_param_count_mismatch_err",
			src: `package main
interface I { fn m(i32 a) i32 immut }
struct S { pub fn m() i32 immut { return 1 } }
fn f(I x) {}
fn main() i32 { S s = S{}; f(s); return 0 }`,
			err: "parameter(s)",
		},
		{
			name: "iface_param_type_mismatch_err",
			src: `package main
interface I { fn m(i32 a) i32 immut }
struct S { pub fn m(bool a) i32 immut { return 1 } }
fn f(I x) {}
fn main() i32 { S s = S{}; f(s); return 0 }`,
			err: "parameter 0 has type",
		},
		{
			name: "iface_return_count_mismatch_err",
			src: `package main
interface I { fn m() i32 immut }
struct S { pub fn m() immut {} }
fn f(I x) {}
fn main() i32 { S s = S{}; f(s); return 0 }`,
			err: "return",
		},
		{
			name: "iface_return_type_mismatch_err",
			src: `package main
interface I { fn m() i32 immut }
struct S { pub fn m() bool immut { return true } }
fn f(I x) {}
fn main() i32 { S s = S{}; f(s); return 0 }`,
			err: "return",
		},
	})
}

// ---------------------------------------------------------------------------
// 10. Container methods (vec/slot in Karex mode)
// ---------------------------------------------------------------------------

func TestR2ContainerMethodsKarex(t *testing.T) {
	testkit.CheckOK(t, `package main
fn main() i32 {
    vec[i32] v = vec[i32]{}
    v.reserve(4)
    _ = v.push(10)
    _ = v.pop()
    _ = v.tryGet(0)
    _ = v.len()
    _ = v.capacity()
    _ = v.isEmpty()
    v.clear()
    slot[i32] s = slot[i32]{}
    h := s.insert(5)
    _ = s.contains(h)
    _ = s.tryGet(h)
    _ = s.liveCount()
    _ = s.capacity()
    _ = s.isEmpty()
    _ = s.remove(h)
    s.clear()
    return 0
}`, testkit.Karex())

	testkit.CheckErrOpts(t, `package main
fn main() i32 {
    vec[i32] v = vec[i32]{}
    _ = v.noSuch()
    return 0
}`, []testkit.Opt{testkit.Karex()}, "no method")

	testkit.CheckErrOpts(t, `package main
fn main() i32 {
    vec[i32] v = vec[i32]{}
    _ = v.push()
    return 0
}`, []testkit.Opt{testkit.Karex()}, "expects 1 argument")

	testkit.CheckErrOpts(t, `package main
fn f(immut vec[i32] v) {
    v.clear()
}
fn main() i32 { return 0 }`, []testkit.Opt{testkit.Karex()}, "immut receiver")

	testkit.CheckErrOpts(t, `package main
fn main() i32 {
    vec[i32] v = vec[i32]{}
    _ = v.push(true)
    return 0
}`, []testkit.Opt{testkit.Karex()}, "cannot pass")

	testkit.CheckErrOpts(t, `package main
fn main() i32 {
    vec[i32] v = vec[i32]{}
    for i, x := range v {
        _ = i
        _ = x
        v.clear()
    }
    return 0
}`, []testkit.Opt{testkit.Karex()}, "while iterating")
}

// ---------------------------------------------------------------------------
// 11. Loop termination & post-clause checks (checkForTermination)
// ---------------------------------------------------------------------------

func TestR2ForTerminationExhaustive(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "for_unbounded_err",
			src: `package main
fn f() {
    loop {
        break
    }
}
fn main() i32 { return 0 }`,
			err: "infinite loop is only permitted",
		},
		{
			name: "for_const_cond_err",
			src: `package main
fn f() {
    for true {
        break
    }
}
fn main() i32 { return 0 }`,
			err: "constant condition",
		},
		{
			name: "for_no_cond_var_modified_err",
			src: `package main
fn f(i32 n) {
    i32 j = 0
    for n > 0 {
        j++
    }
}
fn main() i32 { return 0 }`,
			err: "no condition variable advances",
		},
		{
			name: "for_post_dec_with_lt_err",
			src: `package main
fn f() {
    for i32 i = 0; i < 10; i-- {
    }
}
fn main() i32 { return 0 }`,
			err: "decrements with <",
		},
		{
			name: "for_post_inc_with_gt_err",
			src: `package main
fn f() {
    for i32 i = 10; i > 0; i++ {
    }
}
fn main() i32 { return 0 }`,
			err: "increments with >",
		},
		{
			name: "for_post_plus_eq_zero_err",
			src: `package main
fn f() {
    for i32 i = 0; i < 10; i += 0 {
    }
}
fn main() i32 { return 0 }`,
			err: "step is 0",
		},
		{
			name: "for_post_minus_eq_with_lt_err",
			src: `package main
fn f() {
    for i32 i = 0; i < 10; i -= 1 {
    }
}
fn main() i32 { return 0 }`,
			err: "steps down with < condition",
		},
		{
			name: "for_no_post_non_const_delta_err",
			src: `package main
fn f(i32 d) {
    i32 i = 0
    for i < 10 {
        i = i + d
    }
}
fn main() i32 { return 0 }`,
			err: "no progressing update",
		},
		{
			name: "for_no_post_assign_call_err",
			src: `package main
fn next() i32 { return 1 }
fn f() {
    i32 i = 0
    for i < 10 {
        i = next()
    }
}
fn main() i32 { return 0 }`,
			err: "no progressing update",
		},
		{
			name: "for_no_post_gt_sub_ok",
			src: `package main
fn f() {
    i32 i = 10
    for i > 0 {
        i = i - 1
    }
}
fn main() i32 { return 0 }`,
		},
	})
}

// ---------------------------------------------------------------------------
// 12. alphaRenameExpr, purity, sibling borrows & misc expr errors
// ---------------------------------------------------------------------------

func TestR2AlphaRenameAndSiblingBuiltins(t *testing.T) {
	runVRACases(t, []vraCase{
		{
			name: "alpha_rename_rich_contract",
			src: `package main
struct Pair { pub i32 a; pub i32 b }
fn check(i32 x, Pair p, view[i32] arr) {
    require 0 <= x <= 10, x != -1, arr.len >= 1
}
fn main() i32 {
    i32 n = 5
    Pair q = Pair{1, 2}
    [2]i32 data = [2]i32{1, 2}
    check(n, q, data[0:2])
    return 0
}`,
		},
		{
			name: "sibling_conflict_strbuf",
			src: `package main
import std/conv
fn main() i32 {
    b := conv.StrBuf[16]()
    _ = b.len() == b.len()
    return 0
}`,
		},
		{
			name: "impure_contract_err",
			src: `package main
fn side() i32 { return 1 }
fn bad(i32 x) {
    require x < side()
}
fn main() i32 { return 0 }`,
			err: "call",
		},
		{
			name: "array_oob_and_bad_slice_errs",
			src: `package main
fn main() i32 {
    [3]i32 a = [3]i32{1, 2, 3}
    _ = a[5]
    return 0
}`,
			err: "out of bounds",
		},
		{
			name: "bad_binary_op_err",
			src: `package main
fn main() i32 {
    _ = 1 + true
    return 0
}`,
			err: "operator",
		},
		{
			name: "bad_unary_not_err",
			src: `package main
fn main() i32 {
    _ = !42
    return 0
}`,
			err: "bool",
		},
		{
			name: "bad_index_non_container_err",
			src: `package main
fn main() i32 {
    i32 x = 1
    _ = x[0]
    return 0
}`,
			err: "cannot index",
		},
		{
			name: "bad_slice_non_container_err",
			src: `package main
fn main() i32 {
    i32 x = 1
    _ = x[0:1]
    return 0
}`,
			err: "cannot slice",
		},
		{
			name: "undef_ident_err",
			src: `package main
fn main() i32 {
    _ = noSuchVar
    return 0
}`,
			err: "undefined",
		},
		{
			name: "undef_func_err",
			src: `package main
fn main() i32 {
    _ = noSuchFunc()
    return 0
}`,
			err: "undefined",
		},
		{
			name: "struct_ctor_no_ctor_with_args_err",
			src: `package main
struct S { pub i32 x }
fn main() i32 {
    _ = S(1)
    return 0
}`,
			err: "no constructor",
		},
	})
}
