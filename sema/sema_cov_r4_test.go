package sema

import (
	"math/big"
	"strings"
	"testing"

	"karsis/syntax"
)

// 1. tiled / validateTiledElem / isTiledElem
func TestSemaCovR4Tiled(t *testing.T) {
	t.Run("valid_flat_tiled_array_vec_slot", func(t *testing.T) {
		semaCovExpectOK(t, `package main
struct Vec3 { f32 x; f32 y; f32 z }
fn use(tiled [4]Vec3 arr) {
	arr[0].x = 1.0
}
fn main() i32 { return 0 }`, Options{})
		semaCovExpectOK(t, `package main
struct Vec3 { f32 x; f32 y; f32 z }
fn use(tiled vec[Vec3] v, tiled slot[Vec3] s) {
	_ = v
	_ = s
}
fn main() i32 { return 0 }`, Options{IsKarex: true})
	})

	t.Run("non_struct_element", func(t *testing.T) {
		semaCovExpectErr(t, `package main
fn use(tiled [4]i32 arr) { _ = arr }
fn main() i32 { return 0 }`, Options{}, "must be a flat struct")
	})

	t.Run("struct_with_secret", func(t *testing.T) {
		semaCovExpectErr(t, `package main
struct Keyed { secret u32 k; u32 v }
fn use(tiled [4]Keyed arr) { _ = arr }
fn main() i32 { return 0 }`, Options{}, "containing secret fields")
	})

	t.Run("direct_disallowed_fields", func(t *testing.T) {
		cases := []struct {
			name string
			src  string
			opts Options
		}{
			{"vec", `package main
struct Bad { vec[i32] xs }
fn use(tiled vec[Bad] v) { _ = v }
fn main() i32 { return 0 }`, Options{IsKarex: true}},
			{"slot", `package main
struct Bad { slot[i32] xs }
fn use(tiled vec[Bad] v) { _ = v }
fn main() i32 { return 0 }`, Options{IsKarex: true}},
			{"stream", `package main
struct Bad { stream[u8, 4] s }
fn use(tiled [2]Bad a) { _ = a }
fn main() i32 { return 0 }`, Options{}},
			{"view", `package main
struct Bad { view[u8] v }
fn use(tiled [2]Bad a) { _ = a }
fn main() i32 { return 0 }`, Options{}},
			{"ptr", `package main
struct Bad { i32* p }
fn use(tiled [2]Bad a) { _ = a }
fn main() i32 { return 0 }`, Options{}},
			{"box", `package main
box B { i32 x }
struct Bad { B b }
fn use(tiled [2]Bad a) { _ = a }
fn main() i32 { return 0 }`, Options{}},
			{"interface", `package main
interface Reader { fn read() i32 }
struct Bad { Reader r }
fn use(tiled [2]Bad a) { _ = a }
fn main() i32 { return 0 }`, Options{}},
			{"nested_tiled", `package main
struct Inner { f32 x }
struct Bad { tiled [2]Inner a }
fn use(tiled [2]Bad b) { _ = b }
fn main() i32 { return 0 }`, Options{}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				semaCovExpectErr(t, tc.src, tc.opts, "unsupported type")
			})
		}
	})

	t.Run("nested_struct_containing_vec_and_array", func(t *testing.T) {
		semaCovExpectErr(t, `package main
struct Inner { vec[i32] xs }
struct Outer { Inner in }
fn use(tiled vec[Outer] v) { _ = v }
fn main() i32 { return 0 }`, Options{IsKarex: true}, "unsupported type")

		semaCovExpectErr(t, `package main
struct Inner { i32* p }
struct Outer { [2]Inner ins }
fn use(tiled [2]Outer a) { _ = a }
fn main() i32 { return 0 }`, Options{}, "unsupported type")
	})

	t.Run("validateTiledElem_cycle_guard", func(t *testing.T) {
		c := newCovTypesChecker(Options{})
		s := &Type{Kind: Struct, Name: "Node", StructInfo: &StructType{}}
		s.StructInfo.Fields = []StructField{{Name: "self", Type: s}, {Name: "x", Type: TI32}}
		c.validateTiledElem(syntax.Pos{}, s, "array")
		if len(c.errors) != 0 {
			t.Fatalf("expected no errors for cyclic struct without disallowed fields, got %v", c.errors)
		}
	})

	t.Run("address_of_tiled_elem_and_field_blocked", func(t *testing.T) {
		semaCovExpectErr(t, `package main
struct Vec3 { f32 x; f32 y }
fn use(tiled [4]Vec3 arr) {
	Vec3* p = &arr[0]
	_ = p
}
fn main() i32 { return 0 }`, Options{}, "tiled")
		semaCovExpectErr(t, `package main
struct Vec3 { f32 x; f32 y }
fn use(tiled [4]Vec3 arr) {
	f32* p = &arr[0].x
	_ = p
}
fn main() i32 { return 0 }`, Options{}, "tiled")
	})
}

