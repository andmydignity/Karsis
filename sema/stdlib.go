package sema

import "math/big"

// StdFunc describes a built-in standard library function signature.
type StdFunc struct {
	Pkg        string
	Name       string
	TypeParams []string // e.g. ["T"]
	Params     []*Type
	Returns    []*Type
	IsProducer bool
	IsImmut    bool // true for `immut` receiver methods
	HostedOnly bool
	Requires   []string // normative preconditions
}

// StdModule describes a built-in standard library module.
type StdModule struct {
	Name       string
	HostedOnly bool
	Enums      map[string]*Type
	Structs    map[string]*Type
	Interfaces map[string]*Type
	Consts     map[string]StdConst
	Funcs      map[string]*StdFunc
	Methods    map[string]*StdFunc // keyed by "<Type>.<method>"
}

type StdConst struct {
	Type     *Type
	FloatVal float64
	IntVal   int64
	IsFloat  bool
}

func newStdMod(name string, hosted bool) *StdModule {
	return &StdModule{
		Name:       name,
		HostedOnly: hosted,
		Enums:      map[string]*Type{},
		Structs:    map[string]*Type{},
		Interfaces: map[string]*Type{},
		Consts:     map[string]StdConst{},
		Funcs:      map[string]*StdFunc{},
		Methods:    map[string]*StdFunc{},
	}
}

func (m *StdModule) addFunc(name string, f *StdFunc) *StdFunc {
	f.Pkg, f.Name = m.Name, name
	if m.HostedOnly {
		f.HostedOnly = true
	}
	if m.Funcs == nil {
		m.Funcs = map[string]*StdFunc{}
	}
	m.Funcs[name] = f
	return f
}

func (m *StdModule) addMethod(recv, name string, f *StdFunc) *StdFunc {
	f.Pkg, f.Name = m.Name, name
	if m.HostedOnly {
		f.HostedOnly = true
	}
	if m.Methods == nil {
		m.Methods = map[string]*StdFunc{}
	}
	m.Methods[recv+"."+name] = f
	return f
}

func (m *StdModule) addMany(names []string, mk func() *StdFunc) {
	for _, n := range names {
		m.addFunc(n, mk())
	}
}

func (m *StdModule) addEnum(name string, members ...string) *Type {
	t := mkStdEnum(m.Name, name, members)
	m.Enums[name] = t
	return t
}

func (m *StdModule) addStruct(name string, isBox bool, fields ...StructField) *Type {
	kind := Struct
	if isBox {
		kind = Box
	}
	t := &Type{
		Kind:       kind,
		PkgName:    m.Name,
		PkgPath:    EncodePkgPath("std/" + m.Name),
		Name:       name,
		StructInfo: &StructType{Fields: fields},
	}
	m.Structs[name] = t
	return t
}

func (m *StdModule) addOpaque(name, field string, hasInv bool) *Type {
	return m.addStruct(name, false, StructField{Name: field, Type: TUI64, IsPrivate: true, HasInv: hasInv})
}

func (m *StdModule) addBox(name string) *Type { return m.addStruct(name, true) }

func (m *StdModule) addIface(name string, method string, params, rets []*Type) *Type {
	t := &Type{
		Kind:    Interface,
		PkgName: m.Name,
		PkgPath: EncodePkgPath("std/" + m.Name),
		Name:    name,
		IfaceInfo: &IfaceType{
			Methods: []IfaceMethodInfo{{Name: method, Params: params, Returns: rets}},
		},
	}
	m.Interfaces[name] = t
	return t
}

func pubF(name string, t *Type) StructField { return StructField{Name: name, Type: t} }
func privF(name string, t *Type) StructField {
	return StructField{Name: name, Type: t, IsPrivate: true}
}
func invF(name string, t *Type) StructField {
	return StructField{Name: name, Type: t, IsPrivate: true, HasInv: true}
}

func ts(types ...*Type) []*Type { return types }
func sfn(params, rets []*Type, tps ...string) *StdFunc {
	return &StdFunc{TypeParams: tps, Params: params, Returns: rets}
}
func hfn(params, rets []*Type, tps ...string) *StdFunc {
	return &StdFunc{TypeParams: tps, Params: params, Returns: rets, HostedOnly: true}
}
func imfn(params, rets []*Type, tps ...string) *StdFunc {
	return &StdFunc{TypeParams: tps, Params: params, Returns: rets, IsImmut: true}
}
func himfn(params, rets []*Type, tps ...string) *StdFunc {
	return &StdFunc{TypeParams: tps, Params: params, Returns: rets, IsImmut: true, HostedOnly: true}
}

