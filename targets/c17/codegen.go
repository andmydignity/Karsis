package c17

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
	"karsis/targets/shared"
)

// Options configures C17 code generation.
type Options struct {
	Mode        string // "single", "app", "lib"
	MaxStreams  int
	MaxCPUs     int
	MaxFDs      int
	Hardened    bool
	SelfTest    bool
	Metal       bool
	Target      string // target triple (e.g. x86_64-linux-gnu, aarch64-linux-gnu, riscv64-linux-gnu)
	PointerTags string // "none", "tbi", "lam48", "lam57", "uai"
}

// Output holds generated C/header/asm files.
type Output struct {
	MainC    string
	SecretC  string // optional companion <pkg>_secret.c
	RuntimeH string
	RuntimeC string
	CTAsmS   string
	ExportH  string // populated for --mode=lib
}

// PackageOutput holds the single <pkg>.h / <pkg>.c pair emitted for a package.
type PackageOutput struct {
	HeaderH string
	SourceC string
	SecretC string // companion <pkg>_secret.c when secret code is present
	HasMain bool
}

type exitEntry struct {
	def []ir.Stmt
	cln string
}

type retWipeEntry struct {
	cn   string
	cVar string
}

type loopLabelInfo struct {
	brk       string
	cont      string
	exitDepth int
}

type generator struct {
	irProg             *ir.Program
	irFuncs            map[*sema.FuncInstance]*ir.Func
	irMethods          map[*sema.MethodInstance]*ir.Func
	irCtors            map[*sema.StructInstance]*ir.Func
	letAliases         map[string]string
	prog               *sema.CheckedProgram
	opts               Options
	pkgMode            bool
	typeDefs           map[string]bool
	typeBuf            strings.Builder
	privTypeBuf        strings.Builder
	pubHeaderBuf       strings.Builder
	protoBuf           strings.Builder
	secretProtoBuf     strings.Builder
	bodyBuf            strings.Builder
	secretBuf          strings.Builder
	tmpID              int
	indent             int
	exitStack          [][]exitEntry // per lexical block: interleaved defers and cleanups
	breakExitStack     []int                    // exitStack depth at entry of enclosing loop/switch body
	continueExitStack  []int                    // exitStack depth at entry of enclosing loop body
	loopLabels         map[string]loopLabelInfo // active labeled loops
	curFn              *sema.FuncInstance
	curMethod          *sema.MethodInstance
	varTypes           map[string]*sema.Type // active local variable types for codegen
	streamCleanupNodes map[string]string     // local stream C var -> KARSIS_CLEANUP_NODE_T var
	retNames           []string
	retTypes           []*sema.Type
	retWipes           []retWipeEntry
	inProd             bool
	prodRet            string
	prodClearUW        string
	loopDepth          int
	comments           map[string][]syntax.Comment
	commentIdx         map[string]int
}

func (g *generator) initComments() {
	g.comments = make(map[string][]syntax.Comment)
	g.commentIdx = make(map[string]int)
	for _, f := range g.prog.Files {
		if len(f.Comments) > 0 {
			g.comments[f.Path] = f.Comments
		}
	}
}

func (g *generator) emitCommentsBefore(b *strings.Builder, pos syntax.Pos) {
	if pos.File == "" || pos.Line <= 0 || g.comments == nil {
		return
	}
	cs := g.comments[pos.File]
	idx := g.commentIdx[pos.File]
	for idx < len(cs) && cs[idx].Line < pos.Line {
		txt := strings.TrimRight(cs[idx].Text, " \t\r")
		for _, ln := range strings.Split(txt, "\n") {
			g.line(b, "%s", ln)
		}
		idx++
	}
	g.commentIdx[pos.File] = idx
}