// 2. sanitizePkgSeg / EncodePkgPath / Canonical / meta / FitsInt
func TestSemaCovR4TypesEncoding(t *testing.T) {
	t.Run("encode_pkg_path_special_chars_and_no_collision", func(t *testing.T) {
		if got := EncodePkgPath("std/io"); got != "2_3std_2io" {
			t.Fatalf("EncodePkgPath(std/io) = %q, want 2_3std_2io", got)
		}
		if got := EncodePkgPath(""); got != "1_4main" {
			t.Fatalf("EncodePkgPath(\"\") = %q, want 1_4main", got)
		}
		a := EncodePkgPath("a_x2db")
		b := EncodePkgPath("a-b")
		if a == b {
			t.Fatalf("collision: EncodePkgPath(a_x2db) == EncodePkgPath(a-b) == %q", a)
		}
		// Ensure distinct encodings for dots, hyphens, @, and mixed _ and -.
		inputs := []string{"foo.bar", "foo-bar", "foo@bar", "foo_bar", "foo_x2dbar", "a_b-c"}
		seen := map[string]string{}
		for _, in := range inputs {
			enc := EncodePkgPath(in)
			if prev, dup := seen[enc]; dup {
				t.Fatalf("collision between %q and %q -> %q", prev, in, enc)
			}
			seen[enc] = in
			// Sanitized segment should only contain [A-Za-z0-9_].
			for i := 0; i < len(enc); i++ {
				ch := enc[i]
				if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_') {
					t.Fatalf("EncodePkgPath(%q) contains non-ident char %q in %q", in, ch, enc)
				}
			}
		}
	})

	t.Run("canonical_tiled_libprefix_genericparam", func(t *testing.T) {
		tiled := &Type{Kind: Struct, PkgPath: EncodePkgPath("main"), Name: "V", Tiled: true}
		if got := tiled.Canonical(); !strings.HasPrefix(got, "TILED_") {
			t.Fatalf("tiled.Canonical() = %q, want TILED_ prefix", got)
		}
		withLib := &Type{Kind: Struct, LibPrefix: "ext", PkgPath: EncodePkgPath("dep"), Name: "S"}
		if got := withLib.Canonical(); !strings.HasPrefix(got, "ext_") {
			t.Fatalf("withLib.Canonical() = %q, want ext_ prefix", got)
		}
		gp := &Type{Kind: GenericParam, Name: "Elem"}
		if got := gp.Canonical(); got != "TP_4Elem" {
			t.Fatalf("GenericParam.Canonical() = %q, want TP_4Elem", got)
		}
		var nilT *Type
		if got := nilT.Canonical(); got != "void" {
			t.Fatalf("nil.Canonical() = %q, want void", got)
		}
	})

	t.Run("meta_out_of_range", func(t *testing.T) {
		if m := Kind(-1).meta(); m.name != "<invalid>" {
			t.Fatalf("Kind(-1).meta() = %+v, want Invalid meta", m)
		}
		if m := Kind(9999).meta(); m.name != "<invalid>" {
			t.Fatalf("Kind(9999).meta() = %+v, want Invalid meta", m)
		}
	})

	t.Run("fits_int_on_non_int", func(t *testing.T) {
		v := big.NewInt(1)
		for _, typ := range []*Type{nil, TFloat, TDouble, TVoid, MakeView(TUI8, false)} {
			if typ.FitsInt(v) {
				t.Fatalf("(%v).FitsInt(1) = true, want false", typ)
			}
		}
	})
}

