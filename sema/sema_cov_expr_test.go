package sema

import (
	"math/big"
	"strings"
	"testing"

	"karsis/syntax"
)

func semaCovCheck(t *testing.T, src string, opts Options) (*CheckedProgram, []Error) {
	t.Helper()
	fname := "test.krs"
	if opts.IsKarex {
		fname = "test.krx"
	}
	toks, lerrs := syntax.NewLexer(fname, src).Tokenize()
	if len(lerrs) > 0 {
		t.Fatalf("unexpected lex errors: %v", lerrs)
	}
	f, perrs := syntax.NewParser(fname, toks).ParseFile()
	if len(perrs) > 0 {
		t.Fatalf("unexpected parse errors: %v", perrs)
	}
	return Check([]*syntax.File{f}, opts)
}

func semaCovExpectOK(t *testing.T, src string, opts Options) {
	t.Helper()
	_, errs := semaCovCheck(t, src, opts)
	if len(errs) > 0 {
		t.Fatalf("expected no errors, got: %v", errs)
	}
}

func semaCovExpectErr(t *testing.T, src string, opts Options, substr string) {
	t.Helper()
	_, errs := semaCovCheck(t, src, opts)
	if len(errs) == 0 {
		t.Fatalf("expected error containing %q, got none", substr)
	}
	for _, e := range errs {
		if strings.Contains(e.Msg, substr) {
			return
		}
	}
	t.Fatalf("expected error containing %q, got: %v", substr, errs)
}

func TestSemaCovExprStdShiftReq(t *testing.T) {
	opts := Options{VRACheck: true}
	t.Run("shl_ok", func(t *testing.T) {
		semaCovExpectOK(t, `package main
import "ct"
void use(secret ui32 x) {
	_ = ct.shl[ui32](x, 8)
	_ = ct.rotr[ui64](secret ui64(1), 63)
}
int main() { return 0 }`, opts)
	})
	t.Run("shl_ge_width_err", func(t *testing.T) {
		semaCovExpectErr(t, `package main
import "ct"
void use(secret ui32 x) {
	_ = ct.shl[ui32](x, 32)
}
int main() { return 0 }`, opts, "shift count k < 32")
	})
	t.Run("shr_ge_width_err", func(t *testing.T) {
		semaCovExpectErr(t, `package main
import "ct"
void use(secret ui8 x) {
	_ = ct.shr[ui8](x, 8)
}
int main() { return 0 }`, opts, "shift count k < 8")
	})
	t.Run("rotl_unbounded_err", func(t *testing.T) {
		semaCovExpectErr(t, `package main
import "ct"
void use(secret ui16 x, ui8 k) {
	_ = ct.rotl[ui16](x, k)
}
int main() { return 0 }`, opts, "shift count k < 16")
	})
}