var stdModules map[string]*StdModule

// GetStdModule returns the built-in specification for a stdlib module.
// Accepts both "std/<name>" (Karsis 0.6 import form) and bare "<name>" (internal lookups).
func GetStdModule(name string) *StdModule {
	if stdModules == nil {
		initStdlib()
	}
	if len(name) > 4 && name[:4] == "std/" {
		name = name[4:]
	}
	return stdModules[name]
}

// IsStdModuleName reports whether name is a stdlib module path or name.
func IsStdModuleName(name string) bool {
	if stdModules == nil {
		initStdlib()
	}
	if len(name) > 4 && name[:4] == "std/" {
		name = name[4:]
	}
	_, ok := stdModules[name]
	return ok
}

// SetMetalMaxCPUs updates the metal.MAX_CPUS constant (e.g., from --max-cpus=<N>).
// A value of 0 is ignored so MAX_CPUS remains at least 1.
func SetMetalMaxCPUs(n uint32) {
	if n == 0 {
		return
	}
	if mod := GetStdModule("metal"); mod != nil {
		if c, ok := mod.Consts["MAX_CPUS"]; ok {
			c.IntVal = int64(n)
			mod.Consts["MAX_CPUS"] = c
		}
	}
}

func mkStdEnum(pkg, name string, members []string) *Type {
	info := &EnumType{Members: make([]EnumMemberInfo, len(members))}
	for i, m := range members {
		info.Members[i] = EnumMemberInfo{Name: m, Value: int32(i)}
	}
	return &Type{Kind: Enum, PkgName: pkg, PkgPath: EncodePkgPath("std/" + pkg), Name: name, EnumInfo: info}
}

func mkSizedBufType(pkg, name string, elemT, errT *Type, n uint64, withGenArg bool) *Type {
	t := &Type{
		Kind:    Struct,
		PkgName: pkg,
		PkgPath: EncodePkgPath("std/" + pkg),
		Name:    name,
		Len:     n,
		StructInfo: &StructType{Fields: []StructField{
			privF("data", MakeArray(elemT, n)),
			invF("count", TSizeT),
			privF("code", errT),
		}},
	}
	if withGenArg {
		t.GenArgs = []GenArg{{HasInt: true, IntVal: new(big.Int).SetUint64(n)}}
	}
	return t
}