func newGenerator(irProg *ir.Program, opts Options, pkgMode bool) *generator {
	g := &generator{
		irProg:    irProg,
		irFuncs:   make(map[*sema.FuncInstance]*ir.Func, len(irProg.Funcs)),
		irMethods: make(map[*sema.MethodInstance]*ir.Func, len(irProg.Methods)),
		irCtors:   make(map[*sema.StructInstance]*ir.Func, len(irProg.Ctors)),
		prog:      irProg.Checked,
		opts:      opts,
		pkgMode:   pkgMode,
		typeDefs:  make(map[string]bool),
		varTypes:  make(map[string]*sema.Type),
	}
	for _, fn := range irProg.Funcs {
		if fn.Raw != nil {
			g.irFuncs[fn.Raw] = fn
		}
	}
	for _, fn := range irProg.Methods {
		if fn.RawMethod != nil {
			g.irMethods[fn.RawMethod] = fn
		}
	}
	for _, fn := range irProg.Ctors {
		if fn.Owner != nil {
			g.irCtors[fn.Owner] = fn
		}
	}
	return g
}

func runGeneratorIR(irProg *ir.Program, opts Options, pkgMode bool) (*generator, Options) {
	if !pkgMode && opts.Mode != "lib" && irProg != nil {
		irProg.EliminateDeadCode()
	}
	g := newGenerator(irProg, opts, pkgMode)
	g.initComments()
	g.emitEnums()
	g.emitStructsAndBoxes()
	g.emitGlobals()
	g.emitFuncProtos()
	g.emitFuncBodies()
	return g, opts
}

func (g *generator) emitCUConfig(dst *strings.Builder) {
	if g.opts.SelfTest {
		emitSelfTest(dst, g.postRuntimeName(), g.opts.Mode == "lib")
	}
	if g.opts.MaxCPUs > 0 {
		fmt.Fprintf(dst, "#ifndef KARSIS_MAX_CPUS\n#define KARSIS_MAX_CPUS %du\n#endif\n", g.opts.MaxCPUs)
	}
	if g.opts.MaxFDs > 0 {
		fmt.Fprintf(dst, "#ifndef KARSIS_MAX_FDS\n#define KARSIS_MAX_FDS %du\n#endif\n", g.opts.MaxFDs)
	}
	dst.WriteString("\n")
}

func (g *generator) emitPkgIncludes(dst *strings.Builder) {
	dst.WriteString("#include \"karsis_runtime.h\"\n")
	for _, dep := range g.prog.ImportedPkgs {
		fmt.Fprintf(dst, "#include \"%s.h\"\n", shared.DecodePkgRelPath(dep.PkgPath, dep.PkgName))
	}
}

func (g *generator) assembleSecretCU(banner, pkgRel string) string {
	if g.secretBuf.Len() == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(banner)
	if g.pkgMode {
		if g.opts.Mode == "lib" {
			g.emitPkgIncludes(&sb)
		}
		fmt.Fprintf(&sb, "#include \"%s.h\"\n\n", pkgRel)
		if g.opts.Mode == "lib" {
			sb.WriteString("/* Full internal/package type definitions */\n")
			sb.WriteString(g.typeBuf.String())
			sb.WriteByte('\n')
			if g.privTypeBuf.Len() > 0 {
				sb.WriteString("/* Internal private enum definitions */\n")
				sb.WriteString(g.privTypeBuf.String())
				sb.WriteByte('\n')
			}
			if g.pubHeaderBuf.Len() > 0 {
				sb.WriteString(g.pubHeaderBuf.String())
				sb.WriteByte('\n')
			}
			for _, gi := range g.prog.Globals {
				fmt.Fprintf(&sb, "static const %s %s = %s;\n", g.cType(gi.Type), g.mangleGlobal(gi.Name), g.constExprC(gi.Val))
			}
			if len(g.prog.Globals) > 0 {
				sb.WriteByte('\n')
			}
		}
		if g.secretProtoBuf.Len() > 0 {
			sb.WriteString("/* Cross-TU package-internal non-secret declarations */\n")
			sb.WriteString(g.secretProtoBuf.String())
			sb.WriteByte('\n')
		}
	} else {
		sb.WriteString("#include \"karsis_runtime.h\"\n\n")
		sb.WriteString(g.typeBuf.String())
		sb.WriteByte('\n')
		sb.WriteString(g.pubHeaderBuf.String())
		if g.opts.Mode == "lib" {
			for _, gi := range g.prog.Globals {
				fmt.Fprintf(&sb, "static const %s %s = %s;\n", g.cType(gi.Type), g.mangleGlobal(gi.Name), g.constExprC(gi.Val))
			}
			if len(g.prog.Globals) > 0 {
				sb.WriteByte('\n')
			}
		}
		if g.secretProtoBuf.Len() > 0 {
			sb.WriteString(g.secretProtoBuf.String())
		}
		sb.WriteByte('\n')
	}
	sb.WriteString(g.secretBuf.String())
	return sb.String()
}

