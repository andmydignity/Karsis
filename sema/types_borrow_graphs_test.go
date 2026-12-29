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
int touch(int* a, int* b) {
	_ = a
	_ = b
	return 0
}
int main() {
	x := 1
	y := 2
	return touch(&x, &y)
}
`, nil},
			{"multiple_immut_same_root", `
int sum(immut int* a, immut int* b) {
	return a + b
}
int main() {
	x := 5
	return sum(&x, &x)
}
`, nil},
			// NOTE (transpiler bug): check_types.go:86 rejects `[2]Inner{...}` whenever
			// `!c.inBoxField`, even when used directly as a field initializer inside a
			// `box Outer{...}` composite literal.
			{"inline_box_array_distinct", `
box Inner { int* p }
box Outer { [2]Inner items }
int main() {
	a := 1
	b := 2
	o := Outer{[2]Inner{Inner{&a}, Inner{&b}}}
	return o.items[0].p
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
void f(int* a, int* b) { a = b }
int main() {
	x := 1
	f(&x, &x)
	return 0
}
`, nil, "alias"},
			{"mutate_while_borrowed", `
box Ref { int* p }
int main() {
	x := 1
	r := Ref{&x}
	x = 2
	return r.p
}
`, nil, "borrow"},
			{"sibling_lhs_rhs_conflict", `
int bump(int* p) {
	p += 1
	return p
}
int main() {
	x := 1
	x = bump(&x)
	return x
}
`, nil, "conflict"},
			{"vec_push_self_index", `
int main() {
	vec[int] v = vec[int]{}
	v.push(1)
	v.push(v[0])
	return 0
}
`, []testkit.Opt{testkit.Karex()}, "conflict"},
			{"slot_insert_reads_self", `
int main() {
	slot[int] s = slot[int]{}
	h := s.insert(1)
	s.insert(s.get(h))
	return 0
}
`, []testkit.Opt{testkit.Karex()}, "conflict"},
			{"inline_box_array_overlap", `
box Inner { int* p }
box Outer { [2]Inner items }
int main() {
	a := 1
	o := Outer{[2]Inner{Inner{&a}, Inner{&a}}}
	return o.items[0].p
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
	int a
	int b
	Pair(int x) {
		this.a = x
	}
}
int main() { return 0 }
`, "definitely assigning"},
		{"return_before_assign", `
struct Pair {
	int a
	int b
	Pair(int x) {
		this.a = x
		if x > 0 {
			return
		}
		this.b = x
	}
}
int main() { return 0 }
`, "definitely assigning"},
		{"read_before_assign", `
struct Pair {
	int a
	Pair(int x) {
		y := this.a
		this.a = x + y
	}
}
int main() { return 0 }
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
secret ui32 widen(secret ui8 x) {
	return secret ui32(x)
}
int main() { return 0 }
`},
			{"secret_bool_amp_literal", `
secret bool mask(secret bool a) {
	return a & true
}
int main() { return 0 }
`},
			{"declassify_secret", `
ui32 reveal(secret ui32 x) {
	return declassify(x)
}
int main() { return 0 }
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
int f(secret bool c) {
	if c { return 1 }
	return 0
}
int main() { return 0 }
`, "secret"},
			{"secret_switch", `
int f(secret ui32 x) {
	switch x {
	case 1: return 1
	default: return 0
	}
}
int main() { return 0 }
`, "secret"},
			{"secret_for", `
int f(secret ui32 n) {
	for i := 0; i < n; i++ {}
	return 0
}
int main() { return 0 }
`, "secret"},
			{"secret_index", `
int f([4]int a, secret size_t i) {
	return a[i]
}
int main() { return 0 }
`, "secret"},
			{"secret_slice", `
int f([4]int a, secret size_t i) {
	v := a[i:4]
	return v[0]
}
int main() { return 0 }
`, "secret"},
			{"secret_eq", `
bool f(secret ui32 a, secret ui32 b) {
	return declassify(a == b)
}
int main() { return 0 }
`, "secret"},
			{"secret_raw_plus", `
secret ui32 f(secret ui32 a, secret ui32 b) {
	return a + b
}
int main() { return 0 }
`, "secret"},
			{"secret_bool_with_nonlit_pub", `
secret bool f(secret bool a, bool b) {
	return a & b
}
int main() { return 0 }
`, "secret"},
			{"const_secret", `
const secret ui32 K = 1
int main() { return 0 }
`, "secret"},
			{"service_secret_in_main", `
service ui32 worker(secret ui32 x) {
	return declassify(x)
}
int main() { return 0 }
`, "secret"},
			{"narrowing_cast_from_secret", `
secret ui8 narrow(secret ui32 x) {
	return secret ui8(x)
}
int main() { return 0 }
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
int as Num
T id[type T](T x) { return x }
int main() {
	Num n = id[Num](7)
	return n
}
`, nil},
			{"iface_immut_match_ptr", `
interface Readable {
	int get() immut
}
struct S {
	int v
public:
	int get() immut { return this.v }
}
int readPtr(Readable* r) { return r.get() }
int main() {
	s := S{42}
	return readPtr(&s)
}
`, nil},
			{"iface_immut_match_containers", `
interface Readable {
	int get() immut
}
struct S {
	int v
public:
	int get() immut { return this.v }
}
int readAll(Readable* r, view[S] vs) {
	_ = vs
	return r.get()
}
int main() {
	s := S{1}
	[2]S arr = [2]S{S{1}, S{2}}
	vec[S] vc = vec[S]{}
	slot[S] sl = slot[S]{}
	_ = vc
	_ = sl
	return readAll(&s, arr[0:2])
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
	int get() immut
}
struct S {
	int v
public:
	int get() { return this.v }
}
int readPtr(Readable* r) { return r.get() }
int main() {
	s := S{42}
	return readPtr(&s)
}
`, "immut"},
			// NOTE (transpiler bug): checker.go:1290 skips checkFuncDecl when
			// funcHasInterfaceParam(fd) is true, and monomorphization substitutes
			// the interface param to its concrete struct before checker.go:1414 runs.
			// As a result, checker.go:1414 ("cannot accept interface parameter") is
			// never triggered for either uncalled or called stream producers.
			{"iface_producer_by_value_param_called", `
interface Readable {
	int get() immut
}
struct S {
	int v
public:
	int get() immut { return this.v }
}
(stream[int, 4] out) gen(Readable r) {
	out <- [4]int{r.get(), 0, 0, 0}
}
int main() {
	s := S{1}
	st := gen(s)
	_ = st
	return 0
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
int main() { return 0 }
`, nil, "cyclic"},
		{"direct_recursion", `
int f(int n) { return f(n - 1) }
int main() { return f(1) }
`, nil, "recursion"},
		{"mutual_recursion", `
int a(int n) { return b(n) }
int b(int n) { return a(n) }
int main() { return a(1) }
`, nil, "recursion"},
		{"generic_recursion", `
int g[type T](T x) { return g[T](x) }
int main() { return g[int](1) }
`, nil, "recursion"},
		{"max_streams_exceeded", `
(stream[int, 4] out) p1() { out <- 1 }
(stream[int, 4] out) p2() { out <- 2 }
int main() {
	s1 := p1()
	s2 := p2()
	_ = s1
	_ = s2
	return 0
}
`, []testkit.Opt{testkit.MaxStreams(1)}, "stream"},
		{"service_main_rejected", `
service int main() { return 0 }
`, nil, "main"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testkit.CheckErrOpts(t, tc.src, tc.opts, tc.want)
		})
	}
}
