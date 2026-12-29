package c17

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"karsis/sema"
	"karsis/syntax"
)

func checkSnippetC17Cov(t *testing.T, src string, opts sema.Options, extraTypes ...string) *sema.CheckedProgram {
	t.Helper()
	lx := syntax.NewLexer("cov_test.kr", src)
	toks, lerrs := lx.Tokenize()
	if len(lerrs) > 0 {
		t.Fatalf("lex errors: %v", lerrs)
	}
	p := syntax.NewParser("cov_test.kr", toks, extraTypes...)
	af, perrs := p.ParseFile()
	if len(perrs) > 0 || af == nil {
		t.Fatalf("parse errors: %v", perrs)
	}
	if opts.PkgName == "" {
		opts.PkgName = "main"
	}
	prog, cerrs := sema.Check([]*syntax.File{af}, opts)
	if len(cerrs) > 0 {
		t.Fatalf("sema errors: %v", cerrs)
	}
	return prog
}

func TestC17CovCodegenStack_Generate(t *testing.T) {
	src := `package main
public struct Point {
    int x
    int y
}
public int add(int a, int b) {
    return a + b
}
public int sumPoint(Point p) {
    return p.x + p.y
}
int main() {
    return add(1, 2)
}
`
	prog := checkSnippetC17Cov(t, src, sema.Options{Mode: "single"}, "Point")
	out := Generate(prog, Options{Mode: "single", MaxCPUs: 2, MaxFDs: 16, SelfTest: true})
	if out == nil {
		t.Fatal("Generate returned nil")
	}
	if !strings.Contains(out.MainC, "karsis_runtime.h") {
		t.Fatalf("MainC missing runtime include")
	}
	if !strings.Contains(out.MainC, "KARSIS_MAX_CPUS 2u") || !strings.Contains(out.MainC, "KARSIS_MAX_FDS 16u") {
		t.Fatalf("MainC missing MaxCPUs/MaxFDs config defines")
	}
	if out.RuntimeH == "" || out.RuntimeC == "" {
		t.Fatalf("expected non-empty runtime artifacts")
	}

	libProg := checkSnippetC17Cov(t, `package mathlib
public struct Vec2 {
    int x
    int y
}
public int sum(int a, int b) {
    return a + b
}
`, sema.Options{Mode: "lib", PkgName: "mathlib"}, "Vec2")
	libOut := Generate(libProg, Options{Mode: "lib", PointerTags: "tbi"})
	if libOut == nil || libOut.ExportH == "" {
		t.Fatalf("expected non-empty ExportH in lib mode")
	}
	if !strings.Contains(libOut.ExportH, "KARSIS_EXPORT_") {
		t.Fatalf("ExportH missing exported symbols:\n%s", libOut.ExportH)
	}
}

func TestC17CovCodegenStack_GeneratePackage(t *testing.T) {
	src := `package main
public int doubleIt(int x) {
    return x * 2
}
int main() {
    return doubleIt(21)
}
`
	prog := checkSnippetC17Cov(t, src, sema.Options{Mode: "app", PkgName: "main"})
	pkg := GeneratePackage(prog, Options{Mode: "app", MaxCPUs: 1, MaxFDs: 8})
	if pkg == nil {
		t.Fatal("GeneratePackage returned nil")
	}
	if !pkg.HasMain {
		t.Fatal("expected HasMain=true")
	}
	if !strings.Contains(pkg.HeaderH, "KARSIS_HDR_") {
		t.Fatalf("HeaderH missing include guard:\n%s", pkg.HeaderH)
	}
	if !strings.Contains(pkg.SourceC, "karsis_user_main") && !strings.Contains(pkg.SourceC, "main(") {
		t.Fatalf("SourceC missing main entry:\n%s", pkg.SourceC)
	}

	libSrc := `package pkglib
public struct Pair {
    int a
    int b
}
public int addPair(Pair p) {
    return p.a + p.b
}
`
	libProg := checkSnippetC17Cov(t, libSrc, sema.Options{Mode: "lib", PkgName: "pkglib"}, "Pair")
	libPkg := GeneratePackage(libProg, Options{Mode: "lib", SelfTest: true})
	if libPkg.HasMain {
		t.Fatal("expected HasMain=false for library package")
	}
	if !strings.Contains(libPkg.HeaderH, "KARSIS_EXPORT_") {
		t.Fatalf("lib HeaderH missing KARSIS_EXPORT_:\n%s", libPkg.HeaderH)
	}
	if !strings.Contains(libPkg.SourceC, "/* Full internal/package type definitions") {
		t.Fatalf("lib SourceC missing internal type section")
	}
}

