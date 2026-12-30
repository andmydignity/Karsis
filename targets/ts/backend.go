package ts

import (
	"fmt"
	"strings"

	"karsis/diag"
	"karsis/ir"
	"karsis/sema"
	"karsis/target"
	"karsis/targets/shared"
)

func init() { target.Register(&Backend{}) }

var reservedTS = map[string]bool{
	"abstract": true, "any": true, "as": true, "async": true, "await": true,
	"boolean": true, "break": true, "case": true, "catch": true, "class": true,
	"const": true, "constructor": true, "continue": true, "debugger": true,
	"declare": true, "default": true, "delete": true, "do": true, "else": true,
	"enum": true, "eval": true, "arguments": true, "export": true, "extends": true, "false": true, "finally": true,
	"for": true, "from": true, "function": true, "get": true, "if": true,
	"implements": true, "import": true, "in": true, "infer": true, "instanceof": true,
	"interface": true, "is": true, "keyof": true, "let": true, "module": true,
	"namespace": true, "never": true, "new": true, "null": true, "number": true,
	"object": true, "of": true, "package": true, "private": true, "protected": true,
	"public": true, "readonly": true, "require": true, "return": true, "set": true,
	"static": true, "string": true, "super": true, "switch": true, "symbol": true,
	"this": true, "throw": true, "true": true, "try": true, "type": true,
	"typeof": true, "undefined": true, "unique": true, "unknown": true, "var": true,
	"void": true, "while": true, "with": true, "yield": true,
	"bigint": true, "rt": true, "Math": true, "Number": true, "BigInt": true,
	"Array": true, "Error": true, "Promise": true,
}

// Backend implements target.Backend for TypeScript (ESM).
type Backend struct{}

func (b *Backend) Profile() target.Profile {
	return target.Profile{
		Name:                "ts",
		Aliases:             []string{"typescript"},
		SupportsKarex:       true,
		SupportsStreams:     true,
		HasGarbageCollector: true,
		Metrics:             sema.TargetMetrics{WordBits: 32, PointerSize: 4, MaxAlign: 4, LittleEndian: true},
		ReservedKeywords:    reservedTS,
		ReservedPrefixes:    []string{"KARSIS", "kARSIS", "karsis"},
	}
}

func (b *Backend) CoreDefs() target.CoreDefs     { return coreDefs{} }
func (b *Backend) Stdlib() target.StdlibProvider { return stdlibProvider{} }

func (b *Backend) Validate(prog *ir.Program, opts target.EmitOptions) []diag.Diagnostic {
	var ds []diag.Diagnostic
	if opts.Metal {
		ds = append(ds, diag.Diagnostic{
			Code: "TS-METAL", Category: "target", Severity: diag.Error,
			Message: "--metal bare-metal mode is not supported by the TypeScript target",
		})
	}
	if prog != nil && prog.HasSecret {
		ds = append(ds, diag.Diagnostic{
			Code: "TS-SECRET-CT", Category: "target", Severity: diag.Warning,
			Message: "TypeScript/JS engines cannot guarantee constant-time execution or stack/register zeroization for `secret` values (source-level non-interference is still enforced)",
		})
	}
	if prog != nil && prog.Checked != nil {
		var unsup []diag.Diagnostic
		for call, ct := range prog.Checked.CallTargets {
			if ct == nil || ct.Kind != sema.CallStdFunc || ct.StdFunc == nil {
				continue
			}
			if !isSupportedTSStdCall(ct.StdFunc.Pkg, ct.StdFunc.Name) {
				unsup = append(unsup, diag.Diagnostic{
					Code: "TS-UNSUPPORTED-STDLIB", Category: "target", Severity: diag.Error,
					Pos:     diag.Pos{File: call.Pos.File, Line: call.Pos.Line, Column: call.Pos.Column, Offset: call.Pos.Offset},
					Message: fmt.Sprintf("stdlib function %s.%s is not supported by the TypeScript target", ct.StdFunc.Pkg, ct.StdFunc.Name),
				})
			}
		}
		diag.Sort(unsup)
		ds = append(ds, unsup...)
	}
	return ds
}

