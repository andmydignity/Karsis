package sema

import (
	"math/big"
	"testing"

	"karsis/syntax"
)

func newCovTypesChecker(opts Options) *Checker {
	if opts.ImportedPkgs == nil {
		opts.ImportedPkgs = map[string]*CheckedProgram{}
	}
	return &Checker{
		prog: &CheckedProgram{
			PkgName:       "main",
			PkgPath:       EncodePkgPath("main"),
			Opts:          opts,
			ExprTypes:     map[syntax.Expr]*Type{},
			CallTargets:   map[*syntax.CallExpr]*CallTarget{},
			StmtTypes:     map[syntax.Stmt][]*Type{},
			ConstVals:     map[syntax.Expr]*ConstVal{},
			EnumsByName:   map[string]*EnumInstance{},
			StructsByName: map[string]*StructInstance{},
			FuncsByName:   map[string]*FuncInstance{},
			GlobalsByName: map[string]*GlobalInstance{},
			Ifaces:        map[string]*syntax.InterfaceDecl{},
			Aliases:       map[string]AliasInfo{},
			UsedStd:       map[string]bool{},
			ImportedPkgs:  opts.ImportedPkgs,
		},
		imports:     map[string]string{},
		aliases:     map[string]*syntax.TypeAliasDecl{},
		aliasRes:    map[string]*Type{},
		aliasVis:    map[string]int{},
		enums:       map[string]*syntax.EnumDecl{},
		structs:     map[string]*syntax.StructDecl{},
		ifaces:      map[string]*syntax.InterfaceDecl{},
		funcs:       map[string]*syntax.FuncDecl{},
		globals:     map[string]*syntax.GlobalDecl{},
		structCache: map[string]*StructInstance{},
		structVis:   map[string]int{},
		funcCache:   map[string]*FuncInstance{},
		enumCache:   map[string]*EnumInstance{},
		globalCache: map[string]*GlobalInstance{},
		callEdges:   map[string]map[string]bool{},
		callerPos:   map[string]syntax.Pos{},
	}
}

func TestSemaCovTypesSizeAlign(t *testing.T) {
	cases := []struct {
		name      string
		typ       *Type
		wantSize  int64
		wantAlign int64
		wantOK    bool
	}{
		{"nil", nil, 0, 0, false},
		{"void", TVoid, 0, 0, false},
		{"invalid", TInvalid, 0, 0, false},
		{"bool", TBool, 1, 1, true},
		{"char", TChar, 1, 1, true},
		{"i8", TI8, 1, 1, true},
		{"i16", TI16, 2, 2, true},
		{"i32", TI32, 4, 4, true},
		{"i64", TI64, 8, 8, true},
		{"ui8", TUI8, 1, 1, true},
		{"ui16", TUI16, 2, 2, true},
		{"ui32", TUI32, 4, 4, true},
		{"ui64", TUI64, 8, 8, true},
		{"size_t", TSizeT, 8, 8, true},
		{"float", TFloat, 4, 4, true},
		{"double", TDouble, 8, 8, true},
		{"enum", &Type{Kind: Enum, Name: "E"}, 4, 4, true},
		{"bitset_5", MakeBitset(5, false), 1, 1, true},
		{"bitset_12", MakeBitset(12, false), 2, 2, true},
		{"bitset_24", MakeBitset(24, false), 4, 4, true},
		{"bitset_48", MakeBitset(48, false), 8, 8, true},
		{"bitset_100", MakeBitset(100, false), 13, 1, true},
		{"slot_handle", TSlotHandle, 16, 8, true},
		{"pointer", MakePointer(TI32, false), 8, 8, true},
		{"view", MakeView(TChar, true), 16, 8, true},
		{"nullable_i32", MakeNullable(TI32), 8, 4, true},
		{"nullable_char", MakeNullable(TChar), 2, 1, true},
		{"nullable_void", MakeNullable(TVoid), 0, 0, false},
		{"array_i32", MakeArray(TI32, 5), 20, 4, true},
		{"array_void", MakeArray(TVoid, 3), 0, 0, false},
		{"struct_nil_info", &Type{Kind: Struct, Name: "S"}, 0, 0, false},
		{"struct_empty", &Type{Kind: Struct, Name: "Empty", StructInfo: &StructType{}}, 1, 1, true},
		{"struct_bad_field", &Type{Kind: Struct, Name: "Bad", StructInfo: &StructType{
			Fields: []StructField{{Name: "v", Type: TVoid}},
		}}, 0, 0, false},
		{"struct_padded", &Type{Kind: Struct, Name: "Pad", StructInfo: &StructType{
			Fields: []StructField{
				{Name: "a", Type: TChar},
				{Name: "b", Type: TI64},
				{Name: "c", Type: TI16},
			},
		}}, 24, 8, true},
		{"box_padded", &Type{Kind: Box, Name: "B", StructInfo: &StructType{
			IsBox: true,
			Fields: []StructField{
				{Name: "x", Type: TI32},
				{Name: "y", Type: TChar},
			},
		}}, 8, 4, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sz, al, ok := TypeSizeAlign(tc.typ)
			if sz != tc.wantSize || al != tc.wantAlign || ok != tc.wantOK {
				t.Fatalf("TypeSizeAlign(%s) = (%d, %d, %v), want (%d, %d, %v)",
					tc.name, sz, al, ok, tc.wantSize, tc.wantAlign, tc.wantOK)
			}
		})
	}
}