func TestSemaCovExprConversion(t *testing.T) {
	cases := []struct {
		name string
		src  string
		opts Options
		err  string
	}{
		{
			name: "secret_wrap_scalar_ok",
			src: `package main
int main() {
	ui32 x = 5
	secret ui32 s = secret(x)
	_ = s
	return 0
}`,
		},
		{
			name: "secret_wrap_already_secret_err",
			src: `package main
void use(secret ui32 x) {
	_ = secret(x)
}
int main() { return 0 }`,
			err: "cannot wrap already-secret expression",
		},
		{
			name: "secret_wrap_lvalue_array_ok",
			src: `package main
int main() {
	[4]ui8 arr = [4]ui8{1, 2, 3, 4}
	immut view[secret ui8] v = secret(arr)
	_ = v
	return 0
}`,
		},
		{
			name: "secret_wrap_rvalue_array_err",
			src: `package main
int main() {
	_ = secret([4]ui8{1, 2, 3, 4})
	return 0
}`,
			err: "cannot wrap rvalue array",
		},
		{
			name: "secret_wrap_ineligible_struct_err",
			src: `package main
struct S { i32 x }
int main() {
	S s = S{1}
	_ = secret(s)
	return 0
}`,
			err: "is not eligible for secret(...)",
		},
		{
			name: "secret_type_conv_ok",
			src: `package main
int main() {
	secret ui32 s = secret ui32(7)
	_ = s
	return 0
}`,
		},
		{
			name: "secret_type_conv_ineligible_err",
			src: `package main
struct S { i32 x }
int main() {
	S s = S{1}
	_ = secret S(s)
	return 0
}`,
			err: "is not eligible for secret conversion",
		},
		{
			name: "ctor_1arg_ok_with_contract",
			src: `package main
struct Pos {
	i32 v
public:
	Pos(i32 x) {
		require: x > 0
		this.v = x
	}
}
int main() {
	Pos p = Pos(5)
	_ = p
	return 0
}`,
			opts: Options{VRACheck: true},
		},
		{
			name: "ctor_1arg_contract_violation_err",
			src: `package main
struct Pos {
	i32 v
public:
	Pos(i32 x) {
		require: x > 0
		this.v = x
	}
}
int main() {
	Pos p = Pos(0)
	_ = p
	return 0
}`,
			opts: Options{VRACheck: true},
			err:  "VRA: require precondition not proved",
		},
		{
			name: "ctor_1arg_wrong_arity_err",
			src: `package main
struct Pair {
	i32 a
	i32 b
public:
	Pair(i32 a, i32 b) {
		this.a = a
		this.b = b
	}
}
int main() {
	Pair p = Pair(1)
	_ = p
	return 0
}`,
			err: "Pair expects 2 argument(s), got 1",
		},
		{
			name: "ctor_1arg_wrong_type_err",
			src: `package main
struct Wrap {
	i32 v
public:
	Wrap(i32 x) {
		this.v = x
	}
}
int main() {
	Wrap w = Wrap(true)
	_ = w
	return 0
}`,
			err: "cannot pass bool as parameter",
		},
		{
			name: "enum_to_int_cast_err",
			src: `package main
enum Color { RED = 0, GREEN = 1 }
int main() {
	i32 x = i32(Color.RED)
	_ = x
	return 0
}`,
			err: "cannot cast between enum and non-enum",
		},
		{
			name: "float_to_int_cast_err",
			src: `package main
int main() {
	double f = 1.5
	i32 x = i32(f)
	_ = x
	return 0
}`,
			err: "direct cast from floating-point type",
		},
		{
			name: "untyped_float_to_int_cast_err",
			src: `package main
int main() {
	i32 x = i32(1.5)
	_ = x
	return 0
}`,
			err: "direct cast from floating-point type",
		},
		{
			name: "secret_propagate_eligible_ok",
			src: `package main
void use(secret ui32 s) {
	secret ui64 w = ui64(s)
	_ = w
}
int main() { return 0 }`,
		},
		{
			name: "secret_propagate_ineligible_err",
			src: `package main
struct S { i32 x }
void use(secret ui32 s) {
	_ = S(s)
}
int main() { return 0 }`,
			err: "has no constructor",
		},
		{
			name: "nullable_unwrap_wrong_type_err",
			src: `package main
void use(i32? p) {
	if p != NIL {
		_ = i64(p)
	}
}
int main() { return 0 }`,
			err: "nullable unwrap cast",
		},
		{
			name: "nullable_unwrap_vra_unproved_ident_err",
			src: `package main
void use(i32? p) {
	_ = i32(p)
}
int main() { return 0 }`,
			opts: Options{VRACheck: true},
			err:  "requires proving p != NIL",
		},
		{
			name: "nullable_unwrap_vra_non_ident_err",
			src: `package main
i32? get() { return NIL }
int main() {
	_ = i32(get())
	return 0
}`,
			opts: Options{VRACheck: true},
			err:  "requires proving expression != NIL",
		},
		{
			name: "view_cast_char_ui8_ok",
			src: `package main
void use(view[char] vc) {
	view[ui8] vb = view[ui8](vc)
	_ = vb
}
int main() { return 0 }`,
		},
		{
			name: "view_cast_strip_secret_err",
			src: `package main
void use(view[secret ui8] vs) {
	_ = view[ui8](vs)
}
int main() { return 0 }`,
			err: "cannot strip secret qualifier in view cast",
		},
		{
			name: "view_cast_incompatible_err",
			src: `package main
void use(view[i32] vi) {
	_ = view[i64](vi)
}
int main() { return 0 }`,
			err: "view casts are only permitted between char and ui8",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err == "" {
				semaCovExpectOK(t, tc.src, tc.opts)
			} else {
				semaCovExpectErr(t, tc.src, tc.opts, tc.err)
			}
		})
	}
}

