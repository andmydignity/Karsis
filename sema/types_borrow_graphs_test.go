package sema_test

import (
	"testing"

	"karsis/internal/testkit"
)

func TestBorrowAndAliasing(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		cases := []struct {
			name string
			src  string
			opts []testkit.Opt
		}{
			{"distinct_mut_roots", `
fn touch(i32* a, i32* b) i32 {
	_ = a
	_ = b
	return 0
}
fn main() {
	x := 1
	y := 2
	_ = touch(&x, &y)
}
`, nil},
			{"multiple_immut_same_root", `
fn sum(immut i32* a, immut i32* b) i32 {
	return a + b
}
fn main() {
	x := 5
	_ = sum(&x, &x)
}
`, nil},
			// NOTE (transpiler bug): check_types.go:86 rejects `[2]Inner{...}` whenever
			// `!c.inBoxField`, even when used directly as a field initializer inside a
			// `box Outer{...}` composite literal.
			{"inline_box_array_distinct", `
box Inner { i32* p }
box Outer { [2]Inner items }
fn main() {
	a := 1
	b := 2
	o := Outer{[2]Inner{Inner{&a}, Inner{&b}}}
	_ = o.items[0].p
}
`, nil},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				testkit.CheckOK(t, tc.src, tc.opts...)
			})
		}
	})

	t.Run("err", func(t *testing.T) {
		cases := []struct {
			name string
			src  string
			opts []testkit.Opt
			want string
		}{
			{"mut_alias_same_root", `
fn f(i32* a, i32* b) { a = b }
fn main() {
	x := 1
	f(&x, &x)
	return
}
`, nil, "alias"},
			{"mutate_while_borrowed", `
box Ref { i32* p }
fn main() {
	x := 1
	r := Ref{&x}
	x = 2
	_ = r.p
}
`, nil, "borrow"},
			{"sibling_lhs_rhs_conflict", `
fn bump(i32* p) i32 {
	p += 1
	return p
}
fn main() {
	x := 1
	x = bump(&x)
	_ = x
}
`, nil, "conflict"},
			{"vec_push_self_index", `
fn main() {
	vec[i32] v = vec[i32]{}
	v.push(1)
	v.push(v[0])
	return
}
`, []testkit.Opt{testkit.Karex()}, "conflict"},
			{"slot_insert_reads_self", `
fn main() {
	slot[i32] s = slot[i32]{}
	h := s.insert(1)
	s.insert(s.get(h))
	return
}
`, []testkit.Opt{testkit.Karex()}, "conflict"},
			{"inline_box_array_overlap", `
box Inner { i32* p }
box Outer { [2]Inner items }
fn main() {
	a := 1
	o := Outer{[2]Inner{Inner{&a}, Inner{&a}}}
	_ = o.items[0].p
}
`, nil, "alias"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				testkit.CheckErrOpts(t, tc.src, tc.opts, tc.want)
			})
		}
	})
}

func TestCtorDefiniteAssignment(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"fallthrough_unassigned", `
struct Pair {
	i32 a
	i32 b
	Pair(i32 x) {
		this.a = x
	}
}
fn main() { return}
`, "definitely assigning"},
		{"return_before_assign", `
struct Pair {
	i32 a
	i32 b
	Pair(i32 x) {
		this.a = x
		if x > 0 {
			return
		}
		this.b = x
	}
}
fn main() { return}
`, "definitely assigning"},
		{"read_before_assign", `
struct Pair {
	i32 a
	Pair(i32 x) {
		y := this.a
		this.a = x + y
	}
}
fn main() { return}
`, "before it is definitely assigned"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testkit.CheckErr(t, tc.src, tc.want)
		})
	}
}

func TestSecretIsolation(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		cases := []struct {
			name string
			src  string
		}{
			{"widening_secret", `
fn widen(secret u8 x) secret u32 {
	return secret u32(x)
}
fn main() { return}
`},
			{"secret_bool_amp_literal", `
fn mask(secret bool a) secret bool {
	return a & true
}
fn main() { return}
`},
			{"declassify_secret", `
fn reveal(secret u32 x) u32 {
	return declassify(x)
}
fn main() { return}
`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				testkit.CheckOK(t, tc.src)
			})
		}
	})

	t.Run("err", func(t *testing.T) {
		cases := []struct {
			name string
			src  string
			want string
		}{
			{"secret_if", `
fn f(secret bool c) i32 {
	if c { return 1 }
	return 0
}
fn main() { return}
`, "secret"},
			{"secret_switch", `
fn f(secret u32 x) i32 {
	switch x {
	case 1 { return 1 }
	default { return 0 }
	}
}
fn main() { return}
`, "secret"},
			{"secret_for", `
fn f(secret u32 n) i32 {
	for i := 0; i < n; i++ {}
	return 0
}
fn main() { return}
`, "secret"},
			{"secret_index", `
fn f([4]i32 a, secret usize i) i32 {
	return a[i]
}
fn main() { return}
`, "secret"},
			{"secret_slice", `
fn f([4]i32 a, secret usize i) i32 {
	v := a[i:4]
	return v[0]
}
fn main() { return}
`, "secret"},
			{"secret_eq", `
fn f(secret u32 a, secret u32 b) bool {
	return declassify(a == b)
}
fn main() { return}
`, "secret"},
			{"secret_raw_plus", `
fn f(secret u32 a, secret u32 b) secret u32 {
	return a + b
}
fn main() { return}
`, "secret"},
			{"secret_bool_with_nonlit_pub", `
fn f(secret bool a, bool b) secret bool {
	return a & b
}
fn main() { return}
`, "secret"},
			{"const_secret", `
const secret u32 K = 1
fn main() { return}
`, "secret"},
			{"service_secret_in_main", `
service fn worker(secret u32 x) u32 {
	return declassify(x)
}
fn main() { return}
`, "secret"},
			{"narrowing_cast_from_secret", `
fn narrow(secret u32 x) secret u8 {
	return secret u8(x)
}
fn main() { return}
`, "secret"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				testkit.CheckErr(t, tc.src, tc.want)
			})
		}
	})
}

