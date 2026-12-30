package c17

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
	"karsis/target"
)

func TestC17CovEdgeB_LibExportAndBoundary(t *testing.T) {
	pubDecl := &syntax.FuncDecl{Vis: syntax.VisPublic}
	privDecl := &syntax.FuncDecl{Vis: syntax.VisPrivate}
	genDecl := &syntax.FuncDecl{
		Vis:        syntax.VisPublic,
		TypeParams: []syntax.TypeParam{{Name: "T"}},
	}
	nonCCompat := sema.MakeStream(sema.TUI8, 4)
	secI32 := sema.MakeSecret(sema.TI32)

	t.Run("isExportableFunc", func(t *testing.T) {
		cases := []struct {
			name string
			fi   *sema.FuncInstance
			want bool
		}{
			{"service", &sema.FuncInstance{IsService: true, Decl: pubDecl}, false},
			{"producer", &sema.FuncInstance{IsProducer: true, Decl: pubDecl}, false},
			{"private", &sema.FuncInstance{Decl: privDecl}, false},
			{"generic", &sema.FuncInstance{Decl: genDecl}, false},
			{"multi_ret", &sema.FuncInstance{
				Decl:    pubDecl,
				Returns: []sema.ReturnInfo{{Type: sema.TI32}, {Type: sema.TI32}},
			}, false},
			{"non_c_ret", &sema.FuncInstance{
				Decl:    pubDecl,
				Returns: []sema.ReturnInfo{{Type: nonCCompat}},
			}, false},
			{"secret_ret", &sema.FuncInstance{
				Decl:    pubDecl,
				Returns: []sema.ReturnInfo{{Type: secI32}},
			}, false},
			{"variadic_param", &sema.FuncInstance{
				Decl:   pubDecl,
				Params: []sema.ParamInfo{{Type: sema.TI32, IsVariadic: true}},
			}, false},
			{"non_c_param", &sema.FuncInstance{
				Decl:   pubDecl,
				Params: []sema.ParamInfo{{Type: nonCCompat}},
			}, false},
			{"secret_param", &sema.FuncInstance{
				Decl:   pubDecl,
				Params: []sema.ParamInfo{{Type: secI32}},
			}, false},
			{"valid", &sema.FuncInstance{
				Decl:    pubDecl,
				Returns: []sema.ReturnInfo{{Type: sema.TI32}},
				Params:  []sema.ParamInfo{{Name: "x", Type: sema.TI32}},
			}, true},
		}
		for _, tc := range cases {
			if got := isExportableFunc(tc.fi); got != tc.want {
				t.Errorf("%s: isExportableFunc() = %v, want %v", tc.name, got, tc.want)
			}
		}
	})

	t.Run("isExportableCtor", func(t *testing.T) {
		g := &generator{}
		ctorDecl := &syntax.CtorDecl{}
		cases := []struct {
			name string
			si   *sema.StructInstance
			want bool
		}{
			{"nil_ctor", &sema.StructInstance{}, false},
			{"nil_param_type", &sema.StructInstance{
				Ctor:       ctorDecl,
				CtorParams: []sema.ParamInfo{{Name: "p", Type: nil}},
			}, false},
			{"non_c_param", &sema.StructInstance{
				Ctor:       ctorDecl,
				CtorParams: []sema.ParamInfo{{Name: "p", Type: nonCCompat}},
			}, false},
			{"secret_param", &sema.StructInstance{
				Ctor:       ctorDecl,
				CtorParams: []sema.ParamInfo{{Name: "p", Type: secI32}},
			}, false},
			{"valid_params", &sema.StructInstance{
				Ctor:       ctorDecl,
				CtorParams: []sema.ParamInfo{{Name: "p", Type: sema.TI32}},
			}, true},
			{"empty_params", &sema.StructInstance{
				Ctor: ctorDecl,
			}, true},
		}
		for _, tc := range cases {
			if got := g.isExportableCtor(tc.si); got != tc.want {
				t.Errorf("%s: isExportableCtor() = %v, want %v", tc.name, got, tc.want)
			}
		}
	})

	t.Run("isExportableMethod", func(t *testing.T) {
		pubMeth := &syntax.MethodDecl{Vis: syntax.VisPublic}
		privMeth := &syntax.MethodDecl{Vis: syntax.VisPrivate}
		genMeth := &syntax.MethodDecl{
			Vis:        syntax.VisPublic,
			TypeParams: []syntax.TypeParam{{Name: "T"}},
		}
		cases := []struct {
			name string
			mi   *sema.MethodInstance
			want bool
		}{
			{"nil_mi", nil, false},
			{"nil_decl", &sema.MethodInstance{}, false},
			{"private", &sema.MethodInstance{Decl: privMeth}, false},
			{"generic", &sema.MethodInstance{Decl: genMeth}, false},
			{"valid", &sema.MethodInstance{
				Decl:    pubMeth,
				Returns: []sema.ReturnInfo{{Type: sema.TI32}},
				Params:  []sema.ParamInfo{{Name: "x", Type: sema.TI32}},
			}, true},
		}
		for _, tc := range cases {
			if got := isExportableMethod(tc.mi); got != tc.want {
				t.Errorf("%s: isExportableMethod() = %v, want %v", tc.name, got, tc.want)
			}
		}
	})

	t.Run("needsBoundaryCheck", func(t *testing.T) {
		enumT := &sema.Type{Kind: sema.Enum, EnumInfo: &sema.EnumType{Members: []sema.EnumMemberInfo{{Name: "A", Value: 0}}}}
		structNilInfo := &sema.Type{Kind: sema.Struct}
		structPlain := &sema.Type{Kind: sema.Struct, StructInfo: &sema.StructType{
			Fields: []sema.StructField{{Name: "a", Type: sema.TI32}},
		}}
		structHasInv := &sema.Type{Kind: sema.Struct, StructInfo: &sema.StructType{
			Fields: []sema.StructField{{Name: "a", Type: sema.TI32, HasInv: true}},
		}}
		structWithInvariants := &sema.Type{Kind: sema.Struct, StructInfo: &sema.StructType{
			Fields: []sema.StructField{{Name: "a", Type: sema.TI32, Invariants: []any{&syntax.BoolLitExpr{Value: true}}}},
		}}
		structBoolField := &sema.Type{Kind: sema.Struct, StructInfo: &sema.StructType{
			Fields: []sema.StructField{{Name: "b", Type: sema.TBool}},
		}}
		cases := []struct {
			name string
			typ  *sema.Type
			want bool
		}{
			{"nil", nil, false},
			{"i32", sema.TI32, false},
			{"bool", sema.TBool, true},
			{"enum", enumT, true},
			{"nullable", sema.MakeNullable(sema.TI32), true},
			{"array_i32", sema.MakeArray(sema.TI32, 4), false},
			{"array_bool", sema.MakeArray(sema.TBool, 4), true},
			{"struct_nil_info", structNilInfo, false},
			{"struct_plain", structPlain, false},
			{"struct_has_inv", structHasInv, true},
			{"struct_invariants", structWithInvariants, true},
			{"struct_bool_field", structBoolField, true},
		}
		for _, tc := range cases {
			if got := needsBoundaryCheck(tc.typ); got != tc.want {
				t.Errorf("%s: needsBoundaryCheck() = %v, want %v", tc.name, got, tc.want)
			}
		}
	})
}