func TestSemaCovExprCompositeLit(t *testing.T) {
	cases := []struct {
		name string
		src  string
		opts Options
		err  string
	}{
		{
			name: "bitset_non_empty_err",
			src: `package main
int main() {
	bitset[8] b = bitset[8]{1}
	_ = b
	return 0
}`,
			err: "non-empty bitset composite literal",
		},
		{
			name: "nullable_non_empty_err",
			src: `package main
int main() {
	i32? p = i32?{1}
	_ = p
	return 0
}`,
			err: "non-empty nullable composite literal",
		},
		{
			name: "vec_outside_karex_err",
			src: `package main
int main() {
	vec[i32] v = vec[i32]{}
	_ = v
	return 0
}`,
			err: "only allowed in .krx Karex mode",
		},
		{
			name: "vec_karex_ok",
			src: `package main
int main() {
	vec[i32] v = vec[i32]{1, 2, 3}
	_ = v
	return 0
}`,
			opts: Options{IsKarex: true},
		},
		{
			name: "vec_karex_range_err",
			src: `package main
int main() {
	vec[i32] v = vec[i32]{1..3}
	_ = v
	return 0
}`,
			opts: Options{IsKarex: true},
			err:  "range initializer is not permitted in vec[T]",
		},
		{
			name: "vec_karex_wrong_elem_err",
			src: `package main
int main() {
	vec[i32] v = vec[i32]{true}
	_ = v
	return 0
}`,
			opts: Options{IsKarex: true},
			err:  "cannot use bool as vec element type",
		},
		{
			name: "slot_outside_karex_err",
			src: `package main
int main() {
	slot[i32] s = slot[i32]{}
	_ = s
	return 0
}`,
			err: "only allowed in .krx Karex mode",
		},
		{
			name: "slot_karex_non_empty_err",
			src: `package main
int main() {
	slot[i32] s = slot[i32]{1}
	_ = s
	return 0
}`,
			opts: Options{IsKarex: true},
			err:  "slot[T]{} literal must be empty",
		},
		{
			name: "enum_zero_init_without_zero_err",
			src: `package main
enum NonZero { A = 1, B = 2 }
int main() {
	NonZero e = NonZero{}
	_ = e
	return 0
}`,
			err: "no enumerator with value 0",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err == "" {
				semaCovExpectOK(t, tc.src, tc.opts)
			} else {
				semaCovExpectErr(t, tc.src, tc.opts, tc.err)
			}
		})
	}
}

func TestSemaCovExprArrayCompositeLit(t *testing.T) {
	cases := []struct {
		name string
		src  string
		opts Options
		err  string
	}{
		{
			name: "enum_array_no_zero_err",
			src: `package main
enum NZ { A = 1, B = 2 }
int main() {
	[2]NZ arr = [2]NZ{}
	_ = arr
	return 0
}`,
			err: "cannot zero-initialize enum array element",
		},
		{
			name: "struct_array_has_ctor_err",
			src: `package main
struct C {
	i32 x
public:
	C(i32 v) { this.x = v }
}
int main() {
	[2]C arr = [2]C{}
	_ = arr
	return 0
}`,
			err: "cannot default-construct array element",
		},
		{
			name: "range_desc_ok",
			src: `package main
int main() {
	[3]i32 arr = [3]i32{3..1}
	_ = arr
	return 0
}`,
		},
		{
			name: "range_wrong_span_err",
			src: `package main
int main() {
	[4]i32 arr = [4]i32{1..3}
	_ = arr
	return 0
}`,
			err: "produces 3 element(s), expected 4",
		},
		{
			name: "range_non_const_err",
			src: `package main
void use(i32 n) {
	[3]i32 arr = [3]i32{1..n}
	_ = arr
}
int main() { return 0 }`,
			err: "bounds must be compile-time constants",
		},
		{
			name: "range_wrong_types_err",
			src: `package main
int main() {
	[3]i32 arr = [3]i32{true..false}
	_ = arr
	return 0
}`,
			err: "cannot use bool as array element type",
		},
		{
			name: "single_elem_wrong_len_err",
			src: `package main
int main() {
	[3]i32 arr = [3]i32{1}
	_ = arr
	return 0
}`,
			err: "has 1 element, expected 3",
		},
		{
			name: "single_elem_wrong_type_err",
			src: `package main
int main() {
	[1]i32 arr = [1]i32{true}
	_ = arr
	return 0
}`,
			err: "cannot use bool as array element type",
		},
		{
			name: "multi_elem_wrong_type_and_count_err",
			src: `package main
int main() {
	[3]i32 arr = [3]i32{1, true}
	_ = arr
	return 0
}`,
			err: "cannot use bool as array element type",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err == "" {
				semaCovExpectOK(t, tc.src, tc.opts)
			} else {
				semaCovExpectErr(t, tc.src, tc.opts, tc.err)
			}
		})
	}
}