func TestSemaCovTypesPrivateInvField(t *testing.T) {
	c := newCovTypesChecker(Options{})
	st := &Type{
		Kind: Struct,
		Name: "Account",
		StructInfo: &StructType{
			Fields: []StructField{
				{Name: "bal", Type: TI32, IsPrivate: true, HasInv: true},
				{Name: "privNoInv", Type: TI32, IsPrivate: true, HasInv: false},
				{Name: "pubInv", Type: TI32, IsPrivate: false, HasInv: true},
			},
		},
	}
	target := &syntax.IdentExpr{Name: "a"}
	c.prog.ExprTypes[target] = st

	if !c.isPrivateInvField(&syntax.MemberExpr{Target: target, Name: "bal"}) {
		t.Fatal("expected private invariant field to return true")
	}
	// Through IndexExpr and Pointer
	ptrTarget := &syntax.IdentExpr{Name: "ap"}
	c.prog.ExprTypes[ptrTarget] = MakePointer(st, false)
	indexed := &syntax.IndexExpr{Target: &syntax.MemberExpr{Target: ptrTarget, Name: "bal"}, Index: &syntax.IntLitExpr{Lexeme: "0"}}
	if !c.isPrivateInvField(indexed) {
		t.Fatal("expected indexed pointer private invariant field to return true")
	}
	if c.isPrivateInvField(&syntax.MemberExpr{Target: target, Name: "privNoInv"}) {
		t.Fatal("expected private field without invariant to return false")
	}
	if c.isPrivateInvField(&syntax.MemberExpr{Target: target, Name: "pubInv"}) {
		t.Fatal("expected public field with invariant to return false")
	}
	if c.isPrivateInvField(&syntax.MemberExpr{Target: target, Name: "missing"}) {
		t.Fatal("expected missing field to return false")
	}
	if c.isPrivateInvField(target) {
		t.Fatal("expected non-member expr to return false")
	}
	unknown := &syntax.IdentExpr{Name: "u"}
	if c.isPrivateInvField(&syntax.MemberExpr{Target: unknown, Name: "bal"}) {
		t.Fatal("expected nil target type to return false")
	}
	intTarget := &syntax.IdentExpr{Name: "n"}
	c.prog.ExprTypes[intTarget] = TI32
	if c.isPrivateInvField(&syntax.MemberExpr{Target: intTarget, Name: "bal"}) {
		t.Fatal("expected non-struct target type to return false")
	}
}

func TestSemaCovTypesRootIsConstOrImmut(t *testing.T) {
	c := newCovTypesChecker(Options{})
	c.globalCache["G"] = &GlobalInstance{Name: "G"}
	sc := &scope{
		vars: map[string]*varBinding{
			"c": {Name: "c", IsConst: true},
			"i": {Name: "i", IsImmut: true},
			"m": {Name: "m"},
		},
	}

	if !c.rootIsConstOrImmut(&syntax.IdentExpr{Name: "c"}, sc) {
		t.Fatal("expected const local to be true")
	}
	if !c.rootIsConstOrImmut(&syntax.IdentExpr{Name: "i"}, sc) {
		t.Fatal("expected immut local to be true")
	}
	if c.rootIsConstOrImmut(&syntax.IdentExpr{Name: "m"}, sc) {
		t.Fatal("expected mutable local to be false")
	}
	nested := &syntax.IndexExpr{
		Target: &syntax.MemberExpr{Target: &syntax.IdentExpr{Name: "i"}, Name: "items"},
		Index:  &syntax.IntLitExpr{Lexeme: "0"},
	}
	if !c.rootIsConstOrImmut(nested, sc) {
		t.Fatal("expected nested member/index on immut root to be true")
	}
	if !c.rootIsConstOrImmut(&syntax.IdentExpr{Name: "G"}, nil) {
		t.Fatal("expected global with nil scope to be true")
	}
	if c.rootIsConstOrImmut(&syntax.IdentExpr{Name: "unknown"}, sc) {
		t.Fatal("expected unknown ident to be false")
	}
	if c.rootIsConstOrImmut(&syntax.IntLitExpr{Lexeme: "1"}, sc) {
		t.Fatal("expected literal root to be false")
	}
}