func TestC17CovCodegenStack_SignedMinExprC(t *testing.T) {
	cases := []struct {
		name string
		typ  *sema.Type
		want string
	}{
		{"I8", sema.TI8, "((int8_t)-128)"},
		{"I16", sema.TI16, "((int16_t)-32768)"},
		{"I32_Int", sema.TI32, "((int32_t)(-2147483647 - 1))"},
		{"I64", sema.TI64, "((int64_t)(-9223372036854775807LL - 1LL))"},
		{"UntypedInt", &sema.Type{Kind: sema.UntypedInt}, ""},
		{"UnsignedDefault", sema.TUI32, ""},
		{"Nil", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := signedMinExprC(tc.typ); got != tc.want {
				t.Fatalf("signedMinExprC(%v) = %q, want %q", tc.typ, got, tc.want)
			}
		})
	}
}

func TestC17CovCodegenStack_ExtractCCallGraph(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		cg := ExtractCCallGraph("", nil)
		if len(cg) != 0 {
			t.Fatalf("expected empty call graph, got %v", cg)
		}
	})

	t.Run("calls_and_recursion_from_temp_dir", func(t *testing.T) {
		dir := t.TempDir()
		cPath := filepath.Join(dir, "sample.c")
		cContent := `static int helper(int x) {
    if (x > 0) {
        return helper(x - 1);
    }
    return 0;
}

static int cycle_b(int x);

static int cycle_a(int x) {
    for (int i = 0; i < x; i++) {
        cycle_b(i);
    }
    return sizeof(x);
}

static int cycle_b(int x) {
    switch (x) {
        case 0: return 0;
        default: return cycle_a(x - 1);
    }
}

int main(void) {
    helper(3);
    cycle_a(2);
    cycle_a(1);
    return 0;
}
`
		if err := os.WriteFile(cPath, []byte(cContent), 0o644); err != nil {
			t.Fatalf("write sample.c: %v", err)
		}
		suPath := filepath.Join(dir, "sample.su")
		suContent := "sample.c:1:12:helper\t16\tstatic\n" +
			"sample.c:10:12:cycle_a\t32\tstatic\n" +
			"sample.c:17:12:cycle_b\t32\tstatic\n" +
			"sample.c:24:5:main\t48\tstatic\n"
		if err := os.WriteFile(suPath, []byte(suContent), 0o644); err != nil {
			t.Fatalf("write sample.su: %v", err)
		}

		frames := ParseStackUsage(suContent)
		data, err := os.ReadFile(cPath)
		if err != nil {
			t.Fatalf("read sample.c: %v", err)
		}
		cg := ExtractCCallGraph(string(data), frames)

		if got := cg["main"]; !reflect.DeepEqual(got, []string{"helper", "cycle_a"}) {
			t.Fatalf("main callees = %v, want [helper cycle_a]", got)
		}
		if got := cg["helper"]; !reflect.DeepEqual(got, []string{"helper"}) {
			t.Fatalf("expected direct self-recursion recorded for helper, got %v", got)
		}
		if got := cg["cycle_a"]; !reflect.DeepEqual(got, []string{"cycle_b"}) {
			t.Fatalf("cycle_a callees = %v, want [cycle_b]", got)
		}
		if got := cg["cycle_b"]; !reflect.DeepEqual(got, []string{"cycle_a"}) {
			t.Fatalf("cycle_b callees = %v, want [cycle_a]", got)
		}
	})
}