func (b *Backend) EmitSingle(prog *ir.Program, opts target.EmitOptions) (*target.ArtifactSet, error) {
	if prog == nil || prog.Checked == nil {
		return nil, fmt.Errorf("ts: nil checked program")
	}
	as := &target.ArtifactSet{}
	as.Add("karsis_runtime.ts", "runtime", RuntimeTS)
	as.Add("main.ts", "source", generateProgram(prog, opts, "./karsis_runtime.js"))
	return as, nil
}

func (b *Backend) EmitPackage(prog *ir.Program, opts target.EmitOptions) (*target.ArtifactSet, error) {
	if prog == nil || prog.Checked == nil {
		return nil, fmt.Errorf("ts: nil checked program")
	}
	as := &target.ArtifactSet{}
	as.Add(prog.PkgName+".ts", "source", generateProgram(prog, opts, "./karsis_runtime.js"))
	return as, nil
}

type coreDefs struct{}

func (coreDefs) TypeName(t *sema.Type) string { return tsTypeName(t) }
func (coreDefs) RuntimeArtifacts(target.EmitOptions) []target.Artifact {
	return []target.Artifact{{RelPath: "karsis_runtime.ts", Kind: "runtime", Content: RuntimeTS}}
}

type stdlibProvider struct{}

func (stdlibProvider) SupportsModule(mod string) bool {
	switch mod {
	case "io", "conv", "math", "slice", "ct", "time", "os", "atomic":
		return true
	}
	return false
}
func (stdlibProvider) BridgeArtifacts([]string, target.EmitOptions) []target.Artifact { return nil }

type emitter struct {
	shared.Writer
	irProg            *ir.Program
	prog              *sema.CheckedProgram
	opts              target.EmitOptions
	defers            [][][]ir.Stmt
	deferFlags        map[int]string
	breakDeferBase    []int
	continueDeferBase []int
	loopDeferBase     map[string]int
	curFn             *ir.Func
	asyncFuncs        map[string]bool
	letRenames        map[string]string
	retNames          []string
	retTypes          []*sema.Type
	ctorByStruct      map[*sema.StructInstance]*ir.Func
	methodByInst      map[*sema.MethodInstance]*ir.Func
	structByType      map[*sema.Type]*sema.StructInstance
}

func (e *emitter) nextTmp(prefix string) string    { return e.NextTmp("_" + prefix) }
func (e *emitter) line(format string, args ...any) { e.Line(format, args...) }

