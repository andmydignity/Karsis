package c17

import (
	"fmt"
	"strings"

	"karsis/sema"
)

type stdTypeKey struct {
	pkg  string
	name string
}

type stdTypeInfo struct {
	cType    string
	optCType string
}

var (
	stdNetPkg    = sema.EncodePkgPath("std/net")
	stdFsPkg     = sema.EncodePkgPath("std/fs")
	stdMetalPkg  = sema.EncodePkgPath("std/metal")
	stdTimePkg   = sema.EncodePkgPath("std/time")
	stdIOPkg     = sema.EncodePkgPath("std/io")
	stdAtomicPkg = sema.EncodePkgPath("std/atomic")
	stdConvPkg   = sema.EncodePkgPath("std/conv")
	stdSlicePkg  = sema.EncodePkgPath("std/slice")
)

var stdTypes = map[stdTypeKey]stdTypeInfo{
	{stdMetalPkg, "PhysAddr"}:  {cType: "KARSIS_METAL_ADDR"},
	{stdMetalPkg, "VirtAddr"}:  {cType: "KARSIS_METAL_ADDR"},
	{stdMetalPkg, "PageFrame"}: {cType: "KARSIS_METAL_ADDR"},
	{stdMetalPkg, "PageFlags"}: {cType: "KARSIS_METAL_PAGE_FLAGS"},
	{stdMetalPkg, "TrapInfo"}:  {cType: "KARSIS_METAL_TRAP_INFO"},

	{stdFsPkg, "File"}:     {cType: "KARSIS_FS_FILE", optCType: "KARSIS_OPT_FS_FILE"},
	{stdFsPkg, "Dir"}:      {cType: "KARSIS_FS_DIR", optCType: "KARSIS_OPT_FS_DIR"},
	{stdFsPkg, "FileInfo"}: {cType: "KARSIS_FS_INFO", optCType: "KARSIS_OPT_FS_INFO"},

	{stdTimePkg, "Duration"}:   {cType: "uint64_t"},
	{stdTimePkg, "Instant"}:    {cType: "uint64_t"},
	{stdTimePkg, "Deadline"}:   {cType: "KARSIS_TIME_DEADLINE"},
	{stdTimePkg, "Cancel"}:     {cType: "KARSIS_TIME_CANCEL"},
	{stdTimePkg, "SystemTime"}: {cType: "KARSIS_TIME_SYSTEMTIME"},
	{stdTimePkg, "DateTime"}:   {cType: "KARSIS_TIME_DATETIME"},

	{stdIOPkg, "TermInfo"}: {cType: "KARSIS_IO_TERMINFO"},

	{stdAtomicPkg, "Bool"}: {cType: "KARSIS_ATOMIC_BOOL"},

	{stdNetPkg, "IpAddr"}:      {cType: "KARSIS_NET_IP"},
	{stdNetPkg, "SockAddr"}:    {cType: "KARSIS_NET_SOCKADDR"},
	{stdNetPkg, "SocketAddr"}:  {cType: "KARSIS_NET_SOCKADDR"},
	{stdNetPkg, "TcpConn"}:     {cType: "KARSIS_NET_TCP_CONN", optCType: "KARSIS_OPT_TCP_CONN"},
	{stdNetPkg, "TcpListener"}: {cType: "KARSIS_NET_TCP_LISTENER", optCType: "KARSIS_OPT_TCP_LISTENER"},
	{stdNetPkg, "UdpSocket"}:   {cType: "KARSIS_NET_UDP_SOCK", optCType: "KARSIS_OPT_UDP_SOCK"},
}

var stdEnumPkgPaths = map[string]bool{
	stdIOPkg:    true,
	stdConvPkg:  true,
	stdSlicePkg: true,
	stdFsPkg:    true,
	stdMetalPkg: true,
}