func TestSemaCovExprUnaryAndAddressOf(t *testing.T) {
	cases := []struct {
		name string
		src  string
		opts Options
		err  string
	}{
		{
			name: "neg_lit_secret_hint_err",
			src: `package main
int main() {
	secret i32 x = -1
	_ = x
	return 0
}`,
			err: "unary '-' on secret type is prohibited",
		},
		{
			name: "neg_lit_unsigned_hint_err",
			src: `package main
int main() {
	ui32 x = -1
	_ = x
	return 0
}`,
			err: "unary '-' on unsigned integer type",
		},
		{
			name: "neg_lit_overflow_signed_err",
			src: `package main
int main() {
	i8 x = -129
	_ = x
	return 0
}`,
			err: "overflows type i8",
		},
		{
			name: "bang_non_bool_err",
			src: `package main
int main() {
	_ = !5
	return 0
}`,
			err: "logical '!' requires a bool operand",
		},
		{
			name: "bang_secret_bool_ok",
			src: `package main
void use(secret bool b) {
	secret bool r = !b
	_ = r
}
int main() { return 0 }`,
		},
		{
			name: "minus_secret_var_err",
			src: `package main
void use(secret i32 x) {
	_ = -x
}
int main() { return 0 }`,
			err: "unary '-' on secret type is prohibited",
		},
		{
			name: "minus_unsigned_var_err",
			src: `package main
void use(ui32 x) {
	_ = -x
}
int main() { return 0 }`,
			err: "unary '-' on unsigned integer type",
		},
		{
			name: "plus_non_numeric_err",
			src: `package main
int main() {
	_ = +true
	return 0
}`,
			err: "unary '+' requires a numeric operand",
		},
		{
			name: "plus_numeric_ok",
			src: `package main
int main() {
	i32 x = +5
	_ = x
	return 0
}`,
		},
		{
			name: "tilde_non_bitset_err",
			src: `package main
int main() {
	i32 x = 5
	_ = ~x
	return 0
}`,
			err: "bitwise complement '~' is prohibited",
		},
		{
			name: "tilde_bitset_ok",
			src: `package main
int main() {
	bitset[8] b = bitset[8]{}
	bitset[8] c = ~b
	_ = c
	return 0
}`,
		},
		{
			name: "addr_immut_var_ok",
			src: `package main
const i32 G = 10
int main() {
	immut i32 x = 5
	immut i32* p1 = &x
	immut i32* p2 = &G
	_ = p1
	_ = p2
	return 0
}`,
		},
		{
			name: "addr_vec_elem_field_err",
			src: `package main
struct S { i32 x }
void use(vec[S] v) {
	_ = &v[0].x
}
int main() { return 0 }`,
			opts: Options{IsKarex: true},
			err:  "cannot take address of field of vec/slot element",
		},
		{
			name: "addr_vec_elem_err",
			src: `package main
void use(vec[i32] v) {
	_ = &v[0]
}
int main() { return 0 }`,
			opts: Options{IsKarex: true},
			err:  "cannot take address of element of vec",
		},
		{
			name: "addr_bitset_elem_err",
			src: `package main
int main() {
	bitset[8] b = bitset[8]{}
	_ = &b[0]
	return 0
}`,
			err: "cannot take address of element of bitset",
		},
		{
			name: "addr_immut_array_elem_ok",
			src: `package main
void use(immut [4]i32 a) {
	immut i32* p = &a[0]
	_ = p
}
int main() { return 0 }`,
		},
		{
			name: "addr_this_immut_method_ok",
			src: `package main
struct S {
	i32 x
public:
	i32 get() immut {
		immut S* p = &this
		_ = p
		return this.x
	}
}
int main() { return 0 }`,
		},
		{
			name: "addr_this_box_method_err",
			src: `package main
box B {
	i32 x
public:
	void bad() {
		_ = &this
	}
}
int main() { return 0 }`,
			err: "cannot take address of 'this' inside box method",
		},
		{
			name: "addr_non_lvalue_err",
			src: `package main
int main() {
	_ = &123
	return 0
}`,
			err: "cannot take address of non-lvalue",
		},
		{
			name: "addr_nullable_err",
			src: `package main
void use(i32? p) {
	_ = &p
}
int main() { return 0 }`,
			err: "address of nullable type",
		},
		{
			name: "addr_pointer_err",
			src: `package main
void use(i32* p) {
	_ = &p
}
int main() { return 0 }`,
			err: "address of pointer type",
		},
		{
			name: "addr_view_err",
			src: `package main
void use(view[i32] v) {
	_ = &v
}
int main() { return 0 }`,
			err: "address of second-class type",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err == "" {
				semaCovExpectOK(t, tc.src, tc.opts)
			} else {
				semaCovExpectErr(t, tc.src, tc.opts, tc.err)
			}
		})
	}
}