// 3. time.Cancel and cold flag
func TestSemaCovR4TimeCancelAndCold(t *testing.T) {
	t.Run("freestanding_cancel_allowed_hosted_rejected", func(t *testing.T) {
		semaCovExpectOK(t, `package main
import std/time
import std/atomic
fn check(atomic.Bool flag) bool {
	time.Cancel c0 = time.cancelNone()
	time.Deadline dl = time.Deadline(0)
	time.Cancel c1 = time.cancelWithDeadline(dl)
	time.Cancel c2 = time.cancelWithFlag(dl, &flag)
	return c0.cancelled() || c1.cancelled() || c2.cancelled()
}
fn main() i32 { return 0 }`, Options{Metal: true})

		for _, method := range []string{"expired()", "done()", "remaining()"} {
			semaCovExpectErr(t, `package main
import std/time
fn use(time.Cancel c) {
	_ = c.`+method+`
}
fn main() i32 { return 0 }`, Options{Metal: true}, "metal")
		}
	})

	t.Run("hosted_cancel_all_methods", func(t *testing.T) {
		semaCovExpectOK(t, `package main
import std/time
import std/atomic
fn check(atomic.Bool flag) bool {
	time.Deadline dl = time.after(time.Duration(10))
	time.Cancel c = time.cancelWithFlag(dl, &flag)
	rem, ok := c.remaining()
	_ = rem
	_ = ok
	return c.cancelled() || c.expired() || c.done()
}
fn main() i32 { return 0 }`, Options{})
	})

	t.Run("cold_field_flag", func(t *testing.T) {
		prog, errs := semaCovCheck(t, `package main
struct Entry {
	i32 hot
	cold i32 rarely
}
fn main() i32 {
	Entry e = Entry{}
	_ = e
	return 0
}`, Options{})
		if len(errs) > 0 {
			t.Fatalf("unexpected errors: %v", errs)
		}
		si := prog.StructsByName["Entry"]
		if si == nil || si.Type == nil || si.Type.StructInfo == nil {
			t.Fatalf("missing Entry struct")
		}
		var hotCold, rarelyCold bool
		for _, f := range si.Type.StructInfo.Fields {
			if f.Name == "hot" {
				hotCold = f.Cold
			}
			if f.Name == "rarely" {
				rarelyCold = f.Cold
			}
		}
		if hotCold || !rarelyCold {
			t.Fatalf("expected hot.Cold=false, rarely.Cold=true; got %v, %v", hotCold, rarelyCold)
		}
	})
}