func generateProgram(irProg *ir.Program, opts target.EmitOptions, rtImport string) string {
	prog := irProg.Checked
	prevPkg := currentPkg
	currentPkg = prog.PkgName
	defer func() { currentPkg = prevPkg }()

	ctorByStruct := make(map[*sema.StructInstance]*ir.Func, len(irProg.Ctors))
	for _, fn := range irProg.Ctors {
		if fn.Owner != nil {
			ctorByStruct[fn.Owner] = fn
		}
	}
	methodByInst := make(map[*sema.MethodInstance]*ir.Func, len(irProg.Methods))
	for _, fn := range irProg.Methods {
		if fn.RawMethod != nil {
			methodByInst[fn.RawMethod] = fn
		}
	}

	structByType := make(map[*sema.Type]*sema.StructInstance, len(prog.Structs))
	for _, si := range prog.Structs {
		if si.Type != nil {
			structByType[si.Type] = si
		}
	}
	for _, dep := range prog.ImportedPkgs {
		for _, si := range dep.Structs {
			if si.Type != nil {
				structByType[si.Type] = si
			}
		}
	}

	e := &emitter{
		Writer:       shared.Writer{Unit: "  "},
		irProg:       irProg,
		prog:         prog,
		opts:         opts,
		asyncFuncs:   asyncFuncsFromIR(irProg),
		deferFlags:   make(map[int]string),
		ctorByStruct: ctorByStruct,
		methodByInst: methodByInst,
		structByType: structByType,
	}

	e.line("/* Generated by karsis --backend=ts — package %q */", prog.PkgName)
	e.line("import * as rt from %q;", rtImport)
	for _, dep := range prog.ImportedPkgs {
		e.line("import * as %s from \"./%s.js\";", tsIdent(dep.PkgName), dep.PkgName)
	}
	e.WriteByte('\n')

	for _, ei := range prog.Enums {
		e.line("export enum %s {", tsIdent(ei.Decl.Name))
		e.Indent++
		for _, m := range ei.Type.EnumInfo.Members {
			e.line("%s = %d,", tsIdent(m.Name), m.Value)
		}
		e.Indent--
		e.line("}\n")
	}

	for _, gi := range prog.Globals {
		e.line("export const %s: %s = %s;", tsIdent(gi.Name), tsTypeName(gi.Type), e.constVal(gi.Val))
	}
	if len(prog.Globals) > 0 {
		e.WriteByte('\n')
	}

	for _, si := range prog.Structs {
		if si.Decl != nil {
			e.emitStruct(si)
		}
	}

	hasMain := false
	for _, fn := range irProg.Funcs {
		if fn.Raw == nil || fn.Raw.Decl == nil {
			continue
		}
		hasMain = hasMain || fn.Name == "main"
		e.emitFunc(fn)
	}

	if hasMain {
		if e.asyncFuncs["main"] {
			e.line("void main();")
		} else {
			e.line("main();")
		}
	}
	return e.String()
}

func (e *emitter) emitStruct(si *sema.StructInstance) {
	e.line("export class %s {", tsIdent(si.Decl.Name))
	e.Indent++

	if si.Type != nil && si.Type.StructInfo != nil {
		for _, f := range si.Type.StructInfo.Fields {
			e.line("%s: %s = %s;", tsIdent(f.Name), tsTypeName(f.Type), tsZeroExpr(f.Type))
		}
	}

	if ctor := e.ctorByStruct[si]; ctor != nil && si.Ctor != nil {
		params := make([]string, len(si.Ctor.Params))
		for i, p := range si.Ctor.Params {
			var pType *sema.Type
			if i < len(ctor.Params) {
				pType = ctor.Params[i].Type
			}
			if pType != nil {
				params[i] = tsIdent(p.Name) + ": " + tsTypeName(pType)
			} else {
				params[i] = tsIdent(p.Name) + ": any"
			}
		}
		e.line("constructor(%s) {", strings.Join(params, ", "))
		e.Indent++
		e.withDeferScope(func() { e.emitStmts(ctor.Body) })
		e.Indent--
		e.line("}")
	} else if si.Type != nil && si.Type.StructInfo != nil && len(si.Type.StructInfo.Fields) > 0 {
		fields := si.Type.StructInfo.Fields
		params := make([]string, len(fields))
		for i, f := range fields {
			params[i] = fmt.Sprintf("%s: %s = %s", tsIdent(f.Name), tsTypeName(f.Type), tsZeroExpr(f.Type))
		}
		e.line("constructor(%s) {", strings.Join(params, ", "))
		e.Indent++
		for _, f := range fields {
			id := tsIdent(f.Name)
			e.line("this.%s = %s;", id, id)
		}
		e.Indent--
		e.line("}")
	}

	if e.hasTypedClone(si) {
		cls := tsIdent(si.Decl.Name)
		fields := si.Type.StructInfo.Fields
		args := make([]string, len(fields))
		for i, f := range fields {
			args[i] = e.tsFieldCloneExpr(f.Type, "this."+tsIdent(f.Name))
		}
		e.line("karsisClone(): %s {", cls)
		e.Indent++
		e.line("return new %s(%s);", cls, strings.Join(args, ", "))
		e.Indent--
		e.line("}")
	}

	for _, mi := range si.Methods {
		if fn := e.methodByInst[mi]; fn != nil && mi.Decl != nil {
			e.emitMethod(fn)
		}
	}
	e.Indent--
	e.line("}\n")
}