func TestSemaCovTypesEvalPositiveConstLen(t *testing.T) {
	c := newCovTypesChecker(Options{})
	pos := syntax.Pos{File: "t.ks", Line: 1, Column: 1}

	if got := c.evalPositiveConstLen(pos, &syntax.IntLitExpr{Lexeme: "8"}, nil, nil, "array len"); got != 8 {
		t.Fatalf("got %d, want 8", got)
	}
	if len(c.errors) != 0 {
		t.Fatalf("unexpected errors: %v", c.errors)
	}

	badExprs := []syntax.Expr{
		&syntax.IntLitExpr{Lexeme: "0"},
		&syntax.UnaryExpr{Op: syntax.MINUS, Operand: &syntax.IntLitExpr{Lexeme: "1"}},
		&syntax.BoolLitExpr{Value: true},
		&syntax.IntLitExpr{Lexeme: "99999999999999999999999999"},
	}
	for i, ex := range badExprs {
		before := len(c.errors)
		got := c.evalPositiveConstLen(pos, ex, nil, nil, "array len")
		if got != 1 || len(c.errors) != before+1 {
			t.Fatalf("case %d: got=%d errs=%d->%d, want 1 and +1 error", i, got, before, len(c.errors))
		}
	}
}

func TestSemaCovTypesRejectInterfaceOutsideParam(t *testing.T) {
	c := newCovTypesChecker(Options{})
	pos := syntax.Pos{File: "t.ks", Line: 1, Column: 1}
	iface := &Type{Kind: Interface, Name: "Reader"}

	c.rejectInterfaceOutsideParam(pos, nil, "ctx")
	c.rejectInterfaceOutsideParam(pos, TI32, "ctx")
	if len(c.errors) != 0 {
		t.Fatalf("unexpected errors for nil/int: %v", c.errors)
	}

	wrapped := []*Type{
		iface,
		MakePointer(iface, false),
		MakeArray(iface, 2),
		MakeNullable(iface),
		MakeView(iface, true),
		MakeVec(iface, false),
		MakeSlot(iface, false),
		MakeStream(iface, 4),
	}
	for _, wt := range wrapped {
		before := len(c.errors)
		c.rejectInterfaceOutsideParam(pos, wt, "field")
		if len(c.errors) != before+1 {
			t.Fatalf("expected error for %s, got %d new errors", wt, len(c.errors)-before)
		}
	}
}

func TestSemaCovTypesIsImmutLValue(t *testing.T) {
	c := newCovTypesChecker(Options{})
	c.globalCache["CG"] = &GlobalInstance{Name: "CG", IsConst: true}
	c.globalCache["G"] = &GlobalInstance{Name: "G"}
	sc := &scope{
		vars: map[string]*varBinding{
			"c":    {Name: "c", IsConst: true, Type: TI32},
			"im":   {Name: "im", IsImmut: true, Type: TI32},
			"imT":  {Name: "imT", Type: MakeView(TI32, true)},
			"mutV": {Name: "mutV", Type: TI32},
		},
	}

	check := func(e syntax.Expr, want bool) {
		t.Helper()
		got, _ := c.isImmutLValue(e, sc)
		if got != want {
			t.Fatalf("isImmutLValue(%T) = %v, want %v", e, got, want)
		}
	}

	check(&syntax.IdentExpr{Name: "c"}, true)
	check(&syntax.IdentExpr{Name: "im"}, true)
	check(&syntax.IdentExpr{Name: "imT"}, true)
	check(&syntax.IdentExpr{Name: "mutV"}, false)
	check(&syntax.IdentExpr{Name: "CG"}, true)
	check(&syntax.IdentExpr{Name: "G"}, true)
	check(&syntax.IntLitExpr{Lexeme: "5"}, false)

	arrExpr := &syntax.IdentExpr{Name: "arr"}
	c.prog.ExprTypes[arrExpr] = MakeArray(TI32, 3)
	check(&syntax.MemberExpr{Target: arrExpr, Name: "len"}, true)

	vecPtr := &syntax.IdentExpr{Name: "vp"}
	c.prog.ExprTypes[vecPtr] = MakePointer(MakeVec(TI32, false), false)
	check(&syntax.MemberExpr{Target: vecPtr, Name: "len"}, true)

	imView := &syntax.IdentExpr{Name: "v"}
	c.prog.ExprTypes[imView] = MakeView(TI32, true)
	check(&syntax.MemberExpr{Target: imView, Name: "data"}, true)
	check(&syntax.IndexExpr{Target: imView, Index: &syntax.IntLitExpr{Lexeme: "0"}}, true)

	mutArr := &syntax.IdentExpr{Name: "mutV"}
	c.prog.ExprTypes[mutArr] = MakeArray(TI32, 2)
	check(&syntax.MemberExpr{Target: mutArr, Name: "x"}, false)
	check(&syntax.IndexExpr{Target: mutArr, Index: &syntax.IntLitExpr{Lexeme: "0"}}, false)
}