// GeneratePackage emits a single coalesced <pkg>.h + <pkg>.c pair for all files in a package.
func GeneratePackage(prog *sema.CheckedProgram, opts Options) *PackageOutput {
	return GeneratePackageIR(ir.Lower(prog), opts)
}

// GeneratePackageIR emits a package from an already-lowered IR program.
func GeneratePackageIR(irProg *ir.Program, opts Options) *PackageOutput {
	prog := irProg.Checked
	g, opts := runGeneratorIR(irProg, opts, true)

	hasMain := false
	for _, fi := range prog.Funcs {
		if fi.Name == "main" {
			hasMain = true
			break
		}
	}
	if opts.Mode == "lib" {
		g.emitLibWrappers()
	}
	if hasMain {
		g.emitMainWrapper()
	}

	pkgRel := shared.DecodePkgRelPath(prog.PkgPath, prog.PkgName)
	guard := fmt.Sprintf("KARSIS_HDR_%s_%s_H", prog.LibPrefix, prog.PkgPath)
	var hdr strings.Builder
	fmt.Fprintf(&hdr, "/* Generated by karsis — package %q */\n", prog.PkgName)
	fmt.Fprintf(&hdr, "#ifndef %s\n#define %s\n\n", guard, guard)
	g.emitPkgIncludes(&hdr)
	hdr.WriteString("\n#ifdef __cplusplus\nextern \"C\" {\n#endif\n\n")
	hdr.WriteString(g.typeBuf.String())
	hdr.WriteByte('\n')
	hdr.WriteString(g.pubHeaderBuf.String())
	if opts.SelfTest && opts.Mode == "lib" {
		fmt.Fprintf(&hdr, "void %s(void);\n", g.postRuntimeName())
	}
	hdr.WriteString("\n#ifdef __cplusplus\n}\n#endif\n\n")
	fmt.Fprintf(&hdr, "#endif /* %s */\n", guard)

	var src strings.Builder
	fmt.Fprintf(&src, "/* Generated by karsis — package %q */\n", prog.PkgName)
	if opts.Mode == "lib" {
		g.emitPkgIncludes(&src)
	}
	fmt.Fprintf(&src, "#include \"%s.h\"\n\n", pkgRel)
	g.emitCUConfig(&src)
	if opts.Mode == "lib" {
		src.WriteString("/* Full internal/package type definitions (exported subset lives in .h) */\n")
		src.WriteString(g.typeBuf.String())
		src.WriteByte('\n')
		if g.privTypeBuf.Len() > 0 {
			src.WriteString("/* Internal private enum definitions (kept out of exported header) */\n")
			src.WriteString(g.privTypeBuf.String())
			src.WriteByte('\n')
		}
		if g.pubHeaderBuf.Len() > 0 {
			src.WriteString("/* Cross-TU internal/secret prototypes (kept out of exported header) */\n")
			src.WriteString(g.pubHeaderBuf.String())
			src.WriteByte('\n')
		}
	}
	src.WriteString(g.protoBuf.String())
	src.WriteByte('\n')
	src.WriteString(g.bodyBuf.String())

	secretC := g.assembleSecretCU(fmt.Sprintf("/* Generated by karsis — companion secret TU for %q */\n", prog.PkgName), pkgRel)

	hdrOut := hdr.String()
	if opts.Mode == "lib" {
		hdrOut = g.generateLib()
	}

	return &PackageOutput{
		HeaderH: hdrOut,
		SourceC: src.String(),
		SecretC: secretC,
		HasMain: hasMain,
	}
}

func Generate(prog *sema.CheckedProgram, opts Options) *Output {
	return GenerateIR(ir.Lower(prog), opts)
}