// 4. Generics
func TestSemaCovR4Generics(t *testing.T) {
	t.Run("resolveTypeArgs_qualified_const_bool_enum", func(t *testing.T) {
		semaCovExpectOK(t, `package main
const i32 N = 4
enum Mode { Fast, Slow }
struct Holder[i32 K, bool Flag] {
	[K]i32 data
}
fn main() i32 {
	Holder[N, true] h = Holder[N, true]{}
	_ = h
	return 0
}`, Options{})

		depProg, derrs := semaCovCheck(t, `package cfg
pub const i32 SIZE = 8`, Options{})
		if len(derrs) > 0 {
			t.Fatalf("dep errors: %v", derrs)
		}
		opts := Options{ImportedPkgs: map[string]*CheckedProgram{"cfg": depProg}}
		semaCovExpectOK(t, `package main
import "cfg"
struct Buf[i32 N] { [N]u8 b }
fn main() i32 {
	Buf[cfg.SIZE] buf = Buf[cfg.SIZE]{}
	_ = buf
	return 0
}`, opts)
	})

	t.Run("deduceFromPair_all_branches", func(t *testing.T) {
		tp := &Type{Kind: GenericParam, Name: "T"}
		secTP := &Type{Kind: GenericParam, Name: "T", IsSecret: true}

		// secret param with secret arg strips secret
		env := map[string]*Type{}
		deduceFromPair(secTP, MakeSecret(TUI32), env, nil)
		if !Equal(env["T"], TUI32) {
			t.Fatalf("got %v, want ui32", env["T"])
		}
		// secret param with non-secret arg is ignored
		env = map[string]*Type{}
		deduceFromPair(secTP, TUI32, env, nil)
		if _, ok := env["T"]; ok {
			t.Fatalf("expected no deduction for secret param with non-secret arg")
		}
		// untyped arg ignored
		deduceFromPair(tp, &Type{Kind: UntypedInt}, env, nil)
		if _, ok := env["T"]; ok {
			t.Fatalf("expected no deduction for UntypedInt")
		}
		// conflict callback invoked
		conflictCalled := false
		env = map[string]*Type{"T": TI32}
		deduceFromPair(tp, TI64, env, func(name string, prev, cur *Type) {
			conflictCalled = name == "T" && Equal(prev, TI32) && Equal(cur, TI64)
		})
		if !conflictCalled {
			t.Fatalf("expected conflict callback to be called")
		}
		// UntypedString -> view[T] does not force TChar
		env = map[string]*Type{}
		deduceFromPair(MakeView(tp, false), &Type{Kind: UntypedString}, env, nil)
		if _, ok := env["T"]; ok {
			t.Fatalf("expected UntypedString not to force view[T] element type")
		}
		// view[T] with view[ui8] deduces ui8
		deduceFromPair(MakeView(tp, false), MakeView(TUI8, true), env, nil)
		if !Equal(env["T"], TUI8) {
			t.Fatalf("got %v, want ui8", env["T"])
		}
		// ptr[T] with ptr[i16] deduces i16
		env = map[string]*Type{}
		deduceFromPair(MakePointer(tp, false), MakePointer(TI16, false), env, nil)
		if !Equal(env["T"], TI16) {
			t.Fatalf("got %v, want i16", env["T"])
		}
	})

	t.Run("checkIdentExpr_moved_stream_and_non_type_generic", func(t *testing.T) {
		semaCovExpectErr(t, `package main
fn consume(stream[u8, 4] s) { _ = s }
fn use(stream[u8, 4] s) {
	consume(s)
	consume(s)
}
fn main() i32 { return 0 }`, Options{}, "moved")

		// Verify using a type param as a value is rejected.
		semaCovExpectErr(t, `package main
fn g[type T]() {
	i32 x = T
	_ = x
}
fn main() i32 {
	g[i32]()
	return 0
}`, Options{}, "undefined")
	})

	t.Run("buildMethodInst_secret_method_on_generic_struct", func(t *testing.T) {
		prog, errs := semaCovCheck(t, `package main
struct Boxed[type T] {
	T v
	fn get() secret T { return secret T(this.v) }
}
fn main() i32 {
	Boxed[u32] b = Boxed[u32]{}
	secret u32 x = b.get()
	_ = x
	return 0
}`, Options{})
		if len(errs) > 0 {
			t.Fatalf("unexpected errors: %v", errs)
		}
		foundSecret := false
		for _, si := range prog.Structs {
			for _, mi := range si.Methods {
				if mi.Name == "get" && len(mi.Returns) == 1 && mi.Returns[0].Type != nil && mi.Returns[0].Type.IsSecret {
					foundSecret = true
				}
			}
		}
		if !foundSecret {
			t.Fatalf("expected secret method instance get() on Boxed[ui32]")
		}
	})

	t.Run("findStructInst_missing_cross_pkg", func(t *testing.T) {
		c := newCovTypesChecker(Options{
			ImportedPkgs: map[string]*CheckedProgram{
				"nilpkg": nil,
				"dep": {
					Structs: []*StructInstance{{Type: &Type{Kind: Struct, PkgPath: EncodePkgPath("dep"), Name: "Other"}}},
				},
			},
		})
		if si, ok := c.findStructInst("nonexistent_key"); ok || si != nil {
			t.Fatalf("expected miss, got %v %v", si, ok)
		}
	})
}

