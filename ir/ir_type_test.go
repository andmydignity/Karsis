package ir_test

import (
	"math/big"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func lowerSizeAlignExprs(
	t *testing.T,
	checked *sema.CheckedProgram,
	exprs []*syntax.SizeAlignExpr,
) []*ir.SizeAlignExpr {
	t.Helper()
	stmts := make([]syntax.Stmt, len(exprs))
	for i, ex := range exprs {
		stmts[i] = &syntax.ExprStmt{Expr: ex}
	}
	if len(checked.Funcs) == 0 {
		checked.Funcs = []*sema.FuncInstance{{Name: "testFn"}}
	}
	checked.Funcs[0].Decl = &syntax.FuncDecl{
		Body: syntax.FnBlock{Stmts: stmts},
	}
	prog := ir.Lower(checked)
	if prog == nil || len(prog.Funcs) == 0 {
		t.Fatal("expected lowered program with at least one function")
	}
	body := prog.Funcs[0].Body
	if len(body) != len(exprs) {
		t.Fatalf("got %d statements, want %d", len(body), len(exprs))
	}
	out := make([]*ir.SizeAlignExpr, len(body))
	for i, st := range body {
		es, ok := st.(*ir.ExprStmt)
		if !ok {
			t.Fatalf("stmt[%d]: got %T, want *ir.ExprStmt", i, st)
		}
		sa, ok := es.Expr.(*ir.SizeAlignExpr)
		if !ok {
			t.Fatalf("stmt[%d]: got %T, want *ir.SizeAlignExpr", i, es.Expr)
		}
		if sa.TargetType == nil {
			t.Fatalf("stmt[%d]: TargetType is nil", i)
		}
		out[i] = sa
	}
	return out
}

func assertTypeEqual(t *testing.T, label string, got, want *sema.Type) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s: got nil, want %v", label, want)
	}
	if got == want {
		return
	}
	if got.Kind != want.Kind ||
		got.IsImmut != want.IsImmut ||
		got.IsSecret != want.IsSecret ||
		got.Len != want.Len ||
		got.Name != want.Name ||
		got.PkgName != want.PkgName ||
		got.PkgPath != want.PkgPath ||
		got.LibPrefix != want.LibPrefix {
		t.Fatalf("%s: got %+v (%v), want %+v (%v)", label, got, got, want, want)
	}
	if (got.Elem == nil) != (want.Elem == nil) {
		t.Fatalf("%s: elem nil mismatch: got %v, want %v", label, got.Elem, want.Elem)
	}
	if got.Elem != nil {
		assertTypeEqual(t, label+".Elem", got.Elem, want.Elem)
	}
}

func TestResolveTypeExprFundamentalsAndNil(t *testing.T) {
	cases := []struct {
		name  string
		op    syntax.Kind
		query string
		te    syntax.TypeExpr
		want  *sema.Type
	}{
		{"nil", syntax.SIZEOF, "sizeof", nil, sema.TInvalid},
		{"int", syntax.SIZEOF, "sizeof", &syntax.FundamentalType{Kind: syntax.KW_INT}, sema.TI32},
		{"i32", syntax.ALIGNOF, "alignof", &syntax.FundamentalType{Kind: syntax.KW_I32}, sema.TI32},
		{"i8", syntax.SIZEOF, "sizeof", &syntax.FundamentalType{Kind: syntax.KW_I8}, sema.TI8},
		{"i16", syntax.SIZEOF, "sizeof", &syntax.FundamentalType{Kind: syntax.KW_I16}, sema.TI16},
		{"i64", syntax.SIZEOF, "sizeof", &syntax.FundamentalType{Kind: syntax.KW_I64}, sema.TI64},
		{"ui8", syntax.SIZEOF, "sizeof", &syntax.FundamentalType{Kind: syntax.KW_UI8}, sema.TUI8},
		{"ui16", syntax.SIZEOF, "sizeof", &syntax.FundamentalType{Kind: syntax.KW_UI16}, sema.TUI16},
		{"ui32", syntax.SIZEOF, "sizeof", &syntax.FundamentalType{Kind: syntax.KW_UI32}, sema.TUI32},
		{"ui64", syntax.SIZEOF, "sizeof", &syntax.FundamentalType{Kind: syntax.KW_UI64}, sema.TUI64},
		{"size_t", syntax.SIZEOF, "sizeof", &syntax.FundamentalType{Kind: syntax.KW_SIZE_T}, sema.TSizeT},
		{"float", syntax.SIZEOF, "sizeof", &syntax.FundamentalType{Kind: syntax.KW_FLOAT}, sema.TFloat},
		{"double", syntax.SIZEOF, "sizeof", &syntax.FundamentalType{Kind: syntax.KW_DOUBLE}, sema.TDouble},
		{"bool", syntax.SIZEOF, "sizeof", &syntax.FundamentalType{Kind: syntax.KW_BOOL}, sema.TBool},
		{"char", syntax.SIZEOF, "sizeof", &syntax.FundamentalType{Kind: syntax.KW_CHAR}, sema.TChar},
		{"void", syntax.SIZEOF, "sizeof", &syntax.FundamentalType{Kind: syntax.KW_VOID}, sema.TVoid},
		{"unknown_fundamental", syntax.SIZEOF, "sizeof", &syntax.FundamentalType{Kind: syntax.IDENT}, sema.TInvalid},
	}

	exprs := make([]*syntax.SizeAlignExpr, len(cases))
	for i, tc := range cases {
		exprs[i] = &syntax.SizeAlignExpr{Op: tc.op, Type: tc.te}
	}
	got := lowerSizeAlignExprs(t, &sema.CheckedProgram{}, exprs)
	for i, tc := range cases {
		if got[i].Query != tc.query {
			t.Fatalf("%s: query = %q, want %q", tc.name, got[i].Query, tc.query)
		}
		assertTypeEqual(t, tc.name, got[i].TargetType, tc.want)
	}
}