func (g *generator) cType(t *sema.Type) string {
	if t == nil {
		return "void"
	}
	if t.IsSecret {
		return g.cType(sema.StripSecret(t))
	}
	switch t.Kind {
	case sema.Void:
		return "void"
	case sema.Bool, sema.Char, sema.UI8:
		return "uint8_t"
	case sema.I8:
		return "int8_t"
	case sema.I16:
		return "int16_t"
	case sema.I32:
		return "int32_t"
	case sema.I64:
		return "int64_t"
	case sema.UI16:
		return "uint16_t"
	case sema.UI32:
		return "uint32_t"
	case sema.UI64:
		return "uint64_t"
	case sema.SizeT:
		return "size_t"
	case sema.Float:
		return "float"
	case sema.Double:
		return "double"
	case sema.UntypedInt:
		return "int32_t"
	case sema.UntypedFloat:
		return "double"
	case sema.SlotHandle:
		return "KARSIS_SLOT_HANDLE"
	case sema.Bitset:
		if t.Len <= 8 {
			return "uint8_t"
		}
		if t.Len <= 16 {
			return "uint16_t"
		}
		if t.Len <= 32 {
			return "uint32_t"
		}
		if t.Len <= 64 {
			return "uint64_t"
		}
		g.ensureBitsetWrapper(t)
		return "KARSIS_" + t.Canonical()
	case sema.Array:
		g.ensureArrayWrapper(t)
		return "KARSIS_" + t.Canonical()
	case sema.View:
		g.ensureViewWrapper(t)
		return "KARSIS_" + t.Canonical()
	case sema.Nullable:
		if t.Elem != nil {
			if info, ok := stdTypes[stdTypeKey{t.Elem.PkgPath, t.Elem.Name}]; ok && info.optCType != "" {
				return info.optCType
			}
		}
		g.ensureOptWrapper(t)
		return "KARSIS_" + t.Canonical()
	case sema.Pointer:
		if t.IsImmut {
			return "const " + g.cType(t.Elem) + " *"
		}
		return g.cType(t.Elem) + " *"
	case sema.Vec:
		g.ensureVecWrapper(t)
		return "KARSIS_" + t.Canonical()
	case sema.Slot:
		g.ensureSlotWrapper(t)
		return "KARSIS_" + t.Canonical()
	case sema.Stream:
		g.ensureStreamWrapper(t)
		return "KARSIS_" + t.Canonical() + " *"
	case sema.Enum:
		if stdEnumPkgPaths[t.PkgPath] {
			return "int32_t"
		}
		return "KARSIS_E_" + t.Canonical()
	case sema.Struct, sema.Box:
		if t.PkgPath == stdConvPkg && t.Name == "StrBuf" {
			g.ensureStrBufWrapper(t.Len)
			return fmt.Sprintf("KARSIS_STRBUF_%d", t.Len)
		}
		if t.PkgPath == stdIOPkg && t.Name == "Chunk" {
			g.ensureIOChunkWrapper(t.Len)
			return fmt.Sprintf("KARSIS_IO_CHUNK_%d", t.Len)
		}
		if t.PkgPath == stdIOPkg && t.Name == "Parsed" {
			valT := sema.TI32
			if len(t.GenArgs) > 0 && t.GenArgs[0].IsType {
				valT = t.GenArgs[0].Type
			}
			key := valT.Canonical()
			g.ensureIOParsedWrapper(valT)
			return "KARSIS_IO_PARSED_" + key
		}
		if info, ok := stdTypes[stdTypeKey{t.PkgPath, t.Name}]; ok {
			return info.cType
		}
		return sema.StructCName(t)
	default:
		return "int32_t"
	}
}

var runtimeDefinedWrappers = map[string]bool{
	"VIEW_char":   true,
	"IMVIEW_char": true,
	"VIEW_ui8":    true,
	"IMVIEW_ui8":  true,
}

func (g *generator) emitWrapperDef(dst *strings.Builder, t *sema.Type) {
	key := t.Canonical()
	if g.opts.Mode != "lib" && runtimeDefinedWrappers[key] {
		return
	}
	switch t.Kind {
	case sema.Bitset:
		bytes := (t.Len + 7) / 8
		g.emitGuardedDef(dst, "KARSIS_DEF_"+key, fmt.Sprintf("typedef struct KARSIS_%s { uint8_t bytes[%d]; } KARSIS_%s;\n", key, bytes, key))
	case sema.Array:
		if t.Tiled {
			g.emitTiledArrayWrapper(dst, t)
			return
		}
		elemC := g.cType(t.Elem)
		g.emitGuardedDef(dst, "KARSIS_DEF_"+key, fmt.Sprintf("typedef struct KARSIS_%s { %s data[%d]; } KARSIS_%s;\n", key, elemC, t.Len, key))
	case sema.View:
		elemC := g.cType(t.Elem)
		qual := ""
		if t.IsImmut {
			qual = "const "
		}
		g.emitGuardedDef(dst, "KARSIS_DEF_"+key, fmt.Sprintf("typedef struct KARSIS_%s { %s%s *data; size_t len; } KARSIS_%s;\n", key, qual, elemC, key))
	case sema.Nullable:
		elemC := g.cType(t.Elem)
		fmt.Fprintf(dst, "#ifndef KARSIS_DEF_%s\n#define KARSIS_DEF_%s\ntypedef struct KARSIS_%s { %s value; uint8_t valid; } KARSIS_%s;\n#endif\n", key, key, key, elemC, key)
	}
}

func (g *generator) ensureSimpleWrapper(t *sema.Type) {
	key := t.Canonical()
	if g.typeDefs[key] {
		return
	}
	if t.Elem != nil {
		g.cType(t.Elem)
	}
	g.typeDefs[key] = true
	g.emitWrapperDef(&g.typeBuf, t)
}