func (e *emitter) hasTypedClone(si *sema.StructInstance) bool {
	if si == nil || si.Decl == nil || si.Type == nil || si.Type.Kind != sema.Struct || si.Type.StructInfo == nil {
		return false
	}
	if si.Type.PkgName == "time" || si.Type.PkgName == "atomic" {
		return false
	}
	if si.Ctor != nil {
		return false
	}
	if e != nil && e.ctorByStruct != nil && e.ctorByStruct[si] != nil {
		return false
	}
	return true
}

func (e *emitter) typedCloneForType(t *sema.Type) bool {
	if t == nil || t.Kind != sema.Struct || t.StructInfo == nil {
		return false
	}
	if t.PkgName == "time" || t.PkgName == "atomic" {
		return false
	}
	if e != nil && e.structByType != nil {
		if si := e.structByType[t]; si != nil {
			return e.hasTypedClone(si)
		}
	}
	return false
}

func (e *emitter) tsFieldCloneExpr(t *sema.Type, expr string) string {
	if t == nil {
		return fmt.Sprintf("rt.karsisCloneValue(%s)", expr)
	}
	switch t.Kind {
	case sema.I8, sema.I16, sema.I32, sema.I64,
		sema.UI8, sema.UI16, sema.UI32, sema.UI64,
		sema.SizeT, sema.Float, sema.Double, sema.Bool, sema.Char, sema.Enum, sema.Bitset:
		return expr
	case sema.Struct:
		if e.typedCloneForType(t) {
			return expr + ".karsisClone()"
		}
		return fmt.Sprintf("rt.karsisCloneValue(%s)", expr)
	case sema.Array:
		if t.Elem != nil {
			if t.Elem.IsNumeric() || t.Elem.Kind == sema.Bool || t.Elem.Kind == sema.Char || t.Elem.Kind == sema.Enum || t.Elem.Kind == sema.Bitset {
				return fmt.Sprintf("[...%s]", expr)
			}
			if t.Elem.Kind == sema.Struct && e.typedCloneForType(t.Elem) {
				return fmt.Sprintf("%s.map((x) => x.karsisClone())", expr)
			}
		}
		return fmt.Sprintf("rt.karsisCloneArray(%s)", expr)
	default:
		return fmt.Sprintf("rt.karsisCloneValue(%s)", expr)
	}
}