func TestC17CovCodegenStack_CheckStackBudget(t *testing.T) {
	t.Run("missing_and_empty_dirs_fail_closed", func(t *testing.T) {
		emptyDir := t.TempDir()
		missingDir := filepath.Join(emptyDir, "does-not-exist")
		if err := checkStackBudget(missingDir, filepath.Join(emptyDir, "bin"), nil, 0); err == nil || !strings.Contains(err.Error(), "no .su frame info found") {
			t.Fatalf("expected fail-closed error for empty/missing dirs, got %v", err)
		}
	})

	t.Run("passing_exceeding_and_zero_budget", func(t *testing.T) {
		dir := t.TempDir()
		cFile := filepath.Join(dir, "app.c")
		cSrc := `static int leaf(void) { return 1; }
int main(void) { return leaf(); }
`
		suFile := filepath.Join(dir, "app.su")
		suSrc := "app.c:1:12:leaf\t64\tstatic\napp.c:2:5:main\t32\tstatic\n"
		if err := os.WriteFile(cFile, []byte(cSrc), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(suFile, []byte(suSrc), 0o644); err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(dir, "app")

		if err := checkStackBudget(dir, bin, []string{cFile}, 128); err != nil {
			t.Fatalf("expected budget 128 to pass (total=96), got %v", err)
		}
		if err := checkStackBudget(dir, bin, []string{cFile}, 80); err == nil || !strings.Contains(err.Error(), "stack budget exceeded") {
			t.Fatalf("expected stack budget exceeded for 80, got %v", err)
		}
		if err := checkStackBudget(dir, bin, []string{cFile}, 0); err == nil || !strings.Contains(err.Error(), "stack budget exceeded") {
			t.Fatalf("expected stack budget exceeded for 0, got %v", err)
		}
	})

	t.Run("cycle_detected_as_unbounded", func(t *testing.T) {
		dir := t.TempDir()
		cFile := filepath.Join(dir, "cyc.c")
		cSrc := `static int b(void);
static int a(void) { return b(); }
static int b(void) { return a(); }
int main(void) { return a(); }
`
		suFile := filepath.Join(dir, "cyc.su")
		suSrc := "cyc.c:2:12:a\t16\tstatic\ncyc.c:3:12:b\t16\tstatic\ncyc.c:4:5:main\t16\tstatic\n"
		if err := os.WriteFile(cFile, []byte(cSrc), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(suFile, []byte(suSrc), 0o644); err != nil {
			t.Fatal(err)
		}
		err := checkStackBudget(dir, filepath.Join(dir, "cyc"), []string{cFile}, 4096)
		if err == nil || !strings.Contains(err.Error(), "dynamic/unbounded") {
			t.Fatalf("expected dynamic/unbounded error for cycle, got %v", err)
		}
	})
}

func TestC17CovCodegenStack_IsExportableStruct(t *testing.T) {
	pubStruct := func(name string, fields []sema.StructField, tparams []syntax.TypeParam) *sema.StructInstance {
		return &sema.StructInstance{
			Decl: &syntax.StructDecl{Vis: syntax.VisPublic, TypeParams: tparams},
			Type: &sema.Type{
				Kind:       sema.Struct,
				Name:       name,
				StructInfo: &sema.StructType{Fields: fields},
			},
		}
	}

	cases := []struct {
		name string
		si   *sema.StructInstance
		want bool
	}{
		{
			name: "nil",
			si:   nil,
			want: false,
		},
		{
			name: "exportable",
			si:   pubStruct("Point", []sema.StructField{{Name: "x", Type: sema.TI32}, {Name: "y", Type: sema.TI32}}, nil),
			want: true,
		},
		{
			name: "private",
			si: &sema.StructInstance{
				Decl: &syntax.StructDecl{Vis: syntax.VisPrivate},
				Type: &sema.Type{
					Kind:       sema.Struct,
					Name:       "Priv",
					StructInfo: &sema.StructType{Fields: []sema.StructField{{Name: "x", Type: sema.TI32}}},
				},
			},
			want: false,
		},
		{
			name: "generic",
			si:   pubStruct("Boxed", []sema.StructField{{Name: "x", Type: sema.TI32}}, []syntax.TypeParam{{Name: "T"}}),
			want: false,
		},
		{
			name: "secret_containing",
			si:   pubStruct("Key", []sema.StructField{{Name: "k", Type: sema.MakeSecret(sema.TI32)}}, nil),
			want: false,
		},
		{
			name: "non_c_compatible_vec",
			si:   pubStruct("Bag", []sema.StructField{{Name: "items", Type: sema.MakeVec(sema.TI32, false)}}, nil),
			want: false,
		},
		{
			name: "box_kind",
			si: &sema.StructInstance{
				Decl: &syntax.StructDecl{Vis: syntax.VisPublic},
				Type: &sema.Type{
					Kind:       sema.Box,
					Name:       "MyBox",
					StructInfo: &sema.StructType{Fields: []sema.StructField{{Name: "x", Type: sema.TI32}}},
				},
			},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isExportableStruct(tc.si); got != tc.want {
				t.Fatalf("isExportableStruct(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}