func TestSemaCovExprIndexExpr(t *testing.T) {
	cases := []struct {
		name string
		src  string
		opts Options
		err  string
	}{
		{
			name: "secret_index_err",
			src: `package main
void use([4]i32 a, secret size_t i) {
	_ = a[i]
}
int main() { return 0 }`,
			err: "secret index expression is prohibited",
		},
		{
			name: "slot_non_handle_index_err",
			src: `package main
void use(slot[i32] s) {
	_ = s[0]
}
int main() { return 0 }`,
			opts: Options{IsKarex: true},
			err:  "slot index must be slotHandle",
		},
		{
			name: "non_int_index_err",
			src: `package main
void use([4]i32 a) {
	_ = a[true]
}
int main() { return 0 }`,
			err: "index expression must be an integer type",
		},
		{
			name: "ptr_to_non_array_err",
			src: `package main
void use(i32* p) {
	_ = p[0]
}
int main() { return 0 }`,
			err: "cannot index pointer type",
		},
		{
			name: "bitset_index_ok",
			src: `package main
int main() {
	bitset[8] b = bitset[8]{}
	bool x = b[0]
	_ = x
	return 0
}`,
		},
		{
			name: "non_indexable_err",
			src: `package main
int main() {
	i32 x = 5
	_ = x[0]
	return 0
}`,
			err: "cannot index type int",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err == "" {
				semaCovExpectOK(t, tc.src, tc.opts)
			} else {
				semaCovExpectErr(t, tc.src, tc.opts, tc.err)
			}
		})
	}
}

func TestSemaCovExprMetalMethod(t *testing.T) {
	metalOpts := Options{Metal: true}
	t.Run("metal_addr_and_threadpool_ok", func(t *testing.T) {
		semaCovExpectOK(t, `package main
import "metal"
void worker() {}
void use(metal.ThreadPool tp, metal.PhysAddr pa, metal.VirtAddr va) {
	tp.switchTo(0, 1)
	tp.markRunning(0)
	tp.initSlot[worker](0, 4096)
	ui64 p = pa.value()
	_ = p
	metal.PageFrame? pf = pa.toPageFrame()
	if pf != NIL {
		ui64 fv = pf.value()
		metal.PhysAddr back = pf.toPhysAddr()
		_ = fv
		_ = back
	}
	ui64 vv = va.value()
	bool al = va.isPageAligned()
	_ = vv
	_ = al
}
int main() { return 0 }`, metalOpts)
	})
	t.Run("threadpool_initslot_missing_targ_err", func(t *testing.T) {
		semaCovExpectErr(t, `package main
import "metal"
void use(metal.ThreadPool tp) {
	tp.initSlot(0, 4096)
}
int main() { return 0 }`, metalOpts, "requires 1 type argument")
	})
}