// 5. checkConversionExpr edge cases & checkVarDecl
func TestSemaCovR4ConvAndVarDecl(t *testing.T) {
	t.Run("conversion_edge_cases", func(t *testing.T) {
		semaCovExpectErr(t, `package main
enum E { A, B }
fn main() i32 {
	i32 x = i32(E.A)
	_ = x
	return 0
}`, Options{}, "enum")
		semaCovExpectErr(t, `package main
fn main() i32 {
	f32 f = 1.5
	i32 x = i32(f)
	_ = x
	return 0
}`, Options{}, "floating-point")
		semaCovExpectErr(t, `package main
fn main() i32 {
	secret i32 s = secret i32(5)
	f32 f = f32(s)
	_ = f
	return 0
}`, Options{}, "secret-eligible")
		semaCovExpectErr(t, `package main
fn main() i32 {
	i32? p = nil
	i64 x = i64(p)
	_ = x
	return 0
}`, Options{}, "nullable unwrap cast from")
	})

	t.Run("var_decl_errors", func(t *testing.T) {
		semaCovExpectErr(t, `package main
fn main() i32 {
	a, b := 1
	_ = a
	_ = b
	return 0
}`, Options{}, "expects 2 value")
		semaCovExpectErr(t, `package main
fn main() i32 {
	i32 x = 999999999999999
	_ = x
	return 0
}`, Options{}, "overflow")
		semaCovExpectErr(t, `package main
fn main() i32 {
	void x = 0
	_ = x
	return 0
}`, Options{}, "void")
		semaCovExpectErr(t, `package main
fn use(vec[i32] v) { _ = v }
fn main() i32 { return 0 }`, Options{IsKarex: false}, ".krx")
		semaCovExpectErr(t, `package main
fn use(slot[i32] s) { _ = s }
fn main() i32 { return 0 }`, Options{IsKarex: false}, ".krx")
		semaCovExpectErr(t, `package main
const secret i32 K = secret i32(1)
fn main() i32 { return 0 }`, Options{}, "secret")
		semaCovExpectErr(t, `package main
fn f() i32 { return 1 }
const i32 K = f()
fn main() i32 { return 0 }`, Options{}, "constant")
	})
}