func (e *emitter) emitRetType(rets []sema.ReturnInfo) string {
	if len(rets) == 0 || (len(rets) == 1 && rets[0].Type.Kind == sema.Void) {
		return "void"
	}
	if len(rets) == 1 {
		return tsTypeName(rets[0].Type)
	}
	parts := make([]string, len(rets))
	for i, r := range rets {
		parts[i] = tsTypeName(r.Type)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func (e *emitter) emitNamedReturnTail(emitVoid bool) {
	if len(e.retNames) == 1 && e.retNames[0] != "" && len(e.retTypes) > 0 && e.retTypes[0].Kind != sema.Void {
		e.line("return %s;", tsIdent(e.retNames[0]))
		return
	}
	if len(e.retNames) > 1 {
		ns := make([]string, len(e.retNames))
		for i, n := range e.retNames {
			if n == "" {
				if emitVoid {
					e.line("return;")
				}
				return
			}
			ns[i] = tsIdent(n)
		}
		e.line("return [%s];", strings.Join(ns, ", "))
		return
	}
	if emitVoid {
		e.line("return;")
	}
}

func (e *emitter) emitCallable(fn *ir.Func, prefix string, retType string, trailingNewline bool) {
	savedFn, savedRN, savedRT := e.curFn, e.retNames, e.retTypes
	e.curFn, e.retNames, e.retTypes = fn, nil, nil

	pStrs := make([]string, len(fn.Params))
	for i, p := range fn.Params {
		pStrs[i] = tsIdent(p.Name) + ": " + tsTypeName(p.Type)
	}
	e.line("%s%s(%s): %s {", prefix, tsIdent(fn.Name), strings.Join(pStrs, ", "), retType)
	e.Indent++
	for _, r := range fn.Returns {
		e.retNames = append(e.retNames, r.Name)
		e.retTypes = append(e.retTypes, r.Type)
		if r.Name != "" && r.Type.Kind != sema.Void && !fn.IsProducer {
			e.line("let %s: %s = %s;", tsIdent(r.Name), tsTypeName(r.Type), tsZeroExpr(r.Type))
		}
	}

	switch {
	case fn.IsProducer:
		flag, depth := e.nextTmp("df"), len(e.defers)
		e.line("let %s = false;", flag)
		e.line("try {")
		e.Indent++
		e.defers = append(e.defers, nil)
		e.deferFlags[depth] = flag
		e.emitContracts(fn.Contracts, ir.ContractRequire)
		e.emitStmts(fn.Body)
		e.Indent--
		e.line("} finally {")
		e.Indent++
		e.flushAllDefers()
		e.Indent--
		e.line("}")
		delete(e.deferFlags, depth)
		e.defers = e.defers[:len(e.defers)-1]
	default:
		e.withDeferScope(func() {
			e.emitContracts(fn.Contracts, ir.ContractRequire)
			e.emitStmts(fn.Body)
		})
		lastIsRet := len(fn.Body) > 0
		if lastIsRet {
			_, lastIsRet = fn.Body[len(fn.Body)-1].(*ir.ReturnStmt)
		}
		if !lastIsRet {
			e.emitContracts(fn.Contracts, ir.ContractEnsure)
			e.emitNamedReturnTail(false)
		}
	}

	e.Indent--
	if trailingNewline {
		e.line("}\n")
	} else {
		e.line("}")
	}
	e.curFn, e.retNames, e.retTypes = savedFn, savedRN, savedRT
}

func (e *emitter) emitMethod(fn *ir.Func) {
	prefix, retType := "", e.emitRetType(fn.Returns)
	if fn.IsAsync {
		prefix, retType = "async ", "Promise<"+retType+">"
	}
	e.emitCallable(fn, prefix, retType, false)
}

func (e *emitter) emitFunc(fn *ir.Func) {
	prefix, retType := "export function ", e.emitRetType(fn.Returns)
	if fn.IsProducer {
		prefix, retType = "export async function* ", "AsyncGenerator<"+retType+">"
	} else if fn.IsAsync {
		prefix, retType = "export async function ", "Promise<"+retType+">"
	}
	e.emitCallable(fn, prefix, retType, true)
}

func structInstName(si *sema.StructInstance) string {
	if si == nil {
		return ""
	}
	if si.Type != nil && si.Type.Name != "" {
		return si.Type.Name
	}
	if si.Decl != nil {
		return si.Decl.Name
	}
	return si.CName
}

func asyncFuncsFromIR(irProg *ir.Program) map[string]bool {
	async := make(map[string]bool)
	for _, fn := range irProg.Funcs {
		if fn.IsAsync && !fn.IsProducer {
			async[fn.Name] = true
			if fn.Symbol != "" {
				async[fn.Symbol] = true
			}
		}
	}
	for _, fn := range irProg.Methods {
		if fn.IsAsync && fn.Owner != nil {
			async[structInstName(fn.Owner)+"."+fn.Name] = true
			if fn.Symbol != "" {
				async[fn.Symbol] = true
			}
		}
	}
	return async
}