func TestC17CovEdgeB_EmitFuncHelpers(t *testing.T) {
	t.Run("currentContracts", func(t *testing.T) {
		m := &sema.MethodInstance{Name: "m"}
		mMissing := &sema.MethodInstance{Name: "m2"}
		f := &sema.FuncInstance{Name: "f"}
		fMissing := &sema.FuncInstance{Name: "f2"}
		mc := []ir.ContractClause{{Kind: ir.ContractRequire}}
		fc := []ir.ContractClause{{Kind: ir.ContractEnsure}}
		g := &generator{
			irMethods: map[*sema.MethodInstance]*ir.Func{m: {Contracts: mc}},
			irFuncs:   map[*sema.FuncInstance]*ir.Func{f: {Contracts: fc}},
		}
		if got := g.currentContracts(); got != nil {
			t.Fatalf("expected nil when neither curMethod nor curFn set, got %v", got)
		}
		g.curMethod = m
		if got := g.currentContracts(); len(got) != 1 || got[0].Kind != ir.ContractRequire {
			t.Fatalf("expected method contract, got %v", got)
		}
		g.curMethod = mMissing
		if got := g.currentContracts(); got != nil {
			t.Fatalf("expected nil for missing method IR, got %v", got)
		}
		g.curMethod = nil
		g.curFn = f
		if got := g.currentContracts(); len(got) != 1 || got[0].Kind != ir.ContractEnsure {
			t.Fatalf("expected func contract, got %v", got)
		}
		g.curFn = fMissing
		if got := g.currentContracts(); got != nil {
			t.Fatalf("expected nil for missing func IR, got %v", got)
		}
	})

	t.Run("postRuntimeName", func(t *testing.T) {
		cases := []struct {
			pkgPath, libPrefix, want string
		}{
			{"", "", "KARSIS_POST_RUNTIME_main"},
			{"pkg", "", "KARSIS_POST_RUNTIME_pkg"},
			{"pkg", "pfx", "KARSIS_POST_RUNTIME_pfx_pkg"},
			{"", "pfx", "KARSIS_POST_RUNTIME_pfx_main"},
		}
		for _, tc := range cases {
			g := &generator{prog: &sema.CheckedProgram{PkgPath: tc.pkgPath, LibPrefix: tc.libPrefix}}
			if got := g.postRuntimeName(); got != tc.want {
				t.Errorf("postRuntimeName(%q,%q) = %q, want %q", tc.pkgPath, tc.libPrefix, got, tc.want)
			}
		}
	})

	t.Run("anyHasSecret", func(t *testing.T) {
		gDirect := &generator{prog: &sema.CheckedProgram{HasSecret: true}}
		if !gDirect.anyHasSecret() {
			t.Fatal("expected true when prog.HasSecret is true")
		}

		depClean := &sema.CheckedProgram{HasSecret: false}
		rootClean := &sema.CheckedProgram{HasSecret: false, ImportedPkgs: map[string]*sema.CheckedProgram{"nil": nil, "dep": depClean}}
		depClean.ImportedPkgs = map[string]*sema.CheckedProgram{"root": rootClean} // cycle
		if (&generator{prog: rootClean}).anyHasSecret() {
			t.Fatal("expected false for clean cyclic import graph")
		}

		depSec := &sema.CheckedProgram{HasSecret: true}
		rootDepSec := &sema.CheckedProgram{HasSecret: false, ImportedPkgs: map[string]*sema.CheckedProgram{"nil": nil, "sec": depSec}}
		if !(&generator{prog: rootDepSec}).anyHasSecret() {
			t.Fatal("expected true when imported pkg has secret")
		}
	})

	t.Run("lowerContractExpr", func(t *testing.T) {
		g := &generator{prog: &sema.CheckedProgram{}}
		if got := g.lowerContractExpr(nil); got != nil {
			t.Fatalf("expected nil for nil expr, got %#v", got)
		}
		got := g.lowerContractExpr(&syntax.IntLitExpr{Lexeme: "42"})
		if got == nil {
			t.Fatal("expected non-nil lowered expr for IntLitExpr")
		}
		lit, ok := got.(*ir.LitExpr)
		if !ok || lit.Lexeme != "42" {
			t.Fatalf("unexpected lowered expr: %#v", got)
		}
	})
}