// 6. VRA
func TestSemaCovR4VRA(t *testing.T) {
	t.Run("widen_with_thresholds_branches", func(t *testing.T) {
		// Empty thresholds falls back to Widen.
		s1 := NewState()
		s1.Vars["i"] = VarState{Iv: Interval{Lo: big.NewInt(0), Hi: big.NewInt(1)}}
		s2 := NewState()
		s2.Vars["i"] = VarState{Iv: Interval{Lo: big.NewInt(-2), Hi: big.NewInt(5)}}
		w := s1.WidenWithThresholds(s2, nil)
		if w.Vars["i"].Iv.Lo != nil || w.Vars["i"].Iv.Hi != nil {
			t.Fatalf("expected unbounded widen with empty thresholds, got %v", w.Vars["i"].Iv)
		}
		// Descending/negative thresholds.
		w2 := s1.WidenWithThresholds(s2, []*big.Int{big.NewInt(-10), big.NewInt(0), big.NewInt(10)})
		if w2.Vars["i"].Iv.Lo == nil || w2.Vars["i"].Iv.Lo.Cmp(big.NewInt(-10)) != 0 {
			t.Fatalf("expected Lo=-10, got %v", w2.Vars["i"].Iv.Lo)
		}
		if w2.Vars["i"].Iv.Hi == nil || w2.Vars["i"].Iv.Hi.Cmp(big.NewInt(10)) != 0 {
			t.Fatalf("expected Hi=10, got %v", w2.Vars["i"].Iv.Hi)
		}
		// Bot state.
		bot := &State{Bot: true, Vars: map[string]VarState{}, DBM: map[DBMKey]*big.Int{}}
		if wb := bot.WidenWithThresholds(s2, []*big.Int{big.NewInt(5)}); wb == nil || wb.Bot {
			t.Fatalf("expected non-bot join/widen from bot, got %v", wb)
		}
	})

	t.Run("shift_dbm_nil_bot_zero", func(t *testing.T) {
		var nilSt *State
		nilSt.ShiftDBM("x", big.NewInt(1)) // must not panic
		bot := &State{Bot: true, Vars: map[string]VarState{}, DBM: map[DBMKey]*big.Int{}}
		bot.ShiftDBM("x", big.NewInt(1))
		s := NewState()
		s.AddDiff("x", "y", big.NewInt(3))
		s.ShiftDBM("x", big.NewInt(0))
		if d, ok := s.GetDiff("x", "y"); !ok || d.Cmp(big.NewInt(3)) != 0 {
			t.Fatalf("ShiftDBM(0) altered diff: %v %v", d, ok)
		}
	})

	t.Run("get_diff_transitivity", func(t *testing.T) {
		s := NewState()
		s.AddDiff("a", "b", big.NewInt(2))
		s.AddDiff("b", "c", big.NewInt(3))
		d, ok := s.GetDiff("a", "c")
		if !ok || d.Cmp(big.NewInt(5)) != 0 {
			t.Fatalf("GetDiff(a, c) = (%v, %v), want (5, true)", d, ok)
		}
	})

	t.Run("narrow_empty_interval", func(t *testing.T) {
		s1 := NewState()
		s1.Vars["x"] = VarState{Iv: Interval{Lo: big.NewInt(5), Hi: nil}}
		s2 := NewState()
		s2.Vars["x"] = VarState{Iv: Interval{Lo: nil, Hi: big.NewInt(2)}}
		n := s1.Narrow(s2)
		if !n.Vars["x"].Iv.Empty || !n.Bot {
			t.Fatalf("expected empty/bot on disjoint narrow, got bot=%v iv=%v", n.Bot, n.Vars["x"].Iv)
		}
	})

	t.Run("diffLe_nil_state", func(t *testing.T) {
		var nilSt *State
		if nilSt.diffLe("a", "b", big.NewInt(0)) {
			t.Fatalf("expected nil.diffLe to be false")
		}
	})

	t.Run("vraRefineModCmp_cases", func(t *testing.T) {
		c := newCovTypesChecker(Options{VRACheck: true})
		mkMod := func(name string, m, r int64, op syntax.Kind) (*syntax.BinaryExpr, syntax.Expr) {
			var remExpr syntax.Expr = &syntax.IntLitExpr{Lexeme: big.NewInt(r).String()}
			if r < 0 {
				remExpr = &syntax.UnaryExpr{Op: syntax.MINUS, Operand: &syntax.IntLitExpr{Lexeme: big.NewInt(-r).String()}}
			}
			return &syntax.BinaryExpr{
				Op:    syntax.PERCENT,
				Left:  &syntax.IdentExpr{Name: name},
				Right: &syntax.IntLitExpr{Lexeme: big.NewInt(m).String()},
			}, remExpr
		}

		// Conflicting congruence -> Bot.
		st := NewState()
		st.Vars["x"] = VarState{Iv: TopInterval(), Cong: MakeCong(big.NewInt(4), big.NewInt(1))}
		c.vraState = st
		modEx, remEx := mkMod("x", 4, 2, syntax.EQ)
		c.vraRefineModCmp(st, modEx, remEx, syntax.EQ)
		if !st.Bot {
			t.Fatalf("expected Bot on conflicting congruence")
		}

		// Empty interval after refinement -> Bot.
		st = NewState()
		st.Vars["x"] = VarState{Iv: Interval{Lo: big.NewInt(0), Hi: big.NewInt(1)}}
		c.vraState = st
		modEx, remEx = mkMod("x", 5, 3, syntax.EQ)
		c.vraRefineModCmp(st, modEx, remEx, syntax.EQ)
		if !st.Bot {
			t.Fatalf("expected Bot when x in [0,1] and x%%5==3")
		}

		// NE on 0 with non-negative x refines Lo to 1.
		st = NewState()
		st.Vars["x"] = VarState{Iv: Interval{Lo: big.NewInt(0), Hi: big.NewInt(10)}}
		c.vraState = st
		modEx, remEx = mkMod("x", 4, 0, syntax.NE)
		c.vraRefineModCmp(st, modEx, remEx, syntax.NE)
		if st.Bot || st.Vars["x"].Iv.Lo == nil || st.Vars["x"].Iv.Lo.Cmp(big.NewInt(1)) != 0 {
			t.Fatalf("expected Lo=1, got bot=%v iv=%v", st.Bot, st.Vars["x"].Iv)
		}

		// Regression: signed negative remainder on unbounded/negative x must NOT set Bot!
		st = NewState()
		st.Vars["x"] = VarState{Iv: Interval{Lo: big.NewInt(-10), Hi: big.NewInt(10)}}
		c.vraState = st
		modEx, remEx = mkMod("x", 4, -1, syntax.EQ)
		c.vraRefineModCmp(st, modEx, remEx, syntax.EQ)
		if st.Bot {
			t.Fatalf("regression: signed x%%4 == -1 with x in [-10,10] must not become Bot")
		}
		if st.Vars["x"].Iv.Hi == nil || st.Vars["x"].Iv.Hi.Cmp(big.NewInt(-1)) != 0 {
			t.Fatalf("expected Hi=-1 for x%%4 == -1, got %v", st.Vars["x"].Iv.Hi)
		}

		// Signed negative remainder on provably non-negative x MUST set Bot.
		st = NewState()
		st.Vars["x"] = VarState{Iv: Interval{Lo: big.NewInt(0), Hi: big.NewInt(10)}}
		c.vraState = st
		modEx, remEx = mkMod("x", 4, -1, syntax.EQ)
		c.vraRefineModCmp(st, modEx, remEx, syntax.EQ)
		if !st.Bot {
			t.Fatalf("expected Bot for x%%4 == -1 when x >= 0")
		}

		// Remainder <= -mv MUST set Bot even for negative x.
		st = NewState()
		st.Vars["x"] = VarState{Iv: Interval{Lo: big.NewInt(-10), Hi: big.NewInt(10)}}
		c.vraState = st
		modEx, remEx = mkMod("x", 4, -4, syntax.EQ)
		c.vraRefineModCmp(st, modEx, remEx, syntax.EQ)
		if !st.Bot {
			t.Fatalf("expected Bot for x%%4 == -4")
		}
	})

	t.Run("exprIsOrWrapsFloat_conversion", func(t *testing.T) {
		c := newCovTypesChecker(Options{})
		conv := &syntax.ConversionExpr{
			Type: &syntax.NamedType{Name: "float"},
			Expr: &syntax.FloatLitExpr{Lexeme: "1.0"},
		}
		c.prog.ExprTypes[conv] = TFloat
		if !c.exprIsOrWrapsFloat(conv) {
			t.Fatalf("expected exprIsOrWrapsFloat(ConversionExpr(float)) == true")
		}
	})
}