func (g *generator) ensureBitsetWrapper(t *sema.Type) { g.ensureSimpleWrapper(t) }
func (g *generator) ensureArrayWrapper(t *sema.Type)  { g.ensureSimpleWrapper(t) }
func (g *generator) ensureViewWrapper(t *sema.Type)   { g.ensureSimpleWrapper(t) }
func (g *generator) ensureOptWrapper(t *sema.Type)    { g.ensureSimpleWrapper(t) }

func writeTmpl(dst *strings.Builder, tmpl string, kv ...string) {
	dst.WriteString(strings.NewReplacer(kv...).Replace(tmpl))
}

func (g *generator) ensureVecWrapper(t *sema.Type) {
	key := t.Canonical()
	if g.typeDefs[key] {
		return
	}
	optT := sema.MakeNullable(t.Elem)
	g.ensureOptWrapper(optT)
	g.typeDefs[key] = true
	if t.Tiled {
		g.emitTiledVecWrapper(&g.typeBuf, t)
		return
	}
	writeTmpl(&g.typeBuf, runtimeTemplates["VEC"],
		"{KEY}", key, "{NAME}", "KARSIS_"+key, "{ELEM}", g.cType(t.Elem), "{OPT}", g.cType(optT))
}

func (g *generator) ensureSlotWrapper(t *sema.Type) {
	key := t.Canonical()
	if g.typeDefs[key] {
		return
	}
	optT := sema.MakeNullable(t.Elem)
	g.ensureOptWrapper(optT)
	g.typeDefs[key] = true
	if t.Tiled {
		g.emitTiledSlotWrapper(&g.typeBuf, t)
		return
	}
	writeTmpl(&g.typeBuf, runtimeTemplates["SLOT"],
		"{KEY}", key, "{NAME}", "KARSIS_"+key, "{ELEM}", g.cType(t.Elem), "{OPT}", g.cType(optT))
}

func (g *generator) ensureStreamWrapper(t *sema.Type) {
	key := t.Canonical()
	if g.typeDefs[key] {
		return
	}
	pktT := sema.MakeArray(t.Elem, t.Len)
	g.typeDefs[key] = true
	writeTmpl(&g.typeBuf, runtimeTemplates["STREAM"],
		"{KEY}", key, "{NAME}", "KARSIS_"+key, "{PKT}", g.cType(pktT))
}

func (g *generator) ensureStrBufWrapper(n uint64) {
	key := fmt.Sprintf("STRBUF_%d", n)
	if g.typeDefs[key] {
		return
	}
	g.typeDefs[key] = true
	arrC := g.cType(sema.MakeArray(sema.TChar, n))
	g.emitGuardedDef(&g.typeBuf, "KARSIS_DEF_"+key, fmt.Sprintf("typedef struct { %s data; size_t count; int32_t code; } KARSIS_%s;\n", arrC, key))
}

func (g *generator) ensureSizedStruct(key, field string) {
	if g.typeDefs[key] {
		return
	}
	g.typeDefs[key] = true
	g.emitGuardedDef(&g.typeBuf, "KARSIS_DEF_"+key, fmt.Sprintf("typedef struct { %s } KARSIS_%s;\n", field, key))
}

func (g *generator) ensureIOChunkWrapper(n uint64) {
	arrC := g.cType(sema.MakeArray(sema.TUI8, n))
	g.ensureSizedStruct(fmt.Sprintf("IO_CHUNK_%d", n), fmt.Sprintf("%s data; size_t count; int32_t code;", arrC))
}

func (g *generator) ensureIOParsedWrapper(valT *sema.Type) {
	valC := g.cType(valT)
	g.ensureSizedStruct("IO_PARSED_"+valT.Canonical(), fmt.Sprintf("%s value; int32_t err; int32_t ioErr;", valC))
}

func (g *generator) ensureReadStreamHelper(pkg string, n uint64, chType string) {
	key := fmt.Sprintf("READSTREAM_%s_%d", pkg, n)
	if g.typeDefs[key] {
		return
	}
	g.typeDefs[key] = true
	chunkType := fmt.Sprintf("KARSIS_IO_CHUNK_%d", n)
	switch pkg {
	case "io":
		writeTmpl(&g.typeBuf, runtimeTemplates["IO_READSTREAM"], "{N}", fmt.Sprint(n), "{CH}", chType, "{CHUNK}", chunkType)
	case "fs":
		g.emitHandleReadStreamHelper("fs", "FS", "KARSIS_FS_FILE", n, chType, chunkType, true)
	case "net":
		g.emitHandleReadStreamHelper("net", "NET", "KARSIS_NET_TCP_CONN", n, chType, chunkType, false)
	}
}