func TestResolveTypeExprComposites(t *testing.T) {
	arrLen := &syntax.IntLitExpr{Lexeme: "4"}
	bsLen := &syntax.IntLitExpr{Lexeme: "16"}
	streamLen := &syntax.IntLitExpr{Lexeme: "8"}
	zeroLen := &syntax.IntLitExpr{Lexeme: "0"}
	i32 := &syntax.FundamentalType{Kind: syntax.KW_I32}
	u8 := &syntax.FundamentalType{Kind: syntax.KW_UI8}
	immutI32 := &syntax.ImmutType{Elem: i32}

	cases := []struct {
		name string
		te   syntax.TypeExpr
		want *sema.Type
	}{
		{"immut", immutI32, sema.WithImmut(sema.TI32, true)},
		{"secret", &syntax.SecretType{Elem: u8}, sema.MakeSecret(sema.TUI8)},
		{"ptr_mut", &syntax.PointerType{Elem: i32}, sema.MakePointer(sema.TI32, false)},
		{"ptr_immut", &syntax.PointerType{Elem: immutI32}, sema.MakePointer(sema.WithImmut(sema.TI32, true), true)},
		{"nullable", &syntax.NullableType{Elem: i32}, sema.MakeNullable(sema.TI32)},
		{"array_const", &syntax.ArrayType{Elem: u8, Len: arrLen}, sema.MakeArray(sema.TUI8, 4)},
		{"array_zero", &syntax.ArrayType{Elem: u8, Len: zeroLen}, sema.MakeArray(sema.TUI8, 0)},
		{"bitset", &syntax.BitsetType{Len: bsLen}, sema.MakeBitset(16, false)},
		{"view", &syntax.ViewType{Elem: u8}, sema.MakeView(sema.TUI8, false)},
		{"stream", &syntax.StreamType{Elem: i32, Len: streamLen}, sema.MakeStream(sema.TI32, 8)},
		{"vec", &syntax.VecType{Elem: i32}, sema.MakeVec(sema.TI32, false)},
		{"slot", &syntax.SlotType{Elem: i32}, sema.MakeSlot(sema.TI32, false)},
		{"slot_handle", &syntax.SlotHandleType{}, sema.TSlotHandle},
	}

	exprs := make([]*syntax.SizeAlignExpr, len(cases))
	for i, tc := range cases {
		exprs[i] = &syntax.SizeAlignExpr{Op: syntax.SIZEOF, Type: tc.te}
	}
	checked := &sema.CheckedProgram{
		ConstVals: map[syntax.Expr]*sema.ConstVal{
			arrLen:    {Type: sema.TSizeT, IntVal: big.NewInt(4)},
			bsLen:     {Type: sema.TSizeT, IntVal: big.NewInt(16)},
			streamLen: {Type: sema.TSizeT, IntVal: big.NewInt(8)},
			zeroLen:   {Type: sema.TSizeT, IntVal: big.NewInt(0)},
		},
	}

	got := lowerSizeAlignExprs(t, checked, exprs)
	for i, tc := range cases {
		assertTypeEqual(t, tc.name, got[i].TargetType, tc.want)
	}
}