// GenerateIR emits C17 artifacts from an already-lowered IR program.
func GenerateIR(irProg *ir.Program, opts Options) *Output {
	g, opts := runGeneratorIR(irProg, opts, false)
	var exportH string
	if opts.Mode == "lib" {
		g.emitLibWrappers()
		exportH = g.generateLib()
	} else {
		g.emitMainWrapper()
	}

	var mainC strings.Builder
	mainC.WriteString("/* Generated by karsis (Karsis Draft 0.5 -> ISO C17, linux/amd64) */\n")
	mainC.WriteString("#include \"karsis_runtime.h\"\n\n")
	g.emitCUConfig(&mainC)
	mainC.WriteString(g.typeBuf.String())
	mainC.WriteByte('\n')
	if g.pubHeaderBuf.Len() > 0 {
		mainC.WriteString(g.pubHeaderBuf.String())
		mainC.WriteByte('\n')
	}
	mainC.WriteString(g.protoBuf.String())
	mainC.WriteByte('\n')
	mainC.WriteString(g.bodyBuf.String())

	secretC := g.assembleSecretCU("/* Generated by karsis — companion secret TU */\n", "")

	_, ctAsm := RuntimeCTForTarget(opts.Target)
	return &Output{
		MainC:    mainC.String(),
		SecretC:  secretC,
		RuntimeH: RuntimeHeader,
		RuntimeC: RuntimeSource,
		CTAsmS:   ctAsm,
		ExportH:  exportH,
	}
}

func (g *generator) nextTmp(prefix string) string {
	g.tmpID++
	return fmt.Sprintf("KARSIS_%s_%d", prefix, g.tmpID)
}

func (g *generator) line(b *strings.Builder, format string, args ...any) {
	for i := 0; i < g.indent; i++ {
		b.WriteString("    ")
	}
	fmt.Fprintf(b, format, args...)
	b.WriteByte('\n')
}

func (g *generator) emitGuardedDef(dst *strings.Builder, guard, decl string) {
	fmt.Fprintf(dst, "#ifndef %s\n#define %s\n%s#endif\n", guard, guard, decl)
}

var cMacroCollisions = map[string]bool{
	"EOF": true, "NULL": true, "OVERFLOW": true, "UNDERFLOW": true,
	"DOMAIN": true, "SING": true, "errno": true, "stdin": true,
	"stdout": true, "stderr": true, "unix": true, "linux": true,
	"NAN": true, "INFINITY": true, "HUGE_VAL": true, "ERANGE": true,
	"EDOM": true, "EXIT_SUCCESS": true, "EXIT_FAILURE": true,
	"BUFSIZ": true, "FOPEN_MAX": true, "FILENAME_MAX": true,
	"PATH_MAX": true, "NAME_MAX": true, "M_PI": true, "M_E": true,
	"major": true, "minor": true, "dev": true, "hz": true,
}

func mangleVar(name string) string {
	if name == "this" {
		return "self"
	}
	if name == "self" || cMacroCollisions[name] || syntax.ReservedCCPP[name] {
		return "KARSIS_V_" + name
	}
	return name
}

func mangleField(name string) string {
	if cMacroCollisions[name] || syntax.ReservedCCPP[name] {
		return "KARSIS_F_" + name
	}
	return name
}

func emitSelfTest(dst *strings.Builder, postName string, exported bool) {
	linkage := "static "
	if exported {
		linkage = ""
	}
	fmt.Fprintf(dst, runtimeSelfTest, linkage, postName)
}

func emitEnumDef(dst *strings.Builder, ei *sema.EnumInstance) {
	canon := ei.Type.Canonical()
	cName := "KARSIS_E_" + canon
	fmt.Fprintf(dst, "#ifndef KARSIS_DEF_E_%s\n#define KARSIS_DEF_E_%s\n", canon, canon)
	fmt.Fprintf(dst, "typedef int32_t %s;\n", cName)
	for _, m := range ei.Type.EnumInfo.Members {
		if m.Value == -2147483648 {
			fmt.Fprintf(dst, "#define KARSIS_ENUM_%s_%s %s\n", canon, sema.LenPrefix(m.Name), signedMinExprC(sema.TI32))
		} else {
			fmt.Fprintf(dst, "#define KARSIS_ENUM_%s_%s ((int32_t)%d)\n", canon, sema.LenPrefix(m.Name), m.Value)
		}
	}
	dst.WriteString("#endif\n\n")
}