func initStdlib() {
	stdModules = make(map[string]*StdModule, 11)
	reg := func(m *StdModule) *StdModule { stdModules[m.Name] = m; return m }

	imviewChar, viewChar := MakeView(TChar, true), MakeView(TChar, false)
	imviewUI8, viewUI8 := MakeView(TUI8, true), MakeView(TUI8, false)
	viewSecUI8 := MakeView(MakeSecret(TUI8), false)
	tpT := &Type{Kind: GenericParam, Name: "T"}
	secT, secBool := MakeSecret(tpT), MakeSecret(TBool)
	imviewSecT, viewSecT := MakeView(secT, true), MakeView(secT, false)

	// <io>
	ioMod := reg(newStdMod("io", true))
	ioErr := ioMod.addEnum("Err",
		"OK", "END_OF_FILE", "END_OF_DIR", "NOT_FOUND", "PERMISSION_DENIED",
		"ALREADY_EXISTS", "IS_DIR", "NOT_DIR", "NOT_EMPTY", "NO_SPACE",
		"ADDR_IN_USE", "CONN_REFUSED", "CONN_RESET", "BROKEN_PIPE", "TIMED_OUT",
		"CLOSED", "BUSY", "TABLE_FULL", "LIMIT_EXCEEDED", "BUFFER_TOO_SMALL",
		"INVALID_ARG", "IO_FAIL",
	)
	// <conv>
	convMod := reg(newStdMod("conv", false))
	convErr := convMod.addEnum("Err", "OK", "EMPTY", "INVALID_SYNTAX", "OVERFLOW", "BUFFER_TOO_SMALL")
	convMod.Structs["StrBuf"] = mkSizedBufType("conv", "StrBuf", TChar, convErr, 0, false)
	convMod.addFunc("parse", sfn(ts(imviewChar), ts(tpT, convErr), "T"))
	convMod.addFunc("parseRadix", sfn(ts(imviewChar, TUI8), ts(TUI64, convErr)))
	convMod.addFunc("fmt", sfn(ts(tpT, viewChar), ts(TSizeT, convErr), "T"))
	convMod.addFunc("fmtRadix", sfn(ts(TUI64, TUI8, viewChar), ts(TSizeT, convErr)))
	convMod.addFunc("fmtFloat", hfn(ts(tpT, TUI8, viewChar), ts(TSizeT, convErr), "T"))

	ioChunk := mkSizedBufType("io", "Chunk", TUI8, ioErr, 0, false)
	ioMod.Structs["Chunk"] = ioChunk
	ioMod.addStruct("Parsed", false, pubF("value", TI32), pubF("err", convErr), pubF("ioErr", ioErr))
	ioTermInfo := ioMod.addStruct("TermInfo", false, pubF("cols", TSizeT), pubF("rows", TSizeT), pubF("isTty", TBool), pubF("supportsUtf8", TBool))
	ioReader := ioMod.addIface("Reader", "read", ts(viewUI8), ts(TSizeT, ioErr))
	ioWriter := ioMod.addIface("Writer", "write", ts(imviewUI8), ts(TSizeT, ioErr))
	ioMod.Consts["MAX_TOKEN_LEN"] = StdConst{Type: TSizeT, IntVal: 128}
	ioMod.addMany([]string{"print", "println", "eprint", "eprintln"}, func() *StdFunc { return sfn(ts(imviewChar), ts(ioErr)) })
	ioMod.addMany([]string{"write", "ewrite"}, func() *StdFunc { return sfn(ts(imviewUI8), ts(TSizeT, ioErr)) })
	ioMod.addFunc("termInfo", sfn(nil, ts(ioTermInfo, ioErr)))
	ioMod.addFunc("flush", sfn(nil, ts(ioErr)))
	ioMod.addFunc("read", sfn(ts(MakeView(tpT, false)), ts(TSizeT, ioErr), "T"))
	ioMod.addFunc("readLine", sfn(ts(viewChar), ts(TSizeT, ioErr)))
	ioMod.addFunc("readStream", &StdFunc{TypeParams: []string{"N"}, Returns: ts(MakeStream(ioChunk, 1)), IsProducer: true, Requires: []string{"const N > 0"}})
	ioMod.addFunc("parseStream", &StdFunc{TypeParams: []string{"T", "N"}, Params: ts(MakeStream(ioChunk, 1), TChar), Returns: ts(MakeStream(ioMod.Structs["Parsed"], 1)), IsProducer: true, Requires: []string{"const N > 0"}})
	ioMod.addFunc("copyN", &StdFunc{Params: ts(MakePointer(ioWriter, false), MakePointer(ioReader, false), viewUI8, TSizeT), Returns: ts(TSizeT, ioErr), Requires: []string{"scratch.len > 0"}})
	ioMod.addFunc("writeAll", sfn(ts(MakePointer(ioWriter, false), imviewUI8), ts(ioErr)))
	ioMod.addFunc("readFull", sfn(ts(MakePointer(ioReader, false), viewUI8), ts(ioErr)))

	// <math>
	mathMod := reg(newStdMod("math", false))
	mathMod.Consts = map[string]StdConst{
		"PI":    {Type: TDouble, FloatVal: 3.14159265358979323846, IsFloat: true},
		"TAU":   {Type: TDouble, FloatVal: 6.28318530717958647692, IsFloat: true},
		"E":     {Type: TDouble, FloatVal: 2.71828182845904523536, IsFloat: true},
		"SQRT2": {Type: TDouble, FloatVal: 1.41421356237309504880, IsFloat: true},
	}
	mathMod.addMany([]string{"sqrt", "abs", "floor", "ceil", "round"}, func() *StdFunc { return sfn(ts(tpT), ts(tpT), "T") })
	mathMod.addMany([]string{"sin", "cos", "tan", "log", "exp"}, func() *StdFunc { return hfn(ts(tpT), ts(tpT), "T") })
	mathMod.addMany([]string{"min", "max"}, func() *StdFunc { return sfn(ts(tpT, tpT), ts(tpT), "T") })
	mathMod.addMany([]string{"atan2", "pow"}, func() *StdFunc { return hfn(ts(tpT, tpT), ts(tpT), "T") })
	mathMod.addFunc("clamp", sfn(ts(tpT, tpT, tpT), ts(tpT), "T"))
	mathMod.addMany([]string{"isNan", "isInf", "isFinite"}, func() *StdFunc { return sfn(ts(tpT), ts(TBool), "T") })
	mathMod.addMany([]string{"checkedAdd", "checkedSub", "checkedMul"}, func() *StdFunc { return sfn(ts(tpT, tpT), ts(tpT, TBool), "T") })
	mathMod.addFunc("tryToI64", sfn(ts(tpT), ts(TI64, TBool), "T"))
	mathMod.addFunc("clampToI32", sfn(ts(tpT, TI32, TI32), ts(TI32), "T"))

	// <binary>
	binaryMod := reg(newStdMod("binary", false))
	endianEnum := binaryMod.addEnum("Endian", "LE", "BE")
	binaryMod.addFunc("toBytes", sfn(ts(viewUI8, tpT), ts(TVoid), "Order", "T"))
	binaryMod.addFunc("fromBytes", sfn(ts(imviewUI8), ts(tpT), "T", "Order"))

	// <slice>
	sliceMod := reg(newStdMod("slice", false))
	sliceMod.Enums["Endian"] = endianEnum
	sliceMod.addFunc("swap", sfn(ts(MakePointer(tpT, false), MakePointer(tpT, false)), ts(TVoid), "T"))
	sliceMod.addFunc("fill", sfn(ts(MakeView(tpT, false), tpT), ts(TVoid), "T"))
	sliceMod.addFunc("copy", sfn(ts(MakeView(tpT, false), MakeView(tpT, true)), ts(TVoid), "T"))
	sliceMod.addFunc("shiftLeft", sfn(ts(MakeView(tpT, false), TSizeT), ts(TVoid), "T"))
	sliceMod.addFunc("splitAt", sfn(ts(MakeView(tpT, false), TSizeT), ts(MakeView(tpT, false), MakeView(tpT, false)), "T"))
	sliceMod.addFunc("find", sfn(ts(MakeView(tpT, true), tpT), ts(MakeNullable(TSizeT)), "T"))
	sliceMod.addMany([]string{"eq", "startsWith", "endsWith"}, func() *StdFunc { return sfn(ts(MakeView(tpT, true), MakeView(tpT, true)), ts(TBool), "T") })
	sliceMod.addFunc("findSub", sfn(ts(MakeView(tpT, true), MakeView(tpT, true)), ts(MakeNullable(TSizeT)), "T"))
	sliceMod.addFunc("cstrLen", sfn(ts(imviewChar), ts(TSizeT)))

	// <ct>
	ctMod := reg(newStdMod("ct", false))
	ctMod.Enums["Endian"] = endianEnum
	ctMod.addFunc("eq", sfn(ts(imviewSecT, imviewSecT), ts(secBool), "T"))
	ctMod.addFunc("isZero", sfn(ts(imviewSecT), ts(secBool), "T"))
	ctMod.addFunc("select", sfn(ts(secBool, secT, secT), ts(secT), "T"))
	ctMod.addFunc("selectSlice", sfn(ts(secBool, viewSecT, imviewSecT, imviewSecT), ts(TVoid), "T"))
	ctMod.addFunc("wipe", sfn(ts(viewSecT), ts(TVoid), "T"))
	ctMod.addFunc("xorSlice", sfn(ts(viewSecT, imviewSecT, imviewSecT), ts(TVoid), "T"))
	ctMod.addFunc("cswap", sfn(ts(secBool, MakePointer(secT, false), MakePointer(secT, false)), ts(TVoid), "T"))
	ctMod.addMany([]string{"and", "or", "xor", "wrapAdd", "wrapSub", "wrapMul"}, func() *StdFunc { return sfn(ts(secT, secT), ts(secT), "T") })
	ctMod.addFunc("not", sfn(ts(secT), ts(secT), "T"))
	ctMod.addMany([]string{"shl", "shr", "rotl", "rotr"}, func() *StdFunc { return sfn(ts(secT, TUI8), ts(secT), "T") })
	ctMod.addFunc("declassifySlice", sfn(ts(MakeView(tpT, false), imviewSecT), ts(TVoid), "T"))
	ctMod.addMany([]string{"addCarry", "subBorrow"}, func() *StdFunc { return sfn(ts(secT, secT, secBool), ts(secT, secBool), "T") })
	ctMod.addFunc("wideningMul", sfn(ts(secT, secT), ts(secT, secT), "T"))
	ctMod.addFunc("trunc", sfn(ts(MakeSecret(&Type{Kind: GenericParam, Name: "Src"})), ts(MakeSecret(&Type{Kind: GenericParam, Name: "Dst"})), "Dst", "Src"))
	ctMod.addFunc("toBytes", sfn(ts(viewSecUI8, secT), ts(TVoid), "Order", "T"))
	ctMod.addFunc("fromBytes", sfn(ts(MakeView(MakeSecret(TUI8), true)), ts(secT), "T", "Order"))
	maskBitsetRet := MakeSecret(MakeBitset(0, false))
	maskBitsetRet.Name = "N"
	ctMod.addFunc("maskToBitset", &StdFunc{TypeParams: []string{"N", "T"}, Params: ts(secT), Returns: ts(maskBitsetRet), Requires: []string{"const N > 0", "const N <= 64", "const N <= sizeof(T) * 8"}})

	// <os>
	osMod := reg(newStdMod("os", true))
	osMod.addFunc("exit", sfn(ts(TI32), ts(TVoid)))
	osMod.addFunc("argc", sfn(nil, ts(TSizeT)))
	osMod.addFunc("argv", sfn(ts(TSizeT, viewChar), ts(TSizeT, ioErr)))
	osMod.addFunc("getenv", sfn(ts(imviewChar, MakeView(tpT, false)), ts(TSizeT, ioErr), "T"))
	osMod.addFunc("chdir", sfn(ts(imviewChar), ts(ioErr)))
	osMod.addFunc("cwd", sfn(ts(viewChar), ts(TSizeT, ioErr)))
	osMod.addFunc("randomBytes", sfn(ts(MakeView(tpT, false)), ts(ioErr), "T"))

	// <time>
	// <atomic> (standalone Core atomics, usable both hosted and under --metal)
	atomicMod := reg(newStdMod("atomic", false))
	atomicOrder := atomicMod.addEnum("AtomicOrder", "RELAXED", "ACQUIRE", "RELEASE", "ACQ_REL", "SEQ_CST")
	atomicBool := atomicMod.addStruct("Bool", false, privF("v", TBool))
	atomicMod.addMethod("Bool", "load", imfn(nil, ts(TBool)))
	atomicMod.addMethod("Bool", "store", sfn(ts(TBool), ts(TVoid)))
	atomicMod.addMethod("Bool", "swap", sfn(ts(TBool), ts(TBool)))

	timeMod := reg(newStdMod("time", false))
	timeDuration := timeMod.addOpaque("Duration", "nanos", false)
	timeInstant := timeMod.addOpaque("Instant", "monoNs", false)
	timeDeadline := timeMod.addOpaque("Deadline", "deadlineNs", false)
	timeCancel := timeMod.addOpaque("Cancel", "deadline", false)
	timeSystemTime := timeMod.addStruct("SystemTime", false, privF("secs", TI64), invF("nanos", TUI32))
	timeDateTime := timeMod.addStruct("DateTime", false,
		pubF("year", TI32), pubF("month", TUI8), pubF("day", TUI8),
		pubF("hour", TUI8), pubF("min", TUI8), pubF("sec", TUI8), pubF("nanos", TUI32))
	timeMod.Consts = map[string]StdConst{
		"NS": {Type: TUI64, IntVal: 1}, "US": {Type: TUI64, IntVal: 1000},
		"MS": {Type: TUI64, IntVal: 1000000}, "SEC": {Type: TUI64, IntVal: 1000000000},
	}
	timeMod.addFunc("from", &StdFunc{TypeParams: []string{"Unit"}, Params: ts(TUI64), Returns: ts(timeDuration), Requires: []string{"const Unit > 0", "val <= u64.max / Unit"}})
	timeMod.addMany([]string{"ns", "us", "ms", "sec"}, func() *StdFunc { return sfn(ts(TUI64), ts(timeDuration)) })
	timeMod.addFunc("now", hfn(nil, ts(timeInstant)))
	timeMod.addFunc("diff", hfn(ts(timeInstant, timeInstant), ts(timeDuration, TBool)))
	timeMod.addFunc("unixNow", hfn(nil, ts(timeSystemTime)))
	timeMod.addFunc("utcNow", hfn(nil, ts(timeDateTime)))
	timeMod.addFunc("sleep", hfn(ts(timeDuration), ts(TVoid)))
	timeMod.addFunc("after", hfn(ts(timeDuration), ts(timeDeadline)))
	timeMod.addFunc("noDeadline", sfn(nil, ts(timeDeadline)))
	timeMod.addFunc("cancelNone", sfn(nil, ts(timeCancel)))
	timeMod.addFunc("cancelWithDeadline", sfn(ts(timeDeadline), ts(timeCancel)))
	timeMod.addFunc("cancelWithFlag", sfn(ts(timeDeadline, MakePointer(atomicBool, true)), ts(timeCancel)))
	timeMod.addMethod("Duration", "to", &StdFunc{TypeParams: []string{"Unit"}, Returns: ts(TUI64), IsImmut: true, Requires: []string{"const Unit > 0"}})
	timeMod.addMethod("Duration", "isZero", imfn(nil, ts(TBool)))
	timeMod.addMethod("Instant", "elapsed", himfn(nil, ts(timeDuration)))
	timeMod.addMethod("Deadline", "expired", himfn(nil, ts(TBool)))
	timeMod.addMethod("Deadline", "remaining", himfn(nil, ts(timeDuration, TBool)))
	timeMod.addMethod("Cancel", "cancelled", imfn(nil, ts(TBool)))
	timeMod.addMethod("Cancel", "expired", himfn(nil, ts(TBool)))
	timeMod.addMethod("Cancel", "done", himfn(nil, ts(TBool)))
	timeMod.addMethod("Cancel", "remaining", himfn(nil, ts(timeDuration, TBool)))
	timeMod.addMethod("SystemTime", "asSecs", imfn(nil, ts(TI64)))
	timeMod.addMethod("SystemTime", "subsecNanos", imfn(nil, ts(TUI32)))
	timeMod.addMethod("SystemTime", "toUTC", imfn(nil, ts(timeDateTime)))
	timeMod.addMethod("DateTime", "toSystemTime", imfn(nil, ts(timeSystemTime)))

	// <fs>
	fsMod := reg(newStdMod("fs", true))
	fsOpenMode := fsMod.addEnum("OpenMode", "READ", "WRITE_TRUNC", "WRITE_NEW", "WRITE_APPEND", "READ_WRITE")
	fsSeek := fsMod.addEnum("SeekOrigin", "START", "CURRENT", "END")
	fsFile := fsMod.addOpaque("File", "handle", false)
	fsDir := fsMod.addOpaque("Dir", "handle", false)
	fsInfo := fsMod.addStruct("FileInfo", false, pubF("size", TUI64), pubF("isDir", TBool), pubF("readOnly", TBool))
	fsMod.Consts = map[string]StdConst{"MAX_PATH": {Type: TSizeT, IntVal: 4096}, "MAX_NAME": {Type: TSizeT, IntVal: 255}}
	fsMod.addFunc("open", sfn(ts(imviewChar, fsOpenMode), ts(MakeNullable(fsFile), ioErr)))
	fsMod.addFunc("readFile", sfn(ts(imviewChar, MakeView(tpT, false)), ts(TSizeT, ioErr), "T"))
	fsMod.addFunc("writeFile", sfn(ts(imviewChar, imviewUI8), ts(ioErr)))
	fsMod.addFunc("stat", sfn(ts(imviewChar), ts(MakeNullable(fsInfo), ioErr)))
	fsMod.addMany([]string{"remove", "mkdir"}, func() *StdFunc { return sfn(ts(imviewChar), ts(ioErr)) })
	fsMod.addFunc("rename", sfn(ts(imviewChar, imviewChar), ts(ioErr)))
	fsMod.addFunc("openDir", sfn(ts(imviewChar), ts(MakeNullable(fsDir), ioErr)))
	fsMod.addFunc("readStream", &StdFunc{TypeParams: []string{"N"}, Params: ts(fsFile), Returns: ts(MakeStream(ioChunk, 1)), IsProducer: true, Requires: []string{"const N > 0"}})
	fsMod.addMethod("File", "read", sfn(ts(viewUI8), ts(TSizeT, ioErr)))
	fsMod.addMethod("File", "readSecret", sfn(ts(viewSecUI8), ts(TSizeT, ioErr)))
	fsMod.addMethod("File", "write", sfn(ts(imviewUI8), ts(TSizeT, ioErr)))
	fsMod.addMethod("File", "seek", sfn(ts(TI64, fsSeek), ts(TUI64, ioErr)))
	fsMod.addMethod("File", "flush", sfn(nil, ts(ioErr)))
	fsMod.addMethod("File", "stat", imfn(nil, ts(MakeNullable(fsInfo), ioErr)))
	fsMod.addMethod("File", "close", sfn(nil, ts(ioErr)))
	fsMod.addMethod("Dir", "next", sfn(ts(viewChar), ts(TSizeT, TBool, ioErr)))
	fsMod.addMethod("Dir", "close", sfn(nil, ts(ioErr)))

	// <net>
	netMod := reg(newStdMod("net", true))
	netIpAddr := netMod.addStruct("IpAddr", false, pubF("octets", MakeArray(TUI8, 16)), pubF("v6", TBool))
	netSockAddr := netMod.addStruct("SocketAddr", false, pubF("ip", netIpAddr), pubF("port", TUI16))
	netTcpConn := netMod.addOpaque("TcpConn", "handle", false)
	netTcpListener := netMod.addOpaque("TcpListener", "handle", false)
	netUdpSock := netMod.addOpaque("UdpSocket", "handle", false)
	netMod.addFunc("ipv4", sfn(ts(TUI8, TUI8, TUI8, TUI8), ts(netIpAddr)))
	netMod.addFunc("ipv6", sfn(ts(MakeArray(TUI8, 16)), ts(netIpAddr)))
	netMod.addFunc("tcpConnect", sfn(ts(netSockAddr, timeDuration), ts(MakeNullable(netTcpConn), ioErr)))
	netMod.addFunc("tcpListen", sfn(ts(netSockAddr), ts(MakeNullable(netTcpListener), ioErr)))
	netMod.addFunc("udpBind", sfn(ts(netSockAddr), ts(MakeNullable(netUdpSock), ioErr)))
	netMod.addFunc("readStream", &StdFunc{TypeParams: []string{"N"}, Params: ts(netTcpConn), Returns: ts(MakeStream(ioChunk, 1)), IsProducer: true, Requires: []string{"const N > 0"}})
	netMod.addMethod("TcpListener", "localAddr", imfn(nil, ts(netSockAddr, ioErr)))
	netMod.addMethod("TcpListener", "accept", sfn(nil, ts(MakeNullable(netTcpConn), netSockAddr, ioErr)))
	netMod.addMethod("TcpListener", "close", sfn(nil, ts(ioErr)))
	netMod.addMethod("TcpConn", "peerAddr", imfn(nil, ts(netSockAddr, ioErr)))
	netMod.addMethod("TcpConn", "read", sfn(ts(viewUI8), ts(TSizeT, ioErr)))
	netMod.addMethod("TcpConn", "readSecret", sfn(ts(viewSecUI8), ts(TSizeT, ioErr)))
	netMod.addMethod("TcpConn", "write", sfn(ts(imviewUI8), ts(TSizeT, ioErr)))
	netMod.addMethod("TcpConn", "shutdownWrite", sfn(nil, ts(ioErr)))
	netMod.addMethod("TcpConn", "setTimeout", sfn(ts(timeDuration), ts(ioErr)))
	netMod.addMethod("TcpConn", "close", sfn(nil, ts(ioErr)))
	netMod.addMethod("UdpSocket", "recvFrom", sfn(ts(viewUI8), ts(TSizeT, netSockAddr, ioErr)))
	netMod.addMethod("UdpSocket", "sendTo", sfn(ts(imviewUI8, netSockAddr), ts(TSizeT, ioErr)))
	netMod.addMethod("UdpSocket", "close", sfn(nil, ts(ioErr)))

	// <metal>
	metalMod := reg(newStdMod("metal", false))
	metalErr := metalMod.addEnum("Err", "OK", "UNALIGNED", "ALREADY_MAPPED", "NOT_MAPPED", "SLOT_BUSY", "OUT_OF_MEMORY", "UNSUPPORTED", "FAULT")
	metalMod.addEnum("RegAccess", "RO", "WO", "RW")
	metalPageSize := metalMod.addEnum("PageSize", "BASE", "HUGE_2M", "HUGE_1G")
	metalBarrier := metalMod.addEnum("BarrierKind", "ACQUIRE", "RELEASE", "FULL", "DEVICE_IO", "INSTRUCTION")
	metalTrapKind := metalMod.addEnum("TrapKind", "IRQ", "PAGE_FAULT", "SYSCALL", "TIMER", "ILLEGAL_INST", "OTHER")
	metalMod.Enums["AtomicOrder"] = atomicOrder
	metalThreadState := metalMod.addEnum("ThreadState", "EMPTY", "READY", "RUNNING", "BLOCKED", "EXITED")
	metalMod.addOpaque("PhysAddr", "raw", false)
	metalVirtAddr := metalMod.addOpaque("VirtAddr", "raw", false)
	metalPageFrame := metalMod.addOpaque("PageFrame", "raw", true)
	metalPageFlags := metalMod.addStruct("PageFlags", false, pubF("read", TBool), pubF("write", TBool), pubF("exec", TBool), pubF("user", TBool), pubF("cacheable", TBool), pubF("device", TBool))
	metalMod.addStruct("TrapInfo", false, pubF("kind", metalTrapKind), pubF("faultAddr", metalVirtAddr), pubF("vector", TUI32))
	metalMmioWindow := metalMod.addOpaque("MmioWindow", "base", false)
	metalMod.addOpaque("Reg", "addr", false)
	metalMod.addBox("TrapHandle")
	metalCtx := metalMod.addBox("Context")
	metalMod.addBox("ThreadPool")
	metalThread := metalMod.addStruct("Thread", true, pubF("state", metalThreadState), pubF("priority", TUI8), pubF("wakeTick", TUI64), pubF("ctx", metalCtx), pubF("stack", MakeArray(TUI8, 0)))
	metalMod.addStruct("ThreadTable", true, pubF("slots", MakeArray(metalThread, 0)), pubF("current", TSizeT))
	metalMod.addBox("Atomic")
	metalMod.addBox("SpinLock")
	metalMod.addBox("PerCpu")
	metalMod.Consts = map[string]StdConst{
		"PAGE_SIZE": {Type: TSizeT, IntVal: 4096}, "MIN_STACK_SIZE": {Type: TSizeT, IntVal: 4096},
		"MAX_VIRT_ADDR": {Type: TUI64, IntVal: -1}, "MAX_CPUS": {Type: TUI32, IntVal: 1},
		"HAS_ATOMIC_64": {Type: TBool, IntVal: 1}, "HAS_MMIO_64": {Type: TBool, IntVal: 1}, "HAS_MMU": {Type: TBool, IntVal: 1},
	}
	metalMod.addMany([]string{"halt", "irqDisable", "irqEnable", "waitForInterrupt", "pause", "tlbFlushAll"}, func() *StdFunc { return sfn(nil, ts(TVoid)) })
	metalMod.addMany([]string{"irqSave", "irqEnabled"}, func() *StdFunc { return sfn(nil, ts(TBool)) })
	metalMod.addFunc("fence", sfn(ts(metalBarrier), ts(TVoid)))
	metalMod.addFunc("irqRestore", sfn(ts(TBool), ts(TVoid)))
	metalMod.addFunc("cpuId", sfn(nil, ts(TUI32)))
	metalMod.addFunc("hwCpuId", sfn(nil, ts(TUI64)))
	metalMod.addFunc("tlbFlushPage", sfn(ts(metalVirtAddr), ts(TVoid)))
	metalMod.addFunc("tlbFlushAsid", sfn(ts(TUI16), ts(TVoid)))
	metalMod.addFunc("physZeroPage", sfn(ts(metalPageFrame), ts(TVoid)))
	metalMod.addFunc("mmioWindow", &StdFunc{TypeParams: []string{"BASE", "LEN"}, Returns: ts(metalMmioWindow), Requires: []string{"const LEN > 0", "const BASE % 8 == 0", "const u64(LEN) <= metal.MAX_VIRT_ADDR", "const BASE <= metal.MAX_VIRT_ADDR - u64(LEN) + 1"}})
	metalMod.addFunc("physMapSet", sfn(ts(metalVirtAddr, metalPageFrame, TUI64), ts(TVoid)))
	metalMod.addFunc("pageRootGet", sfn(nil, ts(metalPageFrame)))
	metalMod.addFunc("pageRootSet", sfn(ts(metalPageFrame), ts(TVoid)))
	metalMod.addFunc("pageRootSetAsid", sfn(ts(metalPageFrame, TUI16), ts(TVoid)))
	metalMod.addFunc("mapPage", sfn(ts(metalPageFrame, metalVirtAddr, metalPageFrame, metalPageSize, metalPageFlags, MakeView(metalPageFrame, true)), ts(TSizeT, metalErr)))
	metalMod.addFunc("unmapPage", sfn(ts(metalPageFrame, metalVirtAddr), ts(metalErr)))
	metalMod.addFunc("initContext", sfn(ts(metalCtx, MakeView(TUI8, false), TUI64), ts(TVoid), "entryFn"))
	metalMod.addFunc("switchContext", sfn(ts(metalCtx, WithImmut(metalCtx, true)), ts(TVoid)))
}

func makeStrBufType(n uint64) *Type {
	return mkSizedBufType("conv", "StrBuf", TChar, GetStdModule("conv").Enums["Err"], n, true)
}

func makeIOChunkType(n uint64) *Type {
	return mkSizedBufType("io", "Chunk", TUI8, GetStdModule("io").Enums["Err"], n, true)
}

func makeIOParsedType(valT *Type) *Type {
	return &Type{
		Kind:    Struct,
		PkgName: "io",
		PkgPath: EncodePkgPath("std/io"),
		Name: "Parsed",
		GenArgs: []GenArg{{IsType: true, Type: valT}},
		StructInfo: &StructType{Fields: []StructField{
			pubF("value", valT),
			pubF("err", GetStdModule("conv").Enums["Err"]),
			pubF("ioErr", GetStdModule("io").Enums["Err"]),
		}},
	}
}