func TestSemaCovTypesValidateContainerElem(t *testing.T) {
	pos := syntax.Pos{File: "t.ks", Line: 1, Column: 1}
	osFile := &Type{Kind: Struct, PkgPath: EncodePkgPath("std/fs"), Name: "File"}

	cases := []struct {
		name           string
		elem           *Type
		forbidNullable bool
		forbidSecret   bool
		forbidOSHandle bool
		wantErrs       int
	}{
		{"ok_i32", TI32, true, true, true, 0},
		{"void", TVoid, false, false, false, 1},
		{"interface", &Type{Kind: Interface, Name: "I"}, false, false, false, 1},
		{"nullable_forbid", MakeNullable(TI32), true, false, false, 1},
		{"nullable_allow", MakeNullable(TI32), false, false, false, 0},
		{"second_class", MakeView(TI32, false), false, false, false, 1},
		{"secret_forbid", MakeSecret(TUI8), false, true, false, 1},
		{"secret_allow", MakeSecret(TUI8), false, false, false, 0},
		{"os_handle_forbid", osFile, false, false, true, 1},
		{"os_handle_allow", osFile, false, false, false, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newCovTypesChecker(Options{})
			c.validateContainerElem(pos, tc.elem, "vec", "clause", tc.forbidNullable, tc.forbidSecret, tc.forbidOSHandle)
			if len(c.errors) != tc.wantErrs {
				t.Fatalf("got %d errors (%v), want %d", len(c.errors), c.errors, tc.wantErrs)
			}
		})
	}
}