func (g *generator) emitStructDef(dst *strings.Builder, cName string, si *sema.StructInstance) {
	var body strings.Builder
	fmt.Fprintf(&body, "#ifndef KARSIS_DEF_%s\n#define KARSIS_DEF_%s\n", cName, cName)
	fmt.Fprintf(&body, "struct %s {\n", cName)
	if si.Type == nil || si.Type.StructInfo == nil || len(si.Type.StructInfo.Fields) == 0 {
		body.WriteString("    uint8_t KARSIS_EMPTY;\n")
	} else {
		for _, f := range si.Type.StructInfo.Fields {
			fmt.Fprintf(&body, "    %s %s;\n", g.cType(f.Type), mangleField(f.Name))
		}
	}
	body.WriteString("};\n#endif\n\n")
	dst.WriteString(body.String())
}

func emitStructFwd(dst *strings.Builder, cName string) {
	fmt.Fprintf(dst, "#ifndef KARSIS_DEF_FWD_%s\n#define KARSIS_DEF_FWD_%s\ntypedef struct %s %s;\n#endif\n", cName, cName, cName, cName)
}

func (g *generator) emitEnums() {
	for _, ei := range g.prog.Enums {
		dst := &g.typeBuf
		if g.opts.Mode == "lib" && ei.Decl != nil && ei.Decl.Vis != syntax.VisPublic {
			dst = &g.privTypeBuf
		}
		emitEnumDef(dst, ei)
	}
}

func (g *generator) newTypeDepEmitter(dst *strings.Builder, byCName map[string]*sema.StructInstance, libMode bool) func(t *sema.Type) {
	emitted := make(map[string]bool)
	visiting := make(map[string]bool)
	var emitType func(t *sema.Type)
	emitType = func(t *sema.Type) {
		if t == nil || (libMode && (t.ContainsSecret() || !t.IsCCompatible())) {
			return
		}
		switch t.Kind {
		case sema.Pointer:
			if libMode {
				emitType(t.Elem)
			}
		case sema.Array, sema.View, sema.Vec, sema.Slot, sema.Nullable:
			if !libMode {
				emitType(t.Elem)
				return
			}
			key := t.Canonical()
			if emitted[key] {
				return
			}
			if t.Kind != sema.View || (t.Elem != nil && t.Elem.Kind != sema.Struct) {
				emitType(t.Elem)
			}
			emitted[key] = true
			g.emitWrapperDef(dst, t)
		case sema.Bitset:
			if libMode && t.Len > 64 && !emitted[t.Canonical()] {
				emitted[t.Canonical()] = true
				g.emitWrapperDef(dst, t)
			}
		case sema.Struct, sema.Box:
			if libMode && t.Kind == sema.Box {
				return
			}
			cName := sema.StructCName(t)
			si, ok := byCName[cName]
			if !ok || emitted[cName] || visiting[cName] {
				return
			}
			visiting[cName] = true
			if si.Type != nil && si.Type.StructInfo != nil {
				for _, f := range si.Type.StructInfo.Fields {
					emitType(f.Type)
				}
			}
			g.emitStructDef(dst, cName, si)
			emitted[cName] = true
			delete(visiting, cName)
		}
	}
	return emitType
}

func (g *generator) emitStructsAndBoxes() {
	byCName := make(map[string]*sema.StructInstance, len(g.prog.Structs))
	for _, si := range g.prog.Structs {
		emitStructFwd(&g.typeBuf, si.CName)
		byCName[si.CName] = si
	}
	emitType := g.newTypeDepEmitter(&g.typeBuf, byCName, false)
	for _, si := range g.prog.Structs {
		emitType(si.Type)
	}
}

func (g *generator) mangleGlobal(name string) string {
	if g.pkgMode && g.prog != nil && g.prog.PkgPath != "" {
		return fmt.Sprintf("KARSIS_CONST_%s_%s", g.prog.PkgPath, sema.LenPrefix(name))
	}
	return mangleVar(name)
}