func TestC17CovEdgeB_EmitStmtHelpers(t *testing.T) {
	t.Run("enumOkValueC", func(t *testing.T) {
		g := &generator{}
		if got := g.enumOkValueC(true, 7, nil); got != "7" {
			t.Fatalf("expected 7, got %q", got)
		}
		errT := &sema.Type{
			Kind: sema.Enum,
			EnumInfo: &sema.EnumType{
				Members: []sema.EnumMemberInfo{
					{Name: "Fail", Value: 1},
					{Name: "OK", Value: 3},
				},
			},
		}
		if got := g.enumOkValueC(false, 0, errT); got != "3" {
			t.Fatalf("expected 3 for Ok member, got %q", got)
		}
	})

	t.Run("parseSimpleIntLit", func(t *testing.T) {
		cases := []struct {
			name string
			expr ir.Expr
			want string
			ok   bool
		}{
			{"dec_with_underscore", &ir.LitExpr{Kind: ir.LitInt, Lexeme: "1_000"}, "1000", true},
			{"hex", &ir.LitExpr{Kind: ir.LitInt, Lexeme: "0x10"}, "16", true},
			{"invalid_int", &ir.LitExpr{Kind: ir.LitInt, Lexeme: "notanint"}, "", false},
			{"non_int_lit", &ir.LitExpr{Kind: ir.LitBool, BoolVal: true}, "", false},
			{"neg_int", &ir.UnaryExpr{Op: syntax.MINUS, Operand: &ir.LitExpr{Kind: ir.LitInt, Lexeme: "42"}}, "-42", true},
			{"neg_non_int", &ir.UnaryExpr{Op: syntax.MINUS, Operand: &ir.IdentExpr{Name: "x"}}, "", false},
			{"unary_non_minus", &ir.UnaryExpr{Op: syntax.BANG, Operand: &ir.LitExpr{Kind: ir.LitInt, Lexeme: "1"}}, "", false},
			{"ident", &ir.IdentExpr{Name: "x"}, "", false},
		}
		for _, tc := range cases {
			v, ok := parseSimpleIntLit(tc.expr)
			if ok != tc.ok {
				t.Errorf("%s: ok = %v, want %v", tc.name, ok, tc.ok)
				continue
			}
			if ok && v.String() != tc.want {
				t.Errorf("%s: val = %s, want %s", tc.name, v.String(), tc.want)
			}
		}
	})

	t.Run("emitTryErrReturn", func(t *testing.T) {
		var b1 strings.Builder
		g1 := &generator{retTypes: []*sema.Type{sema.TI32}}
		g1.emitTryErrReturn(&b1, "err1")
		if !strings.Contains(b1.String(), "return err1;") {
			t.Fatalf("expected single return err1, got %q", b1.String())
		}

		var b2 strings.Builder
		g2 := &generator{retTypes: []*sema.Type{sema.TI32, sema.TBool, sema.TUI8}}
		g2.emitTryErrReturn(&b2, "err2")
		out := b2.String()
		if !strings.Contains(out, "*ret_0 = (int32_t){0};") ||
			!strings.Contains(out, "*ret_1 = (uint8_t){0};") ||
			!strings.Contains(out, "*ret_2 = err2;") ||
			!strings.Contains(out, "return;") {
			t.Fatalf("unexpected multi try return: %q", out)
		}
	})

	t.Run("emitCallWithStreamDisarm", func(t *testing.T) {
		streamT := sema.MakeStream(sema.TUI8, 4)
		g := &generator{
			varTypes:           map[string]*sema.Type{"s": streamT},
			streamCleanupNodes: map[string]string{"s": "CN_s"},
		}
		var b strings.Builder
		// No stream args
		noStream := g.emitCallWithStreamDisarm(&b, &ir.CallExpr{}, "foo(1)", []ir.Expr{&ir.IdentExpr{Name: "x"}})
		if noStream != "foo(1)" || b.Len() != 0 {
			t.Fatalf("expected passthrough call, got %q buf=%q", noStream, b.String())
		}

		// Stream arg with Void/nil return
		voidRes := g.emitCallWithStreamDisarm(&b, &ir.CallExpr{}, "consume(s)", []ir.Expr{&ir.IdentExpr{Name: "s"}})
		if voidRes != "((void)0)" || !strings.Contains(b.String(), "consume(s);") || !strings.Contains(b.String(), "CN_s.ptr = NULL; s = NULL;") {
			t.Fatalf("unexpected void disarm: res=%q buf=%q", voidRes, b.String())
		}

		// Stream arg with non-Void return obtained from ir.Lower
		prog := checkSnippetC17Cov(t, `package main
fn consume(i32 x) i32 {
    return x + 1
}
fn main() i32 {
    i32 y = 0
    y = consume(5)
    return y
}
`, sema.Options{Mode: "single"})
		irProg := ir.Lower(prog)
		var typedCall *ir.CallExpr
		for _, fn := range irProg.Funcs {
			if fn.Name == "main" {
				for _, st := range fn.Body {
					if as, ok := st.(*ir.AssignStmt); ok {
						if ce, ok := as.RHS.(*ir.CallExpr); ok {
							typedCall = ce
						}
					}
				}
			}
		}
		if typedCall == nil || typedCall.Type() == nil || typedCall.Type().Kind == sema.Void {
			t.Fatalf("expected non-void CallExpr from ir.Lower, got %#v", typedCall)
		}
		b.Reset()
		g2 := &generator{
			varTypes: map[string]*sema.Type{"s": streamT},
		}
		tmp := g2.emitCallWithStreamDisarm(&b, typedCall, "consume(s)", []ir.Expr{&ir.IdentExpr{Name: "s"}})
		if !strings.HasPrefix(tmp, "KARSIS_SMV_") || !strings.Contains(b.String(), "= consume(s);") || !strings.Contains(b.String(), "s = NULL;") {
			t.Fatalf("unexpected non-void disarm: tmp=%q buf=%q", tmp, b.String())
		}
	})
}