func TestSemaCovExprResolveTypeArgsAndDeduce(t *testing.T) {
	t.Run("std_const_and_val_type_args", func(t *testing.T) {
		semaCovExpectOK(t, `package main
import "metal"
struct Holder[size_t N, bool Flag] {
	i32 x
}
int main() {
	Holder[metal.PAGE_SIZE, true] h = Holder[metal.PAGE_SIZE, true]{1}
	_ = h
	return 0
}`, Options{Metal: true})
	})
	t.Run("non_const_val_arg_err", func(t *testing.T) {
		semaCovExpectErr(t, `package main
struct Buf[size_t N] { i32 x }
void use(size_t n) {
	Buf[n] b = Buf[n]{1}
	_ = b
}
int main() { return 0 }`, Options{}, "must be a compile-time constant")
	})
	t.Run("deduce_missing_type_and_const_err", func(t *testing.T) {
		c := &Checker{prog: &CheckedProgram{}}
		eEnum := &Type{Kind: Enum, Name: "Mode", EnumInfo: &EnumType{}}
		tps := []syntax.TypeParam{
			{Name: "T", IsType: true},
			{Name: "N", IsType: false},
			{Name: "U", IsType: true},
			{Name: "B", IsType: false},
			{Name: "E", IsType: false},
			{Name: "K", IsType: false},
		}
		prefix := []GenArg{
			{IsType: true, Type: TI32},
			{HasInt: true, IntVal: big.NewInt(4)},
			{IsType: true, Type: TBool},
			{HasB: true, BoolV: true},
			{EnumT: eEnum, EnumM: "A"},
		}
		out := c.deduceGenericTypeArgs("fn", tps, nil, prefix, nil, syntax.Pos{})
		if len(out) != 6 {
			t.Fatalf("expected 6 deduced args, got %d", len(out))
		}
		if len(c.errors) != 1 || !strings.Contains(c.errors[0].Msg, "cannot deduce const parameter K") {
			t.Fatalf("expected missing const error, got %v", c.errors)
		}

		c2 := &Checker{prog: &CheckedProgram{}}
		out2 := c2.deduceGenericTypeArgs("fn2", []syntax.TypeParam{{Name: "T", IsType: true}}, nil, nil, nil, syntax.Pos{})
		if len(out2) != 1 || out2[0].Type != TInvalid {
			t.Fatalf("expected TInvalid fallback, got %+v", out2)
		}
		if len(c2.errors) != 1 || !strings.Contains(c2.errors[0].Msg, "cannot deduce type parameter T") {
			t.Fatalf("expected missing type error, got %v", c2.errors)
		}
	})
}