func TestSemaCovTypesIsLvalueExpr(t *testing.T) {
	cases := []struct {
		name string
		expr syntax.Expr
		want bool
	}{
		{"ident", &syntax.IdentExpr{Name: "x"}, true},
		{"this", &syntax.ThisExpr{}, true},
		{"member_lval", &syntax.MemberExpr{Target: &syntax.IdentExpr{Name: "s"}, Name: "f"}, true},
		{"member_rval", &syntax.MemberExpr{Target: &syntax.IntLitExpr{Lexeme: "1"}, Name: "f"}, false},
		{"index_lval", &syntax.IndexExpr{Target: &syntax.IdentExpr{Name: "a"}, Index: &syntax.IntLitExpr{Lexeme: "0"}}, true},
		{"index_rval", &syntax.IndexExpr{Target: &syntax.IntLitExpr{Lexeme: "1"}, Index: &syntax.IntLitExpr{Lexeme: "0"}}, false},
		{"deref", &syntax.UnaryExpr{Op: syntax.STAR, Operand: &syntax.IdentExpr{Name: "p"}}, true},
		{"neg", &syntax.UnaryExpr{Op: syntax.MINUS, Operand: &syntax.IdentExpr{Name: "x"}}, false},
		{"int_lit", &syntax.IntLitExpr{Lexeme: "42"}, false},
	}
	for _, tc := range cases {
		if got := isLvalueExpr(tc.expr); got != tc.want {
			t.Fatalf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSemaCovTypesFundamentalKindToType(t *testing.T) {
	cases := []struct {
		kind syntax.Kind
		want *Type
	}{
		{syntax.KW_INT, TI32},
		{syntax.KW_I32, TI32},
		{syntax.KW_I8, TI8},
		{syntax.KW_I16, TI16},
		{syntax.KW_I64, TI64},
		{syntax.KW_UI8, TUI8},
		{syntax.KW_UI16, TUI16},
		{syntax.KW_UI32, TUI32},
		{syntax.KW_UI64, TUI64},
		{syntax.KW_SIZE_T, TSizeT},
		{syntax.KW_FLOAT, TFloat},
		{syntax.KW_DOUBLE, TDouble},
		{syntax.KW_BOOL, TBool},
		{syntax.KW_CHAR, TChar},
		{syntax.KW_VOID, TVoid},
		{syntax.EOF, TInvalid},
	}
	for _, tc := range cases {
		if got := fundamentalKindToType(tc.kind); got != tc.want {
			t.Fatalf("fundamentalKindToType(%v) = %v, want %v", tc.kind, got, tc.want)
		}
	}
}

func TestSemaCovTypesParseIntLiteral(t *testing.T) {
	cases := []struct {
		in   string
		want int64
		ok   bool
	}{
		{"0", 0, true},
		{"42", 42, true},
		{"0x1A", 26, true},
		{"0Xff", 255, true},
		{"0b1010", 10, true},
		{"0B11", 3, true},
		{"0o77", 63, true},
		{"0O10", 8, true},
		{"0xZZ", 0, false},
		{"0b2", 0, false},
		{"0o9", 0, false},
		{"abc", 0, false},
	}
	for _, tc := range cases {
		got := parseIntLiteral(tc.in)
		if !tc.ok {
			if got != nil {
				t.Fatalf("parseIntLiteral(%q) = %v, want nil", tc.in, got)
			}
			continue
		}
		if got == nil || got.Int64() != tc.want {
			t.Fatalf("parseIntLiteral(%q) = %v, want %d", tc.in, got, tc.want)
		}
	}
}

func TestSemaCovTypesSwitchConstKey(t *testing.T) {
	cases := []struct {
		name string
		cv   *ConstVal
		want string
	}{
		{"nil", nil, ""},
		{"enum", &ConstVal{EnumMem: "Red"}, "enum:Red"},
		{"int", &ConstVal{IntVal: big.NewInt(42)}, "int:42"},
		{"bool_true", &ConstVal{Type: TBool, BoolVal: true}, "bool:true"},
		{"bool_false", &ConstVal{Type: TBool, BoolVal: false}, "bool:false"},
		{"str", &ConstVal{StrVal: "hello"}, "str:hello"},
		{"float_empty", &ConstVal{Type: TDouble, FloatVal: 1.5}, ""},
	}
	for _, tc := range cases {
		if got := switchConstKey(tc.cv); got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestSemaCovTypesIsVecOrSlotElem(t *testing.T) {
	c := newCovTypesChecker(Options{})
	vecID := &syntax.IdentExpr{Name: "v"}
	slotPtrID := &syntax.IdentExpr{Name: "sp"}
	arrID := &syntax.IdentExpr{Name: "a"}
	unknownID := &syntax.IdentExpr{Name: "u"}
	c.prog.ExprTypes[vecID] = MakeVec(TI32, false)
	c.prog.ExprTypes[slotPtrID] = MakePointer(MakeSlot(TI32, false), false)
	c.prog.ExprTypes[arrID] = MakeArray(TI32, 4)

	if c.isVecOrSlotElem(nil) {
		t.Fatal("nil should be false")
	}
	if !c.isVecOrSlotElem(&syntax.IndexExpr{Target: vecID, Index: &syntax.IntLitExpr{Lexeme: "0"}}) {
		t.Fatal("vec index should be true")
	}
	if !c.isVecOrSlotElem(&syntax.IndexExpr{Target: slotPtrID, Index: &syntax.IntLitExpr{Lexeme: "0"}}) {
		t.Fatal("slot ptr index should be true")
	}
	if !c.isVecOrSlotElem(&syntax.MemberExpr{Target: &syntax.IndexExpr{Target: vecID, Index: &syntax.IntLitExpr{Lexeme: "0"}}, Name: "f"}) {
		t.Fatal("member on vec index should be true")
	}
	if c.isVecOrSlotElem(&syntax.IndexExpr{Target: arrID, Index: &syntax.IntLitExpr{Lexeme: "0"}}) {
		t.Fatal("array index should be false")
	}
	if c.isVecOrSlotElem(&syntax.IndexExpr{Target: unknownID, Index: &syntax.IntLitExpr{Lexeme: "0"}}) {
		t.Fatal("unknown target index should be false")
	}
	if c.isVecOrSlotElem(vecID) {
		t.Fatal("bare vec ident should be false")
	}
}

func TestSemaCovTypesResolveType(t *testing.T) {
	pos := syntax.Pos{File: "t.ks", Line: 1, Column: 1}
	dep := &CheckedProgram{
		PkgName: "dep",
		PkgPath: EncodePkgPath("dep"),
		EnumsByName: map[string]*EnumInstance{
			"PubE":  {Type: &Type{Kind: Enum, Name: "PubE"}, Decl: &syntax.EnumDecl{Name: "PubE", Vis: syntax.VisPublic}},
			"PrivE": {Type: &Type{Kind: Enum, Name: "PrivE"}, Decl: &syntax.EnumDecl{Name: "PrivE", Vis: syntax.VisPrivate}},
		},
		StructsByName: map[string]*StructInstance{
			"PubS":  {Type: &Type{Kind: Struct, Name: "PubS"}, Decl: &syntax.StructDecl{Name: "PubS", Vis: syntax.VisPublic}},
			"PrivS": {Type: &Type{Kind: Struct, Name: "PrivS"}, Decl: &syntax.StructDecl{Name: "PrivS", Vis: syntax.VisPrivate}},
		},
		Ifaces: map[string]*syntax.InterfaceDecl{
			"PubI":  {Name: "PubI", Vis: syntax.VisPublic},
			"PrivI": {Name: "PrivI", Vis: syntax.VisPrivate},
		},
		Aliases: map[string]AliasInfo{
			"PubA":  {Type: TI64, Decl: &syntax.TypeAliasDecl{Name: "PubA", Vis: syntax.VisPublic}},
			"PrivA": {Type: TI64, Decl: &syntax.TypeAliasDecl{Name: "PrivA", Vis: syntax.VisPrivate}},
		},
	}

	c := newCovTypesChecker(Options{
		Metal:        false,
		IsKarex:      true,
		ImportedPkgs: map[string]*CheckedProgram{"dep": dep},
	})
	c.imports["dep"] = "dep"
	c.imports["conv"] = "conv"
	c.imports["io"] = "io"
	c.imports["metal"] = "metal"
	c.enumCache["LocalE"] = &EnumInstance{Type: &Type{Kind: Enum, Name: "LocalE"}}
	c.ifaces["LocalI"] = &syntax.InterfaceDecl{Name: "LocalI"}
	c.aliases["GlobalA"] = &syntax.TypeAliasDecl{Name: "GlobalA", Type: &syntax.FundamentalType{Kind: syntax.KW_I16}}

	sc := &scope{aliases: map[string]*Type{"ScopedA": TI8}}
	typeEnv := map[string]GenArg{"T": {IsType: true, Type: TUI32}}

	// Nil
	if got := c.resolveType(nil, sc, typeEnv); got != TInvalid {
		t.Fatalf("nil type = %v, want Invalid", got)
	}
	// Fundamental, Immut, Secret (valid & invalid), SlotHandle
	if got := c.resolveType(&syntax.FundamentalType{Kind: syntax.KW_I64}, sc, typeEnv); got != TI64 {
		t.Fatalf("fundamental = %v, want i64", got)
	}
	if got := c.resolveType(&syntax.ImmutType{Elem: &syntax.FundamentalType{Kind: syntax.KW_INT}}, sc, typeEnv); !got.IsImmut {
		t.Fatalf("immut int = %v, want IsImmut=true", got)
	}
	if got := c.resolveType(&syntax.SecretType{Elem: &syntax.FundamentalType{Kind: syntax.KW_UI8}}, sc, typeEnv); !got.IsSecret {
		t.Fatalf("secret ui8 = %v, want IsSecret=true", got)
	}
	if got := c.resolveType(&syntax.SlotHandleType{}, sc, typeEnv); got != TSlotHandle {
		t.Fatalf("slot handle = %v, want TSlotHandle", got)
	}
	// Ineligible secret produces diagnostic
	before := len(c.errors)
	_ = c.resolveType(&syntax.SecretType{Pos: pos, Elem: &syntax.FundamentalType{Kind: syntax.KW_I32}}, sc, typeEnv)
	if len(c.errors) != before+1 {
		t.Fatalf("expected error for secret i32, got %d", len(c.errors)-before)
	}

	// Pointer error cases
	for _, elem := range []syntax.TypeExpr{
		&syntax.FundamentalType{Kind: syntax.KW_VOID},
		&syntax.PointerType{Elem: &syntax.FundamentalType{Kind: syntax.KW_INT}},
		&syntax.NullableType{Elem: &syntax.FundamentalType{Kind: syntax.KW_INT}},
		&syntax.ViewType{Elem: &syntax.FundamentalType{Kind: syntax.KW_INT}},
	} {
		b := len(c.errors)
		_ = c.resolveType(&syntax.PointerType{Pos: pos, Elem: elem}, sc, typeEnv)
		if len(c.errors) != b+1 {
			t.Fatalf("expected pointer error for %T", elem)
		}
	}

	// Nullable error cases
	for _, elem := range []syntax.TypeExpr{
		&syntax.FundamentalType{Kind: syntax.KW_VOID},
		&syntax.NullableType{Elem: &syntax.FundamentalType{Kind: syntax.KW_INT}},
		&syntax.ViewType{Elem: &syntax.FundamentalType{Kind: syntax.KW_INT}},
	} {
		b := len(c.errors)
		_ = c.resolveType(&syntax.NullableType{Pos: pos, Elem: elem}, sc, typeEnv)
		if len(c.errors) != b+1 {
			t.Fatalf("expected nullable error for %T", elem)
		}
	}

	// Array valid & error cases
	if got := c.resolveType(&syntax.ArrayType{Pos: pos, Len: &syntax.IntLitExpr{Lexeme: "4"}, Elem: &syntax.FundamentalType{Kind: syntax.KW_INT}}, sc, typeEnv); got.Kind != Array || got.Len != 4 {
		t.Fatalf("array = %v, want [4]int", got)
	}
	for _, elem := range []syntax.TypeExpr{
		&syntax.FundamentalType{Kind: syntax.KW_VOID},
		&syntax.PointerType{Elem: &syntax.FundamentalType{Kind: syntax.KW_INT}},
		&syntax.ViewType{Elem: &syntax.FundamentalType{Kind: syntax.KW_INT}},
	} {
		b := len(c.errors)
		_ = c.resolveType(&syntax.ArrayType{Pos: pos, Len: &syntax.IntLitExpr{Lexeme: "2"}, Elem: elem}, sc, typeEnv)
		if len(c.errors) != b+1 {
			t.Fatalf("expected array error for %T", elem)
		}
	}

	// Bitset, View, Stream, Vec, Slot
	if got := c.resolveType(&syntax.BitsetType{Pos: pos, Len: &syntax.IntLitExpr{Lexeme: "16"}}, sc, typeEnv); got.Kind != Bitset || got.Len != 16 {
		t.Fatalf("bitset = %v, want bitset[16]", got)
	}
	if got := c.resolveType(&syntax.ViewType{Pos: pos, Elem: &syntax.FundamentalType{Kind: syntax.KW_CHAR}}, sc, typeEnv); got.Kind != View {
		t.Fatalf("view = %v, want view", got)
	}
	if got := c.resolveType(&syntax.StreamType{Pos: pos, Len: &syntax.IntLitExpr{Lexeme: "8"}, Elem: &syntax.FundamentalType{Kind: syntax.KW_INT}}, sc, typeEnv); got.Kind != Stream {
		t.Fatalf("stream = %v, want stream", got)
	}
	if got := c.resolveType(&syntax.VecType{Pos: pos, Elem: &syntax.FundamentalType{Kind: syntax.KW_INT}}, sc, typeEnv); got.Kind != Vec {
		t.Fatalf("vec = %v, want vec", got)
	}
	if got := c.resolveType(&syntax.SlotType{Pos: pos, Elem: &syntax.FundamentalType{Kind: syntax.KW_INT}}, sc, typeEnv); got.Kind != Slot {
		t.Fatalf("slot = %v, want slot", got)
	}

	// Mode gating: metal rejects stream, non-karex rejects vec/slot
	c.prog.Opts.Metal = true
	c.prog.Opts.IsKarex = false
	for _, te := range []syntax.TypeExpr{
		&syntax.StreamType{Pos: pos, Len: &syntax.IntLitExpr{Lexeme: "4"}, Elem: &syntax.FundamentalType{Kind: syntax.KW_INT}},
		&syntax.VecType{Pos: pos, Elem: &syntax.FundamentalType{Kind: syntax.KW_INT}},
		&syntax.SlotType{Pos: pos, Elem: &syntax.FundamentalType{Kind: syntax.KW_INT}},
	} {
		b := len(c.errors)
		_ = c.resolveType(te, sc, typeEnv)
		if len(c.errors) != b+1 {
			t.Fatalf("expected mode error for %T", te)
		}
	}
	c.prog.Opts.Metal = false
	c.prog.Opts.IsKarex = true

	// Unqualified NamedType: typeEnv, scoped alias, global alias, enum, iface, unknown
	if got := c.resolveType(&syntax.NamedType{Name: "T"}, sc, typeEnv); got != TUI32 {
		t.Fatalf("typeEnv T = %v, want ui32", got)
	}
	if got := c.resolveType(&syntax.NamedType{Name: "ScopedA"}, sc, typeEnv); got != TI8 {
		t.Fatalf("ScopedA = %v, want i8", got)
	}
	if got := c.resolveType(&syntax.NamedType{Name: "GlobalA"}, sc, typeEnv); got != TI16 {
		t.Fatalf("GlobalA = %v, want i16", got)
	}
	if got := c.resolveType(&syntax.NamedType{Name: "LocalE"}, sc, typeEnv); got.Kind != Enum {
		t.Fatalf("LocalE = %v, want Enum", got)
	}
	if got := c.resolveType(&syntax.NamedType{Name: "LocalI"}, sc, typeEnv); got.Kind != Interface {
		t.Fatalf("LocalI = %v, want Interface", got)
	}
	before = len(c.errors)
	if got := c.resolveType(&syntax.NamedType{Pos: pos, Name: "Missing"}, sc, typeEnv); got != TInvalid || len(c.errors) != before+1 {
		t.Fatalf("Missing = %v, errs=%d", got, len(c.errors)-before)
	}

	// Qualified stdlib NamedType
	if got := c.resolveType(&syntax.NamedType{Pos: pos, Pkg: "conv", Name: "StrBuf", TypeArgs: []syntax.TypeArg{{Expr: &syntax.IntLitExpr{Lexeme: "32"}}}}, sc, typeEnv); got == TInvalid {
		t.Fatal("conv.StrBuf[32] should resolve")
	}
	before = len(c.errors)
	if got := c.resolveType(&syntax.NamedType{Pos: pos, Pkg: "conv", Name: "StrBuf", TypeArgs: []syntax.TypeArg{{Expr: &syntax.IntLitExpr{Lexeme: "0"}}}}, sc, typeEnv); got != TInvalid || len(c.errors) != before+1 {
		t.Fatal("conv.StrBuf[0] should fail")
	}
	if got := c.resolveType(&syntax.NamedType{Pos: pos, Pkg: "io", Name: "Chunk", TypeArgs: []syntax.TypeArg{{Expr: &syntax.IntLitExpr{Lexeme: "64"}}}}, sc, typeEnv); got == TInvalid {
		t.Fatal("io.Chunk[64] should resolve")
	}
	before = len(c.errors)
	if got := c.resolveType(&syntax.NamedType{Pos: pos, Pkg: "io", Name: "Chunk", TypeArgs: []syntax.TypeArg{{Expr: &syntax.IntLitExpr{Lexeme: "0"}}}}, sc, typeEnv); got != TInvalid || len(c.errors) != before+1 {
		t.Fatal("io.Chunk[0] should fail")
	}
	if got := c.resolveType(&syntax.NamedType{Pos: pos, Pkg: "io", Name: "Parsed", TypeArgs: []syntax.TypeArg{{Type: &syntax.FundamentalType{Kind: syntax.KW_INT}}}}, sc, typeEnv); got == TInvalid {
		t.Fatal("io.Parsed[int] should resolve")
	}
	if got := c.resolveType(&syntax.NamedType{Pos: pos, Pkg: "metal", Name: "SpinLock", TypeArgs: []syntax.TypeArg{{Type: &syntax.FundamentalType{Kind: syntax.KW_INT}}}}, sc, typeEnv); got == TInvalid {
		t.Fatal("metal.SpinLock[int] should resolve")
	}

	// Qualified user dep NamedType (public & private)
	if got := c.resolveType(&syntax.NamedType{Pos: pos, Pkg: "dep", Name: "PubE"}, sc, typeEnv); got.Kind != Enum {
		t.Fatalf("dep.PubE = %v", got)
	}
	if got := c.resolveType(&syntax.NamedType{Pos: pos, Pkg: "dep", Name: "PubS"}, sc, typeEnv); got.Kind != Struct {
		t.Fatalf("dep.PubS = %v", got)
	}
	if got := c.resolveType(&syntax.NamedType{Pos: pos, Pkg: "dep", Name: "PubI"}, sc, typeEnv); got.Kind != Interface {
		t.Fatalf("dep.PubI = %v", got)
	}
	if got := c.resolveType(&syntax.NamedType{Pos: pos, Pkg: "dep", Name: "PubA"}, sc, typeEnv); got != TI64 {
		t.Fatalf("dep.PubA = %v", got)
	}
	for _, priv := range []string{"PrivE", "PrivS", "PrivI", "PrivA", "NoSuch"} {
		b := len(c.errors)
		if got := c.resolveType(&syntax.NamedType{Pos: pos, Pkg: "dep", Name: priv}, sc, typeEnv); got != TInvalid || len(c.errors) != b+1 {
			t.Fatalf("dep.%s = %v, newErrs=%d", priv, got, len(c.errors)-b)
		}
	}
}