func TestC17CovEdgeB_EmitPkgIncludes(t *testing.T) {
	var b strings.Builder
	gEmpty := &generator{prog: &sema.CheckedProgram{}}
	gEmpty.emitPkgIncludes(&b)
	if b.String() != "#include \"karsis_runtime.h\"\n" {
		t.Fatalf("unexpected empty includes: %q", b.String())
	}

	b.Reset()
	gDeps := &generator{
		prog: &sema.CheckedProgram{
			ImportedPkgs: map[string]*sema.CheckedProgram{
				"math": {PkgName: "math"},
				"tls":  {PkgPath: "2_3net_3tls", PkgName: "tls"},
			},
		},
	}
	gDeps.emitPkgIncludes(&b)
	out := b.String()
	if !strings.Contains(out, "#include \"karsis_runtime.h\"\n") ||
		!strings.Contains(out, "#include \"math.h\"\n") ||
		!strings.Contains(out, "#include \"net/tls.h\"\n") {
		t.Fatalf("unexpected dep includes: %q", out)
	}
}

func TestC17CovEdgeB_BackendEmitSingleAndBuild(t *testing.T) {
	b := &Backend{}

	// EmitSingle error paths
	if _, err := b.EmitSingle(nil, target.EmitOptions{}); err == nil {
		t.Fatal("expected error for nil ir.Program")
	}
	if _, err := b.EmitSingle(&ir.Program{}, target.EmitOptions{}); err == nil {
		t.Fatal("expected error for nil Checked program")
	}

	prog := checkSnippetC17Cov(t, `package main
pub fn add(i32 a, i32 b) i32 {
    return a + b
}
fn main() i32 {
    return add(1, 2)
}
`, sema.Options{Mode: "single"})
	irProg := ir.Lower(prog)

	// EmitSingle lib mode with LibName
	asLib, err := b.EmitSingle(irProg, target.EmitOptions{Mode: "lib", LibName: "myklib", BaseName: "base"})
	if err != nil {
		t.Fatalf("EmitSingle(lib) failed: %v", err)
	}
	hasLibC, hasLibH := false, false
	for _, f := range asLib.Files {
		if f.RelPath == "myklib.c" && f.Kind == "source" {
			hasLibC = true
		}
		if f.RelPath == "myklib.h" && f.Kind == "header" {
			hasLibH = true
		}
	}
	if !hasLibC || !hasLibH {
		t.Fatalf("expected myklib.c and myklib.h in lib ArtifactSet, got %+v", asLib.Files)
	}

	// EmitSingle lib mode with empty LibName (uses BaseName.h and main.c)
	asLibBase, err := b.EmitSingle(irProg, target.EmitOptions{Mode: "lib", BaseName: "fallback"})
	if err != nil {
		t.Fatalf("EmitSingle(lib base) failed: %v", err)
	}
	hasMainC, hasFallbackH := false, false
	for _, f := range asLibBase.Files {
		if f.RelPath == "main.c" && f.Kind == "source" {
			hasMainC = true
		}
		if f.RelPath == "fallback.h" && f.Kind == "header" {
			hasFallbackH = true
		}
	}
	if !hasMainC || !hasFallbackH {
		t.Fatalf("expected main.c and fallback.h, got %+v", asLibBase.Files)
	}

	// EmitSingle metal mode
	asMetal, err := b.EmitSingle(irProg, target.EmitOptions{Mode: "single", Metal: true})
	if err != nil {
		t.Fatalf("EmitSingle(metal) failed: %v", err)
	}
	if len(asMetal.Files) < 4 {
		t.Fatalf("expected metal artifacts, got %d files", len(asMetal.Files))
	}

	// EmitSingle with secret companion file
	secProg := checkSnippetC17Cov(t, `package main
fn mix(secret u32 k) u32 {
    return declassify(k)
}
fn main() i32 {
    secret u32 s = 7
    return i32(mix(s))
}
`, sema.Options{Mode: "single"})
	asSec, err := b.EmitSingle(ir.Lower(secProg), target.EmitOptions{Mode: "single"})
	if err != nil {
		t.Fatalf("EmitSingle(secret) failed: %v", err)
	}
	hasSec := false
	for _, f := range asSec.Files {
		if f.Kind == "secret" && f.RelPath == "secret.c" {
			hasSec = true
		}
	}
	if !hasSec {
		t.Fatalf("expected secret.c artifact, got %+v", asSec.Files)
	}

	// Build error paths (missing source file / invalid args)
	tmpDir := t.TempDir()
	outBin := filepath.Join(tmpDir, "out")
	missingAS := &target.ArtifactSet{}
	missingAS.Add("does_not_exist.c", "source", "")
	missingAS.Add("karsis_runtime.c", "runtime", "")
	missingAS.Add("karsis_ct_x86_64.S", "asm", "")

	if err := b.Build(missingAS, tmpDir, outBin, target.EmitOptions{
		Mode:     "lib",
		Metal:    true,
		MaxStack: 4096,
	}, true); err == nil {
		t.Fatal("expected Build error for missing files")
	}

	// Empty ArtifactSet with no files also fails gcc
	emptyAS := &target.ArtifactSet{}
	if err := b.Build(emptyAS, tmpDir, outBin, target.EmitOptions{Mode: "app"}, false); err == nil {
		t.Fatal("expected Build error for empty ArtifactSet")
	}

	// Ensure tmpDir stays unused / clean (no stray binary created)
	if _, err := os.Stat(outBin); err == nil {
		t.Fatalf("unexpected output binary created at %s", outBin)
	}
}