func TestResolveTypeExprNamed(t *testing.T) {
	stdEnum := sema.GetStdModule("io").Enums["Err"]
	stdStruct := sema.GetStdModule("io").Structs["Chunk"]

	depEnum := &sema.Type{Kind: sema.Enum, Name: "DepErr", PkgName: "dep"}
	depStruct := &sema.Type{Kind: sema.Struct, Name: "DepBox", PkgName: "dep"}
	depAlias := sema.TUI64
	depIfaceWant := &sema.Type{Kind: sema.Interface, LibPrefix: "3dep", PkgPath: "app/dep", PkgName: "dep", Name: "DepReader"}

	envType := sema.TDouble
	localEnum := &sema.Type{Kind: sema.Enum, Name: "LocalErr"}
	localStruct := &sema.Type{Kind: sema.Struct, Name: "LocalBox"}
	localAlias := sema.TUI16
	localIfaceWant := &sema.Type{Kind: sema.Interface, LibPrefix: "4main", PkgPath: "app/main", PkgName: "main", Name: "LocalWriter"}

	depPkg := &sema.CheckedProgram{
		PkgName:   "dep",
		PkgPath:   "app/dep",
		LibPrefix: "3dep",
		EnumsByName: map[string]*sema.EnumInstance{
			"DepErr": {Type: depEnum},
		},
		StructsByName: map[string]*sema.StructInstance{
			"DepBox": {Type: depStruct},
		},
		Aliases: map[string]sema.AliasInfo{
			"DepNum": {Type: depAlias},
		},
		Ifaces: map[string]*syntax.InterfaceDecl{
			"DepReader": {Name: "DepReader"},
		},
	}

	checked := &sema.CheckedProgram{
		PkgName:   "main",
		PkgPath:   "app/main",
		LibPrefix: "4main",
		ImportedPkgs: map[string]*sema.CheckedProgram{
			"nil":     nil,
			"app/dep": depPkg,
		},
		Funcs: []*sema.FuncInstance{
			{
				Name: "testFn",
				TypeEnv: map[string]sema.GenArg{
					"T": {IsType: true, Type: envType},
				},
			},
		},
		EnumsByName: map[string]*sema.EnumInstance{
			"LocalErr": {Type: localEnum},
		},
		StructsByName: map[string]*sema.StructInstance{
			"LocalBox": {Type: localStruct},
		},
		Aliases: map[string]sema.AliasInfo{
			"LocalNum": {Type: localAlias},
		},
		Ifaces: map[string]*syntax.InterfaceDecl{
			"LocalWriter": {Name: "LocalWriter"},
		},
	}

	cases := []struct {
		name string
		te   syntax.TypeExpr
		want *sema.Type
	}{
		{"std_enum", &syntax.NamedType{Pkg: "io", Name: "Err"}, stdEnum},
		{"std_struct", &syntax.NamedType{Pkg: "io", Name: "Chunk"}, stdStruct},
		{"dep_enum", &syntax.NamedType{Pkg: "dep", Name: "DepErr"}, depEnum},
		{"dep_struct", &syntax.NamedType{Pkg: "dep", Name: "DepBox"}, depStruct},
		{"dep_alias", &syntax.NamedType{Pkg: "dep", Name: "DepNum"}, depAlias},
		{"dep_iface", &syntax.NamedType{Pkg: "dep", Name: "DepReader"}, depIfaceWant},
		{"dep_unknown", &syntax.NamedType{Pkg: "missing", Name: "Nope"}, sema.TInvalid},
		{"type_env", &syntax.NamedType{Name: "T"}, envType},
		{"local_enum", &syntax.NamedType{Name: "LocalErr"}, localEnum},
		{"local_struct", &syntax.NamedType{Name: "LocalBox"}, localStruct},
		{"local_alias", &syntax.NamedType{Name: "LocalNum"}, localAlias},
		{"local_iface", &syntax.NamedType{Name: "LocalWriter"}, localIfaceWant},
		{"local_unknown", &syntax.NamedType{Name: "NoSuchType"}, sema.TInvalid},
	}

	exprs := make([]*syntax.SizeAlignExpr, len(cases))
	for i, tc := range cases {
		exprs[i] = &syntax.SizeAlignExpr{Op: syntax.SIZEOF, Type: tc.te}
	}
	got := lowerSizeAlignExprs(t, checked, exprs)
	for i, tc := range cases {
		assertTypeEqual(t, tc.name, got[i].TargetType, tc.want)
	}
}