// 7. Borrow/alias/defer/with/tryWith/loops
func TestSemaCovR4BorrowDeferWithLoops(t *testing.T) {
	t.Run("iterLockRoot", func(t *testing.T) {
		id := &syntax.IdentExpr{Name: "xs"}
		if got := iterLockRoot(id); got != "xs" {
			t.Fatalf("got %q, want xs", got)
		}
		amp := &syntax.UnaryExpr{Op: syntax.AMP, Operand: id}
		if got := iterLockRoot(amp); got != "xs" {
			t.Fatalf("got %q, want xs", got)
		}
		neg := &syntax.UnaryExpr{Op: syntax.MINUS, Operand: id}
		if got := iterLockRoot(neg); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
		sl := &syntax.SliceExpr{Target: &syntax.MemberExpr{Target: id, Name: "data"}}
		if got := iterLockRoot(sl); got != "xs" {
			t.Fatalf("got %q, want xs", got)
		}
		if got := iterLockRoot(&syntax.IntLitExpr{Lexeme: "1"}); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})

	t.Run("checkArgMoveAndIterLock_error_without_stray_paren", func(t *testing.T) {
		c := newCovTypesChecker(Options{})
		sc := &scope{vars: map[string]*varBinding{}, iterLock: map[string]bool{"xs": true}}
		c.checkArgMoveAndIterLock(&syntax.IdentExpr{Name: "xs"}, MakeView(TI32, false), sc)
		if len(c.errors) != 1 || strings.HasSuffix(c.errors[0].Msg, ")") {
			t.Fatalf("expected single error without trailing paren, got %v", c.errors)
		}
	})

	t.Run("indexSegsDisjoint_and_borrowsOverlap", func(t *testing.T) {
		c := newCovTypesChecker(Options{})
		c.vraState = NewState()
		c.vraState.AddDiff("i", "j", big.NewInt(-1))
		if !c.indexSegsDisjoint("i", "j") {
			t.Fatalf("expected i and j to be disjoint when i - j <= -1")
		}
		if c.indexSegsDisjoint("*", "1") {
			t.Fatalf("wildcard must not be disjoint")
		}
		if !c.indexSegsDisjoint("0", "2") {
			t.Fatalf("0 and 2 must be disjoint")
		}
		c.vraState.Vars["a"] = VarState{Iv: Interval{Lo: big.NewInt(0), Hi: big.NewInt(2)}}
		c.vraState.Vars["b"] = VarState{Iv: Interval{Lo: big.NewInt(5), Hi: big.NewInt(8)}}
		if !c.indexSegsDisjoint("a", "b") {
			t.Fatalf("expected [0,2] and [5,8] disjoint")
		}
		// borrowsOverlap spans
		r1 := borrowRef{root: "arr", path: "", hasSpan: true, lo: big.NewInt(0), hi: big.NewInt(0)}
		r2 := borrowRef{root: "arr", path: "", hasSpan: true, lo: big.NewInt(0), hi: big.NewInt(4)}
		if c.borrowsOverlap(r1, r2) {
			t.Fatalf("empty span must not overlap")
		}
		r3 := borrowRef{root: "arr", path: "", hasSpan: true, lo: big.NewInt(0), hi: big.NewInt(2)}
		r4 := borrowRef{root: "arr", path: "", hasSpan: true, lo: big.NewInt(2), hi: big.NewInt(5)}
		if c.borrowsOverlap(r3, r4) {
			t.Fatalf("adjacent half-open spans [0,2) and [2,5) must not overlap")
		}
		r5 := borrowRef{root: "other", path: ""}
		if c.borrowsOverlap(r3, r5) {
			t.Fatalf("different roots must not overlap")
		}
	})

	t.Run("collectExprMutBorrows_call_and_member", func(t *testing.T) {
		semaCovExpectErr(t, `package main
fn mutate(i32* a, i32* b) { _ = a; _ = b }
fn main() i32 {
	i32 x = 0
	mutate(&x, &x)
	return 0
}`, Options{}, "alias")
	})

	t.Run("checkScopeDefers_switch_and_nested_loop", func(t *testing.T) {
		semaCovExpectOK(t, `package main
fn cleanup() {}
fn main() i32 {
	i32 x = 1
	for i32 i = 0; i < 3; i += 1 {
		defer cleanup()
		switch x {
		case 1 {
			defer cleanup()
			break
		}
		default {
			continue
		}
		}
	}
	return 0
}`, Options{})
	})

	t.Run("checkWithLike_errors", func(t *testing.T) {
		semaCovExpectErr(t, `package main
fn main() i32 {
	i32 x = 5
	x.with(h) {
		_ = h
	}
	return 0
}`, Options{}, "")
	})

	t.Run("checkStepDirection_and_bodyHasValidProgress", func(t *testing.T) {
		c := newCovTypesChecker(Options{})
		// Wrong step direction for <
		c.checkStepDirection(syntax.Pos{}, "i", syntax.LT, syntax.LT, big.NewInt(-1), false)
		if len(c.errors) == 0 {
			t.Fatalf("expected error for negative step with <")
		}
		// Correct step direction for >
		c.errors = nil
		c.checkStepDirection(syntax.Pos{}, "i", syntax.GT, syntax.GT, big.NewInt(-1), false)
		if len(c.errors) != 0 {
			t.Fatalf("unexpected error for negative step with >: %v", c.errors)
		}
		// bodyHasValidProgress with break inside if and increment assignment
		inc := &syntax.AssignStmt{
			LHS: []syntax.Expr{&syntax.IdentExpr{Name: "i"}},
			Op:  syntax.PLUS_EQ,
			RHS: &syntax.IntLitExpr{Lexeme: "1"},
		}
		if !bodyHasValidProgress(inc, "i", "", syntax.LT) {
			t.Fatalf("expected i += 1 to be valid progress for LT")
		}
		if bodyHasValidProgress(inc, "i", "", syntax.GT) {
			t.Fatalf("expected i += 1 NOT to be valid progress for GT")
		}
		if bodyHasValidProgress(&syntax.BlockStmt{}, "i", "", syntax.LT) {
			t.Fatalf("expected empty stmt NOT to be valid progress")
		}
	})
}
