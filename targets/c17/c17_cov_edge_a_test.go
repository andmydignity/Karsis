package c17

import (
	"math/big"
	"strings"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func newCovEdgeGen(hardened bool) *generator {
	return &generator{
		prog:               &sema.CheckedProgram{},
		opts:               Options{Hardened: hardened},
		typeDefs:           make(map[string]bool),
		varTypes:           make(map[string]*sema.Type),
		streamCleanupNodes: make(map[string]string),
		letAliases:         make(map[string]string),
	}
}

func covIdent(name string, t *sema.Type) *ir.IdentExpr {
	e := &ir.IdentExpr{Name: name}
	e.Typ = t
	return e
}

func covLitInt(lex string, t *sema.Type) *ir.LitExpr {
	e := &ir.LitExpr{Kind: ir.LitInt, Lexeme: lex}
	e.Typ = t
	return e
}

func covLitStr(lex string) *ir.LitExpr {
	e := &ir.LitExpr{Kind: ir.LitString, Lexeme: lex}
	e.Typ = sema.MakeView(sema.TChar, true)
	return e
}

func covLitNil() *ir.LitExpr {
	e := &ir.LitExpr{Kind: ir.LitNil}
	e.Typ = sema.TNil
	return e
}

func covMember(base ir.Expr, name string, typ *sema.Type, autoDeref bool) *ir.MemberExpr {
	e := &ir.MemberExpr{Base: base, Name: name, AutoDeref: autoDeref}
	e.Typ = typ
	return e
}

func covCall(callee ir.Expr, target *sema.CallTarget, typ *sema.Type, args ...ir.Expr) *ir.CallExpr {
	e := &ir.CallExpr{Callee: callee, Target: target, Args: args}
	e.Typ = typ
	return e
}

func covStdCall(pkg, name string, sf *sema.StdFunc, targs []sema.GenArg, args ...ir.Expr) *ir.CallExpr {
	return &ir.CallExpr{
		Callee:  covMember(covIdent(pkg, nil), name, nil, false),
		StdPkg:  pkg,
		StdName: name,
		Target: &sema.CallTarget{
			Kind:     sema.CallStdFunc,
			StdFunc:  sf,
			TypeArgs: targs,
		},
		Args: args,
	}
}

func covBin(op syntax.Kind, l, r ir.Expr, typ *sema.Type) *ir.BinaryExpr {
	e := &ir.BinaryExpr{Op: op, Left: l, Right: r}
	e.Typ = typ
	return e
}

func covDeref(op ir.Expr, typ *sema.Type) *ir.DerefExpr {
	e := &ir.DerefExpr{Operand: op}
	e.Typ = typ
	return e
}

func covConv(to, typ *sema.Type, op ir.Expr) *ir.ConvExpr {
	e := &ir.ConvExpr{To: to, Operand: op}
	e.Typ = typ
	return e
}

func covSizeAlign(query string, targetT, typ *sema.Type) *ir.SizeAlignExpr {
	e := &ir.SizeAlignExpr{Query: query, TargetType: targetT}
	e.Typ = typ
	return e
}

func covIndex(target, idx ir.Expr, typ *sema.Type) *ir.IndexExpr {
	e := &ir.IndexExpr{Target: target, Index: idx}
	e.Typ = typ
	return e
}

func makeSecretBitset(n uint64) *sema.Type {
	return &sema.Type{Kind: sema.Bitset, Len: n, IsSecret: true}
}

func makeBitset(n uint64) *sema.Type {
	return &sema.Type{Kind: sema.Bitset, Len: n}
}

func TestC17CovEdgeA_EmitCall(t *testing.T) {
	g := newCovEdgeGen(false)
	gh := newCovEdgeGen(true)
	var b strings.Builder

	// emitViewCast (immut and mut)
	imViewU8 := sema.MakeView(sema.TUI8, true)
	mutViewU8 := sema.MakeView(sema.TUI8, false)
	if got := g.emitViewCast(imViewU8, "v"); !strings.Contains(got, "const ") {
		t.Fatalf("expected const in immut view cast, got %q", got)
	}
	if got := g.emitViewCast(mutViewU8, "v"); strings.Contains(got, "const ") {
		t.Fatalf("unexpected const in mut view cast, got %q", got)
	}

	// ctBitWidth (nil and non-nil)
	if got := ctBitWidth(nil); got != 64 {
		t.Fatalf("ctBitWidth(nil) = %d, want 64", got)
	}
	if got := ctBitWidth(sema.TUI32); got != 32 {
		t.Fatalf("ctBitWidth(u32) = %d, want 32", got)
	}

	// emitCallWithSecretScrub
	secI32 := sema.MakeSecret(sema.TI32)
	b.Reset()
	ex := covCall(covIdent("fn", nil), nil, secI32, covLitInt("1", sema.TI32))
	_ = g.emitCallWithSecretScrub(&b, ex, "fn_sret", []string{"1"}, []sema.ReturnInfo{{Type: secI32}}, false, true)
	if !strings.Contains(b.String(), "KARSIS_SCRUB_STACK_AND_RESET") {
		t.Fatalf("expected scrub for secret scalar out param, got %q", b.String())
	}

	b.Reset()
	_ = g.emitCallWithSecretScrub(&b, ex, "fn_pub", []string{"1"}, []sema.ReturnInfo{{Type: sema.TI32}}, false, true)
	if !strings.Contains(b.String(), "SRES") || !strings.Contains(b.String(), "KARSIS_SCRUB_REGS") {
		t.Fatalf("expected SRES scrub for single return, got %q", b.String())
	}

	b.Reset()
	gotVoid := g.emitCallWithSecretScrub(&b, ex, "fn_void", []string{"1"}, []sema.ReturnInfo{{Type: sema.TVoid}}, false, true)
	if gotVoid != "((void)0)" || !strings.Contains(b.String(), "KARSIS_SCRUB_STACK_AND_RESET") {
		t.Fatalf("expected void scrub, got %q / %q", gotVoid, b.String())
	}

	// emitConvCall
	// View -> View (with and without immut hint)
	b.Reset()
	convViewEx := covCall(covIdent("view", nil), &sema.CallTarget{Kind: sema.CallConv, ConvType: mutViewU8}, mutViewU8, covIdent("src", mutViewU8))
	if got := g.emitConvCall(&b, convViewEx, convViewEx.Target, imViewU8); !strings.Contains(got, "const ") {
		t.Fatalf("expected immut hint view cast, got %q", got)
	}
	if got := g.emitConvCall(&b, convViewEx, convViewEx.Target, nil); strings.Contains(got, "const ") {
		t.Fatalf("unexpected const in mut view cast, got %q", got)
	}

	// Bitset > 64: same length passthrough and diff length/int conversion
	bs128 := makeBitset(128)
	convBSSame := covCall(covIdent("bs", nil), &sema.CallTarget{Kind: sema.CallConv, ConvType: bs128}, bs128, covIdent("x", bs128))
	if got := g.emitConvCall(&b, convBSSame, convBSSame.Target, nil); got != "x" {
		t.Fatalf("expected passthrough for same-len bitset, got %q", got)
	}
	b.Reset()
	convBSInt := covCall(covIdent("bs", nil), &sema.CallTarget{Kind: sema.CallConv, ConvType: bs128}, bs128, covLitInt("42", sema.TUI64))
	if got := g.emitConvCall(&b, convBSInt, convBSInt.Target, nil); !strings.HasPrefix(got, "KARSIS_BS") {
		t.Fatalf("expected BS tmp for >64 bitset conv, got %q", got)
	}
	// Default cast
	convI32 := covCall(covIdent("i32", nil), &sema.CallTarget{Kind: sema.CallConv, ConvType: sema.TI32}, sema.TI32, covLitInt("7", sema.TI64))
	if got := g.emitConvCall(&b, convI32, convI32.Target, nil); !strings.Contains(got, "(int32_t)") {
		t.Fatalf("expected int32_t cast, got %q", got)
	}

	// emitMethodCall: nullable receiver (hardened and non-hardened)
	st := &sema.Type{Kind: sema.Struct, Name: "S", StructInfo: &sema.StructType{}}
	optST := sema.MakeNullable(st)
	mi := &sema.MethodInstance{CName: "S_foo", Params: []sema.ParamInfo{}, Returns: []sema.ReturnInfo{{Type: sema.TVoid}}}
	mcall := covCall(covMember(covIdent("optS", optST), "foo", sema.TVoid, false), &sema.CallTarget{Kind: sema.CallMethod, MethodInst: mi}, sema.TVoid)
	b.Reset()
	_ = gh.emitMethodCall(&b, mcall, mcall.Target)
	if !strings.Contains(b.String(), "KARSIS_FAULT_UNWIND") {
		t.Fatalf("expected hardened null check in emitMethodCall, got %q", b.String())
	}
	b.Reset()
	gotM := g.emitMethodCall(&b, mcall, mcall.Target)
	if !strings.Contains(gotM, "&optS.value") {
		t.Fatalf("expected &optS.value in non-hardened emitMethodCall, got %q", gotM)
	}

	// emitBuiltinMethodCall
	streamT := &sema.Type{Kind: sema.Stream, Elem: sema.TUI8}
	vecT := &sema.Type{Kind: sema.Vec, Elem: sema.TI32}
	slotT := &sema.Type{Kind: sema.Slot, Elem: sema.TI32}
	connT := &sema.Type{Kind: sema.Struct, PkgPath: stdNetPkg, Name: "TcpConn", StructInfo: &sema.StructType{}}
	optConnT := sema.MakeNullable(connT)
	strBufT := &sema.Type{Kind: sema.Struct, PkgPath: sema.EncodePkgPath("std/conv"), Name: "StrBuf", Len: 64, StructInfo: &sema.StructType{}}
	physT := &sema.Type{Kind: sema.Struct, PkgPath: stdMetalPkg, Name: "PhysAddr", StructInfo: &sema.StructType{}}
	optPhysT := sema.MakeNullable(physT)

	builtins := []struct {
		name  string
		recvT *sema.Type
		retT  *sema.Type
		targs []sema.GenArg
		args  []ir.Expr
		want  string
	}{
		{"stream.isClosed", streamT, sema.TBool, nil, nil, "read_closed"},
		{"vec.set", vecT, sema.TVoid, nil, []ir.Expr{covLitInt("0", sema.TSizeT), covLitInt("1", sema.TI32)}, "_set("},
		{"slot.set", slotT, sema.TVoid, nil, []ir.Expr{covLitInt("0", sema.TSlotHandle), covLitInt("1", sema.TI32)}, "_set("},
		{"net.TcpConn.setTimeout", optConnT, sema.TI32, nil, []ir.Expr{covLitInt("100", sema.TUI64)}, "setTimeout(&c.value"},
		{"net.TcpConn.close", optConnT, sema.TVoid, nil, nil, "KARSIS_STD_net_conn_close(&c.value)"},
		{"conv.StrBuf.reset", strBufT, sema.TVoid, nil, nil, "karsis_strbuf_reset"},
		{"conv.StrBuf.ch", strBufT, sema.TVoid, nil, []ir.Expr{covLitInt("65", sema.TChar)}, "karsis_strbuf_ch"},
		{"conv.StrBuf.fmt", strBufT, sema.TVoid, []sema.GenArg{{Type: sema.TBool}}, []ir.Expr{covLitInt("1", sema.TBool)}, "karsis_strbuf_fmt_bool"},
		{"conv.StrBuf.fmt", strBufT, sema.TVoid, []sema.GenArg{{Type: sema.TUI64}}, []ir.Expr{covLitInt("9", sema.TUI64)}, "karsis_strbuf_fmt_u64"},
		{"conv.StrBuf.fmtRadix", strBufT, sema.TVoid, nil, []ir.Expr{covLitInt("255", sema.TUI64), covLitInt("16", sema.TUI8)}, "karsis_strbuf_fmtRadix"},
		{"metal.PhysAddr.toPageFrame", physT, optPhysT, nil, nil, "KARSIS_METAL_PAGE_SIZE"},
		{"unknown.builtin", st, sema.TVoid, nil, nil, "0"},
	}
	for _, tc := range builtins {
		b.Reset()
		ce := covCall(covMember(covIdent("c", tc.recvT), "m", tc.retT, false), &sema.CallTarget{
			Kind:       sema.CallBuiltinMethod,
			MethodName: tc.name,
			TypeArgs:   tc.targs,
		}, tc.retT, tc.args...)
		got := g.emitBuiltinMethodCall(&b, ce, ce.Target)
		if !strings.Contains(got, tc.want) {
			t.Fatalf("emitBuiltinMethodCall(%s) = %q, want substring %q", tc.name, got, tc.want)
		}
	}
}

func TestC17CovEdgeA_MultiReturnAndCall(t *testing.T) {
	g := newCovEdgeGen(false)
	gh := newCovEdgeGen(true)
	var b strings.Builder

	// multiReturnDiscardCType
	if got := g.multiReturnDiscardCType(nil, 0); got != "int32_t" {
		t.Fatalf("nil target = %q", got)
	}
	mi := &sema.MethodInstance{CName: "M_ret", Returns: []sema.ReturnInfo{{Type: sema.TUI64}}}
	if got := g.multiReturnDiscardCType(&sema.CallTarget{Kind: sema.CallMethod, MethodInst: mi}, 0); got != "uint64_t" {
		t.Fatalf("method return = %q", got)
	}
	if got := g.multiReturnDiscardCType(&sema.CallTarget{Kind: sema.CallConv}, 0); got != "int32_t" {
		t.Fatalf("fallback return = %q", got)
	}

	// emitMultiCall nil target
	g.emitMultiCall(&b, covCall(covIdent("x", nil), nil, sema.TVoid), []string{"&a"})

	mutCharView := sema.MakeView(sema.TChar, false)
	imCharView := sema.MakeView(sema.TChar, true)
	secCharView := sema.MakeView(sema.MakeSecret(sema.TChar), false)
	mutU8View := sema.MakeView(sema.TUI8, false)
	secU8View := sema.MakeView(sema.MakeSecret(sema.TUI8), false)

	// std multi-calls
	stdCases := []struct {
		name string
		call *ir.CallExpr
		outs []string
		want string
	}{
		{"os.argv", covStdCall("os", "argv", nil, nil, covLitInt("0", sema.TSizeT), covIdent("buf", mutCharView)), []string{"&o0", "&o1"}, "karsis_os_argv"},
		{"os.getenv nil bufT", covStdCall("os", "getenv", nil, nil, covLitStr(`"K"`), covIdent("buf", nil)), []string{"&o0", "&o1"}, "karsis_os_getenv"},
		{"os.getenv secret", covStdCall("os", "getenv", nil, nil, covLitStr(`"K"`), covIdent("sbuf", secCharView)), []string{"&o0", "&o1"}, ", 1);"},
		{"os.cwd", covStdCall("os", "cwd", nil, nil, covIdent("buf", mutCharView)), []string{"&o0", "&o1"}, "karsis_os_cwd"},
		{"conv.fmtFloat", covStdCall("conv", "fmtFloat", nil, nil, covLitInt("1", sema.TDouble), covLitInt("2", sema.TUI8), covIdent("buf", mutCharView)), []string{"&o0", "&o1"}, "KARSIS_STD_conv_fmtFloat"},
		{"io.read pub", covStdCall("io", "read", nil, []sema.GenArg{{Type: sema.TUI8}}, covIdent("buf", mutU8View)), []string{"&o0", "&o1"}, "KARSIS_STD_io_read("},
		{"io.read sec", covStdCall("io", "read", nil, []sema.GenArg{{Type: sema.MakeSecret(sema.TUI8)}}, covIdent("sbuf", secU8View)), []string{"&o0", "&o1"}, "KARSIS_STD_io_read_secret"},
		{"io.termInfo", covStdCall("io", "termInfo", nil, nil), []string{"&o0", "&o1"}, "KARSIS_STD_io_termInfo"},
		{"fs.readFile pub", covStdCall("fs", "readFile", nil, nil, covIdent("p", imCharView), covIdent("buf", mutU8View)), []string{"&o0", "&o1"}, "KARSIS_STD_fs_readFile("},
		{"fs.readFile sec", covStdCall("fs", "readFile", nil, nil, covIdent("p", imCharView), covIdent("sbuf", secU8View)), []string{"&o0", "&o1"}, "KARSIS_WIPE_BYTES"},
	}
	for _, tc := range stdCases {
		b.Reset()
		g.emitMultiCall(&b, tc.call, tc.outs)
		if !strings.Contains(b.String(), tc.want) {
			t.Fatalf("emitMultiCall(%s) = %q, want %q", tc.name, b.String(), tc.want)
		}
	}

	// CallUserFunc with secret scrub
	b.Reset()
	fi := &sema.FuncInstance{Name: "secfn", CName: "secfn_c", HasSecret: true, Params: []sema.ParamInfo{{Type: sema.TI32}}}
	g.emitMultiCall(&b, covCall(covIdent("secfn", nil), &sema.CallTarget{Kind: sema.CallUserFunc, FuncInst: fi}, sema.TVoid, covLitInt("1", sema.TI32)), []string{"&o0", "&o1"})
	if !strings.Contains(b.String(), "KARSIS_SCRUB_STACK_AND_RESET") {
		t.Fatalf("expected secret scrub for CallUserFunc multi-call, got %q", b.String())
	}

	// CallMethod with secret scrub
	b.Reset()
	secMI := &sema.MethodInstance{CName: "S_sec", HasSecret: true, Params: []sema.ParamInfo{{Type: sema.TI32}}}
	g.emitMultiCall(&b, covCall(covMember(covIdent("s", sema.TI32), "sec", sema.TVoid, false), &sema.CallTarget{Kind: sema.CallMethod, MethodInst: secMI}, sema.TVoid, covLitInt("1", sema.TI32)), []string{"&o0", "&o1"})
	if !strings.Contains(b.String(), "KARSIS_SCRUB_STACK_AND_RESET") {
		t.Fatalf("expected secret scrub for CallMethod multi-call, got %q", b.String())
	}

	// CallBuiltinMethod with nullable receiver (hardened & non-hardened)
	fileT := &sema.Type{Kind: sema.Struct, PkgPath: stdFsPkg, Name: "File", StructInfo: &sema.StructType{}}
	optFileT := sema.MakeNullable(fileT)
	rsCall := covCall(covMember(covIdent("f", optFileT), "readSecret", sema.TVoid, false),
		&sema.CallTarget{Kind: sema.CallBuiltinMethod, MethodName: "fs.File.readSecret"}, sema.TVoid, covIdent("buf", mutU8View))
	b.Reset()
	gh.emitMultiCall(&b, rsCall, []string{"&o0", "&o1"})
	if !strings.Contains(b.String(), "KARSIS_FAULT_UNWIND") || !strings.Contains(b.String(), "KARSIS_STD_fs_file_readSecret") {
		t.Fatalf("expected hardened null check + readSecret, got %q", b.String())
	}
	b.Reset()
	g.emitMultiCall(&b, rsCall, []string{"&o0", "&o1"})
	if !strings.Contains(b.String(), "&f.value") {
		t.Fatalf("expected &f.value in non-hardened readSecret, got %q", b.String())
	}

	// net.UdpSocket.recvFrom and sendTo
	udpT := &sema.Type{Kind: sema.Struct, PkgPath: stdNetPkg, Name: "UdpSocket", StructInfo: &sema.StructType{}}
	b.Reset()
	g.emitMultiCall(&b, covCall(covMember(covIdent("u", udpT), "recvFrom", sema.TVoid, false),
		&sema.CallTarget{Kind: sema.CallBuiltinMethod, MethodName: "net.UdpSocket.recvFrom"}, sema.TVoid, covIdent("buf", mutU8View)), []string{"&o0", "&o1", "&o2"})
	if !strings.Contains(b.String(), "KARSIS_STD_net_udp_recvFrom") {
		t.Fatalf("expected recvFrom, got %q", b.String())
	}
	b.Reset()
	g.emitMultiCall(&b, covCall(covMember(covIdent("u", udpT), "sendTo", sema.TVoid, false),
		&sema.CallTarget{Kind: sema.CallBuiltinMethod, MethodName: "net.UdpSocket.sendTo"}, sema.TVoid, covIdent("buf", sema.MakeView(sema.TUI8, true)), covIdent("addr", nil)), []string{"&o0", "&o1"})
	if !strings.Contains(b.String(), "KARSIS_STD_net_udp_sendTo") {
		t.Fatalf("expected sendTo, got %q", b.String())
	}
}

func TestC17CovEdgeA_CTCmpAndExpr(t *testing.T) {
	g := newCovEdgeGen(false)
	gh := newCovEdgeGen(true)
	var b strings.Builder

	// emitCTCmp: __int128 widen (signed vs u64) for all 6 ops
	for _, op := range []syntax.Kind{syntax.EQ, syntax.NE, syntax.LT, syntax.GT, syntax.LE, syntax.GE} {
		got := emitCTCmp(op, sema.TI64, sema.TUI64, "a", "b")
		if !strings.Contains(got, "__int128") {
			t.Fatalf("emitCTCmp(%v, i64, u64) = %q, want __int128", op, got)
		}
	}
	// emitCTCmp: non-int128 EQ, NE, and default fallback
	if got := emitCTCmp(syntax.EQ, sema.TI32, sema.TI32, "a", "b"); !strings.Contains(got, "KARSIS_CT_EQ_ZERO_U64") {
		t.Fatalf("expected KARSIS_CT_EQ_ZERO_U64, got %q", got)
	}
	if got := emitCTCmp(syntax.NE, sema.TI32, sema.TI32, "a", "b"); !strings.Contains(got, "^ 1u") {
		t.Fatalf("expected ^ 1u, got %q", got)
	}
	if got := emitCTCmp(syntax.PLUS, sema.TI32, sema.TI32, "a", "b"); !strings.Contains(got, "KARSIS_CT_EQ_ZERO_U64") {
		t.Fatalf("expected default fallback in emitCTCmp, got %q", got)
	}

	// emitExprC: nil, DerefExpr, SizeAlignExpr (alignof & sizeof), unknown (RangeExpr)
	if got := g.emitExprC(&b, nil, nil); got != "0" {
		t.Fatalf("emitExprC(nil) = %q", got)
	}
	if got := g.emitExprC(&b, covDeref(covIdent("p", sema.MakePointer(sema.TI32, false)), sema.TI32), nil); got != "(*p)" {
		t.Fatalf("emitExprC(deref) = %q", got)
	}
	if got := g.emitExprC(&b, covSizeAlign("alignof", sema.TI64, sema.TSizeT), nil); !strings.Contains(got, "KARSIS_ALIGNOF") {
		t.Fatalf("emitExprC(alignof) = %q", got)
	}
	if got := g.emitExprC(&b, covSizeAlign("sizeof", sema.TI64, sema.TSizeT), nil); !strings.Contains(got, "sizeof") {
		t.Fatalf("emitExprC(sizeof) = %q", got)
	}
	if got := g.emitExprC(&b, &ir.RangeExpr{}, nil); got != "0" {
		t.Fatalf("emitExprC(unknown) = %q", got)
	}

	// emitLitExprC: large SizeT, String->Array, String->nil hint, Nil->nil hint, unknown LitKind
	if got := g.emitLitExprC(&b, covLitInt("3000000000", sema.TSizeT), sema.TSizeT); got != "3000000000ULL" {
		t.Fatalf("emitLitExprC(large size_t) = %q", got)
	}
	b.Reset()
	arrChar := sema.MakeArray(sema.TChar, 8)
	if got := g.emitLitExprC(&b, covLitStr(`"hi"`), arrChar); !strings.HasPrefix(got, "KARSIS_STR") || !strings.Contains(b.String(), "memcpy") {
		t.Fatalf("emitLitExprC(str->arr) = %q / %q", got, b.String())
	}
	if got := g.emitLitExprC(&b, covLitStr(`"hi"`), nil); got != `"hi"` {
		t.Fatalf("emitLitExprC(str nil hint) = %q", got)
	}
	if got := g.emitLitExprC(&b, covLitNil(), nil); got != "0" {
		t.Fatalf("emitLitExprC(nil) = %q", got)
	}
	if got := g.emitLitExprC(&b, &ir.LitExpr{Kind: ir.LitKind(99)}, nil); got != "0" {
		t.Fatalf("emitLitExprC(unknown) = %q", got)
	}

	// emitConvExprC
	imViewU8 := sema.MakeView(sema.TUI8, true)
	mutViewU8 := sema.MakeView(sema.TUI8, false)
	secMutViewU8 := sema.MakeSecret(mutViewU8)
	b.Reset()
	if got := g.emitConvExprC(&b, covConv(nil, sema.TI32, covLitInt("1", sema.TI64)), nil); !strings.Contains(got, "(int32_t)") {
		t.Fatalf("emitConvExprC(To==nil) = %q", got)
	}
	if got := g.emitConvExprC(&b, covConv(secMutViewU8, secMutViewU8, covIdent("v", mutViewU8)), imViewU8); !strings.Contains(got, "const ") {
		t.Fatalf("emitConvExprC(secret view cast immut hint) = %q", got)
	}
	if got := g.emitConvExprC(&b, covConv(mutViewU8, mutViewU8, covLitStr(`"ab"`)), imViewU8); !strings.Contains(got, "KARSIS_IMVIEW") {
		t.Fatalf("emitConvExprC(str lit view immut hint) = %q", got)
	}
	st := &sema.Type{Kind: sema.Struct, Name: "BoxS", StructInfo: &sema.StructType{}}
	optST := sema.MakeNullable(st)
	if got := g.emitConvExprC(&b, covConv(st, st, covIdent("o", optST)), nil); !strings.Contains(got, ".value") {
		t.Fatalf("emitConvExprC(nullable->struct) = %q", got)
	}
	if got := g.emitConvExprC(&b, covConv(mutViewU8, mutViewU8, covIdent("v", mutViewU8)), imViewU8); !strings.Contains(got, "const ") {
		t.Fatalf("emitConvExprC(view->view immut hint) = %q", got)
	}

	// emitBinaryExprC
	ptrI32 := sema.MakePointer(sema.TI32, false)
	secBool := sema.MakeSecret(sema.TBool)
	ptrSecBool := sema.MakePointer(secBool, false)
	// LAND && isSecretCmpExpr with right pointer
	if got := g.emitBinaryExprC(&b, covBin(syntax.LAND, covIdent("a", secBool), covIdent("pb", ptrSecBool), secBool), nil); !strings.Contains(got, "(*(pb))") {
		t.Fatalf("expected deref right ptr in secret LAND, got %q", got)
	}
	// LAND non-secret with right pointer
	if got := g.emitBinaryExprC(&b, covBin(syntax.LAND, covIdent("a", sema.TBool), covIdent("pb", sema.MakePointer(sema.TBool, false)), sema.TBool), nil); !strings.Contains(got, "(*(pb))") {
		t.Fatalf("expected deref right ptr in LAND, got %q", got)
	}
	// General binary with right pointer
	if got := g.emitBinaryExprC(&b, covBin(syntax.PLUS, covLitInt("1", sema.TI32), covIdent("p", ptrI32), sema.TI32), nil); !strings.Contains(got, "(*(p))") {
		t.Fatalf("expected deref right ptr in PLUS, got %q", got)
	}
	// NIL == opt and NIL != opt
	optI32 := sema.MakeNullable(sema.TI32)
	if got := g.emitBinaryExprC(&b, covBin(syntax.EQ, covLitNil(), covIdent("o", optI32), sema.TBool), nil); !strings.Contains(got, ".valid == 0") {
		t.Fatalf("expected .valid == 0, got %q", got)
	}
	if got := g.emitBinaryExprC(&b, covBin(syntax.NE, covLitNil(), covIdent("o", optI32), sema.TBool), nil); !strings.Contains(got, ".valid != 0") {
		t.Fatalf("expected .valid != 0, got %q", got)
	}
	// Nullable compared against non-NIL value
	if got := g.emitBinaryExprC(&b, covBin(syntax.EQ, covIdent("o", optI32), covLitInt("5", sema.TI32), sema.TBool), nil); !strings.Contains(got, ".value") {
		t.Fatalf("expected narrowed opt .value, got %q", got)
	}
	// Secret bitset <= 32 (< 32) and > 32 (< 64)
	sbs12 := makeSecretBitset(12)
	sbs48 := makeSecretBitset(48)
	if got := g.emitBinaryExprC(&b, covBin(syntax.AMP, covIdent("x", sbs12), covIdent("y", sbs12), sbs12), nil); !strings.Contains(got, "KARSIS_SECRET_BARRIER_U32") {
		t.Fatalf("expected secret bitset u32 barrier, got %q", got)
	}
	if got := g.emitBinaryExprC(&b, covBin(syntax.PIPE, covIdent("x", sbs48), covIdent("y", sbs48), sbs48), nil); !strings.Contains(got, "KARSIS_SECRET_BARRIER_U64") {
		t.Fatalf("expected secret bitset u64 barrier, got %q", got)
	}
	// Bitset > 64 with rem != 0: AMP, EQ, NE
	bs70 := makeBitset(70)
	b.Reset()
	_ = g.emitBinaryExprC(&b, covBin(syntax.AMP, covIdent("x", bs70), covIdent("y", bs70), bs70), nil)
	if !strings.Contains(b.String(), "&= 0x3Fu") {
		t.Fatalf("expected remainder mask &= 0x3Fu, got %q", b.String())
	}
	b.Reset()
	_ = g.emitBinaryExprC(&b, covBin(syntax.EQ, covIdent("x", bs70), covIdent("y", bs70), sema.TBool), nil)
	if !strings.Contains(b.String(), "memcmp(") || !strings.Contains(b.String(), "== 0") {
		t.Fatalf("expected memcmp == 0, got %q", b.String())
	}
	b.Reset()
	_ = g.emitBinaryExprC(&b, covBin(syntax.NE, covIdent("x", bs70), covIdent("y", bs70), sema.TBool), nil)
	if !strings.Contains(b.String(), "memcmp(") || !strings.Contains(b.String(), "!= 0") {
		t.Fatalf("expected memcmp != 0, got %q", b.String())
	}

	// emitMemberExprC: std float const, imported pkg const, imported pkg enum, ptr-to-array len, nullable non-lvalue hardened & non-hardened
	g.prog.ImportedPkgs = map[string]*sema.CheckedProgram{
		"dep": {
			PkgName: "dep",
			Globals: []*sema.GlobalInstance{
				{Name: "CVAL", IsConst: true, Val: &sema.ConstVal{Type: sema.TI32, IntVal: big.NewInt(77)}},
			},
			Enums: []*sema.EnumInstance{
				{
					Decl: &syntax.EnumDecl{Name: "Color"},
					Type: &sema.Type{Kind: sema.Enum, Name: "Color", PkgPath: "dep"},
				},
			},
		},
	}
	// std math float const (PI)
	if got := g.emitMemberExprC(&b, covMember(covIdent("math", nil), "PI", sema.TDouble, false)); !strings.Contains(got, "3.14") {
		t.Fatalf("expected math.PI float value, got %q", got)
	}
	// imported pkg const
	if got := g.emitMemberExprC(&b, covMember(covIdent("dep", nil), "CVAL", sema.TI32, false)); !strings.Contains(got, "77") {
		t.Fatalf("expected imported const 77, got %q", got)
	}
	// imported pkg enum member
	if got := g.emitMemberExprC(&b, covMember(covMember(covIdent("dep", nil), "Color", nil, false), "Red", sema.TI32, false)); !strings.Contains(got, "KARSIS_ENUM_") {
		t.Fatalf("expected imported enum member, got %q", got)
	}
	// len on pointer to array
	ptrArr := sema.MakePointer(sema.MakeArray(sema.TUI8, 16), false)
	if got := g.emitMemberExprC(&b, covMember(covIdent("pa", ptrArr), "len", sema.TSizeT, false)); got != "((size_t)16ULL)" {
		t.Fatalf("expected ((size_t)16ULL), got %q", got)
	}
	// Nullable base member: hardened non-lvalue and non-hardened
	nonLvalOpt := covCall(covIdent("getOpt", nil), nil, optST)
	b.Reset()
	if got := gh.emitMemberExprC(&b, covMember(nonLvalOpt, "f", sema.TI32, false)); !strings.Contains(got, ".value.f") {
		t.Fatalf("expected .value.f for hardened non-lvalue opt member, got %q", got)
	}
	b.Reset()
	if got := g.emitMemberExprC(&b, covMember(covIdent("o", optST), "f", sema.TI32, false)); got != "o.value.f" {
		t.Fatalf("expected o.value.f for non-hardened opt member, got %q", got)
	}

	// isImmutLvalue: nil, IndexExpr, DerefExpr
	if g.isImmutLvalue(nil) {
		t.Fatalf("expected false for nil")
	}
	immArr := sema.MakeArray(sema.TI32, 4)
	immArr.IsImmut = true
	if !g.isImmutLvalue(covIndex(covIdent("arr", immArr), covLitInt("0", sema.TSizeT), sema.TI32)) {
		t.Fatalf("expected true for index of immut array")
	}
	if !g.isImmutLvalue(covDeref(covIdent("p", immArr), sema.TI32)) {
		t.Fatalf("expected true for deref of immut operand")
	}
}