func (g *generator) emitHandleReadStreamHelper(pkg, upper, handleType string, n uint64, chType, chunkType string, closeOnCleanExit bool) {
	closeArg := "close_on_err"
	if closeOnCleanExit {
		closeArg = "1"
	}
	writeTmpl(&g.typeBuf, runtimeTemplates["HANDLE_READSTREAM"],
		"{PKG}", pkg, "{UPPER}", upper, "{HANDLE}", handleType, "{N}", fmt.Sprint(n),
		"{CH}", chType, "{CHUNK}", chunkType, "{CLOSE}", closeArg)
}

func emitIntParseBodyC(vt *sema.Type, valC, dataExpr, lenExpr, outVal, outErr string) string {
	var maxPos, maxNeg uint64
	switch vt.Kind {
	case sema.I8:
		maxPos, maxNeg = 127, 128
	case sema.I16:
		maxPos, maxNeg = 32767, 32768
	case sema.I32:
		maxPos, maxNeg = 2147483647, 2147483648
	case sema.I64:
		maxPos, maxNeg = 9223372036854775807, 9223372036854775808
	case sema.UI8:
		maxPos = 255
	case sema.UI16:
		maxPos = 65535
	case sema.UI32:
		maxPos = 4294967295
	default:
		maxPos = 18446744073709551615
	}
	signCheck := fmt.Sprintf("if (%s[0] == '-') { KARSIS_NEG = 1; KARSIS_PI = 1; } else if (%s[0] == '+') { %s = KARSIS_CONV_ERR_INVALID_SYNTAX; KARSIS_PI = %s + 1; }", dataExpr, dataExpr, outErr, lenExpr)
	assignNeg := fmt.Sprintf("(%s)(0ULL - KARSIS_PV)", valC)
	if vt.IsUnsignedInt() {
		signCheck = fmt.Sprintf("if (%s[0] == '-' || %s[0] == '+') { %s = KARSIS_CONV_ERR_INVALID_SYNTAX; KARSIS_PI = %s + 1; }", dataExpr, dataExpr, outErr, lenExpr)
		assignNeg = fmt.Sprintf("(%s)0", valC)
	}
	return fmt.Sprintf(`size_t KARSIS_PI = 0; int KARSIS_NEG = 0; %s if (KARSIS_PI > %s) { /* invalid sign */ } else if (KARSIS_PI >= %s) { %s = KARSIS_CONV_ERR_INVALID_SYNTAX; } else { uint64_t KARSIS_LIMIT = KARSIS_NEG ? %dULL : %dULL; uint64_t KARSIS_PV = 0; int KARSIS_BAD = 0; int KARSIS_OVF = 0; for (; KARSIS_PI < %s; KARSIS_PI++) { uint8_t KARSIS_CH = (uint8_t)%s[KARSIS_PI]; if (KARSIS_CH < '0' || KARSIS_CH > '9') { KARSIS_BAD = 1; break; } uint64_t KARSIS_D = (uint64_t)(KARSIS_CH - '0'); if (KARSIS_D > KARSIS_LIMIT || KARSIS_PV > (KARSIS_LIMIT - KARSIS_D) / 10ULL) { KARSIS_OVF = 1; break; } KARSIS_PV = KARSIS_PV * 10ULL + KARSIS_D; } if (KARSIS_BAD) { %s = KARSIS_CONV_ERR_INVALID_SYNTAX; } else if (KARSIS_OVF) { %s = KARSIS_CONV_ERR_OVERFLOW; } else { %s = KARSIS_NEG ? %s : (%s)KARSIS_PV; %s = KARSIS_CONV_ERR_OK; } }`,
		signCheck, lenExpr, lenExpr, outErr, maxNeg, maxPos, lenExpr, dataExpr, outErr, outErr, outVal, assignNeg, valC, outErr)
}

func (g *generator) ensureParseStreamHelper(valT *sema.Type, n uint64, inChType, outChType string) {
	vKey := valT.Canonical()
	key := fmt.Sprintf("PARSESTREAM_%s_%d", vKey, n)
	if g.typeDefs[key] {
		return
	}
	g.typeDefs[key] = true
	var parseBlock string
	switch valT.Kind {
	case sema.Bool, sema.Float, sema.Double:
		parseBlock = fmt.Sprintf("KARSIS_IMVIEW_char pv_view = { .data = (const uint8_t *)tok, .len = tlen }; KARSIS_STD_conv_parse_%s(&res.value, &res.err, pv_view);", vKey)
	default:
		parseBlock = emitIntParseBodyC(valT, g.cType(valT), "tok", "tlen", "res.value", "res.err")
	}
	writeTmpl(&g.typeBuf, runtimeTemplates["PARSESTREAM"],
		"{KEY}", key, "{VKEY}", vKey, "{N}", fmt.Sprint(n),
		"{IN}", inChType, "{OUT}", outChType, "{PARSED}", "KARSIS_IO_PARSED_"+vKey, "{PARSE}", parseBlock)
}