func TestSemaCovExprHelpersDirect(t *testing.T) {
	t.Run("enumHasZero", func(t *testing.T) {
		if enumHasZero(nil) {
			t.Fatal("nil enum must return false")
		}
		if !enumHasZero(&EnumType{Members: []EnumMemberInfo{{Name: "Z", Value: 0}}}) {
			t.Fatal("expected true for enum with 0")
		}
		if enumHasZero(&EnumType{Members: []EnumMemberInfo{{Name: "A", Value: 1}}}) {
			t.Fatal("expected false for enum without 0")
		}
	})

	t.Run("ctorSig", func(t *testing.T) {
		c := &Checker{prog: &CheckedProgram{}}
		if ps, cs := c.ctorSig(nil); ps != nil || cs != nil {
			t.Fatalf("expected nil, nil for nil StructInstance")
		}
		if ps, cs := c.ctorSig(&StructInstance{}); ps != nil || cs != nil {
			t.Fatalf("expected nil, nil for empty StructInstance")
		}
		decl := &syntax.StructDecl{
			Name: "S",
			Ctor: &syntax.CtorDecl{
				Params: []syntax.Param{{Name: "a", Type: &syntax.NamedType{Name: "i32"}}},
				Body:   syntax.FnBlock{},
			},
		}
		cached := &StructInstance{
			Decl:       decl,
			CtorParams: []ParamInfo{{Name: "a", Type: TI32}},
		}
		if ps, _ := c.ctorSig(cached); len(ps) != 1 || ps[0].Name != "a" {
			t.Fatalf("expected cached ctor params, got %+v", ps)
		}
		uncached := &StructInstance{Decl: decl}
		if ps, _ := c.ctorSig(uncached); len(ps) != 1 || ps[0].Name != "a" {
			t.Fatalf("expected resolved ctor params, got %+v", ps)
		}
	})

	t.Run("substType", func(t *testing.T) {
		if substType(nil, nil) != nil {
			t.Fatal("expected nil")
		}
		gp := &Type{Kind: GenericParam, Name: "T"}
		gpSec := &Type{Kind: GenericParam, Name: "T", IsSecret: true}
		gpUnk := &Type{Kind: GenericParam, Name: "U"}
		env := map[string]*Type{"T": TI32}

		if got := substType(gp, env); got != TI32 {
			t.Fatalf("expected TI32, got %v", got)
		}
		if got := substType(gpSec, env); !got.IsSecret || got.Kind != I32 {
			t.Fatalf("expected secret i32, got %v", got)
		}
		if got := substType(gpUnk, env); got != gpUnk {
			t.Fatalf("expected unchanged generic param, got %v", got)
		}
		if got := substType(MakeView(gp, true), env); got.Kind != View || got.Elem != TI32 || !got.IsImmut {
			t.Fatalf("bad View subst: %v", got)
		}
		if got := substType(MakePointer(gp, false), env); got.Kind != Pointer || got.Elem != TI32 {
			t.Fatalf("bad Pointer subst: %v", got)
		}
		if got := substType(MakeNullable(gp), env); got.Kind != Nullable || got.Elem != TI32 {
			t.Fatalf("bad Nullable subst: %v", got)
		}
		if got := substType(MakeArray(gp, 4), env); got.Kind != Array || got.Elem != TI32 || got.Len != 4 {
			t.Fatalf("bad Array subst: %v", got)
		}
		if got := substType(MakeStream(gp, 2), env); got.Kind != Stream || got.Elem != TI32 || got.Len != 2 {
			t.Fatalf("bad Stream subst: %v", got)
		}
		if got := substType(MakeVec(gp, false), env); got.Kind != Vec || got.Elem != TI32 {
			t.Fatalf("bad Vec subst: %v", got)
		}
		if got := substType(MakeSlot(gp, true), env); got.Kind != Slot || got.Elem != TI32 || !got.IsImmut {
			t.Fatalf("bad Slot subst: %v", got)
		}
		stEmpty := &Type{Kind: Struct, Name: "Plain"}
		if got := substType(stEmpty, env); got != stEmpty {
			t.Fatalf("expected same struct with 0 genargs")
		}
		stUnchanged := &Type{Kind: Struct, Name: "Fixed", GenArgs: []GenArg{{IsType: true, Type: TBool}, {HasInt: true, IntVal: big.NewInt(3)}}}
		if got := substType(stUnchanged, env); got != stUnchanged {
			t.Fatalf("expected same struct when unchanged")
		}
		stChanged := &Type{Kind: Box, Name: "Wrap", GenArgs: []GenArg{{IsType: true, Type: gp}, {HasInt: true, IntVal: big.NewInt(2)}}}
		if got := substType(stChanged, env); got == stChanged || got.GenArgs[0].Type != TI32 || got.GenArgs[1].IntVal.Int64() != 2 {
			t.Fatalf("bad Box subst: %+v", got)
		}
		if got := substType(TI32, env); got != TI32 {
			t.Fatalf("expected primitive unchanged")
		}
	})
}