func TestTypesInterfacesAndAliases(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		cases := []struct {
			name string
			src  string
			opts []testkit.Opt
		}{
			{"generic_and_alias", `
type Num = i32
fn id[type T](T x) T { return x }
fn main() {
	Num n = id[Num](7)
	_ = n
}
`, nil},
			{"iface_immut_match_ptr", `
interface Readable {
	fn get() i32 immut
}
struct S {
	i32 v
	pub fn get() i32 immut { return this.v }
}
fn readPtr(Readable* r) i32 { return r.get() }
fn main() {
	s := S{42}
	_ = readPtr(&s)
}
`, nil},
			{"iface_immut_match_containers", `
interface Readable {
	fn get() i32 immut
}
struct S {
	i32 v
	pub fn get() i32 immut { return this.v }
}
fn readAll(Readable* r, view[S] vs) i32 {
	_ = vs
	return r.get()
}
fn main() {
	s := S{1}
	[2]S arr = [2]S{S{1}, S{2}}
	vec[S] vc = vec[S]{}
	slot[S] sl = slot[S]{}
	_ = vc
	_ = sl
	_ = readAll(&s, arr[0:2])
}
`, []testkit.Opt{testkit.Karex()}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				testkit.CheckOK(t, tc.src, tc.opts...)
			})
		}
	})

	t.Run("err", func(t *testing.T) {
		cases := []struct {
			name string
			src  string
			want string
		}{
			{"iface_immut_mismatch", `
interface Readable {
	fn get() i32 immut
}
struct S {
	i32 v
	pub fn get() i32 { return this.v }
}
fn readPtr(Readable* r) i32 { return r.get() }
fn main() {
	s := S{42}
	_ = readPtr(&s)
}
`, "immut"},
			// NOTE (transpiler bug): checker.go:1290 skips checkFuncDecl when
			// funcHasInterfaceParam(fd) is true, and monomorphization substitutes
			// the interface param to its concrete struct before checker.go:1414 runs.
			// As a result, checker.go:1414 ("cannot accept interface parameter") is
			// never triggered for either uncalled or called stream producers.
			{"iface_producer_by_value_param_called", `
interface Readable {
	fn get() i32 immut
}
struct S {
	i32 v
	pub fn get() i32 immut { return this.v }
}
fn gen(Readable r) (stream[i32, 4] out) {
	out <- [4]i32{r.get(), 0, 0, 0}
}
fn main() {
	s := S{1}
	st := gen(s)
	_ = st
	return
}
`, "interface parameter"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				testkit.CheckErr(t, tc.src, tc.want)
			})
		}
	})
}

func TestGraphsCyclesAndLimits(t *testing.T) {
	cases := []struct {
		name string
		src  string
		opts []testkit.Opt
		want string
	}{
		{"cyclic_struct", `
struct A { B b }
struct B { A a }
fn main() { return}
`, nil, "cyclic"},
		{"direct_recursion", `
fn f(i32 n) i32 { return f(n - 1) }
fn main() { _ = f(1)}
`, nil, "recursion"},
		{"mutual_recursion", `
fn a(i32 n) i32 { return b(n) }
fn b(i32 n) i32 { return a(n) }
fn main() { _ = a(1)}
`, nil, "recursion"},
		{"generic_recursion", `
fn g[type T](T x) i32 { return g[T](x) }
fn main() { _ = g[i32](1)}
`, nil, "recursion"},
		{"max_streams_exceeded", `
fn p1() (stream[i32, 4] out) { out <- 1 }
fn p2() (stream[i32, 4] out) { out <- 2 }
fn main() {
	s1 := p1()
	s2 := p2()
	_ = s1
	_ = s2
	return
}
`, []testkit.Opt{testkit.MaxStreams(1)}, "stream"},
		{"service_main_rejected", `
service fn main() { return}
`, nil, "main"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testkit.CheckErrOpts(t, tc.src, tc.opts, tc.want)
		})
	}
}