func (g *generator) isGlobal(name string) bool {
	if g.prog == nil {
		return false
	}
	for _, gi := range g.prog.Globals {
		if gi.Name == name {
			return true
		}
	}
	return false
}

func (g *generator) emitGlobals() {
	for _, gi := range g.prog.Globals {
		ct := g.cType(gi.Type)
		val := g.constExprC(gi.Val)
		gn := g.mangleGlobal(gi.Name)
		if g.opts.Mode == "lib" {
			fmt.Fprintf(&g.protoBuf, "static const %s %s = %s;\n", ct, gn, val)
			if gi.Decl != nil && gi.Decl.Vis == syntax.VisPublic && gi.Type.IsCCompatible() && !gi.Type.ContainsSecret() {
				libPrefix := g.prog.LibPrefix
				if libPrefix == "" {
					libPrefix = sema.LenPrefix(g.prog.PkgName)
				}
				fmt.Fprintf(&g.bodyBuf, "const %s KARSIS_%s_%s_%s = %s;\n", ct, libPrefix, g.prog.PkgPath, sema.LenPrefix(gi.Name), val)
			}
		} else {
			fmt.Fprintf(&g.typeBuf, "static const %s %s = %s;\n", ct, gn, val)
		}
	}
	if len(g.prog.Globals) > 0 {
		if g.opts.Mode == "lib" {
			g.protoBuf.WriteByte('\n')
		} else {
			g.typeBuf.WriteByte('\n')
		}
	}
}

func (g *generator) constExprC(cv *sema.ConstVal) string {
	if cv == nil {
		return "0"
	}
	if cv.IsComp && cv.Type != nil {
		switch cv.Type.Kind {
		case sema.Array:
			if len(cv.Elems) == 0 {
				return "{0}"
			}
			elems := make([]string, len(cv.Elems))
			for i, e := range cv.Elems {
				elems[i] = g.constExprC(e)
			}
			return "{ .data = { " + strings.Join(elems, ", ") + " } }"
		case sema.Struct:
			if len(cv.Elems) == 0 {
				return "{0}"
			}
			elems := make([]string, len(cv.Elems))
			for i, e := range cv.Elems {
				elems[i] = g.constExprC(e)
			}
			return "{ " + strings.Join(elems, ", ") + " }"
		case sema.Bitset:
			if cv.Type.Len > 64 {
				return "{0}"
			}
			if cv.IntVal != nil {
				return cv.IntVal.String() + "ULL"
			}
			return "0"
		default:
			return "{0}"
		}
	}
	if cv.Type != nil && cv.Type.Kind == sema.Enum && cv.EnumMem != "" {
		return fmt.Sprintf("KARSIS_ENUM_%s_%s", cv.Type.Canonical(), sema.LenPrefix(cv.EnumMem))
	}
	if cv.IntVal != nil {
		if cv.IntVal.Cmp(big.NewInt(-9223372036854775808)) == 0 {
			return "(-9223372036854775807LL - 1LL)"
		}
		if cv.IntVal.Cmp(big.NewInt(-2147483648)) == 0 {
			return "(-2147483647 - 1)"
		}
		if cv.IntVal.Cmp(big.NewInt(9223372036854775807)) > 0 {
			return cv.IntVal.String() + "ULL"
		}
		return cv.IntVal.String()
	}
	if cv.Type != nil && cv.Type.Kind == sema.Bool {
		if cv.BoolVal {
			return "1u"
		}
		return "0u"
	}
	if cv.Type != nil && cv.Type.IsFloat() {
		return strconv.FormatFloat(cv.FloatVal, 'g', -1, 64)
	}
	return "0"
}

func signedMinExprC(t *sema.Type) string {
	if t == nil {
		return ""
	}
	switch t.Kind {
	case sema.I8:
		return "((int8_t)-128)"
	case sema.I16:
		return "((int16_t)-32768)"
	case sema.I32:
		return "((int32_t)(-2147483647 - 1))"
	case sema.I64:
		return "((int64_t)(-9223372036854775807LL - 1LL))"
	default:
		return ""
	}
}