func TestSemaCovExprDirectBranches(t *testing.T) {
	newChecker := func() *Checker {
		return &Checker{
			prog: &CheckedProgram{
				ExprTypes:   make(map[syntax.Expr]*Type),
				CallTargets: make(map[*syntax.CallExpr]*CallTarget),
			},
			structCache: make(map[string]*StructInstance),
			enumCache:   make(map[string]*EnumInstance),
			globalCache: make(map[string]*GlobalInstance),
			imports:     make(map[string]string),
		}
	}

	t.Run("checkConversionExpr_ctor_and_secret", func(t *testing.T) {
		c := newChecker()
		stInfo := &StructType{HasCtor: true}
		stType := &Type{Kind: Struct, Name: "Wrap", StructInfo: stInfo}
		si := &StructInstance{
			Type:       stType,
			CName:      "Wrap",
			CtorParams: []ParamInfo{{Name: "a", Type: TI32}},
			Decl: &syntax.StructDecl{
				Name: "Wrap",
				Ctor: &syntax.CtorDecl{
					Params: []syntax.Param{{Name: "a", Type: &syntax.NamedType{Name: "i32"}}},
					Body:   syntax.FnBlock{},
				},
			},
		}
		c.structCache[stType.Canonical()] = si
		sc := &scope{vars: map[string]*varBinding{}}
		c.checkConversionExpr(&syntax.ConversionExpr{
			Type: &syntax.NamedType{Name: "Wrap"},
			Expr: &syntax.IntLitExpr{Lexeme: "5"},
		}, sc, nil)

		// Wrong arg count (2-arg ctor invoked via ConversionExpr)
		si.CtorParams = append(si.CtorParams, ParamInfo{Name: "b", Type: TI32})
		si.Decl.Ctor.Params = append(si.Decl.Ctor.Params, syntax.Param{Name: "b", Type: &syntax.NamedType{Name: "i32"}})
		c.checkConversionExpr(&syntax.ConversionExpr{
			Type: &syntax.NamedType{Name: "Wrap"},
			Expr: &syntax.IntLitExpr{Lexeme: "5"},
		}, sc, nil)
		// Non-eligible secret propagation
		stPlain := &Type{Kind: Struct, Name: "Plain", StructInfo: &StructType{}}
		c.structCache[stPlain.Canonical()] = &StructInstance{Type: stPlain}
		sc.vars["sec"] = &varBinding{Name: "sec", Type: MakeSecret(TUI32)}
		c.checkConversionExpr(&syntax.ConversionExpr{
			Type: &syntax.NamedType{Name: "Plain"},
			Expr: &syntax.IdentExpr{Name: "sec"},
		}, sc, nil)
	})

	t.Run("checkArrayCompositeLit_multi_range", func(t *testing.T) {
		c := newChecker()
		sc := &scope{vars: map[string]*varBinding{}}
		arrT := MakeArray(TI32, 3)
		c.checkArrayCompositeLit(&syntax.CompositeLitExpr{
			Elems: []syntax.Expr{
				&syntax.RangeExpr{Low: &syntax.IntLitExpr{Lexeme: "1"}, High: &syntax.IntLitExpr{Lexeme: "2"}},
				&syntax.IntLitExpr{Lexeme: "3"},
			},
		}, arrT, sc, nil)
		if len(c.errors) == 0 || !strings.Contains(c.errors[0].Msg, "range initializer cannot be combined") {
			t.Fatalf("expected range combine error, got %v", c.errors)
		}
	})

	t.Run("checkIndexExpr_ptr_to_array", func(t *testing.T) {
		c := newChecker()
		sc := &scope{vars: map[string]*varBinding{
			"pa": {Name: "pa", Type: MakePointer(MakeArray(TI32, 4), true)},
		}}
		rets := c.checkIndexExpr(&syntax.IndexExpr{
			Target: &syntax.IdentExpr{Name: "pa"},
			Index:  &syntax.IntLitExpr{Lexeme: "0"},
		}, sc, nil)
		if len(rets) != 1 || rets[0].Kind != I32 || !rets[0].IsImmut {
			t.Fatalf("expected immut i32, got %+v", rets)
		}
	})
}
